package nextitem

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func it(id string, urgency int) Item { return Item{ID: id, Urgency: urgency} }

func ids(items []Item) []string {
	out := []string{}
	for _, i := range items {
		out = append(out, i.ID)
	}
	return out
}

func TestMergeKeepsInboxOrderAndSlotsStalledByTier(t *testing.T) {
	inbox := []Item{it("a", 100), it("p1", 70), it("p2", 70), it("f", 45)}
	stalled := []Item{it("s90", 90), it("s85", 85), it("s70", 70)}
	got := ids(Merge(inbox, stalled))
	want := []string{"a", "s90", "s85", "p1", "p2", "s70", "f"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestAfterWrapsAndRecovers(t *testing.T) {
	items := []Item{it("a", 3), it("b", 2), it("c", 1)}
	cases := []struct {
		after string
		want  string
		idx   int
	}{
		{"", "a", 1},
		{"a", "b", 2},
		{"b", "c", 3},
		{"c", "a", 1},    // wraps
		{"gone", "a", 1}, // resolved meanwhile: restart
	}
	for _, c := range cases {
		got, idx, total, ok := After(items, c.after)
		if !ok || got.ID != c.want || idx != c.idx || total != 3 {
			t.Errorf("After(%q) = %s %d/%d ok=%v, want %s %d/3", c.after, got.ID, idx, total, ok, c.want, c.idx)
		}
	}
}

func TestAfterSingleItemStaysPut(t *testing.T) {
	got, idx, total, ok := After([]Item{it("only", 1)}, "only")
	if !ok || got.ID != "only" || idx != 1 || total != 1 {
		t.Fatalf("got %s %d/%d", got.ID, idx, total)
	}
}

func TestAfterEmpty(t *testing.T) {
	if _, _, _, ok := After(nil, "x"); ok {
		t.Fatal("empty list must report ok=false")
	}
}

func TestLine(t *testing.T) {
	if g := Line(2, 7, "waiting on your approval"); g != "2 of 7: waiting on your approval" {
		t.Fatal(g)
	}
	if g := Line(0, 0, ""); g != "Nothing is waiting on you." {
		t.Fatal(g)
	}
	if g := Line(1, 3, " "); g != "1 of 3: reason unknown" {
		t.Fatal(g)
	}
}

func TestStalledReasonDistinguishesAndAdmitsUnknown(t *testing.T) {
	_, k1 := StalledReason("waiting_on_agent", "12m")
	_, k2 := StalledReason("idle_after_reply", "12m")
	r3, k3 := StalledReason("", "")
	if k1 != ReasonAgentSilent || k2 != ReasonStoppedMidJob || k3 != ReasonUnknown {
		t.Fatalf("kinds = %s %s %s", k1, k2, k3)
	}
	if r3 != "session went quiet; cause unknown" {
		t.Fatal(r3)
	}
	if StalledUrgency("waiting_on_agent") != 90 || StalledUrgency("idle_after_reply") != 85 || StalledUrgency("") != 85 {
		t.Fatal("stalled tiers must mirror rules.Urgency")
	}
}

func TestInboxReason(t *testing.T) {
	r, k := InboxReason("approval", "Bash: go test", "", "3m")
	if r != "waiting on your approval: Bash: go test (3m)" || k != ReasonWaitingOnYou {
		t.Fatal(r, k)
	}
	if _, k := InboxReason("mystery", "x", "", ""); k != ReasonUnknown {
		t.Fatal("unknown kind must stay unknown")
	}
}

func TestInboxReasonRunFailedVersusFinished(t *testing.T) {
	if r, _ := InboxReason("run", "task", "failed: boom", ""); r != "run failed: task" {
		t.Fatal(r)
	}
	if r, _ := InboxReason("run", "task", "", ""); r != "run finished, needs your review: task" {
		t.Fatal(r)
	}
}

func row(id, tier, project string, urgency int, reason string) Item {
	return Item{ID: id, Source: "inbox", Kind: tier, Tier: tier, Project: project, Urgency: urgency, Reason: reason, ReasonKind: ReasonWaitingOnYou}
}

func TestInboxTier(t *testing.T) {
	cases := []struct {
		kind, detail, want string
		ok                 bool
	}{
		{"approval", "", TierDecide, true},
		{"plan", "", TierDecide, true},
		{"blocked", "", TierBlocked, true},
		{"run", "failed: boom", TierBlocked, true},
		{"run", "", TierReview, true},
		{"review", "", TierReview, true},
		{"reminder", "", TierReview, true},
		{"killed", "", "", false},
	}
	for _, c := range cases {
		got, ok := InboxTier(c.kind, c.detail)
		if got != c.want || ok != c.ok {
			t.Errorf("InboxTier(%q,%q) = %q,%v want %q,%v", c.kind, c.detail, got, ok, c.want, c.ok)
		}
	}
}

// The Home order: a failed run outranks a stalled session and a PR review,
// even though raw urgency says otherwise (failed 50, stalled 90, review 60).
func TestMergeUsesHomeOrderNotRawUrgency(t *testing.T) {
	inbox := []Item{
		row("rev", TierReview, "a", 60, ""), row("fail", TierBlocked, "b", 50, ""),
		row("plan", TierDecide, "c", 70, ""), row("appr", TierDecide, "d", 100, ""),
	}
	stalled := []Item{row("st", TierStalled, "e", 90, "")}
	got := ids(Merge(inbox, stalled))
	want := []string{"appr", "plan", "fail", "st", "rev"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestFoldChecks(t *testing.T) {
	rows := Merge([]Item{row("appr", TierDecide, "alpha", 100, "waiting on your approval")}, nil)
	checks := []Item{
		{ID: "check:alpha", Kind: "check", Tier: TierCheck, Project: "alpha", Urgency: 50, Reason: CheckReason(2)},
		{ID: "check:beta", Kind: "check", Tier: TierCheck, Project: "beta", Urgency: 50, Reason: CheckReason(1)},
	}
	got := FoldChecks(rows, checks)
	if len(got) != 2 {
		t.Fatalf("rows = %v", ids(got))
	}
	if got[0].ID != "appr" || got[0].Reason != "waiting on your approval; also 2 checks failing" {
		t.Errorf("folded row = %+v", got[0])
	}
	if got[1].ID != "check:beta" || got[1].Reason != "1 check failing" {
		t.Errorf("standalone check row = %+v", got[1])
	}
}

func TestCheckAndPRReasonWording(t *testing.T) {
	if CheckReason(0) != "checks failing" || CheckReason(1) != "1 check failing" || CheckReason(3) != "3 checks failing" {
		t.Fatal("check wording")
	}
	if PRReason(1) != "1 pull request to review" || PRReason(4) != "4 pull requests to review" {
		t.Fatal("pr wording")
	}
}

// Golden: the --json row shape the app and Home read. Regenerate with
// COMMANDEM_UPDATE_GOLDEN=1 and review the diff; a field rename or removal
// fails here before it reaches a shell.
func TestItemsJSONGolden(t *testing.T) {
	inbox := []Item{
		{ID: "approval:alpha:ap1", Source: "inbox", Kind: "approval", Tier: TierDecide, Project: "alpha", Urgency: 100,
			Reason: "waiting on your approval: Bash (3m)", ReasonKind: ReasonWaitingOnYou, Age: "3m", Ref: "ap1", Action: "approve-tool ap1"},
		{ID: "run:beta:r9", Source: "inbox", Kind: "run", Tier: TierBlocked, Project: "beta", Urgency: 50,
			Reason: "run failed: ship it (9m)", ReasonKind: ReasonWaitingOnYou, Age: "9m", Ref: "r9", Action: "queue"},
	}
	others := []Item{
		{ID: "stalled:gamma:claude:s1", Source: "stalled", Kind: "stalled", Tier: TierStalled, Project: "gamma", Urgency: 90,
			Reason: "quiet mid-task: you spoke last and the agent went silent (idle 12m)", ReasonKind: ReasonAgentSilent, Age: "12m", Ref: "s1"},
		{ID: "review:prs", Source: "snapshot", Kind: "review", Tier: TierReview, Urgency: 60,
			Reason: "3 pull requests to review", ReasonKind: ReasonWaitingOnYou, Action: "commandem reviews"},
	}
	checks := []Item{
		{ID: "check:beta", Source: "snapshot", Kind: "check", Tier: TierCheck, Project: "beta", Urgency: 50, Reason: CheckReason(2), ReasonKind: ReasonWaitingOnYou},
		{ID: "check:delta", Source: "snapshot", Kind: "check", Tier: TierCheck, Project: "delta", Urgency: 50, Reason: CheckReason(1), ReasonKind: ReasonWaitingOnYou},
	}
	got, err := json.MarshalIndent(FoldChecks(Merge(inbox, others), checks), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "items.golden.json")
	if os.Getenv("COMMANDEM_UPDATE_GOLDEN") == "1" {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden (run with COMMANDEM_UPDATE_GOLDEN=1): %v", err)
	}
	if string(want) != string(got) {
		t.Errorf("golden mismatch.\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// Equal tier and urgency must not flicker between refreshes: the row id breaks
// the tie, whatever order the sources returned them in.
func TestMergeTieBreaksOnIDRegardlessOfInputOrder(t *testing.T) {
	a := row("a", TierReview, "p", 60, "")
	b := row("b", TierReview, "p", 60, "")
	c := row("c", TierReview, "p", 60, "")
	for _, in := range [][]Item{{a, b, c}, {c, b, a}, {b, c, a}} {
		got := ids(Merge(in, nil))
		if got[0] != "a" || got[1] != "b" || got[2] != "c" {
			t.Fatalf("order = %v for input %v", got, ids(in))
		}
	}
}

// A project with rows in several tiers keeps every row; the check folds into
// the highest-ranked one only.
func TestFoldChecksIntoHighestRowOfMixedTiers(t *testing.T) {
	rows := Merge([]Item{
		row("rev", TierReview, "alpha", 60, "PR waiting"),
		row("appr", TierDecide, "alpha", 100, "approval"),
	}, []Item{row("st", TierStalled, "alpha", 90, "quiet")})
	got := FoldChecks(rows, []Item{{ID: "check:alpha", Kind: "check", Tier: TierCheck, Project: "alpha", Reason: CheckReason(2)}})
	if len(got) != 3 {
		t.Fatalf("rows = %v", ids(got))
	}
	if got[0].ID != "appr" || got[0].Reason != "approval; also 2 checks failing" {
		t.Errorf("highest row = %+v", got[0])
	}
	if got[1].Reason != "quiet" || got[2].Reason != "PR waiting" {
		t.Errorf("other rows must be untouched: %+v %+v", got[1], got[2])
	}
}

func TestLineForNamesFailedSources(t *testing.T) {
	if g := LineFor(0, 0, "", []string{"approvals", "runs"}); g != "Nothing found, but couldn't check: approvals, runs." {
		t.Fatal(g)
	}
	if g := LineFor(2, 7, "why", []string{"stalled"}); g != "2 of 7: why (couldn't check: stalled)" {
		t.Fatal(g)
	}
	if g := LineFor(0, 0, "", nil); g != "Nothing is waiting on you." {
		t.Fatal(g)
	}
	if got := Failed(map[string]Source{"b": {Status: SourceError}, "a": {Status: SourceError}, "c": {Status: SourceOK}}); len(got) != 2 || got[0] != "a" {
		t.Fatal(got)
	}
}
