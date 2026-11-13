package agents

// The derived summary must not panic or hide a failure when one archived
// header cannot fit its cache bound. Exercise the actual archive/summary path.
import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func archiveSummaryAppendNoPanic(r *AgentRun) (err error, panicked bool) {
	defer func() {
		if recover() != nil {
			panicked = true
		}
	}()
	return archiveRunsLocked([]*AgentRun{r}), false
}

func archiveSummaryRetainedFixture(t *testing.T, r *AgentRun) []byte {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal("owned archived fixture encoding failed")
	}
	// Keep the field above the new summary's limit but the entire real source
	// line within the existing explicit archive-reader line bound (4 MiB) and
	// well below the archive writer's 128 MiB total ceiling. No bounds change.
	if len(raw) > 4<<20 || len(raw)+1 >= archiveCeiling {
		t.Fatal("owned fixture exceeded existing source bounds")
	}
	return append(raw, '\n')
}

func TestArchivedFailureSummaryOversizeHeaderKeepsArchiveAndReadsUnavailable(t *testing.T) {
	archSumEnv(t)
	r := failedRun("oversized-summary-header", time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC))
	r.Node = strings.Repeat("x", maxFailureSummaryBytes+1)
	expectedArchive := archiveSummaryRetainedFixture(t, r)
	if len(expectedArchive) <= maxFailureSummaryBytes {
		t.Fatal("oversize treatment not delivered")
	}

	err, panicked := archiveSummaryAppendNoPanic(r)
	if panicked {
		t.Error("oversized archived header panicked while building disposable summary")
	}
	// The archive append is authoritative and completes BEFORE summary
	// publication. A derived-cache failure must not turn it into a failed
	// archive mutation: existing archiveRunsLocked explicitly logs cache error.
	if err != nil {
		t.Error("derived summary failure escaped the already-completed archive append")
	}
	actualArchive, readErr := os.ReadFile(archivedRunsPath())
	if readErr != nil || !bytes.Equal(actualArchive, expectedArchive) {
		t.Fatal("oversized header lost or altered authoritative archive bytes")
	}

	rows, cov, readErr := ArchivedFailureSummary()
	// A too-large single header cannot be represented safely as available zero
	// or guessed partial coverage. The cache must remain explicitly unavailable
	// (an unexpected I/O error also cannot authorize a healthy/empty view).
	if readErr == nil && cov.State != CoverageUnavailable {
		t.Errorf("unrepresentable summary must be unavailable, got state=%s rows=%d", cov.State, len(rows))
	}
	if len(rows) != 0 {
		t.Error("unrepresentable summary returned trusted rows")
	}
}

func TestArchivedFailureSummaryNormalHeaderKeepsArchiveAndReadsAvailable(t *testing.T) {
	archSumEnv(t)
	r := failedRun("normal-summary-header", time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC))
	r.Node = "outpost-fixture"
	expectedArchive := archiveSummaryRetainedFixture(t, r)
	err, panicked := archiveSummaryAppendNoPanic(r)
	if err != nil || panicked {
		t.Fatal("normal summary healthy opposite did not append naturally")
	}
	actualArchive, readErr := os.ReadFile(archivedRunsPath())
	if readErr != nil || !bytes.Equal(actualArchive, expectedArchive) {
		t.Fatal("healthy summary altered authoritative archive bytes")
	}
	rows, cov := mustRows(t)
	if cov.State != CoverageAvailable || cov.Count != 1 || len(rows) != 1 || rows[0].RunID != r.RunID || rows[0].Node != r.Node {
		t.Fatalf("healthy summary unavailable or lost exact member: state=%s rows=%d count=%d", cov.State, len(rows), cov.Count)
	}
}
