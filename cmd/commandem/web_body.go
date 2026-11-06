package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
)

const (
	maxWebTurnBodyBytes = 2 << 20
	maxWebPairBodyBytes = 16 << 10
)

// Read the whole bounded JSON body before acting. Stopping after the first
// decoded value could accept an oversized trailing body and consume a one-time
// pairing code before the request was actually validated.
func readBoundedWebBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err == nil {
		return body, true
	}
	status, message := http.StatusBadRequest, "could not read request body"
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		status = http.StatusRequestEntityTooLarge
		message = fmt.Sprintf("request body exceeds the %d-byte limit", limit)
	}
	http.Error(w, fmt.Sprintf(`{"error":%q}`, message), status)
	return nil, false
}
