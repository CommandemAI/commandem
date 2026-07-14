package llm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// appleProvider is commandem's ON-DEVICE generation provider: it shells the
// commandem-generate helper, which wraps Apple's Foundation Models (macOS 26
// Apple Intelligence). Free, local, no API key, no network. It is the
// generation analog of the internal/memory `apple` EMBEDDINGS helper -- a
// shelled Swift helper that legitimately feeds Go-owned state, distinct from
// the menubar's display-only Foundation Models usage.
//
// Available() verifies the model is ACTUALLY ready (helper present AND its
// --check probe passes), so routing that prefers it (cost-first) never picks a
// dead provider. When the helper isn't found it returns false without spawning,
// which also keeps routing deterministic under `go test` (a test binary has no
// helper beside it).
type appleProvider struct{}

func (appleProvider) Name() string                  { return "apple" }
func (appleProvider) CostPerMillionTokens() float64 { return 0 } // on-device, no API cost

func (appleProvider) Available() bool {
	helper := appleGenerateHelperPath()
	if helper == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// --check exits 0 iff the on-device model is downloaded + enabled.
	return exec.CommandContext(ctx, helper, "--check").Run() == nil
}

func (appleProvider) Query(prompt string, _ int) (string, error) {
	helper := appleGenerateHelperPath()
	if helper == "" {
		return "", errors.New("llm: commandem-generate helper not found (build the menubar to install it, or set COMMANDEM_GENERATE_HELPER)")
	}
	// The first call may block while the model warms; give it room.
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, helper)
	cmd.Stdin = strings.NewReader(prompt)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("llm: commandem-generate: %s", msg)
	}
	return strings.TrimSpace(string(out)), nil
}

// appleGenerateHelperPath locates commandem-generate: an explicit
// COMMANDEM_GENERATE_HELPER (if it exists), else next to the running binary
// (~/go/bin, where build.sh installs it beside commandem). Deliberately NO PATH
// fallback -- that keeps the provider unavailable to a test binary (which has
// no helper beside it), so routing tests stay deterministic. "" if not found.
// AppleHelperPath is the EXPORTED canonical lookup. `doctor --deps` must report
// availability using the same resolution the provider actually uses -- it
// previously duplicated it (hardcoding the pre-rename `polaris-generate` and
// guessing at GOBIN), so doctor could report "not set up" for a helper the
// router was happily using. One lookup, one truth.
func AppleHelperPath() string { return appleGenerateHelperPath() }

func appleGenerateHelperPath() string {
	if p := strings.TrimSpace(os.Getenv("COMMANDEM_GENERATE_HELPER")); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	// Prefer the renamed helper; fall back to the legacy name so a not-yet-
	// rebuilt install (still ~/go/bin/polaris-generate) keeps working.
	if exe, err := os.Executable(); err == nil {
		for _, name := range []string{"commandem-generate", "polaris-generate"} {
			cand := filepath.Join(filepath.Dir(exe), name)
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
	}
	return ""
}
