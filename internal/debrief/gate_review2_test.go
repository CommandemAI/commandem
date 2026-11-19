package debrief

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/registry"
)

func passedGate(claims ...gatecontract.ClaimResult) *gatecontract.GateResult {
	return &gatecontract.GateResult{ContractID: "g", Status: gatecontract.ResultPassed, Claims: claims}
}

func TestSecondReviewGateHonesty(t *testing.T) {
	okClaim := gatecontract.ClaimResult{ClaimID: "c", Status: gatecontract.ResultPassed}
	badClaim := gatecontract.ClaimResult{ClaimID: "c", Status: gatecontract.ResultRejected}
	cases := []struct {
		name  string
		mut   func(*agents.Receipt)
		state string
	}{
		{"passed status, no claims", func(r *agents.Receipt) { r.Gate = passedGate() }, "unknown"},
		{"passed status, a non-passed claim", func(r *agents.Receipt) { r.Gate = passedGate(okClaim, badClaim) }, "unknown"},
		{"passed gate but reason blocked", func(r *agents.Receipt) { r.Gate = passedGate(okClaim); r.Reason = "blocked" }, "unknown"},
		{"passed gate but awaiting-approval", func(r *agents.Receipt) { r.Gate = passedGate(okClaim); r.Reason = "awaiting-approval" }, "unknown"},
		{"passed gate, all claims passed", func(r *agents.Receipt) { r.Gate = passedGate(okClaim) }, "passed"},
		{"grade pass is never passed", func(r *agents.Receipt) { r.Reason = "error"; r.Graded = "pass" }, "unknown"},
		{"grade passed (spelling) is never passed", func(r *agents.Receipt) { r.Reason = "error"; r.Graded = "passed" }, "unknown"},
		{"sentinel with grade pass is not passed", func(r *agents.Receipt) { r.Reason = "sentinel"; r.Graded = "pass" }, "unknown"},
		{"verified + Graded failed (spelling)", func(r *agents.Receipt) { r.Reason = "verified"; r.Graded = "failed" }, "failed"},
		{"verified + Graded FAIL (case)", func(r *agents.Receipt) { r.Reason = "verified"; r.Graded = " FAIL " }, "failed"},
	}
	for _, tc := range cases {
		rc := baseReceipt()
		tc.mut(rc)
		d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc})
		if d.Gate.State != tc.state {
			t.Errorf("%s: %s/%s (%s), want %s", tc.name, d.Gate.State, d.Gate.Source, d.Gate.Evidence, tc.state)
		}
	}
}

func TestBackedByGateNeedsKnownDiff(t *testing.T) {
	mk := func(files []FileStat, merged bool) Debrief {
		in := missionInputs(gatecontract.ResultPassed, true)
		in.Receipt.Gate = passedGate(gatecontract.ClaimResult{ClaimID: "c", Status: gatecontract.ResultPassed})
		in.Receipt.DiffStat = " 1 file changed, 1 insertion(+)"
		in.Git = fakeGit{exists: true, merged: merged, files: files,
			toml: map[string]string{"agent/x": tomlAfter, "basesha": tomlBefore}}
		return Build(in)
	}
	// Known diff, no rule files: yes.
	if d := mk([]FileStat{{"main.go", 1, 0}}, false); d.Mission.BackedByGate != "yes" {
		t.Fatalf("known clean diff: %+v", d.Mission)
	}
	// The branch edited commandem.toml: no, and the note says why.
	d := mk([]FileStat{{"commandem.toml", 1, 1}}, false)
	if d.Mission.BackedByGate != "no" || !containsAll(d.Mission.Note, "manifest", "policy") {
		t.Fatalf("manifest edit: %+v", d.Mission)
	}
	// Unknown diff with a passed gate: unknown, never yes. (A merged branch
	// makes the paths unrecoverable, so the status change is also not
	// detectable; force the detector to see a change via the fake.)
	in := missionInputs(gatecontract.ResultPassed, true)
	in.Receipt.Gate = passedGate(gatecontract.ClaimResult{ClaimID: "c", Status: gatecontract.ResultPassed})
	in.Git = unknownDiffGit{fakeGit{exists: true, toml: map[string]string{"agent/x": tomlAfter, "basesha": tomlBefore}}}
	if d := Build(in); d.Changes.State != "unknown" || d.Mission.ChangedDuringRun != "yes" || d.Mission.BackedByGate != "unknown" {
		t.Fatalf("unknown diff: changes=%s mission=%+v", d.Changes.State, d.Mission)
	}
}

// unknownDiffGit reads manifests fine but cannot produce a numstat.
type unknownDiffGit struct{ fakeGit }

func (unknownDiffGit) Numstat(string, string) ([]FileStat, error) { return nil, errTest }

var errTest = errString("numstat unavailable")

type errString string

func (e errString) Error() string { return string(e) }

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !contains(s, p) {
			return false
		}
	}
	return true
}
func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestArchiveOnlyRunCannotBeRetried(t *testing.T) {
	run := baseRun()
	run.Phase = agents.Failed
	d := Build(Inputs{Now: now, Run: run, Receipt: baseReceipt(), RunFromArchive: true})
	if n := findNext(d, "retry"); n.Available || n.UnavailableReason == "" {
		t.Fatalf("%+v", n)
	}
	d = Build(Inputs{Now: now, Run: run, Receipt: baseReceipt(), ArchiveErr: errTest})
	if d.Evidence.State != "incomplete" {
		t.Fatalf("archive read error must be surfaced: %+v", d.Evidence)
	}
}

var _ = registry.Mission{}
