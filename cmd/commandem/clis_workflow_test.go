package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/spf13/cobra"
)

func cliWorkflowCommand(t *testing.T, flags ...string) (*cobra.Command, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	isolateCLIHealthState(t)
	cmd := &cobra.Command{}
	out, diagnostics := &bytes.Buffer{}, &bytes.Buffer{}
	cmd.SetOut(out)
	cmd.SetErr(diagnostics)
	cmd.SetIn(bytes.NewBufferString("no\n"))
	cmd.SetContext(context.Background())
	for _, flag := range []string{"json", "notify", "update", "yes", "dry-run"} {
		cmd.Flags().Bool(flag, false, "")
	}
	for _, flag := range flags {
		if err := cmd.Flags().Set(flag, "true"); err != nil {
			t.Fatal(err)
		}
	}
	return cmd, out, diagnostics
}

func workflowTracking() cliTrackingDependencies {
	deps := trackingFakeDependencies()
	deps.Latest = func(context.Context, clitracking.Target) (clitracking.Latest, error) {
		return clitracking.Latest{Version: "1.2.4", SourceURL: "https://official.invalid/latest"}, nil
	}
	deps.Install = func(name string) cliInstall {
		target, _ := clitracking.Lookup(name)
		return cliInstall{Method: "npm", Path: "/owned/fake", Fingerprint: "same-install", Command: []string{"/owner/bin/npm", "install", "-g", target.LatestSource.Package + "@latest"}}
	}
	return deps
}

func requireOneCLIJSONObject(t *testing.T, out *bytes.Buffer) map[string]json.RawMessage {
	t.Helper()
	dec := json.NewDecoder(out)
	var doc map[string]json.RawMessage
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("not a JSON object: %v", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		t.Fatalf("human/extra output after JSON: %v", err)
	}
	return doc
}

func TestCLIWorkflowSelectedJSONAndDryRunHaveNoEffects(t *testing.T) {
	for _, flags := range [][]string{{"json"}, {"json", "dry-run"}, {"json", "notify", "dry-run"}} {
		t.Run(flags[len(flags)-1], func(t *testing.T) {
			cmd, out, _ := cliWorkflowCommand(t, flags...)
			_, deps, calls := updateEngineFake(t)
			deps.Save = func(cliUpdateReceipt) error { t.Fatal("read-only workflow wrote journal"); return nil }
			deps.Notify = func(cliUpdateReceipt) error { t.Fatal("read-only workflow notified an update"); return nil }
			code := runCLITrackingAndUpdates(cmd, []string{"codex"}, workflowTracking(), func(bool) cliUpdateDependencies { return deps }, func() (cliupdate.AutoUpdatePolicy, error) { return cliupdate.AutoUpdatePolicy{Enabled: true}, nil }, func() map[string]cliUpdateHistoryStatus { return nil }, func(string, string) error { return nil })
			if code != 0 || *calls != 0 {
				t.Fatalf("effects=%d exit=%d", *calls, code)
			}
			doc := requireOneCLIJSONObject(t, out)
			var reports []cliReport
			if err := json.Unmarshal(doc["clis"], &reports); err != nil || len(reports) != 1 || reports[0].Name != "codex" {
				t.Fatalf("wrong target reports: %s", doc["clis"])
			}
		})
	}
}

func TestCLIWorkflowExistingDailyJobOptInOpposites(t *testing.T) {
	for _, which := range []string{"default_off", "enabled", "other_agent", "invalid_policy", "plugin", "unattended"} {
		t.Run(which, func(t *testing.T) {
			t.Setenv("COMMANDEM_PLUGIN", "")
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			cmd, out, _ := cliWorkflowCommand(t, "json", "notify")
			_, deps, calls := updateEngineFake(t)
			policy := cliupdate.AutoUpdatePolicy{Enabled: true}
			var policyErr error
			switch which {
			case "default_off":
				policy.Enabled = false
			case "other_agent":
				policy.Agents = []string{"copilot"}
			case "invalid_policy":
				policyErr = errors.New("newer settings")
			case "plugin":
				t.Setenv("COMMANDEM_PLUGIN", "1")
			case "unattended":
				t.Setenv("COMMANDEM_AGENT_RUN", "1")
			}
			_ = runCLITrackingAndUpdates(cmd, []string{"codex"}, workflowTracking(), func(bool) cliUpdateDependencies { return deps }, func() (cliupdate.AutoUpdatePolicy, error) { return policy, policyErr }, func() map[string]cliUpdateHistoryStatus { return nil }, func(string, string) error { return nil })
			want := 0
			if which == "enabled" {
				want = 1
			}
			if *calls != want {
				t.Fatalf("daily writes=%d, want%d", *calls, want)
			}
			requireOneCLIJSONObject(t, out)
		})
	}
}

func TestCLIWorkflowManualJSONConfirmationAndResult(t *testing.T) {
	for _, confirmed := range []bool{false, true} {
		flags := []string{"json", "update"}
		if confirmed {
			flags = append(flags, "yes")
		}
		cmd, out, diagnostics := cliWorkflowCommand(t, flags...)
		_, deps, calls := updateEngineFake(t)
		code := runCLITrackingAndUpdates(cmd, []string{"codex"}, workflowTracking(), func(bool) cliUpdateDependencies { return deps }, func() (cliupdate.AutoUpdatePolicy, error) { return cliupdate.AutoUpdatePolicy{}, nil }, func() map[string]cliUpdateHistoryStatus { return nil }, func(string, string) error { return nil })
		if code != 0 {
			t.Fatalf("exit=%d", code)
		}
		requireOneCLIJSONObject(t, out)
		want := 0
		if confirmed {
			want = 1
		}
		if *calls != want {
			t.Fatalf("confirmed=%t writes=%d", confirmed, *calls)
		}
		if !confirmed && diagnostics.Len() == 0 {
			t.Fatal("confirmation was not disclosed outside JSON")
		}
	}
}

func TestCLIUpdateProcessCensusParserOpposites(t *testing.T) {
	rows, complete := parseCLIUpdateProcessCensus([]byte(" 1 /sbin/launchd\n 2 /owned/tool with space\n 3 /bin/ps\n"), 2, 3)
	if !complete || len(rows) != 1 || rows[0].Executable != "/sbin/launchd" {
		t.Fatalf("rows=%+v complete=%t", rows, complete)
	}
	for _, bad := range []string{"", "invalid", "-1 /bin/tool", "1 ", "1 /bin/tool\nmalformed"} {
		if _, complete := parseCLIUpdateProcessCensus([]byte(bad), 2, 3); complete {
			t.Fatalf("malformed census admitted: %q", bad)
		}
	}
}
