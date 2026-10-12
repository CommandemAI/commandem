package planningsync

import "testing"

// emittedFailureCodes names every failure code actually produced by real
// (non-test) code at the time this test was written: the GitHub adapter's
// recognized runner vocabulary (see
// TestAdapterFailureCodeKnownRunnerVocabulary in githubadapter) plus the
// shared collabsync delivery lifecycle's lease_expired and
// invalid_push_result (internal/collabsync/capability_operations.go,
// internal/collabsync/forge_comment.go). It is asserted independently of
// KnownFailureCodes so a future edit that narrows the canonical vocabulary
// cannot silently stop recognizing a code something still emits.
var emittedFailureCodes = []string{
	"invalid_request", "login_mismatch", "repository_not_eligible",
	"invalid_issue", "invalid_reviewed_fields", "invalid_patch", "invalid_result",
	"invalid_response", "cli_unavailable", "cli_failed", "rate_limited",
	"authentication_failed", "permission_denied", "target_not_found",
	"validation_failed", "server_error", "network_unavailable", "mutation_failed",
	"lease_expired", "invalid_push_result",
}

func TestKnownFailureCodesAllowEveryEmittedCode(t *testing.T) {
	for _, code := range emittedFailureCodes {
		if !IsKnownFailureCode(code) {
			t.Errorf("emitted failure code %q must be in KnownFailureCodes", code)
		}
	}
}

func TestKnownFailureCodesRejectUnknownCode(t *testing.T) {
	// provider_throttle is deliberately NOT in the list: a grep across the
	// tree at landing time found it used only as a synthetic fixture value
	// in collabsync tests, never emitted by production code.
	for _, code := range []string{"provider_throttle", "arbitrary_adapter_text", "", "PROVIDER_THROTTLE"} {
		if IsKnownFailureCode(code) {
			t.Errorf("unknown code %q must not be accepted as a known failure code", code)
		}
	}
}
