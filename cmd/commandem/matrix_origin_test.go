package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/matrixrefreshjournal"
)

// U5: the refresh journal's origin says who asked; it was always "unknown".
func TestRefreshJournalRecordsReaderOrigin(t *testing.T) {
	t.Setenv("COMMANDEM_MATRIX_ORIGIN", "reader_planner")
	attempt := beginMatrixRefresh("global", "graph_all")
	if attempt.record.Origin != "reader_planner" {
		t.Fatalf("origin = %q", attempt.record.Origin)
	}
	attempt.record.GraphResult, attempt.record.EndedAt = "returned", attempt.record.StartedAt
	root := filepath.Join(t.TempDir(), "journal")
	if err := (matrixrefreshjournal.Store{Root: root}).Append(context.Background(), attempt.record); err != nil {
		t.Fatalf("journal refused the reader origin: %v", err)
	}
	if got := matrixrefreshjournal.Inspect(root); got.ValidRecords != 1 || got.LastGlobal == nil || got.LastGlobal.Origin != "reader_planner" {
		t.Fatalf("journal row: %+v", got)
	}
	t.Setenv("COMMANDEM_MATRIX_ORIGIN", "not-a-known-origin")
	if got := beginMatrixRefresh("global", "graph_all").record.Origin; got != "unknown" {
		t.Fatalf("unknown origin words must not pass: %q", got)
	}
}
