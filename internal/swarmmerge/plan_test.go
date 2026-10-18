package swarmmerge

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
)

func fixture() (*swarm.Swarm, []BranchFact) {
	w := swarm.Worker{ID: "w1", Project: "P", State: swarm.WorkerLaunched, RunID: "run1", Branch: "agent/one", Verify: "go test ./local", Outcome: &swarm.Outcome{Phase: "done", Reason: "verified", Graded: "pass"}}
	return &swarm.Swarm{SchemaVersion: swarm.CurrentSchemaVersion, ID: "s", Workers: []swarm.Worker{w}}, []BranchFact{{Project: "P", WorkerID: "w1", Branch: w.Branch, Head: strings.Repeat("a", 40), Gate: w.Verify, GateRunnable: true, DiffKnown: true, DiffLines: 3}}
}

func containsReason(p Plan, code string) bool {
	for _, row := range p.Excluded {
		for _, reason := range row.Reasons {
			if reason == code {
				return true
			}
		}
	}
	return false
}

func TestBuildPlanRefusesUnsupportedEvidence(t *testing.T) {
	cases := []struct {
		name, reason string
		change       func(*swarm.Swarm, *[]BranchFact)
	}{
		{"budget_done", "completion_not_accepted", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Outcome.Reason = "budget_reached" }},
		{"missing_reason", "completion_not_accepted", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Outcome.Reason = "" }},
		{"no_outcome", "completion_not_accepted", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Outcome = nil }},
		{"failed_grade", "completion_not_accepted", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Outcome.Graded = "fail" }},
		{"vacuous", "completion_not_accepted", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Outcome.VacuousVerify = true }},
		{"removed", "completion_not_accepted", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].State = swarm.WorkerRemoved }},
		{"pending", "completion_not_accepted", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].State = swarm.WorkerPending }},
		{"running", "completion_not_accepted", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Outcome.Phase = "running" }},
		{"unknown_grade", "unsupported_grade", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Outcome.Graded = "excellent" }},
		{"space_grade_not_ungraded", "unsupported_grade", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Outcome.Graded = " " }},
		{"missing_project", "missing_identity", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Project = "" }},
		{"missing_worker", "missing_identity", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].ID = "" }},
		{"missing_branch", "missing_branch", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Branch = "" }},
		{"missing_fact", "missing_branch_fact", func(_ *swarm.Swarm, f *[]BranchFact) { *f = nil }},
		{"other_worker_fact", "missing_branch_fact", func(_ *swarm.Swarm, f *[]BranchFact) { (*f)[0].WorkerID = "other" }},
		{"other_project_fact", "missing_branch_fact", func(_ *swarm.Swarm, f *[]BranchFact) { (*f)[0].Project = "other" }},
		{"duplicate_fact", "ambiguous_branch_fact", func(_ *swarm.Swarm, f *[]BranchFact) { *f = append(*f, (*f)[0]) }},
		{"branch_mismatch", "branch_fact_mismatch", func(_ *swarm.Swarm, f *[]BranchFact) { (*f)[0].Branch = "agent/other" }},
		{"missing_head", "invalid_head", func(_ *swarm.Swarm, f *[]BranchFact) { (*f)[0].Head = "" }},
		{"short_head", "invalid_head", func(_ *swarm.Swarm, f *[]BranchFact) { (*f)[0].Head = "abcdef1" }},
		{"nonhex_head", "invalid_head", func(_ *swarm.Swarm, f *[]BranchFact) { (*f)[0].Head = strings.Repeat("z", 40) }},
		{"head_suffix", "invalid_head", func(_ *swarm.Swarm, f *[]BranchFact) { (*f)[0].Head = strings.Repeat("a", 40) + "\n" }},
		{"missing_verify", "missing_gate", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Verify = "" }},
		{"whitespace_verify", "missing_gate", func(s *swarm.Swarm, _ *[]BranchFact) { s.Workers[0].Verify = " " }},
		{"gate_mismatch", "gate_not_observed_runnable", func(_ *swarm.Swarm, f *[]BranchFact) { (*f)[0].Gate = "true" }},
		{"gate_not_runnable", "gate_not_observed_runnable", func(_ *swarm.Swarm, f *[]BranchFact) { (*f)[0].GateRunnable = false }},
		{"diff_unknown", "missing_diff", func(_ *swarm.Swarm, f *[]BranchFact) { (*f)[0].DiffKnown = false }},
		{"diff_negative", "invalid_diff", func(_ *swarm.Swarm, f *[]BranchFact) { (*f)[0].DiffLines = -1 }},
		{"future_schema", "unsupported_schema", func(s *swarm.Swarm, _ *[]BranchFact) { s.SchemaVersion = swarm.CurrentSchemaVersion + 1 }},
		{"negative_schema", "unsupported_schema", func(s *swarm.Swarm, _ *[]BranchFact) { s.SchemaVersion = -1 }},
		{"legacy_missing_fact", "missing_branch_fact", func(s *swarm.Swarm, f *[]BranchFact) { s.SchemaVersion = 0; *f = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, f := fixture()
			tc.change(s, &f)
			p := BuildPlan(s, nil, nil, f)
			if len(p.Eligible) != 0 || len(p.Excluded) != 1 || !containsReason(p, tc.reason) {
				t.Fatalf("wanted no eligible and reason %s; got %+v", tc.reason, p)
			}
			if tc.reason == "unsupported_schema" && !reflect.DeepEqual(p.Findings, []string{"unsupported_schema"}) {
				t.Fatalf("missing schema finding: %+v", p)
			}
		})
	}
}

func TestBuildPlanHealthyEvidence(t *testing.T) {
	for _, name := range []string{"current", "legacy_zero", "ungraded", "sha256", "zero_diff", "project_verify", "until"} {
		t.Run(name, func(t *testing.T) {
			s, f := fixture()
			switch name {
			case "legacy_zero":
				s.SchemaVersion = 0
			case "ungraded":
				s.Workers[0].Outcome.Graded = ""
			case "sha256":
				f[0].Head = strings.Repeat("B", 64)
			case "zero_diff":
				f[0].DiffLines = 0
			case "project_verify":
				s.Verify = s.Workers[0].Verify
				s.Workers[0].Verify = ""
			case "until":
				s.Workers[0].Outcome.Reason = "until"
			}
			p := BuildPlan(s, nil, nil, f)
			if len(p.Eligible) != 1 || len(p.Excluded) != 0 || len(p.Findings) != 0 {
				t.Fatalf("healthy evidence refused: %+v", p)
			}
			want := Candidate{Project: "P", WorkerID: "w1", Branch: "agent/one", Head: f[0].Head, Gate: f[0].Gate, Grade: s.Workers[0].Outcome.Graded, DiffLines: f[0].DiffLines}
			if !reflect.DeepEqual(p.Eligible[0], want) {
				t.Fatalf("candidate mismatch: %+v want %+v", p.Eligible[0], want)
			}
		})
	}
}

func TestBuildPlanDuplicateBranchRefusesBoth(t *testing.T) {
	for _, name := range []string{"same_head", "different_heads", "one_failed", "duplicate_worker"} {
		t.Run(name, func(t *testing.T) {
			s, f := fixture()
			w := s.Workers[0]
			o := *w.Outcome
			w.Outcome = &o
			w.ID = "w2"
			w.RunID = "run2"
			s.Workers = append(s.Workers, w)
			b := f[0]
			b.WorkerID = "w2"
			f = append(f, b)
			reason := "duplicate_branch"
			switch name {
			case "different_heads":
				f[1].Head = strings.Repeat("b", 40)
			case "one_failed":
				s.Workers[1].Outcome.Reason = "budget"
			case "duplicate_worker":
				s.Workers[1].ID = "w1"
				s.Workers[1].Branch = "agent/two"
				f[1].WorkerID = "w1"
				f[1].Branch = "agent/two"
				reason = "duplicate_worker"
			}
			p := BuildPlan(s, nil, nil, f)
			if len(p.Eligible) != 0 || len(p.Excluded) != 2 {
				t.Fatalf("ambiguous candidates admitted: %+v", p)
			}
			for _, x := range p.Excluded {
				found := false
				for _, r := range x.Reasons {
					found = found || r == reason
				}
				if !found {
					t.Fatalf("missing %s: %+v", reason, p)
				}
			}
		})
	}
}

func TestBuildPlanSameBranchDifferentProjectsHealthy(t *testing.T) {
	s, f := fixture()
	w := s.Workers[0]
	w.Project = "Q"
	w.ID = "w2"
	s.Workers = append(s.Workers, w)
	b := f[0]
	b.Project = "Q"
	b.WorkerID = "w2"
	f = append(f, b)
	p := BuildPlan(s, nil, nil, f)
	if len(p.Eligible) != 2 || len(p.Excluded) != 0 {
		t.Fatalf("cross-project names wrongly conflated: %+v", p)
	}
}

func TestBuildPlanOrderingAndPermutations(t *testing.T) {
	s, f := fixture()
	s.Workers = nil
	f = nil
	for _, x := range []struct {
		id, project, grade string
		lines              int64
	}{{"w9", "Z", "", 0}, {"w3", "P", "pass", 4}, {"w2", "P", "pass", 4}, {"w1", "Q", "pass", 2}, {"w0", "P", "", 1}} {
		single, b := fixture()
		w := single.Workers[0]
		w.ID = x.id
		w.Project = x.project
		w.Branch = "agent/" + x.id
		w.Outcome.Graded = x.grade
		s.Workers = append(s.Workers, w)
		a := b[0]
		a.WorkerID = x.id
		a.Project = x.project
		a.Branch = w.Branch
		a.DiffLines = x.lines
		f = append(f, a)
	}
	want := []string{"Q/w1", "P/w2", "P/w3", "Z/w9", "P/w0"}
	initial := BuildPlan(s, nil, nil, f)
	ids := func(p Plan) []string {
		v := []string{}
		for _, c := range p.Eligible {
			v = append(v, c.Project+"/"+c.WorkerID)
		}
		return v
	}
	if !reflect.DeepEqual(ids(initial), want) {
		t.Fatalf("wrong grade/diff/project/worker order: %v want %v", ids(initial), want)
	}
	for i := 0; i < len(s.Workers); i++ {
		s.Workers = append(s.Workers[1:], s.Workers[0])
		for j := 0; j < len(f); j++ {
			f = append(f[1:], f[0])
			if got := BuildPlan(s, nil, nil, f); !reflect.DeepEqual(got, initial) {
				t.Fatalf("permutation changed plan: %+v vs %+v", got, initial)
			}
		}
	}
}

func TestBuildPlanReportJoinAndDeepConservation(t *testing.T) {
	s, f := fixture()
	s.Workers[0].Outcome = nil
	s.Workers[0].Branch = ""
	s.Workers[0].Verify = ""
	s.Template = &swarm.TemplateRef{Name: "t", Version: 1, Revision: "r"}
	s.AuthorizedCaps = &swarm.Caps{MaxTurns: 2}
	s.Events = []swarm.Event{{Detail: "unchanged"}}
	runs := []agents.AgentRun{{RunID: "run1", Phase: agents.Done, Reason: "verified", VerifyCmd: f[0].Gate, WorktreeBranch: f[0].Branch}}
	receipts := []agents.Receipt{{RunID: "run1", Reason: "verified", Graded: "pass", FinishedAt: time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)}}
	type input struct {
		S *swarm.Swarm
		R []agents.AgentRun
		C []agents.Receipt
		F []BranchFact
	}
	before, _ := json.Marshal(input{s, runs, receipts, f})
	p := BuildPlan(s, runs, receipts, f)
	after, _ := json.Marshal(input{s, runs, receipts, f})
	if string(before) != string(after) {
		t.Fatal("planner mutated nested input")
	}
	if len(p.Eligible) != 1 || p.Eligible[0].Grade != "pass" || p.Eligible[0].Branch != f[0].Branch {
		t.Fatalf("real report join not delivered: %+v", p)
	}
	p.Eligible[0].Gate = "changed"
	p.Findings = append(p.Findings, "changed")
	again, _ := json.Marshal(input{s, runs, receipts, f})
	if string(before) != string(again) {
		t.Fatal("output aliases input")
	}
	// A newer failed receipt wins through the existing report, irrespective of order.
	newer := receipts[0]
	newer.Graded = "fail"
	newer.FinishedAt = newer.FinishedAt.Add(time.Second)
	receipts = append(receipts, newer)
	a := BuildPlan(s, runs, receipts, f)
	receipts[0], receipts[1] = receipts[1], receipts[0]
	b := BuildPlan(s, runs, receipts, f)
	if len(a.Eligible) != 0 || !containsReason(a, "completion_not_accepted") || !reflect.DeepEqual(a, b) {
		t.Fatalf("receipt join/order lost: %+v %+v", a, b)
	}
}

func TestBuildPlanExcludedPermutations(t *testing.T) {
	s, f := fixture()
	w := s.Workers[0]
	o := *w.Outcome
	w.Outcome = &o
	w.ID = "w0"
	w.Project = "A"
	w.Branch = "agent/missing"
	w.Outcome.Reason = "budget"
	s.Workers = append(s.Workers, w)
	s.Workers[0].Outcome.Graded = "unknown"
	p := BuildPlan(s, nil, nil, f)
	s.Workers[0], s.Workers[1] = s.Workers[1], s.Workers[0]
	if got := BuildPlan(s, nil, nil, f); !reflect.DeepEqual(p, got) {
		t.Fatalf("excluded order changed: %+v %+v", p, got)
	}
}

func TestBuildPlanNilAndEmpty(t *testing.T) {
	p := BuildPlan(nil, nil, nil, nil)
	if !reflect.DeepEqual(p, Plan{Eligible: []Candidate{}, Excluded: []Exclusion{}, Findings: []string{"missing_swarm"}}) {
		t.Fatalf("nil result: %+v", p)
	}
	p = BuildPlan(&swarm.Swarm{}, nil, nil, nil)
	if !reflect.DeepEqual(p, Plan{Eligible: []Candidate{}, Excluded: []Exclusion{}, Findings: []string{}}) {
		t.Fatalf("empty legacy result: %+v", p)
	}
}

func TestBuildPlanProjectTieAndRunPermutation(t *testing.T) {
	s, _ := fixture()
	s.Workers = nil
	facts := []BranchFact{}
	runs := []agents.AgentRun{}
	receipts := []agents.Receipt{}
	for _, project := range []string{"Z", "A", "M"} {
		single, f := fixture()
		w := single.Workers[0]
		w.Project = project
		w.ID = "w-" + project
		w.RunID = "run-" + project
		w.Outcome = nil
		s.Workers = append(s.Workers, w)
		f[0].Project = project
		f[0].WorkerID = w.ID
		facts = append(facts, f[0])
		runs = append(runs, agents.AgentRun{RunID: w.RunID, Phase: agents.Done, Reason: "verified"})
		receipts = append(receipts, agents.Receipt{RunID: w.RunID, Reason: "verified", Graded: "pass"})
	}
	want := BuildPlan(s, runs, receipts, facts)
	if len(want.Eligible) != 3 || want.Eligible[0].Project != "A" || want.Eligible[1].Project != "M" || want.Eligible[2].Project != "Z" {
		t.Fatalf("project tie order: %+v", want)
	}
	for i := 0; i < 3; i++ {
		s.Workers = append(s.Workers[1:], s.Workers[0])
		facts = append(facts[1:], facts[0])
		for j := 0; j < 3; j++ {
			runs = append(runs[1:], runs[0])
			for k := 0; k < 3; k++ {
				receipts = append(receipts[1:], receipts[0])
				if got := BuildPlan(s, runs, receipts, facts); !reflect.DeepEqual(want, got) {
					t.Fatalf("joined evidence permutation: %+v want %+v", got, want)
				}
			}
		}
	}
}

func TestBuildPlanSnapshotDeepConservationAndNoEffectfulGate(t *testing.T) {
	s, f := fixture()
	s.Template = &swarm.TemplateRef{Name: "template", Version: 2, Revision: "r"}
	s.AuthorizedCaps = &swarm.Caps{MaxTurns: 4}
	s.Events = []swarm.Event{{Detail: "original"}}
	s.Workers[0].Verify = "this is observed command text; never run it"
	f[0].Gate = s.Workers[0].Verify
	before, _ := json.Marshal(s)
	originalOutcome := s.Workers[0].Outcome
	originalWorkers := s.Workers[0]
	p := BuildPlan(s, nil, nil, f)
	after, _ := json.Marshal(s)
	if string(before) != string(after) || originalOutcome != s.Workers[0].Outcome || !reflect.DeepEqual(originalWorkers, s.Workers[0]) {
		t.Fatal("persisted evidence changed")
	}
	if len(p.Eligible) != 1 || p.Eligible[0].Gate != f[0].Gate {
		t.Fatalf("explicit runnable observation was parsed/executed: %+v", p)
	}
	p.Eligible[0].Project = "mutated"
	p.Eligible[0].Head = "mutated"
	again, _ := json.Marshal(s)
	if string(before) != string(again) {
		t.Fatal("output aliases nested evidence")
	}
	raw, err := json.Marshal(BuildPlan(&swarm.Swarm{}, nil, nil, nil))
	if err != nil || string(raw) != "{\"eligible\":[],\"excluded\":[],\"findings\":[]}" {
		t.Fatalf("stable named JSON arrays: %s %v", raw, err)
	}
}

func TestBuildPlanProjectCheckFallback(t *testing.T) {
	for _, name := range []string{"observed_fallback", "nonrunnable_fallback", "unknown_fallback", "whitespace_fallback", "explicit_precedes", "explicit_mismatch_no_fallback", "explicit_nonrunnable_no_fallback"} {
		t.Run(name, func(t *testing.T) {
			s, f := fixture()
			f[0].ProjectCheck = "go test ./project"
			f[0].ProjectCheckRunnable = true
			expectedGate := f[0].Gate
			reason := ""
			switch name {
			case "observed_fallback", "nonrunnable_fallback", "unknown_fallback", "whitespace_fallback":
				s.Workers[0].Verify = ""
				s.Workers[0].Outcome.Reason = "sentinel"
				f[0].Gate = ""
				f[0].GateRunnable = false
				expectedGate = f[0].ProjectCheck
				switch name {
				case "nonrunnable_fallback":
					f[0].ProjectCheckRunnable = false
					reason = "gate_not_observed_runnable"
				case "unknown_fallback":
					f[0].ProjectCheck = ""
					reason = "missing_gate"
				case "whitespace_fallback":
					f[0].ProjectCheck = " "
					reason = "missing_gate"
				}
			case "explicit_precedes":
				f[0].ProjectCheckRunnable = false
			case "explicit_mismatch_no_fallback":
				f[0].Gate = "wrong"
				reason = "gate_not_observed_runnable"
			case "explicit_nonrunnable_no_fallback":
				f[0].GateRunnable = false
				reason = "gate_not_observed_runnable"
			}
			p := BuildPlan(s, nil, nil, f)
			if reason != "" {
				if len(p.Eligible) != 0 || !containsReason(p, reason) {
					t.Fatalf("wanted refusal %s: %+v", reason, p)
				}
				return
			}
			if len(p.Eligible) != 1 || p.Eligible[0].Gate != expectedGate {
				t.Fatalf("wanted selected gate %q: %+v", expectedGate, p)
			}
		})
	}
}

func TestBuildPlanAmbiguousRunPermutation(t *testing.T) {
	s, f := fixture()
	a := agents.AgentRun{RunID: "run1", Phase: agents.Done, Reason: "verified"}
	b := a
	b.Phase = agents.Running
	first := BuildPlan(s, []agents.AgentRun{a, b}, nil, f)
	second := BuildPlan(s, []agents.AgentRun{b, a}, nil, f)
	if len(first.Eligible) != 0 || len(second.Eligible) != 0 || !containsReason(first, "ambiguous_run") || !reflect.DeepEqual(first, second) {
		t.Fatalf("ambiguous run order must refuse identically; first=%+v second=%+v", first, second)
	}
}

func TestBuildPlanAmbiguousLatestReceiptPermutation(t *testing.T) {
	for _, name := range []string{"same_time", "zero_time"} {
		t.Run(name, func(t *testing.T) {
			s, f := fixture()
			s.Workers[0].Outcome = nil
			runs := []agents.AgentRun{{RunID: "run1", Phase: agents.Done, Reason: "verified"}}
			a := agents.Receipt{RunID: "run1", Reason: "verified", Graded: "pass"}
			if name == "same_time" {
				a.FinishedAt = time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)
			}
			b := a
			b.Graded = "fail"
			first := BuildPlan(s, runs, []agents.Receipt{a, b}, f)
			second := BuildPlan(s, runs, []agents.Receipt{b, a}, f)
			if len(first.Eligible) != 0 || len(second.Eligible) != 0 || !containsReason(first, "ambiguous_receipt") || !reflect.DeepEqual(first, second) {
				t.Fatalf("equal-latest receipt order must refuse identically; first=%+v second=%+v", first, second)
			}
		})
	}
}

func TestBuildPlanDistinctAndUniqueLatestOpposites(t *testing.T) {
	s, f := fixture()
	s.Workers[0].Outcome = nil
	a := agents.AgentRun{RunID: "run1", Phase: agents.Done, Reason: "verified"}
	unrelated := agents.AgentRun{RunID: "other", Phase: agents.Running}
	old := agents.Receipt{RunID: "run1", Reason: "verified", Graded: "fail", FinishedAt: time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)}
	latest := old
	latest.Graded = "pass"
	latest.FinishedAt = latest.FinishedAt.Add(time.Second)
	first := BuildPlan(s, []agents.AgentRun{unrelated, a, unrelated}, []agents.Receipt{old, latest, old}, f)
	second := BuildPlan(s, []agents.AgentRun{a, unrelated, unrelated}, []agents.Receipt{latest, old, old}, f)
	if len(first.Eligible) != 1 || !reflect.DeepEqual(first, second) {
		t.Fatalf("unrelated duplicates/older ties displaced unique latest: first=%+v second=%+v", first, second)
	}
}

func TestBuildPlanDuplicateWorkerAcrossProjects(t *testing.T) {
	s, f := fixture()
	w := s.Workers[0]
	w.Project = "Q"
	s.Workers = append(s.Workers, w)
	b := f[0]
	b.Project = "Q"
	f = append(f, b)
	p := BuildPlan(s, nil, nil, f)
	if len(p.Eligible) != 0 || len(p.Excluded) != 2 {
		t.Fatalf("same swarm worker ID across projects admitted: %+v", p)
	}
	for _, row := range p.Excluded {
		found := false
		for _, reason := range row.Reasons {
			found = found || reason == "duplicate_worker"
		}
		if !found {
			t.Fatalf("global ID collision not named: %+v", p)
		}
	}
}
