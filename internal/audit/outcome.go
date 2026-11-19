package audit

import (
	"context"
	"errors"

	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacygate"
)

const (
	StatusCompleted = "completed"
	StatusSkipped   = "skipped"
	StatusFailed    = "failed"
)

// Outcome carries no source prompt, provider body, matched value or raw cause.
// Embed in Verdict (and stage records) to retain a stable additive wire shape.
type Outcome struct {
	Status         string `json:"status"`
	SkipReason     string `json:"skip_reason,omitempty"`
	Classification string `json:"classification,omitempty"`
}

func ClassifyQueryError(err error) Outcome {
	if err == nil {
		return Outcome{Status: StatusCompleted}
	}
	// Cancellation wins even when a joined cause also carries a refusal.
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return Outcome{Status: StatusFailed}
	}
	var refusal *privacygate.Refusal
	if !errors.As(err, &refusal) || refusal == nil {
		return Outcome{Status: StatusFailed}
	}
	classification := "unknown"
	switch refusal.Result.Decision.Classification {
	case privacy.ClassificationPublic, privacy.ClassificationInternal,
		privacy.ClassificationConfidential, privacy.ClassificationRestricted:
		classification = string(refusal.Result.Decision.Classification)
	}
	return Outcome{Status: StatusSkipped, SkipReason: "privacy_gate", Classification: classification}
}

// QueryErrorText preserves ordinary error compatibility but never renders a
// typed privacy cause, since wrappers and Decision.Reason can hold context.
func QueryErrorText(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) {
		return "query canceled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "query deadline exceeded"
	}
	outcome := ClassifyQueryError(err)
	if outcome.Status == StatusSkipped {
		return "skipped: privacy gate (classification=" + outcome.Classification + ")"
	}
	return err.Error()
}
