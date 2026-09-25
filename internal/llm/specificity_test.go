package llm

import "testing"

func TestEstimateSpecificityEmptyDraft(t *testing.T) {
	for _, prompt := range []string{"", "   ", "\n\t"} {
		got := EstimateSpecificity(prompt)
		if got.Vague {
			t.Errorf("EstimateSpecificity(%q).Vague = true, want false", prompt)
		}
		if got.Reason != "empty draft" {
			t.Errorf("EstimateSpecificity(%q).Reason = %q, want %q", prompt, got.Reason, "empty draft")
		}
	}
}

func TestEstimateSpecificityVagueHasReason(t *testing.T) {
	got := EstimateSpecificity("please fix the bug")
	if !got.Vague {
		t.Fatalf("expected %q to be flagged vague", "please fix the bug")
	}
	if got.Reason == "" {
		t.Error("expected a non-empty reason for a vague draft")
	}
}

func TestEstimateSpecificityFineHasNoReason(t *testing.T) {
	got := EstimateSpecificity("add a --json flag to commandem status, following the pattern in health.go's --json output")
	if got.Vague {
		t.Fatalf("expected a grounded coding ask not to be flagged vague, got reason %q", got.Reason)
	}
	if got.Reason != "" {
		t.Errorf("expected an empty reason for a fine draft, got %q", got.Reason)
	}
}
