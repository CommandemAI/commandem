package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The plugins -> MCP bridge (phase 294): default-on listing, the manifest
// opt-out honored at BOTH the listing and the call, and execution through
// the hardened runPlugin path with captured output.
func TestMCPPluginBridge(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".config", "commandem", "plugins")
	if err := os.MkdirAll(filepath.Join(dir, "manifests"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A hand-dropped plugin: default-on, labeled unmanaged.
	hello := filepath.Join(dir, "commandem-hello")
	if err := os.WriteFile(hello, []byte("#!/bin/sh\necho hi $1\n"), 0o755); err != nil {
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

	defs := mcpPluginToolDefs()
	names := map[string]string{}
	for _, d := range defs {
		names[d.Name] = d.Description
	}
	if _, ok := names["plugin_hello"]; !ok {
		t.Fatalf("hand-dropped plugin not listed: %v", names)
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

	// Unknown plugin: clean error, not a fallthrough.
	if res, ok := mcpDispatchPluginTool("plugin_nope", nil); !ok || !res.IsError {
		t.Errorf("unknown plugin must error: ok=%v res=%+v", ok, res)
	}
	// Non-plugin names fall through to the builtin dispatch.
	if _, ok := mcpDispatchPluginTool("commandem_status", nil); ok {
		t.Error("builtin name must not be claimed by the plugin dispatcher")
	}
}
