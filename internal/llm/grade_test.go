package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": reply}}},
		})
	}))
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
	if g.Score != 8 || g.Tier != "high" {
		for _, it := range g.Items {
			t.Logf("  %s pass=%v", it.Name, it.Pass)
		}
		t.Fatalf("all-correct model: score %d/8 tier %q, want 8/8 high", g.Score, g.Tier)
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
