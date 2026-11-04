package llm

import "testing"

func TestEstimateComplexityBands(t *testing.T) {
	// Assert the routing BAND (QualityForTier), which is what actually drives
	// model choice -- the exact trivial/simple label is cosmetic, but the
	// low/medium/high band must be right, especially "hard -> high" so a deep
	// task never silently routes to a cheap model.
	cases := []struct {
		name   string
		prompt string
		want   string // expected quality band
	}{
		{"trivial rename", "rename the variable foo to bar", "low"},
		{"simple format", "reformat this file", "low"},
		{"short question", "what does resolveProject do", "low"},
		{"moderate feature", "add a --json flag to the status command and update the help text so it prints an object", "medium"},
		{"hard refactor", "refactor the snapshot pipeline to be concurrent, debug the race condition in the cache, and reason about the tradeoffs across sources", "high"},
		{"hard single-term", "debug why the daemon deadlocks under load", "high"},
	}
	for _, c := range cases {
		got := EstimateComplexity(c.prompt)
		if band := QualityForTier(got.Tier); band != c.want {
			t.Errorf("%s: tier=%q band=%q (score %d, %q), want band %q",
				c.name, got.Tier, band, got.Score, got.Reason, c.want)
		}
	}
}

func TestQualityForTier(t *testing.T) {
	for tier, want := range map[string]string{
		"trivial": "low", "simple": "low", "moderate": "medium", "hard": "high",
	} {
		if got := QualityForTier(tier); got != want {
			t.Errorf("QualityForTier(%q)=%q, want %q", tier, got, want)
		}
	}
}

func TestInferLocalTier(t *testing.T) {
	for model, want := range map[string]string{
		"qwen2.5-coder:32b":  "high",
		"llama3.1:70b":       "high",
		"codellama:13b":      "medium",
		"mistral:7b":         "medium",
		"llama3.2:3b":        "low",
		"phi3:mini":          "low",
		"some-unknown-model": "", // no size, no hint
	} {
		if got := inferLocalTier(model); got != want {
			t.Errorf("inferLocalTier(%q)=%q, want %q", model, got, want)
		}
	}
}

// A capable local model (declared or inferred high) is PREFERRED even on a
// quality-first (high) route -- the "lean on local" contract.
func TestRouteLocalLeanPromotesLocalOnHigh(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434/v1")
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "qwen2.5-coder:32b") // infers high
	t.Setenv("COMMANDEM_LOCAL_LLM_TIER", "")                   // rely on inference
	t.Setenv("COMMANDEM_SYSTEM_RAM_GB", "128")                 // test tiers independently of host RAM (a 16 GB host caps a ~20 GB model to low)
	p, why, err := Route(RoutePref{Quality: "high"})
	if err != nil {
		t.Fatalf("high route errored: %v", err)
	}
	if p.Name() != "local" {
		t.Errorf("capable local not preferred on high route: chose %q (%s)", p.Name(), why)
	}
}

// A small local model must NOT be leaned on for a high task, and the adequacy
// note must flag it.
func TestLocalAdequacyNoteFlagsSmallModel(t *testing.T) {
	t.Setenv("COMMANDEM_SYSTEM_RAM_GB", "128")           // test model tiers independently of host capacity
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "llama3.2:3b") // low tier
	t.Setenv("COMMANDEM_LOCAL_LLM_TIER", "")
	if note := LocalAdequacyNote("high"); note == "" {
		t.Error("expected an adequacy note for a 3B model on a high task")
	}
	if note := LocalAdequacyNote("low"); note != "" {
		t.Errorf("no note expected for a low task, got %q", note)
	}
	// A high-tier local model on a high task -> no note.
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "qwen2.5-coder:32b")
	if note := LocalAdequacyNote("high"); note != "" {
		t.Errorf("no note expected for a 32B model on a high task, got %q", note)
	}
}

// Medium tier prefers the local server ahead of the cloud CLIs.
func TestRouteMediumPrefersLocal(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434/v1")
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "mistral:7b")
	t.Setenv("COMMANDEM_LOCAL_LLM_TIER", "")
	p, why, err := Route(RoutePref{Quality: "medium"})
	if err != nil {
		t.Fatalf("medium route errored: %v", err)
	}
	if p.Name() != "local" {
		t.Errorf("medium route chose %q, want local (%s)", p.Name(), why)
	}
}
