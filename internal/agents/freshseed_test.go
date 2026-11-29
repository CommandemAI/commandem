package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/support"
)

// freshSeedEnv gives a private HOME and support dir with one project that has
// shared memory under the canonical ~/.claude home.
func freshSeedEnv(t *testing.T) (work string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "cm"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	work = filepath.Join(root, "proj")
	dir := filepath.Join(root, ".claude", "projects", claude.EncodePath(work), "memory")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "MEMORY.md"), []byte("- deploy only from main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return work
}

func TestFreshStartSeedCarriesForCodexNotForClaudeUnderCanonicalHome(t *testing.T) {
	work := freshSeedEnv(t)
	// Memory is Claude's own notes: it never crosses to another provider
	// (mission m-1e4d50a3).
	if text, note := freshStartSeed("codex", ChatOpts{WorkingDir: work}, true, ""); strings.Contains(text, "deploy only from main") || strings.Contains(note, "project memory") {
		t.Fatalf("codex fresh start must not carry Claude memory: %q / %q", text, note)
	}
	// Claude under ~/.claude auto-loads that memory itself: no duplicate.
	if text, _ := freshStartSeed("claude", ChatOpts{WorkingDir: work}, true, ""); text != "" {
		t.Fatalf("claude under the canonical home must not duplicate memory: %q", text)
	}
	// Claude under a named account home does not auto-load ~/.claude memory.
	acct := filepath.Join(filepath.Dir(work), "acct")
	if text, _ := freshStartSeed("claude", ChatOpts{WorkingDir: work, AgentHome: acct}, true, ""); !strings.Contains(text, "deploy only from main") {
		t.Fatalf("claude under an account home must get the shared memory: %q", text)
	}
}

func TestFreshStartSeedGates(t *testing.T) {
	work := freshSeedEnv(t)
	cases := map[string]struct {
		opts  ChatOpts
		fresh bool
	}{
		"resuming":  {ChatOpts{WorkingDir: work}, false},
		"fork":      {ChatOpts{WorkingDir: work, Fork: true}, true},
		"incognito": {ChatOpts{WorkingDir: work, Incognito: true}, true},
		"strict":    {ChatOpts{WorkingDir: work, PrivacyMode: PrivacyStrict}, true},
		"no seed":   {ChatOpts{WorkingDir: work, NoSeed: true}, true},
	}
	for name, c := range cases {
		if text, note := freshStartSeed("codex", c.opts, c.fresh, ""); text != "" || note != "" {
			t.Errorf("%s: must carry nothing, got %q", name, text)
		}
	}
}

func TestFreshStartSeedPreferenceOff(t *testing.T) {
	work := freshSeedEnv(t)
	off := false
	if err := support.SavePreferences(support.Preferences{FreshChatContext: &off}); err != nil {
		t.Fatal(err)
	}
	if text, _ := freshStartSeed("codex", ChatOpts{WorkingDir: work}, true, ""); text != "" {
		t.Fatalf("fresh_chat_context=false must carry nothing: %q", text)
	}
}
