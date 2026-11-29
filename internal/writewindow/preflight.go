package writewindow

import (
	"fmt"

	"github.com/CommandemAI/commandem/internal/store"
)

// Check reads the same lease as Read, with an immediate refusal if a writer
// has the lock. A hook must neither wait on a wedged writer nor guess that
// an unobserved window is open.
func (s Store) Check(project string, callerSession ...string) (Lease, error) {
	lease, err := s.access(project, "", "", HoldOptions{}, tryReadLock)
	if err != nil {
		return lease, err
	}
	if lease.State == Held && !lease.Expired {
		if len(callerSession) > 0 && callerSession[0] != "" && callerSession[0] == lease.HolderSession {
			return lease, nil
		}
		return lease, heldError(lease)
	}
	return lease, nil
}

func tryReadLock(path string) (func(), error) {
	release, ok, err := store.TryLock(path)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("write window is being updated. Retry after the update completes")
	}
	return release, nil
}

func heldError(lease Lease) error {
	if lease.HolderSession == "" {
		return fmt.Errorf("%w for %q: %s", ErrHeld, lease.Project, lease.Reason)
	}
	return fmt.Errorf("%w for %q by session %s: %s", ErrHeld, lease.Project, lease.HolderSession, lease.Reason)
}
