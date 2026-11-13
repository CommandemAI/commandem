package journal

import "context"

// CheckWriteContext checks cancellation and the package's complete process,
// privacy, harness and directory guards before a caller performs subject lookup.
// It is NOT business admission: success neither classifies a subject's privacy
// nor enables the journal, acquires a lock, grants owner authority, or authorizes
// a later write. Callers must still use the ordinary guarded writer and its
// trusted subject admission; administrative verbs keep their own owner gates.
// The check creates no state and does not call AdmitSubject.
func (j *Journal) CheckWriteContext(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := j.guards(); err != nil {
		return err
	}
	return ctx.Err()
}
