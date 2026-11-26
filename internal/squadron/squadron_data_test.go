package squadron

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func sp(s string) *string { return &s }

func TestBeatCorrectsModelAndEmptyBeatLeavesItAlone(t *testing.T) {
	s := New("t", "P", t0)
	if _, err := s.Join(JoinInput{ID: "a", Agent: "claude", Model: "sonnet"}, t0); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(2 * time.Minute)
	if ch, _, err := s.Beat(BeatInput{ID: "a", Model: sp("opus"), ChatAddress: sp("claude@x")}, now); err != nil || !ch {
		t.Fatalf("beat changed=%v err=%v", ch, err)
	}
	m := s.Member("a")
	if m.Model != "opus" || m.ChatAddress != "claude@x" {
		t.Fatalf("model/address not corrected: %+v", m)
	}
	if _, _, err := s.Beat(BeatInput{ID: "a", Model: sp(""), Agent: nil}, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if s.Member("a").Model != "opus" || s.Member("a").Agent != "claude" {
		t.Fatalf("an empty value must leave the field alone: %+v", s.Member("a"))
	}
}

func TestModelSourceNeverInferred(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "claude-9"}, t0) // slot name says claude; model is not reported
	_, _ = s.Join(JoinInput{ID: "b", Model: "sonnet"}, t0)
	v := Derive(s, t0, Deps{})
	if v.Members[0].ModelSource != "" || v.Members[0].Model != "" {
		t.Fatalf("model inferred from the slot name: %+v", v.Members[0])
	}
	if v.Members[1].ModelSource != "reported" {
		t.Fatalf("reported model: %q", v.Members[1].ModelSource)
	}
}

func TestStopModeByMember(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "pidlane", PID: 4242}, t0)
	_, _ = s.Join(JoinInput{ID: "sub", PID: 4242, InProcess: true}, t0)
	_, _ = s.Join(JoinInput{ID: "bare"}, t0)
	_, _ = s.Join(JoinInput{ID: "gone"}, t0)
	_ = s.Leave("gone", true, "", t0)
	v := Derive(s, t0, Deps{})
	got := map[string]string{}
	for _, m := range v.Members {
		got[m.ID] = m.StopMode
	}
	want := map[string]string{"pidlane": "pid", "sub": "note", "bare": "note", "gone": "none"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stop modes %v want %v", got, want)
	}
}

func TestTrackExtendsOpensAndCaps(t *testing.T) {
	m := &Member{Status: StatusRunning}
	m.recordTrack(t0, nil)
	m.recordTrack(t0.Add(3*time.Minute), nil)
	if len(m.Track) != 1 || !m.Track[0].To.Equal(t0.Add(3*time.Minute)) {
		t.Fatalf("a same-status beat must extend the span: %+v", m.Track)
	}
	m.recordTrack(t0.Add(3*time.Minute+StaleThreshold(0)+time.Second), nil)
	if len(m.Track) != 2 {
		t.Fatalf("a gap over the stale threshold must open a span: %+v", m.Track)
	}
	m.Status = StatusDone
	m.recordTrack(t0.Add(time.Hour), nil)
	if len(m.Track) != 3 || m.Track[2].Status != StatusDone {
		t.Fatalf("a status change must open a span: %+v", m.Track)
	}
	for i := 0; i < 100; i++ {
		m.Status = Statuses[i%2]
		m.recordTrack(t0.Add(2*time.Hour+time.Duration(i)*time.Minute), nil)
	}
	if len(m.Track) != MaxTrackSpans {
		t.Fatalf("track cap: %d", len(m.Track))
	}
}

func TestTrackRecordedByJoinAndBeat(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a"}, t0)
	_, _, _ = s.Beat(BeatInput{ID: "a", Status: StatusWaitingBuildSlot}, t0.Add(time.Minute))
	_, _, _ = s.Beat(BeatInput{ID: "a", Status: StatusRunning}, t0.Add(2*time.Minute))
	tr := s.Member("a").Track
	if len(tr) != 3 || tr[1].Status != StatusWaitingBuildSlot {
		t.Fatalf("track %+v", tr)
	}
}

func TestCoordinatorQuietWhenInProcessLaneIsBeating(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "coord"}, t0)
	_, _ = s.Join(JoinInput{ID: "sub", InProcess: true}, t0)
	now := t0.Add(25 * time.Minute)
	// Only the coordinator is silent: stale.
	s.Member("sub").HeartbeatAt = t0
	v := Derive(s, now, Deps{})
	if v.CoordinatorStaleness != StalenessStale || v.CoordinatorSilentSeconds != 25*60 {
		t.Fatalf("silent coordinator: %q %d", v.CoordinatorStaleness, v.CoordinatorSilentSeconds)
	}
	// An in-process lane beat 1 minute ago: the coordinator is quiet, never fresh or stale.
	s.Member("sub").HeartbeatAt = now.Add(-time.Minute)
	v = Derive(s, now, Deps{})
	if v.CoordinatorStaleness != StalenessQuiet {
		t.Fatalf("coordinator with a beating in-process lane must read quiet, got %q", v.CoordinatorStaleness)
	}
	// A beating builder that is NOT in-process does not soften it.
	s.Member("sub").InProcess = false
	v = Derive(s, now, Deps{})
	if v.CoordinatorStaleness != StalenessStale {
		t.Fatalf("a separate lane must not soften: %q", v.CoordinatorStaleness)
	}
}

func TestBehindAgainstTrunk(t *testing.T) {
	root := t.TempDir()
	primary := filepath.Join(root, "primary")
	if err := os.Mkdir(primary, 0o755); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, primary, "init", "-b", "main")
	fixtureWrite(t, primary, "a.txt")
	wt := filepath.Join(root, "wt")
	fixtureGit(t, primary, "worktree", "add", "-b", "agent/x", wt)
	fixtureWrite(t, primary, "b.txt")
	fixtureWrite(t, primary, "c.txt")
	fixtureWrite(t, wt, "own.txt")
	g, ok := ObserveGit(wt)
	if !ok || g.Behind != 2 || g.Ahead != 1 {
		t.Fatalf("behind/ahead = %d/%d ok=%v, want 2/1", g.Behind, g.Ahead, ok)
	}
}

func mvp(id string, ahead int, dirty bool, status Status, paths ...string) MemberView {
	m := MemberView{Status: status, TouchedPaths: paths, TouchedSource: "git", Ahead: ahead, Dirty: dirty}
	m.ID = id
	return m
}

func TestOverlapFilesGroupSixPairsIntoOneFile(t *testing.T) {
	ms := []MemberView{
		mvp("claude-4", 1, false, StatusRunning, "W.swift"),
		mvp("claude-6", 1, false, StatusRunning, "W.swift"),
		mvp("claude-7", 1, false, StatusRunning, "W.swift"),
		mvp("claude-9", 1, false, StatusRunning, "W.swift", "S.swift"),
		mvp("claude-5", 1, false, StatusRunning, "S.swift"),
	}
	pairs := overlaps(ms)
	if len(pairs) != 7 {
		t.Fatalf("pairs %d", len(pairs))
	}
	files := overlapFiles(ms, pairs)
	if len(files) != 2 || files[0].Path != "W.swift" || !reflect.DeepEqual(files[0].Members, []string{"claude-4", "claude-6", "claude-7", "claude-9"}) {
		t.Fatalf("files %+v", files)
	}
	if !reflect.DeepEqual(files[1].Members, []string{"claude-5", "claude-9"}) {
		t.Fatalf("second file %+v", files[1])
	}
}

func TestLandingOrder(t *testing.T) {
	// A 4-clique on w.swift plus an independent lane; ties break by id.
	ms := []MemberView{
		mvp("d", 1, false, StatusDone, "w.swift"),
		mvp("c", 1, false, StatusDone, "w.swift"),
		mvp("b", 1, false, StatusRunning, "w.swift"),
		mvp("a", 1, true, StatusRunning, "w.swift"),
		mvp("z", 2, false, StatusDone, "solo.go"),
	}
	got := LandingOrder(ms)
	var order []string
	for _, s := range got {
		order = append(order, s.Member)
	}
	if !reflect.DeepEqual(order, []string{"z", "a", "b", "c", "d"}) {
		t.Fatalf("order %v", order)
	}
	if got[0].SharedFiles != 0 || !got[0].Ready || got[0].Why != "no shared files, ready" {
		t.Fatalf("independent lane: %+v", got[0])
	}
	if got[1].Ready || !strings.Contains(got[1].Why, "uncommitted changes") || got[1].SharedFiles != 1 ||
		!reflect.DeepEqual(got[1].After, []string{"b", "c", "d"}) {
		t.Fatalf("dirty lane: %+v", got[1])
	}
	// The last lane shares nothing with the remaining set (itself).
	if got[4].SharedFiles != 0 || !got[4].Ready {
		t.Fatalf("last lane: %+v", got[4])
	}
	// Not candidates: no git, nothing ahead and clean, left, dismissed.
	none := mvp("n", 0, false, StatusRunning, "w.swift")
	nogit := mvp("g", 1, false, StatusRunning, "w.swift")
	nogit.TouchedSource = "reported"
	if len(LandingOrder([]MemberView{none, nogit})) != 0 {
		t.Fatal("non-candidates ranked")
	}
}

func TestSummaryCountsEqualMembersWithoutDoubleCountingOverlays(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a"}, t0)
	_, _ = s.Join(JoinInput{ID: "b", PID: 99999}, t0) // dead pid
	_, _ = s.Join(JoinInput{ID: "c"}, t0)
	_ = s.Leave("c", true, "", t0)
	v := Derive(s, t0.Add(time.Hour), Deps{PIDAlive: func(int, string) bool { return false }})
	sum := v.Summary
	if sum.Running+sum.Waiting+sum.Owner+sum.Blocked+sum.Done+sum.Stopped != sum.Members {
		t.Fatalf("statuses do not sum to members: %+v", sum)
	}
}

func TestSlugAndHandleUniqueness(t *testing.T) {
	cases := map[string]string{
		"Beta week lanes":                     "beta-week",
		"The Beta Week Lanes for Everyone":    "beta-week-everyone",
		"Signing + notarization sprint 2 now": "signing-notarization-sprint",
		"lanes":                               "lanes",
		"!!!":                                 "squadron",
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
	taken := map[string]bool{"beta-week": true, "beta-week-2": true}
	if got := UniqueHandle("beta-week", taken); got != "beta-week-3" {
		t.Fatalf("clash suffix: %q", got)
	}
}

func TestCreateAssignsUniqueHandleAmongOpen(t *testing.T) {
	st := OpenAt(filepath.Join(t.TempDir(), "squadrons"))
	a, b := New("Beta week lanes", "P", t0), New("Beta week lanes", "P", t0.Add(time.Second))
	for _, s := range []*Squadron{a, b} {
		if err := st.Create(s); err != nil {
			t.Fatal(err)
		}
	}
	if a.Handle != "beta-week" || b.Handle != "beta-week-2" {
		t.Fatalf("handles %q %q", a.Handle, b.Handle)
	}
	// Closing frees the handle.
	_ = st.Update(a.ID, func(s *Squadron) error { return s.Close(t0) })
	c := New("Beta week lanes", "P", t0.Add(2*time.Second))
	_ = st.Create(c)
	if c.Handle != "beta-week" {
		t.Fatalf("closed squadron must free its handle: %q", c.Handle)
	}
}

func TestResolveByHandleNameIDPrefixAndAmbiguity(t *testing.T) {
	st := OpenAt(filepath.Join(t.TempDir(), "squadrons"))
	beta := New("Beta week lanes", "P", t0)
	sign := New("Signing sprint", "P", t0.Add(time.Second))
	sign2 := New("Signing cleanup", "P", t0.Add(2*time.Second))
	for _, s := range []*Squadron{beta, sign, sign2} {
		if err := st.Create(s); err != nil {
			t.Fatal(err)
		}
	}
	ok := func(ref string, want *Squadron) {
		t.Helper()
		got, err := st.Resolve(ref)
		if err != nil || got.ID != want.ID {
			t.Fatalf("Resolve(%q) = %v, %v; want %s", ref, got, err, want.ID)
		}
	}
	ok("beta-week", beta)           // handle
	ok("Beta week lanes", beta)     // name
	ok("beta week lanes", beta)     // name, any case
	ok(beta.ID, beta)               // id
	ok(beta.ID[:6], beta)           // id prefix
	ok("bet", beta)                 // handle prefix
	ok("signing-sp", sign)          // handle prefix, unique
	ok("sprint", sign)              // substring, unique
	ok("week", beta)                // substring of handle
	_, err := st.Resolve("signing") // prefix of two
	if !errors.Is(err, ErrAmbiguous) || !strings.Contains(err.Error(), sign.ID) || !strings.Contains(err.Error(), sign2.ID) {
		t.Fatalf("ambiguous must refuse and list candidates: %v", err)
	}
	if _, err := st.Resolve("nothing-like-it"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("not found: %v", err)
	}
}

func TestBackfillStoresHandleOnFirstRead(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "squadrons")
	st := OpenAt(dir)
	s := New("Old squadron", "P", t0)
	s.Handle = "x" // create path keeps a preset handle; clear it on disk below
	if err := st.Create(s); err != nil {
		t.Fatal(err)
	}
	if err := st.Update(s.ID, func(q *Squadron) error { q.Handle = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, s.ID+".json"))
	if strings.Contains(string(raw), `"handle"`) {
		t.Fatalf("fixture still has a handle: %s", raw)
	}
	got, err := st.Load(s.ID)
	if err != nil || got.Handle != "old" {
		t.Fatalf("backfill on read: %+v %v", got, err)
	}
	raw, _ = os.ReadFile(filepath.Join(dir, s.ID+".json"))
	if !strings.Contains(string(raw), `"handle": "old"`) || !strings.Contains(string(raw), fmt.Sprintf(`"schema_version": %d`, CurrentSchemaVersion)) {
		t.Fatalf("backfilled handle not stored (or schema changed): %s", raw)
	}
	// List backfills a second clashing record with a suffix, oldest first.
	s2 := New("Old squadron", "P", t0.Add(time.Hour))
	_ = st.Create(s2)
	_ = st.Update(s2.ID, func(q *Squadron) error { q.Handle = ""; return nil })
	all, _ := st.List()
	hs := map[string]string{}
	for _, q := range all {
		hs[q.ID] = q.Handle
	}
	if hs[s.ID] != "old" || hs[s2.ID] != "old-2" {
		t.Fatalf("list backfill: %v", hs)
	}
}

func TestRenameKeepsIDAndLinkMission(t *testing.T) {
	st := OpenAt(filepath.Join(t.TempDir(), "squadrons"))
	a, b := New("Alpha run", "P", t0), New("Beta run", "P", t0.Add(time.Second))
	_ = st.Create(a)
	_ = st.Create(b)
	if err := st.Update(b.ID, func(s *Squadron) error { return s.Rename("Alpha run", st.OpenHandles(s.ID)) }); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Load(b.ID)
	if got.ID != b.ID || got.Title != "Alpha run" || got.Handle != "alpha-run-2" {
		t.Fatalf("rename: %+v", got)
	}
	if err := st.Update(b.ID, func(s *Squadron) error {
		return s.LinkMission("P@m-1", []PlannedTask{{Ref: "1", Title: "x"}})
	}); err != nil {
		t.Fatal(err)
	}
	got, _ = st.Load(b.ID)
	if got.MissionRef != "P@m-1" || len(got.PlannedTasks) != 1 {
		t.Fatalf("link: %+v", got)
	}
}

func TestOwnerWaitStartSurvivesTrackEviction(t *testing.T) {
	start := time.Date(2026, 11, 26, 1, 0, 0, 0, time.UTC)
	m := Member{Status: StatusWaitingOwner}
	m.recordTrack(start, nil)
	gap := StaleThreshold(0) + time.Second
	for i := 1; i <= MaxTrackSpans; i++ {
		m.recordTrack(start.Add(time.Duration(i)*gap), nil)
	}
	if m.Track[0].From.Equal(start) || !m.OwnerWaitStart(nil).Equal(start) {
		t.Fatalf("wait start = %s, first retained span = %s", m.OwnerWaitStart(nil), m.Track[0].From)
	}
	m.Status = StatusRunning
	m.recordTrack(start.Add(24*time.Hour), nil)
	m.Status = StatusWaitingOwner
	next := start.Add(25 * time.Hour)
	m.recordTrack(next, nil)
	if !m.OwnerWaitStart(nil).Equal(next) {
		t.Fatalf("new wait start = %s, want %s", m.OwnerWaitStart(nil), next)
	}
}

func TestLegacyOwnerWaitRetainsCompatibleEventOnNextBeat(t *testing.T) {
	start := time.Date(2026, 11, 26, 1, 0, 0, 0, time.UTC)
	waitEvent := []Event{{At: start, Kind: EventStatusChange, Member: "lane", Detail: string(StatusWaitingOwner)}}
	recent := start.Add(13 * time.Hour)
	for _, track := range [][]Span{
		nil,
		{{From: recent, To: recent, Status: StatusWaitingOwner}},
	} {
		m := Member{ID: "lane", Status: StatusWaitingOwner, Track: track}
		m.recordTrack(recent.Add(time.Minute), waitEvent)
		if got := m.OwnerWaitStart(nil); !got.Equal(start) {
			t.Fatalf("legacy wait start = %s, want %s", got, start)
		}
	}
	m := Member{ID: "lane", Status: StatusWaitingOwner, Track: []Span{
		{From: start.Add(time.Hour), To: recent, Status: StatusRunning},
		{From: recent, To: recent, Status: StatusWaitingOwner},
	}}
	m.recordTrack(recent.Add(time.Minute), waitEvent)
	if got := m.OwnerWaitStart(nil); !got.Equal(recent) {
		t.Fatalf("later wait used an obsolete event: got %s, want %s", got, recent)
	}
}
