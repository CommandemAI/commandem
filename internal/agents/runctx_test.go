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

// P1: privacy rides the context exactly like the run id, and is exported to
// every provider child, so a run created by a tool inside an incognito chat
// records incognito instead of reading the launcher's (unset) environment.
func TestChatPrivacyTableOverEveryLaunchPath(t *testing.T) {
	cases := []struct {
		name string
		opts ChatOpts
		want string
	}{
		{"CLI chat --incognito (flag held in locals, opts carry both)", ChatOpts{Incognito: true, PrivacyMode: "incognito"}, PrivacyIncognito},
		{"CLI chat strict via env", ChatOpts{Incognito: true, PrivacyMode: "strict"}, PrivacyStrict},
		{"web or iOS per-request incognito", ChatOpts{Incognito: true}, PrivacyIncognito},
		{"web or iOS per-request strict", ChatOpts{Incognito: true, PrivacyMode: "strict"}, PrivacyStrict},
		{"app env standard", ChatOpts{PrivacyMode: "standard"}, PrivacyStandard},
		{"ordinary chat", ChatOpts{}, PrivacyStandard},
		{"an unrecognised mode is unknown, never standard", ChatOpts{PrivacyMode: "paranoid"}, PrivacyUnknown},
	}
	for _, c := range cases {
		if got := ChatPrivacy(c.opts); got != c.want {
			t.Errorf("%s: ChatPrivacy = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPrivacyOnTheContextReachesTheChildEnv(t *testing.T) {
	ctx := WithPrivacy(WithRunID(context.Background(), "run-x"), PrivacyIncognito)
	env := withRunIDEnv([]string{"COMMANDEM_PRIVACY_MODE=standard", "A=1"}, ctx)
	var modes []string
	for _, e := range env {
		if strings.HasPrefix(e, "COMMANDEM_PRIVACY_MODE=") {
			modes = append(modes, e)
		}
	}
	if len(modes) != 1 || modes[0] != "COMMANDEM_PRIVACY_MODE=incognito" {
		t.Fatalf("the ctx privacy must REPLACE the inherited one, got %v", modes)
	}
	// Privacy alone (a chat has no run id) is applied too.
	env = withRunIDEnv(nil, WithPrivacy(context.Background(), PrivacyStrict))
	found := false
	for _, e := range env {
		found = found || e == "COMMANDEM_PRIVACY_MODE=strict"
	}
	if !found {
		t.Fatal("a chat context with no run id must still export its privacy")
	}
}

func TestClaudeChildSeesItsPrivacyFromTheContext(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	out := filepath.Join(t.TempDir(), "seen")
	bin := filepath.Join(t.TempDir(), "claude-fixture")
	script := "#!/bin/sh\nprintf '%s' \"$COMMANDEM_PRIVACY_MODE\" > '" + out + "'\n" +
		"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"ok\",\"session_id\":\"s\",\"total_cost_usd\":0}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	ctx := WithPrivacy(context.Background(), PrivacyIncognito)
	if _, _, _, err := RunTurn(ctx, t.TempDir(), "x", "plan", "", "", "", 0, false, nil); err != nil {
		t.Fatalf("turn: %v", err)
	}
	if got, _ := os.ReadFile(out); string(got) != "incognito" {
		t.Fatalf("the child saw COMMANDEM_PRIVACY_MODE=%q, want incognito", got)
	}
}
