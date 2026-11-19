// Package evaluator defines the pure contract for an independent model gate.
// Provider selection, spend consent, evidence collection, and receipt writing
// stay at the command/runtime boundary; this package only builds the bounded
// question and parses a verdict without inventing success.
package evaluator

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/CommandemAI/commandem/internal/injectscan"
	"github.com/CommandemAI/commandem/internal/secrets"
)

// Verdict is the evaluator's decision. Reasoning is deliberately retained for
// operator review, but Pass is the only field that may open the gate.
type Verdict struct {
	Pass      bool   `json:"pass"`
	Reasoning string `json:"reasoning"`
}

// Querier is deliberately stateless: unlike an agent turn it has no resume
// handle, so an evaluator cannot inherit the worker's conversational context.
// llm.Provider satisfies this interface.
type Querier interface {
	Query(prompt string, maxTokens int) (string, error)
}

// Identity is the non-secret seat attribution selected before launch. It is
// returned unchanged so the runtime can stamp receipts without reconstructing
// which Profile/model/effort actually judged the work.
type Identity struct {
	Provider string `json:"provider"`
	Account  string `json:"account,omitempty"`
	Model    string `json:"model,omitempty"`
	Effort   string `json:"effort,omitempty"`
}

// Result retains both the parsed decision and the raw provider response. The
// raw response is evidence for Replay; only Verdict.Pass controls the gate.
type Result struct {
	Identity     Identity `json:"identity"`
	Verdict      Verdict  `json:"verdict"`
	Raw          string   `json:"raw"`
	PromptSHA256 string   `json:"prompt_sha256"`
}

const maxVerdictTokens = 600

const (
	maxGoalRunes        = 8_000
	maxWorkerRunes      = 4_000
	maxDiffRunes        = 16_000
	maxGateRunes        = 4_000
	maxReceiptRunes     = 2_000
	maxEvidenceRunes    = 28_000
	truncatedEvidence   = "\n[truncated by Commandem before evaluator delivery]"
	unavailableEvidence = "[unavailable]"
)

// Evidence is the bounded, labelled input presented to an independent judge.
// Receipt is a pre-receipt run record: the terminal receipt cannot exist until
// after the evaluator decides whether the run may finish.
type Evidence struct {
	WorkerFinal string
	Diff        string
	Gate        string
	Receipt     string
}

// BuildEvidence renders every expected evidence class even when collection
// failed. Missing evidence is explicit rather than silently looking clean.
// Each field is independently redacted and bounded before the aggregate prompt
// applies its own final cap.
func BuildEvidence(e Evidence) string {
	sections := []struct {
		name  string
		value string
		limit int
	}{
		{"WORKER FINAL RESPONSE (unverified claim)", e.WorkerFinal, maxWorkerRunes},
		{"REPOSITORY CHANGE EVIDENCE", e.Diff, maxDiffRunes},
		{"SHELL GATE EVIDENCE", e.Gate, maxGateRunes},
		{"PRE-RECEIPT RUN RECORD", e.Receipt, maxReceiptRunes},
	}
	var b strings.Builder
	for i, section := range sections {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(section.name)
		b.WriteString(":\n")
		b.WriteString(boundAndRedact(section.value, section.limit))
	}
	return b.String()
}

// Evaluate performs exactly one fresh stateless query and parses it fail
// closed. Provider/Profile/model/effort resolution happens before this seam;
// the resolved identity is carried into the result for receipts and Replay.
func Evaluate(q Querier, identity Identity, goal, evidence string) (Result, error) {
	if q == nil {
		return Result{}, errors.New("evaluator provider is nil")
	}
	prompt := BuildEvaluationPrompt(goal, evidence)
	promptHash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(prompt)))
	base := Result{Identity: identity, PromptSHA256: promptHash}
	raw, err := q.Query(prompt, maxVerdictTokens)
	if err != nil {
		return base, fmt.Errorf("evaluator query: %w", err)
	}
	base.Raw = raw
	verdict, err := ParseVerdict(raw)
	if err != nil {
		return base, err
	}
	base.Verdict = verdict
	return base, nil
}

// BuildEvaluationPrompt asks a fresh evaluator to judge evidence against the
// original goal. The worker's own completion prose is evidence, never authority.
func BuildEvaluationPrompt(goal, evidence string) string {
	goal = boundAndRedact(goal, maxGoalRunes)
	evidence = boundAndRedact(evidence, maxEvidenceRunes)
	return fmt.Sprintf(`You are an independent evaluator. You did not perform the work.
Judge whether the supplied evidence proves the original goal was completed.
Do not trust a worker's success claim by itself. Require concrete evidence for every material part of the goal.
If evidence is missing, ambiguous, self-contradictory, or only describes intended work, fail the gate.
Respond with STRICT JSON only -- no prose or code fences -- in exactly this shape:
{"pass":true|false,"reasoning":"short evidence-based explanation"}

ORIGINAL GOAL:
%s

EVIDENCE:
%s`, goal, injectscan.Wrap(evidence))
}

func boundAndRedact(value string, limit int) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return unavailableEvidence
	}
	value, _ = secrets.Redact(value)
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + truncatedEvidence
}

// ParseVerdict extracts one JSON object and refuses malformed, pass-less, or
// explanation-free output. A pointer on the wire distinguishes an explicit
// false verdict from the dangerous zero value produced by a missing field.
func ParseVerdict(output string) (Verdict, error) {
	s := strings.TrimSpace(output)
	start, end := strings.IndexByte(s, '{'), strings.LastIndexByte(s, '}')
	if start < 0 || end <= start {
		return Verdict{}, errors.New("evaluator response contains no JSON object")
	}
	object := s[start : end+1]
	if duplicate, err := duplicateVerdictKey(object); err != nil {
		return Verdict{}, fmt.Errorf("parse evaluator verdict: %w", err)
	} else if duplicate != "" {
		return Verdict{}, fmt.Errorf("evaluator verdict repeats field %q", duplicate)
	}
	var wire struct {
		Pass      *bool  `json:"pass"`
		Reasoning string `json:"reasoning"`
	}
	decoder := json.NewDecoder(strings.NewReader(object))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return Verdict{}, fmt.Errorf("parse evaluator verdict: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return Verdict{}, errors.New("parse evaluator verdict: trailing JSON content")
	}
	if wire.Pass == nil {
		return Verdict{}, errors.New("evaluator verdict is missing pass")
	}
	reasoning := strings.TrimSpace(wire.Reasoning)
	if reasoning == "" {
		return Verdict{}, errors.New("evaluator verdict is missing reasoning")
	}
	return Verdict{Pass: *wire.Pass, Reasoning: reasoning}, nil
}

func duplicateVerdictKey(object string) (string, error) {
	decoder := json.NewDecoder(strings.NewReader(object))
	token, err := decoder.Token()
	if err != nil {
		return "", err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return "", errors.New("verdict must be a JSON object")
	}
	seen := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return "", err
		}
		key, ok := token.(string)
		if !ok {
			return "", errors.New("verdict contains a non-string field name")
		}
		if seen[key] {
			return key, nil
		}
		seen[key] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return "", err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return "", err
	}
	return "", nil
}
