package cliupdate

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

// ReviewMaintenanceHistory reads the last receipt without repairing, clearing,
// or rewriting it. Automatic maintenance calls this while holding its exclusive
// update lease, before replacing any prior receipt or performing an effect.
// A failed or unfinished attempt requires an explicit owner review/retry even
// if a separate launch admission later observes its process group absent.
func ReviewMaintenanceHistory(root, agent string) (reviewRequired bool, reason string, err error) {
	history, err := readMaintenanceHistory(root, agent)
	if err != nil {
		return false, "maintenance_history_unknown", err
	}
	if history == nil {
		return false, "", nil
	}
	switch history.state {
	case "updating", "failed", "post_check_failed":
		return true, "prior_update_requires_review", nil
	default:
		return false, "", nil
	}
}

// The projection does not interpret commands, credentials, or free-form
// reasons. Other same-package admission checks may strictly decode additive
// lifecycle fields from the duplicate-free object after this validation.
type maintenanceHistory struct {
	state  string
	fields map[string]json.RawMessage
}

func readMaintenanceHistory(root, agent string) (*maintenanceHistory, error) {
	data, err := ReadMaintenanceRecord(root, agent)
	if errors.Is(err, ErrMaintenanceRecordMissing) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Join(ErrMaintenanceRecordUnknown, err)
	}
	fields, ok := activityObject(data)
	if !ok {
		return nil, ErrMaintenanceRecordUnknown
	}
	var state string
	if json.Unmarshal(fields["state"], &state) != nil {
		return nil, ErrMaintenanceRecordUnknown
	}
	switch state {
	case "refused", "deferred", "cancelled", "updated", "failed", "post_check_failed", "updating":
	default:
		return nil, ErrMaintenanceRecordUnknown
	}
	plan, ok := activityObject(fields["plan"])
	if !ok {
		return nil, ErrMaintenanceRecordUnknown
	}
	var name, before, target string
	if json.Unmarshal(plan["name"], &name) != nil || name != agent ||
		json.Unmarshal(plan["prior_version"], &before) != nil ||
		json.Unmarshal(plan["target_version"], &target) != nil {
		return nil, ErrMaintenanceRecordUnknown
	}
	if _, err := clitracking.NormalizeVersion(before); err != nil {
		return nil, ErrMaintenanceRecordUnknown
	}
	if _, err := clitracking.NormalizeVersion(target); err != nil {
		return nil, ErrMaintenanceRecordUnknown
	}
	var started, ended time.Time
	if json.Unmarshal(fields["started_at"], &started) != nil || started.IsZero() {
		return nil, ErrMaintenanceRecordUnknown
	}
	if raw, exists := fields["ended_at"]; exists {
		if json.Unmarshal(raw, &ended) != nil {
			return nil, ErrMaintenanceRecordUnknown
		}
	}
	if (state != "updating" && ended.IsZero()) || (!ended.IsZero() && ended.Before(started)) {
		return nil, ErrMaintenanceRecordUnknown
	}
	return &maintenanceHistory{state: state, fields: fields}, nil
}
