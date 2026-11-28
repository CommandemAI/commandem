package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/transitionplan"
)

func plannerSnapshotFor(t *testing.T) (state, reason string, ageSeconds int64) {
	t.Helper()
	snap, err := transitionSnapshot(transitionplan.Request{SchemaVersion: transitionplan.SchemaVersion}, false)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(snap)
	var wire map[string]any
	_ = json.Unmarshal(b, &wire)
	age, _ := wire["matrix_age_seconds"].(float64)
	return snap.MatrixState, snap.MatrixReason, int64(age)
}

func rewriteMatrixIndexForTest(t *testing.T, edit func(*MatrixIndex)) {
	t.Helper()
	idx := loadMatrixIndex(matrixIndexPath())
	if !idx.present {
		t.Fatal("fixture index missing")
	}
	edit(&idx)
	if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
		t.Fatal(err)
	}
}

// U1: index_missing must mean the file is absent. Every other unusable or
// degraded condition names its own reason and carries the index age.
func TestPlannerReportsRealUnavailableReason(t *testing.T) {
	t.Run("absent file", func(t *testing.T) {
		transitionFixture(t)
		if err := os.Remove(matrixIndexPath()); err != nil {
			t.Fatal(err)
		}
		if state, reason, _ := plannerSnapshotFor(t); state != "unavailable" || reason != "index_missing" {
			t.Fatalf("absent: %s/%s", state, reason)
		}
	})
	t.Run("present under a different registry hash", func(t *testing.T) {
		transitionFixture(t)
		rewriteMatrixIndexForTest(t, func(idx *MatrixIndex) {
			idx.Registry = "different-registry-hash"
			idx.UpdatedAt = time.Now().UTC().Add(-90 * time.Second)
		})
		state, reason, age := plannerSnapshotFor(t)
		if state != "unavailable" || reason != "registry_changed" {
			t.Fatalf("registry change reported %s/%s", state, reason)
		}
		if age < 85 || age > 600 {
			t.Fatalf("age not reported: %d", age)
		}
	})
	t.Run("schema mismatch and unreadable", func(t *testing.T) {
		transitionFixture(t)
		if err := os.WriteFile(matrixIndexPath(), []byte(`{"schema":1,"entries":{}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, reason, _ := plannerSnapshotFor(t); reason != "schema_mismatch" {
			t.Fatalf("schema: %s", reason)
		}
		if err := os.WriteFile(matrixIndexPath(), []byte(`not json`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, reason, _ := plannerSnapshotFor(t); reason != "schema_mismatch" {
			t.Fatalf("unreadable: %s", reason)
		}
	})
	t.Run("usable index without projection, then old", func(t *testing.T) {
		transitionFixture(t)
		if state, reason, _ := plannerSnapshotFor(t); state != "cached" || reason != "projection_missing" {
			t.Fatalf("no projection: %s/%s", state, reason)
		}
		rewriteMatrixIndexForTest(t, func(idx *MatrixIndex) { idx.UpdatedAt = time.Now().UTC().Add(-48 * time.Hour) })
		if state, reason, age := plannerSnapshotFor(t); state != "cached" || reason != "stale" || age < 47*3600 {
			t.Fatalf("old index: %s/%s age=%d", state, reason, age)
		}
	})
}
