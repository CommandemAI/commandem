package agentcli

import (
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/acpagent"
)

func TestResolvePriority(t *testing.T) {
	cases := []struct {
		name      string
		flag      string
		toml      string
		want      string
		wantError bool
	}{
		{"empty -> default claude", "", "", "claude", false},
		{"flag wins", "codex", "", "codex", false},
		{"toml when no flag", "", "gemini", "gemini", false},
		{"flag beats toml", "codex", "gemini", "codex", false},
		{"toml when flag empty (whitespace)", "  ", "aider", "aider", false},
		{"case-insensitive", "CoDeX", "", "codex", false},
		{"unknown flag errors", "bogus", "", "", true},
		{"unknown toml errors", "", "nope", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, err := Resolve(c.flag, c.toml)
			if (err != nil) != c.wantError {
				t.Fatalf("Resolve(%q,%q) err=%v, wantError=%v", c.flag, c.toml, err, c.wantError)
			}
			if !c.wantError && a.Name != c.want {
				t.Errorf("Resolve(%q,%q).Name = %q, want %q", c.flag, c.toml, a.Name, c.want)
			}
		})
	}
}

func TestResolveWithDefault(t *testing.T) {
	cases := []struct {
		name          string
		flag, toml    string
		globalDefault string
		want          string
		wantError     bool
	}{
		{"global used when flag+toml empty", "", "", "codex", "codex", false},
		{"toml beats global", "", "gemini", "codex", "gemini", false},
		{"flag beats global", "aider", "", "codex", "aider", false},
		{"flag beats toml AND global", "aider", "gemini", "codex", "aider", false},
		{"unknown GLOBAL falls back to built-in, no error", "", "", "bogus", DefaultAgent, false},
		{"empty everything -> built-in", "", "", "", DefaultAgent, false},
		// A typo the user JUST typed (flag/toml) must still fail loudly.
		{"unknown flag still errors despite valid global", "bogus", "", "codex", "", true},
		{"unknown toml still errors despite valid global", "", "nope", "codex", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, err := ResolveWithDefault(c.flag, c.toml, c.globalDefault)
			if (err != nil) != c.wantError {
				t.Fatalf("ResolveWithDefault(%q,%q,%q) err=%v, wantError=%v",
					c.flag, c.toml, c.globalDefault, err, c.wantError)
			}
			if !c.wantError && a.Name != c.want {
				t.Errorf("ResolveWithDefault(%q,%q,%q).Name = %q, want %q",
					c.flag, c.toml, c.globalDefault, a.Name, c.want)
			}
		})
	}
}

func TestLookup(t *testing.T) {
	for _, name := range Names() {
		if _, ok := Lookup(name); !ok {
			t.Errorf("Lookup(%q) should succeed for a registered agent", name)
		}
	}
	if _, ok := Lookup("CLAUDE"); !ok {
		t.Error("Lookup should be case-insensitive")
	}
	if _, ok := Lookup("ghost"); ok {
		t.Error("Lookup of an unknown agent should fail")
	}
}

func TestDefaultIsRegistered(t *testing.T) {
	if _, ok := Lookup(DefaultAgent); !ok {
		t.Fatalf("DefaultAgent %q must be in the registry", DefaultAgent)
	}
}

func TestLaunchCommand(t *testing.T) {
	plain := Agent{Bin: "codex"}
	if got := plain.LaunchCommand(); got != "codex" {
		t.Errorf("LaunchCommand (no args) = %q, want codex", got)
	}
	withArgs := Agent{Bin: "aider", Args: []string{"--no-auto-commits"}}
	if got := withArgs.LaunchCommand(); got != "aider --no-auto-commits" {
		t.Errorf("LaunchCommand (args) = %q", got)
	}
}

func TestUnknownAgentErrorListsKnown(t *testing.T) {
	_, err := Resolve("xyz", "")
	if err == nil {
		t.Fatal("expected an error for an unknown agent")
	}
	// The message must name the valid options so a typo is self-correcting.
	for _, want := range []string{"claude", "codex", "gemini"} {
		if !contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err.Error(), want)
		}
	}
}

// TestLookupResolvesDeclaredACPProfile is the `open --agent acp:<name>`
// routing fix (docs/acp-agents.md's "Deferred" section, now closed): a
// profile saved via `commandem acp add` / acpagent.Save must resolve through
// the SAME agentcli.Lookup/ResolveWithDefault precedence chain every other
// agent name uses, with zero acp-specific code in `open` itself.
func TestLookupResolvesDeclaredACPProfile(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	p := acpagent.Profile{
		Name: "mycli", Label: "My CLI", Command: "/usr/local/bin/mycli",
		Args: []string{"--acp", "--flag"}, Sandbox: acpagent.SandboxNone,
	}
	if err := acpagent.Save(p); err != nil {
		t.Fatal(err)
	}

	a, ok := Lookup("acp:mycli")
	if !ok {
		t.Fatal("Lookup(\"acp:mycli\") should resolve a declared profile")
	}
	if a.Name != "acp:mycli" || a.Bin != "/usr/local/bin/mycli" {
		t.Errorf("Lookup(\"acp:mycli\") = %+v", a)
	}
	if got := a.LaunchCommand(); got != "/usr/local/bin/mycli --acp --flag" {
		t.Errorf("LaunchCommand() = %q", got)
	}

	// Case-insensitive, like every other routing id.
	if _, ok := Lookup("ACP:mycli"); !ok {
		t.Error("Lookup should be case-insensitive for acp: routing ids")
	}

	// An undeclared profile is a plain "not found", not an error/panic.
	if _, ok := Lookup("acp:ghost"); ok {
		t.Error("Lookup of an undeclared acp profile should fail")
	}

	// Flows through ResolveWithDefault's normal precedence (flag wins).
	resolved, err := ResolveWithDefault("acp:mycli", "codex", "gemini")
	if err != nil || resolved.Name != "acp:mycli" {
		t.Fatalf("ResolveWithDefault with an acp: flag = %+v, %v", resolved, err)
	}

	// An unregistered acp: name given EXPLICITLY (flag) still errors loudly,
	// the same "a typo you just typed must fail" contract ResolveWithDefault
	// already holds for every other agent name.
	if _, err := ResolveWithDefault("acp:ghost", "", ""); err == nil {
		t.Error("ResolveWithDefault with an undeclared acp: flag should error")
	}
}

// TestGrokRegistrationIsSupportedAndDelegatesPath pins that the registry
// entry no longer reads as experimental (owner, 2026-12-10: Grok is not a
// preview agent; Mission m-0dbd288f originally required the label), and that
// Path() resolves through grokbin (which honors COMMANDEM_GROK_BIN and
// the ~/.local/bin fallback a bare exec.LookPath would miss), not a plain
// PATH lookup.
func TestGrokRegistrationIsSupportedAndDelegatesPath(t *testing.T) {
	a, ok := Lookup("grok")
	if !ok {
		t.Fatal("grok must be a registered agent")
	}
	// Owner, 2026-12-10: Grok is no longer a preview agent; its limits are
	// stated in the known-limitations doc, not as a label suffix.
	if contains(a.Label, "experimental") {
		t.Errorf("grok Label %q must not read as experimental", a.Label)
	}
	if a.Bin != "grok" {
		t.Errorf("grok Bin = %q, want %q", a.Bin, "grok")
	}

	dir := t.TempDir()
	fake := dir + "/grok"
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GROK_BIN", fake)
	if got := a.Path(); got != fake {
		t.Fatalf("grok Path() = %q, want %q (COMMANDEM_GROK_BIN override ignored)", got, fake)
	}
	// Unresolvable: no override, an empty PATH dir, and a fake HOME with no
	// ~/.local/bin/grok -- otherwise grokbin.Path()'s real-machine fallback
	// (this dev box has an actual `grok` at ~/.local/bin/grok) would mask
	// the "not found" case this asserts.
	empty := t.TempDir()
	t.Setenv("COMMANDEM_GROK_BIN", "")
	t.Setenv("PATH", empty)
	t.Setenv("HOME", empty)
	// ...and no system install dirs: /opt/homebrew/bin/grok may be real.
	t.Setenv("COMMANDEM_GROK_FALLBACK_DIRS", "")
	if got := a.Path(); got != "" {
		t.Fatalf("grok Path() = %q, want empty when unresolvable", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// TestMuseRegistrationIsExperimentalAndDelegatesPath pins that Meta Muse is
// dispatchable as an interactive agent, labelled experimental, and resolved
// through musebin so COMMANDEM_MUSE_BIN is honoured.
func TestMuseRegistrationIsExperimentalAndDelegatesPath(t *testing.T) {
	a, ok := Lookup("muse")
	if !ok {
		t.Fatal("muse must be a registered agent")
	}
	if !strings.Contains(a.Label, "experimental") || a.Bin != "muse" || a.LaunchCommand() != "muse" {
		t.Fatalf("registration = %+v", a)
	}
	fake := t.TempDir() + "/muse"
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_MUSE_BIN", fake)
	if got := a.Path(); got != fake {
		t.Fatalf("Path() = %q, want %q", got, fake)
	}
	t.Setenv("COMMANDEM_MUSE_BIN", "")
	t.Setenv("COMMANDEM_MUSE_FALLBACK_DIRS", "")
	t.Setenv("PATH", t.TempDir())
	if got := a.Path(); got != "" {
		t.Fatalf("Path() = %q, want empty when unresolvable", got)
	}
}
