package brief

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The eight chat rules and the one-time migration that turns them on for
// installs saved before they existed (migration chat-rules-2026-12-08).

var chatRuleIDs = []string{
	"ask-options", "american-spelling", "reply-headings", "no-publish",
	"causal", "name-subagents-by-role", "name-things-not-ids", "scannable-replies",
}

func writeConfig(t *testing.T, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(ModuleConfigPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ModuleConfigPath(), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func enabled(c ModuleConfig, id string) bool {
	for _, s := range c.States() {
		if s.ID == id {
			return s.Enabled
		}
	}
	panic("no module " + id)
}

func TestChatRulesAreEightAndDefaultOn(t *testing.T) {
	if strings.Join(ChatFacingModuleIDs, ",") != strings.Join(chatRuleIDs, ",") {
		t.Fatalf("chat-facing ids = %v, want %v", ChatFacingModuleIDs, chatRuleIDs)
	}
	c := DefaultModuleConfig()
	for _, id := range chatRuleIDs {
		if !enabled(c, id) {
			t.Errorf("fresh install: chat rule %s is off", id)
		}
	}
	text := c.ChatDirectiveText()
	if n := strings.Count(text, "\n## ") + 1; n != 8 {
		t.Errorf("chat text has %d sections, want 8", n)
	}
}

func TestCausalChatTextIsShort(t *testing.T) {
	c := DefaultModuleConfig()
	full := c.Render()
	all := c.ChatDirectiveText()
	i := strings.Index(all, "## Causal design")
	if i < 0 {
		t.Fatal("causal missing from chat text")
	}
	chat := all[i:]
	if j := strings.Index(chat[3:], "\n## "); j >= 0 {
		chat = chat[:j+3]
	}
	if len(chat) > 700 {
		t.Errorf("causal chat text is %d bytes; keep it short", len(chat))
	}
	if !strings.Contains(full, "- Fix only what the evidence convicts.") {
		t.Errorf("the instruction-file text must keep the full causal body")
	}
	if strings.Contains(chat, "- Fix only what the evidence convicts.") {
		t.Errorf("chat text must not repeat the full body")
	}
}

func TestMigrationTurnsChatRulesOnOnceForExistingInstall(t *testing.T) {
	isolate(t)
	// Saved before the rules existed: no_publish and causal saved OFF, one
	// rule the user turned off on purpose, workbench left alone.
	writeConfig(t, "[secrets]\nenabled = true\n[no_publish]\nenabled = false\n[causal]\nenabled = false\n[reply_headings]\nenabled = false\n")
	c := LoadModuleConfig()
	for _, id := range []string{"no-publish", "causal"} {
		if !enabled(c, id) {
			t.Errorf("%s must be forced on even though saved off", id)
		}
	}
	// reply_headings was saved, so it counts as set and stays off.
	if enabled(c, "reply-headings") {
		t.Errorf("a saved-off rule outside the forced pair must stay off")
	}
	for _, id := range []string{"ask-options", "american-spelling", "name-subagents-by-role", "name-things-not-ids", "scannable-replies"} {
		if !enabled(c, id) {
			t.Errorf("unset rule %s must come on", id)
		}
	}
	if enabled(c, "workbench") {
		t.Errorf("the migration must not touch non-chat modules")
	}
	// Later the user turns two off; they stay off, including no-publish.
	_ = c.SetEnabled("no-publish", false)
	_ = c.SetEnabled("scannable-replies", false)
	if err := SaveModuleConfig(c); err != nil {
		t.Fatal(err)
	}
	c = LoadModuleConfig()
	if enabled(c, "no-publish") || enabled(c, "scannable-replies") {
		t.Errorf("migration re-ran: a later off did not stay off")
	}
	// And it did not rewrite the file on a plain second load.
	b1, _ := os.ReadFile(ModuleConfigPath())
	LoadModuleConfig()
	b2, _ := os.ReadFile(ModuleConfigPath())
	if string(b1) != string(b2) {
		t.Errorf("second load rewrote the config")
	}
}

func TestFreshInstallIsStampedSoAnOffSurvivesSave(t *testing.T) {
	isolate(t)
	c := LoadModuleConfig() // no file
	_ = c.SetEnabled("no-publish", false)
	if err := SaveModuleConfig(c); err != nil {
		t.Fatal(err)
	}
	if enabled(LoadModuleConfig(), "no-publish") {
		t.Errorf("a fresh install's saved off was overridden by the migration")
	}
}

// Owner 2026-12-08: a sub-agent gets its role name when it is started and
// joins the squadron under that name; the rule says why.
func TestNameSubagentsRuleNamesAtSpawnAndJoin(t *testing.T) {
	m, ok := extraByID("name-subagents-by-role")
	if !ok {
		t.Fatal("name-subagents-by-role is not registered")
	}
	for _, want := range []string{
		"never just \"my sub-agent\" or \"a sub-agent\"",
		"Give each sub-agent that name when you start it",
		"join it to the squadron under the same name",
		"Why: on 2026-12-08 the owner",
	} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("rule body lacks %q", want)
		}
	}
}
