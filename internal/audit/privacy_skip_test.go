package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacygate"
)

type privacyDispositionQuerier struct {
	out   string
	err   error
	calls int
}

func (q *privacyDispositionQuerier) Query(string, int) (string, error) {
	q.calls++
	return q.out, q.err
}

func privacyDispositionWire(t *testing.T, value any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	return object
}

// Uses only existing Run/Judge/Querier API on the baseline. Missing additive
// output fields fail semantically after the fake judge is actually invoked.
func TestRunDisclosesOnlyTypedPrivacyRefusalsAsSkipped(t *testing.T) {
	refusal := &privacygate.Refusal{Result: privacygate.Result{
		Provider: "claude", Account: "fixture",
		Decision: privacy.Decision{Decision: privacy.DecisionRequireAck,
			Classification: privacy.ClassificationInternal, Reason: "local scan found sensitive context"},
	}}
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"direct", refusal, "skipped"},
		{"wrapped", fmt.Errorf("adapter: %w", refusal), "skipped"},
		{"lookalike", errors.New(refusal.Error()), "failed"},
		{"canceled", context.Canceled, "failed"},
		{"canceled_with_refusal", errors.Join(context.Canceled, refusal), "failed"},
		{"deadline_with_refusal", errors.Join(context.DeadlineExceeded, refusal), "failed"},
		{"deadline", context.DeadlineExceeded, "failed"},
		{"process", errors.New("process exited 7"), "failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := &privacyDispositionQuerier{out: "MUST_NOT_BECOME_FINDINGS", err: tc.err}
			result := Run([]Judge{{Name: "claude", Q: q}}, "fixture prompt")
			if q.calls != 1 || len(result) != 1 {
				t.Fatal("exact fake judge delivery was not observed")
			}
			wire := privacyDispositionWire(t, result[0])
			if wire["status"] != tc.want {
				t.Errorf("status=%v, want %s", wire["status"], tc.want)
			}
			if result[0].Findings != "" {
				t.Error("errored query manufactured findings")
			}
			if tc.want == "skipped" {
				if wire["skip_reason"] != "privacy_gate" {
					t.Errorf("skip_reason=%v", wire["skip_reason"])
				}
				if wire["classification"] != "internal" {
					t.Errorf("classification=%v", wire["classification"])
				}
			} else if wire["skip_reason"] != nil {
				t.Errorf("ordinary failure became skip: %v", wire["skip_reason"])
			}
		})
	}
}

func TestRunTypedPrivacySkipDoesNotSerializeRawRefusalContext(t *testing.T) {
	const canary = "fixture-private-context-not-an-actual-secret"
	refusal := &privacygate.Refusal{Result: privacygate.Result{
		Project: canary, Provider: "claude", Account: canary,
		Decision: privacy.Decision{Decision: privacy.DecisionBlock,
			Classification: privacy.ClassificationRestricted, Reason: canary},
	}}
	q := &privacyDispositionQuerier{err: fmt.Errorf("%s: %w", canary, refusal)}
	result := Run([]Judge{{Name: "claude", Q: q}}, "fixture prompt")
	if q.calls != 1 {
		t.Fatal("fake refusal query not delivered exactly once")
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), canary) {
		t.Error("typed skip leaked arbitrary refusal context")
	}
	wire := privacyDispositionWire(t, result[0])
	if wire["status"] != "skipped" || wire["skip_reason"] != "privacy_gate" || wire["classification"] != "restricted" {
		t.Errorf("missing fixed typed privacy disposition: status=%v reason=%v classification=%v",
			wire["status"], wire["skip_reason"], wire["classification"])
	}
}

func TestRunMixedPrivacySkipKeepsCompletedAndFailedSeatsInOrder(t *testing.T) {
	refusal := &privacygate.Refusal{Result: privacygate.Result{Decision: privacy.Decision{
		Decision: privacy.DecisionBlock, Classification: privacy.ClassificationConfidential}}}
	qs := []*privacyDispositionQuerier{
		{err: refusal}, {out: "NO SIGNIFICANT FINDINGS"}, {err: errors.New("network unavailable")},
	}
	result := Run([]Judge{{Name: "blocked", Q: qs[0]}, {Name: "healthy", Q: qs[1]},
		{Name: "broken", Q: qs[2]}}, "fixture prompt")
	if len(result) != 3 {
		t.Fatalf("lost seats: %d", len(result))
	}
	names := []string{"blocked", "healthy", "broken"}
	statuses := []string{"skipped", "completed", "failed"}
	for i, item := range result {
		if item.Judge != names[i] || qs[i].calls != 1 {
			t.Errorf("seat %d order/delivery changed", i)
		}
		if got := privacyDispositionWire(t, item)["status"]; got != statuses[i] {
			t.Errorf("seat %d status=%v want %s", i, got, statuses[i])
		}
	}
	if result[1].Findings != "NO SIGNIFICANT FINDINGS" || result[0].Findings != "" || result[2].Findings != "" {
		t.Error("skip/failure must stay distinct from completed clean audit")
	}
}
