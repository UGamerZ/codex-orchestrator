package system

import (
	"context"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestProjectStudyIsSharedAndSurvivesRestart(t *testing.T) {
	r := &Runner{C: Config{StateDir: t.TempDir(), Repository: "owner/repo", BaseBranch: "dev"}}
	var calls atomic.Int32
	guide := strings.Repeat("Observed architecture and style with representative source references. ", 4)
	run := func(ctx context.Context, j Job, role, prompt string) RunResult {
		calls.Add(1)
		if !j.ProjectStudy || role != "reviewer" || j.Session != "" || j.BaseSHA != "baseline" || !strings.Contains(prompt, "read-only project orientation BEFORE development") {
			t.Errorf("orientation was not an independent read-only baseline study: %+v", j)
		}
		return RunResult{Verdict: Verdict{Status: "passed", Summary: guide}}
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cache, fail := r.studyProject(context.Background(), Job{ID: "task", BaseSHA: "baseline", Session: "executor-session"}, run)
			if fail != nil || cache.Guide != strings.TrimSpace(guide) {
				t.Error("orientation failed or cache was incomplete", fail)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal("parallel tasks repeated the project survey", calls.Load())
	}
	restarted := &Runner{C: r.C}
	if _, fail := restarted.studyProject(context.Background(), Job{BaseSHA: "new-commit"}, run); fail != nil || calls.Load() != 1 {
		t.Fatal("restart or ordinary commit invalidated reusable architecture context")
	}
	for _, role := range []string{"executor", "reviewer"} {
		p, fail := restarted.withProjectContext(context.Background(), Job{}, role, "Task prompt")
		if fail != nil || !strings.Contains(p, "Observed architecture") || !strings.Contains(p, "Current instructions and actual code override stale cache") {
			t.Fatal("cached context missing from task prompt or treated as authority", role)
		}
	}
}

func TestProjectCacheSeparatesEnvironmentsAndExpires(t *testing.T) {
	r := &Runner{C: Config{StateDir: t.TempDir(), Repository: "owner/repo", BaseBranch: "dev", GithubUser: "owner"}}
	cache := projectContextCache{Version: projectContextVersion, Identity: r.projectContextIdentity(), CreatedAt: time.Now().UTC(), Guide: strings.Repeat("Baseline patterns. ", 12)}
	if err := r.saveProjectContext(cache); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.cachedProjectContext(); !ok {
		t.Fatal("valid cache rejected")
	}
	configs := []Config{r.C, r.C, r.C, r.C}
	configs[0].StateDir = t.TempDir()
	configs[1].Repository = "different/project"
	configs[2].BaseBranch = "main"
	configs[3].GithubUser = "another-account"
	for _, cfg := range configs {
		other := &Runner{C: cfg}
		if _, ok := other.cachedProjectContext(); ok {
			t.Fatal("cache leaked across environment identity")
		}
	}
	cache.CreatedAt = time.Now().Add(-projectContextLifetime - time.Hour)
	r.saveProjectContext(cache)
	if _, ok := r.cachedProjectContext(); ok {
		t.Fatal("expired guide was reused")
	}
	os.WriteFile(r.projectContextPath(), []byte("broken JSON"), 0600)
	if _, ok := r.cachedProjectContext(); ok {
		t.Fatal("corrupt guide was reused")
	}
	if err := r.resetProjectContext(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.projectContextPath()); !os.IsNotExist(err) {
		t.Fatal("reset retained guide")
	}
}

func TestStudyFailuresAreNotCachedAndWaitCanBeCancelled(t *testing.T) {
	r := &Runner{C: Config{StateDir: t.TempDir()}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.projectStudyDone = make(chan struct{})
	_, fail := r.studyProject(ctx, Job{}, nil)
	if fail == nil || fail.Err != context.Canceled {
		t.Fatal("waiting task ignored cancellation")
	}
	r.projectStudyDone = nil
	for _, v := range []Verdict{{Status: "passed", Summary: "too short"}, {Status: "question", Question: "Missing source"}, {Status: "passed", Summary: strings.Repeat("x", projectContextLimit+1)}} {
		_, fail := r.studyProject(context.Background(), Job{}, func(context.Context, Job, string, string) RunResult { return RunResult{Verdict: v} })
		if fail == nil {
			t.Fatal("invalid or incomplete guide accepted")
		}
		if _, ok := r.cachedProjectContext(); ok {
			t.Fatal("failed orientation persisted")
		}
	}
	_, fail = r.studyProject(context.Background(), Job{}, func(context.Context, Job, string, string) RunResult {
		return RunResult{Err: context.DeadlineExceeded, RateLimited: true}
	})
	if fail == nil || !fail.RateLimited {
		t.Fatal("orientation lost rate-limit classification")
	}
}
