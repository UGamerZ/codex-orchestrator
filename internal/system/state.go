package system

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
)

// Windows readers can briefly prevent replacement of an open state file.
// Serialize the controller's readers with the final rename, then retry locks
// held by other processes without overwriting the last complete state.
var stateFileMu sync.RWMutex

func readStateFile(dir string) ([]byte, error) {
	stateFileMu.RLock()
	defer stateFileMu.RUnlock()
	return os.ReadFile(filepath.Join(dir, "state.json"))
}

func replaceStateFile(tmp, path string) error {
	const (
		accessDenied     = syscall.Errno(5)
		sharingViolation = syscall.Errno(32)
		lockViolation    = syscall.Errno(33)
	)
	for delay := 25 * time.Millisecond; ; delay *= 2 {
		stateFileMu.Lock()
		err := os.Rename(tmp, path)
		stateFileMu.Unlock()
		if runtime.GOOS != "windows" || delay > 800*time.Millisecond ||
			!(errors.Is(err, accessDenied) || errors.Is(err, sharingViolation) || errors.Is(err, lockViolation)) {
			return err
		}
		time.Sleep(delay)
	}
}

type Job struct {
	ProjectStudy             bool              `json:"-"` // Internal read-only orientation, never persisted as a task.
	AddedAt                  time.Time         `json:"added_at,omitempty"`
	UpdatedAt                time.Time         `json:"updated_at,omitempty"`
	RateLimited              bool              `json:"rate_limited,omitempty"`
	MergedCopiesCleanedAt    time.Time         `json:"merged_copies_cleaned_at,omitempty"`
	CompletedCopiesCleanedAt time.Time         `json:"completed_copies_cleaned_at,omitempty"`
	QuestionReminderRoot     int64             `json:"question_reminder_root,omitempty"`
	QuestionReminders        []int64           `json:"question_reminders,omitempty"`
	Checklists               []TaskChecklist   `json:"checklists,omitempty"`
	GitHubFeedbackSeen       map[string]string `json:"github_feedback_seen,omitempty"`
	NetworkRetries           int               `json:"network_retries,omitempty"`
	BoardCompleted           bool              `json:"board_completed,omitempty"`
	DataGuardVersion         int               `json:"data_guard_version,omitempty"`
	DataGuardRetries         int               `json:"data_guard_retries,omitempty"`
	ReviewRefWaiting         bool              `json:"review_ref_waiting,omitempty"`
	BlockedReminder          time.Time         `json:"blocked_reminder,omitempty"`
	SystemCreated            bool              `json:"system_created,omitempty"`
	StallRetries             int               `json:"stall_retries,omitempty"`
	RunStartedAt             time.Time         `json:"run_started_at,omitempty"`
	CompletionMessages       []int64           `json:"completion_messages,omitempty"`
	FeedbackPending          bool              `json:"feedback_pending,omitempty"`
	InvalidResultRetries     int               `json:"invalid_result_retries,omitempty"`
	ModelBusyRetries         int               `json:"model_busy_retries,omitempty"`
	ReviewPolicyVersion      int               `json:"review_policy_version,omitempty"`
	CommitTitle              string            `json:"commit_title,omitempty"`
	Clarifications           []Clarification   `json:"clarifications,omitempty"`
	QuestionOrigin           string            `json:"question_origin,omitempty"`
	ClarificationRetries     int               `json:"clarification_retries,omitempty"`
	LastError                string            `json:"last_error,omitempty"`
	ID                       string            `json:"id"`
	Card                     string            `json:"card,omitempty"`
	Title                    string            `json:"title"`
	Description              string            `json:"description"`
	Branch                   string            `json:"branch"`
	BaseSHA                  string            `json:"base_sha"`
	Head                     string            `json:"head"`
	DraftSHA                 string            `json:"draft_sha,omitempty"`
	ApprovedDraftSHA         string            `json:"approved_draft_sha,omitempty"`
	DraftReviewSummary       string            `json:"draft_review_summary,omitempty"`
	PR                       int               `json:"pr"`
	PRURL                    string            `json:"pr_url"`
	External                 bool              `json:"external"`
	Stage                    string            `json:"stage"`
	Session                  string            `json:"session"`
	ExecutorSession          string            `json:"executor_session"`
	ReviewerSession          string            `json:"reviewer_session"`
	Role                     string            `json:"role"`
	Question                 string            `json:"question"`
	QuestionMessage          int64             `json:"question_message"`
	Answer                   string            `json:"answer"`
	Summary                  string            `json:"summary"`
	Findings                 []string          `json:"findings"`
	Fixes                    int               `json:"fixes"`
	FixLimitDisabled         bool              `json:"fix_limit_disabled,omitempty"`
	RetryAt                  time.Time         `json:"retry_at"`
	Fallback                 bool              `json:"fallback"`
	NotifiedHead             string            `json:"notified_head"`
	ReviewedHead             string            `json:"reviewed_head"`
	DoneMoved                bool              `json:"done_moved"`
	ClosedPR                 bool              `json:"closed_pr"`
}
type Clarification struct {
	Role     string    `json:"role"`
	Origin   string    `json:"origin,omitempty"`
	Question string    `json:"question"`
	Answer   string    `json:"answer"`
	At       time.Time `json:"at"`
}
type State struct {
	jobSnapshots           map[string][32]byte
	LastGitHubFeedbackPoll time.Time                  `json:"last_github_feedback_poll,omitempty"`
	Paused                 bool                       `json:"paused"`
	Events                 []PanelEvent               `json:"events,omitempty"`
	IssueWarnings          map[string]time.Time       `json:"issue_warnings,omitempty"`
	PendingConfig          map[string]json.RawMessage `json:"pending_config,omitempty"`
	BoardCheckAfterDone    bool                       `json:"board_check_after_done,omitempty"`
	BoardCheckRequested    bool                       `json:"board_check_requested,omitempty"`
	Jobs                   map[string]*Job            `json:"jobs"`
	TelegramOffset         int64                      `json:"telegram_offset"`
	LastManager            time.Time                  `json:"last_manager"`
	Pending                []*Job                     `json:"pending"`
}

func LoadState(dir string) (*State, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	s := &State{Jobs: map[string]*Job{}}
	b, e := readStateFile(dir)
	if os.IsNotExist(e) {
		return s, nil
	}
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal(b, s); e != nil {
		return nil, e
	}
	if s.Jobs == nil {
		return nil, fmt.Errorf("invalid saved jobs")
	}
	s.jobSnapshots = map[string][32]byte{}
	for id, j := range s.Jobs {
		if j.UpdatedAt.IsZero() {
			j.UpdatedAt = j.AddedAt
			if j.RunStartedAt.After(j.UpdatedAt) {
				j.UpdatedAt = j.RunStartedAt
			}
			for _, reply := range j.Clarifications {
				if reply.At.After(j.UpdatedAt) {
					j.UpdatedAt = reply.At
				}
			}
			for _, event := range s.Events {
				if event.Task == id && event.Kind != "cleanup" && event.Kind != "notification-error" && event.At.After(j.UpdatedAt) {
					j.UpdatedAt = event.At
				}
			}
		}
		s.jobSnapshots[id] = taskSnapshot(j)
	}
	// Never rerun a potentially live container after a controller crash. Ask the owner.
	for _, j := range s.Jobs {
		if j.BoardCompleted {
			j.Stage = "completed"
			continue
		}
		if j.Stage == "running" || j.Stage == "publishing" {
			j.Stage = "waiting"
			j.Question = interruptedQuestion
			j.QuestionMessage = 0
		}
	}
	return s, nil
}
func (s *State) Save(dir string) error {
	if s.jobSnapshots == nil {
		s.jobSnapshots = map[string][32]byte{}
	}
	for id, j := range s.Jobs {
		snapshot := taskSnapshot(j)
		if previous, exists := s.jobSnapshots[id]; !exists || previous != snapshot {
			j.UpdatedAt = time.Now().UTC()
			s.jobSnapshots[id] = snapshot
		}
	}
	for id := range s.jobSnapshots {
		if s.Jobs[id] == nil {
			delete(s.jobSnapshots, id)
		}
	}
	b, e := json.MarshalIndent(s, "", "  ")
	if e != nil {
		return e
	}
	p := filepath.Join(dir, "state.json")
	if e = os.WriteFile(p+".tmp", b, 0600); e != nil {
		return e
	}
	return replaceStateFile(p+".tmp", p)
}

func taskSnapshot(j *Job) [32]byte {
	copy := *j
	copy.UpdatedAt = time.Time{}
	// Polling bookkeeping and local copy cleanup are not changes to task work.
	copy.GitHubFeedbackSeen = nil
	copy.BlockedReminder = time.Time{}
	copy.QuestionReminders = nil
	copy.CompletedCopiesCleanedAt = time.Time{}
	copy.MergedCopiesCleanedAt = time.Time{}
	b, _ := json.Marshal(copy)
	return sha256.Sum256(b)
}
