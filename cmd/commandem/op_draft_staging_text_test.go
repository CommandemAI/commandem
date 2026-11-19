package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
)

// Exercise existing Cobra entry points and durable storage, without authorizing
// or starting anything. A preview and a saved Draft share the renderer.
func TestOpDraftTextDistinguishesPreviewFromStoredPlan(t *testing.T) {
	opDispatchFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	marker := filepath.Join(t.TempDir(), "unexpected-provider-call")
	fake := filepath.Join(t.TempDir(), "private-provider-tripwire")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n: > \"$COMMANDEM_DRAFT_TRAILER_TRIPWIRE\"\nexit 91\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_DRAFT_TRAILER_TRIPWIRE", marker)
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	opWriteProject(t, "draft-trailer-fixture", nil, []string{"m-0000000a"},
		"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Private draft disclosure fixture\"\nstatus = \"now\"\n")

	code, preview := execVerbStdout(t, "op", "plan")
	if code != 0 {
		t.Fatalf("preview prerequisite: exit=%d", code)
	}
	rows, err := operation.Open().List()
	if err != nil || len(rows) != 0 {
		t.Fatalf("preview must not persist an operation: count=%d err=%v", len(rows), err)
	}
	t.Run("preview_remains_explicitly_unstaged", func(t *testing.T) {
		if !strings.Contains(preview, "Re-run with --stage to persist this plan as a draft (still nothing authorized or spent).") || strings.Contains(preview, "Staged as ") {
			t.Error("preview lost the existing explicit persistence distinction")
		}
	})

	code, staged := execVerbStdout(t, "op", "plan", "--stage")
	if code != 0 {
		t.Fatalf("staged-plan prerequisite: exit=%d", code)
	}
	rows, err = operation.Open().List()
	if err != nil || len(rows) != 1 {
		t.Fatalf("staged-plan durable prerequisite: count=%d err=%v", len(rows), err)
	}
	saved := rows[0]
	if saved.Status != operation.StatusDraft || saved.LaneCount() != 1 {
		t.Fatalf("expected one real saved Draft lane: status=%s lanes=%d", saved.Status, saved.LaneCount())
	}
	path := filepath.Join(operation.Open().Dir(), saved.ID+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	assertStoredDraftText := func(t *testing.T, text string) {
		t.Helper()
		if strings.Contains(strings.ToLower(text), "nothing staged") || strings.Contains(text, "DRY-RUN") {
			t.Error("a persisted Draft must not claim it is an unstaged dry-run")
		}
		if !strings.Contains(text, "draft") {
			t.Error("stored record must still disclose Draft authorization state")
		}
	}
	t.Run("staged_plan", func(t *testing.T) {
		if !strings.Contains(staged, "Staged as "+saved.ID+" (draft).") {
			t.Fatal("staged footer must identify the exact durable Draft")
		}
		assertStoredDraftText(t, staged)
	})
	for _, verb := range []string{"show", "report"} {
		t.Run(verb, func(t *testing.T) {
			code, text := execVerbStdout(t, "op", verb, saved.ID)
			if code != 0 {
				t.Fatalf("stored-Draft read prerequisite: exit=%d", code)
			}
			assertStoredDraftText(t, text)
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("a Draft read must not rewrite or authorize the persisted record")
			}
		})
	}
	t.Run("non_draft_renderer_healthy", func(t *testing.T) {
		copy := *saved
		copy.Status = operation.StatusScheduled
		text := operation.Render(operation.PlanResult{Operation: &copy})
		if !strings.Contains(text, "(scheduled;") || strings.Contains(text, "DRAFT.") || strings.Contains(text, "DRY-RUN") || strings.Contains(strings.ToLower(text), "nothing staged") {
			t.Error("non-Draft renderer must retain scheduled state without a Draft trailer")
		}
	})

	fresh, err := operation.Open().Load(saved.ID)
	if err != nil || fresh.Status != operation.StatusDraft || fresh.SpentUSD != 0 {
		t.Fatal("read-only planning must preserve unspent Draft state")
	}
	for _, event := range fresh.Events {
		if event.Kind == operation.EventAuthorized || event.Kind == operation.EventStageDispatched {
			t.Fatal("planning/read commands must not authorize or dispatch")
		}
	}
	for _, stage := range fresh.Stages {
		if stage.Integration != nil || stage.DispatchedAt != nil {
			t.Fatal("planning/read commands must not integrate or dispatch a stage")
		}
		for _, lane := range stage.Lanes {
			if lane.State != operation.LanePlanned || lane.RunID != "" {
				t.Fatal("planning/read commands must not create a lane run")
			}
		}
	}
	queue, err := agents.LoadStore()
	if err != nil || len(queue.ListRuns()) != 0 {
		t.Fatal("planning/read commands must leave the execution queue empty")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("provider tripwire was invoked or could not be verified absent")
	}
}
