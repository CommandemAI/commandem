package writewindow

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type staffDispatchCursor struct {
	SchemaVersion int                             `json:"schema_version"`
	Seats         map[string]staffSeatReservation `json:"seats"`
}

type staffSeatReservation struct {
	LastEvidenceID string              `json:"last_evidence_id"`
	Reserved       map[string]struct{} `json:"reserved"`
}

// ReserveStaffDispatch consumes a seat/evidence pair under the project hold
// lock. A true result authorizes one attempt after the lock is released. It
// does not represent successful delivery. A crash before delivery burns the
// reservation rather than risking a second send when a mailbox record expires.
func (s Store) ReserveStaffDispatch(project, seat, evidenceID string) (bool, error) {
	if seat == "" || seat != strings.TrimSpace(seat) || evidenceID == "" || evidenceID != strings.TrimSpace(evidenceID) {
		return false, errors.New("staff dispatch requires an exact seat and evidence ID")
	}
	holdPath, err := s.path(project)
	if err != nil {
		return false, err
	}
	cursorPath := filepath.Join(filepath.Dir(holdPath), "staff-dispatch", filepath.Base(holdPath))
	if err := support.GuardTestWrite(holdPath); err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(holdPath), 0o700); err != nil {
		return false, err
	}
	unlock, err := store.Lock(holdPath)
	if err != nil {
		return false, err
	}
	defer unlock()

	cursor, err := readStaffDispatchCursor(cursorPath)
	if err != nil {
		return false, err
	}
	record := cursor.Seats[seat]
	if _, reserved := record.Reserved[evidenceID]; reserved {
		return false, nil
	}
	if record.Reserved == nil {
		record.Reserved = make(map[string]struct{})
	}
	// Retain earlier reservations. Comparing only the most recent ID would
	// allow an old trigger to return after a newer trigger advanced the cursor.
	record.Reserved[evidenceID] = struct{}{}
	record.LastEvidenceID = evidenceID
	cursor.Seats[seat] = record
	data, err := json.Marshal(cursor)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(cursorPath), 0o700); err != nil {
		return false, err
	}
	if err := store.WriteAtomic(cursorPath, data, 0o600); err != nil {
		return false, err
	}
	return true, nil
}

func readStaffDispatchCursor(path string) (staffDispatchCursor, error) {
	var cursor staffDispatchCursor
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return staffDispatchCursor{SchemaVersion: 1, Seats: make(map[string]staffSeatReservation)}, nil
	}
	if err != nil {
		return cursor, err
	}
	if !info.Mode().IsRegular() {
		return cursor, errors.New("staff dispatch cursor is not a regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cursor, err
	}
	if err := json.Unmarshal(data, &cursor); err != nil {
		return cursor, err
	}
	if cursor.SchemaVersion != 1 || cursor.Seats == nil {
		return cursor, errors.New("invalid staff dispatch cursor")
	}
	for _, record := range cursor.Seats {
		if _, ok := record.Reserved[record.LastEvidenceID]; !ok || record.LastEvidenceID == "" {
			return cursor, errors.New("invalid staff dispatch reservation")
		}
	}
	return cursor, nil
}
