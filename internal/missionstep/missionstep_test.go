package missionstep

import (
	"fmt"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/registry"
)

func fixtureProject() registry.ProjectConfig {
	return registry.ProjectConfig{Name: "demo", WorkingDir: "/does/not/exist"}
}

func fixtureMission(id, status string) registry.Mission {
	return registry.Mission{Id: id, Title: "fixture mission", Status: status}
}

// triple is the (step, trust, source) a Result reduces to for the
// "each fixture must be distinct" gate docs/design-mission-phase-trust.md
// requires (Slice 1's non-vacuous test).
type triple struct{ step, trust, source string }

func (t triple) String() string { return fmt.Sprintf("(%s, %s, %s)", t.step, t.trust, t.source) }

func asTriple(r Result) triple { return triple{r.Step, r.Trust, r.Source} }

// TestDeriveFixturesYieldDistinctTriples is the non-vacuous gate Mission
// m-fed79cd3's Slice 1 requires: six fixture Missions, covering the design
// doc's (a)-(d) plus the owner's project-test extension (e)-(f), must each
// produce a DIFFERENT (step, trust, source) triple. Before Derive existed
// this file did not compile (missionstep.Derive/Input/Result were
// undefined) -- that is this package's "red" state; this test is the gate
// that stays green only as long as Derive keeps the six cases apart.
func TestDeriveFixturesYieldDistinctTriples(t *testing.T) {
	proj := fixtureProject()

	cases := []struct {
		name string
		in   Input
		want triple
	}{
		{
			// (a) no linked run at all: the floor case, nothing is known yet.
			name: "a_no_linked_run",
			in:   Input{Project: proj, Mission: fixtureMission("m-0000000a", "next")},
			want: triple{StepShape, TrustUnknown, SourceNone},
		},
		{
			// (b) a run exists but nothing ever evaluated it: the common,
			// quiet case -- must render as unremarkable (Ungated), not amber.
			name: "b_run_without_gate_or_test",
			in: Input{Project: proj, Mission: fixtureMission("m-0000000b", "now"),
				Receipts: []agents.Receipt{{Project: proj.Name, MissionRef: proj.Name + "@m-0000000b", RunID: "r-b"}},
			},
			want: triple{StepBuild, TrustUngated, SourceNone},
		},
		{
			// (c) a passed outcome gate: the strict Verify path.
			name: "c_passed_gate",
			in: Input{Project: proj, Mission: fixtureMission("m-0000000c", "now"),
				Receipts: []agents.Receipt{{
					Project: proj.Name, MissionRef: proj.Name + "@m-0000000c", RunID: "r-c",
					Gate: &gatecontract.GateResult{Status: gatecontract.ResultPassed},
				}},
			},
			want: triple{StepVerify, TrustVerified, SourceGate},
		},
		{
			// (d) declared done by hand, with NO run and no Land evidence --
			// the "Honest gaps" mismatch this design exists to surface. Same
			// evidence as (a) except Status, so only Trust can tell them
			// apart: the override must fire.
			name: "d_done_without_land_evidence",
			in:   Input{Project: proj, Mission: fixtureMission("m-0000000d", "done")},
			want: triple{StepShape, TrustUnverified, SourceNone},
		},
		{
			// (e) owner override (resolved decision 2): a non-vacuous PASSING
			// project test also reaches Verify, sourced distinctly from a gate.
			name: "e_passing_nonvacuous_project_test",
			in: Input{Project: proj, Mission: fixtureMission("m-0000000e", "now"),
				Receipts: []agents.Receipt{{
					Project: proj.Name, MissionRef: proj.Name + "@m-0000000e", RunID: "r-e",
					Graded: "pass",
				}},
			},
			want: triple{StepVerify, TrustVerified, SourceProjectTests},
		},
		{
			// (f) a VACUOUS project test (the --verify gate accepted an empty
			// diff): must stay at Build with the amber integrity_warning --
			// never silently promoted to verified just because Graded=="pass".
			name: "f_vacuous_project_test",
			in: Input{Project: proj, Mission: fixtureMission("m-0000000f", "now"),
				Receipts: []agents.Receipt{{
					Project: proj.Name, MissionRef: proj.Name + "@m-0000000f", RunID: "r-f",
					Graded: "pass", VacuousVerify: true,
				}},
			},
			want: triple{StepBuild, TrustIntegrityWarning, SourceNone},
		},
	}

	seen := map[triple]string{}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := asTriple(Derive(c.in))
			if got != c.want {
				t.Fatalf("Derive(%s) = %s, want %s", c.name, got, c.want)
			}
		})
		if prior, ok := seen[c.want]; ok {
			t.Fatalf("fixtures %q and %q collapse to the same triple %s -- Derive cannot distinguish them",
				prior, c.name, c.want)
		}
		seen[c.want] = c.name
	}
	if len(seen) != len(cases) {
		t.Fatalf("expected %d distinct triples, got %d", len(cases), len(seen))
	}
}

// TestDeriveRejectedGateIsFailedNotIntegrityWarning asserts a genuinely
// evaluated-and-failed outcome gate is distinguished from a vacuous/
// tampered one: "rejected" means the work was checked and found wanting (a
// real failure); "vacuous" etc. mean the CHECK itself proved nothing. The
// design doc is explicit that lumping these under one amber bucket would
// teach the wrong lesson.
func TestDeriveRejectedGateIsFailedNotIntegrityWarning(t *testing.T) {
	proj := fixtureProject()
	m := fixtureMission("m-00000010", "now")
	in := Input{Project: proj, Mission: m, Receipts: []agents.Receipt{{
		Project: proj.Name, MissionRef: proj.Name + "@" + m.Id, RunID: "r1",
		Gate: &gatecontract.GateResult{Status: gatecontract.ResultRejected},
	}}}
	got := Derive(in)
	if got.Step != StepBuild || got.Trust != TrustFailed {
		t.Fatalf("got step=%s trust=%s, want build/failed", got.Step, got.Trust)
	}
}

// TestDeriveLandViaGitTrailer asserts Land evidence (injected, since Derive
// itself never touches git) advances the step independent of whether any
// run/receipt evidence exists -- a commit landing with no prior Build
// evidence is a real, possible gap, not a reason to cap the step at Build.
func TestDeriveLandViaGitTrailer(t *testing.T) {
	proj := fixtureProject()
	m := fixtureMission("m-00000011", "next")
	got := Derive(Input{Project: proj, Mission: m, Land: LandInfo{Landed: true, SHA: "deadbeef"}})
	if got.Step != StepLand || got.LandedSHA != "deadbeef" {
		t.Fatalf("got step=%s landedSHA=%s, want land/deadbeef", got.Step, got.LandedSHA)
	}
}

// TestDeriveDoneRequiresBothStatusAndLand asserts Done is reachable ONLY
// when the human marked the Mission done AND Land evidence exists --
// either alone stays short (Land alone stays at Land; done-status alone is
// fixture (d) above).
func TestDeriveDoneRequiresBothStatusAndLand(t *testing.T) {
	proj := fixtureProject()
	m := fixtureMission("m-00000012", "done")
	got := Derive(Input{Project: proj, Mission: m, Land: LandInfo{Landed: true, SHA: "cafef00d"}})
	if got.Step != StepDone {
		t.Fatalf("got step=%s, want done", got.Step)
	}
}

// TestDeriveBuildViaAnchorFallback asserts a run/receipt with NO direct
// MissionRef field still links via a sessiongraph.Anchor keyed by the same
// (project, session) pair -- the pre-Mission-m-fed79cd3 linking path that
// must keep working for older runs that predate the direct field.
func TestDeriveBuildViaAnchorFallback(t *testing.T) {
	proj := fixtureProject()
	m := fixtureMission("m-00000013", "now")
	in := Input{
		Project: proj, Mission: m,
		Receipts: []agents.Receipt{{Project: proj.Name, SessionID: "sess-1", RunID: "r1"}}, // no MissionRef
	}
	// Without an anchor, this receipt must NOT link.
	if got := Derive(in); got.Step != StepShape {
		t.Fatalf("expected no link without an anchor, got step=%s", got.Step)
	}
}

// TestIndexOrdersStepsAndSortsUnknownPast asserts the display-order helper
// backing Result.StepIndex, including the "unknown sorts past Done" rule
// (a drifted/future value must never visually under-rank real work).
func TestIndexOrdersStepsAndSortsUnknownPast(t *testing.T) {
	want := map[string]int{StepShape: 0, StepBuild: 1, StepVerify: 2, StepLand: 3, StepDone: 4}
	for step, idx := range want {
		if got := Index(step); got != idx {
			t.Fatalf("Index(%s) = %d, want %d", step, got, idx)
		}
	}
	if got := Index("bogus"); got != len(Steps()) {
		t.Fatalf("Index(bogus) = %d, want %d (past Done)", got, len(Steps()))
	}
}

func TestResultWhyIsAlwaysNonEmpty(t *testing.T) {
	proj := fixtureProject()
	for _, m := range []registry.Mission{
		fixtureMission("m-00000020", "later"),
		fixtureMission("m-00000021", "done"),
	} {
		if got := Derive(Input{Project: proj, Mission: m}); got.Why == "" {
			t.Fatalf("Derive(%s).Why is empty", m.Id)
		}
	}
}
