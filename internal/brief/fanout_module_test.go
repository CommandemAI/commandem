package brief

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fanOutHeading = "Fan out by default: dispatch parallel work without being asked"

// Owner decision 2026-11-28: the owner kept having to ask for parallel agents.
// Nothing instructed an agent to fan out, so agents defaulted to serial work.
func TestFanOutDirectiveInEveryGuidanceFile(t *testing.T) {
	root := guidanceCoreFixture(t, false)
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
		for _, want := range fanOutPhrases {
			if !strings.Contains(s, want) {
				t.Errorf("%s missing %q", name, want)
			}
		}
	}
}

var fanOutPhrases = []string{
	"## " + fanOutHeading,
	"2 or more file-disjoint tasks",
	"without asking",
	"squadron",
	"3 build lanes",
	"8 Codex workbenches and 4 per other provider",
	"under 75 percent",
	"load and disk headroom",
	"by name",
	"reserved files",
	"idle headroom with a waiting backlog",
	"commandem usage --fleet --json",
}

func TestFanOutTextStaysClean(t *testing.T) {
	m, ok := extraByID("fan-out")
	if !ok {
		t.Fatal("module fan-out is not registered")
	}
	if m.Heading != fanOutHeading {
		t.Errorf("heading = %q", m.Heading)
	}
	if !m.DefaultOn {
		t.Error("fan-out must be on for a fresh install")
	}
	if strings.Contains(m.Body, "—") || strings.Contains(m.Heading, "—") {
		t.Error("no em-dashes in directive text")
	}
	for _, want := range fanOutPhrases[1:] {
		if !strings.Contains(m.Body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

func TestFanOutOffForExistingInstallUntilEnabled(t *testing.T) {
	isolate(t)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	old := "[privacy]\nenabled = true\n[secrets]\nenabled = true\n[finish_honestly]\nenabled = true\ntests = \"local\"\n[commit_hygiene]\nenabled = false\n"
	if err := os.MkdirAll(filepath.Dir(ModuleConfigPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ModuleConfigPath(), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	c := LoadModuleConfig()
	if strings.Contains(c.Render(), "## "+fanOutHeading) {
		t.Fatal("fan-out rendered for an existing install that never enabled it")
	}
	if err := c.SetEnabled("fan-out", true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.Render(), "## "+fanOutHeading) {
		t.Fatal("enabling fan-out did not render it")
	}
}
