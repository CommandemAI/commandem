// Package evaluator defines the pure contract for an independent model gate.
// Provider selection, spend consent, evidence collection, and receipt writing
// stay at the command/runtime boundary; this package only builds the bounded
// question and parses a verdict without inventing success.
package evaluator

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Verdict is the evaluator's decision. Reasoning is deliberately retained for
// operator review, but Pass is the only field that may open the gate.
type Verdict struct {
	Pass      bool   `json:"pass"`
	Reasoning string `json:"reasoning"`
}

// BuildEvaluationPrompt asks a fresh evaluator to judge evidence against the
// original goal. The worker's own completion prose is evidence, never authority.
func BuildEvaluationPrompt(goal, evidence string) string {
	return fmt.Sprintf(`You are an independent evaluator. You did not perform the work.
Judge whether the supplied evidence proves the original goal was completed.
Do not trust a worker's success claim by itself. Require concrete evidence for every material part of the goal.
If evidence is missing, ambiguous, self-contradictory, or only describes intended work, fail the gate.
Respond with STRICT JSON only -- no prose or code fences -- in exactly this shape:
{"pass":true|false,"reasoning":"short evidence-based explanation"}

ORIGINAL GOAL:
%s

EVIDENCE:
%s`, strings.TrimSpace(goal), strings.TrimSpace(evidence))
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
	var wire struct {
		Pass      *bool  `json:"pass"`
		Reasoning string `json:"reasoning"`
	}
	if err := json.Unmarshal([]byte(s[start:end+1]), &wire); err != nil {
		return Verdict{}, fmt.Errorf("parse evaluator verdict: %w", err)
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
