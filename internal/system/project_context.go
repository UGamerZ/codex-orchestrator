package system

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const projectContextVersion = 1
const projectContextLimit = 32 << 10
const projectPromptGuideLimit = 4000
const projectContextLifetime = 30 * 24 * time.Hour

type projectContextCache struct {
	Version   int       `json:"version"`
	Identity  string    `json:"identity"`
	SourceSHA string    `json:"source_sha"`
	CreatedAt time.Time `json:"created_at"`
	Guide     string    `json:"guide"`
}

func (r *Runner) projectContextIdentity() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(r.C.Repository+"\n"+r.C.LocalRepository+"\n"+r.C.BaseBranch+"\n"+r.C.GithubUser)))
}

func (r *Runner) projectContextPath() string {
	return filepath.Join(r.C.StateDir, "project-context", r.projectContextIdentity()+".json")
}

func (r *Runner) resetProjectContext() error {
	r.projectMu.Lock()
	defer r.projectMu.Unlock()
	if r.projectStudyDone != nil {
		return fmt.Errorf("project orientation is still running")
	}
	err := os.Remove(r.projectContextPath())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (r *Runner) cachedProjectContext() (projectContextCache, bool) {
	var cache projectContextCache
	f, err := os.Open(r.projectContextPath())
	if err != nil {
		return cache, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > 2*projectContextLimit {
		return cache, false
	}
	if json.NewDecoder(f).Decode(&cache) != nil {
		return cache, false
	}
	age := time.Since(cache.CreatedAt)
	valid := cache.Version == projectContextVersion && cache.Identity == r.projectContextIdentity() && age >= 0 && age < projectContextLifetime && len(strings.TrimSpace(cache.Guide)) >= 100 && len(cache.Guide) <= projectContextLimit
	return cache, valid
}

func (r *Runner) saveProjectContext(cache projectContextCache) error {
	path := r.projectContextPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".project-context-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Single flight per environment: parallel tasks wait for one bounded read-only study.
// Cache data remains controller-owned; agents receive its content, never host access.
func (r *Runner) studyProject(ctx context.Context, j Job, run func(context.Context, Job, string, string) RunResult) (projectContextCache, *RunResult) {
	for {
		r.projectMu.Lock()
		if cache, ok := r.cachedProjectContext(); ok {
			r.projectMu.Unlock()
			return cache, nil
		}
		if done := r.projectStudyDone; done != nil {
			r.projectMu.Unlock()
			select {
			case <-done:
				continue
			case <-ctx.Done():
				return projectContextCache{}, &RunResult{Err: ctx.Err(), TimedOut: true}
			}
		}
		r.projectStudyDone = make(chan struct{})
		r.projectMu.Unlock()
		break
	}
	defer func() { r.projectMu.Lock(); close(r.projectStudyDone); r.projectStudyDone = nil; r.projectMu.Unlock() }()
	study := j
	study.ProjectStudy = true
	study.Session, study.ExecutorSession, study.ReviewerSession = "", "", ""
	study.Findings = nil
	study.Title, study.Description, study.Answer = "Study project conventions", "", ""
	studyCtx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	result := run(studyCtx, study, "reviewer", projectStudyPrompt(r.C, j.BaseSHA))
	if result.Err != nil || result.Verdict.Status == "question" || result.Verdict.Status == "blocked" {
		return projectContextCache{}, &result
	}
	guide := strings.TrimSpace(result.Verdict.Summary)
	if result.Verdict.Status != "passed" || len(guide) < 100 || len(guide) > projectContextLimit {
		return projectContextCache{}, &RunResult{Err: fmt.Errorf("project orientation returned no usable bounded guide")}
	}
	cache := projectContextCache{Version: projectContextVersion, Identity: r.projectContextIdentity(), SourceSHA: j.BaseSHA, CreatedAt: time.Now().UTC(), Guide: guide}
	if err := r.saveProjectContext(cache); err != nil {
		return cache, &RunResult{Err: fmt.Errorf("could not save environment project context: %w", err)}
	}
	return cache, nil
}

func (r *Runner) withProjectContext(ctx context.Context, j Job, role, prompt string) (string, *RunResult) {
	cache, ok := r.cachedProjectContext()
	if !ok && role == "executor" {
		var failure *RunResult
		cache, failure = r.studyProject(ctx, j, r.RunContext)
		if failure != nil {
			return prompt, failure
		}
		ok = true
	}
	if ok {
		prompt += "\nCached project guide. Current instructions and actual code override stale cache statements.\n" + clip(cache.Guide, projectPromptGuideLimit) + "\n"
	}
	return prompt, nil
}

func projectStudyPrompt(c Config, sha string) string {
	return dataPreservationPolicy + projectScopePolicy + "Perform read-only project orientation BEFORE development. Inspect baseline " + sha + " of " + c.BaseBranch + ", using read-only refs if the workspace has task edits. Summarize entry points, architecture, code patterns, validation commands and exclusions. Put the most useful paths and project rules first. Exclude task details, speculation and sensitive data. Do not run code, tests, installers or network requests. Return status=passed and put the guide in summary, at most " + fmt.Sprint(projectPromptGuideLimit) + " characters. Leave findings, commit_title and question empty.\n"
}
