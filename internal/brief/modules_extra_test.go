package brief

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var defaultOnHeadings = []string{
	"Ask with options, never prose questions",
	"Isolate concurrent repository work in a small pool of workbenches",
	"Keep the roadmap current",
	"Scope board posts to the project they're about",
	"Repository visibility: never publish without approval",
	"Wait for background work without sleep loops",
	"Renaming a project folder: migrate its chat history",
	"Use American spelling",
	"Format longer replies with headings",
	"Causal design: every change explains itself",
}

var defaultOffHeadings = []string{
	"Validate an experiment on a sample before the full run",
	"Coordinating lanes: a silent lane is a usage problem until proven otherwise",
}

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
}

func TestFreshInstallRendersDefaultOnSet(t *testing.T) {
	isolate(t)
	c := LoadModuleConfig() // no config file: fresh install
	out := c.Render()
	for _, h := range defaultOnHeadings {
		if !strings.Contains(out, "## "+h) {
			t.Errorf("fresh install missing default-on section %q", h)
		}
	}
	for _, h := range defaultOffHeadings {
		if strings.Contains(out, "## "+h) {
			t.Errorf("default-off section %q rendered on a fresh install", h)
		}
	}
	if !strings.Contains(out, "```options-multi") {
		t.Errorf("ask-options must carry the options-multi guidance")
	}
}

func TestBundledToggleOffOn(t *testing.T) {
	isolate(t)
	c := LoadModuleConfig()
	if err := c.SetEnabled("workbench", false); err != nil {
		t.Fatal(err)
	}
	if err := c.SetEnabled("lanes", true); err != nil {
		t.Fatal(err)
	}
	if err := SaveModuleConfig(c); err != nil {
		t.Fatal(err)
	}
	got := LoadModuleConfig().Render()
	if strings.Contains(got, "## Isolate concurrent") {
		t.Errorf("workbench disabled but still rendered")
	}
	if !strings.Contains(got, "## Coordinating lanes") || !strings.Contains(got, "under about 5 sentences") {
		t.Errorf("lanes enabled but missing, or missing the plain-language bullet")
	}
	// Back on: persisted and rendered.
	c = LoadModuleConfig()
	_ = c.SetEnabled("workbench", true)
	if err := SaveModuleConfig(c); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(LoadModuleConfig().Render(), "## Isolate concurrent") {
		t.Errorf("workbench re-enabled but not rendered")
	}
	if err := c.SetEnabled("nope", true); err == nil {
		t.Errorf("unknown id must error")
	}
}

func TestDuplicateHeadingSuppressed(t *testing.T) {
	c := DefaultModuleConfig()
	prose := "## keep  the roadmap CURRENT\n\nmy own text\n\n```\n## Ask with options, never prose questions\n```\n"
	skipped := c.SkippedFor(prose)
	if len(skipped) != 1 || skipped[0].ID != "roadmap" {
		t.Fatalf("want only roadmap skipped (fenced heading must not count), got %+v", skipped)
	}
	out := Compose(ComposeInput{Modules: c, Directives: prose})
	if n := strings.Count(strings.ToLower(out), "the roadmap current\n"); n != 1 {
		t.Errorf("roadmap heading appears %d times, want exactly 1 (the user's)", n)
	}
	if !strings.Contains(out, "my own text") || !strings.Contains(out, "## Ask with options") {
		t.Errorf("user prose preserved and other modules still render:\n%s", out)
	}
}

// An existing install: a config written before bundled modules existed must
// still parse, keep its four choices, and NOT silently gain the new text.
func TestExistingConfigStaysUnchanged(t *testing.T) {
	isolate(t)
	old := "[privacy]\nenabled = true\npseudonym = \"X\"\nhide_email = false\n[secrets]\nenabled = false\n" +
		"[finish_honestly]\nenabled = true\ntests = \"remote\"\n[commit_hygiene]\nenabled = true\n"
	if err := os.MkdirAll(filepath.Dir(ModuleConfigPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ModuleConfigPath(), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	c := LoadModuleConfig()
	if c.Secrets.Enabled || !c.CommitHygiene.Enabled || c.FinishHonestly.Tests != "remote" || c.Privacy.Pseudonym != "X" {
		t.Fatalf("original keys not honored: %+v", c)
	}
	for _, s := range c.States()[4:] {
		if s.Enabled && !isChatRule(s.ID) { // the chat-rules migration turns those on
			t.Errorf("bundled module %s turned on for an existing install", s.ID)
		}
	}
	want := ModuleConfig{Privacy: c.Privacy, FinishHonestly: c.FinishHonestly, CommitHygiene: c.CommitHygiene}
	for _, id := range ChatFacingModuleIDs {
		_ = want.SetEnabled(id, true)
	}
	if c.Render() != want.Render() {
		t.Errorf("existing install render changed beyond the chat rules")
	}
	// Opting in through onboard (save) persists and then wins over defaults.
	_ = c.SetEnabled("workbench", true)
	if err := SaveModuleConfig(c); err != nil {
		t.Fatal(err)
	}
	c2 := LoadModuleConfig()
	if !c2.Workbench.Enabled || c2.Lanes.Enabled {
		t.Errorf("saved config not honored: workbench=%v lanes=%v", c2.Workbench.Enabled, c2.Lanes.Enabled)
	}
	// A corrupt file falls back to the fresh-install defaults.
	_ = os.WriteFile(ModuleConfigPath(), []byte("[[[not toml"), 0o644)
	if !LoadModuleConfig().AskOptions.Enabled {
		t.Errorf("corrupt config should fall back to defaults")
	}
}

func isChatRule(id string) bool {
	for _, c := range ChatFacingModuleIDs {
		if c == id {
			return true
		}
	}
	return false
}

func TestPersonaCoreIgnoresBundled(t *testing.T) {
	a := DefaultModuleConfig()
	b := a
	b.Workbench.Enabled = false
	if a.Core() != b.Core() {
		t.Errorf("Core must ignore bundled modules")
	}
	if got := b.WithCore(a); got.Workbench.Enabled {
		t.Errorf("WithCore must leave bundled modules alone")
	}
}

// The bundled workbench module teaches the pool workflow (take / land / keep,
// builds through slot run, rm only via commandem) and no longer the
// per-task `land --rm` habit that produced 102 registered workbenches.
func TestWorkbenchModuleTeachesPoolWorkflow(t *testing.T) {
	isolate(t)
	out := LoadModuleConfig().Render()
	i := strings.Index(out, "## Isolate concurrent repository work in a small pool of workbenches")
	if i < 0 {
		t.Fatal("workbench module missing")
	}
	sec := out[i:]
	if j := strings.Index(sec[3:], "\n## "); j >= 0 {
		sec = sec[:j+3]
	}
	for _, want := range []string{"commandem workbench take <provider> <project>", "commandem slot run --", "commandem workbench land", "commandem workbench rm", "no `--rm`"} {
		if !strings.Contains(sec, want) {
			t.Errorf("pool wording missing %q", want)
		}
	}
	if strings.Contains(sec, "land with `--rm`") || strings.Contains(sec, "durable workbench rather") {
		t.Errorf("old per-task wording survived:\n%s", sec)
	}
}

// Mission m-a169a43c: agents wrap owner-run commands in an owner-run fence so the
// chat can offer "Run in Terminal". The directive must teach exactly that tag,
// and must tell agents that plain sh blocks get no button.
func TestAskOptionsModuleTeachesOwnerRunFence(t *testing.T) {
	var body string
	for _, m := range extraModules {
		if m.ID == "ask-options" {
			body = m.Body
		}
	}
	for _, want := range []string{"```owner-run", "Run in Terminal", "single line", "never execute"} {
		if !strings.Contains(body, want) {
			t.Errorf("ask-options directive lost %q", want)
		}
	}
}
