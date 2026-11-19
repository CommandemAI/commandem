package main

import (
	"context"
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/spf13/cobra"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCLITrackingInvalidTargetDoesNotProbe(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(home, "calls")
	fake := filepath.Join(bin, "fake")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$CLI_TEST_CALLS\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"claude", "codex", "gemini", "gh"} {
		if err := os.Symlink(fake, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	t.Setenv("CLI_TEST_CALLS", log)
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	t.Setenv("COMMANDEM_CODEX_BIN", fake)
	t.Setenv("COMMANDEM_GEMINI_BIN", fake)
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	cmd := &cobra.Command{}
	for _, name := range []string{"json", "notify", "install", "uninstall", "update", "yes", "dry-run"} {
		cmd.Flags().Bool(name, false, "")
	}
	cmd.Flags().String("interval", "24h", "")
	if got := cmdCLIs(cmd, []string{"not-a-cli"}); got != 2 {
		t.Fatalf("invalid target exit=%d, want2", got)
	}
	calls, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatalf("invalid target executed vendor probes before validation: %q", calls)
	}
}

func TestCLITrackingCaskOwner(t *testing.T) {
	got := detectCLIInstall("copilot", "/opt/homebrew/Caskroom/copilot-cli/1.0.105/copilot", func(path string) bool { return path == "/opt/homebrew/bin/brew" })
	want := []string{"/opt/homebrew/bin/brew", "upgrade", "--cask", "copilot-cli"}
	if got.Method != "brew" || !reflect.DeepEqual(got.Command, want) {
		t.Fatalf("Caskroom owning manager lost: got %s %v", got.Method, got.Command)
	}
}

func TestCLITrackingMissingOwningNPMRefuses(t *testing.T) {
	got := detectCLIInstall("codex", "/private/prefix/lib/node_modules/@openai/codex/bin/codex.js", func(string) bool { return false })
	if got.Method != "unknown" || len(got.Command) != 0 {
		t.Fatalf("missing owning npm fell back to another prefix: %s %v", got.Method, got.Command)
	}
}

func TestCLITrackingUpdatePostProbeNeverSendsModelTurn(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	payload := filepath.Join(home, "lib/node_modules/@openai/codex/bin")
	for _, dir := range []string{bin, payload} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(home, "calls")
	versionFile := filepath.Join(home, "version")
	if err := os.WriteFile(versionFile, []byte("1.2.2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLI_TEST_VERSION", versionFile)
	binary := filepath.Join(payload, "codex.js")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$CLI_TEST_CALLS\"\ncase \"$1\" in --version) read version < \"$CLI_TEST_VERSION\"; printf 'codex-cli %s\\n' \"$version\";; esac\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(binary, filepath.Join(bin, "codex")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "npm"), []byte("#!/bin/sh\nprintf '1.2.3\\n' > \"$CLI_TEST_VERSION\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	t.Setenv("CLI_TEST_CALLS", log)
	t.Setenv("COMMANDEM_CODEX_BIN", binary)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	install := resolveCLIInstall("codex")
	plan := buildCLIUpdatePlan(cliReport{Name: "codex", Installed: "1.2.2", Latest: "1.2.3", Behind: true}, install)
	deps := defaultCLIUpdateDependencies(false)
	// Controlled activity evidence isolates the original no-model-post-probe
	// regression from unrelated real owner processes; the fake manager is real.
	deps.Activity = func(context.Context, cliUpdatePlan) cliupdate.ActivityEvidence {
		return cliupdate.ActivityEvidence{State: cliupdate.ObservedIdle, Coverage: cliupdate.ActivityCoverage{AgentsStore: true, Processes: true}}
	}
	deps.Post = func(ctx context.Context, p cliUpdatePlan) (string, string, string) {
		result := probeCLIInstalledVersion(ctx, p.Name, binary, nil)
		return result.Version, "synthetic_status", ""
	}
	deps.Notify = func(cliUpdateReceipt) error { return nil }
	got := applyCLIUpdate(context.Background(), plan, false, deps)
	if got.State != "updated" {
		t.Fatalf("fake owned update failed: %+v", got)
	}

	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{"exec ok", "-p ", "session/prompt"} {
		if strings.Contains(string(calls), arg) {
			t.Fatalf("post-update verification sent a model turn: %q", calls)
		}
	}
}
