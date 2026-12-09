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
	ErrAckExisting      = errors.New("an existing acknowledgment could not be verified and was preserved")
	ErrAckBusy          = errors.New("another acknowledgment is being recorded for this note")
	ErrAckRecipient     = errors.New("acknowledgment requires the verified lane that received this note")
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

// RecordActed writes the ack for an existing, delivered note. The caller
// must supply a lane address established through authenticated ancestry.
// The first ack wins; a repeat returns the stored record without rewriting it.
func RecordActed(id, evidence, from string, now time.Time) (ack Ack, created bool, err error) {
	evidence = strings.TrimSpace(evidence)
	if evidence == "" {
		return Ack{}, false, ErrAckNeedsEvidence
	}
	if len(evidence) > MaxAckEvidenceBytes || !utf8.ValidString(evidence) {
		return Ack{}, false, ErrAckEvidenceSize
	}
	full, err := resolveReceiptID(id)
	if err != nil {
		return Ack{}, false, err
	}
	id = full
	view, err := lookupBaseReceipt(id, now)
	if err != nil {
		return Ack{}, false, err
	}
	if view.Lifecycle == ReceiptExpired {
		return Ack{}, false, ErrAckExpired
	}
	if view.Outcome != OutcomeDelivered || !ValidLaneAddress(from) || !ackRecipientMatches(id, from) {
		return Ack{}, false, ErrAckRecipient
	}
	path := ackPath(id)
	if path == "" {
		return Ack{}, false, errors.New("announce support path unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Ack{}, false, err
	}
	unlock, locked, err := store.TryLock(path)
	if err != nil {
		return Ack{}, false, err
	}
	if !locked {
		return Ack{}, false, ErrAckBusy
	}
	defer unlock()
	if _, err := os.Lstat(path); err == nil {
		prior, err := readAckDocument(path, id)
		if err != nil {
			return Ack{}, false, ErrAckExisting
		}
		return prior, false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return Ack{}, false, ErrAckExisting
	}
	ack = Ack{SchemaVersion: AckSchemaVersion, ID: id, ActedAt: now.UTC(), Evidence: evidence, From: from}
	data, err := json.Marshal(ack)
	if err != nil {
		return Ack{}, false, err
	}
	if err := store.WriteAtomic(path, append(data, '\n'), 0o600); err != nil {
		return Ack{}, false, err
	}
	return ack, true, nil
}

// A provider class or broadcast does not name a particular receiving lane.
// Named notes carry the actual recipient in their terminal mailbox record.
func ackRecipientMatches(id, from string) bool {
	routed, routingErr := lookupRoutingReceipt(id)
	if routingErr == nil && ValidLaneAddress(routed.To) {
		return routed.Outcome == OutcomeDelivered && routed.MatchingLanes == 1 && sameRecipientLane(routed.To, from)
	}
	if routingErr != nil && !errors.Is(routingErr, os.ErrNotExist) {
		return false
	}
	named, err := lookupNamedRecord(id)
	if err != nil || named.Outcome != OutcomeDelivered || !sameRecipientLane(named.RecipientAddress, from) {
		return false
	}
	return routingErr != nil || (routed.To == "@"+named.Name && routed.Project == named.Project)
}

// readAck returns a valid ack for the exact ID. An unreadable, mismatched or
// newer-schema file reads as absent and is never modified.
func readAck(id string) (Ack, bool) {
	path := support.InspectionPath("announce_acks", sanitizeReceiptID(id)+".json")
	ack, err := readAckDocument(path, id)
	return ack, err == nil
}

func readAckDocument(path, id string) (Ack, error) {
	data, err := readReceiptDocument(path, maxAckBytes)
	if err != nil {
		return Ack{}, err
	}
	var ack Ack
	if json.Unmarshal(data, &ack) != nil || ack.ID != id || ack.SchemaVersion != AckSchemaVersion ||
		ack.ActedAt.IsZero() || strings.TrimSpace(ack.Evidence) == "" {
		return Ack{}, ErrAckExisting
	}
	return ack, nil
}

// sameRecipientLane reports whether the acking address is the recipient. An
// address is per-launch, so after an app relaunch the same conversation
// answers from a new one. The ledger then vouches for the pair only when both
// addresses name exactly one row each, with the same agent and the same
// non-empty session id. Anything missing, empty or ambiguous refuses.
func sameRecipientLane(recipient, from string) bool {
	if recipient == from {
		return true
	}
	if !ValidLaneAddress(recipient) || !ValidLaneAddress(from) {
		return false
	}
	rows := readLedgerIdentities()
	a, okA := rows[recipient]
	b, okB := rows[from]
	return okA && okB && a.agent != "" && a.session != "" && a == b
}

type ledgerIdentity struct{ agent, session string }

// readLedgerIdentities maps each address that appears on exactly one ledger
// row to that row's agent and session. It reads chat_processes.json directly
// because internal/chatlanes imports this package.
func readLedgerIdentities() map[string]ledgerIdentity {
	path := support.InspectionPath("chat_processes.json")
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var rows []struct {
		Address   *string `json:"address"`
		Agent     *string `json:"agent"`
		SessionID *string `json:"session_id"`
	}
	if json.Unmarshal(data, &rows) != nil {
		return nil
	}
	out := map[string]ledgerIdentity{}
	seen := map[string]int{}
	for _, r := range rows {
		if r.Address == nil {
			continue
		}
		seen[*r.Address]++
		id := ledgerIdentity{}
		if r.Agent != nil {
			id.agent = *r.Agent
		}
		if r.SessionID != nil {
			id.session = strings.TrimSpace(*r.SessionID)
		}
		out[*r.Address] = id
	}
	for addr, n := range seen {
		if n > 1 {
			delete(out, addr)
		}
	}
	return out
}
