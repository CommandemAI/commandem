package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGeminiIneligibleMatchesBothWordings(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	// ACP wording: no IneligibleTierError token (live test 2026-11-05, G2).
	RecordGeminiIneligibleObservation("Gemini ACP session/new: This client is no longer supported for Gemini Code Assist for individuals.", time.Now())
	if ok, _ := GeminiIneligibleObservation(); !ok {
		t.Fatal("ACP wording not recorded")
	}
}

// G1 from the live test: the failure is a process exit (41) with the reason on
// stderr, not a stream event, so the event-path recorders never saw it.
func TestGeminiExitErrorPathRecordsIneligibility(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	dir := t.TempDir()
	bin := filepath.Join(dir, "gemini")
	remedy := "To continue using Gemini, please migrate to the Antigravity suite of products: https://antigravity.google/ and keep reading until the very end of this sentence."
	pad := strings.Repeat("YOLO mode is enabled. ", 8)
	script := "#!/bin/sh\nprintf '%s\\n' '" + pad + "Error authenticating: IneligibleTierError: This client is no longer supported for Gemini Code Assist for individuals. " + remedy + "' >&2\nexit 41\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GEMINI_BIN", bin)
	a, ok := LookupTurnAgent("gemini")
	if !ok {
		t.Fatal("no gemini adapter")
	}
	_, err := runAgentTurn(context.Background(), a, ChatOpts{WorkingDir: dir, Project: "t", Mode: "default"}, "", "hi", func(ChatEvent) {})
	if err == nil {
		t.Fatal("expected an error")
	}
	if ok, _ := GeminiIneligibleObservation(); !ok {
		t.Fatal("exit-41 ineligibility was not recorded")
	}
	if !strings.Contains(err.Error(), "very end of this sentence.") {
		t.Fatalf("remedy text truncated: %v", err)
	}
	// Only a timestamp is stored, never the error text.
	b, _ := os.ReadFile(filepath.Join(home, "gemini_ineligible_observation"))
	if strings.ContainsAny(string(b), "abcdefghijklmnopqrstuvwxyz") {
		t.Fatalf("observation file carries text: %q", b)
	}
}

func TestOneLineWordsTruncCutsOnWordBoundary(t *testing.T) {
	got := oneLineWordsTrunc("alpha beta gamma delta", 12)
	if got != "alpha beta ..." {
		t.Fatalf("got %q", got)
	}
	if oneLineWordsTrunc("short", 100) != "short" {
		t.Fatal("short text altered")
	}
}
