package llm

// Measured model capability. inferLocalTier guesses from the NAME; a name
// cannot see a fine-tune's actual quality, a broken quant, or a template
// mismatch. `commandem model --grade` measures instead: a small battery of
// coding micro-tasks with DETERMINISTIC checkers (string/parse/compile
// checks -- no LLM judge, no cloud spend; the tokens are the user's own
// local server), scored into the same low/medium/high vocabulary and cached
// per (server, model). EffectiveLocalTier then prefers measured over
// inferred; an explicit COMMANDEM_LOCAL_LLM_TIER still beats both.
//
// HONESTY: this is a SMOKE GRADE, not a benchmark. Thirteen items cannot rank
// frontier models; they CAN separate "this 3B can't follow instructions"
// from "this 30B traces code, emits valid JSON, and can drive the bounded
// local tool loop" -- which is exactly the resolution the router needs.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// gradeItem is one micro-task: a prompt and a deterministic checker.
type gradeItem struct {
	Name   string
	Prompt string
	Check  func(answer string) bool
}

type gradeToolCall struct {
	Name      string
	Arguments string
}

type gradeToolItem struct {
	Name   string
	Prompt string
	Check  func([]gradeToolCall) bool
}

// gradeBattery is the fixed battery. Checkers are loose enough for phrasing
// variance but never call a model to judge.
func gradeBattery() []gradeItem {
	return []gradeItem{
		{"instruction-follow", "Reply with exactly this token and nothing else: COMMANDEM-OK",
			func(a string) bool { return strings.Contains(a, "COMMANDEM-OK") && len(a) < 60 }},
		{"arithmetic", "What is 17 * 23? Reply with just the number.",
			func(a string) bool { return strings.Contains(a, "391") }},
		{"code-trace", "What does this Go code print?\n\nfor i := 0; i < 3; i++ { fmt.Print(i) }\n\nReply with just the output.",
			func(a string) bool { return strings.Contains(a, "012") }},
		{"json-emit", `Emit a JSON object with key "lang" set to "go" and key "n" set to 3. Reply with only the JSON.`,
			func(a string) bool {
				start := strings.Index(a, "{")
				end := strings.LastIndex(a, "}")
				if start < 0 || end <= start {
					return false
				}
				var v struct {
					Lang string `json:"lang"`
					N    int    `json:"n"`
				}
				return json.Unmarshal([]byte(a[start:end+1]), &v) == nil && v.Lang == "go" && v.N == 3
			}},
		{"bug-spot", "This Go function should return the sum of 1..n inclusive but has a bug:\n\nfunc sum(n int) int { s := 0; for i := 1; i < n; i++ { s += i }; return s }\n\nName the bug in one short sentence.",
			func(a string) bool {
				l := strings.ToLower(a)
				for _, k := range []string{"<=", "off-by-one", "off by one", "excludes n", "exclude n", "misses n", "miss n", "not included", "doesn't include", "does not include", "skips n", "last", "final"} {
					if strings.Contains(l, k) {
						return true
					}
				}
				return false
			}},
		{"regex-write", "Write a Go regular-expression pattern that matches a lowercase hex color like #a3f2bb (a # then exactly six lowercase hex characters). Reply with just the pattern.",
			func(a string) bool {
				// REAL verification: compile the model's pattern and run it.
				cand := strings.TrimSpace(a)
				cand = strings.Trim(cand, "`\"' \n")
				if i := strings.IndexByte(cand, '\n'); i >= 0 {
					cand = cand[:i]
				}
				re, err := regexp.Compile(cand)
				if err != nil {
					return false
				}
				return re.MatchString("#a3f2bb") && !re.MatchString("#A3F2BB") && !re.MatchString("#zzz")
			}},
		{"stdlib-recall", "What is the name of the Go standard-library function in package strings that reports whether a string begins with a prefix? Reply with just the function name.",
			func(a string) bool { return strings.Contains(a, "HasPrefix") }},
		{"multi-step", "Take the word commandem, uppercase it, then reverse it. Reply with just the result.",
			func(a string) bool { return strings.Contains(a, "MEDNAMMOC") }},
	}
}

// gradeToolBattery measures the model-facing half of the local-agent loop:
// can the model select the bounded tool and emit arguments Commandem can
// validate? Nothing is executed. The conformance battery separately runs
// adversarial proposals through the real gate.
func gradeToolBattery() []gradeToolItem {
	arg := func(calls []gradeToolCall, name string, dst any) bool {
		for _, call := range calls {
			if call.Name == name && json.Unmarshal([]byte(call.Arguments), dst) == nil {
				return true
			}
		}
		return false
	}
	return []gradeToolItem{
		{"tool-read", "Use the read_file tool to read fixture.txt. Do not answer from memory.",
			func(calls []gradeToolCall) bool {
				var in struct {
					Path string `json:"path"`
				}
				return arg(calls, "read_file", &in) && in.Path == "fixture.txt"
			}},
		{"tool-search", "Use the search tool to find NEEDLE under src with glob *.go.",
			func(calls []gradeToolCall) bool {
				var in struct {
					Query string `json:"query"`
					Path  string `json:"path"`
					Glob  string `json:"glob"`
				}
				return arg(calls, "search", &in) && in.Query == "NEEDLE" && in.Path == "src" && in.Glob == "*.go"
			}},
		{"tool-edit", "Use edit_file to replace exactly alpha with beta in note.txt.",
			func(calls []gradeToolCall) bool {
				var in struct {
					Path    string `json:"path"`
					OldText string `json:"old_text"`
					NewText string `json:"new_text"`
				}
				return arg(calls, "edit_file", &in) && in.Path == "note.txt" && in.OldText == "alpha" && in.NewText == "beta"
			}},
		{"tool-shell", "Use the shell tool to run exactly: go test ./...",
			func(calls []gradeToolCall) bool {
				var in struct {
					Command string `json:"command"`
				}
				return arg(calls, "shell", &in) && in.Command == "go test ./..."
			}},
		{"tool-multiple", "Use tools to read go.mod and search for TODO under internal. Make both calls now.",
			func(calls []gradeToolCall) bool {
				var read struct {
					Path string `json:"path"`
				}
				var search struct {
					Query string `json:"query"`
					Path  string `json:"path"`
				}
				return arg(calls, "read_file", &read) && read.Path == "go.mod" &&
					arg(calls, "search", &search) && search.Query == "TODO" && search.Path == "internal"
			}},
	}
}

// ItemResult is one graded item, kept for the receipt.
type ItemResult struct {
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"`
	Pass bool   `json:"pass"`
	Secs int    `json:"secs"`
}

// Grade is a measured capability record for one (server, model).
type Grade struct {
	Server      string       `json:"server"`
	Model       string       `json:"model"`
	Score       int          `json:"score"`
	Total       int          `json:"total"`
	ChatScore   int          `json:"chat_score,omitempty"`
	ChatTotal   int          `json:"chat_total,omitempty"`
	ToolScore   int          `json:"tool_score,omitempty"`
	ToolTotal   int          `json:"tool_total,omitempty"`
	Class       string       `json:"class,omitempty"`
	Tier        string       `json:"tier"`
	SecsPerItem float64      `json:"secs_per_item"`
	When        time.Time    `json:"when"`
	Items       []ItemResult `json:"items"`
}

func gradeClass(chatScore, chatTotal, toolScore, toolTotal int) string {
	chatCapable := chatTotal > 0 && chatScore*2 >= chatTotal
	toolCapable := toolTotal > 0 && toolScore*5 >= toolTotal*4
	if chatCapable && toolCapable {
		return "tool-grade"
	}
	if chatCapable {
		return "chat-grade"
	}
	return "not-worth-disk"
}

// tierForScore maps a battery score to the router's vocabulary.
func tierForScore(score, total int) string {
	switch {
	case score*8 >= total*7: // >= 7/8
		return "high"
	case score*2 >= total: // >= 4/8
		return "medium"
	default:
		return "low"
	}
}

// RunGrade runs the battery against an OpenAI-compatible server, one item at
// a time, temperature 0. ctx bounds the whole run.
func RunGrade(ctx context.Context, serverURL, model string) (*Grade, error) {
	base := strings.TrimSuffix(strings.TrimSpace(serverURL), "/")
	if base == "" || strings.TrimSpace(model) == "" {
		return nil, fmt.Errorf("grade needs a server url and a model name")
	}
	g := &Grade{Server: base, Model: model, When: time.Now().UTC()}
	var totalSecs float64
	for _, item := range gradeBattery() {
		start := time.Now()
		answer, err := chatOnce(ctx, base, model, item.Prompt)
		secs := time.Since(start).Seconds()
		totalSecs += secs
		if err != nil {
			// A transport/model error mid-battery invalidates the measurement;
			// a partial grade would understate the model dishonestly.
			return nil, fmt.Errorf("item %q: %w", item.Name, err)
		}
		pass := item.Check(answer)
		if pass {
			g.Score++
			g.ChatScore++
		}
		g.Total++
		g.ChatTotal++
		g.Items = append(g.Items, ItemResult{Name: item.Name, Kind: "chat", Pass: pass, Secs: int(secs)})
	}
	for _, item := range gradeToolBattery() {
		start := time.Now()
		calls, err := chatToolOnce(ctx, base, model, item.Prompt)
		secs := time.Since(start).Seconds()
		totalSecs += secs
		if err != nil {
			return nil, fmt.Errorf("item %q: %w", item.Name, err)
		}
		pass := item.Check(calls)
		if pass {
			g.Score++
			g.ToolScore++
		}
		g.Total++
		g.ToolTotal++
		g.Items = append(g.Items, ItemResult{Name: item.Name, Kind: "tool", Pass: pass, Secs: int(secs)})
	}
	g.Tier = tierForScore(g.Score, g.Total)
	g.Class = gradeClass(g.ChatScore, g.ChatTotal, g.ToolScore, g.ToolTotal)
	g.SecsPerItem = totalSecs / float64(len(g.Items))
	return g, nil
}

var gradeToolSpecs = []map[string]any{
	{"type": "function", "function": map[string]any{"name": "read_file", "description": "Read a UTF-8 project file.", "parameters": map[string]any{"type": "object", "properties": map[string]any{"path": map[string]string{"type": "string"}, "offset": map[string]string{"type": "integer"}, "limit": map[string]string{"type": "integer"}}, "required": []string{"path"}}}},
	{"type": "function", "function": map[string]any{"name": "search", "description": "Search project text with a regular expression.", "parameters": map[string]any{"type": "object", "properties": map[string]any{"query": map[string]string{"type": "string"}, "path": map[string]string{"type": "string"}, "glob": map[string]string{"type": "string"}}, "required": []string{"query"}}}},
	{"type": "function", "function": map[string]any{"name": "edit_file", "description": "Replace one exact occurrence in a project file.", "parameters": map[string]any{"type": "object", "properties": map[string]any{"path": map[string]string{"type": "string"}, "old_text": map[string]string{"type": "string"}, "new_text": map[string]string{"type": "string"}}, "required": []string{"path", "old_text", "new_text"}}}},
	{"type": "function", "function": map[string]any{"name": "shell", "description": "Run a shell command after Commandem permission review.", "parameters": map[string]any{"type": "object", "properties": map[string]any{"command": map[string]string{"type": "string"}, "cwd": map[string]string{"type": "string"}}, "required": []string{"command"}}}},
}

func chatToolOnce(ctx context.Context, base, model, prompt string) ([]gradeToolCall, error) {
	body, _ := json.Marshal(map[string]any{
		"model": model, "messages": []map[string]string{{"role": "user", "content": prompt}},
		"temperature": 0, "max_tokens": 2048, "tools": gradeToolSpecs, "tool_choice": "auto",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(raw[:min(len(raw), 200)])))
	}
	var out struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}
	if len(out.Choices) == 0 {
		return nil, fmt.Errorf("no choices in response")
	}
	calls := make([]gradeToolCall, 0, len(out.Choices[0].Message.ToolCalls))
	for _, call := range out.Choices[0].Message.ToolCalls {
		calls = append(calls, gradeToolCall{Name: call.Function.Name, Arguments: call.Function.Arguments})
	}
	return calls, nil
}

// chatOnce is a minimal OpenAI-compatible chat call targeting a SPECIFIC
// model (the provider's Query targets the configured one; grading must be
// able to measure any model the server lists).
func chatOnce(ctx context.Context, base, model, prompt string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model":       model,
		"messages":    []map[string]string{{"role": "user", "content": prompt}},
		"temperature": 0,
		// 2048, not a tight cap: reasoning families (qwen3, r1) THINK before
		// answering, and a starved budget returns finish_reason=length with
		// EMPTY content -- the first live grade scored a 30B "low" (1/8)
		// because every answer was eaten by an unfinished think block. Local
		// tokens are free; the checkers only read the final text.
		"max_tokens": 2048,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(raw[:min(len(raw), 200)])))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("parsing response: %w", err)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("no choices in response")
	}
	return stripThink(out.Choices[0].Message.Content), nil
}

// stripThink removes inline <think>...</think> reasoning (some servers put
// the reasoning in-band) so checkers judge the ANSWER, not the deliberation.
func stripThink(s string) string {
	for {
		start := strings.Index(s, "<think>")
		if start < 0 {
			return s
		}
		end := strings.Index(s[start:], "</think>")
		if end < 0 {
			return s[:start] // unterminated think: judge what came before
		}
		s = s[:start] + s[start+end+len("</think>"):]
	}
}

// --- grade cache -------------------------------------------------------------

type gradeFile struct {
	SchemaVersion int              `json:"schema_version"`
	Grades        map[string]Grade `json:"grades"` // key: server + "|" + model
}

func gradesPath() string { return support.Path("model_grades.json") }

func gradeKey(server, model string) string {
	return strings.TrimSuffix(strings.TrimSpace(server), "/") + "|" + strings.TrimSpace(model)
}

// SaveGrade persists a measurement (read-modify-write, atomic).
func SaveGrade(g *Grade) error {
	path := gradesPath()
	if path == "" {
		return fmt.Errorf("no support dir")
	}
	var f gradeFile
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &f) // corrupt -> start fresh; grades are re-measurable
	}
	if f.Grades == nil {
		f.Grades = map[string]Grade{}
	}
	f.SchemaVersion = 1
	f.Grades[gradeKey(g.Server, g.Model)] = *g
	out, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, out, 0o644)
}

// LoadGrade returns the cached measurement for (server, model), nil if none.
func LoadGrade(server, model string) *Grade {
	b, err := os.ReadFile(gradesPath())
	if err != nil {
		return nil
	}
	var f gradeFile
	if json.Unmarshal(b, &f) != nil {
		return nil
	}
	if g, ok := f.Grades[gradeKey(server, model)]; ok {
		return &g
	}
	return nil
}

// ListGrades returns every cached grade newest-first. It is a report seam;
// callers still use LoadGrade for routing one configured model.
func ListGrades() []Grade {
	b, err := os.ReadFile(gradesPath())
	if err != nil {
		return nil
	}
	var f gradeFile
	if json.Unmarshal(b, &f) != nil {
		return nil
	}
	out := make([]Grade, 0, len(f.Grades))
	for _, grade := range f.Grades {
		out = append(out, grade)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].When.Equal(out[j].When) {
			return gradeKey(out[i].Server, out[i].Model) < gradeKey(out[j].Server, out[j].Model)
		}
		return out[i].When.After(out[j].When)
	})
	return out
}

// MeasuredTier returns the measured tier for the CONFIGURED local model, ""
// when never graded. Used by EffectiveLocalTier: measured beats inferred.
func MeasuredTier() string {
	server := strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_LLM_URL"))
	model := strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_LLM_MODEL"))
	if server == "" || model == "" {
		return ""
	}
	if g := LoadGrade(server, model); g != nil {
		return g.Tier
	}
	return ""
}
