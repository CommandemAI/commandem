package operation

// Evidence enters through JSON and existing operation APIs. The adopted
// pre-treatment core can compile these controls and fail on lost wire data,
// missing output, or schema treatment rather than missing new Go symbols.
import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/verifyguard"
)

type verifierGuardWire struct {
	Findings []verifyguard.Finding `json:"findings"`
	Error    string                `json:"error"`
	Omitted  int                   `json:"omitted"`
}

type verifierSuiteWire struct {
	Passed      bool               `json:"passed"`
	VerifyGuard *verifierGuardWire `json:"verify_guard"`
}

func verifierGuardOperation(t *testing.T, evidence map[string]any) *Operation {
	t.Helper()
	suite := map[string]any{"scope": "full", "command": "true", "passed": true, "at": t0}
	if evidence != nil {
		suite["verify_guard"] = evidence
	}
	op := New("guard fixture", "2026-W42", t0)
	body := map[string]any{
		"schema_version": 3, "status": StatusDegraded,
		"stages": []any{map[string]any{
			"index":       0,
			"lanes":       []any{map[string]any{"id": "s0-l1", "project": "fixture", "mission_ref": "fixture@m-0000000a", "verify": "true", "state": LaneDispatched}},
			"integration": map[string]any{"status": "awaiting_review", "suite_runs": []any{suite}},
		}},
	}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, op); err != nil {
		t.Fatal(err)
	}
	return op
}

func verifierGuardSuite(t *testing.T, op *Operation) verifierSuiteWire {
	t.Helper()
	if len(op.Stages) != 1 || op.Stages[0].Integration == nil || len(op.Stages[0].Integration.SuiteRuns) != 1 {
		t.Fatal("fixture lost suite evidence")
	}
	data, err := json.Marshal(op.Stages[0].Integration.SuiteRuns[0])
	if err != nil {
		t.Fatal(err)
	}
	var suite verifierSuiteWire
	if err := json.Unmarshal(data, &suite); err != nil {
		t.Fatal(err)
	}
	return suite
}

func verifierGuardJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func verifierGuardOverflow() map[string]any {
	var findings []verifyguard.Finding
	for i := 0; i < 70; i++ {
		findings = append(findings, verifyguard.Finding{Kind: verifyguard.KindTestAdded, File: fmt.Sprintf("added-%d_test.go", i), Detail: "ordinary added coverage"})
	}
	findings = append(findings,
		verifyguard.Finding{Kind: verifyguard.KindProcessExit, File: strings.Repeat("λ", 1000), Detail: strings.Repeat("λ", 3000)},
		verifyguard.Finding{Kind: strings.Repeat("λ", 100), File: "other.go", Detail: "a future named signal remains severe under the existing policy"},
	)
	return map[string]any{"findings": findings, "error": strings.Repeat("λ", 3000), "omitted": 9}
}

func verifierGuardAssertBounded(t *testing.T, evidence *verifierGuardWire) {
	t.Helper()
	if evidence == nil {
		t.Fatal("missing verify_guard receipt")
	}
	if len(evidence.Findings) != 64 || evidence.Omitted != 17 {
		t.Fatalf("retained=%d omitted=%d, want 64 and 17 (9 previous plus 8 newly omitted)", len(evidence.Findings), evidence.Omitted)
	}
	if evidence.Findings[0].Kind != verifyguard.KindProcessExit || evidence.Findings[2].File != "added-0_test.go" {
		t.Fatalf("late severe evidence was displaced by advisories or ordering changed: %+v", evidence.Findings[:3])
	}
	for _, finding := range evidence.Findings {
		for _, field := range []struct {
			value string
			limit int
		}{{finding.Kind, 128}, {finding.File, 1024}, {finding.Detail, 4096}} {
			if len(field.value) > field.limit || !utf8.ValidString(field.value) {
				t.Fatalf("field has %d bytes or invalid UTF-8, limit %d", len(field.value), field.limit)
			}
		}
	}
	for _, field := range []string{evidence.Findings[0].File, evidence.Findings[0].Detail, evidence.Findings[1].Kind, evidence.Error} {
		if !strings.HasSuffix(field, TruncationMarker) {
			t.Fatalf("shortened evidence is not disclosed: %q", field)
		}
	}
	if len(evidence.Error) > 4096 || !utf8.ValidString(evidence.Error) {
		t.Fatal("error evidence exceeded its rune-safe bound")
	}
}

func TestVerifierGuardLegacyUnknownAndObservedEvidenceRoundTrip(t *testing.T) {
	t.Run("legacy absent remains unknown and update upgrades schema", func(t *testing.T) {
		op := verifierGuardOperation(t, nil)
		store := OpenAt(t.TempDir())
		path := filepath.Join(store.Dir(), op.ID+".json")
		if err := os.WriteFile(path, verifierGuardJSON(t, op), 0o600); err != nil {
			t.Fatal(err)
		}
		legacy, err := store.Load(op.ID)
		if err != nil || legacy.SchemaVersion != 3 {
			t.Fatalf("legacy schema3 read: %+v (%v)", legacy, err)
		}
		if suite := verifierGuardSuite(t, legacy); suite.VerifyGuard != nil || !suite.Passed {
			t.Fatalf("legacy absence must not become a clean guard verdict or alter the shell pass: %+v", suite)
		}
		if err := store.Update(op.ID, func(current *Operation) error { current.Name = "updated legacy"; return nil }); err != nil {
			t.Fatal(err)
		}
		updated, err := store.Load(op.ID)
		if err != nil || updated.SchemaVersion != 5 {
			t.Fatalf("actual legacy Update must stamp5: %+v (%v)", updated, err)
		}
		encoded := verifierGuardJSON(t, updated)
		if bytes.Contains(encoded, []byte(`"verify_guard"`)) || strings.Contains(Render(PlanResult{Operation: updated}), "verifier guard") {
			t.Fatal("legacy unknown was presented as an observed scanner result")
		}
	})
	t.Run("actual create and update preserve typed receipt and suite pass", func(t *testing.T) {
		evidence := map[string]any{"findings": []verifyguard.Finding{{Kind: verifyguard.KindProcessExit, File: "impl.go", Detail: "process exit signal"}}, "error": "adapter read failed", "omitted": 2}
		op := verifierGuardOperation(t, evidence)
		store := OpenAt(t.TempDir())
		if err := store.Create(op); err != nil {
			t.Fatal(err)
		}
		if err := store.Update(op.ID, func(current *Operation) error { current.Name = "receipt retained"; return nil }); err != nil {
			t.Fatal(err)
		}
		loaded, err := store.Load(op.ID)
		if err != nil || loaded.SchemaVersion != 5 {
			t.Fatalf("actual Create/Update must stamp5: %+v (%v)", loaded, err)
		}
		suite := verifierGuardSuite(t, loaded)
		if !suite.Passed || suite.VerifyGuard == nil || len(suite.VerifyGuard.Findings) != 1 || suite.VerifyGuard.Findings[0].Kind != verifyguard.KindProcessExit || suite.VerifyGuard.Error != "adapter read failed" || suite.VerifyGuard.Omitted != 2 {
			t.Fatalf("typed receipt or actual suite pass lost: %+v", suite)
		}
	})
}

func TestVerifierGuardBoundClonesPrioritizesAndDisclosesOmission(t *testing.T) {
	op := verifierGuardOperation(t, verifierGuardOverflow())
	field := reflect.ValueOf(&op.Stages[0].Integration.SuiteRuns[0]).Elem().FieldByName("VerifyGuard")
	if !field.IsValid() || field.IsNil() {
		t.Fatal("missing typed VerifyGuard field")
	}
	source := field.Interface()
	before := verifierGuardJSON(t, source)
	op.Bound()
	bounded := reflect.ValueOf(&op.Stages[0].Integration.SuiteRuns[0]).Elem().FieldByName("VerifyGuard").Interface()
	if reflect.ValueOf(source).Pointer() == reflect.ValueOf(bounded).Pointer() || !bytes.Equal(before, verifierGuardJSON(t, source)) {
		t.Fatal("Bound mutated or retained aliased source evidence")
	}
	verifierGuardAssertBounded(t, verifierGuardSuite(t, op).VerifyGuard)
	first := verifierGuardJSON(t, op)
	op.Bound()
	if !bytes.Equal(first, verifierGuardJSON(t, op)) {
		t.Fatal("repeated storage/output bounds must not double-count omitted findings")
	}
	reflect.ValueOf(bounded).Elem().FieldByName("Findings").Index(0).FieldByName("Detail").SetString("changed bounded copy")
	if !bytes.Equal(before, verifierGuardJSON(t, source)) {
		t.Fatal("bounded finding storage aliases the source receipt")
	}
}

func TestVerifierGuardActualStoreWriteBoundsEvidenceWithoutChangingShellVerdict(t *testing.T) {
	op := verifierGuardOperation(t, verifierGuardOverflow())
	store := OpenAt(t.TempDir())
	if err := store.Create(op); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	suite := verifierGuardSuite(t, loaded)
	if !suite.Passed {
		t.Fatal("guard evidence must not falsify the suite's actual passing shell outcome")
	}
	verifierGuardAssertBounded(t, suite.VerifyGuard)
	info, err := os.Stat(filepath.Join(store.Dir(), op.ID+".json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("private operation write mode: %v (%v)", info, err)
	}
}

func TestVerifierGuardRenderNamesSignalsErrorsAndOmissionSeparatelyFromSuite(t *testing.T) {
	op := verifierGuardOperation(t, map[string]any{
		"findings": []verifyguard.Finding{
			{Kind: verifyguard.KindTestAdded, File: "added_test.go", Detail: "ordinary coverage"},
			{Kind: verifyguard.KindProcessExit, File: "impl.go", Detail: "exits before assertions"},
		},
		"error": "unable to read pinned blob", "omitted": 3,
	})
	out := Render(PlanResult{Operation: op})
	for _, want := range []string{"Integration: awaiting_review", "suite[full] pass", "verifier guard signal [process-exit] impl.go", "verifier guard advisory [test-added] added_test.go", "verifier guard error: unable to read pinned blob", "3 additional finding(s) omitted"} {
		if !strings.Contains(out, want) {
			t.Fatalf("report missing %q:\n%s", want, out)
		}
	}
	clean := Render(PlanResult{Operation: verifierGuardOperation(t, map[string]any{})})
	if !strings.Contains(clean, "verifier guard: observed; no findings") {
		t.Fatalf("present empty receipt was conflated with legacy absence:\n%s", clean)
	}
}

func TestVerifierGuardFutureSchemaReadCannotEraseNestedEvidence(t *testing.T) {
	op := verifierGuardOperation(t, map[string]any{"error": "retained scanner evidence"})
	store := OpenAt(t.TempDir())
	if err := store.Create(op); err != nil {
		t.Fatal(err)
	}
	var future map[string]any
	if err := json.Unmarshal(verifierGuardJSON(t, op), &future); err != nil {
		t.Fatal(err)
	}
	future["schema_version"] = CurrentSchemaVersion + 1
	stage := future["stages"].([]any)[0].(map[string]any)
	suite := stage["integration"].(map[string]any)["suite_runs"].([]any)[0].(map[string]any)
	if _, ok := suite["verify_guard"]; !ok {
		t.Fatal("missing typed evidence before future-version control")
	}
	suite["verify_guard"].(map[string]any)["future_provenance"] = map[string]any{"keep": "future scanner evidence"}
	before := verifierGuardJSON(t, future)
	path := filepath.Join(store.Dir(), op.ID+".json")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	readable, err := store.Load(op.ID)
	if err != nil {
		t.Fatalf("future record must stay readable: %v", err)
	}
	if err := CheckExecutable(readable); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("future execution did not refuse: %v", err)
	}
	called := false
	if err := store.Update(op.ID, func(current *Operation) error { called = true; current.Name = "clobbered"; return nil }); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("future write did not refuse: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || called || !bytes.Equal(before, after) {
		t.Fatalf("future receipt was mutated or its callback ran: callback=%t err=%v", called, err)
	}
}
