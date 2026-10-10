package main

// replyGenerationEvidence describes the branch that returned the displayed
// replies. Provider.Query returns text only: paid usage/billing cannot be
// inferred from the response length or the provider's advertised token price.
type replyGenerationEvidence struct {
	Path         string `json:"generation_path"`
	Scorer       string `json:"scorer,omitempty"`
	ElapsedMS    *int64 `json:"elapsed_ms,omitempty"`
	TokensKnown  bool   `json:"tokens_known"`
	CostKnown    bool   `json:"cost_known"`
	InputTokens  *int64 `json:"input_tokens,omitempty"`
	OutputTokens *int64 `json:"output_tokens,omitempty"`
	CostMicros   *int64 `json:"cost_micros,omitempty"`
}

func unknownReplyGeneration() replyGenerationEvidence {
	return replyGenerationEvidence{Path: "unknown"}
}

func deterministicReplyGeneration() replyGenerationEvidence {
	zero := int64(0)
	return replyGenerationEvidence{
		Path: "deterministic", Scorer: "answer_extract", TokensKnown: true,
		CostKnown: true, InputTokens: &zero, OutputTokens: &zero, CostMicros: &zero,
	}
}
