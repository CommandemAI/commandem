package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/transitionplan"
)

// stubMatrixSpawn replaces the detached refresh and records each origin.
func stubMatrixSpawn(t *testing.T) *[]string {
	t.Helper()
	var calls []string
	old := matrixSpawnRefresh
	matrixSpawnRefresh = func(origin string) bool { calls = append(calls, origin); return true }
	t.Cleanup(func() { matrixSpawnRefresh = old })
	return &calls
}

// realSourceIndex points the fixture index at a real transcript whose stat
// matches the index, so the stat pass sees it as fresh until it is touched.
func realSourceIndex(t *testing.T) string {
	t.Helper()
	transitionFixture(t)
	src := filepath.Join(t.TempDir(), "s1.jsonl")
	if err := os.WriteFile(src, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(src)
	rewriteMatrixIndexForTest(t, func(idx *MatrixIndex) {
		for k, e := range idx.Entries {
			e.Path, e.Size, e.ModNS = src, info.Size(), info.ModTime().UnixNano()
			idx.Entries[k] = e
		}
		idx.UpdatedAt = time.Now().UTC()
		idx.Projection = &matrixGraphProjection{EvidenceRevision: matrixProjectionEvidenceRevision, IndexUpdatedAt: idx.UpdatedAt}
	})
	return src
}

func TestPlannerStartsRefreshOnlyWhenSourcesChanged(t *testing.T) {
	src := realSourceIndex(t)
	calls := stubMatrixSpawn(t)
	req := transitionplan.Request{SchemaVersion: transitionplan.SchemaVersion}

	snap, err := transitionSnapshot(req, false)
	if err != nil || len(*calls) != 0 || snap.MatrixReason == matrixReasonStale {
		t.Fatalf("fresh index must not refresh: err=%v calls=%v reason=%s", err, *calls, snap.MatrixReason)
	}

	if err := os.WriteFile(src, []byte("{}\n{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	snap, err = transitionSnapshot(req, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || (*calls)[0] != matrixOriginPlanner {
		t.Fatalf("stale planner call started %v", *calls)
	}
	if snap.MatrixState != "cached" || snap.MatrixReason != matrixReasonStale || len(snap.Sessions) != 1 {
		t.Fatalf("stale index must still be served, labeled: %s/%s sessions=%d", snap.MatrixState, snap.MatrixReason, len(snap.Sessions))
	}
	// A second reader inside the debounce window does not start another.
	if _, err := transitionSnapshot(req, false); err != nil || len(*calls) != 1 {
		t.Fatalf("debounce failed: %v calls=%v", err, *calls)
	}
}

func TestSessionsCachedReaderLabelsStaleAndRefreshes(t *testing.T) {
	src := realSourceIndex(t)
	calls := stubMatrixSpawn(t)
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	g, _, _, err := loadCombinedSessionGraphObserved(true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if g.Stats.IndexState != "cached" || g.Stats.IndexAgeSeconds < 0 || g.Stats.IndexReason != matrixReasonStale || len(*calls) != 1 || (*calls)[0] != matrixOriginSessions {
		t.Fatalf("stats=%+v calls=%v", g.Stats, *calls)
	}
}

func TestStatPassStopsAtBudget(t *testing.T) {
	realSourceIndex(t)
	idx := loadMatrixIndex(matrixIndexPath())
	got := matrixStatPass(idx, nil, time.Now().Add(-time.Second))
	if got.Fresh || got.Why != "budget_exceeded" {
		t.Fatalf("exhausted budget must not claim fresh: %+v", got)
	}
}
