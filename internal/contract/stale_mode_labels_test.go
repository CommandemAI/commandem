package contract

import (
	"os"
	"strings"
	"testing"
)

// The owner's mode picker is Plan, Ask, Auto, Custom auto (stored key full_auto)
// plus a YOLO toggle. These retired labels must not return in user-facing text.
func TestNoStaleModeLabelsInUserFacingText(t *testing.T) {
	vocab, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	disclosure, err := os.ReadFile("../../menubar/Sources/CommandemMenuBar/ProviderPermissionDisclosure.swift")
	if err != nil {
		t.Fatal(err)
	}
	settings, err := os.ReadFile("../../menubar/Sources/CommandemMenuBar/SettingsWindow.swift")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, text string
		stale      []string
	}{
		{"vocab display labels", string(vocab), []string{`"full_auto": "Full auto"`, `"antigravity_full_auto_preview": "Full auto (Preview)"`, `"guarded_auto": "Guarded auto"`}},
		{"provider disclosure", string(disclosure), []string{"Full access auto-approves", "Full access ordinary calls", "native Full access"}},
		{"settings picker", string(settings), []string{"True full auto", "TRUE FULL AUTO", "Guarded auto behavior"}},
	}
	for _, c := range cases {
		for _, s := range c.stale {
			if strings.Contains(c.text, s) {
				t.Errorf("%s still carries stale label %q", c.name, s)
			}
		}
	}
	if ChatModeLabelFullAuto != "Custom auto" || ChatModeLabelAntigravityFullAutoPreview != "Custom auto (Preview)" {
		t.Errorf("Go labels = %q, %q", ChatModeLabelFullAuto, ChatModeLabelAntigravityFullAutoPreview)
	}
}
