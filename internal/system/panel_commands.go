package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

type PanelEvent struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Task    string    `json:"task"`
	Message string    `json:"message"`
}
type PanelCommand struct {
	Environment *EnvironmentInput          `json:"environment,omitempty"`
	Action      string                     `json:"action"`
	ID          string                     `json:"id"`
	Text        string                     `json:"text"`
	Patch       map[string]json.RawMessage `json:"patch"`
	Result      chan error                 `json:"-"`
}

func (c *Controller) panelEvent(kind, id, message string) {
	if len(c.State.Events) > 0 {
		last := c.State.Events[len(c.State.Events)-1]
		if last.Kind == kind && last.Task == id && last.Message == message && time.Since(last.At) < time.Minute {
			return
		}
	}
	c.State.Events = append(c.State.Events, PanelEvent{time.Now().UTC(), kind, id, clip(message, 2000)})
	if len(c.State.Events) > 200 {
		c.State.Events = c.State.Events[len(c.State.Events)-200:]
	}
}
func (c *Controller) reportPanelIssue(ctx context.Context, label string, err error) {
	c.panelEvent("system-error", "", label+": "+err.Error())
	if c.State.IssueWarnings == nil {
		c.State.IssueWarnings = map[string]time.Time{}
	}
	if time.Since(c.State.IssueWarnings[label]) < time.Hour {
		return
	}
	if _, e := c.API.Send(ctx, "System issue: "+label+"\n"+err.Error()+"\nTasks and known sessions are retained. Check the dashboard for current status."); e == nil {
		c.State.IssueWarnings[label] = time.Now().UTC()
	}
}
func (c *Controller) recoverDataGuardPublications() {
	for _, j := range c.State.Jobs {
		if j.Stage == "waiting" && j.Role == "publisher" && !j.External && !j.ClosedPR && !j.BoardCompleted && strings.HasPrefix(j.LastError, "data-preservation guard:") {
			c.retryDataGuardCorrection(j, j.LastError)
		}
	}
}
func (c *Controller) handlePanelCommand(cmd PanelCommand) {
	err := c.executePanelCommand(cmd)
	if err == nil {
		err = c.save()
	}
	if err != nil {
		c.panelEvent("operator-error", cmd.ID, cmd.Action+": "+err.Error())
		c.save()
	}
	cmd.Result <- err
}
func (c *Controller) executePanelCommand(cmd PanelCommand) error {
	switch cmd.Action {
	case "project-context-reset":
		if !c.workersIdle() {
			return fmt.Errorf("wait for active workers before resetting project orientation")
		}
		if err := c.Runner.resetProjectContext(); err != nil {
			return err
		}
	case "recheck-review":
		j := c.State.Jobs[cmd.ID]
		if j == nil || j.ClosedPR || j.BoardCompleted || j.External || j.Stage != "waiting" || j.DraftSHA == "" || !strings.HasPrefix(j.Question, "The automatic fix limit has been reached.") {
			return fmt.Errorf("only an open local draft waiting at the fix limit can be re-reviewed")
		}
		if strings.TrimSpace(cmd.Text) == "" {
			return fmt.Errorf("review scope clarification required")
		}
		j.Clarifications = append(j.Clarifications, Clarification{Role: "reviewer", Origin: "human-review", Question: j.Question, Answer: cmd.Text, At: time.Now().UTC()})
		j.Answer = cmd.Text
		renewFixBudget(j)
		j.Question, j.QuestionOrigin, j.LastError = "", "", ""
		j.QuestionMessage = 0
		j.RetryAt = time.Time{}
		j.ApprovedDraftSHA, j.DraftReviewSummary, j.ReviewerSession = "", "", ""
		j.Findings = nil
		j.Role, j.Stage = "reviewer", "review"
	case "restart-task":
		return c.restartTask(cmd.ID, cmd.Text)
	case "blocked-reminders":
		if cmd.Text != "true" && cmd.Text != "false" {
			return fmt.Errorf("blocked reminders setting must be true or false")
		}
		return c.setBlockedReminders(cmd.Text == "true")
	case "delete-task":
		return c.deleteCompletedTask(cmd.ID)
	case "environment-delete":
		return c.deleteEnvironment(cmd.ID)
	case "environment-update":
		return c.updateEnvironment(cmd.ID, cmd.Environment, cmd.Patch)
	case "environment-create":
		return c.createEnvironment(cmd.Environment)
	case "environment-switch":
		return c.switchEnvironment(cmd.ID)
	case "github-login":
		if !c.workersIdle() {
			return fmt.Errorf("wait for active workers before signing in")
		}
		if c.Login == nil {
			return fmt.Errorf("GitHub login unavailable")
		}
		return c.Login.Start()
	case "github-login-cancel":
		if c.Login != nil {
			c.Login.Cancel()
		}
		return nil
	case "check":
		c.State.BoardCheckRequested = true
	case "pause":
		c.State.Paused = true
	case "resume":
		c.State.Paused = false
	case "config":
		if _, err := c.validatedPanelConfig(cmd.Patch); err != nil {
			return err
		}
		c.State.PendingConfig = cmd.Patch
	case "disable-fix-limit", "enable-fix-limit":
		j := c.State.Jobs[cmd.ID]
		if j == nil || j.ID == "manager" || j.External || j.ClosedPR || j.BoardCompleted || j.Stage == "closed" || j.Stage == "completed" {
			return fmt.Errorf("an open system-owned task is required")
		}
		j.FixLimitDisabled = cmd.Action == "disable-fix-limit"
		if !j.FixLimitDisabled {
			// Re-enabling starts a fresh bounded correction cycle.
			j.Fixes = 0
		} else if j.Stage == "waiting" && j.Role == "executor" && j.QuestionOrigin == "system" && strings.HasPrefix(j.Question, "The automatic fix limit has been reached.") {
			j.Stage = "queued"
			j.Question = ""
			j.QuestionMessage = 0
			j.QuestionOrigin = ""
			j.RetryAt = time.Time{}
			j.LastError = ""
		}
	case "feedback":
		j := c.State.Jobs[cmd.ID]
		if j == nil || strings.TrimSpace(cmd.Text) == "" {
			return fmt.Errorf("a known reviewed task and feedback text are required")
		}
		reply := &TGMessage{Text: "Review complete: no issues found.\n" + j.Title + "\n" + j.PRURL + "\n\n"}
		for _, id := range j.CompletionMessages {
			if id != 0 {
				reply.ID = id
				break
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		handled, acknowledgment, err := c.completionFeedback(ctx, &TGMessage{Text: cmd.Text, Reply: reply})
		if err != nil {
			return err
		}
		if !handled {
			return fmt.Errorf("review completion notification unavailable for this task")
		}
		c.panelEvent("feedback", cmd.ID, acknowledgment)
		return nil
	case "retry", "answer":
		j := c.State.Jobs[cmd.ID]
		if j == nil || j.ClosedPR || j.BoardCompleted {
			return fmt.Errorf("task unavailable")
		}
		if j.Stage == "running" || j.Stage == "publishing" {
			return fmt.Errorf("worker already active")
		}
		if j.Stage != "waiting" && j.Stage != "queued" && j.Stage != "review" {
			return fmt.Errorf("only waiting or queued tasks can be retried")
		}
		if cmd.Action == "answer" {
			if strings.TrimSpace(cmd.Text) == "" {
				return fmt.Errorf("answer required")
			}
			j.Clarifications = append(j.Clarifications, Clarification{Role: j.Role, Origin: j.QuestionOrigin, Question: j.Question, Answer: cmd.Text, At: time.Now().UTC()})
			j.Answer = cmd.Text
		} else if j.Stage == "waiting" && j.QuestionOrigin == "agent" {
			return fmt.Errorf("this task needs an answer, not an empty retry")
		}
		renewFixBudget(j)
		j.Question = ""
		j.QuestionMessage = 0
		j.RetryAt = time.Time{}
		j.RateLimited = false
		if j.LastError == stallRetryMessage {
			j.LastError = ""
		}
		j.StallRetries = 0
		j.NetworkRetries = 0
		j.ModelBusyRetries = 0
		j.InvalidResultRetries = 0
		j.Stage = "queued"
		if j.Role == "reviewer" {
			j.Stage = "review"
		}
		if j.Role == "publisher" {
			j.Stage = "publish"
		}
	default:
		return fmt.Errorf("unknown action")
	}
	c.panelEvent("operator", cmd.ID, cmd.Action+" requested")
	return nil
}

var panelFields = map[string]bool{"blocked_reminders_enabled": true, "test_write_paths": true, "worker_model": true, "worker_effort": true, "fallback_model": true, "fallback_effort": true, "manager_model": true, "reviewer_model": true, "reviewer_effort": true, "other_effort": true, "max_workers": true, "max_fix_rounds": true, "run_timeout_minutes": true, "review_timeout_minutes": true, "manager_interval_seconds": true, "auto_continue_task_branches": true}

func (c *Controller) validatedPanelConfig(patch map[string]json.RawMessage) (Config, error) {
	b, _ := json.Marshal(c.C)
	var values map[string]json.RawMessage
	json.Unmarshal(b, &values)
	for k, v := range patch {
		if !panelFields[k] {
			return Config{}, fmt.Errorf("configuration field %s is not editable here", k)
		}
		values[k] = v
	}
	b, _ = json.Marshal(values)
	path := c.ConfigPath + ".validate"
	if err := os.WriteFile(path, b, 0600); err != nil {
		return Config{}, err
	}
	defer os.Remove(path)
	next, err := LoadConfig(path)
	var typeError *json.UnmarshalTypeError
	if errors.As(err, &typeError) && typeError.Field == "test_write_paths" {
		return Config{}, fmt.Errorf("test_write_paths must be a list of workspace-relative paths (one per line in Configuration)")
	}
	return next, err
}
func (c *Controller) applyPendingConfig(ctx context.Context) {
	if len(c.State.PendingConfig) == 0 {
		return
	}
	for _, j := range c.State.Jobs {
		if j.Stage == "running" || j.Stage == "publishing" {
			return
		}
	}
	next, err := c.validatedPanelConfig(c.State.PendingConfig)
	if err == nil {
		var b []byte
		b, err = json.MarshalIndent(next, "", "  ")
		if err == nil {
			err = os.WriteFile(c.ConfigPath+".tmp", b, 0600)
		}
		if err == nil {
			err = os.Rename(c.ConfigPath+".tmp", c.ConfigPath)
		}
	}
	if err != nil {
		c.reportPanelIssue(ctx, "Configuration update", err)
		return
	}
	if err := c.saveProfileConfiguration(next); err != nil {
		c.reportPanelIssue(ctx, "Environment configuration persistence", err)
		return
	}
	c.C = next
	c.Runner.C = next
	c.API.C = next
	c.State.PendingConfig = nil
	c.panelEvent("configuration", "", "Configuration applied while workers idle")
}
