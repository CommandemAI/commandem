package report

// Qualify checks supplied numerical evidence. Receipt/hash equality is a binding
// check, not independent verification that training or evaluation was executed.
// No verdict here authorizes scientific promotion, activation, or an online A/B.
func Qualify(evidence EvaluationEvidence) Qualification {
	result := Qualification{Verdict: Unknown, SuppliedEvidenceOnly: true, Reasons: []string{}}
	if evidence.Training == nil || evidence.Evaluation == nil || evidence.ShuffledTraining == nil || evidence.ShuffledEvaluation == nil {
		result.Reasons = append(result.Reasons, "training_or_evaluation_evidence_missing")
		return result
	}
	if !validBinding(evidence.Expected) {
		result.Reasons = append(result.Reasons, "expected_frozen_binding_missing")
		return result
	}
	for _, training := range []*TrainingEvidence{evidence.Training, evidence.ShuffledTraining} {
		if !validHash(training.ReceiptHash) {
			result.Reasons = append(result.Reasons, "training_receipt_missing")
			return result
		}
		if training.Binding != evidence.Expected {
			result.Verdict = Fail
			result.Reasons = append(result.Reasons, "training_frozen_binding_mismatch")
			return result
		}
	}
	for _, evaluation := range []*EvaluationRun{evidence.Evaluation, evidence.ShuffledEvaluation} {
		if !validHash(evaluation.ReceiptHash) {
			result.Reasons = append(result.Reasons, "evaluation_receipt_missing")
			return result
		}
		if evaluation.Binding != evidence.Expected {
			result.Verdict = Fail
			result.Reasons = append(result.Reasons, "evaluation_frozen_binding_mismatch")
			return result
		}
		if evaluation.Set != "gold" {
			result.Verdict = Fail
			result.Reasons = append(result.Reasons, "grading_set_is_not_gold")
			return result
		}
	}
	run := evidence.Evaluation
	if run.Combined == nil || run.Sampled == nil || run.WithoutW3 == nil || evidence.ShuffledEvaluation.Combined == nil || run.KnownRelated == nil || run.KnownUnrelated == nil {
		result.Reasons = append(result.Reasons, "gold_subset_ablation_or_control_evidence_missing")
		return result
	}
	for _, metrics := range []*Metrics{run.Combined, run.Sampled, run.WithoutW3, evidence.ShuffledEvaluation.Combined} {
		if !validMetrics(*metrics) {
			result.Verdict = Fail
			result.Reasons = append(result.Reasons, "invalid_numeric_metrics")
			return result
		}
	}
	for _, control := range []*ControlScores{run.KnownRelated, run.KnownUnrelated} {
		if !probability(control.Baseline) || !probability(control.Candidate) {
			result.Verdict = Fail
			result.Reasons = append(result.Reasons, "invalid_control_prediction")
			return result
		}
	}
	if run.KnownRelated.Baseline < 0.5 || run.KnownRelated.Candidate < 0.5 || run.KnownUnrelated.Baseline >= 0.5 || run.KnownUnrelated.Candidate >= 0.5 {
		result.Verdict = Fail
		result.Reasons = append(result.Reasons, "known_related_or_unrelated_control_misclassified")
		return result
	}
	shuffled := evidence.ShuffledEvaluation.Combined
	// This bounded unit defines exact comparisons, not an unstated tolerance
	// chosen after seeing supplied numbers. A study must preregister noise/CI.
	if shuffled.CandidateLogLoss < shuffled.BaselineLogLoss || shuffled.CandidateAccuracy > shuffled.BaselineAccuracy {
		result.Verdict = Fail
		result.Reasons = append(result.Reasons, "shuffled_labels_beat_baseline_on_gold")
		return result
	}
	if !clearsResearchMechanics(*run.Combined) {
		result.Verdict = Fail
		result.Reasons = append(result.Reasons, "combined_gold_threshold_not_cleared")
		return result
	}
	if !clearsResearchMechanics(*run.Sampled) {
		result.Verdict = Fail
		result.Reasons = append(result.Reasons, "sampled_subset_reverses_combined_verdict")
		return result
	}
	// WithoutW3 was required and numerically validated above. Its performance
	// is disclosure, not a second threshold that silently changes this verdict.
	result.Verdict = Pass
	result.Reasons = append(result.Reasons, "supplied_discrimination_evidence_satisfies_checks_only")
	return result
}

func validBinding(binding Binding) bool {
	return validHash(binding.InputHash) && validHash(binding.FeatureHash) && validHash(binding.GoldHash) && binding.Revision != "" && binding.Seed != "" && binding.Fold != ""
}
func probability(value float64) bool { return finite(value) && value >= 0 && value <= 1 }
func validMetrics(metrics Metrics) bool {
	return finite(metrics.BaselineLogLoss) && metrics.BaselineLogLoss >= 0 && finite(metrics.CandidateLogLoss) && metrics.CandidateLogLoss >= 0 &&
		probability(metrics.BaselineAccuracy) && probability(metrics.CandidateAccuracy) && metrics.ProjectFolds > 0 && metrics.ProjectFolds <= 1000000 &&
		metrics.ImprovedFolds >= 0 && metrics.ImprovedFolds <= metrics.ProjectFolds && finite(metrics.CrossProviderBaselineLogLoss) && metrics.CrossProviderBaselineLogLoss >= 0 &&
		finite(metrics.CrossProviderCandidateLogLoss) && metrics.CrossProviderCandidateLogLoss >= 0
}
func clearsResearchMechanics(metrics Metrics) bool {
	return metrics.CandidateLogLoss < metrics.BaselineLogLoss && metrics.CandidateAccuracy >= metrics.BaselineAccuracy &&
		metrics.ImprovedFolds*4 >= metrics.ProjectFolds*3 && metrics.CrossProviderCandidateLogLoss <= metrics.CrossProviderBaselineLogLoss+0.05
}
