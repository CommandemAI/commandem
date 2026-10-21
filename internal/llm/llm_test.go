package llm

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func TestResolve(t *testing.T) {
	cases := []struct {
		model   string
		want    string
		wantErr bool
	}{
		{"", "claude", false},
		{"claude", "claude", false},
		{"CLAUDE", "claude", false}, // case-insensitive
		{"gemini", "gemini", false},
		{"openai", "openai", false},
		{"antigravity", "antigravity", false},
		{"bogus", "", true},
	}
	for _, c := range cases {
		p, err := Resolve(c.model)
		if (err != nil) != c.wantErr {
			t.Errorf("Resolve(%q) err=%v, wantErr=%v", c.model, err, c.wantErr)
			continue
		}
		if !c.wantErr && p.Name() != c.want {
			t.Errorf("Resolve(%q).Name = %q, want %q", c.model, p.Name(), c.want)
		}
	}
}

func TestResolveConfiguredCapabilities(t *testing.T) {
	for _, tc := range []struct {
		agent string
		opts  QueryOptions
		ok    bool
	}{
		{"claude", QueryOptions{Model: "haiku", Effort: "low", Thinking: "on"}, true},
		{"claude", QueryOptions{Thinking: "off"}, true},
		{"codex", QueryOptions{Model: "gpt-6-astra", Effort: "xhigh", Thinking: "detailed"}, true},
		{"antigravity", QueryOptions{Model: "gemini-3-pro", Effort: "high"}, true},
		{"gemini", QueryOptions{Model: "gemini-flash-latest"}, true},
		{"local", QueryOptions{Model: "qwen3"}, true},
		{"gemini", QueryOptions{Effort: "high"}, false},
		{"antigravity", QueryOptions{Thinking: "on"}, false},
		{"apple", QueryOptions{Model: "anything"}, false},
	} {
		p, err := ResolveConfigured(tc.agent, tc.opts)
		if (err == nil) != tc.ok {
			t.Errorf("ResolveConfigured(%q, %+v) = %v, %v; ok=%v", tc.agent, tc.opts, p, err, tc.ok)
		}
	}
}

func TestConfiguredCodexRequiresCLIForReasoningControls(t *testing.T) {
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(t.TempDir(), "missing-codex"))
	t.Setenv("OPENAI_API_KEY", "test-key")
	modelOnly, err := ResolveConfigured("codex", QueryOptions{Model: "gpt-4o"})
	if err != nil || !modelOnly.Available() {
		t.Fatalf("API-backed model-only seat should be available: %v, %v", modelOnly, err)
	}
	reasoning, err := ResolveConfigured("codex", QueryOptions{Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if reasoning.Available() {
		t.Error("API fallback must not claim it can enforce Codex reasoning controls")
	}
}

func TestConfiguredProviderUsesSelectedAccountHome(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	profile, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s' \"$CODEX_HOME\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", bin)
	provider, err := ResolveConfigured("codex", QueryOptions{Account: "work", WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	provider = WithPrivacyContext(provider, QueryOptions{Project: "fixture", WorkingDir: t.TempDir()})
	out, err := provider.Query("profile probe", 8)
	if err != nil {
		t.Fatal(err)
	}
	if out != profile.Home {
		t.Fatalf("selected CODEX_HOME = %q, want %q", out, profile.Home)
	}
}

func TestConfiguredCLIArgs(t *testing.T) {
	claude := strings.Join(claudeQueryArgs("audit", QueryOptions{Model: "haiku", Effort: "low", Thinking: "on"}), " ")
	for _, want := range []string{"--model haiku", "--effort low", `--settings {"alwaysThinkingEnabled":true}`, "audit"} {
		if !strings.Contains(claude, want) {
			t.Errorf("Claude args %q lack %q", claude, want)
		}
	}
	claudeOff := strings.Join(claudeQueryArgs("audit", QueryOptions{Thinking: "off"}), " ")
	if !strings.Contains(claudeOff, `--settings {"alwaysThinkingEnabled":false}`) {
		t.Errorf("Claude thinking=off args = %q", claudeOff)
	}
	codex := strings.Join(codexQueryArgs("audit", QueryOptions{Model: "gpt-6-astra", Effort: "xhigh", Thinking: "on"}), " ")
	for _, want := range []string{"-m gpt-6-astra", "model_reasoning_effort=xhigh", "model_reasoning_summary=detailed", "audit"} {
		if !strings.Contains(codex, want) {
			t.Errorf("Codex args %q lack %q", codex, want)
		}
	}
	off := strings.Join(codexQueryArgs("audit", QueryOptions{Thinking: "off"}), " ")
	if !strings.Contains(off, "model_reasoning_summary=none") {
		t.Errorf("Codex thinking=off args = %q", off)
	}
	gemini := strings.Join(geminiCLIArgsModel("audit", "gemini-3-pro"), " ")
	if !strings.Contains(gemini, "--model gemini-3-pro") {
		t.Errorf("Gemini args = %q", gemini)
	}
	antigravity := strings.Join(antigravityQueryArgs("audit", QueryOptions{Model: "gemini-3-pro", Effort: "high"}), " ")
	for _, want := range []string{"--mode plan", "--model gemini-3-pro", "--effort high", "-p audit"} {
		if !strings.Contains(antigravity, want) {
			t.Errorf("Antigravity args %q lack %q", antigravity, want)
		}
	}
}

// TestClaudeAndCodexArgvGuardLeadingDashPrompt pins a real bug found via
// Mission 843's live Sonnet sample: a prompt beginning with "-" (SKILL.md
// front matter "---", a markdown list, a diff) is parsed by both the claude
// and codex CLIs as an unrecognized OPTION when it lands as a bare trailing
// positional with no "--" end-of-options marker ahead of it -- e.g. `claude
// -p --output-format text "---\nname: x"` fails with "error: unknown option
// '---\nname: x'"; `claude -p --output-format text -- "<prompt>"` works.
// internal/agents already carries this exact fix (claudeArgs/withStreamJSON's
// "--", added 2026-08-29 because a cross-project memory seed starts with
// "--- REFERENCE: lessons ..."); this pins the SAME fix for the
// internal/llm eval/measure/review/commit provider layer, which lacked it --
// the layer Mission 843's `commandem measure --skill ... --model claude`
// goes through, prepending the skill's SKILL.md (front matter "---") as the
// with-arm prompt.
func TestClaudeAndCodexArgvGuardLeadingDashPrompt(t *testing.T) {
	const dashPrompt = "---\nname: a-skill\n---\nbody text"
	cases := []struct {
		name string
		args []string
	}{
		{"claudeQueryArgs", claudeQueryArgs(dashPrompt, QueryOptions{})},
		{"claudeQueryArgsStructured", claudeQueryArgsStructured(dashPrompt, QueryOptions{}, `{"type":"object"}`)},
		{"codexQueryArgs", codexQueryArgs(dashPrompt, QueryOptions{})},
		{"codexQueryArgsStructured", codexQueryArgsStructured(dashPrompt, QueryOptions{}, "/tmp/schema.json")},
	}
	for _, c := range cases {
		n := len(c.args)
		if n < 2 {
			t.Errorf("%s: argv too short to carry a guard: %v", c.name, c.args)
			continue
		}
		if c.args[n-1] != dashPrompt {
			t.Errorf("%s: last arg = %q, want the prompt itself", c.name, c.args[n-1])
			continue
		}
		if c.args[n-2] != "--" {
			t.Errorf("%s: prompt not preceded by a \"--\" end-of-options marker; argv = %v", c.name, c.args)
		}
	}
}

// fakeCLIRejectsUnguardedDashScript returns a POSIX sh script mirroring the
// real claude/codex CLIs' own argv-parsing behavior for THIS bug class only:
// the trailing argument is rejected as an unrecognized option when it starts
// with "-" UNLESS a literal "--" end-of-options marker appeared earlier in
// argv (in which case it is a positional, dash-prefixed or not). It is
// deliberately not a full CLI emulation -- only the one parsing rule this
// bug and fix turn on -- and it spends no quota (no real provider is ever
// contacted when COMMANDEM_CLAUDE_BIN/COMMANDEM_CODEX_BIN pin this script).
func fakeCLIRejectsUnguardedDashScript() string {
	return `#!/bin/sh
# Drain stdin first, as the real CLIs do: the prompt now travels on stdin,
# and a child that exits without reading races os/exec's stdin copy (the
# "input transport incomplete" guard then fires under load).
cat >/dev/null
saw_dashdash=0
last=""
for a in "$@"; do
  if [ "$a" = "--" ]; then
    saw_dashdash=1
  fi
  last="$a"
done
case "$last" in
  -*)
    if [ "$saw_dashdash" = "1" ]; then
      echo "OK"
      exit 0
    fi
    echo "error: unknown option '$last'" >&2
    exit 1
    ;;
  *)
    echo "OK"
    exit 0
    ;;
esac
`
}

func writeFakeDashRejectingCLI(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fake-cli")
	if err := os.WriteFile(bin, []byte(fakeCLIRejectsUnguardedDashScript()), 0700); err != nil {
		t.Fatal(err)
	}
	return bin
}

// TestFakeClaudeCLIRejectsUnguardedLeadingDashPrompt proves the bug end to
// end against a fake binary that mimics the real claude CLI's rejection of
// an unguarded leading-dash positional (RED before the argv fix, GREEN
// after). COMMANDEM_CLAUDE_BIN pins the fake binary ahead of any real claude
// install, the same pattern every other fake-claude-bin test in this repo
// uses, so this spends no quota.
func TestFakeClaudeCLIRejectsUnguardedLeadingDashPrompt(t *testing.T) {
	t.Setenv("COMMANDEM_CLAUDE_BIN", writeFakeDashRejectingCLI(t))
	out, err := queryClaudeConfigured("---\nname: a-skill\n---\nbody", 800, QueryOptions{})
	if err != nil {
		t.Fatalf("queryClaudeConfigured with a leading-dash prompt: %v (argv missing the \"--\" guard)", err)
	}
	if out != "OK" {
		t.Errorf("unexpected output %q", out)
	}
}

// TestFakeCodexCLIRejectsUnguardedLeadingDashPrompt is the same proof for
// the codex CLI path (queryOpenAIConfigured -> codexCLIPath ->
// queryCodexCLIConfigured -> codexQueryArgs). Spends no quota:
// COMMANDEM_CODEX_BIN pins the fake binary ahead of any real codex install.
func TestFakeCodexCLIRejectsUnguardedLeadingDashPrompt(t *testing.T) {
	t.Setenv("COMMANDEM_CODEX_BIN", writeFakeDashRejectingCLI(t))
	out, err := queryOpenAIConfigured("---\nname: a-skill\n---\nbody", 800, QueryOptions{})
	if err != nil {
		t.Fatalf("queryOpenAIConfigured with a leading-dash prompt: %v (argv missing the \"--\" guard)", err)
	}
	if out != "OK" {
		t.Errorf("unexpected output %q", out)
	}
}

func TestCostPerMillionTokens(t *testing.T) {
	for _, name := range []string{"claude", "gemini", "openai"} {
		p, err := Resolve(name)
		if err != nil {
			t.Fatalf("Resolve(%q): %v", name, err)
		}
		if c := p.CostPerMillionTokens(); c <= 0 {
			t.Errorf("%s cost should be positive, got %v", name, c)
		}
	}
}

// fakeProvider demonstrates the payoff of Provider being an interface: a
// verb's --execute path can be exercised against a canned response with no
// CLI/API/token spend. Pin that a fake satisfies the interface.
type fakeProvider struct {
	name      string
	avail     bool
	cost      float64
	resp      string
	queryErr  error
	gotPrompt string
}

func (f *fakeProvider) Name() string                  { return f.name }
func (f *fakeProvider) Available() bool               { return f.avail }
func (f *fakeProvider) CostPerMillionTokens() float64 { return f.cost }
func (f *fakeProvider) Query(prompt string, _ int) (string, error) {
	f.gotPrompt = prompt
	return f.resp, f.queryErr
}

func TestProviderInterfaceIsFakeable(t *testing.T) {
	var p Provider = &fakeProvider{name: "fake", avail: true, cost: 1.0, resp: "canned review"}
	if !p.Available() || p.Name() != "fake" {
		t.Fatal("fake provider should satisfy the interface")
	}
	out, err := p.Query("review this", 100)
	if err != nil || out != "canned review" {
		t.Errorf("fake Query = %q, %v", out, err)
	}
	if got := p.(*fakeProvider).gotPrompt; got != "review this" {
		t.Errorf("fake should capture the prompt, got %q", got)
	}
}

func TestGuardedProviderRefusesBeforeUnderlyingQuery(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	base := &fakeProvider{name: "claude", avail: true, resp: "must not run"}
	provider := WithPrivacyContext(base, QueryOptions{Project: "fixture", WorkingDir: t.TempDir()})
	secret := "AKIA" + strings.Repeat("6", 16)
	_, err := provider.Query("token="+secret, 100)
	if err == nil || !strings.Contains(err.Error(), "privacy gate blocked launch") {
		t.Fatalf("expected privacy refusal, got %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("privacy refusal leaked matched value")
	}
	if base.gotPrompt != "" {
		t.Fatalf("underlying provider received refused prompt: %q", base.gotPrompt)
	}
}

// The response parsers are pure JSON extractors -- the part of the provider
// logic testable without shelling a real CLI/API.
func TestParseResponses(t *testing.T) {
	g, err := parseGeminiResponse([]byte(`{"candidates":[{"content":{"parts":[{"text":" hi "}]}}]}`))
	if err != nil || g != "hi" {
		t.Errorf("parseGeminiResponse = %q, %v; want \"hi\"", g, err)
	}
	if _, err := parseGeminiResponse([]byte(`{"candidates":[]}`)); err == nil {
		t.Error("empty gemini candidates should error")
	}
	o, err := parseOpenAIResponse([]byte(`{"choices":[{"message":{"content":" yo "}}]}`))
	if err != nil || o != "yo" {
		t.Errorf("parseOpenAIResponse = %q, %v; want \"yo\"", o, err)
	}
	if _, err := parseOpenAIResponse([]byte(`{"choices":[]}`)); err == nil {
		t.Error("empty openai choices should error")
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("hello", 10); got != "hello" {
		t.Errorf("truncate short = %q", got)
	}
	if got := truncate("hello world", 5); got != "hello..." {
		t.Errorf("truncate long = %q", got)
	}
}

func TestResolveLocal(t *testing.T) {
	p, err := Resolve("local")
	if err != nil || p.Name() != "local" {
		t.Fatalf("Resolve(local) = %v, %v; want a local provider", p, err)
	}
}

// The local provider is the round-trip leg ("...to a local model then back to
// claude") -- it must be in Models() and gate on COMMANDEM_LOCAL_LLM_URL.
func TestLocalProviderAvailability(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	if (localProvider{}).Available() {
		t.Error("local should be unavailable with no COMMANDEM_LOCAL_LLM_URL")
	}
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434/v1")
	if !(localProvider{}).Available() {
		t.Error("local should be available once COMMANDEM_LOCAL_LLM_URL is set")
	}
}

func TestModelsAllResolve(t *testing.T) {
	var hasLocal bool
	for _, m := range Models() {
		if _, err := Resolve(m); err != nil {
			t.Errorf("Models() entry %q does not Resolve: %v", m, err)
		}
		if m == "local" {
			hasLocal = true
		}
	}
	if !hasLocal {
		t.Error("Models() must include the local provider")
	}
}

// SelfCheck(false) is the no-spend availability scan: one status per provider,
// never live, and honoring config (local off without a URL). It must not make
// any network/CLI call -- only Available() checks.
func TestSelfCheckAvailabilityOnly(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	st := SelfCheck(false)
	if len(st) != len(Models()) {
		t.Fatalf("SelfCheck returned %d statuses, want %d", len(st), len(Models()))
	}
	for _, s := range st {
		if s.Live {
			t.Errorf("%s: live must be false in availability-only mode", s.Name)
		}
		if s.Name == "local" && s.Available {
			t.Error("local must be unavailable with no COMMANDEM_LOCAL_LLM_URL")
		}
	}
}

// TestRoutePolicy exercises the routing policy with injected fakes so the
// decision is independent of which real CLIs happen to be installed.
func TestRoutePolicy(t *testing.T) {
	saved := resolveForRoute
	t.Cleanup(func() { resolveForRoute = saved })

	avail := map[string]*fakeProvider{
		"claude": {name: "claude", avail: true, cost: 3.0},
		"openai": {name: "openai", avail: true, cost: 2.5},
		"gemini": {name: "gemini", avail: true, cost: 0.10},
		"local":  {name: "local", avail: false, cost: 0.0},
	}
	resolveForRoute = func(name string) (Provider, error) {
		if p, ok := avail[name]; ok {
			return p, nil
		}
		return nil, errTest
	}

	// Quality-first -> claude (strongest available).
	if p, _, err := Route(RoutePref{Quality: "high"}); err != nil || p.Name() != "claude" {
		t.Errorf("high -> %v (err %v), want claude", name(p), err)
	}
	// Cost-first -> gemini (cheapest available).
	if p, _, err := Route(RoutePref{Quality: "low"}); err != nil || p.Name() != "gemini" {
		t.Errorf("low -> %v (err %v), want gemini", name(p), err)
	}
	// Max-cost cap below claude/openai -> gemini.
	if p, _, err := Route(RoutePref{Quality: "high", MaxCost: 1.0}); err != nil || p.Name() != "gemini" {
		t.Errorf("high w/ maxcost 1.0 -> %v, want gemini", name(p))
	}
	// Local required but unconfigured -> error.
	if _, _, err := Route(RoutePref{Local: true}); err == nil {
		t.Error("local required + unavailable should error")
	}
	// Claude unavailable -> falls to openai under quality-first.
	avail["claude"].avail = false
	if p, _, err := Route(RoutePref{Quality: "high"}); err != nil || p.Name() != "openai" {
		t.Errorf("high w/o claude -> %v, want openai", name(p))
	}
}

func name(p Provider) string {
	if p == nil {
		return "<nil>"
	}
	return p.Name()
}

var errTest = errors.New("unknown")

// TestGeminiCLIArgs locks the headless invocation: the prompt must be the VALUE
// of -p (not a trailing positional), and there must be NO --max-tokens flag
// (the gemini CLI rejects it, which silently broke the whole CLI path).
func TestGeminiCLIArgs(t *testing.T) {
	args := geminiCLIArgs("hello world")
	joined := ""
	for _, a := range args {
		joined += a + " "
	}
	if strings.Contains(joined, "max-tokens") {
		t.Errorf("gemini argv must not pass --max-tokens (the CLI rejects it): %v", args)
	}
	// -p must be immediately followed by the prompt (its value), not a flag.
	for i, a := range args {
		if a == "-p" {
			if i+1 >= len(args) || args[i+1] != "hello world" {
				t.Errorf("-p must be followed by the prompt value; got %v", args)
			}
		}
	}
}
