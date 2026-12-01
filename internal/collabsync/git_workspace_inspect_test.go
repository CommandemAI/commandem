package collabsync

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gitbin"
)

func gitInspectionFixtureCommand(t *testing.T, root string, arguments ...string) string {
	t.Helper()
	// These fixtures construct linked worktrees and separate metadata to
	// exercise inspection. Select Git explicitly rather than passing the
	// fixture's disabled-hook setting through the agent's guard.
	git, err := gitbin.Path()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(git, append([]string{"-c", "core.hooksPath=/dev/null", "-C", root}, arguments...)...)
	command.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + root,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=Fixture", "GIT_COMMITTER_NAME=Fixture",
		"GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com",
	}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture Git command failed: %v %s", err, output)
	}
	return strings.TrimSpace(string(output))
}

func gitInspectionFixtureFile(t *testing.T, root, name, contents string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func gitInspectionFixture(t *testing.T, commit bool) (string, GitWorkspaceRequest) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git unavailable; local Git inspection not verified")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitInspectionFixtureCommand(t, root, "init", "-b", "main")
	if commit {
		gitInspectionFixtureFile(t, root, "Commandem/notes/note.md", "fixture note")
		gitInspectionFixtureFile(t, root, "unrelated.md", "unrelated")
		gitInspectionFixtureCommand(t, root, "add", "--all")
		gitInspectionFixtureCommand(t, root, "commit", "-m", "Initialize fixture")
	}
	return root, GitWorkspaceRequest{Repository: root, Branch: "main", Namespace: "Commandem"}
}

type gitInspectionFileSnapshot struct {
	Mode   fs.FileMode
	Mtime  time.Time
	Digest [32]byte
}

func gitInspectionSnapshot(t *testing.T, root string) map[string]gitInspectionFileSnapshot {
	t.Helper()
	out := map[string]gitInspectionFileSnapshot{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		item := gitInspectionFileSnapshot{Mode: info.Mode(), Mtime: info.ModTime()}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			item.Digest = sha256.Sum256(data)
		} else if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			item.Digest = sha256.Sum256([]byte(target))
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[relative] = item
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func gitInspectionExpect(t *testing.T, request GitWorkspaceRequest, reason string) GitWorkspaceInspection {
	t.Helper()
	result, err := InspectGitWorkspace(context.Background(), request)
	if err != nil || result.Reason != reason {
		t.Fatalf("reason=%q expected=%q error=%v", result.Reason, reason, err)
	}
	if result.Authentication != "unknown" || result.Synchronization != "unsupported" || result.LocalPrerequisite != (reason == "local_prerequisite_only") {
		t.Fatalf("unexpected capability claim: %+v", result)
	}
	return result
}

func TestGitWorkspaceInspectionCleanReadOnlyContentFree(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	// No remote contact or URL inspection should be necessary, even with a
	// deliberately credential-shaped, invalid remote value stored locally.
	gitInspectionFixtureCommand(t, root, "config", "remote.origin.url", "https://fixture-token@example.invalid/private.git")
	before := gitInspectionSnapshot(t, root)
	result := gitInspectionExpect(t, request, "local_prerequisite_only")
	if !result.NamespaceExists || result.LinkedWorktree || result.State != "inspected" {
		t.Fatalf("unexpected local state: %+v", result)
	}
	if after := gitInspectionSnapshot(t, root); !reflect.DeepEqual(before, after) {
		t.Fatal("inspection changed repository file bytes, modes or mtimes")
	}
	wire, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{root, "Commandem", "main", "fixture-token", "example.invalid", "private.git", "note.md"} {
		if strings.Contains(string(wire), forbidden) {
			t.Fatalf("inspection leaked input/remote content: %q", forbidden)
		}
	}
}

func TestGitWorkspaceInspectionMissingNamespaceNeverCreated(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	request.Namespace = "fresh/notes"
	before := gitInspectionSnapshot(t, root)
	result := gitInspectionExpect(t, request, "local_prerequisite_only")
	if result.NamespaceExists || !reflect.DeepEqual(before, gitInspectionSnapshot(t, root)) {
		t.Fatal("missing namespace created or incorrectly reported as existing")
	}
}

func TestGitWorkspaceInspectionUnbornMissingDetachedWrongBranch(t *testing.T) {
	_, empty := gitInspectionFixture(t, false)
	gitInspectionExpect(t, empty, "repository_unborn")
	root, request := gitInspectionFixture(t, true)
	request.Branch = "absent"
	gitInspectionExpect(t, request, "branch_missing")
	gitInspectionFixtureCommand(t, root, "branch", "other")
	request.Branch = "other"
	gitInspectionExpect(t, request, "branch_not_checked_out")
	gitInspectionFixtureCommand(t, root, "checkout", "--detach", "HEAD")
	request.Branch = "main"
	gitInspectionExpect(t, request, "repository_detached")
}

func TestGitWorkspaceInspectionRejectsInvalidRefAndNamespace(t *testing.T) {
	_, request := gitInspectionFixture(t, true)
	for _, value := range []string{"", "HEAD", "@", "@{-1}", "main~1", "main:notes", "main^{commit}", "refs/heads/main", "--help", " main", "main\nsecret", "main..other"} {
		t.Run("branch/"+fmt.Sprintf("%x", value), func(t *testing.T) {
			modified := request
			modified.Branch = value
			gitInspectionExpect(t, modified, "branch_invalid")
		})
	}
	for _, value := range []string{"", ".", "..", "/notes", "../notes", "notes/../elsewhere", "notes/./child", "notes//child", "notes/", ".git", "notes/.GIT", "notes\\child", "C:/notes", "notes*", "notes/[a]", "notes\nsecret", " notes", "notes/ child", "-notes"} {
		t.Run("namespace/"+fmt.Sprintf("%x", value), func(t *testing.T) {
			modified := request
			modified.Namespace = value
			gitInspectionExpect(t, modified, "namespace_invalid")
		})
	}
}

func TestGitWorkspaceInspectionExactCanonicalRootOnly(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	request.Repository = filepath.Join(root, "Commandem")
	gitInspectionExpect(t, request, "repository_not_exact_root")
	for _, value := range []string{root + "/.", ".", root + "\nsecret", filepath.Join(root, "absent")} {
		request.Repository = value
		gitInspectionExpect(t, request, "repository_path_invalid")
	}
	request.Repository, _ = filepath.EvalSymlinks(t.TempDir())
	gitInspectionExpect(t, request, "repository_not_checkout")
	alias := filepath.Join(t.TempDir(), "repo-link")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	request.Repository = alias
	gitInspectionExpect(t, request, "repository_path_invalid")
	request.Repository = filepath.Join(alias, "Commandem")
	gitInspectionExpect(t, request, "repository_path_invalid")
}

func TestGitWorkspaceInspectionDirtyScopeAndUnrelatedDirtyPolicy(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	gitInspectionFixtureFile(t, root, "unrelated.md", "edited outside scope")
	gitInspectionFixtureFile(t, root, "unrelated-untracked.md", "not managed")
	before := gitInspectionSnapshot(t, root)
	gitInspectionExpect(t, request, "local_prerequisite_only")
	if !reflect.DeepEqual(before, gitInspectionSnapshot(t, root)) {
		t.Fatal("unrelated dirty state was changed")
	}
	gitInspectionFixtureFile(t, root, "Commandem/notes/note.md", "edited managed file")
	gitInspectionExpect(t, request, "namespace_not_clean")
	gitInspectionFixtureCommand(t, root, "add", "Commandem/notes/note.md")
	gitInspectionExpect(t, request, "namespace_not_clean")
	gitInspectionFixtureCommand(t, root, "commit", "-m", "Save managed edit")
	gitInspectionFixtureFile(t, root, "Commandem/untracked.md", "untracked managed file")
	gitInspectionExpect(t, request, "namespace_not_clean")
}

func TestGitWorkspaceInspectionIgnoredNamespaceAndFilesRefused(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	gitInspectionFixtureFile(t, root, ".gitignore", "Commandem/ignored.md\nfresh/\n")
	gitInspectionFixtureCommand(t, root, "add", ".gitignore")
	gitInspectionFixtureCommand(t, root, "commit", "-m", "Ignore fixture paths")
	gitInspectionFixtureFile(t, root, "Commandem/ignored.md", "ignored managed note")
	gitInspectionExpect(t, request, "namespace_not_clean")
	request.Namespace = "fresh/notes"
	gitInspectionExpect(t, request, "namespace_ignored")
}

func TestGitWorkspaceInspectionTrackedFilesNewlyIgnoredRefused(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	gitInspectionFixtureFile(t, root, ".gitignore", "*.md\n")
	gitInspectionFixtureCommand(t, root, "add", ".gitignore")
	gitInspectionFixtureCommand(t, root, "commit", "-m", "Cover tracked notes with ignore rule")
	if status := gitInspectionFixtureCommand(t, root, "status", "--porcelain=v1", "--ignored=matching", "--", "Commandem"); status != "" {
		t.Fatal("fixture must reproduce clean status despite tracked ignored notes")
	}
	gitInspectionExpect(t, request, "namespace_tracked_path_ignored")
}

func TestGitWorkspaceInspectionHiddenDirtyIndexFlagsRefused(t *testing.T) {
	for _, flag := range []string{"--assume-unchanged", "--skip-worktree"} {
		t.Run(flag, func(t *testing.T) {
			root, request := gitInspectionFixture(t, true)
			gitInspectionFixtureCommand(t, root, "update-index", flag, "Commandem/notes/note.md")
			gitInspectionFixtureFile(t, root, "Commandem/notes/note.md", "Hidden modification unlike original")
			if status := gitInspectionFixtureCommand(t, root, "status", "--porcelain=v1", "--", "Commandem"); status != "" {
				t.Fatal("fixture must reproduce clean status despite hidden edits")
			}
			before := gitInspectionSnapshot(t, root)
			gitInspectionExpect(t, request, "namespace_index_flags_unsafe")
			if !reflect.DeepEqual(before, gitInspectionSnapshot(t, root)) {
				t.Fatal("inspection changed hidden index flags or file bytes")
			}
		})
	}
}

func TestGitWorkspaceInspectionSymlinkFileAndNestedRepositoryRefused(t *testing.T) {
	for _, kind := range []string{"namespace", "parent", "entry", "nested", "file", "gitlink"} {
		t.Run(kind, func(t *testing.T) {
			root, request := gitInspectionFixture(t, true)
			switch kind {
			case "namespace", "parent":
				if err := os.Symlink(t.TempDir(), filepath.Join(root, "alias")); err != nil {
					t.Fatal(err)
				}
				request.Namespace = "alias"
				if kind == "parent" {
					request.Namespace += "/missing"
				}
			case "entry":
				if err := os.Symlink("../../unrelated.md", filepath.Join(root, "Commandem", "link.md")); err != nil {
					t.Fatal(err)
				}
			case "nested":
				gitInspectionFixtureCommand(t, filepath.Join(root, "Commandem"), "init", "-b", "nested")
			case "file":
				request.Namespace = "unrelated.md"
			case "gitlink":
				sha := gitInspectionFixtureCommand(t, root, "rev-parse", "HEAD")
				gitInspectionFixtureCommand(t, root, "update-index", "--add", "--cacheinfo", "160000,"+sha+",Commandem/module")
				gitInspectionFixtureCommand(t, root, "commit", "-m", "Record uninitialized Gitlink")
			}
			before := gitInspectionSnapshot(t, root)
			gitInspectionExpect(t, request, "namespace_unsafe")
			if !reflect.DeepEqual(before, gitInspectionSnapshot(t, root)) {
				t.Fatal("unsafe scope refusal changed fixture")
			}
		})
	}
}

func TestGitWorkspaceInspectionLinkedWorktreeAndMarkers(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	parent, _ := filepath.EvalSymlinks(t.TempDir())
	linked := filepath.Join(parent, "linked")
	gitInspectionFixtureCommand(t, root, "worktree", "add", "-b", "linked", linked)
	request.Repository, request.Branch = linked, "linked"
	beforePrimary, beforeLinked := gitInspectionSnapshot(t, root), gitInspectionSnapshot(t, linked)
	result := gitInspectionExpect(t, request, "local_prerequisite_only")
	if !result.LinkedWorktree || !reflect.DeepEqual(beforePrimary, gitInspectionSnapshot(t, root)) || !reflect.DeepEqual(beforeLinked, gitInspectionSnapshot(t, linked)) {
		t.Fatal("linked inspection missing identity or wrote common/worktree state")
	}
	gitDir := gitInspectionFixtureCommand(t, linked, "rev-parse", "--absolute-git-dir")
	gitInspectionFixtureFile(t, gitDir, "CHERRY_PICK_HEAD", "fixture")
	gitInspectionExpect(t, request, "repository_operation_active")
}

func TestGitWorkspaceInspectionSeparateGitDirIsNotLinkedWorktree(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	parent, _ := filepath.EvalSymlinks(t.TempDir())
	metadata := filepath.Join(parent, "separate")
	gitInspectionFixtureCommand(t, root, "init", "--separate-git-dir", metadata)
	beforeRoot, beforeMetadata := gitInspectionSnapshot(t, root), gitInspectionSnapshot(t, metadata)
	result := gitInspectionExpect(t, request, "local_prerequisite_only")
	if result.LinkedWorktree || !reflect.DeepEqual(beforeRoot, gitInspectionSnapshot(t, root)) || !reflect.DeepEqual(beforeMetadata, gitInspectionSnapshot(t, metadata)) {
		t.Fatal("separate metadata mislabeled as linked worktree or modified")
	}
}

func TestGitWorkspaceInspectionSubmoduleIsNotLinkedWorktree(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	child, _ := gitInspectionFixture(t, true)
	gitInspectionFixtureCommand(t, root, "-c", "protocol.file.allow=always", "submodule", "add", child, "Commandem/module")
	gitInspectionFixtureCommand(t, root, "commit", "-m", "Record fixture-only local submodule")
	gitInspectionExpect(t, request, "namespace_unsafe")
	request.Repository = filepath.Join(root, "Commandem", "module")
	before := gitInspectionSnapshot(t, root)
	result := gitInspectionExpect(t, request, "local_prerequisite_only")
	if result.LinkedWorktree || !reflect.DeepEqual(before, gitInspectionSnapshot(t, root)) {
		t.Fatal("submodule checkout mislabeled as linked or modified")
	}
}

func TestGitWorkspaceInspectionActiveOperationsRefused(t *testing.T) {
	for _, marker := range []string{"index.lock", "HEAD.lock", "config.lock", "packed-refs.lock", "shallow.lock", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "sequencer", "BISECT_LOG", "refs/heads/main.lock"} {
		t.Run(marker, func(t *testing.T) {
			root, request := gitInspectionFixture(t, true)
			gitInspectionFixtureFile(t, filepath.Join(root, ".git"), marker, "fixture marker")
			before := gitInspectionSnapshot(t, root)
			gitInspectionExpect(t, request, "repository_operation_active")
			if !reflect.DeepEqual(before, gitInspectionSnapshot(t, root)) {
				t.Fatal("operation marker or repository was changed")
			}
		})
	}
}

func TestGitWorkspaceInspectionFiltersRefusedAndFsmonitorDisabled(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	marker := filepath.Join(root, "should-not-exist")
	// A genuine executable hook path (not a shell-like string that Git may
	// interpret as a nonexistent executable) proves the side effect is real.
	script := filepath.Join(t.TempDir(), "fsmonitor-hook")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n/usr/bin/touch '"+marker+"'\nprintf '\\000'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	gitInspectionFixtureCommand(t, root, "config", "core.fsmonitor", script)
	gitInspectionFixtureCommand(t, root, "status", "--porcelain=v1", "--", "Commandem")
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("known-bad ordinary status failed to execute real fsmonitor hook")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	gitInspectionExpect(t, request, "local_prerequisite_only")
	for _, setting := range []string{"filter.fixture.clean", "filter.fixture.process"} {
		gitInspectionFixtureCommand(t, root, "config", setting, "touch "+marker)
		gitInspectionExpect(t, request, "repository_executable_filter")
		gitInspectionFixtureCommand(t, root, "config", "--unset", setting)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("repository executable configuration ran")
	}
}

func TestGitWorkspaceInspectionFilterIncludesAndWorktreeConfigRefused(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	include := filepath.Join(t.TempDir(), "filter-config")
	if err := os.WriteFile(include, []byte("[filter \"fixture\"]\n clean = synthetic-never-execute\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitInspectionFixtureCommand(t, root, "config", "include.path", include)
	gitInspectionExpect(t, request, "repository_executable_filter")
	gitInspectionFixtureCommand(t, root, "config", "--unset", "include.path")
	parent, _ := filepath.EvalSymlinks(t.TempDir())
	linked := filepath.Join(parent, "linked")
	gitInspectionFixtureCommand(t, root, "worktree", "add", "-b", "linked", linked)
	gitInspectionFixtureCommand(t, root, "config", "extensions.worktreeConfig", "true")
	gitInspectionFixtureCommand(t, linked, "config", "--worktree", "filter.fixture.process", "synthetic-never-execute")
	request.Repository, request.Branch = linked, "linked"
	gitInspectionExpect(t, request, "repository_executable_filter")
}

func TestGitWorkspaceInspectionNamespaceWalkBoundsAndCancellation(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	current := filepath.Join(root, "managed")
	for i := 0; i < 66; i++ {
		current = filepath.Join(current, "deep")
	}
	if err := os.MkdirAll(current, 0o700); err != nil {
		t.Fatal(err)
	}
	if exists, safe := inspectGitNamespace(context.Background(), root, "managed"); !exists || safe {
		t.Fatal("excessively deep namespace was accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, safe := inspectGitNamespace(ctx, root, "managed"); safe {
		t.Fatal("canceled namespace walk was accepted")
	}
	wide := filepath.Join(root, "wide")
	if err := os.Mkdir(wide, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10001; i++ {
		if err := os.WriteFile(filepath.Join(wide, fmt.Sprintf("entry-%05d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if exists, safe := inspectGitNamespace(context.Background(), root, "wide"); !exists || safe {
		t.Fatal("oversized namespace was accepted")
	}
}

func TestGitWorkspaceInspectionIgnoresAmbientGitOverrides(t *testing.T) {
	root, request := gitInspectionFixture(t, true)
	foreign, _ := gitInspectionFixture(t, false)
	t.Setenv("GIT_DIR", filepath.Join(foreign, ".git"))
	t.Setenv("GIT_WORK_TREE", foreign)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(foreign, "unexpected-index"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.fsmonitor")
	t.Setenv("GIT_CONFIG_VALUE_0", "credential-shaped-never-execute")
	beforeRoot, beforeForeign := gitInspectionSnapshot(t, root), gitInspectionSnapshot(t, foreign)
	gitInspectionExpect(t, request, "local_prerequisite_only")
	if !reflect.DeepEqual(beforeRoot, gitInspectionSnapshot(t, root)) || !reflect.DeepEqual(beforeForeign, gitInspectionSnapshot(t, foreign)) {
		t.Fatal("ambient Git overrides redirected or mutated inspection")
	}
}

func TestGitWorkspaceInspectionMissingGitAndRawErrorsNeverLeak(t *testing.T) {
	_, request := gitInspectionFixture(t, true)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	prev := resolveGit
	resolveGit = pathGit
	t.Cleanup(func() { resolveGit = prev })
	_, err := InspectGitWorkspace(context.Background(), request)
	if err == nil || strings.Contains(err.Error(), bin) {
		t.Fatal("missing Git did not produce a fixed-content error")
	}
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nprintf '%s\\n' 'synthetic-secret-token@example.invalid/private' >&2\nexit 128\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	result, err := InspectGitWorkspace(context.Background(), request)
	wire, _ := json.Marshal(result)
	if err != nil || result.LocalPrerequisite || strings.Contains(string(wire), "synthetic-secret") || strings.Contains(string(wire), "example.invalid") {
		t.Fatalf("raw stderr leaked or false success: %+v error=%v", result, err)
	}
}

func TestGitWorkspaceInspectionCancellationAndBounds(t *testing.T) {
	_, request := gitInspectionFixture(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if result, err := InspectGitWorkspace(ctx, request); err == nil || result.LocalPrerequisite {
		t.Fatal("canceled inspection succeeded")
	}
	if _, err := InspectGitWorkspace(nil, request); err == nil {
		t.Fatal("nil context succeeded")
	}
	var output gitInspectionOutput
	if _, err := output.Write(make([]byte, 1<<20)); err != nil {
		t.Fatal(err)
	}
	if _, err := output.Write([]byte{1}); err == nil || output.Len() != 1<<20 {
		t.Fatal("bounded output exceeded its cap")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n/bin/dd if=/dev/zero bs=1048577 count=1 2>/dev/null\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	prev := resolveGit
	resolveGit = pathGit
	t.Cleanup(func() { resolveGit = prev })
	if result, err := InspectGitWorkspace(context.Background(), request); err == nil || err.Error() != "Git workspace inspection output exceeds limit" || result.LocalPrerequisite {
		t.Fatalf("real command output bound failed: error=%v prerequisite=%v", err, result.LocalPrerequisite)
	}
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nwhile :; do :; done\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	live, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stop()
	if result, err := InspectGitWorkspace(live, request); err == nil || err.Error() != "Git workspace inspection canceled or timed out" || result.LocalPrerequisite {
		t.Fatalf("live subprocess deadline failed: error=%v prerequisite=%v", err, result.LocalPrerequisite)
	}
}
