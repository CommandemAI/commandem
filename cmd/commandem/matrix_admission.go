package main

import (
	"time"
)

// Reason words a Matrix reader reports about the local index. They cross to
// clients through contract/vocab.json (matrix_index_reasons); index_missing is
// reserved for a file that is genuinely absent.
const (
	matrixReasonIndexMissing      = "index_missing"
	matrixReasonRegistryChanged   = "registry_changed"
	matrixReasonSchemaMismatch    = "schema_mismatch"
	matrixReasonProjectionMissing = "projection_missing"
	matrixReasonStale             = "stale"
	matrixReasonCachedSnapshot    = "cached_snapshot"
	matrixReasonCachedOnly        = "cached_only"
)

// matrixIndexStaleAfter is the age past which a reader labels an otherwise
// usable index "stale". It is a label, not a refusal.
const matrixIndexStaleAfter = 6 * time.Hour

// matrixAvailability is one reader's verdict on the index file.
type matrixAvailability struct {
	State     string // unavailable | cached
	Reason    string
	UpdatedAt time.Time
	Age       time.Duration
}

// matrixIndexAvailability explains why an index can or cannot be served. The
// reason is derived from the file's real condition, never defaulted.
func matrixIndexAvailability(idx MatrixIndex, file matrixIndexFile, registryID string, now time.Time) matrixAvailability {
	out := matrixAvailability{State: "unavailable"}
	stamp := file.ModTime
	if idx.present {
		stamp = idx.UpdatedAt
	}
	out.UpdatedAt = stamp
	if !stamp.IsZero() {
		out.Age = now.Sub(stamp)
		if out.Age < 0 {
			out.Age = 0
		}
	}
	switch {
	case file.State == "absent":
		out.Reason = matrixReasonIndexMissing
	case !idx.present:
		out.Reason = matrixReasonSchemaMismatch
	case idx.Registry != registryID:
		out.Reason = matrixReasonRegistryChanged
	default:
		out.State = "cached"
		switch {
		case out.Age > matrixIndexStaleAfter:
			out.Reason = matrixReasonStale
		case idx.Projection == nil || !idx.Projection.IndexUpdatedAt.Equal(idx.UpdatedAt):
			out.Reason = matrixReasonProjectionMissing
		default:
			out.Reason = matrixReasonCachedSnapshot
		}
	}
	return out
}
