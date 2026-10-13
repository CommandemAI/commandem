package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPluginNameTraversalRefused pins the MCP-audit fix (2026-10-13): a
// plugin name is never a path. filepath.Join cleans lexically, so before the
// fix "x/../../../../evil" resolved to an executable OUTSIDE the plugins dir
// and ran it (unmanaged: full env, no sandbox) via the CLI and the MCP bridge.
func TestPluginNameTraversalRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".config", "commandem", "plugins")
	if err := os.MkdirAll(filepath.Join(dir, "manifests"), 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(home, "ran")
	evil := filepath.Join(home, "evil")
	if err := os.WriteFile(evil, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// plugins/commandem-x/.. cancels, then ../../.. climbs to $HOME.
	traversal := "x/../../../../evil"
	if got := filepath.Join(dir, pluginPrefix+traversal); got != evil {
		t.Fatalf("fixture does not reach the target: %s", got)
	}
	// A manifest-shaped file outside manifests/ must not be read either.
	if err := os.WriteFile(filepath.Join(dir, "m.toml"), []byte("name = \"m\"\nversion = \"9\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if p := findPlugin(traversal); p != "" {
		t.Errorf("findPlugin(%q) = %q, want refusal", traversal, p)
	}
	if m := installedManifest("x/../../m"); m != nil {
		t.Errorf("installedManifest followed a traversal: %+v", m)
	}
	if found, _ := tryPluginDispatch([]string{traversal}); found {
		t.Error("tryPluginDispatch ran a traversal name")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the out-of-directory executable RAN via the CLI dispatch")
	}
	res, ok := mcpDispatchPluginTool(mcpPluginToolPrefix+traversal, nil)
	if !ok || !res.IsError {
		t.Errorf("MCP dispatch of a traversal must error: ok=%v res=%+v", ok, res)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the out-of-directory executable RAN via the MCP bridge")
	}
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, "a..b", "/abs"} {
		if validPluginName(bad) {
			t.Errorf("validPluginName(%q) = true", bad)
		}
	}
	if !validPluginName("hello-world_2") {
		t.Error("an ordinary name was rejected")
	}
}
