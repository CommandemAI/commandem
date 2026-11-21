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
		{"swaps the provider and takes the next number", "quantem-codex-4", "claude", used("quantem-codex-4", "quantem-claude-1"), "quantem-claude-2", true},
		{"first of its kind keeps the plain base", "quantem-codex-4", "claude", used("quantem-codex-4"), "quantem-claude", true},
		{"a plain base already taken counts as one", "quantem-codex", "claude", used("quantem-codex", "quantem-claude"), "quantem-claude-2", true},
		{"switching back numbers past every alias", "quantem-claude-2", "codex", used("quantem-claude-2", "quantem-codex-4", "quantem-claude-1"), "quantem-codex-5", true},
		{"no provider word is never touched", "quantem-docs-3", "claude", used("quantem-docs-3"), "", false},
		{"only whole segments count", "quantem-codexx-1", "claude", used("quantem-codexx-1"), "", false},
		{"same provider is a no-op", "quantem-claude-1", "claude", used("quantem-claude-1"), "", false},
		{"a non-provider agent leaves the name", "quantem-codex-1", "api:work", used("quantem-codex-1"), "", false},
		{"ACP preset can also switch away", "fixture-copilot-2", "local", used("fixture-copilot-2"), "fixture-local", true},
		{"ACP preset already names provider", "fixture-cursor-2", "acp:cursor", used("fixture-cursor-2"), "", false},
		{"custom ACP profile named local isn't the local engine", "fixture-claude", "acp:local", used("fixture-claude"), "", false},
		{"words after the provider are kept", "quantem-codex-review-3", "gemini", used("quantem-codex-review-3"), "quantem-gemini-review", true},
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
	if got := RenameNoticeSelf("quantem-codex-4", "quantem-claude-2"); got != "This tab is now @quantem-claude-2. @quantem-codex-4 still reaches it." {
		t.Fatalf("self notice: %q", got)
	}
	if got := RenameNoticeOthers("quantem-codex-4", "quantem-claude-2"); got != "@quantem-codex-4 is now @quantem-claude-2; @quantem-codex-4 still reaches it." {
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
