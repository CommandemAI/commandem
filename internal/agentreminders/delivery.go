package agentreminders

import (
	"context"
	"errors"
	"time"
)

// OwnershipCheck returns a fixed, non-secret reason when the current project,
// definition or Mission no longer authorizes this reminder. Sender errors are
// deliberately not persisted: provider/system stderr may contain private data.
type OwnershipCheck func(Reminder) string
type Sender func(Reminder) error

var (
	ErrNotificationUnavailable    = errors.New("notification adapter unavailable before start")
	ErrNotificationOutcomeUnknown = errors.New("notification adapter outcome unknown after interruption")
)

type DeliveryResult struct {
	Attempted int // Sender invocations, NOT OS-process starts or confirmed displays.
	Delivered int
	Failed    int
}

// DeliverDue attempts only records claimed durably by this caller. Locks are
// released before ownership checks and sending, so an unavailable OS service
// cannot prevent listing/cancellation. Cancellation cannot retract a send that
// has already been admitted. No claimed/error record is automatically retried.
func (s *Store) DeliverDue(now time.Time, check OwnershipCheck, send Sender) (DeliveryResult, error) {
	return s.DeliverDueContext(context.Background(), now, check, send)
}

// DeliverDueContext checks shutdown before every admission. An interruption
// after a durable claim remains unknown, never a fabricated failed send.
func (s *Store) DeliverDueContext(ctx context.Context, now time.Time, check OwnershipCheck, send Sender) (DeliveryResult, error) {
	var result DeliveryResult
	if ctx == nil || check == nil || send == nil {
		return result, errors.New("owned reminder delivery requires ownership check and sender")
	}
	rows, err := s.List()
	if err != nil {
		return result, err
	}
	for _, r := range rows {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if r.State != Pending || r.DueAt.After(now) {
			continue
		}
		claimed, ok, err := s.Claim(r.ID, now)
		if err != nil {
			return result, err
		}
		if !ok {
			continue
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		reason := check(claimed)
		switch reason {
		case "", "registry_unavailable", "project_changed_or_missing", "owner_missing_or_invalid", "mission_missing_or_invalid":
		default:
			reason = "ownership_refused"
		}
		if reason == "" {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			result.Attempted++
			if err := send(claimed); err != nil {
				if errors.Is(err, ErrNotificationOutcomeUnknown) {
					return result, err
				}
				if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
					return result, ctx.Err()
				}
				reason = "notification_failed"
				if errors.Is(err, ErrNotificationUnavailable) {
					reason = "notification_unavailable"
				}
			}
		}
		if reason == "" {
			result.Delivered++
		} else {
			result.Failed++
		}
		if err := s.complete(r.ID, now, reason); err != nil {
			return result, err
		}
	}
	return result, nil
}
