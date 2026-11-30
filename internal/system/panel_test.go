package system

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPanelConfigAcceptsPositiveWorkerLimits(t *testing.T) {
	c := environmentFixture(t)
	for _, limit := range []int{0, -1, 1, 2, 4, 12} {
		patch := map[string]json.RawMessage{"max_workers": json.RawMessage(fmt.Sprint(limit))}
		cfg, err := c.validatedPanelConfig(patch)
		if limit > 0 {
			if err != nil || cfg.MaxWorkers != limit {
				t.Fatalf("max_workers=%d was rejected or not retained: %v", limit, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "max_workers") {
			t.Fatalf("max_workers=%d should fail validation: %v", limit, err)
		}
	}
}

func TestPanelConfigSavesAndClearsTestWritePaths(t *testing.T) {
	c := environmentFixture(t)
	c.Runner = &Runner{C: c.C, API: c.API}
	handler := panelHandler(c.ConfigPath, c.C.StateDir, "test-token", make(chan PanelCommand, 1))
	get := func() map[string]json.RawMessage {
		t.Helper()
		req := httptest.NewRequest("GET", "http://localhost:8787/api/config", nil)
		req.Header.Set("X-Panel-Token", "test-token")
		req.Header.Set("Cookie", "panel_session=test-token")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var config map[string]json.RawMessage
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &config) != nil {
			t.Fatalf("could not load Configuration: %d %s", rec.Code, rec.Body)
		}
		return config
	}
	if got := string(get()["test_write_paths"]); got != "[]" {
		t.Fatalf("unset paths must be editable as an empty array, got %q", got)
	}
	for _, tc := range []struct {
		value string
		want  []string
	}{
		{`["tests/_output","tests/_support/_generated"]`, []string{"tests/_output", "tests/_support/_generated"}},
		{`[]`, nil},
	} {
		patch := get()
		patch["worker_effort"] = json.RawMessage(`"medium"`)
		patch["test_write_paths"] = json.RawMessage(tc.value)
		if err := c.executePanelCommand(PanelCommand{Action: "config", Patch: patch}); err != nil {
			t.Fatal(err)
		}
		c.applyPendingConfig(context.Background())
		cfg, err := LoadConfig(c.ConfigPath)
		if err != nil || len(c.State.PendingConfig) != 0 || cfg.WorkerEffort != "medium" || !slices.Equal(cfg.TestWritePaths, tc.want) {
			t.Fatalf("configuration was not applied: paths=%v effort=%q err=%v", cfg.TestWritePaths, cfg.WorkerEffort, err)
		}
		if got := string(get()["test_write_paths"]); got != tc.value {
			t.Fatalf("dashboard got %s after save, want %s", got, tc.value)
		}
	}
	for _, bad := range []string{`"tests/_output"`, `["../outside"]`} {
		patch := map[string]json.RawMessage{"test_write_paths": json.RawMessage(bad)}
		if err := c.executePanelCommand(PanelCommand{Action: "config", Patch: patch}); err == nil || len(c.State.PendingConfig) != 0 {
			t.Fatalf("invalid paths entered pending configuration: %s", bad)
		}
	}
}

func TestPanelRejectsCrossOriginAndRedactsCredentials(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	os.WriteFile(config, []byte(`{"worker_model":"test","codex_auth_file":"secret-path","telegram_chat":123}`), 0600)
	state := &State{Jobs: map[string]*Job{"task": {ID: "task", Answer: "private answer", Clarifications: []Clarification{{Answer: "secret reply"}}}}}
	state.Save(dir)
	handler := panelHandler(config, dir, "test-token", make(chan PanelCommand, 1))
	request := func(path, host, token, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = host
		r.Header.Set("X-Panel-Token", token)
		r.Header.Set("Cookie", "panel_session=test-token")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for _, args := range [][4]string{{"/api/config", "attacker.test:8787", "test-token", ""}, {"/api/config", "localhost:8787", "", ""}, {"/api/config", "localhost:8787", "test-token", "https://attacker.test"}} {
		if request(args[0], args[1], args[2], args[3]).Code != 403 {
			t.Fatal("unauthorized access allowed")
		}
	}
	w := request("/api/config", "localhost:8787", "test-token", "")
	if w.Code != 200 || strings.Contains(w.Body.String(), "secret-path") || strings.Contains(w.Body.String(), "telegram_chat") {
		t.Fatal(w.Body.String())
	}
	w = request("/api/status", "localhost:8787", "test-token", "")
	if strings.Contains(w.Body.String(), "private answer") || strings.Contains(w.Body.String(), "secret reply") {
		t.Fatal("private history exposed")
	}
}

func TestPanelRetryDoesNotDuplicateWorkers(t *testing.T) {
	c := fixture(t)
	j := &Job{ID: "task", Stage: "running", Role: "executor"}
	c.State.Jobs[j.ID] = j
	if c.executePanelCommand(PanelCommand{Action: "retry", ID: j.ID}) == nil || j.Stage != "running" {
		t.Fatal("live worker retried")
	}
	j.Stage = "waiting"
	j.QuestionOrigin = "agent"
	if c.executePanelCommand(PanelCommand{Action: "retry", ID: j.ID}) == nil {
		t.Fatal("question bypassed")
	}
	j.Question = "Which mode?"
	if err := c.executePanelCommand(PanelCommand{Action: "answer", ID: j.ID, Text: "Existing mode"}); err != nil {
		t.Fatal(err)
	}
	if j.Stage != "queued" || len(j.Clarifications) != 1 {
		t.Fatal("answer not retained")
	}
	if _, err := c.validatedPanelConfig(map[string]json.RawMessage{"native_root": json.RawMessage(`"unsafe"`)}); err == nil {
		t.Fatal("isolation reconfigured")
	}
}

func TestPanelRetryClearsOldInterruptionNotice(t *testing.T) {
	c := fixture(t)
	j := &Job{ID: "task", Stage: "review", Role: "reviewer", LastError: stallRetryMessage, DraftSHA: "reviewed-locally"}
	c.State.Jobs[j.ID] = j
	if err := c.executePanelCommand(PanelCommand{Action: "retry", ID: j.ID}); err != nil {
		t.Fatal(err)
	}
	if j.Stage != "review" || j.LastError != "" || j.DraftSHA != "reviewed-locally" {
		t.Fatalf("retry should keep the draft and clear the previous interruption: %+v", j)
	}
}
