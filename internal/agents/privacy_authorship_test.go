package agents

import (
	"encoding/json"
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
	// unattended with the same claim: refused, no label.
	got = nil
	un := opts
	un.Unattended = true
	if err := privacyPreflight(un, "local", "mail jane.doe@gmail.com", false, privacyRecoveryTurn); err == nil || len(got) != 0 {
		t.Fatalf("unattended must refuse with no label: err=%v labels=%v", err, got)
	}
}

// CONTROL (slice 6): COMMANDEM_AGENT_RUN / COMMANDEM_PLUGIN with an ack flag
// and an owner claim must still be refused. Before the fix privacyPreflight
// cleared the override origin but not PrivacyAcknowledged.
func TestAgentEnvCannotClaimOwnerOrAck(t *testing.T) {
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			t.Setenv(env, "1")
			for _, ack := range []bool{false, true} {
				opts := privacyAuthorshipOpts(ChatOpts{WorkingDir: t.TempDir(), PrivacyAcknowledged: ack}, userTurn{Authorship: "owner_composed", PrivacyOrigin: "owner", PrivacyMessageID: "m-1"})
				if err := privacyPreflight(opts, "local", "mail jane.doe@gmail.com", false, privacyRecoveryTurn); err == nil {
					t.Fatalf("%s ack=%v: an agent process must be refused", env, ack)
				}
			}
		})
	}
}
