package system

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestSharedBotRoutesReplyToItsManagerQuestion(t *testing.T) {
	dir := t.TempDir()
	primaryJob := &Job{ID: "manager", Role: "manager", Stage: "waiting", Title: "Prioritize Trello tasks", Question: "Choose tasks", QuestionMessage: 50}
	secondaryJob := *primaryJob
	secondaryJob.QuestionMessage = 61
	message := &TGMessage{Text: "Use the first task", Reply: &TGMessage{ID: 61, Text: blockedReminderText(primaryJob, reminderFooter)}}
	message.Reply.From = &struct {
		IsBot bool `json:"is_bot"`
	}{IsBot: true}
	message.Chat.ID, message.Chat.Type = 16, "private"
	response, err := json.Marshal(map[string]any{"ok": true, "result": []Update{{ID: 47, Message: message}}})
	if err != nil {
		t.Fatal(err)
	}
	primary := &Controller{
		C:     Config{Chat: 16, StateDir: t.TempDir(), TelegramReplyDir: dir, TelegramReplyPoller: true},
		State: &State{Jobs: map[string]*Job{"manager": primaryJob}},
		API: &API{Client: &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
			if !strings.HasSuffix(req.URL.Path, "/getUpdates") {
				t.Fatalf("unexpected Telegram request: %s", req.URL.Path)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(response)))}, nil
		})}},
	}
	secondary := &Controller{
		C:     Config{Chat: 16, StateDir: t.TempDir(), TelegramReplyDir: dir},
		State: &State{Jobs: map[string]*Job{"manager": &secondaryJob}},
	}
	if err := primary.answers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if primaryJob.Stage != "waiting" {
		t.Fatal("reply changed the primary manager's unrelated task")
	}
	if err := secondary.answers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if secondaryJob.Stage != "queued" || secondaryJob.Answer != message.Text {
		t.Fatal("reply did not reach the manager that asked the question")
	}
}

func TestTelegramReplyRelayRetainsReplyUntilSaved(t *testing.T) {
	dir := t.TempDir()
	update := Update{ID: 47, Message: &TGMessage{Text: "context", Reply: &TGMessage{ID: 61}}}
	path := telegramReplyPath(dir, update.ID)
	if err := writePrivateJSON(path, update); err != nil {
		t.Fatal(err)
	}
	controller := &Controller{C: Config{TelegramReplyDir: dir}, State: &State{}}
	for i := 0; i < 2; i++ {
		updates, err := controller.telegramUpdates(context.Background())
		if err != nil || len(updates) != 1 || updates[0].Message.Reply.ID != 61 {
			t.Fatalf("expected the same unacknowledged reply, got %+v (%v)", updates, err)
		}
	}
	controller.State.TelegramOffset = 48
	updates, err := controller.telegramUpdates(context.Background())
	if err != nil || len(updates) != 0 {
		t.Fatalf("expected the saved reply to be skipped, got %+v (%v)", updates, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected the saved relay file to be removed, got %v", err)
	}
}
