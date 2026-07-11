package llm

import "testing"

// TestGeminiAvailableRequiresKey guards the fix that auto-routing must not pick a
// gemini provider that has no usable key just because the CLI is on PATH (a
// keyless CLI reports available but fails every headless query). Suggested, aptly,
// by `commandem testgap` on this very change.
func TestGeminiAvailableRequiresKey(t *testing.T) {
	g := geminiProvider{}

	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
	if g.Available() {
		t.Error("gemini must be UNAVAILABLE with neither key set (even if the CLI is on PATH)")
	}

	t.Setenv("GEMINI_API_KEY", "k")
	if !g.Available() {
		t.Error("gemini must be available with GEMINI_API_KEY (CLI path)")
	}

	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "k")
	if !g.Available() {
		t.Error("gemini must be available with GOOGLE_AI_STUDIO_API_KEY (HTTP path)")
	}
}
