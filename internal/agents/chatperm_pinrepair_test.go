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
	if d.Decision != "deny" || !strings.Contains(note, "changed during this session") {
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
	ownerProcess(t)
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
	if strings.Contains(string(flags), `"attributed":"call"`) {
		t.Fatalf("PIN_REPAIR_OWNER_EDIT_BLAMED: %s", flags)
	}
}

// `commandem policy add` run from a chat (the verb process descends from the
// chat proxy: OwnerEditRefusal stands in) must not buy the owner card: its
// owner record is refused, the gate sees the change attributed to the call, and
// the later command is denied with no card.
func TestPinRepairPolicyVerbFromAChatDenies(t *testing.T) {
	f, command := pinRepairFixture(t, true)
	old := postureguard.OwnerEditRefusal
	postureguard.OwnerEditRefusal = func() string { return "descends from a chat proxy" }
	t.Cleanup(func() { postureguard.OwnerEditRefusal = old })
	verb := "commandem policy add allow " + strconv.Quote(command)
	bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, verb, false), 1, func(card ChatEvent) {
		bR4ClaudeAnswer(t, f, card, "allow", "")
	})
	pinRepairWrite(t, f, fmt.Sprintf("deny = [\"ssh\"]\nallow = [%q]\n", command)) // the verb's effect
	postureguard.RecordOwnerEdit(f.ownerPath)                                      // the verb's own record (refused)
	mustDenyNoCard(t, f, command)
}

// A policy verb the gate classified but the owner never ran through the chat
// (the call was denied) still ends the pin-only card: the classifier names
// "commandem policy add".
func TestPinRepairPolicyVerbClassifiedEndsTheCard(t *testing.T) {
	ownerProcess(t)
	f, command := pinRepairFixture(t, true)
	verb := "commandem policy add allow " + strconv.Quote(command)
	bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, verb, false), 1, func(card ChatEvent) {
		bR4ClaudeAnswer(t, f, card, "deny", "")
	})
	pinRepairWrite(t, f, fmt.Sprintf("deny = [\"ssh\"]\nallow = [%q]\n", command))
	postureguard.RecordOwnerEdit(f.ownerPath) // accepted: this test process is not a chat descendant
	mustDenyNoCard(t, f, command)
}

// ownerProcess makes RecordOwnerEdit behave as in the owner's own shell: this
// test process may itself run under an agent (COMMANDEM_AGENT_RUN) or a chat.
func ownerProcess(t *testing.T) {
	t.Helper()
	old := postureguard.OwnerEditRefusal
	postureguard.OwnerEditRefusal = func() string { return "" }
	t.Cleanup(func() { postureguard.OwnerEditRefusal = old })
}

func TestPinRepairDeferredLiftNamesOnlyMatchingSavedRule(t *testing.T) {
	fixture, _ := pinRepairFixture(t, false)
	fixture.gate.allowOverride = false
	pinRepairWrite(t, fixture, "unsafe_allow = ['ssh']\n")

	for _, test := range []struct {
		name, command string
		deferred      bool
	}{
		{name: "matching", command: "ssh fixture.invalid", deferred: true},
		{name: "different rule", command: "scp fixture.invalid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			decision := bR4Observe(t, fixture.gate.sock, fixture.cards,
				bR4Hook(fixture.root, test.command, false), 0, func(ChatEvent) {})
			if decision.Decision != "deny" {
				t.Fatalf("saved lift changed the running chat decision: %+v", decision)
			}
			if got := strings.Contains(decision.Reason, "saved; applies to new chats"); got != test.deferred {
				t.Fatalf("notice for %s = %q; deferred = %t", test.name, decision.Reason, test.deferred)
			}
			if test.deferred && strings.Contains(decision.Reason, "overrides not armed") {
				t.Fatalf("deferred lift still reports unarmed overrides: %q", decision.Reason)
			}
		})
	}
}

// Gap (c), Mission m-9f0d252a: livePolicy reads the files past the session
// pin, but only to raise an owner card for a pinned deny. In an agent run no
// owner can answer, so a live mid-run allow must end as a deny with no card.
func TestPinRepairLiveReadInAgentRunDenies(t *testing.T) {
	f := bR4NewClaudeFixture(t, sharedApprovalPosture{interactive: true})
	if err := os.WriteFile(f.ownerPath, []byte("deny = [\"make\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f.gate.globalPin = policy.SnapshotGlobal()
	policy.UnpinGlobal()
	f.gate.policy = policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(f.root))
	command := "make fixture'target'"
	pinRepairWrite(t, f, fmt.Sprintf("deny = [\"make\"]\nallow = [%q]\n", command))
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	d := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, command, false), 0, func(ChatEvent) {})
	if d.Decision != "deny" || !strings.Contains(d.Reason, "changed during this session") {
		t.Fatalf("PIN_REPAIR_AGENT_RUN: %+v", d)
	}
}
