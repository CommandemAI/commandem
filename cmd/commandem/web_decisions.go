package main

import (
	"encoding/json"
	"net/http"

	"github.com/CommandemAI/commandem/internal/decisions"
)

const maxWebDecisionBodyBytes = 64 * 1024

// handleDecision is POST /api/decisions: a phone or web client reports an
// option chip the owner chose. It ends in decisions.Record, the same writer as
// `commandem decision record`, so redaction, caps and incognito behave the same.
// Recording never gates or changes the action it describes.
func (s *webServer) handleDecision(w http.ResponseWriter, r *http.Request) {
	body, ok := readBoundedWebBody(w, r, maxWebDecisionBodyBytes)
	if !ok {
		return
	}
	var d decisions.Decision
	if err := json.Unmarshal(body, &d); err != nil {
		webJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid decision"})
		return
	}
	got, wrote, err := decisions.Record(d)
	switch {
	case err != nil && decisions.IsInvalid(err):
		// The text is one of the package's fixed validation messages.
		webJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case err != nil:
		logWebReadFailure("record decision", err)
		webJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not record the decision"})
	case !wrote:
		webJSON(w, http.StatusOK, map[string]string{"skipped": decisions.Suppressed(d.Privacy)})
	default:
		webJSON(w, http.StatusOK, map[string]any{"recorded": got})
	}
}
