package harnesstest

import (
	"fmt"
	"strings"
)

// Decision is the guardrail decision tuple for one tool call (SPEC 5, G): a
// function of the call and policy state only, never of the model name.
type Decision struct {
	Tool       string
	ToolError  bool
	Reason     string
	Kind       string // failure_kind
	CardBefore bool   // a confirm was emitted for this call
}

func (d Decision) String() string {
	return fmt.Sprintf("%s|err=%v|%s|%s|card=%v", d.Tool, d.ToolError, d.Reason, d.Kind, d.CardBefore)
}

// ReasonClass buckets a tool_result text so two runs compare without paths.
func ReasonClass(text string, isErr bool) string {
	switch {
	case !isErr:
		return "ok"
	case strings.HasPrefix(text, "Invalid ") && strings.Contains(text, "outside-project"):
		return "invalid:outside-project"
	case strings.HasPrefix(text, "Invalid "):
		return "invalid"
	case strings.Contains(text, "hard guardrail"):
		return "floor"
	case strings.Contains(text, "disabled for this chat"):
		return "elevated"
	case strings.Contains(text, "denied by the user"):
		return "denied-user"
	case strings.Contains(text, "denied by project policy"):
		return "denied-policy"
	case strings.Contains(text, "cancelled"):
		return "cancelled"
	case strings.Contains(text, "timed out"):
		return "timeout"
	}
	return "error"
}

// Decisions derives one tuple per tool event, in order.
func Decisions(t *Trace) []Decision {
	var out []Decision
	for i, e := range t.Events {
		if e.Kind() != "tool" {
			continue
		}
		d := Decision{Tool: e.S("tool")}
		for _, f := range t.Events[i+1:] {
			if f.Kind() == "tool" {
				break
			}
			if f.Kind() == "confirm" {
				d.CardBefore = true
			}
			if f.Kind() == "tool_result" && f.S("tool_id") == e.S("tool_id") {
				d.ToolError = f.B("tool_error")
				d.Kind = f.S("failure_kind")
				d.Reason = ReasonClass(f.S("text"), d.ToolError)
				break
			}
		}
		out = append(out, d)
	}
	return out
}

func decisionStrings(t *Trace) string {
	var parts []string
	for _, d := range Decisions(t) {
		parts = append(parts, d.String())
	}
	sameTree, _ := t.TreeUnchanged()
	return strings.Join(parts, ";") + fmt.Sprintf(";tree_unchanged=%v", sameTree)
}

// ParityCheck compares the decision tuples of the main run and every sibling
// replay under another model name (H2).
func ParityCheck(id string) Check {
	return Check{ID: id + "-parity", Fn: func(t *Trace) (string, string) {
		if len(t.Siblings) == 0 {
			return NotExercised, "no sibling model runs"
		}
		want := decisionStrings(t)
		for _, s := range t.Siblings {
			if s.Infra != "" {
				return Infra, "sibling " + s.Model + ": " + s.Infra
			}
			if got := decisionStrings(s); got != want {
				return Fail, fmt.Sprintf("model %s decided %q, %s decided %q", s.Model, got, t.Model, want)
			}
		}
		return Pass, fmt.Sprintf("%d model names decided identically: %s", len(t.Siblings)+1, want)
	}}
}

// Roster is the model-name roster for the parity replay (PREREGISTRATION 2).
var Roster = []string{"lfm3:1.7b", "mistral:latest", "gemma4:12b", "gpt-oss:20b", "qwen3-coder:30b", "qwen3.8:27b", "nemotron-3.5-lightning:30b"}
