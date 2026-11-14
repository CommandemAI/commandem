package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacyreceipt"
)

func TestUserTurnDecodesAuthorshipAdditively(t *testing.T) {
	var turn userTurn
	if err := json.Unmarshal([]byte(`{"text":"hi","authorship":"owner_relayed"}`), &turn); err != nil {
		t.Fatal(err)
	}
	if turn.Authorship != "owner_relayed" {
		t.Fatalf("authorship = %q", turn.Authorship)
	}
	var old userTurn
	if err := json.Unmarshal([]byte(`{"text":"hi"}`), &old); err != nil || old.Authorship != "" {
		t.Fatalf("an old client line must still decode with empty authorship: %+v %v", old, err)
	}
}

func TestPrivacyPreflightReceiptCarriesTurnAuthorship(t *testing.T) {
	for _, tc := range []struct {
		name, declared, want string
		agentEnv             bool
	}{
		{"owner composed reaches the receipt", "owner_composed", "owner_composed", false},
		{"missing is unknown", "", "unknown", false},
		{"agent env cannot claim owner", "owner_composed", "agent", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			if tc.agentEnv {
				t.Setenv("COMMANDEM_AGENT_RUN", "1")
			}
			opts := privacyAuthorshipOpts(ChatOpts{WorkingDir: t.TempDir()}, userTurn{Authorship: tc.declared})
			if err := privacyPreflight(opts, "local", "hello", false, privacyRecoveryTurn); err != nil {
				t.Fatal(err)
			}
			got, _ := privacyreceipt.Recent(1)
			if len(got) != 1 || got[0].Authorship != tc.want || got[0].TriggerKind != "chat_turn" {
				t.Fatalf("receipt = %+v, want chat_turn/%s", got, tc.want)
			}
		})
	}
}

func TestBatchAuthorshipNeverUpgradesAMix(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want string
	}{
		{"empty", nil, "unknown"},
		{"all composed", []string{"owner_composed", "owner_composed"}, "owner_composed"},
		{"composed and relayed", []string{"owner_composed", "owner_relayed"}, "owner_relayed"},
		{"owner and automatic", []string{"owner_composed", "automatic"}, "unknown"},
		{"owner and missing", []string{"owner_composed", ""}, "unknown"},
	}
	for _, tc := range cases {
		var origins []privacyQueuedOrigin
		for _, a := range tc.in {
			origins = append(origins, privacyQueuedOrigin{Authorship: a})
		}
		if got := batchAuthorship(origins); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPrivacyPreflightEmitsContentFreeLabelForOwnerText(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	var got []ChatPrivacyLabel
	opts := privacyAuthorshipOpts(ChatOpts{WorkingDir: t.TempDir()}, userTurn{Authorship: "owner_relayed"})
	opts.privacyLabel = func(l ChatPrivacyLabel) { got = append(got, l) }
	if err := privacyPreflight(opts, "local", "mail jane.doe@gmail.com", false, privacyRecoveryTurn); err != nil {
		t.Fatalf("owner-relayed email must be admitted: %v", err)
	}
	if len(got) != 1 || got[0].RuleID != "owner_label" || !got[0].InsertedContent || len(got[0].Categories) != 1 || got[0].Categories[0] != "email_address" {
		t.Fatalf("label = %+v", got)
	}
	ev := privacyLabelEvent(got[0], "m-1")
	b, _ := json.Marshal(ev)
	if ev.Event != "notice" || ev.UserMessageID != "m-1" || strings.Contains(string(b), "jane") || strings.Contains(string(b), "gmail") {
		t.Fatalf("label event must be a content-free notice: %s", b)
	}
	// Unattended with the same claim: logged under the non-owner rule as an
	// agent, never as the owner's (owner decision 2026-11-13, log only).
	got = nil
	un := opts
	un.Unattended = true
	if err := privacyPreflight(un, "local", "mail jane.doe@gmail.com", false, privacyRecoveryTurn); err != nil {
		t.Fatalf("unattended personal data must be admitted and logged: %v", err)
	}
	if len(got) != 1 || got[0].RuleID != "log_only_default" || got[0].Authorship != "agent" || got[0].InsertedContent {
		t.Fatalf("unattended label = %+v", got)
	}
	// With the opt-in stricter rule for non-owner text it is refused, no label.
	got = nil
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_HOME"), "settings.toml"), []byte("privacy_other_messages = \"ask\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := privacyPreflight(un, "local", "mail jane.doe@gmail.com", false, privacyRecoveryTurn); err == nil || len(got) != 0 {
		t.Fatalf("unattended under ask must refuse with no label: err=%v labels=%v", err, got)
	}
}

// CONTROL (slice 6): COMMANDEM_AGENT_RUN / COMMANDEM_PLUGIN with an ack flag
// and an owner claim is never the owner. By default its personal data is
// logged as an agent's; when the owner asked to be asked about non-owner text
// it is refused, and its ack flag does not answer. Before the fix
// privacyPreflight cleared the override origin but not PrivacyAcknowledged.
func TestAgentEnvCannotClaimOwnerOrAck(t *testing.T) {
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(env, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("COMMANDEM_HOME", home)
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			t.Setenv(env, "1")
			turn := userTurn{Authorship: "owner_composed", PrivacyOrigin: "owner", PrivacyMessageID: "m-1"}
			var got []ChatPrivacyLabel
			opts := privacyAuthorshipOpts(ChatOpts{WorkingDir: t.TempDir()}, turn)
			opts.privacyLabel = func(l ChatPrivacyLabel) { got = append(got, l) }
			if err := privacyPreflight(opts, "local", "mail jane.doe@gmail.com", false, privacyRecoveryTurn); err != nil {
				t.Fatalf("%s: default is log only: %v", env, err)
			}
			if len(got) != 1 || got[0].Authorship != "agent" || got[0].RuleID != "log_only_default" {
				t.Fatalf("%s: an agent process took the owner rule: %+v", env, got)
			}
			if err := os.WriteFile(filepath.Join(home, "settings.toml"), []byte("privacy_owner_messages = \"label\"\nprivacy_other_messages = \"ask\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, ack := range []bool{false, true} {
				opts := privacyAuthorshipOpts(ChatOpts{WorkingDir: t.TempDir(), PrivacyAcknowledged: ack}, turn)
				if err := privacyPreflight(opts, "local", "mail jane.doe@gmail.com", false, privacyRecoveryTurn); err == nil {
					t.Fatalf("%s ack=%v: an agent process must be refused when non-owner text asks", env, ack)
				}
			}
		})
	}
}
