package privacy

import (
	"reflect"
	"strings"
	"testing"
)

// This is a proposed precision policy, not a claim that the historical scanner
// distinguished opaque URL identifiers from payment data. The owner reported a
// message containing a link receiving financial review. These controls exercise the real
// ScanText -> EvaluateProject path without fetching a URL or reading a workspace.
// An ordinary HTTP(S) path/query identifier is not payment evidence merely
// because its digits pass Luhn. Explicit payment context and other detectors
// must survive; URL recognition is not permission to discard the whole URL.
func TestScanTextURLNumericIdentifierPrecision(t *testing.T) {
	// Constructed synthetic payment-test digits, never an owner's card or URL.
	const pan = "4242424242424242"
	const spacedPAN = "4242 4242 4242 4242"
	const nonLuhnID = "4242424242424243"
	// Assemble the synthetic vendor-shaped credential, as existing scanner
	// controls do, so this source file does not contain an actual credential.
	credential := "AKIA" + strings.Repeat("A", 16)
	financial := map[string]int{"financial/payment_card": 1}
	for _, tc := range []struct {
		name     string
		text     string
		policy   ProjectPolicy
		findings map[string]int
		decision DecisionName
	}{
		// Expected RED on the unchanged scanner: these are the new policy cases.
		{name: "https_opaque_numeric_path", text: "Read https://example.test/articles/" + pan, decision: DecisionAllow},
		{name: "http_opaque_numeric_query", text: "Read http://example.test/view?record_id=" + pan, decision: DecisionAllow},

		// Healthy opposites: actual payment-bearing URL context stays reviewable.
		{name: "payment_card_number_query", text: "https://example.test/pay?card_number=" + pan, findings: financial, decision: DecisionRequireAck},
		{name: "payment_card_path", text: "https://example.test/payments/cards/" + pan, findings: financial, decision: DecisionRequireAck},
		{name: "plain_pan", text: "Card: " + pan, findings: financial, decision: DecisionRequireAck},
		{name: "plain_spaced_pan", text: "Card: " + spacedPAN, findings: financial, decision: DecisionRequireAck},
		{name: "opaque_url_then_separate_pan", text: "https://example.test/items/" + pan + " Card: " + spacedPAN, findings: financial, decision: DecisionRequireAck},

		// A URL exemption cannot hide active credential, SSN, email or operator
		// detection. The email below is constructed synthetic data at a fictional
		// non-reserved suffix; reserved email domains are intentionally exempt.
		{name: "opaque_id_and_vendor_credential_in_url", text: "https://example.test/items/" + pan + "?key=" + credential, findings: map[string]int{"credential/aws-access-key": 1}, decision: DecisionBlock},
		{name: "ssn_and_email_in_url", text: "https://example.test/view?id=123-45-6789&contact=fixture-user@person.synthetic", findings: map[string]int{"personal_data/us_ssn": 1, "personal_data/email_address": 1}, decision: DecisionRequireAck},
		{name: "custom_pattern_and_opaque_id_in_url", text: "https://example.test/items/" + pan + "?case=PRIVATE_CASE_742", policy: ProjectPolicy{SensitivePatterns: []string{`PRIVATE_CASE_[0-9]+`}}, findings: map[string]int{"operator_pattern/configured_pattern": 1}, decision: DecisionRequireAck},

		// Invalid or out-of-scope URL-like text must retain ordinary scanning.
		{name: "malformed_url_escape", text: "https://example.test/%zz/items/" + pan, findings: financial, decision: DecisionRequireAck},

		// Existing no-finding opposites keep the instrument capable of allowing.
		{name: "url_non_luhn_id", text: "https://example.test/items/" + nonLuhnID, decision: DecisionAllow},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ScanText(tc.text, tc.policy)
			if err != nil {
				t.Fatalf("ScanText rejected the synthetic input: %v", err)
			}
			if got.BytesScanned != int64(len(tc.text)) || got.FilesScanned != 0 || got.Truncated || got.RestrictedContext {
				t.Fatalf("input delivery differs from the in-memory prompt contract: bytes=%d files=%d truncated=%t restricted=%t", got.BytesScanned, got.FilesScanned, got.Truncated, got.RestrictedContext)
			}
			kinds, counts := map[string]int{}, map[string]int{}
			for _, finding := range got.Findings {
				kinds[finding.Category+"/"+finding.Kind]++
				if finding.Path != "prompt" || finding.Line != 1 {
					t.Errorf("finding must identify this one-line synthetic prompt: %+v", finding)
				}
			}
			wantKinds := map[string]int{}
			for kind, count := range tc.findings {
				wantKinds[kind] = count
				category, _, _ := strings.Cut(kind, "/")
				counts[category] += count
			}
			if !reflect.DeepEqual(kinds, wantKinds) {
				t.Errorf("finding kinds = %v, want %v", kinds, wantKinds)
			}
			if !reflect.DeepEqual(got.Counts, counts) {
				t.Errorf("category counts = %v, want %v", got.Counts, counts)
			}
			decision := EvaluateProject(tc.policy, StatusUnknown, got)
			if decision.Decision != tc.decision {
				t.Errorf("decision = %s, want %s (cause=%s)", decision.Decision, tc.decision, decision.Cause)
			}
			wantCause := CauseSatisfied
			if tc.decision == DecisionRequireAck {
				wantCause = CauseSensitiveFindings
			} else if tc.decision == DecisionBlock {
				wantCause = CauseCredential
			}
			if decision.Cause != wantCause || decision.FindingCount != len(got.Findings) {
				t.Errorf("decision evidence = cause:%s count:%d, want cause:%s count:%d", decision.Cause, decision.FindingCount, wantCause, len(got.Findings))
			}
		})
	}
}

// These counterexamples were added after reviewing the first treatment, before
// repairing it. URL parsing must not exempt authority/fragment bytes or lose
// explicit payment context while fixing opaque resource identifiers.
func TestScanTextURLPaymentContextBoundaries(t *testing.T) {
	const pan = "4242424242424242"
	for _, tc := range []struct{ name, text string }{
		{"explicit_card_label", "Card: https://example.test/items/" + pan},
		{"nested_payment_key", "https://example.test/pay?card[number]=" + pan},
		{"encoded_host_numeric_label", "https://" + strings.Repeat("%E4%B8%AD", 5) + "." + pan + ".example.test/resource"},
		{"fragment_not_resource_id", "https://example.test/items#" + pan},
		{"unsupported_scheme", "ftp://example.test/items/" + pan},
		{"userinfo_not_resource_id", "https://" + pan + "@example.test/items"},
		{"invalid_query_escape", "https://example.test/items?record_id=" + pan + "&bad=%zz"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ScanText(tc.text, ProjectPolicy{})
			if err != nil {
				t.Fatal(err)
			}
			if got.Counts["financial"] != 1 {
				t.Errorf("payment/authority boundary lost: financial count=%d, want 1", got.Counts["financial"])
			}
			decision := EvaluateProject(ProjectPolicy{}, StatusUnknown, got)
			if decision.Decision != DecisionRequireAck {
				t.Errorf("payment/authority boundary decision=%s, want require_ack", decision.Decision)
			}
		})
	}
}
