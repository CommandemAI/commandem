package localchat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mission m-8edbf066. The local engine has no instruction-file loader, so
// BuildSystemPrompt is its whole briefing. Besides CLAUDE.md it must carry
// the chat directives every other agent gets (brief.ChatDirectiveText) and
// AGENTS.md, and a required rule must survive the cap whatever the repo
// prose does.
func briefingDir(t *testing.T, claude, agents string) string {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(claude), 0o600); err != nil {
		t.Fatal(err)
	}
	if agents != "" {
		if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(agents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func managed(rules string) string {
	return "\n<!-- commandem:managed:start -->\n### Standing directives\n" + rules +
		"## Lessons from your own history\nold lesson\n<!-- commandem:managed:end -->\n"
}

func TestBuildSystemPromptKeepsRequiredRulesUnderTheCap(t *testing.T) {
	filler := strings.Repeat("repository prose that is not a rule\n", 400)
	dir := briefingDir(t,
		"# Arch\n"+filler+managed("## Keep the roadmap current\nROADMAP-RULE\n"),
		"# Agents guide\n"+filler+managed("## Agent only rule\nAGENTS-ONLY-RULE\n"))
	got := BuildSystemPrompt(dir, "proj")
	if len(got) > systemPromptCap {
		t.Fatalf("prompt is %d bytes, cap %d", len(got), systemPromptCap)
	}
	for _, want := range []string{"ROADMAP-RULE", "AGENTS-ONLY-RULE", "options-multi", "# Arch"} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt lost %q", want)
		}
	}
	if strings.Contains(got, "old lesson") {
		t.Error("a historical lesson displaced a standing rule")
	}
}

// The managed block is mirrored into CLAUDE.md and AGENTS.md by brief; the
// same rules must not be spent twice.
func TestBuildSystemPromptDoesNotRepeatAnIdenticalStandingBlock(t *testing.T) {
	block := managed("## Keep the roadmap current\nROADMAP-RULE\n")
	dir := briefingDir(t, "# A\n"+block, "# B\n"+block)
	if n := strings.Count(BuildSystemPrompt(dir, "p"), "ROADMAP-RULE"); n != 1 {
		t.Fatalf("identical standing block appeared %d times, want 1", n)
	}
}

// With no AGENTS.md and no managed block the chat directives still ride.
func TestBuildSystemPromptCarriesChatDirectivesWithoutGuides(t *testing.T) {
	dir := briefingDir(t, "# plain guide\n", "")
	got := BuildSystemPrompt(dir, "p")
	if !strings.Contains(got, "options-multi") || !strings.Contains(got, "# plain guide") {
		t.Fatalf("prompt = %q", got)
	}
}
