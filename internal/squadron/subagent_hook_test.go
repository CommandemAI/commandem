package squadron

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

const hookSession = "fixture-thread"
const hookAgent = "a1b2c3d4e5f60718"

// enrolledViaStream plays start + launched through the enroller, as the chat
// stream pump does, so the member carries the provider task id the hook sees.
func enrolledViaStream(t *testing.T) (*Store, *Squadron, *SubagentEnroller) {
	t.Helper()
	st, sq := subStore(t)
	e := &SubagentEnroller{Store: st, Project: "Proj", Parent: testSubagentParent("lane-1", "claude@chat-1"), SessionID: testSubagentThread}
	now := time.Now()
	if err := e.Apply(SubagentEvent{Kind: SubagentStart, ToolUseID: subTool, Description: "Read contracts"}, now); err != nil {
		t.Fatal(err)
	}
	if err := e.Apply(SubagentEvent{Kind: SubagentLaunched, ToolUseID: subTool, TaskID: hookAgent}, now); err != nil {
		t.Fatal(err)
	}
	return st, sq, e
}

func TestHookStartRepeatedAddsNoMember(t *testing.T) {
	st, sq, _ := enrolledViaStream(t)
	for i := 0; i < 3; i++ {
		if err := HookSubagent(st, SubagentHookStart, hookSession, hookAgent, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := st.Load(sq.ID)
	if len(got.Members) != 1 {
		t.Fatalf("members = %d, want exactly 1: %+v", len(got.Members), got.Members)
	}
}

func TestHookStopMarksDone(t *testing.T) {
	st, sq, _ := enrolledViaStream(t)
	if err := HookSubagent(st, SubagentHookStop, hookSession, hookAgent, time.Now()); err != nil {
		t.Fatal(err)
	}
	if m := subMember(t, st, sq.ID); m.Status != StatusDone {
		t.Fatalf("status = %q, want done", m.Status)
	}
	// repeated stop is harmless
	if err := HookSubagent(st, SubagentHookStop, hookSession, hookAgent, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestHookNeverEnrollsOrLeaksForUnenrolledChat(t *testing.T) {
	// A privacy-gated chat has no enroller, so no member exists. The hook must
	// not create one, and must not write the squadron at all.
	st, sq := subStore(t)
	before, _ := st.Load(sq.ID)
	for _, k := range []SubagentHookKind{SubagentHookStart, SubagentHookStop} {
		if err := HookSubagent(st, k, "incognito-session", "deadbeefdeadbeef", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := st.Load(sq.ID)
	if len(after.Members) != 0 || !reflect.DeepEqual(before, after) {
		t.Fatalf("hook touched a squadron with no enrolled member: %+v", after.Members)
	}
}

func TestHookSpoofedSessionOrAgentIgnored(t *testing.T) {
	st, sq, _ := enrolledViaStream(t)
	_ = HookSubagent(st, SubagentHookStop, "other-session", hookAgent, time.Now())
	_ = HookSubagent(st, SubagentHookStop, hookSession, "0000000000000000", time.Now())
	if m := subMember(t, st, sq.ID); m.Status != StatusRunning {
		t.Fatalf("spoofed stop changed status to %q", m.Status)
	}
}

func TestHookStopWritesNoTaskText(t *testing.T) {
	st, sq, _ := enrolledViaStream(t)
	_ = HookSubagent(st, SubagentHookStop, hookSession, hookAgent, time.Now())
	m := subMember(t, st, sq.ID)
	if !strings.Contains(m.Task, "Read contracts") {
		t.Fatalf("stop must keep the enrolled task untouched, got %q", m.Task)
	}
}
