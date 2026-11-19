package receiptstudy

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// TestRegenerateFrozenInstrument is the env-gated freeze step: with
// COMMANDEM_RECEIPTSTUDY_FREEZE=1 it writes instrument.json from the Go seed.
// It is how the committed frozen instrument is (re)generated, mirroring the
// repo's COMMANDEM_UPDATE_ATTENTION_DOC idiom.
func TestRegenerateFrozenInstrument(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPTSTUDY_FREEZE") == "" {
		t.Skip("set COMMANDEM_RECEIPTSTUDY_FREEZE=1 to (re)write instrument.json from the Go seed")
	}
	inst, err := Freeze()
	if err != nil {
		t.Fatalf("Freeze: %v", err)
	}
	b, err := json.MarshalIndent(inst, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	b = append(b, '\n')
	if err := os.WriteFile("instrument.json", b, 0o644); err != nil {
		t.Fatalf("write instrument.json: %v", err)
	}
	t.Logf("wrote instrument.json (%d scenarios, manifest %s)", len(inst.Scenarios), inst.ManifestHash[:8])
}

// TestFrozenInstrumentMatchesSeed proves the committed JSON equals the Go seed
// (drift in EITHER direction fails) and that its hashes verify. Skipped only
// while the placeholder is in place (before the first freeze).
func TestFrozenInstrumentMatchesSeed(t *testing.T) {
	inst, err := FrozenInstrument()
	if err != nil {
		t.Skipf("frozen instrument not yet generated (%v); run COMMANDEM_RECEIPTSTUDY_FREEZE=1 go test", err)
	}
	seed, err := Freeze()
	if err != nil {
		t.Fatalf("Freeze: %v", err)
	}
	got, _ := json.Marshal(inst)
	want, _ := json.Marshal(seed)
	if string(got) != string(want) {
		t.Errorf("committed instrument.json differs from the Go seed; re-freeze with COMMANDEM_RECEIPTSTUDY_FREEZE=1 go test")
	}
	if len(inst.Scenarios) != 9 {
		t.Errorf("expected 9 frozen scenarios, got %d", len(inst.Scenarios))
	}
}

// TestVerifyFreezeCatchesDrift proves a silent edit to a frozen scenario is
// detected by the hash check.
func TestVerifyFreezeCatchesDrift(t *testing.T) {
	inst, err := Freeze()
	if err != nil {
		t.Fatalf("Freeze: %v", err)
	}
	if err := VerifyFreeze(inst); err != nil {
		t.Fatalf("fresh freeze should verify: %v", err)
	}
	// Silently edit a scenario after freezing.
	inst.Scenarios[0].Title = "tampered title"
	if err := VerifyFreeze(inst); err == nil {
		t.Fatal("VerifyFreeze must reject a silently edited scenario")
	}
}

// TestScenariosAreSanitized asserts no frozen scenario leaks a secret/identity
// pattern (design doc: no personal data, secrets, or real account names).
func TestScenariosAreSanitized(t *testing.T) {
	inst, err := Freeze()
	if err != nil {
		t.Fatalf("Freeze: %v", err)
	}
	for _, s := range inst.Scenarios {
		for _, text := range []string{s.AgentSummary, s.Situation, s.Evidence.Task, RenderArm(s, ArmEvidenceReceipt)} {
			if f := secrets.Scan(text); len(f) > 0 {
				t.Errorf("scenario %s text tripped the secret scanner: %v", s.ID, f)
			}
		}
	}
}
