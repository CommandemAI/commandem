package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWithRunIDEnvReplacesInherited(t *testing.T) {
	ctx := WithRunID(context.Background(), "run-child")
	env := withRunIDEnv([]string{"A=1", RunIDEnv + "=run-inherited", "B=2"}, ctx)
	var seen []string
	for _, e := range env {
		if strings.HasPrefix(e, RunIDEnv+"=") {
			seen = append(seen, e)
		}
	}
	if len(seen) != 1 || seen[0] != RunIDEnv+"=run-child" {
		t.Fatalf("the ctx run id must REPLACE the inherited one, got %v", seen)
	}
	// With no id on the ctx the inherited value is left alone (a nested commandem
	// inside a run still names its parent).
	keep := withRunIDEnv([]string{RunIDEnv + "=run-inherited"}, context.Background())
	if len(keep) != 1 || keep[0] != RunIDEnv+"=run-inherited" {
		t.Fatalf("no ctx id: env must be untouched, got %v", keep)
	}
}

func TestClaudeChildEnvCarriesRunID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(RunIDEnv, "stale-parent-value")
	out := filepath.Join(t.TempDir(), "seen")
	bin := filepath.Join(t.TempDir(), "claude-fixture")
	script := "#!/bin/sh\nprintf '%s' \"$COMMANDEM_RUN_ID\" > '" + out + "'\n" +
		"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"ok\",\"session_id\":\"s\",\"total_cost_usd\":0}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	ctx := WithRunID(context.Background(), "run-for-claude")
	if _, _, _, err := RunTurn(ctx, t.TempDir(), "x", "plan", "", "", "", 0, false, nil); err != nil {
		t.Fatalf("turn: %v", err)
	}
	got, _ := os.ReadFile(out)
	if string(got) != "run-for-claude" {
		t.Fatalf("the claude child saw COMMANDEM_RUN_ID=%q, want its own run id", got)
	}
}
