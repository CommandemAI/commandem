package continuationrelay

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type DeliveryRecord struct {
	SchemaVersion int                      `json:"schema_version"`
	RelayID       string                   `json:"relay_id"`
	ManifestID    string                   `json:"manifest_id"`
	Route         Route                    `json:"route"`
	Manifest      contextmanifest.Manifest `json:"manifest"`
}

// WriteDelivery atomically persists the route and manifest as one authority
// record. Runs and receipts project its content-addressed join keys, but this
// file is the crash-safe source when a process exits between provider
// acceptance and the later run-record update.
func WriteDelivery(resolution DeliveryResolution) (DeliveryRecord, error) {
	return writeDeliveryAt(support.Path("quota_relay_deliveries"), resolution)
}

func ReadDelivery(relayID string) (DeliveryRecord, error) {
	return readDeliveryAt(support.Path("quota_relay_deliveries"), relayID)
}

func writeDeliveryAt(base string, resolution DeliveryResolution) (DeliveryRecord, error) {
	record, err := deliveryRecord(resolution)
	if err != nil {
		return DeliveryRecord{}, err
	}
	if base == "" {
		return DeliveryRecord{}, errors.New("quota relay delivery support directory unavailable")
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return DeliveryRecord{}, fmt.Errorf("quota relay delivery mkdir: %w", err)
	}
	if err := os.Chmod(base, 0o700); err != nil {
		return DeliveryRecord{}, fmt.Errorf("quota relay delivery permissions: %w", err)
	}
	path := deliveryPath(base, record.RelayID)
	release, err := store.Lock(path)
	if err != nil {
		return DeliveryRecord{}, err
	}
	defer release()
	if prior, readErr := readDeliveryPath(path); readErr == nil {
		if sameDeliveryRecord(prior, record) {
			return prior, nil
		}
		return DeliveryRecord{}, errors.New("quota relay delivery already exists with different evidence")
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return DeliveryRecord{}, fmt.Errorf("quota relay delivery existing record: %w", readErr)
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return DeliveryRecord{}, err
	}
	if err := store.WriteAtomic(path, append(data, '\n'), 0o600); err != nil {
		return DeliveryRecord{}, err
	}
	return record, nil
}

func readDeliveryAt(base, relayID string) (DeliveryRecord, error) {
	if base == "" || relayID == "" {
		return DeliveryRecord{}, errors.New("quota relay delivery identity unavailable")
	}
	return readDeliveryPath(deliveryPath(base, relayID))
}

func readDeliveryPath(path string) (DeliveryRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return DeliveryRecord{}, err
	}
	var record DeliveryRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return DeliveryRecord{}, err
	}
	if err := validateDeliveryRecord(record); err != nil {
		return DeliveryRecord{}, err
	}
	return record, nil
}

func deliveryRecord(resolution DeliveryResolution) (DeliveryRecord, error) {
	if resolution.Error != nil || resolution.Manifest == nil {
		return DeliveryRecord{}, errors.New("quota relay delivery is not sealed")
	}
	record := DeliveryRecord{SchemaVersion: SchemaVersion, RelayID: resolution.Route.RelayID,
		ManifestID: resolution.Route.ManifestID, Route: resolution.Route, Manifest: *resolution.Manifest}
	if err := validateDeliveryRecord(record); err != nil {
		return DeliveryRecord{}, err
	}
	return record, nil
}

func validateDeliveryRecord(record DeliveryRecord) error {
	if record.SchemaVersion != SchemaVersion || record.RelayID == "" || record.Route.RelayID != record.RelayID ||
		record.Route.ContextState != StateDelivered || record.Route.DestinationSessionID == "" ||
		record.ManifestID == "" || record.Route.ManifestID != record.ManifestID ||
		record.Manifest.SessionID != record.Route.DestinationSessionID || record.Manifest.RunID == "" ||
		record.Manifest.TurnSeq < 1 || record.Manifest.CapturedAt.IsZero() {
		return errors.New("quota relay delivery record is incomplete")
	}
	manifestID, err := manifestDigest(record.Manifest)
	if err != nil || manifestID != record.ManifestID {
		return errors.New("quota relay delivery manifest digest changed")
	}
	return nil
}

func deliveryPath(base, relayID string) string {
	sum := sha256.Sum256([]byte(relayID))
	return filepath.Join(base, hex.EncodeToString(sum[:])+".json")
}

func sameDeliveryRecord(a, b DeliveryRecord) bool {
	left, leftErr := json.Marshal(a)
	right, rightErr := json.Marshal(b)
	return leftErr == nil && rightErr == nil && string(left) == string(right)
}
