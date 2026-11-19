package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
)

// registerHandoffProject registers a bare project (no commandem.toml
// needed -- resolveConfig/resolveProject only read the registry).
func registerHandoffProject(t *testing.T, name string) {
	t.Helper()
	wd := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: wd}); err != nil {
		t.Fatal(err)
	}
}

func stagedRunFor(t *testing.T, project string) *agents.AgentRun {
	t.Helper()
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range store.ListRuns() {
		if r.Project == project && r.Kind == "handoff" {
			return r
		}
	}
	t.Fatalf("no staged handoff run found for project %q", project)
	return nil
}

// Mission 809 acceptance bar #1: omitting --type reproduces today's exact
// output byte-for-byte (no regression). This is the RED/GREEN pin against
// the pre-Mission-809 ctxTask construction in cmdHandoff.
func TestHandoffNoTypeReproducesLegacyTaskTextByteForByte(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerHandoffProject(t, "Origin")
	registerHandoffProject(t, "Target")

	code, out := execVerb(t, "handoff", "--from", "Origin", "Target", "Fix", "the", "thing")
	if code != 0 {
		t.Fatalf("handoff exit %d: %s", code, out)
	}

	r := stagedRunFor(t, "Target")
	want := "Fix the thing\n\n---\nHanded off from Origin."
	if r.Task != want {
		t.Fatalf("Task = %q, want %q (byte-for-byte legacy format)", r.Task, want)
	}
}

// Same legacy-format pin, with --note: the Context suffix must still be
// appended exactly as before.
func TestHandoffNoTypeWithNoteReproducesLegacyTaskTextByteForByte(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerHandoffProject(t, "Origin")
	registerHandoffProject(t, "Target")

	code, out := execVerb(t, "handoff", "--from", "Origin", "--note", "watch the deadline", "Target", "Fix", "the", "thing")
	if code != 0 {
		t.Fatalf("handoff exit %d: %s", code, out)
	}

	r := stagedRunFor(t, "Target")
	want := "Fix the thing\n\n---\nHanded off from Origin. Context: watch the deadline"
	if r.Task != want {
		t.Fatalf("Task = %q, want %q (byte-for-byte legacy format)", r.Task, want)
	}
}

// Mission 809 acceptance bar #2: a handoff run staged with --type investigate
// carries the structured section headers and the investigate-specific
// constraint line in its staged task text.
func TestHandoffWithTypeBuildsStructuredBriefing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerHandoffProject(t, "Origin")
	registerHandoffProject(t, "Target")

	code, out := execVerb(t, "handoff", "--from", "Origin", "--type", "investigate",
		"--note", "the flaky test only fails on CI", "Target", "Investigate", "the", "flaky", "test")
	if code != 0 {
		t.Fatalf("handoff exit %d: %s", code, out)
	}

	r := stagedRunFor(t, "Target")
	for _, want := range []string{
		"REFERENCE: auto-populated handoff briefing",
		"## Goal",
		"Investigate the flaky test",
		"## Context",
		"the flaky test only fails on CI",
		"## Current state",
		"## Recent commits / relevant files",
		"## Open tasks",
		"## Failing checks",
		"## Relevant lessons",
		"## Last receipt",
		"## Constraints",
		"Investigate-only: do not edit files",
	} {
		if !strings.Contains(r.Task, want) {
			t.Errorf("staged task text missing %q:\n%s", want, r.Task)
		}
	}
	// Still carries the plain provenance line used by the legacy format.
	if !strings.Contains(r.Task, "Handed off from Origin.") {
		t.Errorf("staged task text missing provenance line:\n%s", r.Task)
	}
}

// An invalid --type is refused before anything is staged.
func TestHandoffRejectsUnknownType(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerHandoffProject(t, "Origin")
	registerHandoffProject(t, "Target")

	code, out := execVerb(t, "handoff", "--from", "Origin", "--type", "bogus", "Target", "do", "a", "thing")
	if code != 2 {
		t.Fatalf("handoff --type bogus exit %d, want 2: %s", code, out)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range store.ListRuns() {
		if r.Project == "Target" {
			t.Fatalf("a run was staged despite the invalid --type: %+v", r)
		}
	}
}

// --json includes the full structured Briefing under a named key, even
// without --type.
func TestHandoffJSONIncludesBriefing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerHandoffProject(t, "Origin")
	registerHandoffProject(t, "Target")

	code, out := execVerb(t, "handoff", "--from", "Origin", "--json", "Target", "do", "a", "thing")
	if code != 0 {
		t.Fatalf("handoff --json exit %d: %s", code, out)
	}
	for _, want := range []string{`"briefing"`, `"schema_version"`, `"goal": "do a thing"`, `"run_id"`} {
		if !strings.Contains(out, want) {
			t.Errorf("--json output missing %q:\n%s", want, out)
		}
	}
}
