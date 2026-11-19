package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestAuditMCPPluginCaptureDoesNotExposeCredentialFragments(t *testing.T) {
	for _, tc := range []struct {
		name, stream, tail, fragment string
		failed                       bool
	}{
		{"stdout", "", "AKIA" + strings.Repeat("A", 16), "AKIAAAAA", false},
		{"stderr", " >&2", "ghp_" + strings.Repeat("a", 36), "ghp_aaaa", true},
		{"private-key", " >&2", "-----BEGIN RSA " + "PRIVATE KEY-----\n" + strings.Repeat("encoded-fixture\n", 10000), "encoded-fixture", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
			t.Setenv("COMMANDEM_NO_REDACT", "")
			if err := os.MkdirAll(pluginDir(), 0700); err != nil {
				t.Fatal(err)
			}
			data := filepath.Join(home, "output")
			prefix := strings.Repeat("x", mcpPluginOutputCap-12) + "\n"
			if tc.name == "private-key" {
				prefix = "safe\n"
			}
			if err := os.WriteFile(data, []byte(prefix+tc.tail), 0600); err != nil {
				t.Fatal(err)
			}
			script := "#!/bin/sh\ncat '" + data + "'" + tc.stream + "\n"
			if tc.failed {
				script += "exit 1\n"
			}
			if err := os.WriteFile(filepath.Join(pluginDir(), pluginPrefix+"boundary-audit"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			if err := support.MutatePreferences(func(p *support.Preferences) error { p.MCPPlugins = "boundary-audit"; return nil }); err != nil {
				t.Fatal(err)
			}
			res, handled := mcpDispatchPluginTool("plugin_boundary-audit", nil)
			if !handled || res.IsError != tc.failed {
				t.Fatal("owned producer did not reach expected plugin result")
			}
			text := mcpResultText(res)
			if strings.Contains(text, tc.fragment) {
				t.Error("MCP capture exposed credential fragment")
			}
			if !strings.Contains(text, "truncated") {
				t.Error("capture truncation not disclosed")
			}
		})
	}
}
