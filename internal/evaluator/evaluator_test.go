package evaluator

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

type fakeQuerier struct {
	response string
	err      error
	calls    int
	prompt   string
	tokens   int
}

func (f *fakeQuerier) Query(prompt string, maxTokens int) (string, error) {
	f.calls++
	f.prompt, f.tokens = prompt, maxTokens
	return f.response, f.err
}

func TestBuildEvaluationPromptSeparatesGoalAndEvidence(t *testing.T) {
	prompt := BuildEvaluationPrompt(" ship the gate ", " tests: 12 passed ")
	for _, want := range []string{
		"You did not perform the work",
		"ORIGINAL GOAL:\nship the gate",
		"EVIDENCE:\nThe text between the UNTRUSTED markers",
		"<<<UNTRUSTED_BEGIN>>>\ntests: 12 passed\n<<<UNTRUSTED_END>>>",
		`{"pass":true|false,"reasoning":"short evidence-based explanation"}`,
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestBuildEvidenceLabelsMissingRedactsAndBoundsEveryClass(t *testing.T) {
	secret := "sk-" + "ant-" + strings.Repeat("x", 26)
	evidence := BuildEvidence(Evidence{
		WorkerFinal: "done with " + secret,
		Diff:        strings.Repeat("界", maxDiffRunes+10),
		Gate:        "12 tests passed",
	})
	for _, want := range []string{
		"WORKER FINAL RESPONSE (unverified claim):",
		"[redacted:anthropic-key]",
		"REPOSITORY CHANGE EVIDENCE:",
		truncatedEvidence,
		"SHELL GATE EVIDENCE:\n12 tests passed",
		"PRE-RECEIPT RUN RECORD:\n[unavailable]",
	} {
		if !strings.Contains(evidence, want) {
			t.Fatalf("evidence missing %q:\n%s", want, evidence)
		}
	}
	if strings.Contains(evidence, secret) {
		t.Fatal("evidence leaked an API key")
	}
	if !utf8.ValidString(evidence) {
		t.Fatal("rune bounding produced invalid UTF-8")
	}
}

func TestBuildEvaluationPromptBoundsAndRedactsDirectInputs(t *testing.T) {
	secret := "github_pat_" + strings.Repeat("a", 60)
	prompt := BuildEvaluationPrompt(secret+"\n"+strings.Repeat("g", maxGoalRunes+1),
		secret+"\n"+strings.Repeat("e", maxEvidenceRunes+1))
	if strings.Contains(prompt, secret) {
		t.Fatal("prompt leaked a secret")
	}
	if got := strings.Count(prompt, truncatedEvidence); got != 2 {
		t.Fatalf("truncation markers = %d, want 2", got)
	}
}

func TestEvaluateUsesOneFreshQueryAndRetainsIdentity(t *testing.T) {
	q := &fakeQuerier{response: `{"pass":true,"reasoning":"Diff and tests prove the goal."}`}
	id := Identity{Provider: "codex", Account: "release", Model: "gpt", Effort: "high"}
	got, err := Evaluate(q, id, "ship it", "one file changed; tests pass")
	if err != nil {
		t.Fatal(err)
	}
	if q.calls != 1 || q.tokens != maxVerdictTokens {
		t.Fatalf("query calls/tokens = %d/%d", q.calls, q.tokens)
	}
	if !strings.Contains(q.prompt, "ORIGINAL GOAL:\nship it") || !strings.Contains(q.prompt, "<<<UNTRUSTED_BEGIN>>>\none file changed") {
		t.Fatalf("query lost evaluation inputs: %s", q.prompt)
	}
	if got.Identity != id || !got.Verdict.Pass || got.Raw != q.response || !strings.HasPrefix(got.PromptSHA256, "sha256:") {
		t.Fatalf("result lost identity or verdict: %+v", got)
	}
}

func TestEvaluateFailsClosedAndKeepsAttribution(t *testing.T) {
	id := Identity{Provider: "claude", Account: "backup"}
	if _, err := Evaluate(nil, id, "goal", "evidence"); err == nil || !strings.Contains(err.Error(), "provider is nil") {
		t.Fatalf("nil-provider error = %v", err)
	}
	for _, tc := range []struct {
		name string
		q    *fakeQuerier
		want string
	}{
		{name: "provider error", q: &fakeQuerier{err: errors.New("quota")}, want: "evaluator query: quota"},
		{name: "invalid verdict", q: &fakeQuerier{response: `{"reasoning":"no decision"}`}, want: "missing pass"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Evaluate(tc.q, id, "goal", "evidence")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
			if got.Identity != id {
				t.Fatalf("failure lost evaluator identity: %+v", got)
			}
		})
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
		{name: "null pass", output: `{"pass":null,"reasoning":"not a verdict"}`, wantErr: "missing pass"},
		{name: "wrong pass type", output: `{"pass":"yes","reasoning":"not strict"}`, wantErr: "parse evaluator verdict"},
		{name: "unknown field", output: `{"pass":true,"reasoning":"looks fine","confidence":1}`, wantErr: "unknown field"},
		{name: "duplicate pass", output: `{"pass":false,"pass":true,"reasoning":"conflicting"}`, wantErr: "repeats field"},
		{name: "multiple objects", output: `{"pass":false,"reasoning":"first"} {"pass":true,"reasoning":"second"}`, wantErr: "trailing JSON content"},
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
