package continuationrelay

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

const (
	ReviewedRelayArmed     = "armed"
	ReviewedRelayDelivered = "delivered"
)

// ReviewedRelay is the owner's durable authorization for one exact run to
// carry one reviewed Matrix payload at its already-declared quota fallback.
// It contains the payload because the provider request needs those bytes; the
// record is therefore private local state (0700 directory, 0600 file) and is
// never projected into AgentRun, receipts, or logs.
type ReviewedRelay struct {
	SchemaVersion             int                           `json:"schema_version"`
	RunID                     string                        `json:"run_id"`
	LimitRuleRevision         string                        `json:"limit_rule_revision"`
	SourceSignalRevision      string                        `json:"source_signal_revision"`
	DestinationSignalRevision string                        `json:"destination_signal_revision"`
	Evidence                  BridgeEvidence                `json:"evidence"`
	Reviewed                  transitionplan.ReviewedBridge `json:"reviewed"`
	ReviewRevision            string                        `json:"review_revision"`
	Status                    string                        `json:"status"`
	ArmedAt                   time.Time                     `json:"armed_at"`
	DeliveredRelayID          string                        `json:"delivered_relay_id,omitempty"`
}

func WriteReviewedRelay(record ReviewedRelay) (ReviewedRelay, error) {
	return writeReviewedRelayAt(support.Path("quota_relay_reviews"), record)
}

func ReadReviewedRelay(runID string) (ReviewedRelay, error) {
	return readReviewedRelayAt(support.Path("quota_relay_reviews"), runID)
}

func MarkReviewedRelayDelivered(runID, relayID, reviewRevision string) (ReviewedRelay, error) {
	return markReviewedRelayDeliveredAt(support.Path("quota_relay_reviews"), runID, relayID, reviewRevision)
}

func writeReviewedRelayAt(base string, record ReviewedRelay) (ReviewedRelay, error) {
	if base == "" {
		return ReviewedRelay{}, errors.New("quota relay review support directory unavailable")
	}
	if record.SchemaVersion == 0 {
		record.SchemaVersion = SchemaVersion
	}
	if record.Status == "" {
		record.Status = ReviewedRelayArmed
	}
	if record.ArmedAt.IsZero() {
		record.ArmedAt = time.Now().UTC()
	}
	revision, err := reviewedRelayDigest(record)
	if err != nil {
		return ReviewedRelay{}, err
	}
	if record.ReviewRevision == "" {
		record.ReviewRevision = revision
	}
	if err := validateReviewedRelay(record); err != nil {
		return ReviewedRelay{}, err
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return ReviewedRelay{}, fmt.Errorf("quota relay review mkdir: %w", err)
	}
	if err := os.Chmod(base, 0o700); err != nil {
		return ReviewedRelay{}, fmt.Errorf("quota relay review permissions: %w", err)
	}
	path := reviewedRelayPath(base, record.RunID)
	release, err := store.Lock(path)
	if err != nil {
		return ReviewedRelay{}, err
	}
	defer release()
	if prior, readErr := readReviewedRelayPath(path); readErr == nil && prior.Status == ReviewedRelayDelivered {
		return ReviewedRelay{}, errors.New("quota relay review was already delivered")
	} else if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return ReviewedRelay{}, fmt.Errorf("quota relay review existing record: %w", readErr)
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return ReviewedRelay{}, err
	}
	if err := store.WriteAtomic(path, append(data, '\n'), 0o600); err != nil {
		return ReviewedRelay{}, err
	}
	return record, nil
}

func readReviewedRelayAt(base, runID string) (ReviewedRelay, error) {
	if base == "" || runID == "" {
		return ReviewedRelay{}, errors.New("quota relay review identity unavailable")
	}
	return readReviewedRelayPath(reviewedRelayPath(base, runID))
}

func readReviewedRelayPath(path string) (ReviewedRelay, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ReviewedRelay{}, err
	}
	var record ReviewedRelay
	if err := json.Unmarshal(data, &record); err != nil {
		return ReviewedRelay{}, err
	}
	if err := validateReviewedRelay(record); err != nil {
		return ReviewedRelay{}, err
	}
	return record, nil
}

func markReviewedRelayDeliveredAt(base, runID, relayID, reviewRevision string) (ReviewedRelay, error) {
	if base == "" || runID == "" || relayID == "" || reviewRevision == "" {
		return ReviewedRelay{}, errors.New("quota relay delivery marker identity unavailable")
	}
	path := reviewedRelayPath(base, runID)
	release, err := store.Lock(path)
	if err != nil {
		return ReviewedRelay{}, err
	}
	defer release()
	record, err := readReviewedRelayPath(path)
	if err != nil {
		return ReviewedRelay{}, err
	}
	if record.ReviewRevision != reviewRevision {
		return ReviewedRelay{}, errors.New("quota relay review changed before delivery")
	}
	if record.Status == ReviewedRelayDelivered {
		if record.DeliveredRelayID == relayID {
			return record, nil
		}
		return ReviewedRelay{}, errors.New("quota relay review was delivered by another relay")
	}
	record.Status, record.DeliveredRelayID = ReviewedRelayDelivered, relayID
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return ReviewedRelay{}, err
	}
	if err := store.WriteAtomic(path, append(data, '\n'), 0o600); err != nil {
		return ReviewedRelay{}, err
	}
	return record, nil
}

func validateReviewedRelay(record ReviewedRelay) error {
	if record.SchemaVersion != SchemaVersion || record.RunID == "" || record.LimitRuleRevision == "" ||
		record.SourceSignalRevision == "" || record.DestinationSignalRevision == "" || record.ArmedAt.IsZero() ||
		(record.Status != ReviewedRelayArmed && record.Status != ReviewedRelayDelivered) {
		return errors.New("quota relay review record is incomplete")
	}
	if record.Status == ReviewedRelayDelivered && record.DeliveredRelayID == "" ||
		record.Status == ReviewedRelayArmed && record.DeliveredRelayID != "" {
		return errors.New("quota relay review status is inconsistent")
	}
	reviewed := transitionplan.RenderReviewedBridge(record.Evidence.Plan, record.Evidence.Preview,
		record.Evidence.Review, record.Evidence.Current)
	if reviewed.Status != "ready" || reviewed.Payload == "" || !reflect.DeepEqual(reviewed, record.Reviewed) {
		return errors.New("quota relay review evidence or payload changed")
	}
	revision, err := reviewedRelayDigest(record)
	if err != nil || revision != record.ReviewRevision {
		return errors.New("quota relay review revision changed")
	}
	return nil
}

func reviewedRelayDigest(record ReviewedRelay) (string, error) {
	record.ReviewRevision = ""
	record.Status = ReviewedRelayArmed
	record.DeliveredRelayID = ""
	data, err := json.Marshal(record)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func reviewedRelayPath(base, runID string) string {
	sum := sha256.Sum256([]byte(runID))
	return filepath.Join(base, hex.EncodeToString(sum[:])+".json")
}
