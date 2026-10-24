package main

import (
	"fmt"
	"io"
)

// matrixOrdinaryUsePipeline reports source implementation capability, not
// runtime health, project participation, capture evidence or model quality.
// It deliberately has no data from configuration, stores, models or providers.
type matrixOrdinaryUsePipeline struct {
	SchemaVersion                 int    `json:"schema_version"`
	Scope                         string `json:"scope"`
	State                         string `json:"state"`
	CaptureRecorder               string `json:"capture_recorder"`
	CaptureConnectedLabelProducer string `json:"capture_connected_label_producer"`
	CaptureConnectedCandidateFit  string `json:"capture_connected_candidate_fit"`
	AutomaticPromotion            string `json:"automatic_promotion"`
	ExplicitTrainingMode          string `json:"explicit_training_mode"`
	ExplicitModelFamily           string `json:"explicit_model_family"`
}

func matrixOrdinaryUsePipelineReadiness() matrixOrdinaryUsePipeline {
	return matrixOrdinaryUsePipeline{
		SchemaVersion:                 1,
		Scope:                         "implementation_capability",
		State:                         "not_connected",
		CaptureRecorder:               "implemented_explicit_project_opt_in_best_effort",
		CaptureConnectedLabelProducer: "not_implemented",
		CaptureConnectedCandidateFit:  "not_implemented",
		AutomaticPromotion:            "not_implemented",
		ExplicitTrainingMode:          "train_and_activate",
		ExplicitModelFamily:           "linear_logistic_link_scorer",
	}
}

func writeMatrixOrdinaryUsePipeline(w io.Writer) {
	fmt.Fprintln(w, "Ordinary-use learning: not connected (explicit project opt-in capture, best effort).")
	fmt.Fprintln(w, "Note: capture records are not usefulness labels; --train-links trains and activates the local linear logistic link scorer.")
}
