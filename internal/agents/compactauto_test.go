package agents

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

func testPolicy() compactPolicy {
	return compactPolicy{Boundary: 250000, Ceiling: 400000, Idle: 10 * time.Minute}
}

func bashCall(tr *compactTracker, id, cmd string, isErr bool) {
	tr.Observe(ChatEvent{Event: "tool", Tool: "Bash", ToolID: id, ToolInput: cmd})
	tr.Observe(ChatEvent{Event: "tool_result", ToolID: id, ToolError: isErr})
}

func turnEnd(tr *compactTracker, tokens int) compactDecision {
	return tr.Observe(ChatEvent{Event: "result", PromptTokens: tokens})
}

func TestCompactUnderBoundaryNeverFires(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	bashCall(tr, "1", "git commit -m x", false)
	if d := turnEnd(tr, 249999); d.Send {
		t.Fatalf("under the boundary must not send: %+v", d)
	}
}

func TestCompactBetweenBoundaryAndCeilingWithoutBoundarySignalWaits(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	bashCall(tr, "1", "go test ./...", false)
	if d := turnEnd(tr, 300000); d.Send {
		t.Fatalf("no work boundary: must wait: %+v", d)
	}
}

func TestCompactAtWorkBoundarySendsOnce(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	bashCall(tr, "1", "git add -A && git commit -q -m x", false)
	d := turnEnd(tr, 300000)
	if !d.Send || d.Reason != "boundary" {
		t.Fatalf("boundary at 300k must send once: %+v", d)
	}
	if d.Disclosure() == "" {
		t.Fatal("the compaction must be disclosed")
	}
	// The compact turn's own result must not trigger a second send.
	if d2 := turnEnd(tr, 300000); d2.Send {
		t.Fatalf("our own compact turn result must not re-send: %+v", d2)
	}
	// A later turn with no boundary signal waits again.
	if d3 := turnEnd(tr, 300000); d3.Send {
		t.Fatalf("no new boundary: %+v", d3)
	}
}

func TestCompactFailedBoundaryCommandDoesNotCount(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	bashCall(tr, "1", "git commit -m x", true)
	if d := turnEnd(tr, 300000); d.Send {
		t.Fatalf("a failed commit is not a boundary: %+v", d)
	}
}

func TestCompactEveryBoundaryCommandIsRecognized(t *testing.T) {
	for _, cmd := range []string{
		"git commit -m x",
		"git add -A && git commit -q -m x",
		"~/go/bin/commandem workbench land claude-8 Commandem",
		"commandem squadron done Commandem sq-1 --as me",
		"commandem squadron leave Commandem --squadron sq-1 --as me --done",
		"commandem squadron close Commandem sq-1",
		"commandem roadmap --set 3 --status done Commandem",
	} {
		if !isCompactBoundaryCommand(cmd) {
			t.Errorf("%q should be a boundary", cmd)
		}
	}
	for _, cmd := range []string{"git status", "commandem roadmap Commandem", "go test ./...", "echo git commit"} {
		if isCompactBoundaryCommand(cmd) {
			t.Errorf("%q must not be a boundary", cmd)
		}
	}
}

func TestCompactHardCeilingAtTurnEndWithoutBoundary(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	bashCall(tr, "1", "go test ./...", false)
	d := turnEnd(tr, 400000)
	if !d.Send || d.Reason != "ceiling" {
		t.Fatalf("ceiling must send at turn end: %+v", d)
	}
}

func TestCompactNeverMidToolChain(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	turnEnd(tr, 450000) // sends once at the first turn end
	turnEnd(tr, 450000) // the compact turn's own result
	for _, e := range []ChatEvent{
		{Event: "tool", Tool: "Bash", ToolID: "9", ToolInput: "git commit -m x"},
		{Event: "tool_result", ToolID: "9"},
		{Event: "message", Role: "assistant", Text: "working"},
		{Event: "tool", Tool: "Read", ToolID: "10"},
		{Event: "tool_result", ToolID: "10"},
	} {
		if d := tr.Observe(e); d.Send {
			t.Fatalf("mid tool chain must never send: %s %+v", e.Event, d)
		}
	}
}

func TestCompactIdlePastBoundarySendsOnceAfterTheIdleDuration(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	if d := turnEnd(tr, 300000); d.Send {
		t.Fatalf("no boundary yet: %+v", d)
	}
	epoch, after, ok := tr.IdleDue()
	if !ok || after != 10*time.Minute {
		t.Fatalf("idle must be armed for 10m: ok=%v after=%v", ok, after)
	}
	d := tr.IdleFired(epoch)
	if !d.Send || d.Reason != "idle" {
		t.Fatalf("idle past the boundary sends: %+v", d)
	}
	if d2 := tr.IdleFired(epoch); d2.Send {
		t.Fatalf("idle sends once: %+v", d2)
	}
}

func TestCompactIdleDoesNotFireAfterNewActivityOrUnderBoundary(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	turnEnd(tr, 300000)
	epoch, _, _ := tr.IdleDue()
	tr.Observe(ChatEvent{Event: "tool", Tool: "Bash", ToolID: "1", ToolInput: "ls"})
	if d := tr.IdleFired(epoch); d.Send {
		t.Fatalf("new activity cancels the idle check: %+v", d)
	}
	small := newCompactTracker(testPolicy())
	turnEnd(small, 100000)
	if _, _, ok := small.IdleDue(); ok {
		t.Fatal("under the boundary size idle must not arm")
	}
}

func TestCompactPolicyDefaultsAndEditedValuesChangeWhenItFires(t *testing.T) {
	def := compactPolicyFromPrefs(support.Preferences{})
	if def.Boundary != 500000 || def.Ceiling != 800000 || def.Idle != 30*time.Minute {
		t.Fatalf("defaults: %+v", def)
	}
	edited := compactPolicyFromPrefs(support.Preferences{CompactBoundaryTokens: 100000, CompactCeilingTokens: 150000, CompactIdleMinutes: 3})
	if edited.Boundary != 100000 || edited.Ceiling != 150000 || edited.Idle != 3*time.Minute {
		t.Fatalf("edited: %+v", edited)
	}
	for name, tc := range map[string]struct {
		pol  compactPolicy
		want bool
	}{"default": {def, false}, "edited": {edited, true}} {
		tr := newCompactTracker(tc.pol)
		bashCall(tr, "1", "git commit -m x", false)
		if got := turnEnd(tr, 120000).Send; got != tc.want {
			t.Fatalf("%s: send=%v want %v", name, got, tc.want)
		}
	}
}

func TestRestartFirstCompactionCompactsSecondRestarts(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	bashCall(tr, "1", "git commit -m a", false)
	first := turnEnd(tr, 300000)
	if !first.Send || first.Action != compactActionCompact {
		t.Fatalf("the first compaction since a restart must compact: %+v", first)
	}
	turnEnd(tr, 120000) // the compact turn's own result
	bashCall(tr, "2", "git commit -m b", false)
	second := turnEnd(tr, 300000)
	if !second.Send || second.Action != compactActionRestart {
		t.Fatalf("the second one must restart instead: %+v", second)
	}
	turnEnd(tr, 5000) // the restart turn's result
	bashCall(tr, "3", "git commit -m c", false)
	if third := turnEnd(tr, 300000); !third.Send || third.Action != compactActionCompact {
		t.Fatalf("after a restart the count starts over: %+v", third)
	}
}

func TestRestartOnIdlePastTTLAbove300kCompactsBelow(t *testing.T) {
	big := newCompactTracker(testPolicy())
	turnEnd(big, 320000)
	epoch, _, _ := big.IdleDue()
	if d := big.IdleFired(epoch); !d.Send || d.Action != compactActionRestart || d.Reason != "idle" {
		t.Fatalf("idle above 300k restarts: %+v", d)
	}
	mid := newCompactTracker(testPolicy())
	turnEnd(mid, 280000)
	epoch, _, _ = mid.IdleDue()
	if d := mid.IdleFired(epoch); !d.Send || d.Action != compactActionCompact {
		t.Fatalf("idle between the boundary and 300k compacts: %+v", d)
	}
}

func TestRestartOnHandoffAtTheNextTurnEnd(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	tr.NoteHandoff()
	if d := turnEnd(tr, 260000); !d.Send || d.Action != compactActionRestart || d.Reason != "handoff" {
		t.Fatalf("a handoff restarts at the next turn end: %+v", d)
	}
	small := newCompactTracker(testPolicy())
	small.NoteHandoff()
	if d := turnEnd(small, 50000); d.Send {
		t.Fatalf("a small context is not worth a restart: %+v", d)
	}
}

// H1: a queued turn must never receive /compact.
func TestClaimCompactSlotOnlyWhenNothingIsOutstanding(t *testing.T) {
	var p atomic.Int32
	if !claimCompactSlot(&p) || p.Load() != 1 {
		t.Fatalf("an idle lane claims the slot: pending=%d", p.Load())
	}
	for _, n := range []int32{1, 2} {
		var q atomic.Int32
		q.Store(n)
		if claimCompactSlot(&q) || q.Load() != n {
			t.Fatalf("pending=%d must refuse and leave the count alone (now %d)", n, q.Load())
		}
	}
}

func TestClaimCompactSlotHasExactlyOneWinnerUnderRace(t *testing.T) {
	for i := 0; i < 200; i++ {
		var p atomic.Int32
		var wins atomic.Int32
		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if claimCompactSlot(&p) {
					wins.Add(1)
				}
			}()
		}
		wg.Wait()
		if wins.Load() != 1 || p.Load() != 1 {
			t.Fatalf("round %d: winners=%d pending=%d", i, wins.Load(), p.Load())
		}
	}
}

func TestASlashTurnIsNeverFoldedIntoAnother(t *testing.T) {
	slash, _ := claudeUserMessage("/compact", nil)
	plain, _ := claudeUserMessage("hello", nil)
	if !isSlashTurn(slash) || isSlashTurn(plain) {
		t.Fatalf("slash=%v plain=%v", isSlashTurn(slash), isSlashTurn(plain))
	}
}

// H2: after a compaction the tracked size is the post-compaction size, and the
// compact request's own usage never arms idle.
func compactedMessage(post int) ChatEvent {
	return ChatEvent{Event: "message", Role: "system", ContinuityReason: ContinuityCompaction, PostTokens: post}
}

func TestCompactResetsTheTrackedSizeToPostTokens(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	bashCall(tr, "1", "git commit -m x", false)
	if d := turnEnd(tr, 400000); !d.Send {
		t.Fatalf("setup: %+v", d)
	}
	tr.Observe(compactedMessage(60000))
	tr.Observe(ChatEvent{Event: "result", PromptTokens: 400000}) // the compact request's own usage
	if _, _, ok := tr.IdleDue(); ok {
		t.Fatal("idle must not arm from the compact request's pre-compaction usage")
	}
	// A claude-side compaction (not ours) also resets the size.
	other := newCompactTracker(testPolicy())
	turnEnd(other, 300000)
	other.Observe(compactedMessage(70000))
	if _, _, ok := other.IdleDue(); ok {
		t.Fatal("a compaction must reset the tracked size below the boundary")
	}
}

// H3: a send that did not happen rolls the compaction count back.
func TestUnsentRollsBackTheCompactionCount(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	bashCall(tr, "1", "git commit -m a", false)
	if d := turnEnd(tr, 300000); !d.Send || d.Action != compactActionCompact {
		t.Fatalf("setup: %+v", d)
	}
	tr.Unsent() // the send was skipped (a turn was queued)
	bashCall(tr, "2", "git commit -m b", false)
	if d := turnEnd(tr, 300000); !d.Send || d.Action != compactActionCompact {
		t.Fatalf("a skipped send must not count as the one allowed compaction: %+v", d)
	}
	// A skipped restart stays a restart.
	tr2 := newCompactTracker(testPolicy())
	bashCall(tr2, "1", "git commit -m a", false)
	turnEnd(tr2, 300000) // compact, count 1
	turnEnd(tr2, 100000) // its result
	bashCall(tr2, "2", "git commit -m b", false)
	if d := turnEnd(tr2, 300000); d.Action != compactActionRestart {
		t.Fatalf("setup restart: %+v", d)
	}
	tr2.Unsent()
	bashCall(tr2, "3", "git commit -m c", false)
	if d := turnEnd(tr2, 300000); d.Action != compactActionRestart {
		t.Fatalf("an unsent restart must be decided as a restart again: %+v", d)
	}
}

func TestAnEmittedRestartKeepsTheCountReset(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	bashCall(tr, "1", "git commit -m a", false)
	turnEnd(tr, 300000) // compact, count 1
	turnEnd(tr, 100000)
	bashCall(tr, "2", "git commit -m b", false)
	if d := turnEnd(tr, 300000); d.Action != compactActionRestart {
		t.Fatalf("setup: %+v", d)
	}
	tr.RestartRequested()
	bashCall(tr, "3", "git commit -m c", false)
	if d := turnEnd(tr, 300000); !d.Send || d.Action != compactActionCompact {
		t.Fatalf("after an emitted restart the next decision compacts again: %+v", d)
	}
}

func bgLaunchLine(toolID string, ctx int) []byte {
	return []byte(fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":%q,"name":"Agent","input":{"run_in_background":true,"description":"audit"}}],"usage":{"input_tokens":1,"cache_read_input_tokens":%d,"cache_creation_input_tokens":0}}}`, toolID, ctx))
}

func bgDoneLine(taskID, toolID string) []byte {
	return []byte(fmt.Sprintf(`{"type":"user","message":{"content":"<task-notification><task-id>%s</task-id><tool-use-id>%s</tool-use-id><status>completed</status><summary>done</summary></task-notification>"}}`, taskID, toolID))
}

// A second boundary since the last compaction restarts the chat. It must not
// do so while a background sub-agent is still running (its result arrives
// after the turn's own), only at the next turn end after it finishes.
func TestRestartWaitsForBackgroundTask(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	bashCall(tr, "1", "git commit -m a", false)
	if d := turnEnd(tr, 300000); !d.Send || d.Action != compactActionCompact {
		t.Fatalf("first boundary compacts: %+v", d)
	}
	turnEnd(tr, 300000) // our own /compact turn

	bashCall(tr, "2", "git commit -m b", false)
	tr.ObserveRaw(bgLaunchLine("tu1", 300000))
	if d := turnEnd(tr, 300000); d.Send {
		t.Fatalf("background task outstanding: must not restart or compact: %+v", d)
	}
	tr.ObserveRaw(bgDoneLine("a1", "tu1"))
	d := turnEnd(tr, 300000)
	if !d.Send || d.Action != compactActionRestart {
		t.Fatalf("after the task finished the remembered boundary must restart: %+v", d)
	}
}

func TestIdleWaitsForBackgroundTask(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	turnEnd(tr, 300000)
	epoch, _, ok := tr.IdleDue()
	if !ok {
		t.Fatal("idle should be due past the boundary")
	}
	tr.ObserveRaw(bgLaunchLine("tu1", 300000))
	if d := tr.IdleFired(epoch); d.Send {
		t.Fatalf("idle must not fire with a background task outstanding: %+v", d)
	}
	tr.ObserveRaw(bgDoneLine("a1", "tu1"))
	if d := tr.IdleFired(epoch); !d.Send {
		t.Fatalf("idle fires once the task finished: %+v", d)
	}
}

// The result's usage sums every API call in the turn. Three 300k calls are a
// 300k context, not 900k.
func TestContextSizeIsLastCallNotTurnSum(t *testing.T) {
	tr := newCompactTracker(compactPolicy{Boundary: 500000, Ceiling: 500000, Idle: time.Minute})
	for i := 0; i < 3; i++ {
		tr.ObserveRaw([]byte(`{"type":"assistant","message":{"content":[{"type":"text","text":"x"}],"usage":{"input_tokens":10,"cache_read_input_tokens":299990,"cache_creation_input_tokens":0}}}`))
	}
	if d := turnEnd(tr, 900000); d.Send {
		t.Fatalf("3 calls of 300k are a 300k context: %+v", d)
	}
}
