package agents

import (
	"errors"
	"testing"
)

// TestAtCapacityIsCapacityNotQuota is unit G6's acceptance test
// (the accounts wizard design note (internal)): codex's "at capacity" wording and
// claude's HTTP 529 / "overloaded" wording must classify as CapacityError,
// never as QuotaExhaustedError -- and gemini's RESOURCE_EXHAUSTED / bare 429
// must keep classifying as quota, never capacity, since gemini spells a real
// backend-overload refusal differently and a 429 from gemini today means
// its own Profile is out of quota.
func TestAtCapacityIsCapacityNotQuota(t *testing.T) {
	cases := []struct {
		name         string
		provider     string
		detail       string
		wantCapacity bool
		wantQuota    bool
	}{
		{
			name:         "codex at capacity",
			provider:     "codex",
			detail:       "Selected model is at capacity. Please try a different model.",
			wantCapacity: true,
		},
		{
			name:         "claude 529 overloaded",
			provider:     "claude",
			detail:       "API Error: 529 overloaded",
			wantCapacity: true,
		},
		{
			name:         "claude overloaded_error stream type",
			provider:     "claude",
			detail:       `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			wantCapacity: true,
		},
		{
			name:         "codex server_overloaded error info",
			provider:     "codex",
			detail:       `{"error":{"message":"Selected model is at capacity. Please try a different model.","codex_error_info":"server_overloaded"}}`,
			wantCapacity: true,
		},
		{
			name:      "gemini resource exhausted stays quota",
			provider:  "gemini",
			detail:    "429 RESOURCE_EXHAUSTED: quota exceeded",
			wantQuota: true,
		},
		{
			name:      "gemini bare 429 stays quota",
			provider:  "gemini",
			detail:    "rpc error: code = 429",
			wantQuota: true,
		},
		{
			name:   "ordinary failure is neither",
			detail: "invalid API key",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capacityErr := ClassifyCapacityError(tc.provider, errors.New(tc.detail))
			var capacity *CapacityError
			gotCapacity := errors.As(capacityErr, &capacity)
			if gotCapacity != tc.wantCapacity {
				t.Fatalf("ClassifyCapacityError(%q) capacity-classified = %v, want %v", tc.detail, gotCapacity, tc.wantCapacity)
			}

			quotaErr := ClassifyQuotaError(tc.provider, "", errors.New(tc.detail))
			var quota *QuotaExhaustedError
			gotQuota := errors.As(quotaErr, &quota)
			if gotQuota != tc.wantQuota {
				t.Fatalf("ClassifyQuotaError(%q) quota-classified = %v, want %v", tc.detail, gotQuota, tc.wantQuota)
			}

			if tc.wantCapacity && gotQuota {
				t.Fatalf("%q classified as BOTH capacity and quota -- the two classes must stay disjoint", tc.detail)
			}
			if tc.wantQuota && IsCapacityError(tc.detail) {
				t.Fatalf("%q (a quota marker) also matched IsCapacityError -- capacity/quota markers overlapped", tc.detail)
			}
		})
	}
}

// TestClassifyCapacityErrorLeavesAlreadyClassifiedErrorsAlone proves the
// disjointness invariant from the OTHER direction: once an error is already
// typed (quota, or Commandem's own concurrency refusal), ClassifyCapacityError
// must never re-wrap or relabel it, even if its text happens to also contain
// a capacity-shaped substring.
func TestClassifyCapacityErrorLeavesAlreadyClassifiedErrorsAlone(t *testing.T) {
	quotaErr := ClassifyQuotaError("claude", "work", errors.New("usage limit reached; resets at 2026-10-14T00:00:00Z"))
	if got := ClassifyCapacityError("claude", quotaErr); got != quotaErr {
		t.Fatalf("ClassifyCapacityError re-wrapped an already-typed QuotaExhaustedError: %v", got)
	}

	capacityErr := ClassifyCapacityError("codex", errors.New("Selected model is at capacity."))
	if got := ClassifyCapacityError("codex", capacityErr); got != capacityErr {
		t.Fatalf("ClassifyCapacityError double-wrapped an already-typed CapacityError: %v", got)
	}

	if ClassifyCapacityError("claude", nil) != nil {
		t.Fatal("ClassifyCapacityError(nil) must return nil")
	}
}

// TestCapacityErrorMessage proves the Error() fallback text names the
// provider when no detail is attached, mirroring QuotaExhaustedError's own
// contract.
func TestCapacityErrorMessage(t *testing.T) {
	bare := &CapacityError{Provider: "codex"}
	if got := bare.Error(); got != "codex is temporarily at capacity" {
		t.Fatalf("Error() = %q", got)
	}
	detailed := &CapacityError{Provider: "codex", Detail: "Selected model is at capacity."}
	if got := detailed.Error(); got != "Selected model is at capacity." {
		t.Fatalf("Error() = %q, want the detail verbatim", got)
	}
	var nilErr *CapacityError
	if got := nilErr.Error(); got != "model temporarily at capacity" {
		t.Fatalf("nil CapacityError.Error() = %q", got)
	}
}
