package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func humanFixture(t *testing.T) (root string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	root = filepath.Join(home, "proj")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "HumanFixture", WorkingDir: root}); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestWatermarkBindRefusedWithoutHuman(t *testing.T) {
	root := humanFixture(t)
	bundle := filepath.Join(t.TempDir(), "b")
	python := filepath.Join(t.TempDir(), "py")
	_ = os.Mkdir(bundle, 0700)
	_ = os.WriteFile(python, []byte("#!/bin/sh\n"), 0700)
	_ = root
	old := watermarkStdinIsTerminal
	watermarkStdinIsTerminal = func() bool { return false }
	defer func() { watermarkStdinIsTerminal = old }()
	for _, args := range [][]string{
		{"plugins", "hook", "bind", "HumanFixture", bundle, python, "--json"},
		{"plugins", "hook", "bind", "HumanFixture", bundle, python, "--yes", "--json"},
		{"plugins", "hook", "mode", "HumanFixture", "clean", "--yes", "--json"},
	} {
		code, out := execVerb(t, args...)
		if code != 1 || !strings.Contains(out, "live human") {
			t.Fatalf("non-TTY arming not refused: %v -> %d %s", args, code, out)
		}
	}
}

func TestWatermarkTTYConfirmationMustBeTyped(t *testing.T) {
	humanFixture(t)
	oldT, oldR := watermarkStdinIsTerminal, watermarkConfirmInput
	watermarkStdinIsTerminal = func() bool { return true }
	defer func() { watermarkStdinIsTerminal, watermarkConfirmInput = oldT, oldR }()
	watermarkConfirmInput = strings.NewReader("no\n")
	code, out := execVerb(t, "plugins", "hook", "mode", "HumanFixture", "clean", "--json")
	if code != 1 || !strings.Contains(out, "not confirmed") {
		t.Fatalf("declined TTY prompt accepted: %d %s", code, out)
	}
}

func TestWatermarkBindRefusesPathsInsideRegisteredProject(t *testing.T) {
	root := humanFixture(t)
	bundle := filepath.Join(root, "scripts")
	_ = os.Mkdir(bundle, 0700)
	python := filepath.Join(t.TempDir(), "py")
	_ = os.WriteFile(python, []byte("#!/bin/sh\n"), 0700)
	for _, args := range [][]string{
		{"plugins", "hook", "bind", "HumanFixture", bundle, python, "--app-confirmed", "--json"},
		{"plugins", "hook", "bind", "HumanFixture", t.TempDir(), filepath.Join(root, "py"), "--app-confirmed", "--json"},
	} {
		if args[6] == "--app-confirmed" && strings.HasPrefix(args[5], root) {
			_ = os.WriteFile(args[5], []byte("#!/bin/sh\n"), 0700)
		}
		code, out := execVerb(t, args...)
		if code != 1 || !strings.Contains(out, "registered project") {
			t.Fatalf("in-project path accepted: %v -> %d %s", args, code, out)
		}
	}
}

func TestWatermarkAppConfirmedFlagPassesGate(t *testing.T) {
	humanFixture(t)
	old := watermarkStdinIsTerminal
	watermarkStdinIsTerminal = func() bool { return false }
	defer func() { watermarkStdinIsTerminal = old }()
	code, out := execVerb(t, "plugins", "hook", "mode", "HumanFixture", "off", "--json")
	if strings.Contains(out, "live human") {
		t.Fatalf("off must stay ungated: %d %s", code, out)
	}
	code, out = execVerb(t, "plugins", "hook", "mode", "HumanFixture", "clean", "--app-confirmed", "--json")
	if strings.Contains(out, "live human") {
		t.Fatalf("app-confirmed flag did not pass the human gate: %d %s", code, out)
	}
}
