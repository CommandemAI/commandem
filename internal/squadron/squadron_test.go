package squadron

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 18, 21, 0, 0, 0, time.UTC)

func member(beat time.Time) Member {
	return Member{ID: "m", Status: StatusRunning, Task: "sign helpers", HeartbeatAt: beat}
}

func TestStalenessTable(t *testing.T) {
	min := time.Minute
	cases := []struct {
		name string
		age  time.Duration
		thr  time.Duration
		l    Liveness
		want Staleness
	}{
		{"fresh under threshold", 9 * min, 10 * min, Liveness{}, StalenessFresh},
		{"quiet alive 14m", 14 * min, 10 * min, Liveness{PID: 5, PIDAlive: true}, StalenessQuiet},
		{"quiet via other signal", 14 * min, 10 * min, Liveness{Other: true}, StalenessQuiet},
		{"stale silent 22m no signal", 22 * min, 10 * min, Liveness{}, StalenessStale},
		{"stale alive but over 3x", 41 * min, 10 * min, Liveness{PID: 5, PIDAlive: true}, StalenessStale},
		{"dead pid", 2 * min, 10 * min, Liveness{PID: 5}, StalenessDead},
		{"threshold 5: 6m no signal is stale", 6 * min, 5 * min, Liveness{}, StalenessStale},
		{"threshold 10: 6m is fresh", 6 * min, 10 * min, Liveness{}, StalenessFresh},
		{"threshold 5: 12m alive is quiet", 12 * min, 5 * min, Liveness{Other: true}, StalenessQuiet},
		{"threshold 5: 16m alive is stale (3x)", 16 * min, 5 * min, Liveness{Other: true}, StalenessStale},
	}
	for _, c := range cases {
		got := ComputeStaleness(member(t0.Add(-c.age)), t0, c.thr, c.l)
		if got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
	left := member(t0.Add(-time.Hour))
	tt := t0
	left.LeftAt = &tt
	if got := ComputeStaleness(left, t0, 10*min, Liveness{}); got != "" {
		t.Errorf("a member that left has no staleness, got %q", got)
	}
}

// A stale member is never dropped: it stays in the view with its last task.
func TestStaleMemberStaysWithLastTask(t *testing.T) {
	s := New("t", "Proj", t0)
	if _, err := s.Join(JoinInput{ID: "sub-docs", Task: "reading Sparkle docs"}, t0); err != nil {
		t.Fatal(err)
	}
	v := Derive(s, t0.Add(25*time.Minute), Deps{})
	if len(v.Members) != 1 {
		t.Fatalf("stale member dropped: %+v", v.Members)
	}
	m := v.Members[0]
	if m.Staleness != StalenessStale || m.Task != "reading Sparkle docs" || m.Status != StatusRunning {
		t.Fatalf("want stale + last task + reported status kept: %+v", m)
	}
	if !strings.Contains(m.Why, "silent 25m") || !strings.Contains(m.Why, "reading Sparkle docs") {
		t.Fatalf("why does not explain itself: %q", m.Why)
	}
	if v.Summary.Stale != 1 {
		t.Fatalf("summary: %+v", v.Summary)
	}
}

func TestDeadPIDReadsStoppedAndKeepsRow(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "claude-4", Task: "rebuild", PID: 999, PIDStarted: "x"}, t0)
	v := Derive(s, t0.Add(time.Minute), Deps{PIDAlive: func(int, string) bool { return false }})
	m := v.Members[0]
	if m.Staleness != StalenessDead || m.Status != StatusStopped || m.ReportedStatus != StatusRunning {
		t.Fatalf("%+v", m)
	}
	if !strings.Contains(m.Why, "did not leave") {
		t.Fatalf("why: %q", m.Why)
	}
}

func TestDuplicateClaimWarnsAndProceeds(t *testing.T) {
	s := New("t", "P", t0)
	if w, _ := s.Join(JoinInput{ID: "claude-1", Claims: []string{"signing"}}, t0); len(w) != 0 {
		t.Fatalf("first claim warned: %v", w)
	}
	w, err := s.Join(JoinInput{ID: "sub-sign", Claims: []string{"Signing"}}, t0.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("duplicate claim must proceed: %v", err)
	}
	if len(w) != 1 || w[0].Holder != "claude-1" || w[0].Kind != "unit" {
		t.Fatalf("warnings: %+v", w)
	}
	if !strings.Contains(w[0].String(), `unit "Signing" is already claimed by claude-1 (running, 2m)`) {
		t.Fatalf("text: %s", w[0])
	}
	if got := s.Member("sub-sign"); got == nil || len(got.Claims) != 1 {
		t.Fatalf("claim not recorded: %+v", got)
	}
	var ev int
	for _, e := range s.Events {
		if e.Kind == EventClaimOverlap {
			ev++
		}
	}
	if ev != 1 {
		t.Fatalf("want one claim_overlap event, got %d", ev)
	}
	v := Derive(s, t0.Add(3*time.Minute), Deps{})
	if len(v.Overlaps) != 1 || v.Overlaps[0].Claims[0] == "" {
		t.Fatalf("overlap not derived: %+v", v.Overlaps)
	}
}

func TestStaleHolderStillWarns(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a", Claims: []string{"signing"}}, t0)
	w, _ := s.Join(JoinInput{ID: "b", Claims: []string{"signing"}}, t0.Add(40*time.Minute))
	if len(w) != 1 {
		t.Fatalf("a stale lane may still hold work; want a warning: %v", w)
	}
	// but a member that left holds nothing
	_ = s.Leave("a", true, "", t0.Add(41*time.Minute))
	if w, _ := s.Join(JoinInput{ID: "c", Claims: []string{"signing"}}, t0.Add(42*time.Minute)); len(w) != 1 || w[0].Holder != "b" {
		t.Fatalf("only b should hold it now: %v", w)
	}
}

func TestPathOverlapAndReserved(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a", Paths: []string{"menubar/build.sh", "internal/agents/x.go"}}, t0)
	_, _ = s.Join(JoinInput{ID: "b", Paths: []string{"menubar/", "internal/agents/y.go"}}, t0)
	_, _ = s.Join(JoinInput{ID: "c", Paths: []string{"docs/a.md"}}, t0)
	v := Derive(s, t0, Deps{})
	if len(v.Overlaps) != 1 {
		t.Fatalf("a-b only (disjoint control c): %+v", v.Overlaps)
	}
	o := v.Overlaps[0]
	if len(o.Paths) != 1 || o.Paths[0] != "menubar/build.sh" {
		t.Fatalf("paths: %+v", o)
	}
	if len(o.Reserved) != 2 {
		t.Fatalf("two lanes in reserved internal/agents/ must be flagged even on different files: %+v", o)
	}
}

func TestBeatNoOpWithinWindow(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a", Task: "x"}, t0)
	task := "x"
	ch, _, err := s.Beat(BeatInput{ID: "a", Task: &task}, t0.Add(30*time.Second))
	if err != nil || ch {
		t.Fatalf("unchanged beat within 60s must be a no-op: changed=%v err=%v", ch, err)
	}
	if s.Member("a").HeartbeatAt != t0 {
		t.Fatal("no-op beat advanced the heartbeat")
	}
	ch, _, _ = s.Beat(BeatInput{ID: "a", Task: &task}, t0.Add(90*time.Second))
	if !ch {
		t.Fatal("an unchanged beat after the window must refresh the heartbeat")
	}
	task2 := "y"
	ch, _, _ = s.Beat(BeatInput{ID: "a", Task: &task2}, t0.Add(100*time.Second))
	if !ch || s.Member("a").Task != "y" {
		t.Fatal("task change must write")
	}
	var tc int
	for _, e := range s.Events {
		if e.Kind == EventTaskChanged {
			tc++
		}
	}
	if tc != 1 {
		t.Fatalf("task_changed events: %d", tc)
	}
}

func TestBeatReadyReportRejectsDifferentBytesForTheSameHead(t *testing.T) {
	s := New("t", "P", t0)
	if _, err := s.Join(JoinInput{ID: "a"}, t0); err != nil {
		t.Fatal(err)
	}
	head := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	report := "ready-one\n"
	changed, _, err := s.Beat(BeatInput{ID: "a", ReadyHead: &head, ReadyReport: &report}, t0.Add(time.Minute))
	if err != nil || !changed || s.Member("a").ReadyHead != head || s.Member("a").ReadyReport != report {
		t.Fatalf("first report: changed=%v err=%v", changed, err)
	}
	if _, _, err := s.Beat(BeatInput{ID: "a", ReadyHead: &head, ReadyReport: &report}, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	other := "ready-two\n"
	if _, _, err := s.Beat(BeatInput{ID: "a", ReadyHead: &head, ReadyReport: &other}, t0.Add(3*time.Minute)); err == nil || !strings.Contains(err.Error(), "different bytes") {
		t.Fatalf("same-head conflict = %v", err)
	}
	if s.Member("a").ReadyReport != report {
		t.Fatalf("conflict replaced the stored report: %q", s.Member("a").ReadyReport)
	}
	head2 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, _, err := s.Beat(BeatInput{ID: "a", ReadyHead: &head2, ReadyReport: &other}, t0.Add(4*time.Minute)); err != nil || s.Member("a").ReadyHead != head2 || s.Member("a").ReadyReport != other {
		t.Fatalf("new head: err=%v report=%q", err, s.Member("a").ReadyReport)
	}
}

func TestBeatUnknownMemberNamesJoin(t *testing.T) {
	s := New("t", "P", t0)
	_, _, err := s.Beat(BeatInput{ID: "ghost"}, t0)
	if !errors.Is(err, ErrNoMember) || !strings.Contains(err.Error(), "join") {
		t.Fatalf("%v", err)
	}
}

func TestBlockedStatusAndReason(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a"}, t0)
	r := "needs notary profile name"
	if _, _, err := s.Beat(BeatInput{ID: "a", Blocked: &r}, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	m := s.Member("a")
	if m.Status != StatusBlocked || m.BlockedReason != r {
		t.Fatalf("%+v", m)
	}
	if _, _, err := s.Beat(BeatInput{ID: "a", Status: StatusRunning}, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if m := s.Member("a"); m.Status != StatusRunning || m.BlockedReason != "" {
		t.Fatalf("unblocking must clear the reason: %+v", m)
	}
	if _, _, err := s.Beat(BeatInput{ID: "a", Status: "bogus"}, t0.Add(3*time.Minute)); err == nil {
		t.Fatal("unknown status accepted")
	}
}

func TestDoneWithoutCheckIsClaimed(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "codex-1"}, t0)
	ff := "go test ./x"
	_, _, _ = s.Beat(BeatInput{ID: "codex-1", FailFirst: &ff}, t0.Add(time.Minute))
	_ = s.Leave("codex-1", true, "", t0.Add(2*time.Minute))
	m := Derive(s, t0.Add(3*time.Minute), Deps{}).Members[0]
	if m.Grade == nil || m.Grade.State != "claimed" || m.Grade.Label != "done (claimed)" {
		t.Fatalf("grade: %+v", m.Grade)
	}
	if m.FailFirst != "claimed" {
		t.Fatalf("a reported fail-first is a claim, never seen: %q", m.FailFirst)
	}
}

func TestReceiptsHookCanOnlyMarkSeenViaVerifier(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a", Dir: "/w"}, t0)
	_ = s.Leave("a", true, "", t0)
	d := Deps{Receipts: func(Member) (Grade, bool) {
		return Grade{State: "check_passed_unproven", Label: "Check passed, not shown to discriminate", Receipts: 2}, true
	}}
	m := Derive(s, t0, d).Members[0]
	if m.Grade.State != "check_passed_unproven" || m.FailFirst == "seen" {
		t.Fatalf("%+v %s", m.Grade, m.FailFirst)
	}
	d = Deps{Receipts: func(Member) (Grade, bool) { return Grade{State: "verified", FailFirstSeen: true}, true }}
	if m := Derive(s, t0, d).Members[0]; m.FailFirst != "seen" {
		t.Fatalf("verifier arm must show seen: %s", m.FailFirst)
	}
}

func TestSlotWaitAndGitDerive(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a", Dir: "/w/a", Status: StatusWaitingBuildSlot, Paths: []string{"x.go"}}, t0)
	d := Deps{
		SlotWait: func(Member) (int, int, bool) { return 2, 3, true },
		Git: func(dir string) (GitState, bool) {
			return GitState{Branch: "agent/a", Ahead: 2, Commit: &Commit{SHA: "a1b2c3"}, Touched: []string{"y.go"}}, true
		},
	}
	m := Derive(s, t0, d).Members[0]
	if m.WaitPosition != 2 || m.WaitOf != 3 || m.GitBranch != "agent/a" || m.LastCommit.SHA != "a1b2c3" {
		t.Fatalf("%+v", m)
	}
	if m.TouchedSource != "git" || len(m.TouchedPaths) != 2 {
		t.Fatalf("touched: %v %s", m.TouchedPaths, m.TouchedSource)
	}
}

func TestClosedRefusesJoinAndBeat(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a"}, t0)
	_ = s.Close(t0)
	if _, err := s.Join(JoinInput{ID: "b"}, t0); !errors.Is(err, ErrClosed) {
		t.Fatalf("%v", err)
	}
	if _, _, err := s.Beat(BeatInput{ID: "a"}, t0); !errors.Is(err, ErrClosed) {
		t.Fatalf("%v", err)
	}
	if err := s.Close(t0); !errors.Is(err, ErrClosed) {
		t.Fatalf("double close: %v", err)
	}
}

func TestPlannedTaskFillsJoin(t *testing.T) {
	s := New("t", "P", t0)
	s.PlannedTasks = []PlannedTask{{Ref: "2", Title: "Notarize the pkg"}}
	_, _ = s.Join(JoinInput{ID: "a", TaskRef: "2"}, t0)
	if m := s.Member("a"); m.Task != "Notarize the pkg" || m.TaskRef != "2" {
		t.Fatalf("%+v", m)
	}
}

func TestBounds(t *testing.T) {
	s := New(strings.Repeat("t", 500), "P", t0)
	long := strings.Repeat("é", 400)
	_, _ = s.Join(JoinInput{ID: "a", Task: long}, t0)
	for i := 0; i < 300; i++ {
		s.AddEvent(t0, EventJoined, "a", "x")
	}
	s.Bound()
	if len(s.Title) > 200 || len(s.Member("a").Task) > MaxTaskBytes || !strings.HasSuffix(s.Member("a").Task, TruncationMarker) {
		t.Fatalf("not bounded: %d %d", len(s.Title), len(s.Member("a").Task))
	}
	if len(s.Events) != MaxEvents {
		t.Fatalf("events %d", len(s.Events))
	}
	for i := 0; i < MaxMembers+5; i++ {
		_, err := s.Join(JoinInput{ID: "m" + string(rune('A'+i%26)) + string(rune('a'+i/26))}, t0)
		if i >= MaxMembers-1 && err == nil && len(s.Members) > MaxMembers {
			t.Fatal("member cap exceeded")
		}
	}
	if len(s.Members) > MaxMembers {
		t.Fatalf("members %d", len(s.Members))
	}
}

func TestStoreRoundTripCorruptAndNewerSchema(t *testing.T) {
	st := OpenAt(filepath.Join(t.TempDir(), "squadrons"))
	s := New("Beta", "P", t0)
	if err := st.Create(s); err != nil {
		t.Fatal(err)
	}
	if err := st.Create(s); !errors.Is(err, ErrExists) {
		t.Fatalf("%v", err)
	}
	if err := st.Update(s.ID, func(x *Squadron) error { _, err := x.Join(JoinInput{ID: "a"}, t0); return err }); err != nil {
		t.Fatal(err)
	}
	got, err := st.Load(s.ID)
	if err != nil || got.SchemaVersion != CurrentSchemaVersion || got.Member("a") == nil {
		t.Fatalf("%v %+v", err, got)
	}
	if r, err := st.Resolve(s.ID[:5]); err != nil || r.ID != s.ID {
		t.Fatalf("prefix resolve: %v", err)
	}

	// newer schema: refused, byte-identical.
	newer := filepath.Join(st.Dir(), "sq-0000beef.json")
	body := `{"schema_version": 99, "id": "sq-0000beef", "title": "future", "project": "P", "created_at": "2026-11-18T00:00:00Z", "members": [], "future_field": {"x": 1}}`
	if err := os.WriteFile(newer, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	err = st.Update("sq-0000beef", func(x *Squadron) error { x.Title = "changed"; return nil })
	if !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("want ErrNewerSchema, got %v", err)
	}
	if b, _ := os.ReadFile(newer); string(b) != body {
		t.Fatalf("newer-schema file was modified:\n%s", b)
	}

	// corrupt: quarantined, read as empty (not found), never overwritten.
	bad := filepath.Join(st.Dir(), "sq-0000dead.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load("sq-0000dead"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("corrupt file left in place")
	}
	if b, err := os.ReadFile(bad + ".corrupt"); err != nil || string(b) != "{not json" {
		t.Fatalf("quarantine copy: %v %q", err, b)
	}
	list, _ := st.List()
	if len(list) != 2 { // the real one and the future one; the corrupt one is skipped
		t.Fatalf("list: %d", len(list))
	}
}

func TestUpdateSkipWriteLeavesFileUntouched(t *testing.T) {
	st := OpenAt(filepath.Join(t.TempDir(), "sq"))
	s := New("t", "P", t0)
	_ = st.Create(s)
	p := filepath.Join(st.Dir(), s.ID+".json")
	before, _ := os.ReadFile(p)
	if err := st.Update(s.ID, func(x *Squadron) error { x.Title = "zzz"; return ErrSkipWrite }); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) {
		t.Fatal("skip-write rewrote the file")
	}
}

func TestBeatFromNewPIDReadsRunningAfterRestart(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "side", Task: "x", PID: 48198, PIDStarted: "old"}, t0)
	alive := func(pid int, _ string) bool { return pid == 34223 }
	if v := Derive(s, t0.Add(time.Minute), Deps{PIDAlive: alive}); v.Members[0].Status != StatusStopped {
		t.Fatalf("before the beat the old pid is gone: %+v", v.Members[0])
	}
	changed, _, err := s.Beat(BeatInput{ID: "side", PID: 34223, PIDStarted: "new"}, t0.Add(time.Minute))
	if err != nil || !changed {
		t.Fatalf("beat from the new pid must write: %v %v", changed, err)
	}
	m := Derive(s, t0.Add(2*time.Minute), Deps{PIDAlive: alive}).Members[0]
	if s.Member("side").PID != 34223 || m.Status != StatusRunning || m.Staleness != StalenessFresh {
		t.Fatalf("want new pid recorded and running: %+v", m)
	}
}

func TestSessionLiveInNewProcessReadsRestartedNotStopped(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "side", Task: "x", PID: 48198, PIDStarted: "old", SessionID: "sess-1"}, t0)
	dead := func(int, string) bool { return false }
	found := func(m Member) (int, bool) { return 34223, m.SessionID == "sess-1" }
	m := Derive(s, t0.Add(time.Minute), Deps{PIDAlive: dead, SessionAlive: found}).Members[0]
	if m.Status != StatusRunning || !m.Restarted || m.NewPID != 34223 || !strings.Contains(m.Why, "restarted") {
		t.Fatalf("want running + restarted: %+v", m)
	}
}

func TestPIDGoneAndNothingElseReadsStopped(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "side", Task: "x", PID: 48198, PIDStarted: "old", SessionID: "sess-1"}, t0)
	dead := func(int, string) bool { return false }
	none := func(Member) (int, bool) { return 0, false }
	m := Derive(s, t0.Add(time.Minute), Deps{PIDAlive: dead, SessionAlive: none}).Members[0]
	if m.Status != StatusStopped || m.Restarted || m.Staleness != StalenessDead {
		t.Fatalf("want stopped: %+v", m)
	}
}

func TestSessionIDAdditiveSchemaRoundTrip(t *testing.T) {
	st := OpenAt(filepath.Join(t.TempDir(), "squadrons"))
	s := New("Beta", "P", t0)
	if err := st.Create(s); err != nil {
		t.Fatal(err)
	}
	// Old file without session_id, plus an unknown future field on the member.
	if err := st.Update(s.ID, func(x *Squadron) error { _, err := x.Join(JoinInput{ID: "a", PID: 5}, t0); return err }); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Load(s.ID); got.Member("a").SessionID != "" {
		t.Fatalf("an old member reads no session: %+v", got.Member("a"))
	}
	sid := "sess-9"
	if err := st.Update(s.ID, func(x *Squadron) error {
		_, _, err := x.Beat(BeatInput{ID: "a", SessionID: &sid}, t0.Add(time.Minute))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, err := st.Load(s.ID)
	if err != nil || got.Member("a").SessionID != sid || got.Member("a").PID != 5 || got.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("round trip lost a field: %v %+v", err, got.Member("a"))
	}
	b, _ := os.ReadFile(filepath.Join(st.Dir(), s.ID+".json"))
	if !strings.Contains(string(b), `"session_id": "sess-9"`) {
		t.Fatalf("session_id not stored under its additive key:\n%s", b)
	}
}

func TestJoinRecordsLoadoutAdditively(t *testing.T) {
	s := New("t", "P", t0)
	now := t0
	if _, err := s.Join(JoinInput{ID: "w1", Loadout: "Fast Coding"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(JoinInput{ID: "w2"}, now); err != nil {
		t.Fatal(err)
	}
	if s.Member("w1").Loadout != "Fast Coding" || s.Member("w2").Loadout != "" {
		t.Fatalf("%+v", s.Members)
	}
	raw, _ := json.Marshal(s.Member("w2"))
	if strings.Contains(string(raw), "loadout") {
		t.Fatal("empty Loadout must stay out of the JSON (additive)")
	}
	// A rejoin without a Loadout keeps the recorded one.
	if _, err := s.Join(JoinInput{ID: "w1"}, now); err != nil || s.Member("w1").Loadout != "Fast Coding" {
		t.Fatal("rejoin dropped the Loadout", err)
	}
}
