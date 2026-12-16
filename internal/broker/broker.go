// Package broker runs only in the trusted controller or Git service container.
// It never executes project code or a command supplied by an agent.
package broker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

type Request struct {
	ReviewedSHA        string
	ReviewCheckpoint   bool
	ReviewCorrections  bool
	TestWritePaths     []string
	AdoptTaskHead      bool
	AllowWorkflowEdits bool
	Assets             []Asset
	ExpectedHead       string
	Local              bool
	Bundle             []byte
	Operation          string
	Repository         string
	Base               string
	SHA                string
	Branch             string
	Token              string
	Message            string
	PR                 int
}
type Result struct {
	Files          []string `json:"files,omitempty"`
	Bundle         []byte   `json:"bundle,omitempty"`
	SHA            string   `json:"sha"`
	Changed        bool     `json:"changed"`
	CorrectionBase string   `json:"correction_base,omitempty"`
}
type Paths struct{ Workspace, Publish, Review string }

const ReviewDirectory = ".orchestrator-review"

func Execute(ctx context.Context, r Request, p Paths) (Result, error) {
	var out Result
	var b bytes.Buffer
	e := execute(ctx, r, p, &b)
	if e != nil {
		return out, e
	}
	e = json.Unmarshal(b.Bytes(), &out)
	return out, e
}

func Run() error {
	var r Request
	if e := json.NewDecoder(io.LimitReader(os.Stdin, 384<<20)).Decode(&r); e != nil {
		return e
	}
	return execute(context.Background(), r, Paths{"/workspace", "/publish", "/review-input"}, os.Stdout)
}
func execute(parentContext context.Context, r Request, p Paths, output io.Writer) error {
	for _, dir := range []string{p.Workspace, p.Publish, p.Review, filepath.Join(p.Publish, "tmp"), filepath.Join(p.Publish, "disabled-hooks")} {
		if !filepath.IsAbs(dir) || filepath.Clean(dir) == filepath.VolumeName(dir)+string(filepath.Separator) {
			return fmt.Errorf("broker needs dedicated absolute directories")
		}
		if info, e := os.Lstat(dir); e == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("broker root is a reparse point")
		}
		if e := os.MkdirAll(dir, 0700); e != nil {
			return e
		}
	}
	if r.Operation != "prepare" && r.Operation != "publish" && r.Operation != "checkpoint" && r.Operation != "review" && r.Operation != "context" {
		return fmt.Errorf("operation forbidden")
	}
	if r.Branch == r.Base || r.PR < 0 {
		return fmt.Errorf("base branch publication forbidden")
	}
	if !r.Local && !regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`).MatchString(r.Repository) {
		return fmt.Errorf("invalid repository")
	}
	if !regexp.MustCompile(`^[a-f0-9]{40}$`).MatchString(r.SHA) && r.SHA != "" {
		return fmt.Errorf("invalid SHA")
	}
	if !regexp.MustCompile(`^codex/[a-z0-9-]+$`).MatchString(r.Branch) {
		return fmt.Errorf("only new codex/ branches allowed")
	}
	ctx, cancel := context.WithTimeout(parentContext, 10*time.Minute)
	defer cancel()
	// Credential and hook settings override all repository configuration.
	git := func(dir string, args ...string) ([]byte, error) {
		filePolicy := "never"
		if r.Local {
			filePolicy = "always"
		}
		return gitOutput(ctx, args[0], r.Token, func() *exec.Cmd {
			cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=" + filepath.Join(p.Publish, "disabled-hooks"), "-c", "core.autocrlf=false", "-c", "core.longpaths=true", "-c", "credential.helper=", "-c", "protocol.file.allow=" + filePolicy, "-c", "protocol.ext.allow=never"}, args...)...)
			cmd.Dir = dir
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SystemRoot=" + os.Getenv("SystemRoot"), "HOME=" + p.Publish, "TEMP=" + filepath.Join(p.Publish, "tmp"), "TMP=" + filepath.Join(p.Publish, "tmp"), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.https://github.com/.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+r.Token))}
			return cmd
		})
	}
	if e := os.MkdirAll(p.Publish, 0700); e != nil {
		return e
	}
	if r.Local {
		if len(r.Bundle) == 0 || len(r.Bundle) > 128<<20 {
			return fmt.Errorf("local project bundle missing or too large")
		}
		if e := os.WriteFile(filepath.Join(p.Publish, "source.bundle"), r.Bundle, 0600); e != nil {
			return e
		}
	}
	if _, e := os.Stat(filepath.Join(p.Publish, "repo", ".git")); os.IsNotExist(e) {
		source := "https://github.com/" + r.Repository + ".git"
		if r.Local {
			source = filepath.Join(p.Publish, "source.bundle")
		}
		if _, e = git(p.Publish, "clone", "--no-checkout", "--no-tags", "--single-branch", "--branch", r.Base, source, "repo"); e != nil {
			return e
		}
	}
	dir := filepath.Join(p.Publish, "repo")
	fetchHead := func() error {
		if r.ReviewCheckpoint {
			if _, err := readCheckpoint(p.Publish, r.SHA, r.Branch); err != nil {
				return err
			}
			_, err := git(dir, "cat-file", "-e", r.SHA+"^{commit}")
			return err
		}
		if r.Local {
			_, e := git(dir, "cat-file", "-e", r.SHA+"^{commit}")
			return e
		}
		ref := r.SHA
		if r.PR > 0 && !r.Local {
			ref = fmt.Sprintf("refs/pull/%d/head", r.PR)
		}
		if _, e := git(dir, "fetch", "--no-tags", "origin", ref); e != nil {
			return e
		}
		b, e := git(dir, "rev-parse", "FETCH_HEAD")
		if e != nil {
			return e
		}
		if strings.TrimSpace(string(b)) != r.SHA {
			return fmt.Errorf("PR head changed during preparation")
		}
		return nil
	}
	refspec := r.Base
	if r.Local {
		refspec = "+refs/heads/*:refs/remotes/origin/*"
	}
	if _, e := git(dir, "fetch", "--no-tags", "origin", refspec); e != nil {
		return e
	}
	if r.Operation == "review" {
		if err := PrepareReviewTestWrites(p.Workspace, r.TestWritePaths); err != nil {
			return err
		}
		if r.SHA == "" {
			return fmt.Errorf("review SHA required")
		}
		if e := fetchHead(); e != nil {
			return e
		}
		b, e := git(dir, "diff", "--no-ext-diff", "--no-textconv", "origin/"+r.Base+"..."+r.SHA, "--")
		if e != nil {
			return e
		}
		if e = os.MkdirAll(p.Review, 0755); e != nil {
			return e
		}
		if e = writeReviewFile(p.Review, "diff.patch", b); e != nil {
			return e
		}
		if e = writeReviewFile(p.Review, "description.txt", []byte(r.Message)); e != nil {
			return e
		}
		var corrections []byte
		var correctionBase string
		if r.ReviewCheckpoint && r.ReviewCorrections {
			checkpoint, err := readCheckpoint(p.Publish, r.SHA, r.Branch)
			if err != nil {
				return err
			}
			if base := checkpoint.CorrectionBase; checkpointSHA.MatchString(base) {
				if _, err := git(dir, "cat-file", "-e", base+"^{commit}"); err == nil {
					corrections, e = git(dir, "diff", "--no-ext-diff", "--no-textconv", base, r.SHA, "--")
					if e != nil {
						return e
					}
					correctionBase = base
				}
			}
		}
		if e = writeReviewFile(p.Review, "corrections.patch", corrections); e != nil {
			return e
		}
		changed, e := git(dir, "diff", "--name-only", "-z", "--no-ext-diff", "--no-textconv", "origin/"+r.Base+"..."+r.SHA, "--")
		if e != nil {
			return e
		}
		files := []string{}
		for _, file := range strings.Split(string(changed), "\x00") {
			if file != "" {
				files = append(files, file)
			}
		}
		return json.NewEncoder(output).Encode(Result{SHA: r.SHA, Files: files, CorrectionBase: correctionBase})
	}
	if r.Operation == "context" {
		if e := prepareContext(r, p, git, dir); e != nil {
			return e
		}
		return json.NewEncoder(output).Encode(Result{})
	}
	if r.Operation == "prepare" {
		if r.AdoptTaskHead {
			if r.SHA == "" || r.SHA != r.ExpectedHead {
				return fmt.Errorf("adoption needs exact task head")
			}
			var remote []byte
			var err error
			if r.Local {
				remote, err = git(dir, "rev-parse", "refs/remotes/origin/"+r.Branch)
			} else {
				remote, err = git(dir, "ls-remote", "origin", "refs/heads/"+r.Branch)
			}
			if err != nil {
				return err
			}
			fields := strings.Fields(string(remote))
			if len(fields) == 0 || fields[0] != r.SHA {
				return fmt.Errorf("task branch changed during adoption")
			}
		}
		ref := r.SHA
		if ref == "" {
			ref = "origin/" + r.Base
		}
		if r.SHA != "" {
			if e := fetchHead(); e != nil {
				return e
			}
		}
		if _, e := git(dir, "checkout", "--detach", ref); e != nil {
			return e
		}
		b, e := git(dir, "rev-parse", "HEAD")
		if e != nil {
			return e
		}
		sha := strings.TrimSpace(string(b))
		// git archive exposes tracked content, never Git credentials or controller files.
		b, e = git(dir, "archive", "HEAD")
		if e != nil {
			return e
		}
		entries, e := os.ReadDir(p.Workspace)
		if e != nil {
			return e
		}
		for _, ent := range entries {
			if e = os.RemoveAll(filepath.Join(p.Workspace, ent.Name())); e != nil {
				return e
			}
		}
		if e = extract(b, p.Workspace); e != nil {
			return e
		}
		if _, e = git(p.Workspace, "init"); e != nil {
			return e
		}
		// Persist for the executor's own Git reads as well as trusted staging.
		if _, e = git(p.Workspace, "config", "--local", "core.longpaths", "true"); e != nil {
			return e
		}
		if _, e = git(p.Workspace, "checkout", "-b", r.Branch); e != nil {
			return e
		}
		if _, e = git(p.Workspace, "add", "--all"); e != nil {
			return e
		}
		if _, e = git(p.Workspace, "-c", "user.name=Codex Baseline", "-c", "user.email=codex-baseline@users.noreply.github.com", "commit", "--allow-empty", "-m", "Local task baseline"); e != nil {
			return e
		}
		if runtime.GOOS != "windows" {
			if e = os.Chown(p.Workspace, 1000, 1000); e != nil {
				return e
			}
			if e = filepath.WalkDir(p.Workspace, func(p string, d os.DirEntry, e error) error {
				if e != nil {
					return e
				}
				return os.Lchown(p, 1000, 1000)
			}); e != nil {
				return e
			}
		}
		if r.AdoptTaskHead {
			if e := os.WriteFile(filepath.Join(p.Publish, "last-head"), []byte(sha), 0600); e != nil {
				return e
			}
		}
		return json.NewEncoder(output).Encode(Result{SHA: sha})
	}
	if r.Operation != "publish" && r.Operation != "checkpoint" {
		return fmt.Errorf("operation forbidden")
	}
	if r.SHA == "" {
		return fmt.Errorf("baseline SHA required")
	}
	if !r.Local {
		if _, e := git(dir, "fetch", "--no-tags", "origin", r.SHA); e != nil {
			return e
		}
	}
	prior, _ := os.ReadFile(filepath.Join(p.Publish, "last-head"))
	normalizeLF := true
	if r.ReviewedSHA != "" {
		checkpoint, err := readCheckpoint(p.Publish, r.ReviewedSHA, r.Branch)
		if err != nil {
			return err
		}
		priorSHA := strings.TrimSpace(string(prior))
		if checkpoint.ExpectedHead != r.ExpectedHead || checkpoint.Baseline != r.SHA || (priorSHA != r.ExpectedHead && priorSHA != r.ReviewedSHA) {
			return fmt.Errorf("reviewed checkpoint publication context changed")
		}
		normalizeLF = checkpoint.NormalizeLF
	}
	if r.Local {
		prior, _ = git(dir, "rev-parse", "--verify", "refs/remotes/origin/"+r.Branch)
		if strings.TrimSpace(string(prior)) != r.ExpectedHead && (r.ReviewedSHA == "" || strings.TrimSpace(string(prior)) != r.ReviewedSHA) {
			return fmt.Errorf("local branch changed outside system")
		}
	}
	parent := r.SHA
	if len(prior) > 0 {
		parent = strings.TrimSpace(string(prior))
		if !regexp.MustCompile(`^[a-f0-9]{40}$`).MatchString(parent) {
			return fmt.Errorf("invalid trusted publication head")
		}
	}
	if _, e := git(dir, "checkout", "-B", r.Branch, parent); e != nil {
		return e
	}
	// The trusted publisher copies the tree into its own repository. Agent .git is ignored.
	baselineArchive, e := git(dir, "archive", "HEAD")
	if e != nil {
		return e
	}
	allowedLinks, e := archiveLinks(baselineArchive)
	if e != nil {
		return e
	}
	baselineTree, e := git(dir, "ls-tree", "-r", "-z", "HEAD")
	if e != nil {
		return e
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return e
	}
	for _, ent := range entries {
		if ent.Name() != ".git" {
			if e = os.RemoveAll(filepath.Join(dir, ent.Name())); e != nil {
				return e
			}
		}
	}
	if e = copyTree(p.Workspace, dir, allowedLinks); e != nil {
		return e
	}
	if normalizeLF {
		// A failed publication can leave staged edits in the trusted checkout.
		if _, err := git(dir, "read-tree", "HEAD"); err != nil {
			return err
		}
		eolStatus, err := git(dir, "ls-files", "--eol", "-z")
		if err != nil {
			return err
		}
		if err = restoreTrackedLF(dir, eolStatus); err != nil {
			return err
		}
	}
	if _, e = git(dir, "add", "--all"); e != nil {
		return e
	}
	// Preserve original Git link blobs, including slash spelling on Windows.
	for _, entry := range strings.Split(string(baselineTree), "\x00") {
		fields := strings.SplitN(entry, "\t", 2)
		if len(fields) != 2 {
			continue
		}
		meta := strings.Fields(fields[0])
		if len(meta) != 3 || meta[0] != "120000" {
			continue
		}
		if info, err := os.Lstat(filepath.Join(p.Workspace, filepath.FromSlash(fields[1]))); err == nil && info.Mode()&os.ModeSymlink != 0 {
			if _, e = git(dir, "update-index", "--cacheinfo", "120000,"+meta[2]+","+fields[1]); e != nil {
				return e
			}
		}
	}
	b, e := git(dir, "diff", "--cached", "--name-only")
	if e != nil {
		return e
	}
	if len(b) == 0 && r.ReviewedSHA == "" {
		if r.Operation == "checkpoint" {
			checkpoint := checkpointForRequest(p.Publish, r)
			checkpoint.SHA = parent
			if err := writeCheckpoint(p.Publish, checkpoint); err != nil {
				return err
			}
		}
		return json.NewEncoder(output).Encode(Result{SHA: parent, Changed: false})
	}
	// Reject destructive SQL before committing, pushing, or exporting a local bundle.
	// CRLF/LF conversion must not turn unchanged legacy SQL into new operations.
	dataDiff, e := git(dir, "diff", "--cached", "--no-ext-diff", "--no-textconv", "--ignore-cr-at-eol", "--unified=0")
	if e != nil {
		return e
	}
	if e = validateDataPreservationDiff(dataDiff); e != nil {
		return e
	}
	// Workflow edits need a separately scoped permission; do not publish them silently.
	for _, p := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(p, ".github/workflows/") && !r.AllowWorkflowEdits {
			return fmt.Errorf("workflow edit needs explicit human permission")
		}
	}
	if r.ReviewedSHA != "" {
		currentTree, err := git(dir, "write-tree")
		if err != nil {
			return err
		}
		reviewedTree, err := git(dir, "rev-parse", r.ReviewedSHA+"^{tree}")
		if err != nil || strings.TrimSpace(string(currentTree)) != strings.TrimSpace(string(reviewedTree)) {
			return fmt.Errorf("workspace changed after internal review; a new checkpoint and review are required")
		}
		if _, e = git(dir, "reset", "--hard", r.ReviewedSHA); e != nil {
			return e
		}
	} else {
		if _, e = git(dir, "-c", "user.name=Codex Executor", "-c", "user.email=codex-executor@users.noreply.github.com", "commit", "-m", r.Message); e != nil {
			return e
		}
	}
	if r.Operation == "checkpoint" {
		head, err := git(dir, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		sha := strings.TrimSpace(string(head))
		checkpoint := checkpointForRequest(p.Publish, r)
		checkpoint.SHA = sha
		if err := writeCheckpoint(p.Publish, checkpoint); err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(Result{SHA: sha, Changed: true})
	}
	// Only this exact task branch can be written. A fast-forward push preserves human updates.
	var remote []byte
	if r.Local {
		remote, e = git(dir, "rev-parse", "--verify", "refs/remotes/origin/"+r.Branch)
		if e != nil {
			remote = nil
			e = nil
		}
	} else {
		remote, e = git(dir, "ls-remote", "origin", "refs/heads/"+r.Branch)
	}
	if e != nil {
		return e
	}
	old := ""
	if fields := strings.Fields(string(remote)); len(fields) > 0 {
		old = fields[0]
	}
	// Expected publication head is stored only in the trusted publisher volume.
	if old != "" && old != strings.TrimSpace(string(prior)) && (r.ReviewedSHA == "" || old != r.ReviewedSHA) {
		return fmt.Errorf("branch changed outside system; human confirmation required")
	}
	if !r.Local {
		if _, e = git(dir, "push", "origin", "HEAD:refs/heads/"+r.Branch); e != nil {
			return e
		}
	}
	b, e = git(dir, "rev-parse", "HEAD")
	if e != nil {
		return e
	}
	sha := strings.TrimSpace(string(b))
	if e = os.WriteFile(filepath.Join(p.Publish, "last-head"), []byte(sha), 0600); e != nil {
		return e
	}
	result := Result{SHA: sha, Changed: true}
	if r.Local {
		bundlePath := filepath.Join(p.Publish, "result.bundle")
		if _, e = git(dir, "bundle", "create", bundlePath, r.Branch); e != nil {
			return e
		}
		result.Bundle, e = os.ReadFile(bundlePath)
		if e != nil {
			return e
		}
	}
	return json.NewEncoder(output).Encode(result)
}
func extract(b []byte, root string) error {
	links, e := archiveLinks(b)
	if e != nil {
		return e
	}
	tr := tar.NewReader(strings.NewReader(string(b)))
	for {
		h, e := tr.Next()
		if e == io.EOF {
			return createLinks(root, links)
		}
		if e != nil {
			return e
		}
		p := path.Clean(h.Name)
		if path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../") || strings.ContainsAny(h.Name, "\\:") {
			return fmt.Errorf("unsafe archive path")
		}
		dest := filepath.Join(root, filepath.FromSlash(p))
		switch h.Typeflag {
		case tar.TypeSymlink:
			continue
		case tar.TypeXGlobalHeader:
			// Git archive emits its commit ID as global PAX metadata.
			continue
		case tar.TypeDir:
			if e = os.MkdirAll(dest, 0755); e != nil {
				return e
			}
		case tar.TypeReg:
			if e = os.MkdirAll(filepath.Dir(dest), 0755); e != nil {
				return e
			}
			f, e := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(h.Mode)&0777)
			if e != nil {
				return e
			}
			_, e = io.Copy(f, tr)
			ce := f.Close()
			if e != nil {
				return e
			}
			if ce != nil {
				return ce
			}
		default:
			return fmt.Errorf("unsupported archive entry %s (symlinks require explicit preparation)", h.Name)
		}
	}
}
func copyTree(src, dst string, baseline ...map[string]string) error {
	allowed := map[string]string{}
	if len(baseline) > 0 {
		allowed = baseline[0]
	}
	links := map[string]string{}
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(src, p)
		if e != nil {
			return e
		}
		if rel == "." {
			return nil
		}
		if strings.EqualFold(filepath.ToSlash(rel), ReviewDirectory) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == ".git" || strings.HasPrefix(rel, ".git/") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			name := filepath.ToSlash(rel)
			target, e := os.Readlink(p)
			if e != nil {
				return e
			}
			target = filepath.ToSlash(target)
			if original, ok := allowed[name]; !ok || target != original {
				return fmt.Errorf("new or modified symlink requires human preparation: %s", name)
			}
			links[name] = target
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("nonregular file forbidden")
		}
		in, e := os.Open(p)
		if e != nil {
			return e
		}
		defer in.Close()
		out, e := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
		if e != nil {
			return e
		}
		_, e = io.Copy(out, in)
		ce := out.Close()
		if e != nil {
			return e
		}
		return ce
	})
	if err != nil {
		return err
	}
	return createLinks(dst, links)
}
