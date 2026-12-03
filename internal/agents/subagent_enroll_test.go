package agents

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
)

// The Claude stream pump must hand every raw line to the sub-agent enroller:
// a background Agent start joins the sole open squadron and its notification
// marks it done. Only verified reports can mark a member READY.
func TestPumpOutputEnrollsBackgroundSubagents(t *testing.T) {
	st := squadron.OpenAt(t.TempDir())
	sq := squadron.New("lane work", "Proj", time.Now())
	if err := st.Create(sq); err != nil {
		t.Fatal(err)
	}
	var stream strings.Builder
	for _, f := range []string{"agent_start.jsonl", "notify_ready.jsonl"} {
		b, err := os.ReadFile(filepath.Join("..", "squadron", "testdata", "subagent", f))
		if err != nil {
			t.Fatal(err)
		}
		stream.Write(b)
	}
	e := &squadron.SubagentEnroller{
		Store: st, Project: "Proj",
		Parent:    func() (string, string) { return "fixture-lane", "claude@fixture" },
		SessionID: func() string { return "fixture-thread" },
	}
	var pending atomic.Int32
	if _, err := pumpOutputObserved(strings.NewReader(stream.String()), t.TempDir(), "Proj", "", "",
		func(ChatEvent) {}, &pending, nil, nil, nil, nil, nil, nil, e.Observe); err != nil {
		t.Fatal(err)
	}
	e.Close()
	got, err := st.Load(sq.ID)
	if err != nil || len(got.Members) != 1 {
		t.Fatalf("the pump must enroll the background agent: %v %+v", err, got)
	}
	if m := got.Members[0]; m.Status != squadron.StatusDone || m.Task != "READY" || m.ReadyHead != "" ||
		m.ReadyAt != nil || m.EnrolledBy != "dispatch" || m.SubagentKey == "" {
		t.Fatalf("completion must reach the member as prose: %+v", m)
	}
}

// A chat that keeps nothing never enrolls, and an ordinary chat does. The
// standard chat case guards the check itself: ChatPrivacy returns "standard"
// for an ordinary chat, so comparing it to "" skipped every chat.
func TestNewSubagentEnrollerPrivacyGate(t *testing.T) {
	t.Setenv("COMMANDEM_NO_SUBAGENT_ENROLL", "")
	emit := func(ChatEvent) {}
	sess := func() string { return "" }
	cases := []struct {
		name string
		mut  func(*ChatOpts)
		want bool
	}{
		{"standard", func(o *ChatOpts) {}, true},
		{"explicit standard", func(o *ChatOpts) { o.PrivacyMode = PrivacyStandard }, true},
		{"incognito flag", func(o *ChatOpts) { o.Incognito = true }, false},
		{"incognito mode", func(o *ChatOpts) { o.PrivacyMode = PrivacyIncognito }, false},
		{"strict", func(o *ChatOpts) { o.PrivacyMode = PrivacyStrict }, false},
		{"unknown label", func(o *ChatOpts) { o.PrivacyMode = "future" }, false},
		{"no project", func(o *ChatOpts) { o.Project = "" }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opts := ChatOpts{Project: "Proj"}
			c.mut(&opts)
			if got := newSubagentEnroller(opts, emit, sess) != nil; got != c.want {
				t.Fatalf("enroller present = %v, want %v", got, c.want)
			}
		})
	}
	t.Setenv("COMMANDEM_NO_SUBAGENT_ENROLL", "1")
	if newSubagentEnroller(ChatOpts{Project: "Proj"}, emit, sess) != nil {
		t.Fatal("COMMANDEM_NO_SUBAGENT_ENROLL must disable enrollment")
	}
}
