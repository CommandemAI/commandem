package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// The plugins -> MCP bridge (phase 294, hardened by the 2026-10-13 MCP
// audit): marketplace plugins default-on with the manifest opt-out honored at
// BOTH the listing and the call; hand-dropped plugins default-OFF unless named
// in the mcp_plugins pref (also binding the call); execution through the
// hardened runPlugin path with captured, capped, redacted output.
func TestMCPPluginBridge(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_NO_REDACT", "")
	dir := filepath.Join(home, ".config", "commandem", "plugins")
	if err := os.MkdirAll(filepath.Join(dir, "manifests"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A hand-dropped plugin: default-OFF until opted in.
	hello := filepath.Join(dir, "commandem-hello")
	if err := os.WriteFile(hello, []byte("#!/bin/sh\necho hi $1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A hand-dropped plugin that leaks a secret and floods stdout.
	loud := filepath.Join(dir, "commandem-loud")
	// Assembled at runtime so this source never trips the secret-scan hook.
	fakeToken := "gh" + "p_" + "abcdefghijklmnopqrstuvwxyz0123456789"
	loudScript := "#!/bin/sh\necho 'key " + fakeToken + "'\nhead -c 200000 /dev/zero | tr '\\0' x\n"
	if err := os.WriteFile(loud, []byte(loudScript), 0o755); err != nil {
		t.Fatal(err)
	}
	// A plugin whose sidecar opts out of the bridge.
	quiet := filepath.Join(dir, "commandem-quiet")
	if err := os.WriteFile(quiet, []byte("#!/bin/sh\necho never\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "schema = 1\nname = \"quiet\"\nversion = \"1.0\"\ndescription = \"cli only\"\ninterpreter = \"sh\"\nmcp_tool = false\n"
	if err := os.WriteFile(filepath.Join(dir, "manifests", "quiet.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	listed := func() map[string]string {
		names := map[string]string{}
		for _, d := range mcpPluginToolDefs() {
			names[d.Name] = d.Description
		}
		return names
	}

	// Default: NO hand-dropped plugin is a tool, and calling one is refused.
	if names := listed(); len(names) != 0 {
		t.Fatalf("hand-dropped plugins exposed without opt-in: %v", names)
	}
	if res, ok := mcpDispatchPluginTool("plugin_hello", []string{"world"}); !ok || !res.IsError ||
		!strings.Contains(mcpResultText(res), "mcp_plugins") {
		t.Fatalf("calling a non-opted-in hand-dropped plugin must be refused: ok=%v res=%+v", ok, res)
	}

	// Opt in explicitly via the pref.
	if err := support.SavePreferences(support.Preferences{MCPPlugins: "hello, loud"}); err != nil {
		t.Fatal(err)
	}
	names := listed()
	if _, ok := names["plugin_hello"]; !ok {
		t.Fatalf("opted-in hand-dropped plugin not listed: %v", names)
	}
	if !strings.Contains(names["plugin_hello"], "unmanaged") {
		t.Errorf("hand-dropped description must disclose provenance: %q", names["plugin_hello"])
	}
	if _, ok := names["plugin_quiet"]; ok {
		t.Error("mcp_tool=false plugin was listed; the opt-out is dead")
	}

	// The opt-out binds the CALL too (a remembered tool name can't bypass it).
	res, ok := mcpDispatchPluginTool("plugin_quiet", nil)
	if !ok || !res.IsError {
		t.Errorf("calling an opted-out plugin must error: ok=%v res=%+v", ok, res)
	}

	// A real call round-trips captured stdout through the hardened path.
	res, ok = mcpDispatchPluginTool("plugin_hello", []string{"world"})
	if !ok || res.IsError {
		t.Fatalf("plugin call failed: %+v", res)
	}
	if got := mcpResultText(res); !strings.Contains(got, "hi world") {
		t.Errorf("captured output wrong: %q", got)
	}

	// Output is redacted and bounded before it reaches the client.
	res, ok = mcpDispatchPluginTool("plugin_loud", nil)
	if !ok || res.IsError {
		t.Fatalf("loud plugin call failed: %+v", res)
	}
	got := mcpResultText(res)
	if strings.Contains(got, fakeToken) {
		t.Error("plugin stdout secret reached the MCP client unredacted")
	}
	if len(got) > mcpPluginOutputCap+256 || !strings.Contains(got, "truncated") {
		t.Errorf("plugin stdout not capped: %d bytes", len(got))
	}

	// Unknown plugin: clean error, not a fallthrough.
	if res, ok := mcpDispatchPluginTool("plugin_nope", nil); !ok || !res.IsError {
		t.Errorf("unknown plugin must error: ok=%v res=%+v", ok, res)
	}
	// Non-plugin names fall through to the builtin dispatch.
	if _, ok := mcpDispatchPluginTool("commandem_status", nil); ok {
		t.Error("builtin name must not be claimed by the plugin dispatcher")
	}
}
