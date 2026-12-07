package announce

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	// ReceiptSchemaVersion is additive-only. Readers tolerate unknown fields;
	// a future breaking interpretation requires a new version.
	ReceiptSchemaVersion = 1
	maxReceipts          = 500
	maxReceiptBytes      = 16 * 1024
	maxReceiptIDBytes    = 128
	maxLaneBytes         = 128
	maxProjectBytes      = 512
	maxMatchingLanes     = 1024
)

// Outcome is the app-side routing result for one staged note. These values
// are provider-neutral: To/From may name claude, codex, gemini, or any future
// chat lane without changing the receipt contract.
type Outcome string

const (
	OutcomeStored    Outcome = "stored"
	OutcomeUncertain Outcome = "uncertain"
	OutcomeDelivered Outcome = "delivered"
	OutcomeDrafted   Outcome = "drafted"
	OutcomeSkipped   Outcome = "skipped"
	OutcomeExpired   Outcome = "expired"
)

func (o Outcome) valid() bool {
	switch o {
	case OutcomeStored, OutcomeUncertain, OutcomeDelivered, OutcomeDrafted, OutcomeSkipped, OutcomeExpired, OutcomeCancelled:
		return true
	default:
		return false
	}
}

// ReceiptReason is a closed, content-free vocabulary. It records which
// routing branch ran without copying message text or provider/error output.
type ReceiptReason string

const (
	ReasonNamedMailboxStored     ReceiptReason = "named_mailbox_stored"
	ReasonNamedDeliveryUncertain ReceiptReason = "named_delivery_uncertain"
	ReasonLiveLaneAccepted       ReceiptReason = "live_lane_accepted"
	ReasonPendingNoteSaved       ReceiptReason = "pending_note_saved"
	ReasonNoMatchingLiveLane     ReceiptReason = "no_matching_live_lane"
	ReasonDeliveryWindowExpired  ReceiptReason = "delivery_window_expired"
)

func (r ReceiptReason) valid() bool {
	switch r {
	case ReasonNamedMailboxStored, ReasonNamedDeliveryUncertain, ReasonLiveLaneAccepted, ReasonPendingNoteSaved, ReasonNoMatchingLiveLane, ReasonDeliveryWindowExpired, ReasonAutoResumeCancelled:
		return true
	default:
		return false
	}
}

// Receipt is the durable, content-free result written by the app process that
// can see ChatRegistry. Delivered means CommandemChat.send accepted the note
// into MatchingLanes live lanes; it does not claim a provider answered or
// acted on the turn.
type Receipt struct {
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"id"`
	Project       string    `json:"project"`
	Outcome       Outcome   `json:"outcome"`
	StagedAt      time.Time `json:"staged_at"`
	ResolvedAt    time.Time `json:"resolved_at"`
	// ReadAt is a separate, explicit read observation. Routing and provider
	// input acknowledgement never set it.
	ReadAt         *time.Time    `json:"read_at,omitempty"`
	To             string        `json:"to,omitempty"`
	From           string        `json:"from,omitempty"`
	DraftRequested bool          `json:"draft_requested"`
	MatchingLanes  int           `json:"matching_lanes"`
	Reason         ReceiptReason `json:"reason"`
	LaneName       string        `json:"lane_name,omitempty"`
	// NotAcceptedReason (additive) says why a STORED named note has not reached
	// a live lane: the first failed accept condition the app observed.
	NotAcceptedReason string `json:"not_accepted_reason,omitempty"`
}

// ReceiptDir is separate from the transient staging directory so consuming a
// note cannot erase its outcome evidence.
func ReceiptDir() string { return support.Path("announce_receipts") }

func receiptPath(id string) string {
	d := ReceiptDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, sanitizeReceiptID(id)+".json")
}

// Receipt tokens permit dots, unlike the older staging IDs. Keep that
// character in the filename so two valid IDs cannot collapse to one path.
func sanitizeReceiptID(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "x"
	}
	return b.String()
}

func validBoundedToken(s string, max int) bool {
	if s == "" || len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

// Lane routing tokens have a separate grammar from receipt IDs, which become
// filenames. Preserve legacy names while admitting exact and API provider IDs.
var receiptProviderPattern = regexp.MustCompile(`^` + laneProviderPattern + `$`)

func validReceiptLane(s string) bool {
	if len(s) > maxLaneBytes {
		return false
	}
	if strings.Contains(s, "@") {
		return ValidLaneAddress(s)
	}
	if validBoundedToken(s, maxLaneBytes) {
		return true
	}
	return receiptProviderPattern.MatchString(s)
}

func validProject(s string) bool {
	if strings.TrimSpace(s) == "" || len(s) > maxProjectBytes || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validateReceipt(r Receipt) error {
	if r.SchemaVersion != ReceiptSchemaVersion {
		return fmt.Errorf("receipt has unsupported schema version %d", r.SchemaVersion)
	}
	if !validBoundedToken(r.ID, maxReceiptIDBytes) {
		return errors.New("receipt id must be a bounded token")
	}
	if !validProject(r.Project) {
		return errors.New("receipt project is missing, oversized, or contains control characters")
	}
	if !r.Outcome.valid() {
		return fmt.Errorf("receipt has unknown outcome %q", r.Outcome)
	}
	if !r.Reason.valid() {
		return fmt.Errorf("receipt has unknown reason %q", r.Reason)
	}
	if r.StagedAt.IsZero() || r.ResolvedAt.IsZero() {
		return errors.New("receipt needs staged and resolved timestamps")
	}
	if r.ReadAt != nil && (r.Outcome != OutcomeDelivered || r.ReadAt.IsZero() ||
		r.ReadAt.Before(r.ResolvedAt) || r.ReadAt.Before(r.StagedAt)) {
		return errors.New("receipt read time requires a delivered outcome and cannot precede staging or delivery")
	}
	if r.MatchingLanes < 0 || r.MatchingLanes > maxMatchingLanes {
		return errors.New("receipt matching lane count is out of range")
	}
	if r.LaneName != "" {
		if !ValidName(r.LaneName) || r.To != "@"+r.LaneName || r.DraftRequested ||
			(r.Outcome != OutcomeStored && r.Outcome != OutcomeUncertain && r.Outcome != OutcomeDelivered && r.Outcome != OutcomeExpired && r.Outcome != OutcomeCancelled) ||
			(r.Outcome == OutcomeDelivered && r.MatchingLanes != 1) ||
			(r.Outcome == OutcomeExpired && r.MatchingLanes != 0) {
			return errors.New("named receipt has invalid lane binding or outcome")
		}
	} else if r.Outcome == OutcomeStored || r.Outcome == OutcomeUncertain || r.Reason == ReasonNamedMailboxStored || r.Reason == ReasonNamedDeliveryUncertain {
		return errors.New("stored outcome requires a named lane receipt")
	}
	for name, lane := range map[string]string{"to": r.To, "from": r.From} {
		if name == "to" && r.LaneName != "" {
			continue
		}
		if lane != "" && !validReceiptLane(lane) {
			return fmt.Errorf("receipt %s lane must be a bounded routing identity", name)
		}
	}
	switch r.Outcome {
	case OutcomeCancelled:
		if r.LaneName == "" || r.Reason != ReasonAutoResumeCancelled || r.MatchingLanes != 0 || r.ResolvedAt.Before(r.StagedAt) {
			return errors.New("cancelled receipt requires a named automatic resume cancellation")
		}
	case OutcomeUncertain:
		if r.Reason != ReasonNamedDeliveryUncertain || r.MatchingLanes != 0 || r.ResolvedAt.Before(r.StagedAt) {
			return errors.New("uncertain named receipt needs an uncertainty reason, timestamp, and zero accepted lanes")
		}
	case OutcomeStored:
		if r.Reason != ReasonNamedMailboxStored || r.MatchingLanes != 0 {
			return errors.New("stored named receipt needs a mailbox reason and zero live lanes")
		}
	case OutcomeDelivered:
		if r.Reason != ReasonLiveLaneAccepted || r.MatchingLanes == 0 {
			return errors.New("delivered receipt needs a live-lane reason and positive lane count")
		}
	case OutcomeDrafted:
		if r.Reason != ReasonPendingNoteSaved || r.MatchingLanes != 0 || !r.DraftRequested {
			return errors.New("drafted receipt needs a pending-note reason, zero lanes, and draft request")
		}
	case OutcomeSkipped:
		if r.Reason != ReasonNoMatchingLiveLane || r.MatchingLanes != 0 {
			return errors.New("skipped receipt needs a no-matching-lane reason and zero lanes")
		}
	case OutcomeExpired:
		if r.Reason != ReasonDeliveryWindowExpired {
			return errors.New("expired receipt needs a delivery-window reason")
		}
	}
	return nil
}

// ValidateReceipt checks the wire contract without reading, mutating or
// quarantining any store. Read-only projections use the same validator.
func ValidateReceipt(r Receipt) error { return validateReceipt(r) }

// WriteReceipt is the Go-side writer used by tests and non-app consumers. The
// menubar mirrors this exact atomic one-file schema. The app treats receipt
// persistence as best-effort so an I/O failure can never block delivery.
func WriteReceipt(r Receipt) error {
	if r.SchemaVersion == 0 {
		r.SchemaVersion = ReceiptSchemaVersion
	}
	if r.ResolvedAt.IsZero() {
		r.ResolvedAt = time.Now().UTC()
	}
	if err := validateReceipt(r); err != nil {
		return fmt.Errorf("announce: %w", err)
	}
	p := receiptPath(r.ID)
	if p == "" {
		return errors.New("announce: could not resolve receipt directory")
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxReceiptBytes {
		return errors.New("announce: receipt exceeds size limit")
	}
	if err := store.WriteAtomic(p, data, 0o600); err != nil {
		return err
	}
	_ = os.Chmod(ReceiptDir(), 0o700)
	// The receipt itself is durable by here; a failed archive of an older
	// receipt keeps that receipt live (cap exceeded) and is reported by name.
	return pruneReceipts(maxReceipts)
}

// ReceiptExists is the replay seam: only a valid, bounded receipt suppresses
// a leftover staged record. A malformed same-name file cannot erase delivery.
func ReceiptExists(id string) bool {
	if !validBoundedToken(id, maxReceiptIDBytes) {
		return false
	}
	p := receiptPath(id)
	info, err := os.Stat(p)
	if err != nil || info.Size() > maxReceiptBytes {
		return false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	var r Receipt
	return json.Unmarshal(b, &r) == nil && r.ID == id && validateReceipt(r) == nil && r.Outcome != OutcomeStored
}

// ListReceipts returns newest outcomes first. Malformed or oversized files are
// quarantined so one damaged receipt cannot hide the rest of the history.
func ListReceipts(limit int) ([]Receipt, error) {
	d := ReceiptDir()
	if d == "" {
		return nil, errors.New("announce: could not resolve receipt directory")
	}
	des, err := os.ReadDir(d)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []Receipt
	for _, de := range des {
		if de.IsDir() || filepath.Ext(de.Name()) != ".json" {
			continue
		}
		p := filepath.Join(d, de.Name())
		info, infoErr := de.Info()
		if infoErr != nil {
			continue
		}
		if info.Size() > maxReceiptBytes {
			_, _ = store.QuarantineCorrupt(p)
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var r Receipt
		if json.Unmarshal(b, &r) != nil || validateReceipt(r) != nil {
			_, _ = store.QuarantineCorrupt(p)
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].ResolvedAt.After(out[j].ResolvedAt)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ReceiptSummary turns closed reason codes into user-facing prose at display
// time. The persisted receipt stays content-free and cannot capture raw errors.
func ReceiptSummary(r Receipt) string {
	switch r.Reason {
	case ReasonAutoResumeCancelled:
		return "automatic resume cancelled"
	case ReasonNamedMailboxStored:
		return "named lane offline; note retained in its local mailbox"
	case ReasonNamedDeliveryUncertain:
		return "named delivery acceptance is unconfirmed; the note will not replay automatically"
	case ReasonLiveLaneAccepted:
		return fmt.Sprintf("handed off to %d matching live lane(s); acknowledgement unavailable in this routing receipt", r.MatchingLanes)
	case ReasonPendingNoteSaved:
		return "no matching live lane; saved as a pending note"
	case ReasonNoMatchingLiveLane:
		return "no matching live lane; note was skipped"
	case ReasonDeliveryWindowExpired:
		return "staged note exceeded the delivery window"
	default:
		return "unknown receipt reason"
	}
}

// pruneReceipts archives every receipt beyond keep (newest kept) and only then
// removes it. A receipt whose archive append fails stays live; the first such
// failure is returned as a *ArchiveError after the rest are processed.
func pruneReceipts(keep int) error {
	if keep <= 0 {
		return nil
	}
	receipts, err := ListReceipts(0)
	if err != nil || len(receipts) <= keep {
		return nil
	}
	var first error
	now := time.Now()
	for _, r := range receipts[keep:] {
		p := receiptPath(r.ID)
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if err := archiveRaw(ArchiveReceipts, r.ID, ArchivePruned, raw, now); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		_ = os.Remove(p)
	}
	return first
}
