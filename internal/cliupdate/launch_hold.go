package cliupdate

import "encoding/json"

// CheckMaintenanceLaunchHistory never acquires locks, signals processes, or
// rewrites a failed receipt. Callers hold their launch/update lease. Only an
// explicit read-only ESRCH observation may reconcile an unresolved original
// group for owner use; automatic retry still separately requires review.
func CheckMaintenanceLaunchHistory(root, agent string) error {
	if !maintenancePlatformSupported() {
		return ErrMaintenanceUnsupported
	}
	return checkMaintenanceLaunchHistory(root, agent, maintenanceOriginalGroupAbsent)
}

func checkMaintenanceLaunchHistory(root, agent string, absent func(int) bool) error {
	history, err := readMaintenanceHistory(root, agent)
	if err != nil {
		return ErrMaintenanceUnknown
	}
	if history == nil {
		return nil
	}
	if history.state == "updating" {
		return ErrMaintenanceBusy
	}
	var reason *string
	if raw, exists := history.fields["reason"]; exists {
		if json.Unmarshal(raw, &reason) != nil || reason == nil {
			return ErrMaintenanceUnknown
		}
	}
	groupRaw, hasGroup := history.fields["process_group"]
	closedRaw, hasClosed := history.fields["closure_verified"]
	if !hasGroup && !hasClosed {
		if reason != nil {
			switch *reason {
			case "update_process_group_unresolved", "update_process_group_present", "update_process_group_unknown":
				return ErrMaintenanceUnknown
			}
		}
		return nil // Legacy terminal receipt, with no unfinished-group claim.
	}
	var group *int
	var closed *bool
	if !hasGroup || !hasClosed || json.Unmarshal(groupRaw, &group) != nil || group == nil ||
		json.Unmarshal(closedRaw, &closed) != nil || closed == nil || *group < 0 || *group == 1 {
		return ErrMaintenanceUnknown
	}
	if *closed {
		if reason != nil && *reason == "update_process_group_unresolved" {
			return ErrMaintenanceUnknown
		}
		return nil
	}
	if *group <= 1 || absent == nil {
		return ErrMaintenanceUnknown
	}
	if absent(*group) {
		return nil
	}
	return ErrMaintenanceBusy
}
