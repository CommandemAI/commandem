package gitguard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseConfigKeys(t *testing.T) {
	keys := ParseConfigKeys(`[core]
	repositoryformatversion = 0
	bare = true
[user]
	name = Test
	email = test@test.com
[branch "master"]
	vscode-merge-base = origin/master
# comment
`)
	for k, want := range map[string]string{
		"core.bare":                       "true",
		"user.name":                       "Test",
		"user.email":                      "test@test.com",
		"branch.master.vscode-merge-base": "origin/master",
	} {
		if got := keys[k]; got != want {
			t.Errorf("keys[%q] = %q, want %q", k, got, want)
		}
	}
}

func TestDiffConfigNamesTheBareFlip(t *testing.T) {
	old := ParseConfigKeys("[core]\n\tbare = false\n[user]\n\tname = Scarcrux\n")
	new := ParseConfigKeys("[core]\n\tbare = true\n[user]\n\tname = Test\n\temail = t@t\n")
	diff := DiffConfig(old, new)
	joined := strings.Join(diff, "\n")
	for _, want := range []string{
		"changed core.bare: false -> true",
		"changed user.name: Scarcrux -> Test",
		"added user.email=t@t",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("diff missing %q:\n%s", want, joined)
		}
	}
	if len(DiffConfig(old, old)) != 0 {
		t.Error("identical configs must diff empty")
	}
}

func TestResolveGitDirsWorktreeFile(t *testing.T) {
	dir := t.TempDir()
	common := filepath.Join(dir, "main", ".git")
	wtGit := filepath.Join(common, "worktrees", "wt1")
	if err := os.MkdirAll(wtGit, 0o755); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(dir, "wt")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+wtGit+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtGit, "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g, c, err := ResolveGitDirs(wt)
	if err != nil {
		t.Fatal(err)
	}
	if g != wtGit {
		t.Errorf("gitDir = %s, want %s", g, wtGit)
	}
	if c != common {
		t.Errorf("commonDir = %s, want %s", c, common)
	}
}

func TestTargetsCoverConfigAndWorktreeIndexes(t *testing.T) {
	dir := t.TempDir()
	g := filepath.Join(dir, ".git")
	if err := os.MkdirAll(filepath.Join(g, "worktrees", "wt1"), 0o755); err != nil {
		t.Fatal(err)
	}
	ts, err := Targets("proj", dir)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, x := range ts {
		kinds = append(kinds, x.Kind)
	}
	joined := strings.Join(kinds, ",")
	if !strings.Contains(joined, "config") || !strings.Contains(joined, "worktree-index") {
		t.Errorf("targets missing kinds: %v", ts)
	}
}

func TestObserveAndChanged(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config")
	tgt := Target{Repo: "r", Path: p, Kind: "config"}
	missing := Observe(tgt)
	if missing.Exists {
		t.Fatal("missing file observed as existing")
	}
	if err := os.WriteFile(p, []byte("[core]\n\tbare = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	first := Observe(tgt)
	if !first.Exists || first.Hash == "" || first.Keys["core.bare"] != "false" {
		t.Fatalf("bad first observation: %+v", first)
	}
	if !Changed(missing, first) {
		t.Error("appearance must register as a change")
	}
	if Changed(first, Observe(tgt)) {
		t.Error("unchanged file must not register")
	}
	if err := os.WriteFile(p, []byte("[core]\n\tbare = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	second := Observe(tgt)
	if !Changed(first, second) {
		t.Error("content change must register")
	}
	line := DescribeChange(tgt, first, second)
	if !strings.Contains(line, "changed core.bare: false -> true") {
		t.Errorf("DescribeChange missing key diff: %s", line)
	}
}
