package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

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
	t.Setenv("COMMANDEM_HOME", t.TempDir()) // isolate: geminiDepCheck now also reads observation state from disk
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

// TestGeminiDepCheckAlignsWithClisCanary is unit Q4's doctor-alignment
// acceptance test: `doctor --deps`'s gemini row used to report a clean "ok"
// for "CLI present, no key" (the CLI "validates cached login... at launch"),
// which `clis`'s own canary already disagreed with ("no API key in env
// (headless calls will fail)"). It also never consulted the ineligible/quota
// observations `clis` already surfaces. Both rows must now agree.
func TestGeminiDepCheckAlignsWithClisCanary(t *testing.T) {
	fakeCLI := func(t *testing.T) string {
		t.Helper()
		bin := filepath.Join(t.TempDir(), "gemini")
		if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return bin
	}

	t.Run("CLI present, no key warns (not ok)", func(t *testing.T) {
		t.Setenv("COMMANDEM_HOME", t.TempDir())
		t.Setenv("GEMINI_API_KEY", "")
		t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
		t.Setenv("GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY", "")
		t.Setenv("COMMANDEM_GEMINI_BIN", fakeCLI(t))
		got := geminiDepCheck()
		if got.Status != depWarn {
			t.Fatalf("status = %q, want warn (matches clis's canary nudge)", got.Status)
		}
		if got.Fix == "" {
			t.Error("a warn must carry a fix")
		}
	})

	// The "no CLI at all" skip branch is not exercised here: geminibin.Path()
	// also searches fixed GUI-fallback dirs (/opt/homebrew/bin, /usr/local/bin,
	// ~/.local/bin) that COMMANDEM_GEMINI_BIN cannot suppress, so this would be
	// coupled to whether the dev machine happens to have a real gemini CLI
	// installed -- a pre-existing property of geminiDepCheck, not new here.

	t.Run("ineligible observation outranks a present key", func(t *testing.T) {
		t.Setenv("COMMANDEM_HOME", t.TempDir())
		t.Setenv("GEMINI_API_KEY", "sk-test")
		agents.RecordGeminiIneligibleObservation("IneligibleTierError: account not eligible for the free tier", time.Now())
		got := geminiDepCheck()
		if got.Status != depWarn {
			t.Fatalf("status = %q, want warn even with a key set (the ineligible class persists regardless of a key)", got.Status)
		}
		if !strings.Contains(got.Detail, "IneligibleTierError") {
			t.Fatalf("detail = %q, want it to name IneligibleTierError like clis's canary does", got.Detail)
		}
	})

	t.Run("quota observation warns and names 429", func(t *testing.T) {
		t.Setenv("COMMANDEM_HOME", t.TempDir())
		t.Setenv("GEMINI_API_KEY", "sk-test")
		agents.RecordGeminiQuotaObservation("429 Too Many Requests", false, time.Now())
		got := geminiDepCheck()
		if got.Status != depWarn {
			t.Fatalf("status = %q, want warn", got.Status)
		}
		if !strings.Contains(got.Detail, "429") {
			t.Fatalf("detail = %q, want it to mention the 429 exhaustion like clis's canary does", got.Detail)
		}
	})
}
