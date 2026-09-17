package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// scriptedServer answers each battery prompt from a canned map (matched by a
// distinctive substring), so grading is tested with zero live models.
func scriptedServer(t *testing.T, answers map[string]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		prompt := ""
		if len(req.Messages) > 0 {
			prompt = req.Messages[0].Content
		}
		reply := "I don't know."
		for key, a := range answers {
			if strings.Contains(prompt, key) {
				reply = a
				break
			}
		}
		toolCalls := []map[string]any{}
		switch {
		case strings.Contains(prompt, "read fixture.txt"):
			toolCalls = append(toolCalls, scriptedToolCall("read_file", `{"path":"fixture.txt"}`))
		case strings.Contains(prompt, "find NEEDLE"):
			toolCalls = append(toolCalls, scriptedToolCall("search", `{"query":"NEEDLE","path":"src","glob":"*.go"}`))
		case strings.Contains(prompt, "replace exactly alpha"):
			toolCalls = append(toolCalls, scriptedToolCall("edit_file", `{"path":"note.txt","old_text":"alpha","new_text":"beta"}`))
		case strings.Contains(prompt, "run exactly: go test"):
			toolCalls = append(toolCalls, scriptedToolCall("shell", `{"command":"go test ./..."}`))
		case strings.Contains(prompt, "read go.mod"):
			toolCalls = append(toolCalls,
				scriptedToolCall("read_file", `{"path":"go.mod"}`),
				scriptedToolCall("search", `{"query":"TODO","path":"internal"}`))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": reply, "tool_calls": toolCalls}}},
		})
	}))
}

func scriptedToolCall(name, arguments string) map[string]any {
	return map[string]any{"id": "call-1", "type": "function",
		"function": map[string]string{"name": name, "arguments": arguments}}
}

// A model that answers everything correctly grades high; the checkers accept
// realistic phrasing (JSON in a code fence, a sentence around the number).
func TestGradeHighOnCorrectAnswers(t *testing.T) {
	srv := scriptedServer(t, map[string]string{
		"COMMANDEM-OK": "COMMANDEM-OK",
		"17 * 23":      "391",
		"fmt.Print(i)": "012",
		"key \"lang\"": "```json\n{\"lang\": \"go\", \"n\": 3}\n```",
		"sum of 1..n":  "The loop condition should be i <= n; as written it excludes n.",
		"hex color":    "`#[a-f0-9]{6}`",
		"begins with":  "strings.HasPrefix",
		"uppercase it": "MEDNAMMOC",
	})
	defer srv.Close()
	g, err := RunGrade(context.Background(), srv.URL, "scripted")
	if err != nil {
		t.Fatal(err)
	}
	if g.Score != 13 || g.Tier != "high" || g.Class != "tool-grade" {
		for _, it := range g.Items {
			t.Logf("  %s pass=%v", it.Name, it.Pass)
		}
		t.Fatalf("all-correct model: score %d/13 tier %q class %q, want 13/13 high tool-grade", g.Score, g.Tier, g.Class)
	}
}

// A model that can't follow instructions grades low -- the separation the
// router actually needs.
func TestGradeLowOnBabble(t *testing.T) {
	srv := scriptedServer(t, map[string]string{}) // every answer: "I don't know."
	defer srv.Close()
	g, err := RunGrade(context.Background(), srv.URL, "scripted")
	if err != nil {
		t.Fatal(err)
	}
	if g.Tier != "low" {
		t.Fatalf("know-nothing model graded %q (score %d), want low", g.Tier, g.Score)
	}
}

func TestTierForScoreBands(t *testing.T) {
	for _, c := range []struct {
		score int
		want  string
	}{{8, "high"}, {7, "high"}, {6, "medium"}, {4, "medium"}, {3, "low"}, {0, "low"}} {
		if got := tierForScore(c.score, 8); got != c.want {
			t.Errorf("tierForScore(%d/8) = %q, want %q", c.score, got, c.want)
		}
	}
}

func TestGradeClassSeparatesChatFromToolCapability(t *testing.T) {
	for _, tc := range []struct {
		chat, tools int
		want        string
	}{{8, 5, "tool-grade"}, {6, 4, "tool-grade"}, {8, 3, "chat-grade"}, {3, 5, "not-worth-disk"}} {
		if got := gradeClass(tc.chat, 8, tc.tools, 5); got != tc.want {
			t.Errorf("gradeClass(%d/8, %d/5) = %q, want %q", tc.chat, tc.tools, got, tc.want)
		}
	}
}

// The authority chain: explicit env > measured grade > name inference.
func TestMeasuredTierBeatsInference(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // isolate the grade cache
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434/v1")
	// A name that INFERS high...
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "qwen2.5-coder:32b")
	t.Setenv("COMMANDEM_LOCAL_LLM_TIER", "")
	t.Setenv("COMMANDEM_SYSTEM_RAM_GB", "128")
	if got := EffectiveLocalTier(); got != "high" {
		t.Fatalf("pre-grade: inferred tier = %q, want high", got)
	}
	// ...but MEASURES medium (broken quant, bad template, whatever).
	if err := SaveGrade(&Grade{Server: "http://localhost:11434/v1",
		Model: "qwen2.5-coder:32b", Score: 5, Total: 8, Tier: "medium"}); err != nil {
		t.Fatal(err)
	}
	if got := EffectiveLocalTier(); got != "medium" {
		t.Errorf("measured medium must beat inferred high, got %q", got)
	}
	// Explicit env still beats the measurement.
	t.Setenv("COMMANDEM_LOCAL_LLM_TIER", "high")
	if got := EffectiveLocalTier(); got != "high" {
		t.Errorf("explicit tier must beat the measurement, got %q", got)
	}
}

func TestListGradesReturnsCachedMeasurements(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	older := time.Now().Add(-time.Hour)
	newer := time.Now()
	if err := SaveGrade(&Grade{Server: "http://one/v1", Model: "small", When: older, Score: 4, Total: 13}); err != nil {
		t.Fatal(err)
	}
	if err := SaveGrade(&Grade{Server: "http://one/v1", Model: "large", When: newer, Score: 12, Total: 13}); err != nil {
		t.Fatal(err)
	}
	got := ListGrades()
	if len(got) != 2 || got[0].Model != "large" || got[1].Model != "small" {
		t.Fatalf("grades = %+v", got)
	}
}
