package brief

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const replyHeadingsHeading = "Format longer replies with headings"

// Owner decision 2026-11-17: every agent is asked to put markdown headings in
// longer replies. Hand-labeled real Codex replies almost never used headings
// (2 titles in 32 long October replies) and detecting plain colon lines
// failed blind (0 of 7 precision), so the format has to come from the agent.
func TestReplyHeadingsDirectiveInEveryGuidanceFile(t *testing.T) {
	root := guidanceCoreFixture(t, false) // temp HOME and COMMANDEM_HOME
	composed := Compose(ComposeInput{Modules: LoadModuleConfig()})
	plan, err := PlanGuidance(root, composed, true, false)
	if err != nil {
		t.Fatal("plan:", err)
	}
	if _, err := plan.Apply(WriteOrigin{Writer: "brief_apply", Trigger: "explicit"}); err != nil {
		t.Fatal("apply:", err)
	}
	for _, name := range guidanceNames {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, want := range []string{
			"## " + replyHeadingsHeading,
			"more than about 12 lines",
			"never a plain line ending in a colon",
			"short replies stay plain",
			"No headings inside code blocks",
		} {
			if !strings.Contains(s, want) {
				t.Errorf("%s missing %q", name, want)
			}
		}
	}
}

func TestReplyHeadingsTextStaysClean(t *testing.T) {
	m, ok := extraByID("reply-headings")
	if !ok {
		t.Fatal("module reply-headings is not registered")
	}
	if !m.DefaultOn {
		t.Error("reply-headings must be on for a fresh install")
	}
	if strings.Contains(m.Body, "—") || strings.Contains(m.Heading, "—") {
		t.Error("no em-dashes in directive text")
	}
}

// An existing install (saved config that predates the module) is "not
// configured": the module stays off until `onboard --enable reply-headings`.
func TestReplyHeadingsOffForExistingInstallUntilEnabled(t *testing.T) {
	isolate(t)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	// Already past chat-rules-2026-12-08 (which would turn it on once).
	old := "migrations = \"chat-rules-2026-12-08\"\n[privacy]\nenabled = true\n[secrets]\nenabled = true\n[finish_honestly]\nenabled = true\ntests = \"local\"\n[commit_hygiene]\nenabled = false\n"
	if err := os.MkdirAll(filepath.Dir(ModuleConfigPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ModuleConfigPath(), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	c := LoadModuleConfig()
	if strings.Contains(c.Render(), "## "+replyHeadingsHeading) {
		t.Fatal("reply-headings rendered for an existing install that never enabled it")
	}
	if err := c.SetEnabled("reply-headings", true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.Render(), "## "+replyHeadingsHeading) {
		t.Fatal("enabling reply-headings did not render it")
	}
}
