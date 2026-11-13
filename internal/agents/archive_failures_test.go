package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/runreview"
)

func archSumEnv(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	restore := runreview.UseBackend(&runreview.Memory{})
	t.Cleanup(restore)
}

func failedRun(id string, ended time.Time) *AgentRun {
	return &AgentRun{RunID: id, Project: "p", Phase: Failed, Err: "secret error body", Task: "secret task text", EndedAt: ended}
}

func mustRows(t *testing.T) ([]ArchivedFailure, Coverage) {
	t.Helper()
	rows, cov, err := ArchivedFailureSummary()
	if err != nil {
		t.Fatal(err)
	}
	return rows, cov
}

func TestArchivedFailureSummaryKeepsStepWithAppend(t *testing.T) {
	archSumEnv(t)
	now := time.Now().UTC()
	if _, cov := mustRows(t); cov.State != CoverageAvailable {
		t.Fatalf("no archive, no summary should be available/empty: %+v", cov)
	}
	priv := failedRun("r2", now.Add(-time.Hour))
	priv.Phase, priv.Privacy, priv.BaseProject = Killed, "incognito", "base"
	remote := failedRun("r3", now)
	remote.Node, remote.Kind = "outpost-a", "run"
	ok := &AgentRun{RunID: "r4", Project: "p", Phase: Done, EndedAt: now}
	if err := archiveRunsLocked([]*AgentRun{failedRun("r1", now.Add(-2*time.Hour)), priv, remote, ok}); err != nil {
		t.Fatal(err)
	}
	rows, cov := mustRows(t)
	if cov.State != CoverageAvailable || len(rows) != 3 {
		t.Fatalf("cov=%+v rows=%d", cov, len(rows))
	}
	if rows[1].RunID != "r2" || rows[1].Privacy != "incognito" || rows[1].Phase != Killed || rows[1].BaseProject != "base" {
		t.Fatalf("private row lost fields: %+v", rows[1])
	}
	if rows[2].Node != "outpost-a" || rows[2].Kind != "run" {
		t.Fatalf("node/kind lost: %+v", rows[2])
	}
	raw, _ := os.ReadFile(archivedFailuresPath())
	if strings.Contains(string(raw), "secret") {
		t.Fatal("summary leaked task or error text")
	}
	if rows[0].FailureKind != runreview.RunFailed || len(rows[0].Signature) != 64 {
		t.Fatalf("grouping key missing: %+v", rows[0])
	}
	if err := archiveRunsLocked([]*AgentRun{failedRun("r5", now)}); err != nil {
		t.Fatal(err)
	}
	if rows, cov = mustRows(t); cov.State != CoverageAvailable || len(rows) != 4 {
		t.Fatalf("append did not keep summary in step: %+v %d", cov, len(rows))
	}
}

func TestArchivedFailureSummaryReadNeverOpensArchive(t *testing.T) {
	archSumEnv(t)
	if err := archiveRunsLocked([]*AgentRun{failedRun("r1", time.Now())}); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() == 0 {
		t.Skip("permission check needs non-root")
	}
	arch := archivedRunsPath()
	if err := os.Chmod(arch, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(arch, 0600)
	// Opposite: a path that DOES read the archive fails on the unreadable file,
	// so this instrument can see an open.
	if _, err := ArchivedReviewRuns(); err == nil {
		t.Fatal("control: scanning an unreadable archive should fail")
	}
	if err := RebuildArchivedFailureSummary(); err == nil {
		t.Fatal("control: rebuild reads the archive and should fail when unreadable")
	}
	rows, cov := mustRows(t)
	if cov.State != CoverageAvailable || len(rows) != 1 {
		t.Fatalf("read path touched the archive or lost rows: %+v %d", cov, len(rows))
	}
}

func TestArchivedFailureSummaryCorruptIsQuarantined(t *testing.T) {
	archSumEnv(t)
	if err := archiveRunsLocked([]*AgentRun{failedRun("r1", time.Now())}); err != nil {
		t.Fatal(err)
	}
	p := archivedFailuresPath()
	if err := os.WriteFile(p, []byte(`{"schema_version":1,"count":`), 0600); err != nil {
		t.Fatal(err)
	}
	rows, cov := mustRows(t)
	if cov.State != CoverageUnavailable || rows != nil {
		t.Fatalf("corrupt must read unavailable: %+v", cov)
	}
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Fatalf("corrupt file not quarantined: %v", err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("corrupt file left in place")
	}
	// A count that disagrees with its rows is corruption too.
	if err := RebuildArchivedFailureSummary(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	m["count"] = 99
	b, _ = json.Marshal(m)
	_ = os.WriteFile(p, b, 0600)
	if _, cov = mustRows(t); cov.State != CoverageUnavailable {
		t.Fatalf("count mismatch: %+v", cov)
	}
}

func TestArchivedFailureSummaryDetectsRewrittenArchive(t *testing.T) {
	archSumEnv(t)
	if err := archiveRunsLocked([]*AgentRun{failedRun("r1", time.Now()), failedRun("r2", time.Now())}); err != nil {
		t.Fatal(err)
	}
	// Truncate: size changes.
	b, _ := os.ReadFile(archivedRunsPath())
	first := string(b[:strings.IndexByte(string(b), '\n')+1])
	if err := os.WriteFile(archivedRunsPath(), []byte(first), 0600); err != nil {
		t.Fatal(err)
	}
	if rows, cov := mustRows(t); cov.State != CoverageUnavailable || rows != nil {
		t.Fatalf("truncated archive must be unavailable: %+v", cov)
	}
	if err := RebuildArchivedFailureSummary(); err != nil {
		t.Fatal(err)
	}
	if rows, cov := mustRows(t); cov.State != CoverageAvailable || len(rows) != 1 {
		t.Fatalf("rebuild should restore: %+v %d", cov, len(rows))
	}
	// Deleted archive.
	os.Remove(archivedRunsPath())
	if _, cov := mustRows(t); cov.State != CoverageUnavailable {
		t.Fatalf("deleted archive: %+v", cov)
	}
}

// An older binary rewrites the archive (atomic rename, same-size content is
// possible) without knowing the summary exists.
func TestArchivedFailureSummaryOlderBinaryAppendReadsUnavailable(t *testing.T) {
	archSumEnv(t)
	if err := archiveRunsLocked([]*AgentRun{failedRun("r1", time.Now())}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(archivedRunsPath())
	// Same-size, same-content rewrite via rename: only inode/mtime differ.
	tmp := archivedRunsPath() + ".old"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(tmp, future, future)
	if err := os.Rename(tmp, archivedRunsPath()); err != nil {
		t.Fatal(err)
	}
	if _, cov := mustRows(t); cov.State != CoverageUnavailable {
		t.Fatalf("same-size rewrite read as valid: %+v", cov)
	}
	// And a plain append (size grows).
	_ = RebuildArchivedFailureSummary()
	f, _ := os.OpenFile(archivedRunsPath(), os.O_APPEND|os.O_WRONLY, 0600)
	line, _ := json.Marshal(failedRun("r9", time.Now()))
	f.Write(append(line, '\n'))
	f.Close()
	if _, cov := mustRows(t); cov.State != CoverageUnavailable {
		t.Fatalf("append by an older binary read as valid: %+v", cov)
	}
}

func TestArchivedFailureSummaryCapSetsTruncatedBefore(t *testing.T) {
	archSumEnv(t)
	base := time.Now().UTC().Add(-100 * time.Hour)
	var lines [][]byte
	n := maxFailureSummaryRows + 25
	for i := 0; i < n; i++ {
		b, _ := json.Marshal(failedRun(fmt.Sprintf("r%05d", i), base.Add(time.Duration(i)*time.Second)))
		lines = append(lines, b)
	}
	if err := os.WriteFile(archivedRunsPath(), archSumJoin(lines), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RebuildArchivedFailureSummary(); err != nil {
		t.Fatal(err)
	}
	rows, cov := mustRows(t)
	if cov.State != CoveragePartial || len(rows) != maxFailureSummaryRows {
		t.Fatalf("cov=%+v rows=%d", cov, len(rows))
	}
	if want := base.Add(25 * time.Second); !cov.Since.Equal(want) || !rows[0].EndedAt.Equal(want) {
		t.Fatalf("since=%v first=%v want %v (newest rows kept)", cov.Since, rows[0].EndedAt, want)
	}
}

func archSumJoin(lines [][]byte) []byte {
	var out []byte
	for _, l := range lines {
		out = append(out, l...)
		out = append(out, '\n')
	}
	return out
}

func TestArchivedFailureSummaryNewerSchemaNotRewritten(t *testing.T) {
	archSumEnv(t)
	p := archivedFailuresPath()
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	future := []byte(`{"schema_version":99,"count":0,"rows":[]}`)
	os.WriteFile(p, future, 0600)
	if err := archiveRunsLocked([]*AgentRun{failedRun("r1", time.Now())}); err != nil {
		t.Fatalf("archive append must still succeed: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != string(future) {
		t.Fatal("older writer rewrote a newer-schema summary")
	}
	if _, cov := mustRows(t); cov.State != CoverageUnavailable {
		t.Fatalf("newer schema should read unavailable: %+v", cov)
	}
}

func TestArchivedFailureSummaryReadTimeFixture(t *testing.T) {
	archSumEnv(t)
	base := time.Now().UTC().Add(-time.Hour)
	var lines [][]byte
	for i := 0; i < 5000; i++ {
		r := failedRun(fmt.Sprintf("r%05d", i), base.Add(time.Duration(i)*time.Second))
		r.Plan = strings.Repeat("x", 800)
		b, _ := json.Marshal(r)
		lines = append(lines, b)
	}
	os.WriteFile(archivedRunsPath(), archSumJoin(lines), 0600)
	if err := RebuildArchivedFailureSummary(); err != nil {
		t.Fatal(err)
	}
	mustRows(t) // warm
	start := time.Now()
	const reps = 20
	for i := 0; i < reps; i++ {
		mustRows(t)
	}
	per := time.Since(start) / reps
	fi, _ := os.Stat(archivedFailuresPath())
	t.Logf("5000-row fixture: summary %d bytes, read %v per call", fi.Size(), per)
	if per > 100*time.Millisecond {
		t.Fatalf("read too slow: %v", per)
	}
}
