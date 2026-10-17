package main

import (
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/provider"
)

// Exercise actual Cobra staging and its persisted IPC identity, rather than
// only the address validator that previously hid case-folded routing.
func TestAnnounceCaseDistinctAPIProfileStaging(t *testing.T) {
	const lane = "@11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name, from, to, inheritedAgent, inheritedAddress string
		wantCode                                         int
		wantFrom, wantTo                                 string
	}{
		{"bare distinct profiles", "api:TeamCase.v2", "api:teamcase.v2", "", "", 0, "api:TeamCase.v2", "api:teamcase.v2"},
		{"exact distinct profiles", "api:TeamCase.v2" + lane, "api:teamcase.v2" + lane, "", "", 0, "api:TeamCase.v2" + lane, "api:teamcase.v2" + lane},
		{"inherited exact sender", "", "api:teamcase.v2", "api:TeamCase.v2", "api:TeamCase.v2" + lane, 0, "api:TeamCase.v2" + lane, "api:teamcase.v2"},
		{"inherited profile mismatch", "", "codex", "api:TeamCase.v2", "api:teamcase.v2" + lane, 2, "", ""},
		{"opposite case cannot vouch for sender", "api:TeamCase.v2" + lane, "api:TeamCase.v2", "", "api:teamcase.v2" + lane, 2, "", ""},
		{"ordinary provider compatible", "Claude", "CODEX", "", "", 0, "claude", "codex"},
		{"unknown profile preserved for watcher", "claude", "api:NotConfigured.v3", "", "", 0, "claude", "api:NotConfigured.v3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("HOME", root)
			t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
			t.Setenv("COMMANDEM_CHAT_AGENT", tc.inheritedAgent)
			t.Setenv("COMMANDEM_CHAT_ADDRESS", tc.inheritedAddress)
			t.Setenv("COMMANDEM_CHAT_PROJECT", "")
			registerForTest(t, "routing-fixture", t.TempDir())
			for _, name := range []string{"TeamCase.v2", "teamcase.v2"} {
				if err := provider.Save(provider.Profile{Name: name, Family: "openai-compatible", BaseURL: "https://example.invalid/v1"}); err != nil {
					t.Fatal(err)
				}
				profile, err := provider.Get(name)
				if err != nil || profile.Name != name {
					t.Fatalf("synthetic profile identity = %q, %v", profile.Name, err)
				}
			}
			args := []string{"announce", "routing-fixture", "synthetic routing witness", "--to", tc.to, "--json"}
			if tc.from != "" {
				args = append(args, "--from", tc.from)
			}
			code, out := execVerb(t, args...)
			records, err := announce.List()
			if err != nil {
				t.Fatal(err)
			}
			if code != tc.wantCode {
				t.Errorf("actual CLI exit = %d, want %d; %s", code, tc.wantCode, out)
			}
			if tc.wantCode != 0 {
				if len(records) != 0 {
					t.Errorf("refusal staged %d notes", len(records))
				}
				return
			}
			if len(records) != 1 {
				t.Fatalf("actual staged records = %d, want 1; %s", len(records), out)
			}
			if records[0].From != tc.wantFrom || records[0].To != tc.wantTo {
				t.Errorf("actual staged identity from=%q to=%q, want from=%q to=%q", records[0].From, records[0].To, tc.wantFrom, tc.wantTo)
			}
		})
	}
}
