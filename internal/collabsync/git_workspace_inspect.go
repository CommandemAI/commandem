package collabsync

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// GitWorkspaceRequest selects local state only. Branch is an exact local branch
// name, not a revision expression; Namespace is a slash-separated directory.
type GitWorkspaceRequest struct {
	Repository string
	Branch     string
	Namespace  string
}

// GitWorkspaceInspection is content-free and is NOT a sync capability record
// or permission to write. It never returns input paths, refs, remote URLs,
// object IDs, note bodies, filenames, credentials or Git's raw diagnostics.
type GitWorkspaceInspection struct {
	SchemaVersion     int      `json:"schema_version"`
	State             string   `json:"state"`
	Reason            string   `json:"reason"`
	LocalPrerequisite bool     `json:"local_prerequisite"`
	LinkedWorktree    bool     `json:"linked_worktree"`
	NamespaceExists   bool     `json:"namespace_exists"`
	Authentication    string   `json:"authentication"`
	Synchronization   string   `json:"synchronization"`
	Limitations       []string `json:"limitations"`
}

// InspectGitWorkspace observes an exact existing checkout without fetching,
// staging, checking out, committing or creating anything. Read-only Git commands
// run with optional index writes disabled and executable config neutralized.
// Known refusals are reported with a stable reason; infrastructure errors are
// fixed-content errors, never raw subprocess or filesystem diagnostics.
func InspectGitWorkspace(ctx context.Context, request GitWorkspaceRequest) (GitWorkspaceInspection, error) {
	result := GitWorkspaceInspection{
		SchemaVersion: 1, State: "blocked", Authentication: "unknown", Synchronization: "unsupported",
		Limitations: []string{
			"local prerequisite inspection only; no Git synchronization adapter is enabled",
			"remote existence, private authentication, permissions and publication posture are unknown",
			"pull-before-push, conflicts, commit provenance, revisions and delivery are not implemented",
			"unrelated dirty files are allowed; dirty, untracked and ignored managed files are refused",
			"point-in-time evidence only; concurrent changes require reinspection before any future operation",
		},
	}
	block := func(reason string) (GitWorkspaceInspection, error) {
		result.Reason = reason
		return result, nil
	}
	if ctx == nil {
		return result, errors.New("Git workspace inspection requires a context")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	root := request.Repository
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || hasGitInspectionControl(root) || !realGitInspectionDirectory(root) {
		return block("repository_path_invalid")
	}
	// Refuse symlink aliases in every supplied component. Callers can explicitly
	// select a canonical root (including canonical /private paths on macOS).
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil || resolved != root {
		return block("repository_path_invalid")
	}
	if !gitInspectionNamespaceValid(request.Namespace) {
		return block("namespace_invalid")
	}
	branch := request.Branch
	if branch == "" || branch == "HEAD" || branch == "@" || strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "refs/") || strings.TrimSpace(branch) != branch || hasGitInspectionControl(branch) {
		return block("branch_invalid")
	}
	git := gitWorkspaceReader{root: root}
	if _, code, err := git.run(ctx, "check-ref-format", "refs/heads/"+branch); err != nil {
		return result, err
	} else if code != 0 {
		return block("branch_invalid")
	}
	inside, code, err := git.run(ctx, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		return result, err
	}
	if code != 0 || strings.TrimSpace(string(inside)) != "true" {
		return block("repository_not_checkout")
	}
	top, code, err := git.run(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return result, err
	}
	if code != 0 || strings.TrimSuffix(string(top), "\n") != root {
		return block("repository_not_exact_root")
	}
	gitEntry, err := os.Lstat(filepath.Join(root, ".git"))
	if err != nil || gitEntry.Mode()&os.ModeSymlink != 0 {
		return block("git_metadata_invalid")
	}
	metadata, code, err := git.run(ctx, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return result, err
	}
	if code != 0 {
		return block("git_metadata_invalid")
	}
	common, code, err := git.run(ctx, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return result, err
	}
	if code != 0 {
		return block("git_metadata_invalid")
	}
	gitDir, commonDir := strings.TrimSuffix(string(metadata), "\n"), strings.TrimSuffix(string(common), "\n")
	if !realGitInspectionDirectory(gitDir) || !realGitInspectionDirectory(commonDir) {
		return block("git_metadata_invalid")
	}
	// Submodules and --separate-git-dir also have regular gitfiles. Only
	// distinct per-worktree and shared metadata directories identify a linked
	// worktree; never infer that label from the gitfile representation alone.
	result.LinkedWorktree = gitEntry.Mode().IsRegular() && gitDir != commonDir
	for _, base := range []string{gitDir, commonDir} {
		for _, marker := range []string{"index.lock", "HEAD.lock", "config.lock", "packed-refs.lock", "shallow.lock", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "sequencer", "BISECT_LOG", "refs/heads/" + branch + ".lock"} {
			if _, err := os.Lstat(filepath.Join(base, filepath.FromSlash(marker))); err == nil || !os.IsNotExist(err) {
				return block("repository_operation_active")
			}
		}
	}
	if _, code, err := git.run(ctx, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
		return result, err
	} else if code != 0 {
		return block("repository_unborn")
	}
	if _, code, err := git.run(ctx, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return result, err
	} else if code != 0 {
		return block("branch_missing")
	}
	head, code, err := git.run(ctx, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return result, err
	}
	if code != 0 {
		return block("repository_detached")
	}
	if strings.TrimSuffix(string(head), "\n") != "refs/heads/"+branch {
		return block("branch_not_checked_out")
	}
	// Status may invoke clean/process filters when it hashes working files. Do
	// not execute repository-defined filter commands even for a read-only probe.
	filters, code, err := git.run(ctx, "config", "--name-only", "--get-regexp", `^filter\..*\.(clean|process)$`)
	if err != nil {
		return result, err
	}
	if code != 0 && code != 1 {
		return block("repository_config_unreadable")
	}
	if len(filters) != 0 {
		return block("repository_executable_filter")
	}
	exists, safe := inspectGitNamespace(ctx, root, request.Namespace)
	result.NamespaceExists = exists
	if ctx.Err() != nil {
		return result, errors.New("Git workspace inspection canceled or timed out")
	}
	if !safe {
		return block("namespace_unsafe")
	}
	if _, code, err := git.run(ctx, "check-ignore", "--no-index", "--quiet", "--", request.Namespace); err != nil {
		return result, err
	} else if code == 0 {
		return block("namespace_ignored")
	} else if code != 1 {
		return block("repository_state_unreadable")
	}
	pathspec := ":(literal)" + request.Namespace
	tracked, code, err := git.run(ctx, "ls-files", "--stage", "-z", "--", pathspec)
	if err != nil {
		return result, err
	}
	if code != 0 {
		return block("repository_state_unreadable")
	}
	var trackedPaths bytes.Buffer
	for _, record := range bytes.Split(tracked, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		if bytes.HasPrefix(record, []byte("120000 ")) || bytes.HasPrefix(record, []byte("160000 ")) {
			return block("namespace_unsafe")
		}
		separator := bytes.IndexByte(record, '\t')
		if separator < 0 {
			return block("repository_state_unreadable")
		}
		trackedPaths.Write(record[separator+1:])
		trackedPaths.WriteByte(0)
	}
	if trackedPaths.Len() > 0 {
		// Status omits tracked files that later become covered by ignore
		// rules. --no-index checks those paths against current ignore rules
		// without printing their names outside the bounded internal reader.
		if _, code, err := git.runInput(ctx, trackedPaths.Bytes(), "check-ignore", "--no-index", "--stdin", "-z"); err != nil {
			return result, err
		} else if code == 0 {
			return block("namespace_tracked_path_ignored")
		} else if code != 1 {
			return block("repository_state_unreadable")
		}
	}
	flags, code, err := git.run(ctx, "ls-files", "-v", "-z", "--", pathspec)
	if err != nil {
		return result, err
	}
	if code != 0 {
		return block("repository_state_unreadable")
	}
	for _, record := range bytes.Split(flags, []byte{0}) {
		// Lowercase tags mean assume-unchanged; S means skip-worktree.
		// Status can hide actual edits under these flags, so neither is
		// accepted as evidence that the managed working files are clean.
		if len(record) > 0 && (record[0] == 'S' || (record[0] >= 'a' && record[0] <= 'z')) {
			return block("namespace_index_flags_unsafe")
		}
	}
	status, code, err := git.run(ctx, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored=matching", "--", pathspec)
	if err != nil {
		return result, err
	}
	if code != 0 {
		return block("repository_state_unreadable")
	}
	if len(status) != 0 {
		return block("namespace_not_clean")
	}
	result.State, result.Reason, result.LocalPrerequisite = "inspected", "local_prerequisite_only", true
	return result, nil
}

func hasGitInspectionControl(value string) bool {
	return strings.IndexFunc(value, unicode.IsControl) >= 0
}

func realGitInspectionDirectory(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}

func gitInspectionNamespaceValid(namespace string) bool {
	if namespace == "" || len(namespace) > 1024 || strings.ContainsAny(namespace, `\:*?[]`) || hasGitInspectionControl(namespace) {
		return false
	}
	parts := strings.Split(namespace, "/")
	if len(parts) > 64 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") || strings.TrimSpace(part) != part || strings.HasPrefix(part, "-") {
			return false
		}
	}
	return true
}

func inspectGitNamespace(ctx context.Context, root, namespace string) (exists, safe bool) {
	current := root
	for _, part := range strings.Split(namespace, "/") {
		if ctx.Err() != nil {
			return false, false
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return false, true // no creation; all existing parents checked
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return false, false
		}
		if _, err := os.Lstat(filepath.Join(current, ".git")); err == nil || !os.IsNotExist(err) {
			return false, false
		}
	}
	entries := 0
	var inspect func(string, int) bool
	inspect = func(directory string, depth int) bool {
		if ctx.Err() != nil || depth > 64 {
			return false
		}
		file, err := os.Open(directory)
		if err != nil {
			return false
		}
		defer file.Close()
		for {
			// A single huge directory must not allocate an unbounded sorted
			// WalkDir listing before the entry cap can run.
			batch, err := file.ReadDir(128)
			if err != nil && err != io.EOF {
				return false
			}
			for _, entry := range batch {
				entries++
				if ctx.Err() != nil || entries > 10000 || entry.Type()&os.ModeSymlink != 0 || strings.EqualFold(entry.Name(), ".git") {
					return false
				}
				if entry.IsDir() {
					if !inspect(filepath.Join(directory, entry.Name()), depth+1) {
						return false
					}
				} else if !entry.Type().IsRegular() {
					return false
				}
			}
			if err == io.EOF {
				return true
			}
		}
	}
	return true, inspect(current, 0)
}

type gitWorkspaceReader struct{ root string }

type gitInspectionOutput struct {
	buffer   bytes.Buffer
	exceeded bool
}

func (out *gitInspectionOutput) Len() int      { return out.buffer.Len() }
func (out *gitInspectionOutput) Bytes() []byte { return out.buffer.Bytes() }

func (out *gitInspectionOutput) Write(data []byte) (int, error) {
	if out.Len()+len(data) > 1<<20 {
		out.exceeded = true
		return 0, errors.New("Git inspection output exceeds limit")
	}
	return out.buffer.Write(data)
}

func (reader gitWorkspaceReader) run(ctx context.Context, arguments ...string) ([]byte, int, error) {
	return reader.runInput(ctx, nil, arguments...)
}

func (reader gitWorkspaceReader) runInput(ctx context.Context, input []byte, arguments ...string) ([]byte, int, error) {
	command := exec.CommandContext(ctx, realGit(), append([]string{
		"--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.untrackedCache=false", "-c", "core.preloadIndex=false", "-c", "credential.helper=",
		"-c", "protocol.allow=never", "-C", reader.root,
	}, arguments...)...)
	// Minimal environment also avoids forwarding arbitrary provider credentials.
	command.Env = []string{
		"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1",
	}
	command.WaitDelay = time.Second
	command.Stdin = bytes.NewReader(input)
	var output gitInspectionOutput
	command.Stdout, command.Stderr = &output, io.Discard
	err := command.Run()
	if output.exceeded {
		return nil, -1, errors.New("Git workspace inspection output exceeds limit")
	}
	if ctx.Err() != nil {
		return nil, -1, errors.New("Git workspace inspection canceled or timed out")
	}
	if err == nil {
		return output.Bytes(), 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return nil, exit.ExitCode(), nil
	}
	return nil, -1, errors.New("Git workspace inspection command unavailable or output unreadable")
}
