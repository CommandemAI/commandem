package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/cliupdate"
)

func TestCLIUpdatePluginRefusesEffect(t *testing.T) {
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if refused, code := pluginFleetGate([]string{"clis", "--update", "--yes"}); !refused || code != 1 {
		t.Fatal("plugin can invoke a software update effect")
	}
	if refused, _ := pluginFleetGate([]string{"clis", "--json"}); refused {
		t.Fatal("plugin read-only tracking must remain available")
	}
}

func TestCLIUpdateBusyLeasePreventsManager(t *testing.T) {
	home := t.TempDir()
	support := filepath.Join(home, "support")
	root := filepath.Join(support, "cli-maintenance")
	bin := filepath.Join(home, "bin")
	payload := filepath.Join(home, "lib/node_modules/@openai/codex/bin")
	for _, dir := range []string{root, bin, payload} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	physicalSupport, err := filepath.EvalSymlinks(support)
	if err != nil {
		t.Fatal(err)
	}
	support = physicalSupport
	root = filepath.Join(support, "cli-maintenance")
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(home, "manager-called")
	binary := filepath.Join(payload, "codex.js")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf 'codex-cli 1.2.3\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(binary, filepath.Join(bin, "codex")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "npm"), []byte("#!/bin/sh\nprintf called > \"$CLI_UPDATE_MARKER\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_CODEX_BIN", binary)
	t.Setenv("PATH", bin)
	t.Setenv("CLI_UPDATE_MARKER", marker)
	lease, err := cliupdate.AcquireUpdate(root, "codex")
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	code := runCLIUpdates([]cliReport{{Name: "codex", Installed: "1.2.2", Latest: "1.2.3", Behind: true}}, []string{"codex"}, true, false)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("busy update lease still launched package manager, exit=%d", code)
	}
}
