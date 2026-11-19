package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacygate"
)

// Re-audit F3: in a confidential or restricted project the two message
// settings never apply (the posture rule decides), yet `privacy show` reported
// ask or block from them and the prefs help said such projects "are refused
// whatever it says". Both now say what the gate does there.
func TestEffectivePrivacyIsTruthfulForClassifiedProjects(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	if err := os.WriteFile(filepath.Join(home, "settings.toml"),
		[]byte("privacy_owner_messages = \"ask\"\nprivacy_other_messages = \"block\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, class := range []privacydata.Classification{privacydata.ClassificationConfidential, privacydata.ClassificationRestricted} {
		e := effectivePrivacy("fixture", privacydata.ProjectPolicy{Classification: class})
		lines := map[string]privacyRuleLine{"owner_messages": e.OwnerMessages, "inserted_content": e.InsertedContent,
			"non_owner_content": e.NonOwnerContent, "unattended_runs": e.UnattendedRuns}
		for a, line := range e.Authorship {
			lines["authorship."+a] = line
		}
		if len(lines) != 4+len(privacygate.AuthorshipValues) {
			t.Fatalf("%s: every authorship must be stated: %v", class, e.Authorship)
		}
		for name, line := range lines {
			if line.Rule != privacygate.RuleLabel || line.Source != privacygate.SourceClassification {
				t.Errorf("%s %s: reported %s from %s; the gate labels and sends there when the posture is satisfied", class, name, line.Rule, line.Source)
			}
			if !strings.Contains(line.Why, string(class)) || !strings.Contains(line.Why, "posture") || !strings.Contains(line.Why, "not applied") {
				t.Errorf("%s %s: why must name the classification, the posture rule and the unused setting: %q", class, name, line.Why)
			}
		}
	}
	// Control: an internal project still reports the settings.
	e := effectivePrivacy("fixture", privacydata.ProjectPolicy{})
	if e.OwnerMessages.Rule != "ask" || e.OwnerMessages.Source != privacygate.SourceGlobal ||
		e.NonOwnerContent.Rule != "block" || e.Authorship["relayed"].Rule != "block" || e.Authorship["owner_composed"].Rule != "ask" {
		t.Fatalf("an internal project must report the two settings: %+v", e)
	}
}

func TestPrivacyMessagePrefsHelpIsTruthfulAboutClassifiedProjects(t *testing.T) {
	seen := 0
	for _, p := range knownPrefs {
		if p.Key != "privacy_owner_messages" && p.Key != "privacy_other_messages" {
			continue
		}
		seen++
		if strings.Contains(p.Desc, "confidential/restricted projects are refused whatever it says") {
			t.Errorf("%s: help still says classified projects are refused whatever the setting says", p.Key)
		}
		for _, want := range []string{"does not apply", "confidential or restricted", "provider posture", "Credentials"} {
			if !strings.Contains(p.Desc, want) {
				t.Errorf("%s: help must state %q: %s", p.Key, want, p.Desc)
			}
		}
		if strings.Contains(p.Desc, "—") {
			t.Errorf("%s: no em-dash in user-facing strings", p.Key)
		}
	}
	if seen != 2 {
		t.Fatalf("expected both privacy message prefs, saw %d", seen)
	}
}
