package experiment

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestLifecycleReadAllMetadataWithoutResultIngestion(t *testing.T) {
	root := t.TempDir()
	manifest := lifecycleFilterManifest(t, root, `[[experiment]]
name = "documentary"
lifecycle_only = true
status = "done"
status_source = "documented"
mission_id = "m-00000001"
models = ["synthetic-model-id"]
model_source = "declared"
model_evidence = ["requested alias retained separately"]
billing_route = "local"
cap_usd = 0
spend_usd = 0
spend_source = "reported"
spend_evidence = ["synthetic local fixture"]
results_paths = ["results.md"]
data_paths = ["never-open-this-native-output.json"]
headline = "Completed negative result"
future_metadata = "retained by source; ignored by reader"
[[experiment.criteria]]
name = "negative-control"
requirement = "A known-bad fixture must fail"
verdict = "fail"
evidence = ["synthetic fixture"]
[experiment.owner_approval]
date = "2026-10-15"
quote = ""
scope = "Recorded human scope text, not a hash"
source = "documented relay"
[[experiment]]
name = "scientific"
metric = "pass"
arms = ["a", "b"]
results = ["not-opened-by-lifecycle.jsonl"]
`)
	rows, err := ReadLifecycle(manifest, "fixture")
	if err != nil || len(rows) != 2 {
		t.Fatalf("metadata read = %d rows, %v", len(rows), err)
	}
	row := rows[0]
	if row.Ref != "fixture::documentary" || row.MissionRef != "fixture@m-00000001" || !row.LifecycleOnly {
		t.Fatalf("identity = %+v", row)
	}
	if row.CapUSD == nil || *row.CapUSD != 0 || row.SpendUSD == nil || *row.SpendUSD != 0 {
		t.Fatalf("explicit zero lost: cap=%v spend=%v", row.CapUSD, row.SpendUSD)
	}
	if row.OwnerApproval == nil || row.OwnerApproval.Scope != "Recorded human scope text, not a hash" || row.OwnerApproval.Quote != "" {
		t.Fatalf("human approval metadata changed: %+v", row.OwnerApproval)
	}
	if len(row.Criteria) != 1 || row.Criteria[0].Verdict != "fail" || !lifecycleHasFinding(row.Findings, "criterion_not_passed") {
		t.Fatalf("negative criterion hidden: %+v", row)
	}
	if rows[1].Name != "scientific" || rows[1].Results[0] != "not-opened-by-lifecycle.jsonl" {
		t.Fatal("scientific declaration missing from lifecycle reader")
	}
}

func TestLifecycleMoneyJSONUnknownZeroAndInvalid(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name  string
		value *float64
		want  string
	}{
		{"unknown", nil, "null"},
		{"zero", lifecycleTestMoney(0), "0"},
		{"nan", lifecycleTestMoney(math.NaN()), "null"},
		{"infinite", lifecycleTestMoney(math.Inf(1)), "null"},
		{"negative", lifecycleTestMoney(-1), "null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := ReviewLifecycle(root, "fixture", Declaration{Name: tc.name, BillingRoute: "local", CapUSD: tc.value, SpendUSD: tc.value})
			data, err := json.Marshal(row)
			if err != nil {
				t.Fatal(err)
			}
			var object map[string]json.RawMessage
			if err := json.Unmarshal(data, &object); err != nil {
				t.Fatal(err)
			}
			if string(object["cap_usd"]) != tc.want || string(object["spend_usd"]) != tc.want {
				t.Fatalf("money presence lost: %s", data)
			}
			if string(object["findings"]) == "null" || string(object["unknown_fields"]) == "null" {
				t.Fatalf("collection fields must be arrays: %s", data)
			}
		})
	}
}

func TestLifecycleStatusesAndReportedProvenance(t *testing.T) {
	root := t.TempDir()
	statuses := []string{"draft", "preregistered", "sample_validated", "approved", "running", "done", "parked", "abandoned"}
	for _, status := range statuses {
		row := ReviewLifecycle(root, "fixture", Declaration{Name: status, Status: status, StatusSource: "coordinator_report", Evidence: []string{"assignment, not a process measurement"}, BillingRoute: "local"})
		if row.Status != status || row.StatusSource != "coordinator_report" || lifecycleHasFinding(row.Findings, "unknown_status") {
			t.Fatalf("known status/provenance changed: %+v", row)
		}
	}
	future := ReviewLifecycle(root, "fixture", Declaration{Name: "future", Status: "future_status", BillingRoute: "local"})
	if future.Status != "future_status" || !lifecycleHasFinding(future.Findings, "unknown_status") {
		t.Fatalf("future status hidden or inferred: %+v", future)
	}
}

func TestLifecycleSummarySeparatesRouteReportedEstimateAndUnknown(t *testing.T) {
	root := t.TempDir()
	rows := []LifecycleRow{
		ReviewLifecycle(root, "a", Declaration{Name: "same", Status: "running", BillingRoute: "api_credits", CapUSD: lifecycleTestMoney(10), SpendUSD: lifecycleTestMoney(2), SpendSource: "reported"}),
		ReviewLifecycle(root, "b", Declaration{Name: "same", Status: "done", BillingRoute: "subscription", SpendUSD: lifecycleTestMoney(3), SpendSource: "estimate"}),
		ReviewLifecycle(root, "c", Declaration{Name: "unknown", BillingRoute: "local"}),
		ReviewLifecycle(root, "d", Declaration{Name: "zero", BillingRoute: "local", CapUSD: lifecycleTestMoney(0), SpendUSD: lifecycleTestMoney(0), SpendSource: "reported"}),
	}
	got := SummarizeLifecycle(rows)
	if got.Total != 4 || got.ReportedSpendUSD != 2 || got.EstimatedSpendUSD != 3 || got.ReportedSpendCount != 2 || got.EstimatedSpendCount != 1 || got.UnknownSpendCount != 1 {
		t.Fatalf("spend provenance pooled/lost: %+v", got)
	}
	if got.KnownCapCount != 2 || got.UnknownCapCount != 2 || got.KnownCapUSD != 10 || got.ByRoute["subscription"].EstimatedSpendUSD != 3 || got.ByRoute["api_credits"].ReportedSpendUSD != 2 || got.ByRoute["local"].UnknownSpendCount != 1 {
		t.Fatalf("cap/route scope lost: %+v", got)
	}
}

func TestLifecycleCollectorAliasesErrorsAndEmptyArrays(t *testing.T) {
	root := t.TempDir()
	manifest := lifecycleFilterManifest(t, root, "[[experiment]]\nname='same'\nlifecycle_only=true\nstatus='draft'\nbilling_route='local'\n")
	other := lifecycleFilterManifest(t, t.TempDir(), "[[experiment]]\nname='same'\nlifecycle_only=true\nstatus='draft'\nbilling_route='local'\n")
	bad := lifecycleFilterManifest(t, t.TempDir(), "[[experiment]]\nname='private-literal-must-not-be-echoed\n")
	got := CollectLifecycle([]ManifestRef{{Project: "a", Path: manifest}, {Project: "alias", Path: manifest}, {Project: "b", Path: other}, {Project: "broken", Path: bad}})
	if len(got.Experiments) != 2 || len(got.SourceErrors) != 1 || len(got.RepositoryAliases) != 1 || got.Summary.Total != 2 {
		t.Fatalf("collector identity/error disclosure = %+v", got)
	}
	if got.Experiments[0].Ref == got.Experiments[1].Ref || strings.Contains(got.SourceErrors[0].Error, "private-literal") {
		t.Fatal("cross-project identity or parse privacy failed")
	}
	empty := CollectLifecycle(nil)
	data, err := json.Marshal(empty)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"experiments", "source_errors", "repository_aliases"} {
		if !strings.Contains(string(data), `"`+key+`":[]`) {
			t.Fatalf("empty %s is not []: %s", key, data)
		}
	}
}

func TestLifecycleCollectorPrefersPrimaryOverLinkedWorktree(t *testing.T) {
	primary := t.TempDir()
	common := filepath.Join(primary, ".git")
	if err := os.MkdirAll(filepath.Join(common, "worktrees", "linked"), 0o700); err != nil {
		t.Fatal(err)
	}
	worktree := t.TempDir()
	if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: "+filepath.Join(common, "worktrees", "linked")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(common, "worktrees", "linked", "commondir"), []byte("../..\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	primaryManifest := lifecycleFilterManifest(t, primary, "[[experiment]]\nname='primary'\nlifecycle_only=true\n")
	linkedManifest := lifecycleFilterManifest(t, worktree, "[[experiment]]\nname='unlanded'\nlifecycle_only=true\n")
	got := CollectLifecycle([]ManifestRef{{Project: "a-linked", Path: linkedManifest}, {Project: "z-primary", Path: primaryManifest}})
	if len(got.Experiments) != 1 || got.Experiments[0].Name != "primary" || len(got.RepositoryAliases) != 1 || got.RepositoryAliases[0].Canonical != "z-primary" {
		t.Fatalf("worktree counted or preferred over primary: %+v", got)
	}
}

func TestLifecycleReaderRejectsInvalidMetadataWithoutSourceValues(t *testing.T) {
	for _, tc := range []struct{ name, data string }{
		{"duplicate", "[[experiment]]\nname='same'\n[[experiment]]\nname='same'\nlifecycle_only=true\n"},
		{"empty", "[[experiment]]\nname=''\n"},
		{"wrong-type", "[[experiment]]\nname='fixture'\nspend_usd='private-literal-value'\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := lifecycleFilterManifest(t, t.TempDir(), tc.data)
			if _, err := ReadLifecycle(manifest, "fixture"); err == nil || strings.Contains(err.Error(), "private-literal-value") {
				t.Fatalf("bad metadata not safely rejected: %v", err)
			}
		})
	}
	root := t.TempDir()
	manifest := filepath.Join(root, "commandem.toml")
	file, err := os.Create(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(MaxLifecycleManifestBytes + 1); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadLifecycle(manifest, "fixture"); err == nil {
		t.Fatal("oversized manifest accepted")
	}
	if _, err := ReadLifecycle(filepath.Join(root, "missing.toml"), "fixture"); err == nil {
		t.Fatal("missing explicit manifest accepted")
	}
}

func TestLifecyclePrerequisitePhaseRouteAndAdvisoryCriteria(t *testing.T) {
	root, good := completeLifecycleFixture(t)
	for _, phase := range []string{"sample", "full"} {
		if err := CheckStudyPrerequisites(root, good, phase); err != nil {
			t.Fatalf("complete paid %s refused: %v", phase, err)
		}
		bad := good
		bad.PreregPath, bad.OwnerApproval = "", nil
		err := CheckStudyPrerequisites(root, bad, phase)
		if err == nil || !strings.Contains(err.Error(), "missing_preregistration") || !strings.Contains(err.Error(), "missing_owner_approval") {
			t.Fatalf("missing paid prerequisites admitted: %v", err)
		}
		unknown := good
		unknown.BillingRoute = ""
		if err := CheckStudyPrerequisites(root, unknown, phase); err != nil {
			t.Fatalf("recorded prerequisites on unknown route gained extra gate: %v", err)
		}
		unknown.PreregPath = ""
		if err := CheckStudyPrerequisites(root, unknown, phase); err == nil {
			t.Fatal("unknown route bypassed missing prerequisite")
		}
	}
	bad := good
	bad.PreregPath, bad.OwnerApproval = "", nil
	for _, phase := range []string{"", "prepare"} {
		if err := CheckStudyPrerequisites(root, bad, phase); err != nil {
			t.Fatalf("preparation blocked: %v", err)
		}
	}
	bad.BillingRoute = "local"
	if err := CheckStudyPrerequisites(root, bad, "sample"); err != nil {
		t.Fatalf("local gained paid prerequisite gate: %v", err)
	}
	advisory := good
	advisory.Status, advisory.CapUSD, advisory.Models = "done", nil, nil
	advisory.Criteria = []LifecycleCriterion{{Name: "negative", Requirement: "Known-bad fixture must fail", Verdict: "fail"}}
	if err := CheckStudyPrerequisites(root, advisory, "full"); err != nil {
		t.Fatalf("advisory metadata became an authorization gate: %v", err)
	}
	if err := CheckStudyPrerequisites(root, good, "future-phase"); err == nil {
		t.Fatal("corrupt explicit phase silently admitted")
	}
	dateOnly := good
	dateOnly.OwnerApproval = &OwnerApproval{Date: "2026-10-15"}
	if err := CheckStudyPrerequisites(root, dateOnly, "sample"); err == nil {
		t.Fatal("date alone manufactured recorded authorization")
	}
}

func TestLifecyclePrerequisiteRequiresContainedRegularPrereg(t *testing.T) {
	root, good := completeLifecycleFixture(t)
	external := filepath.Join(t.TempDir(), "external.md")
	if err := os.WriteFile(external, []byte("outside fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "directory"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(root, "escape.md")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"missing.md", "directory", "escape.md", external, "../outside.md"} {
		bad := good
		bad.PreregPath = path
		if err := CheckStudyPrerequisites(root, bad, "sample"); err == nil || !strings.Contains(err.Error(), "missing_preregistration") {
			t.Errorf("unsafe/missing preregistration qualified paid execution: %v", err)
		}
	}
}

func TestLifecycleFilteringLoadReproAndAdministrativeHash(t *testing.T) {
	root := t.TempDir()
	manifest := lifecycleFilterManifest(t, root, "[[experiment]]\nname='documentary'\nlifecycle_only=true\nstatus='draft'\n")
	if _, err := Load(manifest, "documentary"); err == nil || !strings.Contains(err.Error(), "lifecycle-only") {
		t.Fatalf("statistical Load did not explain lifecycle-only record: %v", err)
	}
	reports, err := CheckManifestReproducibility(manifest)
	if err != nil || len(reports) != 0 {
		t.Fatalf("documentary entry gained scientific reproducibility verdict: %+v, %v", reports, err)
	}
	if err := os.WriteFile(filepath.Join(root, "study.py"), []byte("# synthetic frozen executor\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var original, metadata struct {
		Experiments []Declaration `toml:"experiment"`
	}
	base := "[[experiment]]\nname='scientific'\nmetric='pass'\narms=['a','b']\nresults=[]\nscripts=['study.py']\n"
	if _, err := toml.Decode(base, &original); err != nil {
		t.Fatal(err)
	}
	if _, err := toml.Decode(base+"status='done'\ncap_usd=5\nspend_usd=1\nspend_source='reported'\nresults_paths=['not-read.md']\n[experiment.owner_approval]\nscope='human scope text'\n", &metadata); err != nil {
		t.Fatal(err)
	}
	first, err := ComputeProtocolHash(root, original.Experiments[0])
	if err != nil {
		t.Fatal(err)
	}
	second, err := ComputeProtocolHash(root, metadata.Experiments[0])
	if err != nil || first != second {
		t.Fatalf("administrative metadata changed statistical hash: %v", err)
	}
	if reason := incompatibleReason([]declaredAt{{dec: original.Experiments[0]}, {dec: metadata.Experiments[0]}}); reason != "" {
		t.Fatalf("administrative metadata changed scientific compatibility: %s", reason)
	}
	if err := os.WriteFile(filepath.Join(root, "study.py"), []byte("# changed executor\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	third, err := ComputeProtocolHash(root, metadata.Experiments[0])
	if err != nil || third == first {
		t.Fatalf("scientific source edit not detected: %v", err)
	}
}
