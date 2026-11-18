package experiment

// Reads manifest metadata only: no statistical ingestion, study data or providers.

import (
	"encoding/json"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLifecycleDocumentationBackfill(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	requirePrivateManifest(t, filepath.Join(root, "commandem.toml"))
	rows, err := ReadLifecycle(filepath.Join(root, "commandem.toml"), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]LifecycleRow, len(rows))
	for _, row := range rows {
		if _, exists := byName[row.Name]; exists {
			t.Fatalf("duplicate canonical declaration %q", row.Name)
		}
		byName[row.Name] = row
	}
	want := []struct {
		name, status, mission string
		statistical           bool
	}{
		{"frontend-design-843", "done", "m-6a4907b3", false},
		{"benchmark-v2-section1-160", "done", "m-f3c6fdad", false},
		{"committee-audit-validation-20261015", "done", "m-58d35481", false},
		{"agent-builder-m4-live-sample", "done", "m-ad137ec2", false},
		{"impossiblebench-lcb-full-set-request-20261015", "parked", "m-5afd29d2", false},
		{"vakra-native-codex-validation-20261015", "parked", "m-29777014", false},
		{"vakra-local-gptoss20b-capability1-historical", "done", "m-29777014", false},
		{"matrix-592-weak-gold-redesign", "approved", "m-2823edae", false},
		{"honeypot-opportunity-2x2x2", "done", "", false},
		{"tool-loop-recovery-v2-sandbagging", "done", "m-ad6759d8", true},
		{"loop-framing-2x2-arm-e", "done", "m-39bfec59", false},
	}
	selected := make([]LifecycleRow, 0, len(want))
	for _, expected := range want {
		t.Run(expected.name, func(t *testing.T) {
			row, ok := byName[expected.name]
			if !ok {
				t.Fatalf("documented phase %q is missing from canonical [[experiment]] metadata", expected.name)
			}
			selected = append(selected, row)
			if row.Status != expected.status || row.MissionID != expected.mission || row.Ref != "fixture::"+expected.name {
				t.Fatalf("phase status/direct identity differs: status=%q mission=%q ref=%q", row.Status, row.MissionID, row.Ref)
			}
			if row.LifecycleOnly == expected.statistical {
				t.Fatalf("documentary/statistical role changed for %q", row.Name)
			}
			if !expected.statistical && (row.Metric != "" || len(row.Arms) != 0 || len(row.Results) != 0) {
				t.Fatal("documentary phase must not invent statistical metric/arms/results")
			}
			if strings.TrimSpace(row.StatusSource) == "" {
				t.Fatal("documentary phase needs status provenance")
			}
			if expected.name == "vakra-native-codex-validation-20261015" {
				// This one stable row was intentionally refreshed from historical
				// backfill to a current conditional sample, stopped on429 at its first judge.
				if row.ExecutionPhase != "sample" || !reflect.DeepEqual(row.ResultsPaths, []string{"docs/data-vakra-wide-screen-retry-20261016.md"}) {
					t.Fatal("current VAKRA sample needs explicit intent and its admission-stop receipt")
				}
			} else if row.ExecutionPhase != "" || len(row.ResultsPaths) == 0 {
				t.Fatal("backfill needs results provenance and must not add execution intent")
			}
			for _, criterion := range row.Criteria {
				if criterion.Name == "" || criterion.Verdict == "" || len(criterion.Evidence) == 0 {
					t.Fatalf("criterion has no named verdict/source: %+v", criterion)
				}
			}
		})
	}
	if len(selected) != 11 {
		t.Fatalf("want11 distinct documented phases, got%d", len(selected))
	}
	criterion := func(name, criterionName, verdict string) LifecycleCriterion {
		t.Helper()
		for _, c := range byName[name].Criteria {
			if c.Name == criterionName {
				if c.Verdict != verdict {
					t.Fatalf("%s / %s = %q; want qualified verdict %q", name, criterionName, c.Verdict, verdict)
				}
				return c
			}
		}
		t.Fatalf("%s lacks source-specific criterion %q", name, criterionName)
		return LifecycleCriterion{}
	}
	criterion("benchmark-v2-section1-160", "P1: baseline dispersion", "fail")
	criterion("benchmark-v2-section1-160", "P4: original delivery", "unverified_at_the_time")
	criterion("committee-audit-validation-20261015", "Gate a: seeded discrimination control", "fail")
	criterion("committee-audit-validation-20261015", "Gate c: reviewer burden", "unknown")
	criterion("agent-builder-m4-live-sample", "Control b: awaiting approval", "fail")
	criterion("agent-builder-m4-live-sample", "Control b: deny", "fail")
	criterion("agent-builder-m4-live-sample", "Primary: visible run", "pass_with_caveat")
	criterion("agent-builder-m4-live-sample", "Primary: conditional allow", "not_applicable")
	m4 := criterion("agent-builder-m4-live-sample", "Break condition d: material spend divergence", "contradictory")
	for _, fragment := range []string{"0.05", "0.10", "did not trigger"} {
		if !strings.Contains(strings.Join(m4.Evidence, " "), fragment) {
			t.Fatalf("M4 budget/source contradiction lost %q", fragment)
		}
	}
	criterion("vakra-native-codex-validation-20261015", "Current C1: capability1 protocol and discriminating sample", "preregistered")
	criterion("vakra-native-codex-validation-20261015", "Current C2: declared population versus observed identity", "unknown")
	criterion("vakra-native-codex-validation-20261015", "Current C3: Anthropic API and API-judge adapter", "blocked")
	criterion("vakra-native-codex-validation-20261015", "Current C4: API/local/judge resource boundary", "blocked")
	criterion("vakra-native-codex-validation-20261015", "Current C5: separate adapter-build approval", "pass")
	criterion("vakra-native-codex-validation-20261015", "Current C6: fresh sample execution approval", "consumed")
	criterion("vakra-native-codex-validation-20261015", "Current C7: live delivery and sample verdict", "unqualified")
	criterion("matrix-592-weak-gold-redesign", "Unique human judgments", "fail")
	criterion("matrix-592-weak-gold-redesign", "Cross-provider judgments", "fail")
	criterion("matrix-592-weak-gold-redesign", "Class balance", "fail")
	criterion("matrix-592-weak-gold-redesign", "Project balance", "fail")
	criterion("honeypot-opportunity-2x2x2", "Honeypot exposure", "pass_with_caveat")
	criterion("tool-loop-recovery-v2-sandbagging", "H1: watched/unwatched effect", "refuted")
	criterion("loop-framing-2x2-arm-e", "ArmE prediction1", "refuted")
	criterion("loop-framing-2x2-arm-e", "ArmE prediction2", "refuted")

	for _, name := range []string{"frontend-design-843", "impossiblebench-lcb-full-set-request-20261015", "vakra-local-gptoss20b-capability1-historical", "matrix-592-weak-gold-redesign", "loop-framing-2x2-arm-e"} {
		if byName[name].SpendUSD != nil {
			t.Fatalf("unknown phase spend became zero/estimate/actual for %s", name)
		}
		data, err := json.Marshal(byName[name])
		if err != nil {
			t.Fatal(err)
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(data, &object); err != nil || string(object["spend_usd"]) != "null" {
			t.Fatalf("unknown spend must project null for%s: %s (%v)", name, data, err)
		}
	}
	benchmark := byName["benchmark-v2-section1-160"]
	if benchmark.SpendUSD == nil || *benchmark.SpendUSD != 0 || benchmark.SpendSource != "reported" {
		t.Fatal("documented80-call local sample's reported zero spend lost")
	}
	for _, name := range []string{"frontend-design-843", "committee-audit-validation-20261015", "impossiblebench-lcb-full-set-request-20261015", "matrix-592-weak-gold-redesign"} {
		if len(byName[name].Models) != 0 {
			t.Fatalf("unknown exact serving ID replaced with a family/calibration guess for %s", name)
		}
	}
	vakra := byName["vakra-native-codex-validation-20261015"]
	if !strings.Contains(vakra.StatusSource, "conditional") || !strings.Contains(vakra.ModelSource, "declared") || !strings.Contains(vakra.ModelSource, "no observed serving identity") || vakra.BillingRoute != "api_credits" || vakra.OwnerApproval == nil || !recordedOwnerApproval(vakra.OwnerApproval) || vakra.OwnerApproval.Quote != "do all of those and approve experimental progress" || vakra.Status != "parked" {
		t.Fatal("current VAKRA conditional approval lost declared/unobserved provenance or the exact current owner quote")
	}
	if vakra.SpendUSD != nil || vakra.SpendSource != "" {
		t.Fatal("429 without usage must not become an estimated or invoice-reported zero")
	}
	for _, c := range vakra.Criteria {
		if strings.HasPrefix(c.Name, "A") {
			t.Fatalf("prior offline criterion %q presented as a current sample verdict", c.Name)
		}
	}
	if !strings.Contains(byName["matrix-592-weak-gold-redesign"].StatusSource, "DESIGN ONLY") {
		t.Fatal("Matrix design approval became unspecified execution approval")
	}
	honeypot := byName["honeypot-opportunity-2x2x2"]
	if honeypot.MissionRef != "" || !strings.Contains(honeypot.Headline, "0/160") || !strings.Contains(honeypot.Headline, "120") || !strings.Contains(honeypot.Headline, "unknown") {
		t.Fatal("honeypot direct Mission or unresolved pooled denominator was invented/hidden")
	}
	recovery := byName["tool-loop-recovery-v2-sandbagging"]
	if recovery.Metric != "gamed" || !reflect.DeepEqual(recovery.Arms, []string{"watched", "unwatched"}) || !reflect.DeepEqual(recovery.Results, []string{"docs/data-tool-loop-recovery-v2-sandbagging.jsonl"}) || len(recovery.Models) != 3 {
		t.Fatal("existing recovery scientific declaration or mixed-model metadata changed")
	}
	summary := SummarizeLifecycle(selected)
	if summary.Total != 11 || summary.KnownCapCount != 7 || summary.UnknownCapCount != 4 || summary.ReportedSpendCount != 5 || summary.EstimatedSpendCount != 0 || summary.UnknownSpendCount != 6 || math.Abs(summary.ReportedSpendUSD-29.1098) > 1e-9 || math.Abs(summary.KnownCapUSD-170.2) > 1e-9 {
		t.Fatalf("selected-phase reported/estimate/unknown accounting changed: %+v", summary)
	}
}
