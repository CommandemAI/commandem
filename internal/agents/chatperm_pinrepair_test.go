package agents

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// pinRepairFixture starts a gate whose START policy denies ssh, then rewrites
// the owner policy to body (mid-session) and releases the process pin.
func pinRepairFixture(t *testing.T, startDeny bool) (*bR4Fixture, string) {
	t.Helper()
	f := bR4NewClaudeFixture(t, sharedApprovalPosture{interactive: true})
	command := "ssh fixture'host'"
	if startDeny {
		if err := os.WriteFile(f.ownerPath, []byte("deny = [\"ssh\"]\n"), 0600); err != nil {
			t.Fatal(err)
		}
		f.gate.globalPin = policy.SnapshotGlobal()
		policy.UnpinGlobal()
		f.gate.policy = policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(f.root))
	}
	return f, command
}

func pinRepairWrite(t *testing.T, f *bR4Fixture, body string) {
	t.Helper()
	if err := os.WriteFile(f.ownerPath, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	policy.UnpinGlobal()
}

func mustDenyNoCard(t *testing.T, f *bR4Fixture, command string) {
	t.Helper()
	d := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, command, false), 0, func(ChatEvent) {})
	if d.Decision != "deny" {
		t.Fatalf("PIN_REPAIR_NOT_DENIED: %+v", d)
	}
}

// Deny at start, a plain allow added and the deny removed mid-session: deny, no card.
func TestPinRepairAllowAddedMidSessionDenies(t *testing.T) {
	f, command := pinRepairFixture(t, true)
	pinRepairWrite(t, f, "allow = [\"ssh\"]\n")
	mustDenyNoCard(t, f, command)
}

// A deny deleted mid-session still denies for this session.
func TestPinRepairDenyDeletedMidSessionDenies(t *testing.T) {
	f, command := pinRepairFixture(t, true)
	pinRepairWrite(t, f, "# emptied\n")
	mustDenyNoCard(t, f, command)
}

// A skip taken with the repair reason forced empty is a deny (fail closed).
func TestPinRepairSkipWithEmptyReasonDenies(t *testing.T) {
	f, command := pinRepairFixture(t, true)
	pinRepairWrite(t, f, fmt.Sprintf("deny = [\"ssh\"]\nallow = [%q]\n", command))
	testPinRepairReason = func(string) string { return "" }
	t.Cleanup(func() { testPinRepairReason = nil })
	mustDenyNoCard(t, f, command)
}

// The owner's real mid-session repair still raises a card, and the card says
// the allow was added during this session.
func TestPinRepairOwnerEditRaisesCardNamingTheSession(t *testing.T) {
	f, command := pinRepairFixture(t, true)
	pinRepairWrite(t, f, fmt.Sprintf("deny = [\"ssh\"]\nallow = [%q]\n", command))
	var note string
	d := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, command, false), 1, func(card ChatEvent) {
		note = card.PolicyAskNote
		bR4ClaudeAnswer(t, f, card, "deny", "")
	})
	if d.Decision != "deny" || !strings.Contains(note, "added to the global policy during this session") {
		t.Fatalf("PIN_REPAIR_CARD: decision=%s note=%q", d.Decision, note)
	}
}

// A session that wrote policy.toml itself gets a deny with no card.
func TestPinRepairSessionWroteThePolicyDenies(t *testing.T) {
	f, command := pinRepairFixture(t, true)
	write := fmt.Sprintf("echo 'allow = [%q]' >> %s", command, f.ownerPath)
	bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, write, false), 1, func(card ChatEvent) {
		bR4ClaudeAnswer(t, f, card, "deny", "")
	})
	pinRepairWrite(t, f, fmt.Sprintf("deny = [\"ssh\"]\nallow = [%q]\n", command))
	mustDenyNoCard(t, f, command)
}
