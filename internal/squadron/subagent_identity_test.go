package squadron

import (
	"crypto/sha256"
	"fmt"
	"testing"
	"time"
)

func TestSubagentIdentityScopesToolIDToParent(t *testing.T) {
	st, sq := subStore(t)
	first := &SubagentEnroller{
		Store: st, Project: "Proj", Parent: testSubagentParent("one", "claude@first"),
		SessionID: func() string { return "thread-first" },
	}
	second := &SubagentEnroller{
		Store: st, Project: "Proj", Parent: testSubagentParent("two", "claude@second"),
		SessionID: func() string { return "thread-first" },
	}
	now := time.Now()
	event := SubagentEvent{Kind: SubagentStart, ToolUseID: subTool, Description: "Read contracts"}
	applySubagentIdentityEvent(t, first, event, now)
	applySubagentIdentityEvent(t, second, event, now)
	applySubagentIdentityEvent(t, second, SubagentEvent{
		Kind: SubagentNotify, ToolUseID: event.ToolUseID, Status: "completed",
	}, now.Add(time.Second))

	got, err := st.Load(sq.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Members) != 2 {
		t.Fatalf("same tool ID from two parents must create two members, got %d", len(got.Members))
	}
	for _, member := range got.Members {
		want := StatusRunning
		if member.ChatAddress == "claude@second" {
			want = StatusDone
		}
		if member.Status != want {
			t.Errorf("parent route %q child status = %s, want %s", member.ChatAddress, member.Status, want)
		}
	}
}

func TestSubagentIdentityDeduplicatesRenamedReplay(t *testing.T) {
	st, sq := subStore(t)
	e := &SubagentEnroller{
		Store: st, Project: "Proj", Parent: testSubagentParent("one", "claude@initial"),
		SessionID: func() string { return "thread-first" },
	}
	now := time.Now()
	event := SubagentEvent{Kind: SubagentStart, ToolUseID: subTool, Description: "Read contracts"}
	applySubagentIdentityEvent(t, e, event, now)
	applySubagentIdentityEvent(t, e, SubagentEvent{
		Kind: SubagentNotify, ToolUseID: event.ToolUseID, Status: "completed",
	}, now.Add(time.Second))
	e = &SubagentEnroller{
		Store: st, Project: "Proj", Parent: testSubagentParent("one", "claude@relaunched"),
		SessionID: func() string { return "thread-first" },
	}
	event.Description = "Read the revised contracts"
	applySubagentIdentityEvent(t, e, event, now.Add(2*time.Second))

	loaded, err := st.Load(sq.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Members) != 1 {
		t.Fatalf("renamed replay must keep one child, got %d", len(loaded.Members))
	}
	got := loaded.Members[0]
	if got.Status != StatusDone || got.ChatAddress != "claude@relaunched" {
		t.Fatalf("replay must update the route without reopening the child, got status %s at %q", got.Status, got.ChatAddress)
	}
}

func TestSubagentIdentityUsesFullToolID(t *testing.T) {
	st, sq := subStore(t)
	e := &SubagentEnroller{
		Store: st, Project: "Proj", Parent: testSubagentParent("one", "claude@initial"),
		SessionID: func() string { return "thread-first" },
	}
	now := time.Now()
	for _, id := range []string{"toolu_01AAAA", "toolu_02AAAA"} {
		applySubagentIdentityEvent(t, e, SubagentEvent{
			Kind: SubagentStart, ToolUseID: id, Description: "Read contracts",
		}, now)
	}
	got, err := st.Load(sq.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Members) != 2 {
		t.Fatalf("full tool IDs distinguish siblings with the same suffix, got %d", len(got.Members))
	}
}

func TestSubagentIdentityLeavesLegacyRowsUntouched(t *testing.T) {
	st, sq := subStore(t)
	now := time.Now()
	if err := st.Update(sq.ID, func(s *Squadron) error {
		_, err := s.Join(JoinInput{ID: "legacy", RunID: subTool, Agent: "claude", InProcess: true}, now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e := &SubagentEnroller{Store: st, Project: "Proj", Parent: testSubagentParent("one", "claude@initial"), SessionID: testSubagentThread}
	applySubagentIdentityEvent(t, e, SubagentEvent{Kind: SubagentNotify, ToolUseID: subTool, Status: "completed"}, now.Add(time.Second))
	if m := subMember(t, st, sq.ID); m.Status != StatusRunning || m.SubagentKey != "" {
		t.Fatalf("tool id alone is insufficient to update or bind a legacy child: %+v", m)
	}
}

func TestSubagentIdentityCapturesThreadAtObservation(t *testing.T) {
	st, sq := subStore(t)
	session := "initial-thread"
	readable := make(chan struct{})
	release := make(chan struct{}, 1)
	e := &SubagentEnroller{
		Store: st, Project: "Proj", Parent: testSubagentParent("one", "claude@initial"),
		SessionID: func() string { return session },
		Notify: func(string) {
			select {
			case <-readable:
			default:
				close(readable)
				<-release
			}
		},
	}
	defer e.Close()
	defer close(release)
	line := fixtureLines(t, "agent_start.jsonl")[0]
	e.Observe(line)
	select {
	case <-readable:
	case <-time.After(10 * time.Second):
		t.Fatal("first queued subagent start did not enroll")
	}
	session = "second-thread"
	e.Observe(line)
	session = "third-thread"
	release <- struct{}{}
	e.Close()

	got, err := st.Load(sq.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Members) != 2 || got.Members[0].SessionID != "initial-thread" || got.Members[1].SessionID != "second-thread" {
		t.Fatalf("queued tool start must keep the provider thread at observation, got %+v", got.Members)
	}
}

func applySubagentIdentityEvent(t *testing.T, e *SubagentEnroller, ev SubagentEvent, now time.Time) {
	t.Helper()
	if err := e.Apply(ev, now); err != nil {
		t.Fatal(err)
	}
}

func TestSubagentTypedProviderEnrollment(t *testing.T) {
	st, sq := subStore(t)
	claude := &SubagentEnroller{
		Store: st, Project: "Proj", Parent: testSubagentParent("one", "claude@fixture"),
		SessionID: func() string { return "thread" },
	}
	codex := &SubagentEnroller{
		Store: st, Project: "Proj", Provider: "codex", Parent: testSubagentParent("one", "codex@fixture"),
	}

	start := SubagentEvent{Kind: SubagentStart, ToolUseID: "tool", Description: "Read contracts"}
	applySubagentIdentityEvent(t, claude, start, time.Now())
	codex.ObserveEvents("thread",
		start,
		SubagentEvent{Kind: SubagentLaunched, ToolUseID: "tool", TaskID: "child"},
		SubagentEvent{Kind: SubagentNotify, TaskID: "child", Status: "completed", Result: "READY abc1234"})
	codex.Close()

	loaded, err := st.Load(sq.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Members) != 2 {
		t.Fatalf("provider namespaces should create two members for the same parent, thread and tool: %+v", loaded.Members)
	}
	legacyKey := fmt.Sprintf("%x", sha256.Sum256([]byte("commandem/claude-subagent/v1:3:one6:thread4:tool")))
	for _, member := range loaded.Members {
		switch member.Agent {
		case "claude":
			if member.Status != StatusRunning || member.SubagentKey != legacyKey {
				t.Errorf("Claude identity or status changed: %+v", member)
			}
		case "codex":
			if member.Status != StatusDone || member.SessionID != "thread" || member.SubagentTaskID != "child" ||
				member.ChatAddress != "codex@fixture" || member.ReadyHead != "" || member.ReadyAt != nil {
				t.Errorf("Codex typed events did not record a valid completed member: %+v", member)
			}
		default:
			t.Errorf("unexpected provider on enrolled member: %+v", member)
		}
	}
}

func TestSubagentClaudeHooksIgnoreCodexMembers(t *testing.T) {
	st, sq := subStore(t)
	now := time.Now()
	if err := st.Update(sq.ID, func(s *Squadron) error {
		_, err := s.Join(JoinInput{ID: "codex-parent", Agent: "codex", SessionID: "thread"}, now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e := &SubagentEnroller{
		Store: st, Project: "Proj", Provider: "codex", Parent: testSubagentParent("one", "codex@fixture"),
	}
	e.ObserveEvents("thread",
		SubagentEvent{Kind: SubagentStart, ToolUseID: "tool"},
		SubagentEvent{Kind: SubagentLaunched, ToolUseID: "tool", TaskID: "child"})
	e.Close()
	if err := HookSubagent(st, SubagentHookStop, "thread", "child", now); err != nil {
		t.Fatal(err)
	}
	if err := HookSubagentStart(st, "thread", "other-child", "test", now); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.Load(sq.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Members) != 2 {
		t.Fatalf("Claude hook enrolled a child under the Codex parent: %+v", loaded.Members)
	}
	for _, m := range loaded.Members {
		if m.Status != StatusRunning {
			t.Errorf("Claude hook changed Codex member status: %+v", m)
		}
	}
}
