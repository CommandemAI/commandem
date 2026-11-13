package agents

import (
	"encoding/json"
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
