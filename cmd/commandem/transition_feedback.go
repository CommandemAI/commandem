package main

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/bridgefeedback"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/relationshipfeedback"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// cmdTransitionFeedback records (or reports) Mission 600's two independent
// bridge feedback signals: --rating judges whether the delivered CONTENT was
// useful (bridgefeedback), and --relationship judges whether the inferred
// RELATIONSHIP was correct (relationshipfeedback). Either or both may be
// given in one call; they write to two physically separate ledgers and
// neither can affect the other's count or Mission 592's independently
// sampled relationship-LABEL training corpus (sessiongraph).
func cmdTransitionFeedback(cmd *cobra.Command, status, jsonOut bool) int {
	if status {
		return cmdTransitionFeedbackStatus(jsonOut)
	}

	owner, _ := cmd.Flags().GetString("manifest-owner")
	turn, _ := cmd.Flags().GetInt("manifest-turn")
	rating, _ := cmd.Flags().GetString("rating")
	relationship, _ := cmd.Flags().GetString("relationship")
	candidate, _ := cmd.Flags().GetString("candidate")
	if owner == "" || turn < 1 || (rating == "" && relationship == "") {
		return transitionFeedbackError(jsonOut, 2, "invalid_feedback_request",
			"feedback needs --manifest-owner, --manifest-turn, and --rating and/or --relationship")
	}

	var bridgeOutcome bridgefeedback.Outcome
	if rating != "" {
		var err error
		bridgeOutcome, err = bridgefeedback.ParseOutcome(rating)
		if err != nil {
			return transitionFeedbackError(jsonOut, 2, "invalid_feedback_rating", err.Error())
		}
	}
	var relationshipOutcome relationshipfeedback.Outcome
	if relationship != "" {
		var err error
		relationshipOutcome, err = relationshipfeedback.ParseOutcome(relationship)
		if err != nil {
			return transitionFeedbackError(jsonOut, 2, "invalid_feedback_relationship", err.Error())
		}
	}

	manifest, _, err := contextmanifest.Read(owner, turn)
	if err != nil {
		return transitionFeedbackError(jsonOut, 1, "manifest_unavailable", "could not read the delivered context manifest")
	}

	// Validate both requested signals against the same manifest before
	// writing either ledger, so a bad second flag cannot leave the first
	// signal recorded with no matching counterpart.
	var bridgeFeedback bridgefeedback.Feedback
	if rating != "" {
		bridgeFeedback, err = bridgefeedback.FromManifest(manifest, candidate, bridgeOutcome, nowUTC())
		if err != nil {
			return transitionFeedbackError(jsonOut, 1, "feedback_not_delivered", err.Error())
		}
	}
	var relFeedback relationshipfeedback.Feedback
	if relationship != "" {
		relFeedback, err = relationshipfeedback.FromManifest(manifest, candidate, relationshipOutcome, nowUTC())
		if err != nil {
			return transitionFeedbackError(jsonOut, 1, "relationship_not_delivered", err.Error())
		}
	}

	payload := map[string]any{"schema_version": bridgefeedback.SchemaVersion, "recorded": true,
		"relationship_training": "separate"}

	if rating != "" {
		if err := bridgefeedback.Record(bridgeFeedback); err != nil {
			return transitionFeedbackError(jsonOut, 1, "feedback_write_failed", "could not record bridge outcome feedback")
		}
		summary, err := bridgefeedback.Inspect()
		if err != nil {
			return transitionFeedbackError(jsonOut, 1, "feedback_read_failed", "feedback was recorded but its summary could not be read")
		}
		payload["feedback"] = bridgeFeedback
		payload["summary"] = summary
		appendMatrixFeedbackEvent(manifest, bridgeFeedback.TransitionID, "bridge_outcome_rated", string(bridgeFeedback.Outcome))
	}
	if relationship != "" {
		if err := relationshipfeedback.Record(relFeedback); err != nil {
			return transitionFeedbackError(jsonOut, 1, "relationship_write_failed", "could not record relationship feedback")
		}
		relSummary, err := relationshipfeedback.Inspect()
		if err != nil {
			return transitionFeedbackError(jsonOut, 1, "relationship_read_failed", "relationship feedback was recorded but its summary could not be read")
		}
		payload["relationship_feedback"] = relFeedback
		payload["relationship_summary"] = relSummary
		appendMatrixFeedbackEvent(manifest, relFeedback.TransitionID, "relationship_rated", string(relFeedback.Outcome))
	}

	if jsonOut {
		code := emitJSON(payload)
		if code == 0 && rating != "" && candidate == "" {
			matrixUsefulnessAfterFeedback(manifest, bridgeFeedback)
		}
		return code
	}
	scope := "bridge"
	if candidate != "" {
		scope = "delivered source"
	}
	if rating != "" {
		fmt.Printf("Recorded %s outcome %q for transition %s.\n", scope, bridgeFeedback.Outcome, bridgeFeedback.TransitionID)
	}
	if relationship != "" {
		fmt.Printf("Recorded %s relationship judgment %q for transition %s.\n", scope, relFeedback.Outcome, relFeedback.TransitionID)
	}
	fmt.Println("This does not change Mission 592's Matrix related/unrelated training labels.")
	if rating != "" && candidate == "" {
		matrixUsefulnessAfterFeedback(manifest, bridgeFeedback)
	}
	return 0
}

func cmdTransitionFeedbackStatus(jsonOut bool) int {
	ratings, _, err := bridgefeedback.Load()
	if err != nil {
		return transitionFeedbackError(jsonOut, 1, "feedback_read_failed", "could not read bridge outcome feedback")
	}
	summary, err := bridgefeedback.Inspect()
	if err != nil {
		return transitionFeedbackError(jsonOut, 1, "feedback_read_failed", "could not summarize bridge outcome feedback")
	}
	relRatings, _, err := relationshipfeedback.Load()
	if err != nil {
		return transitionFeedbackError(jsonOut, 1, "relationship_read_failed", "could not read relationship feedback")
	}
	relSummary, err := relationshipfeedback.Inspect()
	if err != nil {
		return transitionFeedbackError(jsonOut, 1, "relationship_read_failed", "could not summarize relationship feedback")
	}
	// Read-only join: Mission 592's independently sampled relationship-LABEL
	// training corpus, shown alongside so both bridge feedback signals and
	// the unrelated training corpus are inspectable from one command without
	// implying any of the three counters move together.
	labelFeedback, err := sessiongraph.LoadLinkFeedback()
	if err != nil {
		return transitionFeedbackError(jsonOut, 1, "relationship_label_corpus_read_failed", "could not read the Mission 592 relationship-label training corpus")
	}
	labelCorpus := sessiongraph.InspectTrainingCorpus(labelFeedback)

	if jsonOut {
		return emitJSON(map[string]any{"schema_version": bridgefeedback.SchemaVersion, "summary": summary,
			"ratings": ratings, "relationship_training": "separate",
			"relationship_summary": relSummary, "relationship_ratings": relRatings,
			"relationship_label_corpus": labelCorpus})
	}
	fmt.Printf("Matrix bridge outcomes: %d ratings across %d delivered transitions (%d useful, %d distracting, %d stale; %d append-only events).\n",
		summary.Ratings, summary.Transitions, summary.Useful, summary.Distracting, summary.Stale, summary.Events)
	fmt.Printf("Matrix bridge relationship judgments: %d ratings across %d delivered transitions (%d related, %d unrelated, %d unsure; %d append-only events).\n",
		relSummary.Ratings, relSummary.Transitions, relSummary.Related, relSummary.Unrelated, relSummary.Unsure, relSummary.Events)
	fmt.Printf("Mission 592 relationship-label training corpus (independent, sampled): %d/%d labels; ready=%v\n",
		labelCorpus.Labels, labelCorpus.MinimumLabels, labelCorpus.Ready)
	fmt.Println("All three counters are stored and trained separately; none can change the others.")
	return 0
}

// appendMatrixFeedbackEvent is best-effort: a failure to append the
// lightweight coverage event never blocks or invalidates the authoritative
// ledger write that already happened above it.
func appendMatrixFeedbackEvent(manifest contextmanifest.Manifest, transitionID, stage, outcome string) {
	envelope := interactionevents.MatrixFeedbackEnvelope{
		TransitionID: transitionID, RunID: manifest.RunID, SessionID: manifest.SessionID,
		ProjectID: manifest.Project, Provider: manifest.Agent, Account: manifest.Account,
		Producer: "transition_feedback_cli",
	}
	_, _ = interactionevents.AppendMatrixFeedback(interactionevents.DefaultJournal(), envelope, stage, outcome, time.Time{})
}

func transitionFeedbackError(jsonOut bool, code int, kind, message string) int {
	if jsonOut {
		_ = emitJSON(map[string]any{"schema_version": bridgefeedback.SchemaVersion,
			"error": map[string]any{"code": kind, "message": message}})
	} else {
		fmt.Fprintln(os.Stderr, "commandem: transition feedback:", message)
	}
	return code
}

var nowUTC = func() time.Time { return time.Now().UTC() }
