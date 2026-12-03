package squadron

import (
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
