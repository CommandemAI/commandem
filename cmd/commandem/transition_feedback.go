package main

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/bridgefeedback"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
)

func cmdTransitionFeedback(cmd *cobra.Command, status, jsonOut bool) int {
	if status {
		ratings, _, err := bridgefeedback.Load()
		if err != nil {
			return transitionFeedbackError(jsonOut, 1, "feedback_read_failed", "could not read bridge outcome feedback")
		}
		summary, err := bridgefeedback.Inspect()
		if err != nil {
			return transitionFeedbackError(jsonOut, 1, "feedback_read_failed", "could not summarize bridge outcome feedback")
		}
		if jsonOut {
			return emitJSON(map[string]any{"schema_version": bridgefeedback.SchemaVersion, "summary": summary,
				"ratings": ratings, "relationship_training": "separate"})
		}
		fmt.Printf("Matrix bridge outcomes: %d ratings across %d delivered transitions (%d useful, %d distracting, %d stale; %d append-only events).\n",
			summary.Ratings, summary.Transitions, summary.Useful, summary.Distracting, summary.Stale, summary.Events)
		fmt.Println("Relationship labels are stored and trained separately; bridge outcomes do not change related/unrelated counts.")
		return 0
	}

	owner, _ := cmd.Flags().GetString("manifest-owner")
	turn, _ := cmd.Flags().GetInt("manifest-turn")
	rating, _ := cmd.Flags().GetString("rating")
	candidate, _ := cmd.Flags().GetString("candidate")
	if owner == "" || turn < 1 || rating == "" {
		return transitionFeedbackError(jsonOut, 2, "invalid_feedback_request", "feedback needs --manifest-owner, --manifest-turn, and --rating")
	}
	outcome, err := bridgefeedback.ParseOutcome(rating)
	if err != nil {
		return transitionFeedbackError(jsonOut, 2, "invalid_feedback_rating", err.Error())
	}
	manifest, _, err := contextmanifest.Read(owner, turn)
	if err != nil {
		return transitionFeedbackError(jsonOut, 1, "manifest_unavailable", "could not read the delivered context manifest")
	}
	feedback, err := bridgefeedback.FromManifest(manifest, candidate, outcome, nowUTC())
	if err != nil {
		return transitionFeedbackError(jsonOut, 1, "feedback_not_delivered", err.Error())
	}
	if err := bridgefeedback.Record(feedback); err != nil {
		return transitionFeedbackError(jsonOut, 1, "feedback_write_failed", "could not record bridge outcome feedback")
	}
	summary, err := bridgefeedback.Inspect()
	if err != nil {
		return transitionFeedbackError(jsonOut, 1, "feedback_read_failed", "feedback was recorded but its summary could not be read")
	}
	if jsonOut {
		return emitJSON(map[string]any{"schema_version": bridgefeedback.SchemaVersion, "recorded": true,
			"feedback": feedback, "summary": summary, "relationship_training": "separate"})
	}
	scope := "bridge"
	if candidate != "" {
		scope = "delivered source"
	}
	fmt.Printf("Recorded %s outcome %q for transition %s.\n", scope, feedback.Outcome, feedback.TransitionID)
	fmt.Println("This does not change Matrix related/unrelated training labels.")
	return 0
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
