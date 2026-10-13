package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/ctxeval"
	"github.com/CommandemAI/commandem/internal/llm"
)

func TestMeasureModelIdentityKeepsLocalModelsSeparate(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434/v1")
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "qwen3:8b")
	provider, err := llm.Resolve("local")
	if err != nil {
		t.Fatal(err)
	}
	if got := measureModelIdentity(provider); got != "local/qwen3:8b" {
		t.Fatalf("identity = %q, want local/qwen3:8b", got)
	}
}

func TestMeasureOfflinePlanMetadataDoesNotExposeTaskText(t *testing.T) {
	privateText := "private-project-content-must-not-be-output"
	tasks := []ctxeval.Task{{ID: "a", Prompt: privateText, Context: privateText,
		Steps: []string{privateText}, CheckDoc: "boolean checker"}}
	plan := measurePlanPayloadOptions(tasks, 5, "local", true, 800, 20)
	if plan["calls"] != 20 || plan["outcomes"] != 10 || plan["availability_checked"] != false || plan["requested_provider"] != "local" {
		t.Fatalf("offline metadata = %+v", plan)
	}
	b, err := json.Marshal(plan)
	if err != nil || strings.Contains(string(b), privateText) {
		t.Fatalf("plan exposed task inputs: %s, %v", b, err)
	}
	if got := plan["task_definitions_digest"]; got != ctxeval.TaskDefinitionsDigest(tasks) {
		t.Fatalf("definition digest = %v", got)
	}
}

func TestMeasurePlanReportsMultiturnCalls(t *testing.T) {
	tasks := []ctxeval.Task{{ID: "three-turn", Steps: []string{"second", "third"}}}
	plan := measurePlanPayload(tasks, 5, "not-configured")
	if got := plan["calls"]; got != 30 {
		t.Fatalf("planned Query calls = %v, want 30 (2 arms x 5 trials x 3 turns)", got)
	}
}

// TestMeasureHistoryTasksSizesBuiltinSkills pins the fix for a real
// token-sizing bug: `ctxeval.Summarize` only knows an artifact's real context
// size from the `tasks` battery it's given, and the plain directive/recipe/
// seed battery `measure --history` builds never includes skill tasks (those
// live behind `--skill <name>`, a separate codepath) -- so a "skill:<name>"
// row recorded in measurements.jsonl had no matching Task and silently sized
// as 0 tokens / blank kind, even though its real SKILL.md is a few KB.
// measureHistoryTasks must augment the battery with every BUILTIN skill's
// REAL loaded tasks (same ctxeval.LoadSkillTasks path --skill uses), so the
// size reported is the actual shipped file, not a guess.
func TestMeasureHistoryTasksSizesBuiltinSkills(t *testing.T) {
	augmented := measureHistoryTasks(nil)
	raw, err := os.ReadFile(filepath.Join("..", "..", "internal", "skill", "builtin", "commandem-fleet", "SKILL.md"))
	if err != nil {
		t.Fatalf("read fixture SKILL.md: %v", err)
	}
	wantTokens := ctxeval.EstTokens(string(raw))
	var found *ctxeval.Task
	for i := range augmented {
		if augmented[i].Artifact == "skill:commandem-fleet" {
			found = &augmented[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("measureHistoryTasks(nil) has no skill:commandem-fleet task; got artifacts: %+v", augmented)
	}
	if found.Kind != ctxeval.KindSkill {
		t.Fatalf("skill task kind = %q, want %q", found.Kind, ctxeval.KindSkill)
	}
	if got := ctxeval.EstTokens(found.Context); got != wantTokens || got < 200 {
		t.Fatalf("skill:commandem-fleet context tokens = %d, want %d (the real SKILL.md size, not ~0)", got, wantTokens)
	}
}

// TestMeasureHistoryMDSizesSkillRows is the end-to-end red-first case: it
// seeds one accumulated "skill:commandem-fleet" result and asserts the
// regenerated --md table (what README's "Measured, not stockpiled" table is
// pasted from) reports a real, non-"~0" context-token count and the "skill"
// kind for that row -- reproducing the exact README symptom.
func TestMeasureHistoryMDSizesSkillRows(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	line := `{"ts":"2026-01-01T00:00:00Z","task":"skill-commandem-fleet-1","kind":"skill","artifact":"skill:commandem-fleet","arm":"with","trial":1,"model":"apple","pass":true}` + "\n" +
		`{"ts":"2026-01-01T00:00:01Z","task":"skill-commandem-fleet-1","kind":"skill","artifact":"skill:commandem-fleet","arm":"without","trial":1,"model":"apple","pass":false}` + "\n"
	if err := os.WriteFile(measurementsPath(), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}

	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	code := measureHistory(ctxeval.FilterKind(ctxeval.Battery(), ""), false, true)
	w.Close()
	os.Stdout = origStdout
	if code != 0 {
		t.Fatalf("measureHistory returned %d", code)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	table := string(out)
	line2, ok := firstLineContaining(table, "skill:commandem-fleet")
	if !ok {
		t.Fatalf("no skill:commandem-fleet row in table:\n%s", table)
	}
	if strings.Contains(line2, "~0 |") {
		t.Fatalf("skill row still sizes as ~0 tokens: %q", line2)
	}
	if !strings.Contains(line2, "| skill |") {
		t.Fatalf("skill row still has a blank/wrong kind column: %q", line2)
	}
}

func firstLineContaining(text, needle string) (string, bool) {
	for _, ln := range strings.Split(text, "\n") {
		if strings.Contains(ln, needle) {
			return ln, true
		}
	}
	return "", false
}
