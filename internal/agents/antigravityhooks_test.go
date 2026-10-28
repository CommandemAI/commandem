package agents

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// initGitRepo creates a minimal real git repository at dir so
// antigravityGitRoot resolution and the .git/info/exclude behavior can be
// exercised against a real git checkout, not a stand-in.
func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
}

func TestInstallAntigravityHookCreatesFileAndExcludesIt(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	created, err := InstallAntigravityHook(sub, "/usr/local/bin/commandem")
	if err != nil {
		t.Fatalf("InstallAntigravityHook: %v", err)
	}
	if !created {
		t.Fatalf("created = false, want true for a fresh install")
	}

	hooksPath := filepath.Join(dir, ".agents", "hooks.json")
	b, err := os.ReadFile(hooksPath)
	if err != nil {
		t.Fatalf("hooks.json not written at the git root: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("hooks.json is not valid JSON: %v", err)
	}
	if _, ok := m[antigravityHookKey]; !ok {
		t.Fatalf("hooks.json missing our key %q: %s", antigravityHookKey, b)
	}

	excludeB, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatalf("read .git/info/exclude: %v", err)
	}
	if !containsSubstring(string(excludeB), ".agents/hooks.json") {
		t.Fatalf(".git/info/exclude missing our entry: %s", excludeB)
	}
}

func TestInstallAntigravityHookAdditiveMergePreservesForeignHooks(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	agentsDir := filepath.Join(dir, ".agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := `{"lint-checker":{"PostToolUse":[{"matcher":"run_command","hooks":[{"type":"command","command":"./scripts/lint.sh","timeout":10}]}]}}`
	if err := os.WriteFile(filepath.Join(agentsDir, "hooks.json"), []byte(foreign), 0o644); err != nil {
		t.Fatal(err)
	}

	created, err := InstallAntigravityHook(dir, "/usr/local/bin/commandem")
	if err != nil {
		t.Fatalf("InstallAntigravityHook: %v", err)
	}
	if created {
		t.Fatalf("created = true, want false (the file already existed)")
	}

	b, _ := os.ReadFile(filepath.Join(agentsDir, "hooks.json"))
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("hooks.json corrupted by install: %v", err)
	}
	if _, ok := m["lint-checker"]; !ok {
		t.Fatalf("foreign hook entry was dropped: %s", b)
	}
	if _, ok := m[antigravityHookKey]; !ok {
		t.Fatalf("our hook entry missing: %s", b)
	}

	// The pre-existing file must NOT trigger the git-exclude convenience --
	// it was already there, possibly deliberately tracked.
	if _, err := os.Stat(filepath.Join(dir, ".git", "info", "exclude")); err == nil {
		b, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
		if containsSubstring(string(b), ".agents/hooks.json") {
			t.Fatalf("a pre-existing hooks.json must not be auto-excluded: %s", b)
		}
	}
}

func TestInstallAntigravityHookRefusesCorruptFile(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	agentsDir := filepath.Join(dir, ".agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentsDir, "hooks.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallAntigravityHook(dir, "/usr/local/bin/commandem"); err == nil {
		t.Fatalf("InstallAntigravityHook over a corrupt file: want an error, got nil")
	}
	// The corrupt bytes must survive untouched.
	b, _ := os.ReadFile(filepath.Join(agentsDir, "hooks.json"))
	if string(b) != "{not json" {
		t.Fatalf("corrupt file was modified: %q", b)
	}
}

func TestInstallAntigravityHookIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	if _, err := InstallAntigravityHook(dir, "/usr/local/bin/commandem"); err != nil {
		t.Fatalf("first install: %v", err)
	}
	hooksPath := filepath.Join(dir, ".agents", "hooks.json")
	before, err := os.Stat(hooksPath)
	if err != nil {
		t.Fatal(err)
	}
	created, err := InstallAntigravityHook(dir, "/usr/local/bin/commandem")
	if err != nil {
		t.Fatalf("second install: %v", err)
	}
	if created {
		t.Fatalf("created = true on the second, byte-identical install")
	}
	after, err := os.Stat(hooksPath)
	if err != nil {
		t.Fatal(err)
	}
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("hooks.json was rewritten on an idempotent re-install (mtime %v -> %v)", before.ModTime(), after.ModTime())
	}
}

func TestRemoveAntigravityHookPreservesForeignHooksAndDeletesWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	if _, err := InstallAntigravityHook(dir, "/usr/local/bin/commandem"); err != nil {
		t.Fatalf("install: %v", err)
	}
	hooksPath := filepath.Join(dir, ".agents", "hooks.json")

	// Add a foreign hook alongside ours, then remove ours: the foreign
	// entry must survive and the file must NOT be deleted.
	b, _ := os.ReadFile(hooksPath)
	var m map[string]json.RawMessage
	_ = json.Unmarshal(b, &m)
	m["other-hook"] = json.RawMessage(`{"PostToolUse":[]}`)
	out, _ := json.Marshal(m)
	if err := os.WriteFile(hooksPath, out, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := RemoveAntigravityHook(dir); err != nil {
		t.Fatalf("RemoveAntigravityHook: %v", err)
	}
	b, err := os.ReadFile(hooksPath)
	if err != nil {
		t.Fatalf("hooks.json deleted even though a foreign hook remained: %v", err)
	}
	var m2 map[string]json.RawMessage
	_ = json.Unmarshal(b, &m2)
	if _, ok := m2[antigravityHookKey]; ok {
		t.Fatalf("our key still present after remove: %s", b)
	}
	if _, ok := m2["other-hook"]; !ok {
		t.Fatalf("foreign hook dropped by remove: %s", b)
	}

	// A second project with ONLY our hook: removal deletes the file.
	dir2 := t.TempDir()
	initGitRepo(t, dir2)
	if _, err := InstallAntigravityHook(dir2, "/usr/local/bin/commandem"); err != nil {
		t.Fatalf("install dir2: %v", err)
	}
	if err := RemoveAntigravityHook(dir2); err != nil {
		t.Fatalf("RemoveAntigravityHook dir2: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir2, ".agents", "hooks.json")); !os.IsNotExist(err) {
		t.Fatalf("hooks.json should have been removed once empty, stat err = %v", err)
	}
}

func TestRemoveAntigravityHookNoOpOnMissingFile(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	if err := RemoveAntigravityHook(dir); err != nil {
		t.Fatalf("RemoveAntigravityHook on a project with no hooks.json: %v", err)
	}
}

func TestAntigravityGitRootResolvesToRepoRoot(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	root := antigravityGitRoot(sub)
	// Compare resolved (symlink-free) paths: macOS temp dirs are often under
	// a symlinked /tmp -> /private/tmp, and git itself reports the resolved
	// path.
	wantReal, _ := filepath.EvalSymlinks(dir)
	gotReal, _ := filepath.EvalSymlinks(root)
	if gotReal != wantReal {
		t.Fatalf("antigravityGitRoot(%q) = %q, want %q", sub, root, dir)
	}
}

func TestAntigravityGitRootNonRepoReturnsInputUnchanged(t *testing.T) {
	dir := t.TempDir() // deliberately not a git repo
	if got := antigravityGitRoot(dir); got != dir {
		t.Fatalf("antigravityGitRoot(non-repo) = %q, want %q unchanged", got, dir)
	}
}

func containsSubstring(haystack, needle string) bool {
	return len(needle) == 0 || (len(haystack) >= len(needle) && indexOfSubstring(haystack, needle) >= 0)
}

func indexOfSubstring(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
