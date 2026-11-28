package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/matrixrefreshjournal"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/support"
)

const matrixRefreshWriteBudget = 20 * time.Millisecond

var matrixRefreshWriteInFlight atomic.Bool
var matrixRefreshAppend = func(ctx context.Context, root string, r matrixrefreshjournal.Record) error {
	return (matrixrefreshjournal.Store{Root: root}).Append(ctx, r)
}

// One immutable terminal record, no queue or retry. An interrupted refresh or
// dropped/busy/failed journal write may leave no record. A syscall is not a
// hard-deadline operation; an unresponsive writer retains the single slot.
func publishMatrixRefresh(r matrixrefreshjournal.Record) <-chan struct{} {
	if !matrixRefreshWriteInFlight.CompareAndSwap(false, true) {
		return nil
	}
	root := support.InspectionPath("matrix_refresh_v1")
	appendRecord := matrixRefreshAppend
	ctx, cancel := context.WithTimeout(context.Background(), matrixRefreshWriteBudget)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer func() { matrixRefreshWriteInFlight.Store(false); close(done) }()
		_ = appendRecord(ctx, root, r)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
	return done
}

type matrixRefreshAttempt struct {
	began    time.Time
	record   matrixrefreshjournal.Record
	stats    *sessiongraph.BuildStats
	finished bool
}

func beginMatrixRefresh(scope, caller string) *matrixRefreshAttempt {
	now := time.Now()
	publication := "not_attempted"
	if scope == "project" {
		publication = "not_applicable"
	}
	return &matrixRefreshAttempt{began: now, record: matrixrefreshjournal.Record{
		SchemaVersion: 1, StartedAt: now.UTC(), Scope: scope, Caller: caller, Origin: matrixRefreshOriginFromEnv(), Coverage: "partial_unknown", GraphResult: "failed", Reason: "none", ErrorClass: "none_observed", InventoryPublication: publication, ProjectionPublication: publication,
	}}
}

func matrixRefreshErrorClass(err error) string {
	if err == nil {
		return "none_observed"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline"
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		return "unavailable"
	}
	var path *os.PathError
	if errors.As(err, &path) {
		return "io"
	}
	return "unknown"
}

func (a *matrixRefreshAttempt) failure(reason string, err error) {
	if a == nil {
		return
	}
	a.record.Reason = reason
	a.record.ErrorClass = matrixRefreshErrorClass(err)
}

func (a *matrixRefreshAttempt) inventoryFailure(reason string, err error, retained bool) {
	if a == nil {
		return
	}
	a.record.InventoryPublication = "failed"
	if retained {
		a.record.InventoryPublication = "retained_previous"
	}
	a.failure(matrixClosedReason(reason), err)
}

// rootFailure records an isolated root failure on a refresh that still
// published: the inventory is "published", the reason names the failed root.
func (a *matrixRefreshAttempt) rootFailure(reason string, err error) {
	if a != nil {
		a.failure(matrixClosedReason(reason), err)
	}
}

func matrixClosedReason(reason string) string {
	closed := "unclassified"
	switch reason {
	case "lock_unavailable":
		closed = "index_lock_unavailable"
	case "refresh_in_progress":
		closed = "index_lock_not_acquired"
	case "save_failed":
		closed = "index_save_failed"
	case "claude_root_inaccessible", "codex_root_inaccessible", "gemini_root_inaccessible":
		closed = "provider_root_inaccessible"
	case "claude_root_unavailable", "codex_root_unavailable", "gemini_root_unavailable":
		closed = "provider_root_unavailable"
	case "claude_inventory_failed", "codex_inventory_failed", "gemini_inventory_failed":
		closed = "provider_inventory_failed"
	}
	return closed
}

func (a *matrixRefreshAttempt) inventoryPublished(path string) {
	if a != nil {
		a.record.InventoryPublication = "published"
		if path == "" {
			a.record.InventoryPublication = "disabled"
		}
	}
}
func (a *matrixRefreshAttempt) projectionResult(state string, err error) {
	if a == nil {
		return
	}
	a.record.ProjectionPublication = state
	switch state {
	case "lock_not_acquired":
		a.failure("projection_lock_not_acquired", err)
	case "inventory_mismatch":
		a.failure("projection_inventory_mismatch", err)
	case "failed":
		a.failure("projection_save_failed", err)
	}
}

func (a *matrixRefreshAttempt) finish(g sessiongraph.Graph, projects int, truncated bool, err error) {
	if a == nil || a.finished {
		return
	}
	a.finished = true
	a.record.EndedAt = time.Now().UTC()
	a.record.DurationMS = time.Since(a.began).Milliseconds()
	a.record.Truncated = truncated
	a.record.Counts.Projects = projects
	a.record.Counts.Nodes = len(g.Nodes)
	a.record.Counts.Edges = len(g.Edges)
	a.record.Counts.Evidence = len(g.Evidence)
	stats := a.stats
	if g.Stats != nil {
		stats = g.Stats
	}
	if stats != nil {
		a.record.Counts.RootsScanned = stats.RootsScanned
		a.record.Counts.FilesScanned = stats.FilesScanned
		a.record.Counts.TranscriptParses = stats.TranscriptParses
		a.record.Counts.IndexEntries = stats.IndexEntries
		a.record.Counts.IndexDeletes = stats.IndexDeletes
		a.record.Counts.IndexTombstones = stats.IndexTombstones
		a.record.Counts.FeatureHits = stats.FeatureHits
		a.record.Counts.FeatureMisses = stats.FeatureMisses
		a.record.Counts.EmbeddingHits = stats.EmbeddingHits
		a.record.Counts.EmbeddingMisses = stats.EmbeddingMisses
	}
	if err == nil {
		a.record.GraphResult = "returned"
	} else if a.record.Reason == "none" {
		a.failure("unclassified", err)
	}
	publishMatrixRefresh(a.record)
}

func inspectMatrixRefresh() matrixrefreshjournal.Inspection {
	return matrixrefreshjournal.Inspect(support.InspectionPath("matrix_refresh_v1"))
}
func printMatrixRefreshSummary(w io.Writer, inspection matrixrefreshjournal.Inspection) {
	fmt.Fprintf(w, "Matrix refresh journal: state=%s complete=%v valid_records=%d; not exhaustive; killed/dropped attempts may leave no record.\n",
		inspection.ReadState, inspection.Complete, inspection.ValidRecords)
	if inspection.Reason != "" {
		fmt.Fprintf(w, "journal observation reason: %s\n", inspection.Reason)
	}
	for _, latest := range []struct {
		scope  string
		record *matrixrefreshjournal.Record
	}{{"global", inspection.LastGlobal}, {"project", inspection.LastProject}} {
		if latest.record == nil {
			continue
		}
		r := latest.record
		fmt.Fprintf(w, "last observed %s refresh: ended_at=%s caller=%s coverage=%s graph=%s inventory=%s projection=%s reason=%s\n",
			latest.scope, r.EndedAt.UTC().Format(time.RFC3339Nano), r.Caller, r.Coverage, r.GraphResult, r.InventoryPublication, r.ProjectionPublication, r.Reason)
	}
}

// matrixRefreshOriginEnv names who asked for a background refresh. A reader
// that finds the index stale spawns the refresh with it set, so the journal row
// says "reader_planner" instead of "unknown". Anything else stays "unknown".
const matrixRefreshOriginEnv = "COMMANDEM_MATRIX_ORIGIN"

func matrixRefreshOriginFromEnv() string {
	switch origin := os.Getenv(matrixRefreshOriginEnv); origin {
	case matrixOriginPlanner, matrixOriginBridge, matrixOriginSessions:
		return origin
	}
	return "unknown"
}
