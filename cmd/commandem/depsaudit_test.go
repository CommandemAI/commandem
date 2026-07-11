package main

import "testing"

// dep() must keep the back-compat OK bool in lockstep with the additive Status
// string: OK is true iff Status == "ok". A drift here would let an old menubar
// (which reads `ok`) disagree with a new one (which reads `status`).
func TestDepOKMatchesStatus(t *testing.T) {
	cases := []struct {
		status string
		wantOK bool
	}{
		{depOK, true},
		{depWarn, false},
		{depSkip, false},
		{depMissing, false},
	}
	for _, c := range cases {
		got := dep("x", c.status, false, "", "")
		if got.OK != c.wantOK {
			t.Errorf("status %q: OK = %v, want %v", c.status, got.OK, c.wantOK)
		}
		if got.Status != c.status {
			t.Errorf("status %q not preserved, got %q", c.status, got.Status)
		}
	}
}

// localLLMDepCheck has three env-driven states: fully configured (ok),
// half-configured (warn -- a real nudge with a fix), and unset (skip -- quiet,
// no nag). The skip state is the "optional, unless skipped" contract, so it
// must NOT surface as a warning.
func TestLocalLLMDepCheckStates(t *testing.T) {
	t.Run("configured", func(t *testing.T) {
		t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434")
		t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "qwen2.5:7b")
		if got := localLLMDepCheck(); got.Status != depOK {
			t.Errorf("both set: status = %q, want ok", got.Status)
		}
	})
	t.Run("half-configured warns", func(t *testing.T) {
		t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434")
		t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "")
		got := localLLMDepCheck()
		if got.Status != depWarn {
			t.Errorf("url only: status = %q, want warn", got.Status)
		}
		if got.Fix == "" {
			t.Error("a warn must carry a fix")
		}
	})
	t.Run("unset skips", func(t *testing.T) {
		t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
		t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "")
		if got := localLLMDepCheck(); got.Status != depSkip {
			t.Errorf("neither set: status = %q, want skip", got.Status)
		}
	})
}

// gemini's key-or-nothing rule is the fix we shipped: the same key answers to
// two env names, and either one present means "ready".
func TestGeminiDepCheckKeyAliases(t *testing.T) {
	t.Run("GOOGLE_AI_STUDIO_API_KEY counts", func(t *testing.T) {
		t.Setenv("GEMINI_API_KEY", "")
		t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "sk-test")
		if got := geminiDepCheck(); got.Status != depOK {
			t.Errorf("studio key set: status = %q, want ok", got.Status)
		}
	})
	t.Run("GEMINI_API_KEY counts", func(t *testing.T) {
		t.Setenv("GEMINI_API_KEY", "sk-test")
		t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
		if got := geminiDepCheck(); got.Status != depOK {
			t.Errorf("gemini key set: status = %q, want ok", got.Status)
		}
	})
}
