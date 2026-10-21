package main

// TRIGGER/EVIDENCE (coordinator probe, 2026-10-21): `commandem agents
// <project> --source x --export y --to managed-agents` silently ran only
// --source and ignored --export; `--validate y --compile y` silently ran
// only --validate. cmdAgentsDispatch picked whichever mode flag its first
// matching `if` happened to see, exit 0, no warning. These tests pin the
// fix (agentsModes / agentsSelectedModes / agentsModeConflict in
// agentsdef.go): a precise, two-flag usage error (exit 2) BEFORE any mode
// handler runs, plus positive controls proving every legitimate single-mode
// invocation (including the create+template and rename+to combos, which
// are modifiers, not a second mode) still reaches its real handler
// unchanged.
//
// Self-contained: no shared fixture/harness from another _test.go file.

import (
	"io"
	"os"
	"strings"
	"testing"
)

// agentsModeConflictInvoke drives the real cobra "agents" command (the same
// flag table cobracmd.go declares) through cmdAgentsDispatch directly --
// mirroring managedM4ExportCLI's pattern -- without executing the whole
// root command. HOME/COMMANDEM_HOME are sandboxed to empty temp dirs so any
// invocation that clears the new conflict gate and reaches a real handler
// hits a clean, deterministic "empty registry" failure rather than the
// operator's actual registered projects.
func agentsModeConflictInvoke(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	root := newRootCmd()
	cmd, _, err := root.Find([]string{"agents"})
	if err != nil || cmd == root {
		t.Fatalf("find agents: %v", err)
	}
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}

	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()

	read := func(r *os.File) <-chan string {
		done := make(chan string, 1)
		go func() {
			raw, _ := io.ReadAll(r)
			_ = r.Close()
			done <- string(raw)
		}()
		return done
	}
	outDone, errDone := read(outR), read(errR)

	code := cmdAgentsDispatch(cmd, cmd.Flags().Args())
	_ = outW.Close()
	_ = errW.Close()
	return code, <-outDone, <-errDone
}

// TestAgentsModeConflictRefusesTwoModes is the RED-FIRST table: every pair
// reproduces a real silent-precedence bug from the coordinator's probe (or
// its sibling in the legacy rename/show/create/edit/delete ladder), and all
// must now refuse with the exact two-flag usage error instead of silently
// running the first-checked mode.
func TestAgentsModeConflictRefusesTwoModes(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			// The coordinator's exact reproduction.
			name: "source_and_export",
			args: []string{"agents", "AnyProject", "--source", "x", "--export", "y", "--to", "managed-agents"},
			want: "commandem: --source and --export are separate modes; run them one at a time.\n",
		},
		{
			// The coordinator's second exact reproduction.
			name: "validate_and_compile",
			args: []string{"agents", "AnyProject", "--validate", "y", "--compile", "y"},
			want: "commandem: --validate and --compile are separate modes; run them one at a time.\n",
		},
		{
			name: "compile_and_check",
			args: []string{"agents", "AnyProject", "--compile", "x", "--check"},
			want: "commandem: --compile and --check are separate modes; run them one at a time.\n",
		},
		{
			name: "import_and_export",
			args: []string{"agents", "AnyProject", "--import", "x", "--export", "y", "--to", "managed-agents"},
			want: "commandem: --import and --export are separate modes; run them one at a time.\n",
		},
		{
			name: "compile_and_convert",
			args: []string{"agents", "AnyProject", "--compile", "x", "--convert", "x", "--to", "toml"},
			want: "commandem: --compile and --convert are separate modes; run them one at a time.\n",
		},
		{
			// The same silent-precedence class in the legacy (agents.go)
			// rename/show/create/edit/delete ladder, not just the newer
			// Agent Builder modes.
			name: "rename_and_edit",
			args: []string{"agents", "AnyProject", "--rename", "x", "--to", "y", "--edit", "z"},
			want: "commandem: --rename and --edit are separate modes; run them one at a time.\n",
		},
		{
			name: "create_and_delete",
			args: []string{"agents", "AnyProject", "--create", "x", "--delete", "y"},
			want: "commandem: --create and --delete are separate modes; run them one at a time.\n",
		},
		{
			name: "show_and_templates",
			args: []string{"agents", "AnyProject", "--show", "x", "--templates"},
			want: "commandem: --show and --templates are separate modes; run them one at a time.\n",
		},
		{
			name: "templates_and_check",
			args: []string{"agents", "AnyProject", "--templates", "--check"},
			want: "commandem: --templates and --check are separate modes; run them one at a time.\n",
		},
		{
			// A legacy mode combined with a new Agent Builder mode, the
			// cross-ladder case the coordinator's probe did not spell out
			// but which the same silent-precedence bug affects (the old
			// dispatch order checked --export's generic branch before ever
			// falling through to cmdAgents's --rename branch).
			name: "rename_and_export_managed",
			args: []string{"agents", "AnyProject", "--rename", "x", "--to", "y", "--export", "z", "--to", "managed-agents"},
			want: "commandem: --rename and --export are separate modes; run them one at a time.\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := agentsModeConflictInvoke(t, tc.args...)
			if code != 2 || stdout != "" || stderr != tc.want {
				t.Fatalf("code=%d stdout=%q stderr=%q want_stderr=%q", code, stdout, stderr, tc.want)
			}
		})
	}
}

// TestAgentsModeConflictDoesNotFireOnTheProtectedSpecialModes proves the new
// generic gate never reaches (and so never pre-empts) the four existing,
// individually Visit-protected special dispatches: check-findings,
// template-gate, and --export --to outcome-gate/schedule-rule. Each of
// those already refuses a combined mode flag with its OWN pinned wording
// (agentsdef_findings.go, agentsdef_template_gate.go, agentsdef_outcome_gate.go,
// agentsdef_schedule_rule.go); this is a boundary check, not a duplicate of
// those files' own exhaustive per-flag tests.
func TestAgentsModeConflictDoesNotFireOnTheProtectedSpecialModes(t *testing.T) {
	cases := []struct {
		name          string
		args          []string
		wantSubstring string
	}{
		{
			name:          "check_findings_over_compile",
			args:          []string{"agents", "AnyProject", "--check-findings", "-", "--compile", "x"},
			wantSubstring: "findings check does not support --compile",
		},
		{
			name:          "template_gate_over_validate",
			args:          []string{"agents", "AnyProject", "--template-gate", "deep-researcher", "--evidence-path", "r.md", "--validate", "x"},
			wantSubstring: "template gate does not support --validate",
		},
		{
			name:          "outcome_gate_export_over_source",
			args:          []string{"agents", "AnyProject", "--export", "x", "--to", "outcome-gate", "--source", "x"},
			wantSubstring: "outcome-gate export does not support --source",
		},
		{
			name:          "schedule_rule_export_over_import",
			args:          []string{"agents", "AnyProject", "--export", "x", "--to", "schedule-rule", "--import", "x"},
			wantSubstring: "schedule-rule export does not support --import",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := agentsModeConflictInvoke(t, tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.wantSubstring) {
				t.Fatalf("code=%d stdout=%q stderr=%q want_substring=%q", code, stdout, stderr, tc.wantSubstring)
			}
			if strings.Contains(stderr, "are separate modes") {
				t.Fatalf("the generic gate pre-empted a protected special dispatch: %q", stderr)
			}
		})
	}
}

// TestAgentsModeConflictPositiveControlsStillReachTheirHandler is the
// opposite side of the same evidence: every legitimate SINGLE-mode
// invocation -- including the two combinations that look like two modes
// but are not (--create + --template, --rename + --to) -- must clear the
// new gate and reach its real handler, proving it against a clean sandboxed
// empty registry (a deterministic, mode-specific "no projects known" or
// "no project matches" failure, never the new conflict message).
func TestAgentsModeConflictPositiveControlsStillReachTheirHandler(t *testing.T) {
	cases := []struct {
		name string
		args []string
		// wantSuccess is true only for the one mode that needs no project at
		// all (--templates lists the built-in templates, no registry read),
		// so it legitimately succeeds even against an empty sandboxed registry.
		wantSuccess bool
	}{
		{name: "rename_with_to", args: []string{"agents", "AnyProject", "--rename", "old", "--to", "new"}},
		{name: "show", args: []string{"agents", "AnyProject", "--show", "x"}},
		{name: "create_legacy", args: []string{"agents", "AnyProject", "--create", "x", "--description", "d", "--model", "m", "--tools", "Read,Edit", "--instructions", "i"}},
		{name: "create_with_template", args: []string{"agents", "AnyProject", "--create", "x", "--template", "t", "--engine", "local", "--encoding", "toml"}},
		{name: "edit", args: []string{"agents", "AnyProject", "--edit", "x", "--model", "m"}},
		{name: "delete", args: []string{"agents", "AnyProject", "--delete", "x"}},
		{name: "templates_bare", args: []string{"agents", "--templates", "--json"}, wantSuccess: true},
		{name: "validate", args: []string{"agents", "AnyProject", "--validate", "x", "--json"}},
		{name: "source", args: []string{"agents", "AnyProject", "--source", "x", "--json"}},
		{name: "compile_with_engine_apply", args: []string{"agents", "AnyProject", "--compile", "x", "--engine", "local", "--apply=false", "--json"}},
		{name: "check_bare", args: []string{"agents", "AnyProject", "--check", "--json"}},
		{name: "import_with_apply_encoding_name", args: []string{"agents", "AnyProject", "--import", "x", "--apply", "--encoding", "toml", "--name", "n", "--json"}},
		{name: "export_managed_with_yaml_output", args: []string{"agents", "AnyProject", "--export", "x", "--to", "managed-agents", "--yaml", "--output", "/tmp/out.json"}},
		{name: "export_managed_with_deploy_execute_yes", args: []string{"agents", "AnyProject", "--export", "x", "--to", "managed-agents", "--deploy", "--execute", "--yes"}},
		{name: "convert_with_to", args: []string{"agents", "AnyProject", "--convert", "x", "--to", "toml", "--json"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, _, stderr := agentsModeConflictInvoke(t, tc.args...)
			if strings.Contains(stderr, "are separate modes") {
				t.Fatalf("legitimate single-mode invocation hit the new conflict gate: code=%d stderr=%q", code, stderr)
			}
			if tc.wantSuccess {
				if code != 0 {
					t.Fatalf("expected success, got code=%d stderr=%q", code, stderr)
				}
				return
			}
			if code == 2 && strings.Contains(stderr, "usage: commandem agents") && !strings.Contains(stderr, "no project") {
				// Fine: a mode's own usage check (e.g. missing a required
				// value) can still legitimately fire first; only the new
				// conflict wording is disallowed above.
				return
			}
			// With a clean empty registry every one of these should fail at
			// project resolution, never silently succeed (which would mean
			// it read a real ambient registry instead of the sandboxed one).
			if code == 0 {
				t.Fatalf("unexpected success against an empty sandboxed registry: stderr=%q", stderr)
			}
		})
	}
}

// TestAgentsSelectedModesOrderMatchesDeclarationOrder locks the table's
// ordering invariant directly (not just through the rendered message):
// agentsSelectedModes must return selected mode names in the SAME order
// agentsModes declares them, which is also the real flag declaration order
// in cobracmd.go -- this is what makes "--source and --export" (not
// "--export and --source") deterministic.
func TestAgentsSelectedModesOrderMatchesDeclarationOrder(t *testing.T) {
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"agents"})
	if err != nil || cmd == root {
		t.Fatalf("find agents: %v", err)
	}
	if err := cmd.ParseFlags([]string{"agents", "P", "--export", "y", "--to", "managed-agents", "--source", "x"}); err != nil {
		t.Fatal(err)
	}
	got := agentsSelectedModes(cmd)
	want := []string{"source", "export"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got=%v want=%v", got, want)
	}
}

// TestAgentsModeConflictNoModesSelectedIsNotAConflict is the zero-mode
// boundary (a bare "commandem agents" / "commandem agents <pattern>"
// listing call): agentsModeConflict must report no conflict, so bare
// listing keeps working unchanged.
func TestAgentsModeConflictNoModesSelectedIsNotAConflict(t *testing.T) {
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"agents"})
	if err != nil || cmd == root {
		t.Fatalf("find agents: %v", err)
	}
	if err := cmd.ParseFlags([]string{"agents"}); err != nil {
		t.Fatal(err)
	}
	if first, second, conflict := agentsModeConflict(cmd); conflict {
		t.Fatalf("bare listing reported a conflict: %q %q", first, second)
	}
}
