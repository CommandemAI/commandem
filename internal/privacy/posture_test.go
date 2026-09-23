package privacy

import (
	"strings"
	"testing"
	"time"
)

func TestAnthropicProviderPostureRegistry(t *testing.T) {
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)

	consumer := Evaluate("anthropic", "consumer", "subscription", now)
	if consumer.Status != StatusUnknown || consumer.Reason != "current_policy_evidence" {
		t.Fatalf("consumer posture = %#v, want current evidence with unknown account setting", consumer)
	}
	if consumer.SettingsURL != AnthropicModelImprovementURL || len(consumer.Evidence) != 1 {
		t.Fatalf("consumer evidence/settings missing: %#v", consumer)
	}

	commercial := Evaluate("anthropic", "commercial", "api_key", now)
	if commercial.Status != StatusVerifiedNoTraining || commercial.RegistryRevision != RegistryRevision {
		t.Fatalf("commercial posture = %#v, want current verified registry fact", commercial)
	}
	if !strings.HasPrefix(commercial.Evidence[0].SourceURL, "https://privacy.claude.com/") {
		t.Fatalf("commercial source = %q, want first-party policy", commercial.Evidence[0].SourceURL)
	}

	expired := Evaluate("anthropic", "commercial", "api_key", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if expired.Status != StatusUnknown || expired.Reason != "policy_evidence_expired" {
		t.Fatalf("expired posture = %#v, want fail-closed unknown", expired)
	}
}

func TestProviderPostureRegistryUnknownAndDefensiveCopy(t *testing.T) {
	unknown := Evaluate("new-provider", "consumer", "oauth", time.Now())
	if unknown.Status != StatusUnknown || unknown.Reason != "unrecognized_provider_posture" {
		t.Fatalf("unknown posture = %#v", unknown)
	}

	first, err := Registry()
	if err != nil {
		t.Fatal(err)
	}
	first[0].Evidence[0].ObservedFact = "mutated"
	second, err := Registry()
	if err != nil {
		t.Fatal(err)
	}
	if second[0].Evidence[0].ObservedFact == "mutated" {
		t.Fatal("Registry returned mutable shared evidence")
	}
}

func TestProviderPostureRegistryBaseline(t *testing.T) {
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		provider string
		product  string
		auth     string
		want     Status
	}{
		{"openai", "consumer", "subscription", StatusUnknown},
		{"openai", "business", "managed", StatusVerifiedNoTraining},
		{"openai", "api", "api_key", StatusVerifiedNoTraining},
		{"gemini", "unpaid_api", "api_key", StatusTrainingEligible},
		{"gemini", "paid_api", "api_key", StatusVerifiedNoTraining},
	}
	for _, test := range tests {
		t.Run(test.provider+"/"+test.product, func(t *testing.T) {
			got := Evaluate(test.provider, test.product, test.auth, now)
			if got.Status != test.want || got.Reason != "current_policy_evidence" || len(got.Evidence) == 0 {
				t.Fatalf("Evaluate() = %#v, want status %q with current evidence", got, test.want)
			}
		})
	}
}
