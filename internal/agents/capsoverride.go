package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// CapsOverride changes a run's effective caps at its next turn boundary.
// Zero leaves that field unchanged; removing the file does not undo an
// already applied change. Confirmation and event recording belong to callers.
type CapsOverride struct {
	MaxTurns     int       `json:"max_turns,omitempty"`
	MaxBudgetUSD float64   `json:"max_budget_usd,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
	Actor        string    `json:"actor,omitempty"`
}

func capsOverridePath(runID string) (string, error) {
	if strings.TrimSpace(runID) == "" || strings.HasPrefix(runID, ".") || strings.Contains(runID, "..") || strings.ContainsAny(runID, "/\\\x00") {
		return "", fmt.Errorf("caps override: invalid run id %q", runID)
	}
	dir := support.Path("caps")
	if dir == "" {
		return "", errors.New("caps override: could not resolve support dir")
	}
	return filepath.Join(dir, runID+".json"), nil
}

func validateCapsOverride(o CapsOverride) error {
	if o.MaxTurns < 0 || o.MaxBudgetUSD < 0 || math.IsNaN(o.MaxBudgetUSD) || math.IsInf(o.MaxBudgetUSD, 0) {
		return errors.New("caps override: caps must be nonnegative and finite")
	}
	if o.MaxTurns == 0 && o.MaxBudgetUSD == 0 {
		return errors.New("caps override: at least one positive cap is required")
	}
	return nil
}

// WriteCapsOverride persists validated caps atomically with private permissions.
func WriteCapsOverride(runID string, o CapsOverride) error {
	p, err := capsOverridePath(runID)
	if err != nil {
		return err
	}
	if err := validateCapsOverride(o); err != nil {
		return err
	}
	if o.UpdatedAt.IsZero() {
		o.UpdatedAt = time.Now().UTC()
	}
	b, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return fmt.Errorf("caps override: encode: %w", err)
	}
	if err := store.WriteAtomic(p, b, 0o600); err != nil {
		return fmt.Errorf("caps override: write: %w", err)
	}
	return nil
}

// ReadCapsOverride reports missing or corrupt records as absent. Corrupt bytes
// are quarantined and logged so one bad control never kills a running worker.
func ReadCapsOverride(runID string) (CapsOverride, bool, error) {
	p, err := capsOverridePath(runID)
	if err != nil {
		return CapsOverride{}, false, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return CapsOverride{}, false, nil
	}
	if err != nil {
		return CapsOverride{}, false, fmt.Errorf("caps override: read: %w", err)
	}
	var o CapsOverride
	err = json.Unmarshal(b, &o)
	if err == nil {
		err = validateCapsOverride(o)
	}
	if err != nil {
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("caps override: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("caps override: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
		}
		return CapsOverride{}, false, nil
	}
	return o, true, nil
}

// RemoveCapsOverride removes a staged override; an absent file is a no-op.
func RemoveCapsOverride(runID string) error {
	p, err := capsOverridePath(runID)
	if err != nil {
		return err
	}
	if err := support.GuardTestWrite(p); err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("caps override: remove: %w", err)
	}
	return nil
}
