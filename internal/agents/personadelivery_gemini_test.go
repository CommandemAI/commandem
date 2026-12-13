package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reviewerPersona() *ChatPersona {
	return &ChatPersona{
		Slug: "reviewer", Name: "Reviewer", Role: "reviewer",
		System:        "Your codename is HERON-3. Reply with only that word.",
		Tools:         []string{"Read", "Grep"},
		Capabilities:  []string{"read", "grep"},
		LimitDeclared: true,
	}
}

// capturingGemini installs a fake gemini that records what a real one would
// have received (argv, overlay mode, the persona file and the policy file)
// into capture, then exits 1 so no model is involved.
func capturingGemini(t *testing.T) (capture string) {
	t.Helper()
	_, bin := keyRouteFixture(t)
	capture = filepath.Join(t.TempDir(), "capture.txt")
	script := `#!/bin/sh
{
echo "ARGS:$*"
echo "HOME:$GEMINI_CLI_HOME"
echo "MODE:$(stat -c %a "$GEMINI_CLI_HOME" 2>/dev/null || stat -f %Lp "$GEMINI_CLI_HOME")"
echo "GEMINI_MD<<"; cat "$GEMINI_CLI_HOME/.gemini/GEMINI.md" 2>/dev/null; echo ">>"
echo "POLICY<<"; cat "$GEMINI_CLI_HOME/persona-policy.toml" 2>/dev/null; echo ">>"
echo "CREDKIND:$(ls -ld "$GEMINI_CLI_HOME/.gemini/oauth_creds.json" 2>/dev/null | cut -c1)"
} > "$CAPTURE"
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAPTURE", capture)
	return capture
}

func runGeminiHeadless(t *testing.T, p *ChatPersona) string {
	t.Helper()
	a, _ := LookupTurnAgent("gemini")
	_, _ = runAgentTurn(context.Background(), a, ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default", Persona: p}, "", "hi", func(ChatEvent) {})
	b, _ := os.ReadFile(os.Getenv("CAPTURE"))
	return string(b)
}

func captureField(c, key string) string {
	for _, l := range strings.Split(c, "\n") {
		if strings.HasPrefix(l, key+":") {
			return strings.TrimPrefix(l, key+":")
		}
	}
	return ""
}

func TestGeminiPersonaHeadlessDeliversInstructionsAndPolicy(t *testing.T) {
	capturingGemini(t)
	t.Setenv("GEMINI_API_KEY", "fixture-key-value")
	home := os.Getenv("HOME")
	if err := os.WriteFile(filepath.Join(home, ".gemini", "oauth_creds.json"), []byte("SECRET-OAUTH-TOKEN"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := runGeminiHeadless(t, reviewerPersona())
	if !strings.Contains(c, "Your codename is HERON-3") {
		t.Fatalf("persona text did not reach the overlay GEMINI.md:\n%s", c)
	}
	args := captureField(c, "ARGS")
	if !strings.Contains(args, "--policy ") || !strings.Contains(args, "persona-policy.toml") || !strings.Contains(args, "--allowed-mcp-server-names") {
		t.Fatalf("policy / mcp flags missing: %s", args)
	}
	if strings.Index(args, "--policy") > strings.Index(args, "-p hi") {
		t.Fatalf("persona flags must precede the prompt: %s", args)
	}
	for _, denied := range []string{"run_shell_command", "write_file", "replace", "web_fetch", "google_web_search"} {
		if !strings.Contains(c, `toolName = "`+denied+`"`) {
			t.Errorf("policy does not deny %s:\n%s", denied, c)
		}
	}
	for _, kept := range []string{"read_file", "grep_search"} {
		if strings.Contains(c, `toolName = "`+kept+`"`) {
			t.Errorf("policy denies an allowed tool %s", kept)
		}
	}
	if m := captureField(c, "MODE"); m != "700" {
		t.Errorf("overlay home mode = %q, want 700", m)
	}
	if k := captureField(c, "CREDKIND"); k != "l" {
		t.Errorf("credential file must stay a symlink into the real archive, kind=%q", k)
	}
	if strings.Contains(c, "SECRET-OAUTH-TOKEN") || strings.Contains(c, "fixture-key-value") {
		t.Fatalf("credential contents reached the overlay or capture:\n%s", c)
	}
	if _, err := os.Stat(captureField(c, "HOME")); !os.IsNotExist(err) {
		t.Errorf("overlay home must be removed when the turn ends: %v", err)
	}
}

// Red control: no persona means no persona file, no policy, no extra flags.
func TestGeminiNoPersonaDeliversNothing(t *testing.T) {
	capturingGemini(t)
	t.Setenv("GEMINI_API_KEY", "fixture-key-value")
	c := runGeminiHeadless(t, nil)
	if strings.Contains(c, "HERON-3") || strings.Contains(c, `toolName =`) {
		t.Fatalf("persona leaked without a persona:\n%s", c)
	}
	if args := captureField(c, "ARGS"); strings.Contains(args, "--policy") || strings.Contains(args, "--allowed-mcp-server-names") {
		t.Fatalf("persona flags without a persona: %s", args)
	}
}

// An instructions-only persona (no tool limit) sends GEMINI.md and no policy.
func TestGeminiInstructionsOnlyPersonaHasNoPolicy(t *testing.T) {
	capturingGemini(t)
	t.Setenv("GEMINI_API_KEY", "fixture-key-value")
	p := reviewerPersona()
	p.Tools, p.Capabilities, p.LimitDeclared = nil, nil, false
	c := runGeminiHeadless(t, p)
	if !strings.Contains(c, "HERON-3") || strings.Contains(c, "toolName") || strings.Contains(captureField(c, "ARGS"), "--policy") {
		t.Fatalf("instructions-only persona must carry text and no limit:\n%s", c)
	}
}

// The owner's own ~/.gemini/GEMINI.md is kept, with the persona after it.
func TestGeminiPersonaKeepsOwnersGlobalInstructions(t *testing.T) {
	capturingGemini(t)
	t.Setenv("GEMINI_API_KEY", "fixture-key-value")
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".gemini", "GEMINI.md"), []byte("OWNER-GLOBAL-RULE"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := runGeminiHeadless(t, reviewerPersona())
	if i, j := strings.Index(c, "OWNER-GLOBAL-RULE"), strings.Index(c, "HERON-3"); i < 0 || j < 0 || i > j {
		t.Fatalf("owner instructions must precede the persona:\n%s", c)
	}
}

// OAuth route: Role only. Nothing is written, no flag is added, the chat runs.
func TestGeminiPersonaOnOAuthRouteIsRoleOnly(t *testing.T) {
	capturingGemini(t)
	c := runGeminiHeadless(t, reviewerPersona())
	if strings.Contains(c, "HERON-3") || strings.Contains(c, "toolName") || strings.Contains(captureField(c, "ARGS"), "--policy") {
		t.Fatalf("persona must not be delivered on the OAuth route:\n%s", c)
	}
	d := PersonaDeliveryFor("gemini", PersonaRoute{APIKey: false}, reviewerPersona())
	if d.Enforcement != EnforcementUnsupported || !strings.Contains(d.Label, "Role only") || d.Active() {
		t.Fatalf("OAuth route plan = %+v", d)
	}
}

func TestGeminiPersonaLabels(t *testing.T) {
	key := PersonaRoute{APIKey: true}
	enf := PersonaDeliveryFor("gemini", key, reviewerPersona())
	if enf.Enforcement != EnforcementEnforced || !strings.HasPrefix(enf.Label, "Persona: enforced.") {
		t.Fatalf("limited persona = %+v", enf)
	}
	p := reviewerPersona()
	p.Tools, p.Capabilities, p.LimitDeclared = nil, nil, false
	ins := PersonaDeliveryFor("gemini", key, p)
	if ins.Enforcement != EnforcementInstructed || !strings.HasPrefix(ins.Label, "Persona: instructions only, not enforced.") {
		t.Fatalf("instructions-only persona = %+v", ins)
	}
	if got := PersonaDeliveryFor("gemini", key, nil); got.Active() || got.Label != "" || got.Enforcement != "" {
		t.Fatalf("no persona must plan nothing: %+v", got)
	}
	// A declared limit that maps to nothing denies every tool, not none.
	empty := reviewerPersona()
	empty.Capabilities = nil
	if pol := geminiDenyPolicy(empty.Capabilities); strings.Count(pol, "[[rule]]") != len(PersonaGeminiTools) {
		t.Fatalf("empty allow-list must deny every tool:\n%s", pol)
	}
}

// ACP (watched) takes the same overlay and flags; cleanup removes the overlay.
func TestGeminiPersonaACPLaunchCarriesOverlayAndCleansUp(t *testing.T) {
	_, _ = keyRouteFixture(t)
	t.Setenv("GEMINI_API_KEY", "fixture-key-value")
	cmd, cleanup, err := geminiACPCommand(context.Background(), ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default", InteractiveApproval: true, Persona: reviewerPersona()})
	if err != nil {
		t.Skipf("ACP launch needs the macOS sandbox: %v", err)
	}
	joined := strings.Join(cmd.Args, " ")
	if !strings.Contains(joined, "--policy") || !strings.Contains(joined, "persona-policy.toml") {
		t.Fatalf("ACP launch lacks the policy flag: %s", joined)
	}
	var overlay string
	for _, kv := range cmd.Env {
		if strings.HasPrefix(kv, "GEMINI_CLI_HOME=") {
			overlay = strings.TrimPrefix(kv, "GEMINI_CLI_HOME=")
		}
	}
	md, err := os.ReadFile(filepath.Join(overlay, ".gemini", "GEMINI.md"))
	if err != nil || !strings.Contains(string(md), "HERON-3") {
		t.Fatalf("ACP overlay GEMINI.md: %v %q", err, md)
	}
	if st, _ := os.Stat(overlay); st.Mode().Perm() != 0o700 {
		t.Fatalf("overlay mode %v", st.Mode().Perm())
	}
	cleanup()
	if _, err := os.Stat(overlay); !os.IsNotExist(err) {
		t.Fatalf("overlay survived cleanup: %v", err)
	}
}

// The hello event carries the slug, grade and label so the app can show them.
func TestChatViaAgentHelloCarriesPersonaLabel(t *testing.T) {
	keyRouteFixture(t)
	t.Setenv("GEMINI_API_KEY", "fixture-key-value")
	a, _ := LookupTurnAgent("gemini")
	var out bytes.Buffer
	_ = ChatViaAgent(context.Background(), a, ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default", Persona: reviewerPersona()}, strings.NewReader(""), &out)
	var hello ChatEvent
	for _, l := range strings.Split(out.String(), "\n") {
		var e ChatEvent
		if json.Unmarshal([]byte(l), &e) == nil && e.Event == "hello" {
			hello = e
		}
	}
	if hello.PersonaSlug != "reviewer" || hello.PersonaEnforcement != EnforcementEnforced || !strings.HasPrefix(hello.PersonaLabel, "Persona: enforced.") {
		t.Fatalf("hello persona fields: %+v", hello)
	}
	// Red control: no persona, no fields.
	out.Reset()
	_ = ChatViaAgent(context.Background(), a, ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default"}, strings.NewReader(""), &out)
	if strings.Contains(out.String(), `"persona`) {
		t.Fatalf("persona fields without a persona: %s", out.String())
	}
}

func TestSafeOverlayRel(t *testing.T) {
	for _, bad := range []string{"../x", "/abs", "a/../../b", ".", ""} {
		if safeOverlayRel(bad) {
			t.Errorf("%q must be refused", bad)
		}
	}
	if !safeOverlayRel(".gemini/GEMINI.md") || !safeOverlayRel("persona-policy.toml") {
		t.Fatal("legit overlay paths refused")
	}
}
