package announce

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

const (
	sessAddrA = "grok@e274ef4a-1111-4111-8111-111111111111"
	sessAddrB = "grok@bbf2886c-2222-4222-8222-222222222222"
)

// sessRow is one ledger row; session "-" omits the field entirely.
type sessRow struct{ addr, agent, session string }

func ackWithLedger(t *testing.T, id string, rows []sessRow, from string) error {
	t.Helper()
	now := stageAckFixture(t, id) // private COMMANDEM_SUPPORT_DIR
	if err := WriteReceipt(Receipt{
		SchemaVersion: ReceiptSchemaVersion, ID: id, Project: "Fixture",
		Outcome: OutcomeDelivered, Reason: ReasonLiveLaneAccepted, StagedAt: now,
		ResolvedAt: now, To: sessAddrA, MatchingLanes: 1,
	}); err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, r := range rows {
		row := map[string]any{"address": r.addr, "agent": r.agent, "state": "idle"}
		if r.session != "-" {
			row["session_id"] = r.session
		}
		out = append(out, row)
	}
	data, _ := json.Marshal(out)
	if err := os.WriteFile(support.Path("chat_processes.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := RecordActed(id, "fixture evidence", from, now.Add(time.Second))
	return err
}

func TestAckAcceptsRelaunchedAddressWithSameSession(t *testing.T) {
	err := ackWithLedger(t, "ack-sess-ok", []sessRow{
		{sessAddrA, "grok", "01a257f5"}, {sessAddrB, "grok", "01a257f5"},
	}, sessAddrB)
	if err != nil {
		t.Fatalf("same agent and session was refused: %v", err)
	}
}

func TestAckRefusesWhenLedgerDoesNotVouch(t *testing.T) {
	for name, tc := range map[string]struct {
		rows []sessRow
		from string
	}{
		"different session":       {[]sessRow{{sessAddrA, "grok", "s1"}, {sessAddrB, "grok", "s2"}}, sessAddrB},
		"missing recipient":       {[]sessRow{{sessAddrA, "grok", "-"}, {sessAddrB, "grok", "s2"}}, sessAddrB},
		"missing acker":           {[]sessRow{{sessAddrA, "grok", "s1"}, {sessAddrB, "grok", "-"}}, sessAddrB},
		"both empty":              {[]sessRow{{sessAddrA, "grok", ""}, {sessAddrB, "grok", ""}}, sessAddrB},
		"different agent":         {[]sessRow{{sessAddrA, "grok", "s1"}, {sessAddrB, "codex", "s1"}}, sessAddrB},
		"acker not in ledger":     {[]sessRow{{sessAddrA, "grok", "s1"}}, sessAddrB},
		"recipient not in ledger": {[]sessRow{{sessAddrB, "grok", "s1"}}, sessAddrB},
	} {
		t.Run(name, func(t *testing.T) {
			if err := ackWithLedger(t, "ack-sess-no", tc.rows, tc.from); err != ErrAckRecipient {
				t.Fatalf("err = %v, want ErrAckRecipient", err)
			}
		})
	}
}
