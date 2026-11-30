package system

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStateSaveRetriesWhileWindowsReaderHoldsFile(t *testing.T) {
	dir := t.TempDir()
	task := &Job{ID: "task", Stage: "review", DraftSHA: "checkpoint"}
	state := &State{Jobs: map[string]*Job{task.ID: task}}
	if err := state.Save(dir); err != nil {
		t.Fatal(err)
	}
	// An external reader can open the file without sharing delete access,
	// just as an operator reading the state file can.
	reader, err := os.Open(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	go func() {
		time.Sleep(250 * time.Millisecond)
		closed <- reader.Close()
	}()
	task.Clarifications = []Clarification{{Origin: "human-review", Answer: "Use the main selector styles"}}
	err = state.Save(dir)
	if closeErr := <-closed; closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatalf("saving during a brief Windows read lock should succeed: %v", err)
	}
	loaded, err := LoadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.Jobs[task.ID]
	if got.Stage != "review" || got.DraftSHA != task.DraftSHA || len(got.Clarifications) != 1 || got.Clarifications[0].Answer != task.Clarifications[0].Answer {
		t.Fatalf("saved review lost its checkpoint or feedback: %+v", got)
	}
}
