package announce

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// AckSchemaVersion is additive-only, like the receipt schema.
const AckSchemaVersion = 1

const (
	// MaxAckEvidenceBytes bounds the quoted verifying output an ack carries.
	MaxAckEvidenceBytes = 2048
	maxAckBytes         = 8 * 1024
)

var (
	ErrAckNeedsEvidence = errors.New("an acted ack must quote the verifying output (--evidence)")
	ErrAckEvidenceSize  = errors.New("ack evidence is too long; quote only the verifying line(s)")
	ErrAckExpired       = errors.New("the note expired before it was acted on")
)

// Ack is the receiver's explicit "I acted on this note" statement. It is a
// separate additive file so the routing receipt is never rewritten, and it is
// the only way a note reaches the "acted" lifecycle: no model output, delivery
// acceptance or read observation implies it.
type Ack struct {
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"id"`
	ActedAt       time.Time `json:"acted_at"`
	Evidence      string    `json:"evidence"`
	From          string    `json:"from,omitempty"`
}

// AckDir holds one ack file per note ID.
func AckDir() string { return support.Path("announce_acks") }

func ackPath(id string) string {
	d := AckDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, sanitizeReceiptID(id)+".json")
}

// RecordActed writes the ack for an existing, unexpired note. The first ack
// wins: a repeat returns the stored one with created=false and rewrites
// nothing.
func RecordActed(id, evidence, from string, now time.Time) (ack Ack, created bool, err error) {
	evidence = strings.TrimSpace(evidence)
	if evidence == "" {
		return Ack{}, false, ErrAckNeedsEvidence
	}
	if len(evidence) > MaxAckEvidenceBytes || !utf8.ValidString(evidence) {
		return Ack{}, false, ErrAckEvidenceSize
	}
	view, err := lookupBaseReceipt(id, now)
	if err != nil {
		return Ack{}, false, err
	}
	if view.Lifecycle == ReceiptExpired {
		return Ack{}, false, ErrAckExpired
	}
	if prior, ok := readAck(id); ok {
		return prior, false, nil
	}
	path := ackPath(id)
	if path == "" {
		return Ack{}, false, errors.New("announce support path unavailable")
	}
	ack = Ack{SchemaVersion: AckSchemaVersion, ID: id, ActedAt: now.UTC(), Evidence: evidence, From: from}
	data, err := json.Marshal(ack)
	if err != nil {
		return Ack{}, false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Ack{}, false, err
	}
	if err := store.WriteAtomic(path, append(data, '\n'), 0o600); err != nil {
		return Ack{}, false, err
	}
	return ack, true, nil
}

// readAck returns a valid ack for the exact ID. An unreadable, mismatched or
// newer-schema file reads as absent and is never modified.
func readAck(id string) (Ack, bool) {
	data, err := readReceiptDocument(support.InspectionPath("announce_acks", sanitizeReceiptID(id)+".json"), maxAckBytes)
	if err != nil {
		return Ack{}, false
	}
	var ack Ack
	if json.Unmarshal(data, &ack) != nil || ack.ID != id || ack.SchemaVersion != AckSchemaVersion ||
		ack.ActedAt.IsZero() || strings.TrimSpace(ack.Evidence) == "" {
		return Ack{}, false
	}
	return ack, true
}
