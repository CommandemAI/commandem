package announce

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

type ReceiptLifecycle string

const (
	ReceiptStaged    ReceiptLifecycle = "staged"
	ReceiptDelivered ReceiptLifecycle = "delivered"
	ReceiptRead      ReceiptLifecycle = "read"
	// ReceiptActed is reached only by the receiver's explicit ack (RecordActed).
	ReceiptActed   ReceiptLifecycle = "acted"
	ReceiptExpired ReceiptLifecycle = "expired"
)

// ReceiptView is an exact note's content-free state. Outcome retains the
// routing vocabulary, including routes outside the delivery lifecycle.
type ReceiptView struct {
	SchemaVersion     int              `json:"schema_version"`
	ID                string           `json:"id"`
	Project           string           `json:"project"`
	MissionRef        string           `json:"mission_ref,omitempty"`
	Lifecycle         ReceiptLifecycle `json:"lifecycle,omitempty"`
	CoordinationState string           `json:"coordination_state,omitempty"`
	Outcome           Outcome          `json:"outcome,omitempty"`
	StagedAt          time.Time        `json:"staged_at"`
	ResolvedAt        *time.Time       `json:"resolved_at,omitempty"`
	ReadAt            *time.Time       `json:"read_at,omitempty"`
	ProviderStatus    string           `json:"provider_status,omitempty"`
	ActedAt           *time.Time       `json:"acted_at,omitempty"`
	ActedEvidence     string           `json:"acted_evidence,omitempty"`
}

var (
	ErrInvalidReceiptID = errors.New("announce receipt id must be a bounded token")
	ErrReceiptNotFound  = errors.New("announce receipt not found in retained state")
	ErrReceiptAmbiguous = errors.New("announce receipt id prefix matches more than one note; use the full id")
)

const maxStagedReceiptBytes = 4 << 20

// LookupReceipt inspects one exact ID without migrating or modifying any
// store. A durable resolution takes precedence over a leftover staging file.
func LookupReceipt(id string, now time.Time) (ReceiptView, error) {
	if full, err := resolveReceiptID(id); err == nil {
		id = full
	}
	view, err := lookupBaseReceipt(id, now)
	if err != nil {
		return view, err
	}
	view.MissionRef = missionRefForReceipt(view)
	if view.Lifecycle == ReceiptExpired {
		return view, nil
	}
	if ack, ok := readAck(id); ok && !ack.ActedAt.After(now) {
		if view.Outcome == OutcomeDelivered && view.ResolvedAt != nil &&
			!ack.ActedAt.Before(*view.ResolvedAt) && ackRecipientMatches(id, ack.From) {
			view.CoordinationState = "acked"
		}
		view.Lifecycle, view.ActedAt, view.ActedEvidence = ReceiptActed, &ack.ActedAt, ack.Evidence
	}
	return view, nil
}

func lookupBaseReceipt(id string, now time.Time) (ReceiptView, error) {
	if !validBoundedToken(id, maxReceiptIDBytes) {
		return ReceiptView{}, ErrInvalidReceiptID
	}
	full, err := resolveReceiptID(id)
	if err != nil {
		return ReceiptView{}, err
	}
	id = full
	if now.IsZero() {
		return ReceiptView{}, errors.New("announce receipt needs an observation time")
	}
	routed, err := lookupRoutingReceipt(id)
	if err == nil {
		return projectReceipt(routed, now), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return ReceiptView{}, err
	}
	named, err := lookupNamedRecord(id)
	if err == nil {
		return projectReceipt(namedReceipt(named, now), now), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return ReceiptView{}, fmt.Errorf("inspect named announce note: %w", err)
	}
	staged, stagedErr := lookupStagedReceipt(id)
	// The watcher writes a receipt before removing the stage. Recheck to
	// cover a promotion that occurred after the first receipt lookup.
	routed, err = lookupRoutingReceipt(id)
	if err == nil {
		return projectReceipt(routed, now), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return ReceiptView{}, err
	}
	if errors.Is(stagedErr, os.ErrNotExist) {
		return ReceiptView{}, ErrReceiptNotFound
	}
	return staged, stagedErr
}

func lookupNamedRecord(id string) (NamedRecord, error) {
	raw, err := readReceiptDocument(support.InspectionPath("announce_named", id+".json"), MaxNamedRecordBytes)
	if err != nil {
		return NamedRecord{}, err
	}
	var record NamedRecord
	if json.Unmarshal(raw, &record) != nil || record.ID != id || ValidateNamedRecord(record) != nil {
		return NamedRecord{}, errors.New("invalid named announce note")
	}
	return record, nil
}

func lookupRoutingReceipt(id string) (Receipt, error) {
	var receipt Receipt
	data, err := readReceiptDocument(support.InspectionPath("announce_receipts", id+".json"), maxReceiptBytes)
	if err != nil {
		return receipt, fmt.Errorf("inspect announce routing receipt: %w", err)
	}
	if json.Unmarshal(data, &receipt) != nil || receipt.ID != id || ValidateReceipt(receipt) != nil {
		return Receipt{}, errors.New("invalid announce routing receipt")
	}
	return receipt, nil
}

func lookupStagedReceipt(id string) (ReceiptView, error) {
	data, err := readReceiptDocument(support.InspectionPath("announce", sanitize(id)+".json"), maxStagedReceiptBytes)
	if err != nil {
		return ReceiptView{}, fmt.Errorf("inspect staged announce note: %w", err)
	}
	var record struct {
		ID        string    `json:"id"`
		Project   string    `json:"project"`
		CreatedAt time.Time `json:"created_at"`
	}
	if json.Unmarshal(data, &record) != nil || !validProject(record.Project) || record.CreatedAt.IsZero() {
		return ReceiptView{}, errors.New("invalid staged announce note")
	}
	// The original staging filename maps dots to hyphens. An exact ID
	// disagreement is an absent note, even if its filename exists.
	if record.ID != id {
		return ReceiptView{}, os.ErrNotExist
	}
	return ReceiptView{SchemaVersion: ReceiptSchemaVersion, ID: id, Project: record.Project,
		Lifecycle: ReceiptStaged, CoordinationState: string(OutcomeStored), StagedAt: record.CreatedAt}, nil
}

func projectReceipt(receipt Receipt, now time.Time) ReceiptView {
	view := ReceiptView{SchemaVersion: ReceiptSchemaVersion, ID: receipt.ID, Project: receipt.Project,
		Outcome: receipt.Outcome, StagedAt: receipt.StagedAt, ResolvedAt: &receipt.ResolvedAt}
	switch receipt.Outcome {
	case OutcomeStored:
		view.Lifecycle, view.ResolvedAt = ReceiptStaged, nil
		view.CoordinationState = string(OutcomeStored)
	case OutcomeDelivered:
		view.Lifecycle = ReceiptDelivered
		statuses, _ := DeliveryStatuses([]Receipt{receipt}, now)
		view.ProviderStatus = statuses[0].Status
		view.CoordinationState = coordinationLifecycle(receipt, statuses[0], now)
		if receipt.ReadAt != nil && !receipt.ReadAt.After(now) {
			view.Lifecycle, view.ReadAt = ReceiptRead, receipt.ReadAt
		}
	case OutcomeExpired:
		view.Lifecycle = ReceiptExpired
	}
	return view
}

// Open the validated leaf beneath the inspected directory. The named store
// retains its private-directory rule. Ordinary stages have a legacy 0755
// directory, with the same private ownership/mode rules on each file.
func readReceiptDocument(path string, maxBytes int64) ([]byte, error) {
	if path == "" {
		return nil, errors.New("announce support path unavailable")
	}
	dir, name := filepath.Dir(path), filepath.Base(path)
	directory, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	flags, private := namedReadFlags()
	if !directory.IsDir() || (private && (filepath.Base(dir) == "announce_named" || filepath.Base(dir) == missionLinkDir) && !namedDirectorySafe(directory)) {
		return nil, errors.New("announce state is not in a safe directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	current, err := root.Stat(".")
	if err != nil || !os.SameFile(directory, current) {
		return nil, errors.New("announce directory changed before inspection")
	}
	before, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	safe := func(info os.FileInfo) bool {
		return info.Mode().IsRegular() && info.Size() <= maxBytes && (!private || namedDataFileSafe(info))
	}
	if !safe(before) {
		return nil, errors.New("announce state is not a bounded regular file")
	}
	file, err := root.OpenFile(name, flags, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !safe(opened) || !os.SameFile(before, opened) {
		return nil, errors.New("announce state changed before inspection")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	after, err := root.Lstat(name)
	if err != nil || !safe(after) || !os.SameFile(opened, after) || opened.Size() != after.Size() ||
		!opened.ModTime().Equal(after.ModTime()) || int64(len(data)) > maxBytes {
		return nil, errors.New("announce state changed during inspection")
	}
	return data, nil
}

// resolveReceiptID expands a bare numeric id ("1796537247", the part a relay
// quotes) to the one stored id it prefixes ("1796537247-ab12cd34ef56").
// An exact or non-numeric id is returned as is; a prefix matching more than
// one note is refused, never guessed.
func resolveReceiptID(id string) (string, error) {
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return id, nil
	}
	seen := map[string]bool{}
	// Staged notes ("announce") count too: a relay quoted while its note is
	// still staged must resolve (post-landing audit 2026-12-06).
	for _, dir := range []string{support.InspectionPath("announce_receipts"), support.InspectionPath("announce_named"), support.InspectionPath("announce")} {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := strings.TrimSuffix(e.Name(), ".json")
			if name != e.Name() && strings.HasPrefix(name, id+"-") {
				seen[name] = true
			}
		}
	}
	switch len(seen) {
	case 0:
		return id, nil
	case 1:
		for full := range seen {
			return full, nil
		}
	}
	return "", ErrReceiptAmbiguous
}
