package llm

import "testing"

// Labeled fit corpus (scored-evals doctrine): model name + machine RAM ->
// expected verdict. RAM is pinned per-case, never read from the host.
func TestFitVerdictCorpus(t *testing.T) {
	cases := []struct {
		model   string
		ramGB   float64
		verdict string
	}{
		{"llama3.2:3b", 8, ""},                    // 3B q4 ~3.5GB on 8GB: fine
		{"qwen2.5-coder:7b", 8, "tight"},          // ~6GB on 8GB: loads, starves
		{"qwen2.5-coder:14b", 8, "exceeds"},       // ~11GB on 8GB: no
		{"qwen2.5-coder:32b", 16, "exceeds"},      // ~22GB on 16GB: no
		{"qwen2.5-coder:32b", 36, "tight"},        // ~22GB on 36GB: tight
		{"qwen2.5-coder:32b", 128, ""},            // fine on 128GB
		{"qwen2.5-coder:32b-q8_0", 36, "exceeds"}, // q8 ~35GB on 36GB
		{"llama3.3:70b", 64, "tight"},             // ~47GB on 64GB
		{"llama3.3:70b", 128, ""},                 // fine on 128GB
		{"llama3.3:70b-f16", 128, "exceeds"},      // f16 ~148GB even on 128GB
		{"qwen3:30b-a3b", 24, "exceeds"},          // MoE loads ALL 30B: ~21GB on 24GB
		{"qwen3:30b-a3b", 128, ""},
		{"mistral:latest", 8, ""}, // no param count: no verdict
	}
	for _, c := range cases {
		if got := FitVerdict(c.model, c.ramGB); got != c.verdict {
			t.Errorf("FitVerdict(%q, %.0fGB) = %q, want %q (est %.1fGB)",
				c.model, c.ramGB, got, c.verdict, EstimateWeightsGB(c.model))
		}
	}
}

func TestActiveParamsTemper(t *testing.T) {
	if ActiveParamsTemper("qwen3:30b-a3b") == "" {
		t.Error("30B-total/3B-active MoE should carry a temper note")
	}
	if ActiveParamsTemper("qwen2.5-coder:32b") != "" {
		t.Error("dense model must not carry a MoE note")
	}
}

// The tier CAP: an auto-inferred "high" is capped to low when the weights
// exceed RAM; an explicit tier override still wins (the user may front an
// external GPU box with the same URL).
func TestEffectiveTierCappedByFit(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // isolate the grade cache (measured beats inferred)
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434/v1")
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "llama3.3:70b")
	t.Setenv("COMMANDEM_LOCAL_LLM_TIER", "")
	t.Setenv("COMMANDEM_SYSTEM_RAM_GB", "16")
	if got := EffectiveLocalTier(); got != "low" {
		t.Errorf("70B on a 16GB machine: EffectiveLocalTier = %q, want low (unservable)", got)
	}
	t.Setenv("COMMANDEM_SYSTEM_RAM_GB", "128")
	if got := EffectiveLocalTier(); got != "high" {
		t.Errorf("70B on a 128GB machine: EffectiveLocalTier = %q, want high", got)
	}
	t.Setenv("COMMANDEM_SYSTEM_RAM_GB", "16")
	t.Setenv("COMMANDEM_LOCAL_LLM_TIER", "high")
	if got := EffectiveLocalTier(); got != "high" {
		t.Errorf("explicit tier must override the fit cap, got %q", got)
	}
}
