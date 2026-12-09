package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCLIProbeVersionContracts(t *testing.T) {
	cases := []struct{ agent, output, version string }{
		{"claude", "2.1.10 (Claude Code)\n", "2.1.10"},
		{"codex", "codex-cli 0.160.0\n", "0.160.0"},
		{"gemini", "0.37.0\n", "0.37.0"},
		{"grok", "grok 1.0.70\n", "1.0.70"},
		{"grok", "Grok Build 1.0.70-alpha.1\n", "1.0.70-alpha.1"},
		// grok 1.0.77 appends its build hash.
		{"grok", "grok 1.0.77 (50ca579fa996)\n", "1.0.77"},
		{"grok", "grok 1.0.77 (not a hash)\n", ""},
		{"grok", "grok 1.0.100 (a43f92cc35ed) [stable]\n", "1.0.100"},
		{"grok", "grok 1.0.100 (a43f92cc35ed) [unexpected]", ""},
		{"antigravity", "1.4.11\n", "1.4.11"},
		{"copilot", "GitHub Copilot CLI 1.0.105\n", "1.0.105"},
		// copilot 1.0.109 prints a trailing period and an update hint line.
		{"copilot", "GitHub Copilot CLI 1.0.109.\nRun 'copilot update' to check for updates.\n", "1.0.109"},
		{"copilot", "GitHub Copilot CLI 1.0.109.\nsomething unexpected\n", ""},
		{"aider", "aider v0.86.1\n", "0.86.1"},
		{"goose", "goose 1.51.0\n", "1.51.0"},
		{"gh", "gh version 2.90.0 (2026-10-28)\n", "2.90.0"},
		{"gh", "gh version 2.90.0 (2026-10-28)\nhttps://github.com/cli/cli/releases/tag/v2.90.0\n", "2.90.0"},
		{"gh", "gh version 2.90.0 (2026-10-28)\nhttps://example.invalid/2.90.0\n", ""},
		{"codex", "0.160.0", ""},
		{"grok", "pressly 1.0.70", ""},
		{"goose", "goose version: v3.24.1", ""},
		{"codex", "codex-cli 0.160.0\nunexpected extra stdout", ""},
		{"codex", "error: need version 0.160.0", ""},
		{"unknown", "1.0.0", ""},
	}
	for _, c := range cases {
		t.Run(c.agent+"/"+c.output, func(t *testing.T) {
			if got := parseCLIProbeVersion(c.agent, c.output); got != c.version {
				t.Fatalf("version=%q, want %q", got, c.version)
			}
		})
	}
}

func TestCLIProbeExactArgvAndCommandScopedEnvironment(t *testing.T) {
	t.Setenv("AGY_CLI_DISABLE_AUTO_UPDATE", "false")
	t.Setenv("COPILOT_AUTO_UPDATE", "true")
	t.Setenv("DISABLE_AUTOUPDATER", "0")
	cases := []struct {
		agent       string
		versionArgs []string
		helpArgs    []string
		output      string
	}{
		{"grok", []string{"--no-auto-update", "version"}, []string{"--no-auto-update", "--help"}, "grok 1.0.70\n"},
		{"antigravity", []string{"--version"}, []string{"--help"}, "1.4.11\n"},
		{"copilot", []string{"--version"}, []string{"--help"}, "1.0.105\n"},
	}
	for _, c := range cases {
		t.Run(c.agent, func(t *testing.T) {
			var calls []cliProbeCommand
			run := func(ctx context.Context, command cliProbeCommand, out, errOut io.Writer) error {
				calls = append(calls, command)
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("probe context has no deadline")
				}
				if len(calls) == 1 {
					_, _ = io.WriteString(out, c.output)
				} else {
					help := map[string]string{
						"grok":        "Usage: fixture\n  --no-auto-update Disable updates\n  --output-format <format> Output\n",
						"antigravity": "Usage: fixture\n  --output-format <format> Output\n  --disable-slash-commands Disable expansion\n",
						"copilot":     "Usage: fixture\n  --acp Start ACP\n  --model=MODEL Select model\n",
					}
					_, _ = io.WriteString(out, help[c.agent])
				}
				return nil
			}
			if got := probeCLIInstalledVersion(context.Background(), c.agent, "/private/fake/vendor", run); got.State != "ok" {
				t.Fatalf("version probe: %+v", got)
			}
			if got := probeCLIHelpSmoke(context.Background(), c.agent, "/private/fake/vendor", run); got.State != "ok" {
				t.Fatalf("help probe: %+v", got)
			}
			if len(calls) != 2 || !reflect.DeepEqual(calls[0].Args, c.versionArgs) || !reflect.DeepEqual(calls[1].Args, c.helpArgs) {
				t.Fatalf("unexpected probe argv (call count %d)", len(calls))
			}
			for _, command := range calls {
				if command.Binary != "/private/fake/vendor" {
					t.Fatal("resolved executable replaced")
				}
				for _, want := range []string{"DISABLE_AUTOUPDATER=1", "AGY_CLI_DISABLE_AUTO_UPDATE=true", "COPILOT_AUTO_UPDATE=false"} {
					key, _, _ := strings.Cut(want, "=")
					count := 0
					for _, entry := range command.Env {
						if strings.HasPrefix(entry, key+"=") {
							count++
							if entry != want {
								t.Fatal("wrong auto-update override")
							}
						}
					}
					if count != 1 {
						t.Fatal("auto-update override missing or duplicated")
					}
				}
			}
		})
	}
	if os.Getenv("COPILOT_AUTO_UPDATE") != "true" || os.Getenv("DISABLE_AUTOUPDATER") != "0" || os.Getenv("AGY_CLI_DISABLE_AUTO_UPDATE") != "false" {
		t.Fatal("probe changed parent environment")
	}
}

func TestCLIProbeGooseIdentityOpposites(t *testing.T) {
	cases := []struct{ help, want string }{
		{"Usage: goose [OPTIONS] <COMMAND>\nCommands:\n  configure Configure providers\n  session Sessions\n  recipe Recipes\n", "ok"},
		{"Usage: goose [OPTIONS] COMMAND\nCommands:\n  up Run migrations\n  down Roll back migrations\n", "unknown"},
		{"Usage: goose\n  unconfigured session recipe\n", "unknown"},
	}
	for i, c := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			calls := 0
			run := func(_ context.Context, command cliProbeCommand, out, _ io.Writer) error {
				calls++
				if reflect.DeepEqual(command.Args, []string{"--version"}) {
					_, _ = io.WriteString(out, "goose 1.51.0\n")
				} else if reflect.DeepEqual(command.Args, []string{"--help"}) {
					_, _ = io.WriteString(out, c.help)
				} else {
					t.Fatal("unexpected goose operation")
				}
				return nil
			}
			got := probeCLIInstalledVersion(context.Background(), "goose", "/private/fake/goose", run)
			if got.State != c.want || calls != 2 {
				t.Fatalf("result=%+v calls=%d", got, calls)
			}
			if c.want != "ok" && (got.Version != "" || got.Reason != "identity_mismatch") {
				t.Fatalf("wrong-identity version escaped: %+v", got)
			}
		})
	}
}

func TestCLIProbeRefusalMakesNoProcessCalls(t *testing.T) {
	cases := []struct{ agent, binary, reason string }{
		{"unknown", "/private/fake/vendor", "unknown_agent"},
		{"local", "", "no_standalone_cli"},
		{"codex", "", "not_found"},
		{"codex", "codex", "invalid_executable"},
		{"codex", "/private/fake/\x00vendor", "invalid_executable"},
	}
	for _, c := range cases {
		run := func(context.Context, cliProbeCommand, io.Writer, io.Writer) error {
			t.Fatal("refused request launched a process")
			return nil
		}
		got := probeCLIInstalledVersion(context.Background(), c.agent, c.binary, run)
		if got.State != "unknown" || got.Reason != c.reason || got.Version != "" {
			t.Fatalf("got %+v, want %s", got, c.reason)
		}
	}
}

func TestCLIProbeFailureAndOutputOpposites(t *testing.T) {
	cases := []struct {
		name, stdout, stderr string
		err                  error
		reason               string
	}{
		{"healthy", "codex-cli 0.160.0\n", "", nil, ""},
		{"nonzero even with healthy stdout", "codex-cli 0.160.0\n", "fixture-private-text", errors.New("fixture-private-error"), "process_failed"},
		{"stderr only", "", "codex-cli 0.160.0\n", nil, "unrecognized_version"},
		{"stdout cap", strings.Repeat("x", cliProbeOutputLimit+1), "", nil, "output_limit_exceeded"},
		{"combined cap", strings.Repeat("x", cliProbeOutputLimit), "x", nil, "output_limit_exceeded"},
		{"invalid UTF8", string([]byte{255}), "", nil, "invalid_output"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run := func(_ context.Context, _ cliProbeCommand, out, errOut io.Writer) error {
				_, _ = io.WriteString(out, c.stdout)
				_, _ = io.WriteString(errOut, c.stderr)
				return c.err
			}
			got := probeCLIInstalledVersion(context.Background(), "codex", "/private/fake/vendor", run)
			if got.Reason != c.reason {
				t.Fatalf("got %+v, want reason %s", got, c.reason)
			}
			if c.reason != "" && (got.Version != "" || got.State != "unknown") {
				t.Fatalf("failed evidence became healthy: %+v", got)
			}
			if strings.Contains(fmt.Sprint(got), "fixture-private") {
				t.Fatal("raw probe error/output exposed")
			}
		})
	}
}

func TestCLIProbeHelpUnknownOpposites(t *testing.T) {
	for _, c := range []struct{ output, reason string }{{"", "empty_help"}, {"version 1.0.0", "unrecognized_help"}, {"Usage: fixture\nOptions:\n  --help\n", "help_contract_mismatch"}, {"Usage: fixture\nOptions:\n  --acp Start ACP\n  --model=MODEL Model\n", ""}} {
		run := func(_ context.Context, _ cliProbeCommand, out, _ io.Writer) error {
			_, _ = io.WriteString(out, c.output)
			return nil
		}
		if got := probeCLIHelpSmoke(context.Background(), "copilot", "/private/fake/vendor", run); got.Reason != c.reason {
			t.Fatalf("got %+v, want %s", got, c.reason)
		}
	}
}

func TestCLIProbeHelpRequiresVerifiedContract(t *testing.T) {
	contracts := []struct {
		agent string
		rows  []string
	}{
		{"claude", []string{"  --input-format <format> Input format", "  --output-format <format> Output format"}},
		{"codex", []string{"  app-server Run app server", "  login Manage login"}},
		{"gemini", []string{"  -m, --model <model> Model", "  -o, --output-format <format> Output format"}},
		{"grok", []string{"  --no-auto-update Disable updates", "  --output-format <format> Output format"}},
		{"copilot", []string{"  --acp Start ACP server", "  --model=MODEL Set model"}},
		{"antigravity", []string{"  --output-format <format> Output format", "  --disable-slash-commands Disable slash commands"}},
		{"aider", []string{"  --model MODEL Model", "  --message COMMAND, --msg COMMAND, -m COMMAND Message"}},
		{"gh", []string{"  auth: Authenticate", "  repo: Repositories", "  release: Releases"}},
	}
	for _, contract := range contracts {
		t.Run(contract.agent, func(t *testing.T) {
			check := func(t *testing.T, rows []string, want string) {
				t.Helper()
				runner := func(_ context.Context, cmd cliProbeCommand, out, _ io.Writer) error {
					wantArgs := []string{"--help"}
					if contract.agent == "grok" {
						wantArgs = []string{"--no-auto-update", "--help"}
					}
					if !reflect.DeepEqual(cmd.Args, wantArgs) {
						t.Fatal("help smoke requested something other than help")
					}
					_, _ = io.WriteString(out, "Usage: fixture [options]\nCommands:\nOptions:\n"+strings.Join(rows, "\n")+"\n")
					return nil
				}
				got := probeCLIHelpSmoke(context.Background(), contract.agent, "/private/fake/vendor", runner)
				if got.State != want || (want == "unknown" && got.Reason != "help_contract_mismatch") {
					t.Fatalf("help result=%+v want=%s", got, want)
				}
			}
			t.Run("healthy", func(t *testing.T) { check(t, contract.rows, "ok") })
			t.Run("generic_header", func(t *testing.T) { check(t, nil, "unknown") })
			for i := range contract.rows {
				t.Run(fmt.Sprintf("missing_%d", i), func(t *testing.T) {
					rows := append([]string(nil), contract.rows...)
					rows = append(rows[:i], rows[i+1:]...)
					check(t, rows, "unknown")
				})
			}
		})
	}
}

func TestCLIProbeHelpRejectsSubstringAndProseDecoys(t *testing.T) {
	for _, rows := range [][]string{
		{"  --input-format-extra More", "  --output-format-extra More"},
		{"  This tool has --input-format and --output-format somewhere in prose."},
		{"  -x, --input-format-extra More", "  -y, --output-format-extra More"},
	} {
		run := func(_ context.Context, _ cliProbeCommand, out, _ io.Writer) error {
			_, _ = io.WriteString(out, "Usage: fixture\nOptions:\n"+strings.Join(rows, "\n")+"\n")
			return nil
		}
		if got := probeCLIHelpSmoke(context.Background(), "claude", "/private/fake/vendor", run); got.State != "unknown" || got.Reason != "help_contract_mismatch" {
			t.Fatalf("decoy help became healthy: %+v", got)
		}
	}
}

func TestCLIProbeConcurrentCombinedCap(t *testing.T) {
	run := func(_ context.Context, _ cliProbeCommand, out, errOut io.Writer) error {
		var wg sync.WaitGroup
		for _, writer := range []io.Writer{out, errOut} {
			wg.Add(1)
			go func(w io.Writer) {
				defer wg.Done()
				_, _ = io.WriteString(w, strings.Repeat("x", cliProbeOutputLimit/2+1))
			}(writer)
		}
		wg.Wait()
		return nil
	}
	if got := probeCLIInstalledVersion(context.Background(), "codex", "/private/fake/vendor", run); got.Reason != "output_limit_exceeded" {
		t.Fatalf("got %+v", got)
	}
}

func TestCLIProbeExactOutputCapIsAdmitted(t *testing.T) {
	run := func(_ context.Context, _ cliProbeCommand, out, _ io.Writer) error {
		_, err := io.WriteString(out, strings.Repeat("x", cliProbeOutputLimit))
		return err
	}
	out, reason := runCLIProbe(context.Background(), cliProbeCommand{Binary: "/private/fake/vendor"}, run)
	if reason != "" || len(out) != cliProbeOutputLimit {
		t.Fatalf("boundary output length=%d reason=%s", len(out), reason)
	}
}

func TestCLIProbeActualOwnedHelperProcess(t *testing.T) {
	if os.Getenv("COMMANDEM_CLI_PROBE_HELPER") == "" {
		return
	}
	switch os.Getenv("COMMANDEM_CLI_PROBE_HELPER") {
	case "healthy":
		fmt.Fprint(os.Stdout, "fixture 1.0.0\n")
		os.Exit(0)
	case "nonzero":
		os.Exit(7)
	case "overflow":
		fmt.Fprint(os.Stdout, strings.Repeat("x", cliProbeOutputLimit+1))
		os.Exit(0)
	case "timeout":
		<-time.After(time.Hour)
		os.Exit(0)
	default:
		os.Exit(9)
	}
}

func TestCLIProbeDefaultRunnerProcessOpposites(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ mode, reason string }{{"healthy", ""}, {"nonzero", "process_failed"}, {"overflow", "output_limit_exceeded"}, {"timeout", "timed_out"}} {
		t.Run(c.mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if c.mode == "timeout" {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 200*time.Millisecond)
				defer cancel()
			}
			command := cliProbeCommand{Binary: executable, Args: []string{"-test.run=^TestCLIProbeActualOwnedHelperProcess$"}, Env: append(os.Environ(), "COMMANDEM_CLI_PROBE_HELPER="+c.mode)}
			out, reason := runCLIProbe(ctx, command, nil)
			if reason != c.reason {
				t.Fatalf("reason=%s, want %s", reason, c.reason)
			}
			if reason == "" && out != "fixture 1.0.0\n" {
				t.Fatal("actual helper stdout not received")
			}
		})
	}
}

func TestCLIProbePrecancelledContextDoesNotRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	run := func(context.Context, cliProbeCommand, io.Writer, io.Writer) error {
		t.Fatal("cancelled request ran")
		return nil
	}
	if got := probeCLIInstalledVersion(ctx, "codex", "/private/fake/vendor", run); got.Reason != "cancelled" {
		t.Fatalf("got %+v", got)
	}
}
