package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// `model <name> --try "<prompt>"` is the zero-setup "does this model
// actually work" check a Local models UI needs: one real request through the
// shipped binary's flag plumbing, not just the internal/llm unit test.
func TestModelTrySendsOnePromptToASpecificLocalModel(t *testing.T) {
	var completed atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "qwen2.5-coder:7b"}},
			})
		case "/v1/chat/completions":
			var body struct {
				Model    string `json:"model"`
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
				MaxTokens int `json:"max_tokens"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "qwen2.5-coder:7b" || len(body.Messages) != 1 || body.Messages[0].Content != "say hi" || body.Messages[0].Role != "user" || body.MaxTokens != 512 {
				t.Errorf("wrong delivered try body: %+v error=%v", body, err)
			}
			completed.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": "hello back"}}},
				"usage":   map[string]any{"prompt_tokens": 5, "completion_tokens": 3},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	c := newCLI(t)
	out, errb, code := c.runStdin("say hi", "model", "qwen2.5-coder:7b", "--try", "-", "--url", server.URL+"/v1", "--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errb)
	}
	var got struct {
		Model            string  `json:"model"`
		Reply            string  `json:"reply"`
		PromptTokens     int     `json:"prompt_tokens"`
		CompletionTokens int     `json:"completion_tokens"`
		TokensPerSec     float64 `json:"tokens_per_sec"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	if got.Model != "qwen2.5-coder:7b" || got.Reply != "hello back" {
		t.Fatalf("got %+v", got)
	}
	if got.PromptTokens != 5 || got.CompletionTokens != 3 || got.TokensPerSec <= 0 {
		t.Fatalf("usage/throughput not surfaced: %+v", got)
	}
	if completed.Load() != 1 {
		t.Fatalf("completion requests=%d, want exactly one", completed.Load())
	}
	// --try must never persist the tried model as the default (unlike
	// `model <name>` with no --try): a fresh `model --json` still shows no
	// current selection.
	showOut, showErrb, showCode := c.run("model", "--url", server.URL+"/v1", "--json")
	if showCode != 0 {
		t.Fatalf("exit %d, stderr: %s", showCode, showErrb)
	}
	var show struct {
		Current string `json:"current"`
	}
	if err := json.Unmarshal([]byte(showOut), &show); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, showOut)
	}
	if show.Current != "" {
		t.Fatalf("current = %q, --try must not change the persisted default", show.Current)
	}
}

func TestModelTryWithoutASelectableModelErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "qwen2.5-coder:7b"}},
		})
	}))
	defer server.Close()

	c := newCLI(t)
	_, errb, code := c.run("model", "--try", "say hi", "--url", server.URL+"/v1")
	if code == 0 {
		t.Fatal("want a non-zero exit with no model name and nothing selected")
	}
	if !strings.Contains(errb, "--try needs") {
		t.Fatalf("error should explain what's missing, got: %s", errb)
	}
}

// `model --json` (no --agent, no --try) is the AUTO-IMPORT contract a
// "Local models" UI reads: every field the pane needs -- size, quant, tier +
// its source, RAM fit, grade, default marker, and machine saturation --
// must be present without a second shell-out.
func TestModelJSONShowsEnrichedPerModelFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "qwen2.5-coder:32b-q4_K_M"}},
		})
	}))
	defer server.Close()

	c := newCLI(t)
	out, errb, code := c.run("model", "--url", server.URL+"/v1", "--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errb)
	}
	var got struct {
		Server     string `json:"server"`
		ServerName string `json:"server_name"`
		Models     []struct {
			Name          string  `json:"name"`
			Tier          string  `json:"tier"`
			TierSource    string  `json:"tier_source"`
			BeatsOnDevice bool    `json:"beats_on_device"`
			IsDefault     bool    `json:"is_default"`
			ParamB        int     `json:"param_b"`
			Quant         string  `json:"quant"`
			EstWeightsGB  float64 `json:"est_weights_gb"`
		} `json:"models"`
		System struct {
			RAMGB float64 `json:"ram_gb"`
		} `json:"system"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	// The httptest server runs on an arbitrary port, so LocalServerName
	// correctly leaves it unlabeled; a real :11434/:1234/etc. URL is
	// pinned separately by TestLocalServerName.
	if got.Server != server.URL+"/v1" {
		t.Fatalf("server = %q, want %q", got.Server, server.URL+"/v1")
	}
	if len(got.Models) != 1 {
		t.Fatalf("models = %+v", got.Models)
	}
	m := got.Models[0]
	if m.Name != "qwen2.5-coder:32b-q4_K_M" || m.TierSource != "inferred" || m.IsDefault {
		t.Fatalf("model row = %+v", m)
	}
	if m.ParamB != 32 || m.Quant != "q4_k_m" || m.EstWeightsGB <= 0 {
		t.Fatalf("size/quant not parsed: %+v", m)
	}
	if got.System.RAMGB <= 0 {
		t.Fatalf("system.ram_gb = %v, want the real host RAM reading", got.System.RAMGB)
	}
}

// `model --agent local --json` is the catalog the CHAT PICKER reads
// (ChatProviderModels.refreshLocal); its evidence rows must carry the same
// size/quant/RAM-fit a dedicated "Local models" pane shows, as advisory estimates without a second shell-out; the server may be remote.
func TestModelAgentLocalEvidenceCarriesSizeQuantAndRAMFit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "qwen2.5-coder:32b-q4_K_M"}},
		})
	}))
	defer server.Close()

	c := newCLI(t)
	out, errb, code := c.runEnv([]string{
		"COMMANDEM_LOCAL_LLM_URL=" + server.URL + "/v1",
		"COMMANDEM_SYSTEM_RAM_GB=8",
	}, "model", "--agent", "local", "--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errb)
	}
	var got struct {
		State    string `json:"state"`
		Evidence []struct {
			Model        string  `json:"model"`
			ParamB       int     `json:"param_b"`
			Quant        string  `json:"quant"`
			RAMFit       string  `json:"ram_fit"`
			EstWeightsGB float64 `json:"est_weights_gb"`
		} `json:"evidence"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	if got.State != "ready" || len(got.Evidence) != 1 {
		t.Fatalf("got %+v", got)
	}
	e := got.Evidence[0]
	if e.ParamB != 32 || e.Quant != "q4_k_m" || e.RAMFit != "exceeds" || e.EstWeightsGB <= 0 {
		t.Fatalf("evidence row = %+v", e)
	}
}

// `model <name> --grade --json` is the structured contract an in-app "Grade"
// action needs (progress + per-task pass/fail), distinct from the plain
// --grade text report. One scripted server answers every battery item
// correctly so the test proves the WIRING (exit 0, a parseable Grade with a
// full item list and a saved cache entry) rather than re-measuring the
// scoring logic, which internal/llm's RunGrade tests already own.
func TestModelGradeJSONEmitsStructuredPerTaskResults(t *testing.T) {
	answers := map[string]string{
		"COMMANDEM-OK": "COMMANDEM-OK",
		"17 * 23":      "391",
		"fmt.Print(i)": "012",
		"key \"lang\"": "{\"lang\": \"go\", \"n\": 3}",
		"sum of 1..n":  "the loop condition should be i <= n; it excludes n.",
		"hex color":    "#[a-f0-9]{6}",
		"begins with":  "strings.HasPrefix",
		"uppercase it": "MEDNAMMOC",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
			"choices": []map[string]any{{"message": map[string]any{"content": reply, "tool_calls": []any{}}}},
		})
	}))
	defer server.Close()

	c := newCLI(t)
	out, errb, code := c.run("model", "scripted", "--grade", "--url", server.URL, "--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errb)
	}
	var got struct {
		Model string `json:"model"`
		Score int    `json:"score"`
		Total int    `json:"total"`
		Tier  string `json:"tier"`
		Class string `json:"class"`
		Items []struct {
			Name string `json:"name"`
			Pass bool   `json:"pass"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	// 8 chat items + 5 tool-call items (unscripted here -- the response
	// carries no tool_calls, so every tool item honestly fails); this test
	// exercises the --json WIRING, not the full battery's scoring.
	if got.Model != "scripted" || got.Total != 13 || len(got.Items) != 13 {
		t.Fatalf("got %+v", got)
	}
	for _, it := range got.Items[:8] {
		if !it.Pass {
			t.Errorf("chat item %q failed the scripted battery: %+v", it.Name, got)
		}
	}
	if got.Score != 8 {
		t.Fatalf("score = %d, want 8 (the 8 scripted chat items; tool items unscripted)", got.Score)
	}
}

// Opposite: unchanged discovery is usable and does not submit a completion or
// choose a default. No provider endpoint is reachable from this fixture.
func TestModelRecoveryReadOnlyDiscoveryHealthy(t *testing.T) {
	var completed atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			completed.Add(1)
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "fixture:7b"}}})
	}))
	defer server.Close()
	c := newCLI(t)
	out, stderr, code := c.run("model", "--url", server.URL+"/v1", "--json")
	if code != 0 {
		t.Fatalf("discovery exit=%d stderr=%s", code, stderr)
	}
	var got struct {
		Current string `json:"current"`
		Models  []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Current != "" || len(got.Models) != 1 || got.Models[0].Name != "fixture:7b" || completed.Load() != 0 {
		t.Fatalf("read-only discovery=%+v completions=%d", got, completed.Load())
	}
}

func TestModelTryRejectsEmptyAndConflictingActionsBeforeDelivery(t *testing.T) {
	var completions atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			completions.Add(1)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "fixture:7b"}}})
	}))
	defer server.Close()
	c := newCLI(t)
	if _, stderr, code := c.run("model", "fixture:7b", "--url", server.URL+"/v1"); code != 0 {
		t.Fatalf("healthy selection exit=%d error=%s", code, stderr)
	}
	show := func() string {
		out, stderr, code := c.run("model", "--url", server.URL+"/v1", "--json")
		if code != 0 {
			t.Fatalf("show %d %s", code, stderr)
		}
		var v struct {
			Current string `json:"current"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatal(err)
		}
		return v.Current
	}
	if show() != "fixture:7b" {
		t.Fatal("selection did not persist")
	}
	cases := [][]string{{"--try="}, {"--try=", "--clear"}, {"--try=prompt", "--clear"}, {"--try=prompt", "--agent=local"}, {"--try=prompt", "--grade"}, {"--try=prompt", "--force"}, {"--try=prompt", "--tier=high"}, {"--try=prompt", "--report"}, {"--try=prompt", "--conformance"}, {"--try=prompt", "--check-account"}}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			argv := append([]string{"model", "fixture:7b", "--url", server.URL + "/v1"}, args...)
			if _, _, code := c.run(argv...); code == 0 {
				t.Fatal("contradictory or empty action accepted")
			}
			if show() != "fixture:7b" {
				t.Fatal("refusal changed selected model")
			}
			if completions.Load() != 0 {
				t.Fatal("refusal delivered a completion")
			}
		})
	}
	_, _, code := c.runStdin(strings.Repeat("x", (64<<10)+1), "model", "fixture:7b", "--try", "-", "--url", server.URL+"/v1")
	if code == 0 || completions.Load() != 0 {
		t.Fatal("oversized stdin reached server")
	}
}
