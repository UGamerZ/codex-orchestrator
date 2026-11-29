package system

import (
	"strings"
	"testing"
)

func TestProjectExclusionsReachExecutorAndReviewer(t *testing.T) {
	c := fixture(t)
	for _, role := range []string{"executor", "reviewer"} {
		p := c.prompt(Job{ID: "task"}, role)
		if !strings.Contains(p, projectScopePolicy) || !strings.Contains(p, dataPreservationPolicy) {
			t.Fatalf("%s lacks project exclusions or data guardrails", role)
		}
	}
}

func TestRecheckReviewPreservesDraftWithoutApprovingOrExecuting(t *testing.T) {
	c := fixture(t)
	j := &Job{ID: "task", Stage: "waiting", Role: "executor", DraftSHA: "unpublished", BaseSHA: "base", Branch: "codex/task", Fixes: 4, Question: fixLimitQuestion, Findings: []string{"Excluded legacy issue"}, ReviewerSession: "old-review", ApprovedDraftSHA: "stale"}
	c.State.Jobs[j.ID] = j
	if err := c.executePanelCommand(PanelCommand{Action: "recheck-review", ID: j.ID, Text: "The legacy design is excluded; apply AGENTS.md."}); err != nil {
		t.Fatal(err)
	}
	if j.Stage != "review" || j.Role != "reviewer" || j.DraftSHA != "unpublished" || j.BaseSHA != "base" || j.Head != "" || j.PR != 0 || j.ApprovedDraftSHA != "" || j.ReviewerSession != "" || j.Fixes != 0 || len(j.Findings) != 0 || len(j.Clarifications) != 1 {
		t.Fatalf("re-review lost work, reused findings or authorized publication: %+v", j)
	}
	for _, stage := range []string{"running", "publishing", "passed", "queued"} {
		j.Stage = stage
		if err := c.executePanelCommand(PanelCommand{Action: "recheck-review", ID: j.ID, Text: "Scope"}); err == nil {
			t.Fatalf("re-review accepted %s task", stage)
		}
	}
}
