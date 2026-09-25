package evaluator

import (
	"strings"
	"testing"
)

func TestBuildEvaluationPromptSeparatesGoalAndEvidence(t *testing.T) {
	prompt := BuildEvaluationPrompt(" ship the gate ", " tests: 12 passed ")
	for _, want := range []string{
		"You did not perform the work",
		"ORIGINAL GOAL:\nship the gate",
		"EVIDENCE:\ntests: 12 passed",
		`{"pass":true|false,"reasoning":"short evidence-based explanation"}`,
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestParseVerdict(t *testing.T) {
	tests := []struct {
		name    string
		output  string
		want    Verdict
		wantErr string
	}{
		{name: "pass", output: `{"pass":true,"reasoning":"All required checks passed."}`, want: Verdict{Pass: true, Reasoning: "All required checks passed."}},
		{name: "explicit failure", output: `{"pass":false,"reasoning":"No integration evidence."}`, want: Verdict{Reasoning: "No integration evidence."}},
		{name: "fenced object", output: "```json\n{\"pass\":false,\"reasoning\":\"Missing receipt.\"}\n```", want: Verdict{Reasoning: "Missing receipt."}},
		{name: "missing pass", output: `{"reasoning":"Looks good."}`, wantErr: "missing pass"},
		{name: "missing reasoning", output: `{"pass":true,"reasoning":"  "}`, wantErr: "missing reasoning"},
		{name: "malformed", output: `{"pass":true,}`, wantErr: "parse evaluator verdict"},
		{name: "no object", output: "PASS", wantErr: "no JSON object"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseVerdict(tt.output)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("ParseVerdict() = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}
