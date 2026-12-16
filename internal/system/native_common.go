package system

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"codex-orchestrator/internal/broker"
)

// Parallel controllers keep sibling jobs so the shared sandbox group's ACLs
// don't deny traversal to an active peer. Each profile owns its own job names.
func nativeJobsDir(c Config) string {
	root := c.NativeRoot
	if c.NativeSharedJobs {
		root = filepath.Dir(nativeProvisioningRoot(c))
	}
	return filepath.Join(root, "jobs")
}

func nativeJobDir(c Config, id string) string {
	if c.NativeSharedJobs {
		sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(c.NativeRoot))))
		id = fmt.Sprintf("%x.%s", sum[:8], id)
	}
	return filepath.Join(nativeJobsDir(c), id)
}

func (r *Runner) nativePaths(id string) (broker.Paths, error) {
	if !safeID.MatchString(id) || r.C.NativeRoot == "" {
		return broker.Paths{}, fmt.Errorf("invalid native task root")
	}
	jobs, e := filepath.Abs(nativeJobsDir(r.C))
	if e != nil {
		return broker.Paths{}, e
	}
	base := filepath.Join(jobs, filepath.Base(nativeJobDir(r.C, id)))
	for _, p := range []string{filepath.Dir(jobs), jobs, base} {
		if info, e := os.Lstat(p); e == nil && info.Mode()&os.ModeSymlink != 0 {
			return broker.Paths{}, fmt.Errorf("native root cannot contain a reparse point")
		}
	}
	p := broker.Paths{Workspace: filepath.Join(base, "workspace"), Publish: filepath.Join(base, "private", "publish"), Review: filepath.Join(base, "workspace", broker.ReviewDirectory)}
	for _, v := range []string{p.Workspace, p.Publish, p.Review} {
		rel, e := filepath.Rel(jobs, v)
		if e != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return broker.Paths{}, fmt.Errorf("native path escapes configured root")
		}
		if info, e := os.Lstat(v); e == nil && info.Mode()&os.ModeSymlink != 0 {
			return broker.Paths{}, fmt.Errorf("task path is a reparse point")
		}
	}
	return p, nil
}
func (r *Runner) nativeBroker(ctx context.Context, j *Job, operation string) (broker.Result, error) {
	p, e := r.nativePaths(j.ID)
	if e != nil {
		return broker.Result{}, e
	}
	for _, dir := range []string{p.Workspace, p.Publish, p.Review} {
		if e = os.MkdirAll(dir, 0700); e != nil {
			return broker.Result{}, e
		}
	}
	var token []byte
	if r.C.ProjectMode != "local" {
		token, e = accountToken(ctx, r.C)
	}
	if e != nil {
		return broker.Result{}, fmt.Errorf("GitHub credential unavailable")
	}
	if operation == "publish" {
		if err := approvedDraftPublication(j); err != nil {
			return broker.Result{}, err
		}
		if err := r.verifyPublicationCard(ctx, j); err != nil {
			return broker.Result{}, err
		}
	}
	req := broker.Request{Operation: operation, Repository: r.C.Repository, Base: r.C.BaseBranch, SHA: j.BaseSHA, Branch: j.Branch, Token: strings.TrimSpace(string(token)), Message: publicationTitle(j)}
	req.ExpectedHead = j.Head
	req.ReviewCorrections = len(j.Findings) > 0
	if operation == "publish" {
		req.ReviewedSHA = j.DraftSHA
	}
	req.AdoptTaskHead = operation == "prepare" && r.C.AutoContinueTasks && systemCreatedTask(j) && !j.External && j.Head != ""
	if req.AdoptTaskHead {
		req.SHA = j.Head
		req.PR = j.PR
	}
	req.AllowWorkflowEdits = workflowApproved(j)
	if operation == "context" {
		req.Assets, e = r.API.TaskAssets(ctx, j)
		if e != nil {
			return broker.Result{}, e
		}
	}
	if operation == "prepare" && j.External {
		req.SHA = j.Head
		req.PR = j.PR
	}
	if operation == "review" {
		req.TestWritePaths = r.C.TestWritePaths
		req.SHA = j.Head
		if j.DraftSHA != "" {
			req.SHA, req.ReviewCheckpoint = j.DraftSHA, true
		}
		req.PR = j.PR
		req.Message = j.Title + "\n" + taskDescription(j)
	}
	if e = r.localRequest(ctx, &req); e != nil {
		return broker.Result{}, e
	}
	result, e := broker.Execute(ctx, req, p)
	if e == nil {
		e = r.acceptLocal(ctx, j, operation, &result)
	}
	return result, e
}

// This Codex Windows implementation requires root read as a baseline. Deny known
// non-runtime top-level trees and then reopen only the current task and tool paths.
// A deny on the entire job store is reopened only for this workspace and its scratch dir.
func nativePolicyArgs(c Config, workspace, home, role string) []string {
	access := "read"
	if role == "executor" {
		access = "write"
	}
	fs := map[string]string{":root": "read", c.NativeRoot: "deny", c.StateDir: "deny", c.AuthFile: "deny", home: "deny", workspace: access, filepath.Join(home, "scratch"): "write", filepath.Dir(c.CodexPath): "read"}
	if c.LocalRepository != "" {
		fs[c.LocalRepository] = "deny"
	}
	fs[filepath.Join(workspace, broker.ReviewDirectory)] = "read"
	fs[nativeTaskTools(home)] = "read"
	if role == "reviewer" {
		if roots, err := broker.ReviewTestWriteRoots(workspace, c.TestWritePaths); err == nil {
			for _, root := range roots {
				fs[root] = "write"
			}
		}
	}
	if _, err := os.Stat(filepath.Join(nativeTaskTools(home), "php", "php.exe")); err == nil {
		fs[nativePHPTemp(home)] = "write"
	}
	if runtime.GOOS == "windows" {
		for drive := 'C'; drive <= 'Z'; drive++ {
			root := string(drive) + ":\\"
			entries, e := os.ReadDir(root)
			if e != nil {
				continue
			}
			for _, entry := range entries {
				name := strings.ToLower(entry.Name())
				if name == "windows" || name == "program files" || name == "program files (x86)" || name == "$recycle.bin" || name == "system volume information" {
					continue
				}
				if !entry.IsDir() {
					file, e := os.Open(filepath.Join(root, entry.Name()))
					if e != nil {
						continue
					}
					file.Close()
				}
				fs[filepath.Join(root, entry.Name())] = "deny"
			}
		}
	}
	if ownerHome, e := os.UserHomeDir(); e == nil {
		fs[ownerHome] = "deny"
	}
	if systemRoot := os.Getenv("SystemRoot"); systemRoot != "" {
		fs[systemRoot] = "read"
	}
	if runtime.GOOS == "windows" {
		// PHP realpath/chdir must inspect ancestor directories. Reopen the path
		// to this workspace, protecting sibling private state and unrelated host
		// trees without denying another running task's directory traversal.
		child := filepath.Clean(workspace)
		for parent := filepath.Dir(child); parent != filepath.Dir(parent); parent = filepath.Dir(child) {
			fs[parent] = "read"
			entries, err := os.ReadDir(parent)
			if err == nil {
				for _, entry := range entries {
					if entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
						continue
					}
					path := filepath.Join(parent, entry.Name())
					if !strings.EqualFold(path, child) {
						if strings.EqualFold(parent, nativeJobsDir(c)) && entry.IsDir() {
							// Deny ACLs apply to the shared Windows sandbox group. Denying
							// a sibling task root breaks its PHP realpath/chdir while it
							// runs in parallel. Protect its private state instead; task
							// directories are not a hostile-agent security boundary.
							fs[filepath.Join(path, "private")] = "deny"
							continue
						}
						if !nativeCanSetACL(path) {
							continue // Windows-owned paths retain their existing OS ACL.
						}
						if entry.IsDir() {
							if _, readErr := os.ReadDir(path); os.IsPermission(readErr) {
								continue // Already inaccessible OS-owned directory.
							}
						}
						if _, exists := fs[path]; !exists {
							fs[path] = "deny"
						}
					}
				}
			}
			child = parent
		}
	}
	// Explicit runtime tools, never the whole XAMPP directory or GitHub credential store.
	for _, program := range []string{"git", "php"} {
		if p, e := exec.LookPath(program); e == nil {
			fs[filepath.Dir(p)] = "read"
		}
	}
	entries := []string{}
	for k, v := range fs {
		entries = append(entries, strconv.Quote(filepath.ToSlash(k))+"="+strconv.Quote(v))
	}
	return []string{"-c", "default_permissions=\"orchestrator\"", "-c", "permissions.orchestrator.filesystem={" + strings.Join(entries, ",") + "}", "-c", "permissions.orchestrator.network.enabled=false", "-c", "approval_policy=\"never\"", "-c", "windows.sandbox=\"elevated\"", "-c", "windows.sandbox_private_desktop=true", "-c", "cli_auth_credentials_store=\"file\""}
}
func nativeEnvironment(home string) []string {
	// Do not inherit a service's tokens, proxy settings, Git configuration or credentials.
	env := []string{}
	for _, key := range []string{"PATH", "SystemRoot", "WINDIR", "COMSPEC", "PATHEXT", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "ProgramFiles", "ProgramData"} {
		if value := os.Getenv(key); value != "" {
			env = append(env, key+"="+value)
		}
	}
	scratch := filepath.Join(home, "scratch")
	return append(env, "CODEX_HOME="+home, "TEMP="+scratch, "TMP="+scratch)
}
func nativePrompt(prompt, workspace, review string) string {
	prompt = strings.ReplaceAll(prompt, "/workspace", workspace)
	prompt = strings.ReplaceAll(prompt, "/review-input", review)
	return "Windows sandbox: use quoted absolute paths even when the tool sets a working directory. Use git -C, rg with an absolute path, and Get-Content -LiteralPath. Retry with the absolute path before reporting a missing file. Current workspace: " + workspace + ".\n\n" + prompt
}
func psQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }

var nativeAuthMu sync.Mutex

func prepareNativeAuth(source, home string) error {
	nativeAuthMu.Lock()
	defer nativeAuthMu.Unlock()
	b, e := os.ReadFile(source)
	if e != nil {
		return fmt.Errorf("Codex authentication unavailable")
	}
	var auth map[string]json.RawMessage
	if e = json.Unmarshal(b, &auth); e != nil {
		return e
	}
	// CLI token metadata can contain structured objects (oauth_provenance).
	// Validate the required token without assuming every metadata value is text.
	var tokens struct {
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(auth["tokens"], &tokens) != nil || tokens.AccessToken == "" {
		return fmt.Errorf("ChatGPT login required")
	}
	clean := map[string]json.RawMessage{}
	for _, k := range []string{"auth_mode", "tokens", "last_refresh"} {
		if value := auth[k]; len(value) > 0 {
			clean[k] = value
		}
	}
	b, e = json.Marshal(clean)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Join(home, "scratch"), 0700); e != nil {
		return e
	}
	if info, e := os.Lstat(filepath.Join(home, "auth.json")); e == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("auth file is a reparse point")
	}
	runtimePath := filepath.Join(home, "auth.json")
	// Keep the CLI's newer private refresh only for the explicitly configured account.
	if existing, err := os.ReadFile(runtimePath); err == nil && newerNativeAuth(b, existing) {
		return nil
	}
	return writePrivateJSON(runtimePath, clean)
}

var disabledNativeFeatures = []string{"apps", "plugins", "remote_plugin", "hooks", "multi_agent", "multi_agent_v2", "computer_use", "browser_use", "browser_use_external", "in_app_browser", "daemon_auto_start", "workspace_dependencies", "skill_mcp_dependency_install", "skill_search", "image_generation", "tool_suggest", "auth_elicitation", "windows_sandbox_service"}

func nativeExecArgs(c Config, j Job, role, workspace, home, result, schema string) []string {
	args := []string{"exec"}
	if j.Session != "" {
		args = append(args, "resume")
	}
	args = append(args, "--ignore-user-config", "--ignore-rules", "--skip-git-repo-check", "--json")
	args = append(args, nativePolicyArgs(c, workspace, home, role)...)
	for _, feature := range disabledNativeFeatures {
		args = append(args, "--disable", feature)
	}
	model, effort := c.WorkerModel, c.WorkerEffort
	if role == "reviewer" {
		model, effort = c.ReviewerModel, reviewerEffort(c)
	}
	if role == "manager" {
		model, effort = c.ManagerModel, c.OtherEffort
	}
	if role == "executor" && j.Fallback {
		model, effort = c.FallbackModel, c.FallbackEffort
	}
	args = append(args, "-c", "web_search=\"live\"", "-c", "model_reasoning_effort="+strconv.Quote(effort), "--model", model, "--output-schema", schema, "--output-last-message", result)
	if j.Session != "" {
		args = append(args, j.Session)
	}
	return append(args, "-")
}

// A changed source account replaces the cache, regardless of refresh date.
func newerNativeAuth(source, existing []byte) bool {
	type login struct {
		Tokens struct {
			Account string `json:"account_id"`
			Access  string `json:"access_token"`
		} `json:"tokens"`
		Refreshed time.Time `json:"last_refresh"`
	}
	var old, current login
	if json.Unmarshal(source, &old) != nil || json.Unmarshal(existing, &current) != nil {
		return false
	}
	return old.Tokens.Account != "" && old.Tokens.Account == current.Tokens.Account &&
		current.Tokens.Access != "" && current.Refreshed.After(old.Refreshed)
}
