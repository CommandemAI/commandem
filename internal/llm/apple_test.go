package llm

import (
	"os"
	"path/filepath"
	"testing"
)

func writeExec(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// Without a working helper the on-device provider must report unavailable, so
// routing skips it and the local/cloud fallbacks stay deterministic (this is
// why appleGenerateHelperPath has NO PATH fallback -- a test binary has no
// helper beside it).
func TestAppleUnavailableWithoutHelper(t *testing.T) {
	t.Setenv("COMMANDEM_GENERATE_HELPER", filepath.Join(t.TempDir(), "does-not-exist"))
	if (appleProvider{}).Available() {
		t.Error("apple provider should be unavailable without a working helper")
	}
}

func TestAppleResolvesAndIsListed(t *testing.T) {
	p, err := Resolve("apple")
	if err != nil || p.Name() != "apple" {
		t.Fatalf("Resolve(apple) = %v, %v; want the apple provider", p, err)
	}
	if p.CostPerMillionTokens() != 0 {
		t.Errorf("apple cost = %v, want 0 (on-device)", p.CostPerMillionTokens())
	}
	found := false
	for _, m := range Models() {
		if m == "apple" {
			found = true
		}
	}
	if !found {
		t.Error("Models() must include the apple provider")
	}
}

// An explicit helper that fails --check must surface as unavailable (Available
// must consult the probe, not just the file's existence).
func TestAppleUnavailableWhenCheckFails(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "polaris-generate")
	// A helper that always exits non-zero (fails the --check probe).
	writeExec(t, helper, "#!/bin/sh\nexit 1\n")
	t.Setenv("COMMANDEM_GENERATE_HELPER", helper)
	if (appleProvider{}).Available() {
		t.Error("apple must be unavailable when the --check probe fails")
	}
}
