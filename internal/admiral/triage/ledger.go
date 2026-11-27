package triage

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	auditSchema    = 1
	auditLineLimit = 8 << 10
)

// AuditVerdict is the outcome a deterministic triage caller has already chosen.
type AuditVerdict string

const (
	AuditEscalate   AuditVerdict = "escalate"
	AuditBatch      AuditVerdict = "batch"
	AuditDismiss    AuditVerdict = "dismiss"
	AuditAutoAction AuditVerdict = "auto_action"
)

// ErrAuditConflict reports that a retry would change a recorded decision.
var ErrAuditConflict = errors.New("triage decision ID already has different evidence")

// AuditRecord describes one decision. ID identifies the decision and ItemID
// identifies the originating note or escalation. Evidence describes the rule's
// matched facts without copying the original message.
type AuditRecord struct {
	SchemaVersion int          `json:"schema_version"`
	ID            string       `json:"id"`
	ItemID        string       `json:"item_id"`
	At            time.Time    `json:"at"`
	Rule          string       `json:"rule"`
	Verdict       AuditVerdict `json:"verdict"`
	Evidence      string       `json:"evidence"`
}

func (r AuditRecord) validate() error {
	if r.SchemaVersion != auditSchema {
		return fmt.Errorf("unsupported triage audit schema %d", r.SchemaVersion)
	}
	for _, field := range []struct{ name, value string }{
		{"id", r.ID}, {"item_id", r.ItemID}, {"rule", r.Rule}, {"evidence", r.Evidence},
	} {
		if strings.TrimSpace(field.value) == "" || !utf8.ValidString(field.value) {
			return fmt.Errorf("triage audit %s must be nonempty valid text", field.name)
		}
	}
	if r.At.IsZero() {
		return errors.New("triage audit time is required")
	}
	switch r.Verdict {
	case AuditEscalate, AuditBatch, AuditDismiss, AuditAutoAction:
		return nil
	default:
		return fmt.Errorf("unknown triage audit verdict %q", r.Verdict)
	}
}

// AuditCounts counts each decision at or after a requested time.
type AuditCounts struct {
	Escalated    int `json:"escalated"`
	Batched      int `json:"batched"`
	Dismissed    int `json:"dismissed"`
	AutoActioned int `json:"auto_actioned"`
}

// Ledger stores triage decisions under the Admiral support directory.
type Ledger struct{ path string }

func NewLedger(supportDir string) Ledger {
	if strings.TrimSpace(supportDir) == "" {
		return Ledger{}
	}
	return Ledger{path: filepath.Join(supportDir, "admiral", "triage.jsonl")}
}

// Record appends a decision once. Callers retry with the same ID and facts.
func (l Ledger) Record(record AuditRecord) error {
	if l.path == "" {
		return errors.New("triage audit requires a support directory")
	}
	if record.SchemaVersion == 0 {
		record.SchemaVersion = auditSchema
	}
	record.At = record.At.UTC()
	if err := record.validate(); err != nil {
		return err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if len(data) >= auditLineLimit {
		return fmt.Errorf("triage audit record exceeds %d bytes", auditLineLimit-1)
	}
	if err := support.GuardTestWrite(l.path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	release, err := store.Lock(l.path)
	if err != nil {
		return err
	}
	defer release()

	var existing *AuditRecord
	if err := l.scan(func(r AuditRecord) {
		if r.ID == record.ID {
			existing = &r
		}
	}); err != nil {
		return err
	}
	if existing == nil {
		return store.AppendLine(l.path, data, 0o600)
	}
	if *existing != record {
		return ErrAuditConflict
	}
	return nil
}

// CountsSince reads the ledger without creating or changing support state.
func (l Ledger) CountsSince(since time.Time) (AuditCounts, error) {
	var counts AuditCounts
	if err := l.scan(func(r AuditRecord) {
		if r.At.Before(since) {
			return
		}
		switch r.Verdict {
		case AuditEscalate:
			counts.Escalated++
		case AuditBatch:
			counts.Batched++
		case AuditDismiss:
			counts.Dismissed++
		case AuditAutoAction:
			counts.AutoActioned++
		}
	}); err != nil {
		return AuditCounts{}, err
	}
	return counts, nil
}

func (l Ledger) scan(visit func(AuditRecord)) error {
	if l.path == "" {
		return errors.New("triage audit requires a support directory")
	}
	info, err := os.Lstat(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("triage audit ledger is not a regular file")
	}
	file, err := os.Open(l.path)
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, opened) {
		return errors.New("triage audit ledger changed while opening")
	}

	// Count a fixed prefix if a writer appends while a reader scans.
	reader := bufio.NewReaderSize(io.LimitReader(file, opened.Size()), auditLineLimit)
	seen := make(map[string]bool)
	for number := 1; ; number++ {
		line, err := reader.ReadSlice('\n')
		if err == io.EOF && len(line) == 0 {
			return nil
		}
		if err != nil || !utf8.Valid(line) {
			return fmt.Errorf("triage audit line %d is not a complete record within %d bytes", number, auditLineLimit)
		}
		var record AuditRecord
		if err := json.Unmarshal(line, &record); err != nil {
			return fmt.Errorf("triage audit line %d: %w", number, err)
		}
		if err := record.validate(); err != nil {
			return fmt.Errorf("triage audit line %d: %w", number, err)
		}
		if seen[record.ID] {
			return fmt.Errorf("triage audit line %d repeats a decision ID", number)
		}
		seen[record.ID] = true
		record.At = record.At.UTC()
		visit(record)
	}
}
