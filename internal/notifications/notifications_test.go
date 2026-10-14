package notifications

import "testing"

// TestKilledRunsAreNeverNotificationWorthy pins the Phase 1 finding
// (2026-10-13): every code path that sets an AgentRun's Phase to Killed is
// the owner's OWN deliberate stop (commandem kill / commandem kill --swarm
// / commandem swarm kill / a cancelled context review); a genuine crash is
// reconciled to Phase==Failed instead. On the investigated machine all 40
// current killed runs carried Err=="killed via commandem kill" and
// Unattended==true, 0 of them a crash. So "killed" must never generate a
// notification -- it is activity-only, full stop.
func TestKilledRunsAreNeverNotificationWorthy(t *testing.T) {
	if ClassifyKilledRun() {
		t.Fatal("ClassifyKilledRun() = true, want false (killed is always a deliberate stop, never notification-worthy)")
	}
	if DefaultOn(KindKilled) {
		t.Fatal("DefaultOn(KindKilled) = true, want false")
	}
}

// TestSystemDiagnosticsAreActivityOnly pins the render/hang-diagnostic kind
// (previously .critical delivery Swift-side) as activity-only by default:
// it is a developer signal, not an owner decision.
func TestSystemDiagnosticsAreActivityOnly(t *testing.T) {
	if DefaultOn(KindSystem) {
		t.Fatal("DefaultOn(KindSystem) = true, want false")
	}
}

// TestUnknownKindDefaultsToActivityOnly: a typo'd or future kind this
// package hasn't learned about yet must never silently become a new
// notification source.
func TestUnknownKindDefaultsToActivityOnly(t *testing.T) {
	if DefaultOn("totally-unknown-kind") {
		t.Fatal("DefaultOn(unknown) = true, want false (fail closed)")
	}
}

// TestActionableKindsDefaultOn covers the kinds the owner always wants to
// hear about: approvals, plans, reviews, fleet runs awaiting you, project
// attention, and the new directive-sync confirmation.
func TestActionableKindsDefaultOn(t *testing.T) {
	for _, k := range []string{
		KindApproval, KindPlan, KindFleet, KindAttention, KindReview,
		KindUpdate, KindDirectiveSync,
	} {
		if !DefaultOn(k) {
			t.Errorf("DefaultOn(%q) = false, want true", k)
		}
	}
}

// TestClassifyFailedRunByKind pins the fan-out-subtask distinction: a run
// dispatched as a single command (Kind=="" or "autopilot") notifies on
// failure; a failed fan-out SUBTASK (Kind=="conduct"/"orchestrate") does
// not -- it is reviewed through its batch's own receipt, not a
// per-subtask ping.
func TestClassifyFailedRunByKind(t *testing.T) {
	cases := []struct {
		runKind string
		want    bool
	}{
		{"", true},
		{"autopilot", true},
		{"conduct", false},
		{"orchestrate", false},
		{"something-else", true},
	}
	for _, c := range cases {
		if got := ClassifyFailedRun(c.runKind); got != c.want {
			t.Errorf("ClassifyFailedRun(%q) = %v, want %v", c.runKind, got, c.want)
		}
	}
}

// TestClassifyBoardMessageNeverNotifiesAnyKind pins the OWNER DECISION
// 2026-10-14 (superseding the earlier "status only" carve-out this test
// used to assert): a real board.jsonl audit (2,253 posts) found 2,025 sent
// agent/project-to-project-or-`all` and 228 From=="" (the owner/orchestrator
// posting to itself), with ZERO recipients ever a person -- so "note" and
// "handoff" being addressed to someone was true but irrelevant, since that
// someone is always a project, never a human. The board is an audit/
// tracking/graph record (commandem board / BoardPaneView / the Activity
// feed / the a2a graph all still show every message unchanged); this gate
// only decides whether a message ALSO raises a human notification, and the
// answer is now never, for any kind.
func TestClassifyBoardMessageNeverNotifiesAnyKind(t *testing.T) {
	for _, k := range []string{"status", "STATUS", "note", "handoff", "", "something-else"} {
		if ClassifyBoardMessage(k) {
			t.Errorf("ClassifyBoardMessage(%q) = true, want false (no board message notifies a human)", k)
		}
	}
}

// TestEpisodeKeyDeterministicAndDistinguishing: the same parts always
// produce the same key (so a repeat poll dedupes), and different parts
// produce different keys (so a genuinely new condition is not swallowed).
func TestEpisodeKeyDeterministicAndDistinguishing(t *testing.T) {
	a := EpisodeKey(KindKilled, "Commandem", "run-1")
	b := EpisodeKey(KindKilled, "Commandem", "run-1")
	if a != b {
		t.Fatalf("EpisodeKey not deterministic: %s != %s", a, b)
	}
	c := EpisodeKey(KindKilled, "Commandem", "run-2")
	if a == c {
		t.Fatal("EpisodeKey collided across distinct refs")
	}
	// A field-boundary shift ("ab"+"c" vs "a"+"bc") must not collide --
	// pins the NUL-separator framing, not naive concatenation.
	d := EpisodeKey("ab", "c")
	e := EpisodeKey("a", "bc")
	if d == e {
		t.Fatal("EpisodeKey collided across a field-boundary shift (unframed concatenation)")
	}
}

// TestAllKindsCoversDefaultOnTable: AllKinds must enumerate exactly the
// kinds defaultOn knows about -- the listing and the classification can
// never silently drift apart.
func TestAllKindsCoversDefaultOnTable(t *testing.T) {
	all := AllKinds()
	if len(all) != len(defaultOn) {
		t.Fatalf("AllKinds() has %d entries, defaultOn has %d", len(all), len(defaultOn))
	}
	seen := map[string]bool{}
	for _, k := range all {
		if seen[k] {
			t.Fatalf("AllKinds() duplicate entry %q", k)
		}
		seen[k] = true
		if _, known := defaultOn[k]; !known {
			t.Fatalf("AllKinds() lists %q, not present in defaultOn", k)
		}
	}
}
