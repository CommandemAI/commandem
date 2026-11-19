package main

import (
	"context"
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/registry"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditReposStatusFailureIsUnavailable(t *testing.T) {
	roleFixture(t, "")
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "index"), []byte("broken-index"), 0600); err != nil {
		t.Fatal(err)
	}
	state := repoGitState(context.Background(), "fixture", dir)
	if !state.IsGit {
		t.Fatal("treatment did not enter git status")
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if message, _ := wire["error"].(string); message == "" {
		t.Errorf("failed git status has no availability error: %s", raw)
	}
	out, err := os.CreateTemp(t.TempDir(), "repos-output")
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = out
	printRepos([]repoState{state}, reposSummary([]repoState{state}))
	os.Stdout = previous
	_ = out.Close()
	text, _ := os.ReadFile(out.Name())
	if strings.Contains(string(text), "clean") || !strings.Contains(string(text), "unavailable") {
		t.Errorf("false status text: %s", text)
	}
	sum, _ := json.Marshal(reposSummary([]repoState{state}))
	var summary map[string]any
	_ = json.Unmarshal(sum, &summary)
	if summary["unavailable"] != float64(1) {
		t.Errorf("summary silently omits unavailable repo: %s", sum)
	}
}

func TestAuditReposUnavailableRemainsVisibleWithDirtyFilter(t *testing.T) {
	dir := roleFixture(t, "")
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "index"), []byte("broken-index"), 0600); err != nil {
		t.Fatal(err)
	}
	// Re-register to prove the real selectors and Cobra path receive this repo.
	if _, err := registry.Register(registry.ProjectConfig{Name: "role-fixture", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	code, out, diag := roleVerb(t, "repos", "--dirty", "--json")
	if code == 0 || !strings.Contains(out, "git status unavailable") || !strings.Contains(out, "role-fixture") {
		t.Fatalf("unavailable repo hidden: code=%d out=%s diag=%s", code, out, diag)
	}
}
func TestAuditReposHealthyEmptyRepositoryIsClean(t *testing.T) {
	roleFixture(t, "")
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	state := repoGitState(context.Background(), "healthy", dir)
	if !state.IsGit || state.Error != "" || state.Dirty != 0 || reposSummary([]repoState{state}).Unavailable != 0 {
		t.Fatalf("healthy control: %+v", state)
	}
}
