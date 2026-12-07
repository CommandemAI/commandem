package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type branchDiffOut struct {
	BranchDiff struct {
		Project        string `json:"project"`
		Branch         string `json:"branch"`
		BaseOID        string `json:"base_oid"`
		HeadOID        string `json:"head_oid"`
		MergeBaseFound bool   `json:"merge_base_found"`
		Stat           string `json:"stat"`
		Files          []struct {
			Path      string `json:"path"`
			OldPath   string `json:"old_path"`
			Status    string `json:"status"`
			Binary    bool   `json:"binary"`
			Additions int    `json:"additions"`
			Deletions int    `json:"deletions"`
			Patch     string `json:"patch"`
			Truncated bool   `json:"truncated"`
		} `json:"files"`
		Truncated  bool   `json:"truncated"`
		TotalFiles int    `json:"total_files"`
		Error      string `json:"error"`
	} `json:"branch_diff"`
}

func branchGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// branchFixture registers a repo whose branch feat/x holds two commits off main
// (first.txt in the FIRST commit, second.txt in the second) and leaves main checked out.
func branchFixture(t *testing.T, c *cli, extra func(dir string)) string {
	t.Helper()
	dir := c.gitRepo("harbor")
	branchGit(t, dir, "checkout", "-q", "-b", "feat/x")
	writeF(t, filepath.Join(dir, "first.txt"), "first commit file\n")
	branchGit(t, dir, "add", "-A")
	branchGit(t, dir, "commit", "-q", "-m", "first")
	writeF(t, filepath.Join(dir, "second.txt"), "second commit file\n")
	if extra != nil {
		extra(dir)
	}
	branchGit(t, dir, "add", "-A")
	branchGit(t, dir, "commit", "-q", "-m", "second")
	branchGit(t, dir, "checkout", "-q", "-")
	return dir
}

func runBranchDiff(t *testing.T, c *cli, ref string) branchDiffOut {
	t.Helper()
	stdout, stderr, code := c.run("diff", "harbor", "--branch", ref, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("diff --branch %s: code=%d stderr=%q", ref, code, stderr)
	}
	var out branchDiffOut
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("json: %v\n%s", err, stdout)
	}
	return out
}

func TestDiffBranchShowsEveryCommitNotJustTheTip(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := branchFixture(t, c, nil)
	out := runBranchDiff(t, c, "feat/x").BranchDiff
	paths := map[string]string{}
	for _, f := range out.Files {
		paths[f.Path] = f.Status
	}
	if paths["first.txt"] != "added" || paths["second.txt"] != "added" || out.TotalFiles != 2 {
		t.Fatalf("files = %v total=%d, want first.txt and second.txt both added", paths, out.TotalFiles)
	}
	if !out.MergeBaseFound || out.BaseOID != branchGit(t, dir, "rev-parse", "HEAD") || out.HeadOID != branchGit(t, dir, "rev-parse", "feat/x") {
		t.Fatalf("oids = %+v", out)
	}
	if out.Project != "harbor" || out.Branch != "feat/x" || out.Error != "" || out.Truncated || !strings.Contains(out.Stat, "2 files changed") {
		t.Fatalf("header = %+v", out)
	}
}

func TestDiffBranchRedactsSecretsBinaryAndCapsLongFiles(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	token := "ghp" + "_1234567890abcdefghijklmnopqrstuvwxyz" // built at runtime so the repo secret scan stays quiet
	var long strings.Builder
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&long, "line %d\n", i)
	}
	branchFixture(t, c, func(dir string) {
		writeF(t, filepath.Join(dir, "secret.env"), "TOKEN="+token+"\n")
		if err := os.WriteFile(filepath.Join(dir, "blob.bin"), []byte{0, 1, 2, 0, 255, 0, 3}, 0o644); err != nil {
			t.Fatal(err)
		}
		writeF(t, filepath.Join(dir, "long.txt"), long.String())
	})
	out := runBranchDiff(t, c, "feat/x").BranchDiff
	seen := map[string]bool{}
	for _, f := range out.Files {
		seen[f.Path] = true
		switch f.Path {
		case "secret.env":
			if strings.Contains(f.Patch, token) || f.Patch == "" {
				t.Errorf("secret not redacted: %q", f.Patch)
			}
		case "blob.bin":
			if !f.Binary || f.Patch != "" {
				t.Errorf("binary = %+v", f)
			}
		case "long.txt":
			if !f.Truncated || f.Additions != 3000 || strings.Count(f.Patch, "\n") > 2100 {
				t.Errorf("long file: truncated=%v additions=%d lines=%d", f.Truncated, f.Additions, strings.Count(f.Patch, "\n"))
			}
		}
	}
	for _, p := range []string{"secret.env", "blob.bin", "long.txt"} {
		if !seen[p] {
			t.Errorf("%s missing from %v", p, seen)
		}
	}
}

func TestDiffBranchRefusesBadRefsAndMissingProject(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := branchFixture(t, c, nil)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"diff", "harbor", "--branch", "--output=x", "--json"}, "not a usable branch ref"},
		{[]string{"diff", "harbor", "--branch=--output=x", "--json"}, "not a usable branch ref"},
		{[]string{"diff", "harbor", "--branch", "no-such-branch", "--json"}, "was not found"},
		{[]string{"diff", "--branch", "feat/x", "--json"}, "needs a project"},
	} {
		stdout, stderr, code := c.run(tc.args...)
		if code == 0 || stdout != "" || !strings.HasPrefix(stderr, "commandem: ") || !strings.Contains(stderr, tc.want) {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", tc.args, code, stdout, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "x")); err == nil {
		t.Error("--output=x was honored as a git option")
	}
}

// The default `diff --json` shape is frozen: adding --branch must not change it.
func TestDiffJSONWithoutBranchIsUnchanged(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("harbor")
	writeF(t, filepath.Join(dir, "main.go"), "package main\nfunc main() {}\n")
	stdout, stderr, code := c.run("diff", "harbor", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	patch := strings.TrimRight(branchGit(t, dir, "diff"), "\n")
	b, _ := json.Marshal(patch)
	d, _ := json.Marshal(dir)
	want := "{\n  \"projects\": [\n    {\n      \"project\": \"harbor\",\n      \"working_dir\": " + string(d) +
		",\n      \"unstaged\": " + string(b) + ",\n      \"staged\": \"\",\n      \"dirty\": true\n    }\n  ]\n}\n"
	if stdout != want {
		t.Fatalf("diff --json changed:\n got: %q\nwant: %q", stdout, want)
	}
}
