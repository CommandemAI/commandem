package experiment

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// Written against the accepted ReadLifecycle API before metadata treatment.
// It reads only canonical manifest metadata, never results data or providers.
func TestLifecycleOwnerApprovalMetadataScopes(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := ReadLifecycle(filepath.Join(root, "commandem.toml"), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]LifecycleRow{}
	for _, row := range rows {
		if _, duplicate := byName[row.Name]; duplicate {
			t.Fatalf("duplicate canonical declaration %q", row.Name)
		}
		byName[row.Name] = row
	}
	approvalSource := "owner, coordinator chat 2026-10-15"
	for _, tc := range []struct{ name, quote, budget string }{
		{"frontend-design-843", "843 skill measurement: sample then full run (~$0.60)", "~$0.60"},
		{"frontend-design-843-case3-followup", "Approve the case-3 follow-up (~$0.25)", "~$0.25"},
		{"benchmark-v2-section1-160-cloud-confirm", "Benchmark v2 cloud confirm (<= $2)", "$2"},
		{"committee-audit-validation-20261015", "Committee audit $15 validation sample", "$15"},
		{"agent-builder-m4-live-sample", "Agent Builder M4 live sample (show me its cap first)", "$1.20"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row, found := byName[tc.name]
			if !found {
				t.Fatalf("separately scoped owner-approved phase %q is missing", tc.name)
			}
			approval := row.OwnerApproval
			if approval == nil {
				t.Fatalf("provided owner approval is absent for %s", tc.name)
			}
			if approval.Quote != tc.quote {
				t.Errorf("verbatim owner approval differs: got %q want %q", approval.Quote, tc.quote)
			}
			if approval.Date != "2026-10-15" || approval.Source != approvalSource {
				t.Errorf("latest approval attribution differs: date=%q source=%q", approval.Date, approval.Source)
			}
			if !strings.Contains(approval.Scope, tc.budget) {
				t.Errorf("human scope omits displayed budget %q: %q", tc.budget, approval.Scope)
			}
			if row.ExecutionPhase != "" {
				t.Error("approval metadata introduced a scheduling intent")
			}
		})
	}

	t.Run("frontend-primary-and-followup-have-distinct-scopes", func(t *testing.T) {
		primary, primaryOK := byName["frontend-design-843"]
		followup, followupOK := byName["frontend-design-843-case3-followup"]
		if !primaryOK || !followupOK {
			t.Fatal("frontend primary/followup phase split is missing")
		}
		for _, row := range []LifecycleRow{primary, followup} {
			if !row.LifecycleOnly || row.Status != "done" || row.MissionID != "m-6a4907b3" || row.CapUSD != nil || row.SpendUSD != nil || len(row.Models) != 0 {
				t.Errorf("frontend scope invented cap/spend/model or lost documented identity: %s", row.Name)
			}
		}
		if !strings.Contains(primary.Headline, "INERT") || strings.Contains(primary.Headline, "HELPS") || !strings.Contains(followup.Headline, "HELPS") || !strings.Contains(followup.Headline, "0.004") {
			t.Error("primary overall INERT and separate confirmatory HELPS result were pooled or lost")
		}
		if primary.OwnerApproval != nil && followup.OwnerApproval != nil && primary.OwnerApproval.Quote == followup.OwnerApproval.Quote {
			t.Error("separate frontend approvals share one attributed quote")
		}
	})

	t.Run("completed-local-benchmark-is-preserved", func(t *testing.T) {
		local, found := byName["benchmark-v2-section1-160"]
		if !found {
			t.Fatal("completed local Benchmark phase missing")
		}
		if local.Status != "done" || local.BillingRoute != "local" || local.SpendUSD == nil || *local.SpendUSD != 0 || local.SpendSource != "reported" || !reflect.DeepEqual(local.Models, []string{"mistral:7b-instruct-v0.3-q8_0"}) {
			t.Fatal("completed local Benchmark evidence overwritten by cloud approval")
		}
		if local.OwnerApproval == nil || local.OwnerApproval.Quote != "Run the 160 sample locally (free)." || local.OwnerApproval.Date != "2026-10-13" || local.OwnerApproval.Source != "docs/benchmark-v2-calibration-section1-160-PREREGISTRATION.md:19-25 (main 8d5031e77735c24f94affd3f8e76d6b167cfed43)" {
			t.Fatal("local Benchmark approval reattributed to new cloud confirmation")
		}
		if !strings.Contains(local.Headline, "NO-GO") {
			t.Error("local Benchmark negative outcome disappeared")
		}
	})

	t.Run("cloud-confirmation-is-approval-only-with-unknown-execution", func(t *testing.T) {
		cloud, found := byName["benchmark-v2-section1-160-cloud-confirm"]
		if !found {
			t.Fatal("separate cloud confirmation approval missing")
		}
		if !cloud.LifecycleOnly || cloud.Status != "approved" || cloud.MissionID != "m-f3c6fdad" || cloud.CapUSD == nil || *cloud.CapUSD <= 0 || *cloud.CapUSD > 2 {
			t.Fatal("cloud approval identity or bounded ceiling differs")
		}
		if cloud.SpendUSD != nil || cloud.SpendSource != "" || cloud.BillingRoute != "" || len(cloud.Models) != 0 || cloud.PreregPath != "" || len(cloud.ResultsPaths) != 0 || len(cloud.DataPaths) != 0 || cloud.ExecutionPhase != "" {
			t.Fatal("cloud approval invented a run, pricing, exact model, route, protocol, results or dispatch intent")
		}
		if cloud.Metric != "" || len(cloud.Arms) != 0 || len(cloud.Results) != 0 {
			t.Error("cloud documentary phase invented statistical inputs")
		}
	})

	t.Run("m4-keeps-conditional-quote-and-reported-cap-approval", func(t *testing.T) {
		m4 := byName["agent-builder-m4-live-sample"]
		if m4.OwnerApproval == nil || !strings.Contains(strings.ToLower(m4.OwnerApproval.Scope), "after") || !strings.Contains(m4.OwnerApproval.Scope, "$1.20") {
			t.Fatal("M4 narrative approval after shown cap is missing")
		}
		if m4.CapUSD == nil || *m4.CapUSD != 1.2 || m4.SpendUSD == nil || *m4.SpendUSD != 0.13 {
			t.Error("M4 documented cap/spend changed during approval attribution")
		}
		if !strings.Contains(m4.Headline, "contradict") {
			t.Error("M4 budget contradiction hidden by approval update")
		}
	})

	t.Run("unknown-original-three-quotes-stay-unknown", func(t *testing.T) {
		for _, name := range []string{"honeypot-opportunity-2x2x2", "loop-framing-2x2-arm-e", "tool-loop-recovery-v2-sandbagging"} {
			row, found := byName[name]
			if !found || row.OwnerApproval == nil || row.OwnerApproval.Quote != "" {
				t.Errorf("unknown original approval quote fabricated or record lost for %s", name)
			}
		}
	})

	t.Run("vakra-current-preparation-keeps-prior-approval-and-verdicts-separate", func(t *testing.T) {
		row := byName["vakra-native-codex-validation-20261015"]
		if row.Status != "preregistered" || row.ExecutionPhase != "sample" || !strings.Contains(row.StatusSource, "PREPARE-only") || !strings.Contains(row.StatusSource, "NOT_STARTED") {
			t.Fatal("current VAKRA sample must remain explicit preparation, not historical approval or observed execution")
		}
		if row.OwnerApproval == nil || recordedOwnerApproval(row.OwnerApproval) || strings.TrimSpace(row.OwnerApproval.Date) != "" || strings.TrimSpace(row.OwnerApproval.Quote) != "" {
			t.Fatal("fresh VAKRA execution approval must remain incomplete; historical approval cannot authorize this phase")
		}
		if row.SpendUSD != nil || row.CapUSD == nil || *row.CapUSD != 6 || row.BillingRoute != "api_credits" || !reflect.DeepEqual(row.Models, []string{"claude-sonnet-5", "claude-opus-5-5", "gpt-oss:20b"}) || !strings.Contains(row.ModelSource, "declared") || !strings.Contains(row.ModelSource, "no observed serving identity") {
			t.Error("current VAKRA declaration lost its single cap, API/local request pins or unobserved-delivery qualification")
		}
		if err := CheckStudyPrerequisites(root, row.Declaration, "sample"); err == nil || !strings.Contains(err.Error(), "missing_owner_approval") || strings.Contains(err.Error(), "missing_preregistration") {
			t.Errorf("contained preregistration must qualify while fresh execution still refuses missing_owner_approval: %v", err)
		}

		prior := vakraPriorPhaseDeclaration(t, root)
		wantApproval := &OwnerApproval{
			Date:   "2026-10-15",
			Quote:  "Run the VAKRA validation sample (~$3-6) now",
			Scope:  "Coordinator-reported bounded sample/cap6 only; original verbatim approval and exact execution scope unavailable. No expansion authorization.",
			Source: "Coordinator assignment relayed in this conversation2026-10-15; documentation acceptance remains HOLD.",
		}
		if !reflect.DeepEqual(prior.OwnerApproval, wantApproval) {
			t.Fatal("literal prior VAKRA approval tuple was lost or rewritten during the current phase refresh")
		}
		if prior.Status != "approved" || !strings.Contains(prior.StatusSource, "not started") || !strings.Contains(prior.StatusSource, "before any invocation") || prior.ExecutionPhase != "" || prior.BillingRoute != "" || prior.SpendUSD != nil || !reflect.DeepEqual(prior.Models, []string{"gpt-6-sol"}) {
			t.Error("prior approved/never-started Codex evidence was changed into current execution/model/route/spend")
		}
		wantCriteria := map[string]string{
			"A1: offline boundary":        "pass",
			"A2: received packet binding": "pass",
			"A3: reported consistency":    "pass",
			"A4: classifier receipt":      "pass",
			"A5: live provenance":         "pass_with_unknown",
			"A6: actual invocations":      "pass_with_unknown",
			"A7: local gates":             "pass",
		}
		if len(prior.Criteria) != len(wantCriteria) {
			t.Fatalf("prior offline criteria count=%d; want7", len(prior.Criteria))
		}
		for _, criterion := range prior.Criteria {
			verdict, exists := wantCriteria[criterion.Name]
			if !exists || criterion.Verdict != verdict || criterion.Requirement == "" || len(criterion.Evidence) == 0 {
				t.Errorf("prior criterion lost its name/verdict/requirement/evidence: %+v", criterion)
			}
			delete(wantCriteria, criterion.Name)
		}
		if len(wantCriteria) != 0 {
			t.Errorf("prior A1-A7 criteria missing: %v", wantCriteria)
		}
	})

	t.Run("phase-split-does-not-double-count-reported-spend", func(t *testing.T) {
		names := []string{"frontend-design-843", "frontend-design-843-case3-followup", "benchmark-v2-section1-160", "benchmark-v2-section1-160-cloud-confirm", "committee-audit-validation-20261015", "agent-builder-m4-live-sample", "impossiblebench-lcb-full-set-request-20261015", "vakra-native-codex-validation-20261015", "vakra-local-gptoss20b-capability1-historical", "matrix-592-weak-gold-redesign", "honeypot-opportunity-2x2x2", "tool-loop-recovery-v2-sandbagging", "loop-framing-2x2-arm-e"}
		selected := []LifecycleRow{}
		for _, name := range names {
			if row, found := byName[name]; found {
				selected = append(selected, row)
			}
		}
		if len(selected) != 13 {
			t.Fatalf("separate approval phases missing: selected=%d want13", len(selected))
		}
		summary := SummarizeLifecycle(selected)
		if summary.Total != 13 || summary.ReportedSpendCount != 5 || summary.EstimatedSpendCount != 0 || summary.UnknownSpendCount != 8 || math.Abs(summary.ReportedSpendUSD-29.1098) > 1e-9 {
			t.Fatalf("approval phase split invented or duplicated actual spend: %+v", summary)
		}
	})
}

// The current row deliberately cannot carry the old complete approval tuple.
// Read only the explicitly labeled historical TOML fence in its preregistration.
func vakraPriorPhaseDeclaration(t *testing.T, root string) Declaration {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "docs/design-479-api-local-validation-preregistration.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(data), "## Prior phase")
	if !found {
		t.Fatal("VAKRA preregistration must label historical evidence as Prior phase")
	}
	_, fenced, found := strings.Cut(section, "```toml\n")
	if !found {
		t.Fatal("prior VAKRA declaration TOML fence missing")
	}
	block, _, found := strings.Cut(fenced, "\n```")
	if !found {
		t.Fatal("prior VAKRA declaration TOML fence is not closed")
	}
	var config struct {
		Experiments []Declaration `toml:"experiment"`
	}
	if _, err := toml.Decode(block, &config); err != nil {
		t.Fatalf("parse historical VAKRA metadata: %v", err)
	}
	if len(config.Experiments) != 1 || config.Experiments[0].Name != "vakra-native-codex-validation-20261015" {
		t.Fatal("prior phase must preserve exactly the one stable VAKRA declaration")
	}
	return config.Experiments[0]
}
