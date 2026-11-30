package squadron

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const subTool = "toolu_019oiV3Ma71ctDCZNQLPSkKQ"

func fixtureLines(t *testing.T, name string) [][]byte {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "subagent", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out [][]byte
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
	for sc.Scan() {
		out = append(out, append([]byte(nil), sc.Bytes()...))
	}
	return out
}

func subStore(t *testing.T) (*Store, *Squadron) {
	t.Helper()
	st := OpenAt(t.TempDir())
	s := New("lane work", "Proj", time.Now())
	if err := st.Create(s); err != nil {
		t.Fatal(err)
	}
	return st, s
}

func playFixture(t *testing.T, e *SubagentEnroller, name string, now time.Time) {
	t.Helper()
	for _, line := range fixtureLines(t, name) {
		for _, ev := range ParseClaudeSubagentEvents(line) {
			if err := e.Apply(ev, now); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	}
}

func subMember(t *testing.T, st *Store, id string) Member {
	t.Helper()
	sq, err := st.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range sq.Members {
		if m.RunID == subTool {
			return m
		}
	}
	t.Fatalf("no member for %s in %+v", subTool, sq.Members)
	return Member{}
}

func TestSubagentStartJoinsSoleOpenSquadron(t *testing.T) {
	st, sq := subStore(t)
	e := &SubagentEnroller{Store: st, Project: "Proj", ChatAddress: "claude@chat-1"}
	playFixture(t, e, "agent_start.jsonl", time.Now())
	m := subMember(t, st, sq.ID)
	if m.EnrolledBy != "dispatch" || m.ChatAddress != "claude@chat-1" || m.Status != StatusRunning ||
		m.Task != "Fix 1: account-switch session carry-over" || !strings.HasPrefix(m.ID, "fix-1-account-switch") {
		t.Fatalf("start must enroll as a running dispatch member: %+v", m)
	}
}

func TestSubagentNotificationsMapToStates(t *testing.T) {
	cases := []struct {
		fixture string
		status  Status
		ready   string
		blocked bool
	}{
		{"notify_waiting.jsonl", StatusWaitingOwner, "", false},
		{"notify_ready.jsonl", StatusDone, "6f05c22b1", false},
		{"notify_failed.jsonl", StatusBlocked, "", true},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			st, sq := subStore(t)
			e := &SubagentEnroller{Store: st, Project: "Proj"}
			now := time.Now()
			playFixture(t, e, "agent_start.jsonl", now)
			playFixture(t, e, c.fixture, now.Add(time.Minute))
			m := subMember(t, st, sq.ID)
			if m.Status != c.status || m.ReadyHead != c.ready || (m.BlockedReason != "") != c.blocked {
				t.Fatalf("%s: status %s ready %q blocked %q", c.fixture, m.Status, m.ReadyHead, m.BlockedReason)
			}
		})
	}
}

func TestSubagentReadyWithoutShaStillReady(t *testing.T) {
	got := ClassifySubagent(SubagentEvent{Status: "completed", Result: "READY: tests pass"})
	if got.ReadyHead == "" || got.Status != StatusDone {
		t.Fatalf("a READY result without a SHA is still READY: %+v", got)
	}
	if got := ClassifySubagent(SubagentEvent{Status: "completed", Result: "Finished the audit; nothing to land."}); got.ReadyHead != "" {
		t.Fatalf("plain completion is done, not READY: %+v", got)
	}
}

func TestSubagentNotEnrolledWhenAmbiguousOrForegroundOrSidechain(t *testing.T) {
	st, sq := subStore(t)
	other := New("second", "Proj", time.Now())
	if err := st.Create(other); err != nil {
		t.Fatal(err)
	}
	var notes []string
	e := &SubagentEnroller{Store: st, Project: "Proj", Notify: func(s string) { notes = append(notes, s) }}
	playFixture(t, e, "agent_start.jsonl", time.Now())
	for _, id := range []string{sq.ID, other.ID} {
		got, _ := st.Load(id)
		if len(got.Members) != 0 {
			t.Fatalf("two open squadrons must never be guessed between: %+v", got.Members)
		}
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "outside any squadron") {
		t.Fatalf("an ambiguous start must say it is outside: %v", notes)
	}
	for _, name := range []string{"agent_foreground.jsonl", "sidechain.jsonl"} {
		for _, line := range fixtureLines(t, name) {
			if evs := ParseClaudeSubagentEvents(line); len(evs) != 0 {
				t.Fatalf("%s must not parse as a background start: %+v", name, evs)
			}
		}
	}
}

func TestSubagentNoOpenSquadronIsSilent(t *testing.T) {
	st := OpenAt(t.TempDir())
	var notes []string
	e := &SubagentEnroller{Store: st, Project: "Proj", Notify: func(s string) { notes = append(notes, s) }}
	playFixture(t, e, "agent_start.jsonl", time.Now())
	if len(notes) != 0 {
		t.Fatalf("no open squadron is the ordinary case and stays silent: %v", notes)
	}
}

func TestSubagentObserveQueuesAndCloseDrains(t *testing.T) {
	st, sq := subStore(t)
	e := &SubagentEnroller{Store: st, Project: "Proj"}
	for _, f := range []string{"agent_start.jsonl", "notify_ready.jsonl"} {
		for _, line := range fixtureLines(t, f) {
			e.Observe(line)
		}
	}
	e.Close()
	if m := subMember(t, st, sq.ID); m.ReadyHead != "6f05c22b1" {
		t.Fatalf("queued frames must apply in order before Close returns: %+v", m)
	}
}

func TestSubagentCitedIdIsNotReady(t *testing.T) {
	for _, res := range []string{
		"Finished the audit for Mission m-7a418a8a; nothing to land.",
		"Reported to squadron sq-0827e9d4, no changes.",
		"Fixed in 6f05c22b1 and verified.",
	} {
		got := ClassifySubagent(SubagentEvent{Status: "completed", Result: res})
		if got.ReadyHead != "" || got.Status != StatusDone {
			t.Fatalf("%q: a cited id or bare SHA is done, not READY: %+v", res, got)
		}
	}
	got := ClassifySubagent(SubagentEvent{Status: "completed", Result: "READY\nMission m-7a418a8a, head 6f05c22b1."})
	if got.ReadyHead != "6f05c22b1" {
		t.Fatalf("a READY result picks the SHA, not the Mission id: %+v", got)
	}
}

func TestSubagentRedactsStoredText(t *testing.T) {
	secret := "sk-ant-" + "api03-abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGH" // split so the repo secret scan skips this fixture
	st, sq := subStore(t)
	e := &SubagentEnroller{Store: st, Project: "Proj"}
	now := time.Now()
	if err := e.Apply(SubagentEvent{Kind: SubagentStart, ToolUseID: subTool, Description: "use key " + secret}, now); err != nil {
		t.Fatal(err)
	}
	if err := e.Apply(SubagentEvent{Kind: SubagentNotify, ToolUseID: subTool, Status: "completed",
		Summary: "done with " + secret, Result: "READY\nkey " + secret + " at 6f05c22b1"}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, err := st.Load(sq.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), secret) {
		t.Fatalf("a secret reached the squadron record: %s", b)
	}
}

func TestSubagentObserveReportsDroppedFrames(t *testing.T) {
	st, _ := subStore(t)
	var mu sync.Mutex
	var notes []string
	block := make(chan struct{})
	e := &SubagentEnroller{Store: st, Project: "Proj", Notify: func(s string) {
		mu.Lock()
		notes = append(notes, s)
		mu.Unlock()
		if strings.Contains(s, "joined") {
			<-block
		}
	}}
	line := fixtureLines(t, "agent_start.jsonl")[0]
	// The first applied frame blocks the worker inside Notify, so the queue fills.
	for i := 0; i < subagentQueue*4; i++ {
		e.Observe(line)
	}
	close(block)
	e.Close()
	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, n := range notes {
		if strings.Contains(n, "dropped") {
			found = true
		}
	}
	if !found {
		t.Fatalf("a full queue must be reported, notes: %q", notes)
	}
}

func TestResolveIDIsReadOnlyAndAcceptsHandles(t *testing.T) {
	st := OpenAt(t.TempDir())
	s := New("Release lanes", "Proj", time.Now())
	s.Handle = "release"
	if err := st.Create(s); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{s.ID, "release", "Release lanes", "rel"} {
		if id, err := st.ResolveID(ref); err != nil || id != s.ID {
			t.Fatalf("ResolveID(%q) = %q, %v", ref, id, err)
		}
	}
	if _, err := st.ResolveID("nope"); err == nil {
		t.Fatal("an unknown ref must not resolve")
	}
}
