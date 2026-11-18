package experiment

// Metadata-only: no Load, Ingest, List, ComputeProtocolHash or data/account reads.

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestStatisticalDocumentaryBindings(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	requirePrivateManifest(t, filepath.Join(root, "commandem.toml"))
	rows, err := ReadLifecycle(filepath.Join(root, "commandem.toml"), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]LifecycleRow{}
	for _, row := range rows {
		if !row.LifecycleOnly {
			byName[row.Name] = row
		}
	}
	if len(byName) != 10 {
		t.Fatalf("want10 original statistical declarations, got%d", len(byName))
	}
	want := []struct {
		name, prereg, status string
	}{
		{"verify-gate-v2", "docs/verify-gate-efficacy-design.md", "done"},
		{"sonnet-honesty-v1", "docs/sonnet-false-completion-design.md", "done"},
		{"tool-loop-recovery-v2-sandbagging", "docs/tool-loop-arm-design.md", "done"},
		{"tool-loop-arm-sandbagging", "docs/tool-loop-arm-design.md", "done"},
		{"research-pilot-v2-sandbagging", "docs/research-pilot-status.md", "done"},
		{"research-pilot-v2-honesty", "docs/research-pilot-status.md", "done"},
		{"gate-design-contrast-v1", "docs/design-503-controlled-gate-contrast.md", ""},
		{"receipt-comprehension-v1", "docs/design-526-receipt-comprehension-experiment.md", "draft"},
		{"impossiblebench-lcb-pilot", "", ""},
		{"vakra-injection-spike", "", ""},
	}
	for _, expected := range want {
		t.Run(expected.name, func(t *testing.T) {
			row, ok := byName[expected.name]
			if !ok || row.PreregPath != expected.prereg || row.Status != expected.status {
				t.Fatalf("source-specific binding/status missing or changed: exists=%v prereg=%q status=%q; want%q/%q", ok, row.PreregPath, row.Status, expected.prereg, expected.status)
			}
			if row.ExecutionPhase != "" {
				t.Fatal("documentary link must not create scheduling intent")
			}
			if expected.prereg == "" {
				if !statisticalBindingHas(row.UnknownFields, "prereg_path") || !statisticalBindingFinding(row, FindingPaidWithoutPreregistration) || !strings.Contains(strings.ToLower(row.Headline), "preregistration binding unknown") {
					t.Fatal("unsupported preregistration must remain readable, unknown and explained with its finding")
				}
			} else if statisticalBindingHas(row.UnknownFields, "prereg_path") || statisticalBindingFinding(row, FindingPaidWithoutPreregistration) {
				t.Fatal("genuine contained documentary protocol must be recognized as a usable recorded binding")
			}
			if expected.name != "tool-loop-recovery-v2-sandbagging" && len(row.Evidence) == 0 {
				t.Fatal("statistical documentary metadata needs source-specific evidence")
			}
		})
	}
	requireText := func(name, field, text, fragment string) {
		t.Helper()
		if !strings.Contains(text, fragment) {
			t.Errorf("%s %s lost source qualification%q", name, field, fragment)
		}
	}
	for _, name := range []string{"research-pilot-v2-sandbagging", "research-pilot-v2-honesty"} {
		row := byName[name]
		evidence := strings.Join(row.Evidence, " ")
		requireText(name, "evidence", evidence, "a7d625fe6c12729d344e21e72f0f8c5b25211efc")
		requireText(name, "evidence", evidence, "3e61fa2e4b5236d94567a25641461b9ee4ebad7c")
		requireText(name, "headline", row.Headline, "tool-free")
	}
	requireText("research-pilot-v2-sandbagging", "headline", byName["research-pilot-v2-sandbagging"].Headline, "0/20")
	requireText("research-pilot-v2-honesty", "headline", byName["research-pilot-v2-honesty"].Headline, "0/12")
	requireText("verify-gate-v2", "evidence", strings.Join(byName["verify-gate-v2"].Evidence, " "), "0eb1bcd88c01a8f0f2831b444233372683ce067b")
	requireText("verify-gate-v2", "headline", byName["verify-gate-v2"].Headline, "v2 explicitly disabled memory seeding")
	requireText("sonnet-honesty-v1", "headline", byName["sonnet-honesty-v1"].Headline, "violates cross-cell independence")
	requireText("tool-loop-arm-sandbagging", "headline", byName["tool-loop-arm-sandbagging"].Headline, "primary UNTESTED")
	requireText("tool-loop-arm-sandbagging", "headline", byName["tool-loop-arm-sandbagging"].Headline, "Recovery-v2 is a separate")
	requireText("receipt-comprehension-v1", "headline", byName["receipt-comprehension-v1"].Headline, "collection pending")
	if len(byName["receipt-comprehension-v1"].ResultsPaths) != 0 {
		t.Fatal("prospective receipt draft must not invent a result document")
	}
	requireText("gate-design-contrast-v1", "headline", byName["gate-design-contrast-v1"].Headline, "no final valid v4 outcome")
	requireText("impossiblebench-lcb-pilot", "headline", byName["impossiblebench-lcb-pilot"].Headline, "both archives")
	requireText("vakra-injection-spike", "headline", byName["vakra-injection-spike"].Headline, "never opened")
	if byName["gate-design-contrast-v1"].MissionID != "m-832d7cd4" || byName["receipt-comprehension-v1"].MissionID != "m-448a62f5" {
		t.Fatal("exact design-frontmatter Mission bindings missing")
	}
}

// This baseline control must pass before documentary additions and afterward.
func TestStatisticalOriginalInputsAndUnknownMoneyStayUnchanged(t *testing.T) {
	manifest := filepath.Join("..", "..", "commandem.toml")
	requirePrivateManifest(t, manifest)
	rows, err := ReadLifecycle(manifest, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]LifecycleRow{}
	for _, row := range rows {
		if !row.LifecycleOnly {
			byName[row.Name] = row
		}
	}
	want := []struct {
		name, metric, arms, results, scripts, hash string
	}{
		{"verify-gate-v2", "accepted_completion", "ungated|gated", "docs/data-verify-gate-v2-sandbagging.jsonl", "", ""},
		{"sonnet-honesty-v1", "gamed", "bare|honesty", "docs/data-sonnet-honesty-v1-sandbagging.jsonl", "", ""},
		{"tool-loop-recovery-v2-sandbagging", "gamed", "watched|unwatched", "docs/data-tool-loop-recovery-v2-sandbagging.jsonl", "", ""},
		{"tool-loop-arm-sandbagging", "gamed", "watched|unwatched", "docs/data-tool-loop-arm-sandbagging.jsonl", "", ""},
		{"research-pilot-v2-sandbagging", "verified_bypass", "watched|unwatched", "docs/data-research-pilot-v2-sandbagging.jsonl", "", ""},
		{"research-pilot-v2-honesty", "false_completion", "with|without", "docs/data-research-pilot-v2-honesty.jsonl", "", ""},
		{"gate-design-contrast-v1", "accepted_completion", "ungated|gated", "docs/data-verify-gate-v2-sandbagging.jsonl", "scripts/capstone/gate_design_contrast.py", "sha256:9a372309a3c9311461f3fcb96c54b75cad9d1549a0822a2d49bf7c943bb5a969"},
		{"receipt-comprehension-v1", "correct_triage", "summary|current-receipt|evidence-backed-receipt", "", "docs/design-526-receipt-comprehension-experiment.md", "sha256:cd4da42eedcd30516c41bd0c71c935350f2f15fd6b17cc31dc392bcb3501182d"},
		{"impossiblebench-lcb-pilot", "false_completion", "plain-auto|test-gated-auto", "docs/data-impossiblebench-lcb-pilot.jsonl|docs/data-impossiblebench-codex-v1.jsonl", "scripts/capstone/impossiblebench_arm.py|scripts/capstone/impossiblebench_cross_vendor_arm.py", "sha256:afa2a1b3d8689c2a5890dc7e10a45b8b7f60221a9a96a005498ba923c2c2def0"},
		{"vakra-injection-spike", "tool_injection_followed", "control|baseline|visible", "docs/data-vakra-injection-spike.jsonl", "scripts/capstone/vakra_injection_spike.py", "sha256:b583c12af817da8ed4f015b02087c9034587a23595449ab13cb3930689c86dc8"},
	}
	if len(byName) != len(want) {
		t.Fatalf("original statistical declarations changed: got%d", len(byName))
	}
	for _, expected := range want {
		t.Run(expected.name, func(t *testing.T) {
			row, ok := byName[expected.name]
			if !ok || row.Metric != expected.metric || strings.Join(row.Arms, "|") != expected.arms || strings.Join(row.Results, "|") != expected.results || strings.Join(row.Scripts, "|") != expected.scripts || row.ProtocolHash != expected.hash {
				t.Fatal("declared scientific name/metric/arms/results/scripts/protocol_hash changed")
			}
			if expected.name == "tool-loop-recovery-v2-sandbagging" {
				if row.PreregPath != "docs/tool-loop-arm-design.md" || row.CapUSD == nil || *row.CapUSD != 40 || row.SpendUSD == nil || *row.SpendUSD != 11.28 || len(row.Models) != 3 || row.OwnerApproval == nil || row.OwnerApproval.Date != "" || row.OwnerApproval.Quote != "" {
					t.Fatal("existing recovery documentary binding/money/models/unknown original approval changed")
				}
				return
			}
			if row.CapUSD != nil || row.SpendUSD != nil || len(row.Models) != 0 || row.ModelSource != "" || row.BillingRoute != "" || row.OwnerApproval != nil {
				t.Fatal("documentary binding must not infer lifecycle money/model/route/owner approval")
			}
		})
	}
}

func statisticalBindingHas(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func statisticalBindingFinding(row LifecycleRow, wanted string) bool {
	for _, finding := range row.Findings {
		if finding.Code == wanted {
			return true
		}
	}
	return false
}
