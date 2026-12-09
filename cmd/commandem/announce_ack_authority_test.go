package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestAnnounceAckRequiresDeliveredRecipient(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("native process-ancestry proof is unavailable")
	}
	wbpruneHome(t)
	const recipient = "codex@11111111-1111-4111-8111-111111111111"
	const other = "codex@22222222-2222-4222-8222-222222222222"
	const id = "claimed-ack-fixture"
	t.Setenv("COMMANDEM_CHAT_ADDRESS", recipient)
	t.Setenv("COMMANDEM_CHAT_PREFERENCE_KEY", "recipient")
	t.Setenv("COMMANDEM_SESSION_ID", "recipient")
	pid := os.Getppid()
	ps := exec.Command("/bin/ps", "-p", strconv.Itoa(pid), "-o", "lstart=")
	ps.Env = []string{"LC_ALL=C"}
	rawBirth, err := ps.Output()
	if err != nil {
		t.Fatal(err)
	}
	setCaller := func(address string) {
		t.Helper()
		raw, err := json.Marshal([]map[string]any{{
			"agent": "codex", "session_id": "fixture-caller", "address": address,
			"preferenceKey": "fixture-caller", "pid": pid, "lstart": strings.TrimSpace(string(rawBirth)),
		}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(support.Path("chat_processes.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	if err := announce.WriteReceipt(announce.Receipt{
		SchemaVersion: announce.ReceiptSchemaVersion, ID: id, Project: "fixture",
		Outcome: announce.OutcomeDelivered, Reason: announce.ReasonLiveLaneAccepted,
		StagedAt: now.Add(-time.Second), ResolvedAt: now, To: recipient, MatchingLanes: 1,
	}); err != nil {
		t.Fatal(err)
	}
	args := []string{"announce", "--ack", id, "--evidence", "synthetic evidence", "--from", recipient}
	setCaller(other)
	if code, out := execVerb(t, args...); code == 0 {
		t.Fatalf("the wrong lane acknowledged a note using copied identity hints: %s", out)
	}
	if got, err := announce.LookupReceipt(id, time.Now()); err != nil || got.Lifecycle == announce.ReceiptActed {
		t.Fatalf("refusal changed the receipt: %+v err=%v", got, err)
	}
	setCaller(recipient)
	if code, out := execVerb(t, args...); code != 0 {
		t.Fatalf("actual recipient refused: %d %s", code, out)
	}
	if got, err := announce.LookupReceipt(id, time.Now()); err != nil || got.Lifecycle != announce.ReceiptActed ||
		got.ActedEvidence != "synthetic evidence" || got.ActedAt == nil {
		t.Fatalf("the Codex recipient's ack must be visible in the receipt: %+v err=%v", got, err)
	}
	setCaller(other)
	if code, out := execVerb(t, args...); code == 0 {
		t.Fatalf("wrong lane used an existing ack: %s", out)
	}
}
