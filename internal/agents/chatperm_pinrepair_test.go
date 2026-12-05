package agents

import (
	"fmt"
	"github.com/CommandemAI/commandem/internal/postureguard"
	"github.com/CommandemAI/commandem/internal/support"
	"os"
	"path/filepath"
	"strconv"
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

// A session that wrote policy.toml through a spelling the command classifier
// misses (a variable-built file name inside sh -c) is still caught by the
// effect tripwire (postureguard): deny with no card.
func TestPinRepairEffectTripwireCatchesMissedSpelling(t *testing.T) {
	f, command := pinRepairFixture(t, true)
	sd := filepath.Dir(f.ownerPath)
	write := "cd '" + sd + "' && sh -c 'f=pol; f=${f}icy.toml; echo x >> $f'"
	if got := sharedPostureTargets(hookPayload{ToolName: "Bash", ToolInput: []byte(`{"command":` + strconv.Quote(write) + `}`), Cwd: f.root}, f.root); len(got) != 0 {
		t.Fatalf("INSTRUMENT_INVALID: the classifier sees this spelling: %v", got)
	}
	if d := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, write, false), 0, func(ChatEvent) {}); d.Decision != "allow" {
		t.Fatalf("INSTRUMENT_INVALID: the write call was not allowed: %+v", d)
	}
	pinRepairWrite(t, f, fmt.Sprintf("deny = [\"ssh\"]\nallow = [%q]\n", command)) // the command's effect
	mustDenyNoCard(t, f, command)
}

// The owner's own edit lands between two calls, through the owner path
// (postureguard.RecordOwnerEdit, what the policy verbs call): the guard rebases,
// the previous call is not blamed, and the repair card is raised.
func TestPinRepairOwnerEditBetweenCallsIsNotBlamed(t *testing.T) {
	f, command := pinRepairFixture(t, true)
	if d := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, "echo between", false), 0, func(ChatEvent) {}); d.Decision != "allow" {
		t.Fatalf("INSTRUMENT_INVALID: the first call was not allowed: %+v", d)
	}
	pinRepairWrite(t, f, fmt.Sprintf("deny = [\"ssh\"]\nallow = [%q]\n", command))
	postureguard.RecordOwnerEdit(f.ownerPath)
	d := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, command, false), 1, func(card ChatEvent) {
		bR4ClaudeAnswer(t, f, card, "deny", "")
	})
	if d.Decision != "deny" {
		t.Fatalf("unexpected decision %+v", d)
	}
	flags, _ := os.ReadFile(support.Path("posture_flags.jsonl"))
	if strings.Contains(string(flags), `"file":"policy.toml"`) {
		t.Fatalf("PIN_REPAIR_OWNER_EDIT_BLAMED: %s", flags)
	}
}
