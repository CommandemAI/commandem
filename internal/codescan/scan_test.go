package codescan

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestScanExtsCoversRulePathFilters guards against the walker silently never
// reading the files a rule actually applies to: for every rule, the path of
// its own labelled true-positive corpus case must be "worth reading" --
// otherwise ScanProject would skip the file before Check ever runs, and the
// rule would be dark in a real fleet-wide scan despite passing
// TestCodeScanPrecision (which calls Check directly, bypassing the walker).
func TestScanExtsCoversRulePathFilters(t *testing.T) {
	for _, c := range Corpus {
		if !c.Want {
			continue
		}
		if !worthReading(c.Path) {
			t.Errorf("rule %q's true-positive case %q has path %q, which the file walker would SKIP (scanExts/workflowFilter gap) -- it would never be scanned fleet-wide",
				c.RuleID, c.Name, c.Path)
		}
	}
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
}

func writeFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitCommitAll(t *testing.T, dir, msg string) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", msg}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// TestScanProject_TreeMode is the acceptance scenario at the full fleet-walk
// level (not just Check): a tracked file containing os.system(cmd) must be
// found by scanning the TREE, naming the exact rule and line, and a
// .gitignore'd file must NOT be scanned (matching `search`'s git-tracked
// posture).
func TestScanProject_TreeMode(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	writeFile(t, dir, "app/notify.py", "import os\n\ndef notify(msg):\n    os.system(msg)\n")
	writeFile(t, dir, ".gitignore", "ignored/\n")
	writeFile(t, dir, "ignored/evil.py", "import os\nos.system(x)\n")
	gitCommitAll(t, dir, "init")

	rep, err := ScanProject(context.Background(), ProjectScanRequest{Name: "fixture", Dir: dir})
	if err != nil {
		t.Fatalf("ScanProject: %v", err)
	}
	if rep.NoGit {
		t.Fatal("expected a git repo to be recognized")
	}

	var found *Finding
	for i := range rep.Findings {
		if rep.Findings[i].Path == "app/notify.py" {
			found = &rep.Findings[i]
		}
		if rep.Findings[i].Path == "ignored/evil.py" {
			t.Errorf("gitignored file was scanned: %+v", rep.Findings[i])
		}
	}
	if found == nil {
		t.Fatalf("expected a finding in app/notify.py, got %+v", rep.Findings)
	}
	if found.RuleID != "py-os-system" || found.Line != 4 {
		t.Errorf("expected py-os-system at line 4, got %+v", found)
	}
}

// TestScanProject_DiffMode confirms --diff scopes to only the UNCOMMITTED
// file, ignoring a different, already-committed file with its own finding --
// the fast pre-commit-shaped path.
func TestScanProject_DiffMode(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	writeFile(t, dir, "committed.py", "import os\nos.system(x)\n")
	gitCommitAll(t, dir, "init")
	writeFile(t, dir, "uncommitted.py", "import os\nos.system(y)\n")
	// committed.py is unmodified since the commit; uncommitted.py is a new,
	// untracked file. `git diff` alone won't show an untracked file -- stage
	// it so the --cached half of listDiffFiles picks it up, exercising both
	// branches.
	cmd := exec.Command("git", "-C", dir, "add", "uncommitted.py")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}

	rep, err := ScanProject(context.Background(), ProjectScanRequest{Name: "fixture", Dir: dir, Diff: true})
	if err != nil {
		t.Fatalf("ScanProject: %v", err)
	}
	var sawUncommitted, sawCommitted bool
	for _, f := range rep.Findings {
		if f.Path == "uncommitted.py" {
			sawUncommitted = true
		}
		if f.Path == "committed.py" {
			sawCommitted = true
		}
	}
	if !sawUncommitted {
		t.Errorf("expected a finding in the staged file, got %+v", rep.Findings)
	}
	if sawCommitted {
		t.Errorf("--diff mode scanned an unmodified committed file: %+v", rep.Findings)
	}
}

// TestScanProject_NonGitDir confirms a non-git directory is a disclosed skip
// (NoGit=true), never a silent empty "clean" report -- the same posture
// `search` takes for a non-git project.
func TestScanProject_NonGitDir(t *testing.T) {
	dir := t.TempDir()
	rep, err := ScanProject(context.Background(), ProjectScanRequest{Name: "plain", Dir: dir})
	if err != nil {
		t.Fatalf("ScanProject: %v", err)
	}
	if !rep.NoGit {
		t.Error("expected NoGit=true for a directory with no .git")
	}
}
