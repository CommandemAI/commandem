package experiment

// Metadata-only regression for the current sample phase. It never runs a study.
// Written and observed RED against the prior canonical declaration before refresh.
import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestVAKRAAPIAndLocalSamplePreparationMetadata(t *testing.T) {
	manifest := os.Getenv("COMMANDEM_VAKRA_PREP_MANIFEST")
	if manifest == "" {
		repo, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		manifest = filepath.Join(repo, "commandem.toml")
	}
	requirePrivateManifest(t, manifest)
	rows, err := ReadLifecycle(manifest, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	var sample *LifecycleRow
	matches := 0
	for i := range rows {
		if rows[i].Name == "vakra-native-codex-validation-20261015" {
			sample = &rows[i]
			matches++
		}
	}
	if matches != 1 {
		t.Fatalf("stable VAKRA declaration count=%d; want1", matches)
	}
	if sample.Status != "parked" {
		t.Errorf("status=%q; want parked after actual admission stop, not running", sample.Status)
	}
	if !sample.LifecycleOnly || sample.MissionID != "m-29777014" || sample.ExecutionPhase != "sample" {
		t.Error("current declaration lacks exact Mission/sample intent")
	}
	if sample.PreregPath != "docs/design-479-api-local-validation-preregistration.md" || sample.BillingRoute != "api_credits" {
		t.Error("current phase lacks fresh contained preregistration reference or declared API-credit route")
	}
	if !reflect.DeepEqual(sample.Models, []string{"claude-sonnet-5", "claude-opus-5-5", "gpt-oss:20b"}) || !strings.Contains(sample.ModelSource, "declared pinned requests") || !strings.Contains(sample.ModelSource, "no observed serving identity") {
		t.Error("exact declared API/local requests must stay distinct from observed serving identity; historical Codex model is not current")
	}
	if sample.CapUSD == nil || *sample.CapUSD != 6 || sample.SpendUSD != nil || sample.SpendSource != "" || !reflect.DeepEqual(sample.ResultsPaths, []string{"docs/data-vakra-wide-screen-retry-20261016.md"}) || len(sample.Results) != 0 {
		t.Error("current cap must remain6, unresolved charge must stay unknown, and only the actual admission receipt may be current results")
	}
	if sample.OwnerApproval == nil || sample.OwnerApproval.Quote != "do all of those and approve experimental progress" || sample.OwnerApproval.Date != "2026-10-20" {
		t.Error("exact current owner approval/date must be recorded separately from historical evidence")
	}
	if !strings.Contains(strings.Join(sample.Evidence, "\n"), "Build the adapter, then run the sample once its tests pass (up to $6)") ||
		!strings.Contains(sample.OwnerApproval.Scope, "2.00512") {
		t.Error("historical approval and carried unresolved exposure must stay explicit")
	}
	if !strings.Contains(sample.StatusSource, "conditional") || !strings.Contains(sample.Headline, "capability1") || !strings.Contains(sample.Headline, "API judges") {
		t.Error("current conditional scope/model/judge boundary missing")
	}
	required := map[string]string{
		"Current C2: declared population versus observed identity":     "unknown",
		"Current C3: Anthropic API and API-judge adapter":              "blocked",
		"Current C4: API/local/judge resource boundary":                "blocked",
		"Current C5: separate adapter-build approval":                  "pass",
		"Current C6: fresh sample execution approval":                  "consumed",
		"Current C7: live delivery and sample verdict":                 "unqualified",
		"Current C8: owner renewal and fake-only repair qualification": "pass",
	}
	for _, criterion := range sample.Criteria {
		if want, found := required[criterion.Name]; found {
			if criterion.Verdict != want || len(criterion.Evidence) == 0 {
				t.Errorf("criterion %q verdict=%q/evidence=%d; want %q with evidence", criterion.Name, criterion.Verdict, len(criterion.Evidence), want)
			}
			delete(required, criterion.Name)
		}
		if strings.HasPrefix(criterion.Name, "A") {
			t.Errorf("prior offline criterion %q was presented as a current sample result", criterion.Name)
		}
	}
	if len(required) != 0 {
		t.Errorf("current unresolved findings were omitted: %v", required)
	}
	refusal := CheckStudyPrerequisites(filepath.Dir(manifest), sample.Declaration, "sample")
	if refusal != nil {
		t.Errorf("recorded approval should admit planning; runtime criteria remain separate: %v", refusal)
	}
}
