package announce

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func used(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

func TestSwitchedName(t *testing.T) {
	cases := []struct {
		name, old, agent string
		used             map[string]bool
		want             string
		ok               bool
	}{
		{"swaps the provider and takes the next number", "project1-codex-4", "claude", used("project1-codex-4", "project1-claude-1"), "project1-claude-2", true},
		{"first of its kind keeps the plain base", "project1-codex-4", "claude", used("project1-codex-4"), "project1-claude", true},
		{"a plain base already taken counts as one", "project1-codex", "claude", used("project1-codex", "project1-claude"), "project1-claude-2", true},
		{"switching back numbers past every alias", "project1-claude-2", "codex", used("project1-claude-2", "project1-codex-4", "project1-claude-1"), "project1-codex-5", true},
		{"no provider word is never touched", "project1-docs-3", "claude", used("project1-docs-3"), "", false},
		{"only whole segments count", "project1-codexx-1", "claude", used("project1-codexx-1"), "", false},
		{"same provider is a no-op", "project1-claude-1", "claude", used("project1-claude-1"), "", false},
		{"a non-provider agent leaves the name", "project1-codex-1", "api:work", used("project1-codex-1"), "", false},
		{"ACP preset can also switch away", "fixture-copilot-2", "local", used("fixture-copilot-2"), "fixture-local", true},
		{"ACP preset already names provider", "fixture-cursor-2", "acp:cursor", used("fixture-cursor-2"), "", false},
		{"custom ACP profile named local isn't the local engine", "fixture-claude", "acp:local", used("fixture-claude"), "", false},
		{"words after the provider are kept", "project1-codex-review-3", "gemini", used("project1-codex-review-3"), "project1-gemini-review", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := SwitchedName(c.old, c.agent, c.used)
			if got != c.want || ok != c.ok {
				t.Fatalf("SwitchedName(%q,%q) = %q,%v want %q,%v", c.old, c.agent, got, ok, c.want, c.ok)
			}
			if ok && !ValidName(got) {
				t.Fatalf("result %q is not a valid name", got)
			}
		})
	}
}

func TestRenameNoticesMatchSharedContract(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Notices struct {
			Self   string `json:"self"`
			Others string `json:"others"`
		} `json:"announce_rename_notices"`
		Providers []string `json:"announce_provider_words"`
	}
	if err := json.Unmarshal(body, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Notices.Self != "This tab is now @{new}. @{old} still reaches it." ||
		fixture.Notices.Others != "@{old} is now @{new}; @{old} still reaches it." {
		t.Fatalf("vocab notices: %+v", fixture.Notices)
	}
	if got := RenameNoticeSelf("project1-codex-4", "project1-claude-2"); got != "This tab is now @project1-claude-2. @project1-codex-4 still reaches it." {
		t.Fatalf("self notice: %q", got)
	}
	if got := RenameNoticeOthers("project1-codex-4", "project1-claude-2"); got != "@project1-codex-4 is now @project1-claude-2; @project1-codex-4 still reaches it." {
		t.Fatalf("others notice: %q", got)
	}
	want := map[string]bool{"claude": true, "codex": true, "gemini": true, "antigravity": true, "local": true, "grok": true, "copilot": true, "opencode": true, "cursor": true}
	if len(fixture.Providers) != len(want) {
		t.Fatalf("provider words: %v", fixture.Providers)
	}
	for _, p := range fixture.Providers {
		if !want[p] {
			t.Fatalf("unexpected provider word %q", p)
		}
	}
}
