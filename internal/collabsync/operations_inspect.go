package collabsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// InspectOperationsState reads and upgrades an OperationsStore snapshot only
// in memory. Unlike Load it creates no lock file, rewrites no older schema, and
// never quarantines invalid bytes. Atomic store replacement means an unlocked
// reader observes either the old complete file or the new complete file.
// Dry-run and diagnostic surfaces use this when their no-write claim matters.
func InspectOperationsState(store *OperationsStore) (OperationsState, LoadReport, error) {
	if store == nil || strings.TrimSpace(store.path) == "" {
		return OperationsState{}, LoadReport{}, errors.New("collaboration operations store path is required")
	}
	raw, err := os.ReadFile(store.path)
	if errors.Is(err, fs.ErrNotExist) {
		return emptyOperationsState(), LoadReport{Missing: true}, nil
	}
	if err != nil {
		return OperationsState{}, LoadReport{}, fmt.Errorf("read collaboration operations store: %w", err)
	}
	var state OperationsState
	if err := json.Unmarshal(raw, &state); err != nil {
		return OperationsState{}, LoadReport{Cause: "invalid JSON"}, fmt.Errorf("invalid collaboration operations store: %w", err)
	}
	if state.SchemaVersion > OperationsStoreSchemaVersion {
		return state, LoadReport{}, nil
	}
	if err := ValidateOperationsState(state); err != nil {
		return OperationsState{}, LoadReport{Cause: "invalid state"}, fmt.Errorf("invalid collaboration operations store: %w", err)
	}
	if _, err := migrateLegacyOperationsState(&state); err != nil {
		return OperationsState{}, LoadReport{Cause: "migration refused"}, err
	}
	canonicalizeOperationsState(&state)
	if err := ValidateOperationsState(state); err != nil {
		return OperationsState{}, LoadReport{Cause: "migrated state invalid"}, err
	}
	return state, LoadReport{}, nil
}
