package wblease

import "time"

// Progress contains explicit updates to the holder's reported metadata. A nil
// field preserves its value. Touch records a successful local land.
type Progress struct {
	Task, Mission, Blocked *string
	Touch                  bool
}

// Apply changes only reported metadata and advances UpdatedAt when something
// changed. A repeated beat with the same values leaves the lease untouched.
func (p Progress) Apply(lease *Lease, now time.Time) bool {
	changed := false
	for _, field := range []struct {
		dst, src *string
	}{
		{&lease.Task, p.Task}, {&lease.Mission, p.Mission}, {&lease.Blocked, p.Blocked},
	} {
		if field.src != nil && *field.dst != *field.src {
			*field.dst = *field.src
			changed = true
		}
	}
	if changed || p.Touch {
		updated, _ := parseUTC(lease.UpdatedAt)
		if now.After(updated) {
			lease.UpdatedAt = now.UTC().Format(time.RFC3339Nano)
			return true
		}
	}
	return changed
}

// SameTake compares the stable identity of one lease acquisition.
func (l Lease) SameTake(other Lease) bool {
	return l.Slot == other.Slot && l.BaseProject == other.BaseProject &&
		l.Owner == other.Owner && l.TakenAt == other.TakenAt
}

// UpdateProgress compares the original acquisition and then patches the
// existing lease under the same lock. A missing or retaken lease stays intact.
func (s Store) UpdateProgress(baseSlug string, original Lease, progress Progress, now time.Time) error {
	_, err := s.access(baseSlug, original.BaseProject, original.Slot, nil, false, func(current *Lease) bool {
		updated, _ := parseUTC(current.UpdatedAt)
		return current.SameTake(original) && !now.Before(updated) && progress.Apply(current, now)
	})
	return err
}
