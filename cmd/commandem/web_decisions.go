package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/CommandemAI/commandem/internal/decisions"
	"github.com/CommandemAI/commandem/internal/safeerr"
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
	d, err := decodeWebDecision(body)
	if err != nil {
		webJSON(w, http.StatusBadRequest, map[string]string{"error": safeerr.Clean(err.Error(), "invalid decision")})
		return
	}
	got, wrote, err := decisions.Record(d, webDecisionOrigin(s, r))
	switch {
	case err != nil && decisions.IsInvalid(err):
		// The text is one of the package's fixed validation messages.
		webJSON(w, http.StatusBadRequest, map[string]string{"error": safeerr.Clean(err.Error(), "invalid decision")})
	case err != nil:
		logWebReadFailure("record decision", err)
		webJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not record the decision"})
	case !wrote:
		webJSON(w, http.StatusOK, map[string]string{"skipped": decisions.Suppressed(d.Privacy)})
	default:
		webJSON(w, http.StatusOK, map[string]any{"recorded": got})
	}
}

// webDecisionOrigin names the authenticated caller for the row's provenance:
// the paired device's name, or "static" for the --token-file token.
func webDecisionOrigin(s *webServer, r *http.Request) string {
	if bearerAuth(r, s.cfg.Token) {
		return decisions.OriginWebPrefix + "static"
	}
	if name, ok := s.devices.nameFor(bearerToken(r)); ok && name != "" {
		return decisions.OriginWebPrefix + name
	}
	return decisions.OriginUnverified
}

// decodeWebDecision is the strict body decode: one JSON object, no unknown
// fields, and none of the fields the writer owns (id, ts, schema_version,
// origin). A client cannot name its own provenance.
func decodeWebDecision(body []byte) (decisions.Decision, error) {
	var d decisions.Decision
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return d, errors.New("invalid decision")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return d, errors.New("invalid decision: trailing data")
	}
	// The privacy mode must be stated: an absent field would read as standard
	// and record a row for a chat that may be incognito.
	var keys map[string]json.RawMessage
	if json.Unmarshal(body, &keys) != nil {
		return d, errors.New("invalid decision")
	}
	// Present, a string and not empty: null or "" would read as standard.
	var priv string
	if raw, ok := keys["privacy"]; !ok || json.Unmarshal(raw, &priv) != nil || strings.TrimSpace(priv) == "" {
		return d, errors.New("invalid decision: privacy is required (standard, incognito or strict)")
	}
	if d.ID != "" || d.TS != "" || d.V != 0 || d.Origin != "" {
		return d, errors.New("invalid decision: id, ts, schema_version and origin are set by the server")
	}
	return d, nil
}
