package agents

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/runreview"
	"github.com/CommandemAI/commandem/internal/support"
)

func auditRetentionHome(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	restore := runreview.UseBackend(runreview.Unseen{})
	t.Cleanup(restore)
}

// The owner asked for pending rows to survive, not for every pending record to
// remain in agents.json. This uses the real all-unseen production adapter.
func TestReviewAuditProductionBackendHardCapsLiveRuns(t *testing.T) {
	auditRetentionHome(t)
	st, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-30 * 24 * time.Hour)
	for i := 0; i < maxTerminalRuns+7; i++ {
		phase := Failed
		if i%2 == 1 {
			phase = Killed
		}
		if err = st.PutRun(&AgentRun{RunID: fmt.Sprintf("pending-%03d", i), Project: "Harbor Desk", Task: "synthetic", Phase: phase, EndedAt: base.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	if err = st.PutRun(&AgentRun{RunID: "active", Project: "Harbor Desk", Phase: Queued, EnqueuedAt: base}); err != nil {
		t.Fatal(err)
	}
	live := st.ListRuns()
	terminal := 0
	for _, r := range live {
		if isTerminalPhase(r.Phase) {
			terminal++
		}
	}
	if terminal != maxTerminalRuns {
		t.Errorf("all-unseen production backend retains %d terminal live rows; want hard ceiling %d", terminal, maxTerminalRuns)
	}
	if st.GetRun("active") == nil {
		t.Error("live work was evicted")
	}
	archived, err := ArchivedReviewRuns()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, r := range archived {
		ids[r.RunID] = true
	}
	for i := 0; i < 7; i++ {
		if !ids[fmt.Sprintf("pending-%03d", i)] {
			t.Errorf("pending-%03d vanished instead of becoming archived review data", i)
		}
	}
}

func TestReviewAuditAgePruneArchivesUnseenFailures(t *testing.T) {
	auditRetentionHome(t)
	st, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-30 * 24 * time.Hour)
	for _, r := range []*AgentRun{{RunID: "old-failed", Project: "Harbor Desk", Phase: Failed, EndedAt: old}, {RunID: "old-stopped", Project: "Harbor Desk", Phase: Killed, EndedAt: old}, {RunID: "recent-failed", Project: "Harbor Desk", Phase: Failed, EndedAt: time.Now()}} {
		if err = st.PutRun(r); err != nil {
			t.Fatal(err)
		}
	}
	n, err := st.PruneTerminalRunsOlderThan(time.Now().Add(-7 * 24 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || st.GetRun("old-failed") != nil || st.GetRun("old-stopped") != nil || st.GetRun("recent-failed") == nil {
		t.Errorf("age prune must move exactly two old terminal records to archive, n=%d", n)
	}
	rows, err := ArchivedReviewRuns()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Errorf("unseen archived review rows = %d, want 2", len(rows))
	}
}

func TestReviewAuditCorruptArchiveRecoversWithoutHalfPrune(t *testing.T) {
	auditRetentionHome(t)
	path := support.Path("runs_archive.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	good, _ := json.Marshal(AgentRun{RunID: "existing-failure", Project: "Harbor Desk", Phase: Failed, EndedAt: time.Now()})
	before := append(append(good, '\n'), []byte("{broken\n")...)
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	st, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = st.PutRun(&AgentRun{RunID: "new-terminal", Project: "Harbor Desk", Phase: Done, EndedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	n, err := st.PruneTerminalRuns()
	if err != nil {
		t.Fatalf("one corrupt archive row permanently poisons prune: %v", err)
	}
	if n != 1 || st.GetRun("new-terminal") != nil {
		t.Errorf("successful recovery did not finish prune, n=%d", n)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(after, []byte("{broken")) || !bytes.Contains(after, []byte("existing-failure")) || !bytes.Contains(after, []byte("new-terminal")) {
		t.Errorf("recovered archive lost valid history or kept bad bytes: %s", after)
	}
	names, err := filepath.Glob(path + ".*.corrupt")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 {
		t.Fatalf("expected one private corrupt fragment, got %v", names)
	}
	damaged, err := os.ReadFile(names[0])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(damaged, []byte("{broken")) {
		t.Error("damaged bytes were discarded rather than quarantined")
	}
	info, err := os.Stat(names[0])
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("corrupt history mode = %o, want 0600", info.Mode().Perm())
	}
	// A second prune must not produce another quarantine or retain a poison state.
	if _, err = st.PruneTerminalRuns(); err != nil {
		t.Fatalf("post-recovery prune still fails: %v", err)
	}
	names, _ = filepath.Glob(path + ".*.corrupt")
	if len(names) != 1 {
		t.Errorf("quarantine was repeated: %v", names)
	}
}

func TestReviewAuditSchemaRemainsCompatibleWithRunningV2Writer(t *testing.T) {
	auditRetentionHome(t)
	st, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = st.PutRun(&AgentRun{RunID: "detached", Project: "Harbor Desk", Phase: Executing, EnqueuedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(StorePath())
	if err != nil {
		t.Fatal(err)
	}
	var f storeFile
	if err = json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if f.SchemaVersion != 2 {
		t.Fatalf("shape-neutral retention change emits schema %d and fences out an existing v2 runner", f.SchemaVersion)
	}
	r := st.GetRun("detached")
	r.Phase = Done
	r.EndedAt = time.Now()
	if err = st.PutRun(r); err != nil {
		t.Fatalf("existing runner cannot write terminal result: %v", err)
	}
}

func TestReviewAuditArchiveReaderReturnsCurrentSourceBytes(t *testing.T) {
	auditRetentionHome(t)
	path := support.Path("runs_archive.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(AgentRun{RunID: "cached-a", Project: "Harbor Desk", Phase: Failed, EndedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)})
	a = append(a, '\n')
	if err := os.WriteFile(path, a, 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := ArchivedReviewRuns()
	if err != nil || len(rows) != 1 || rows[0].RunID != "cached-a" {
		t.Fatalf("first archive read: %+v %v", rows, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	b := bytes.Replace(a, []byte("cached-a"), []byte("cached-b"), 1)
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	// A direct reader must return current source bytes even when an in-place
	// change deliberately preserves inode, mtime and size. Pollers do not call
	// this reader until a later transport stage explicitly adopts archive rows.
	rows, err = ArchivedReviewRuns()
	if err != nil || len(rows) != 1 || rows[0].RunID != "cached-b" {
		t.Fatalf("direct archive reader returned stale bytes after same-key edit: %+v %v", rows, err)
	}
	newer := info.ModTime().Add(time.Second)
	if err = os.Chtimes(path, newer, newer); err != nil {
		t.Fatal(err)
	}
	rows, err = ArchivedReviewRuns()
	if err != nil || len(rows) != 1 || rows[0].RunID != "cached-b" {
		t.Fatalf("direct reader lost current row after mtime change: %+v %v", rows, err)
	}
	replacement := path + ".replacement"
	c := bytes.Replace(a, []byte("cached-a"), []byte("cached-c"), 1)
	if err = os.WriteFile(replacement, c, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(replacement, newer, newer); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	rows, err = ArchivedReviewRuns()
	if err != nil || len(rows) != 1 || rows[0].RunID != "cached-c" {
		t.Fatalf("direct reader reused stale data after atomic replacement: %+v %v", rows, err)
	}
}

func TestReviewAuditCapArchiveFailurePreservesOriginalLiveStore(t *testing.T) {
	auditRetentionHome(t)
	st, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxTerminalRuns; i++ {
		if err = st.PutRun(&AgentRun{RunID: fmt.Sprintf("prior-%03d", i), Project: "Harbor Desk", Phase: Failed, EndedAt: time.Now().Add(time.Duration(i-maxTerminalRuns) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(StorePath())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_TEST_FAIL_ATOMIC_WRITE", "runs_archive.jsonl")
	err = st.PutRun(&AgentRun{RunID: "refused-overflow", Project: "Harbor Desk", Phase: Failed, EndedAt: time.Now()})
	if err == nil {
		t.Error("archive failure was hidden and overflow mutation was committed")
	}
	after, err := os.ReadFile(StorePath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("archive failure changed original bounded disk state")
	}
	if got := st.GetRun("refused-overflow"); got != nil {
		t.Error("refused overflow still appears in caller's live store")
	}
}

func TestReviewAuditQuarantineFailureKeepsLiveAndOriginalArchive(t *testing.T) {
	auditRetentionHome(t)
	path := support.Path("runs_archive.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	bad := []byte("{broken\n")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	// The quarantine name is deterministic for the damaged fragment so retries
	// cannot create an unlimited pile of identical private copies.
	sum := sha256.Sum256(bad)
	blocked := path + "." + hex.EncodeToString(sum[:8]) + ".corrupt"
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	st, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = st.PutRun(&AgentRun{RunID: "keep-if-no-quarantine", Project: "Harbor Desk", Phase: Done, EndedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(StorePath())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.PruneTerminalRuns(); err == nil {
		t.Error("unpreserved corrupt history was overwritten")
	}
	archiveAfter, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	liveAfter, err := os.ReadFile(StorePath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bad, archiveAfter) || !bytes.Equal(before, liveAfter) || st.GetRun("keep-if-no-quarantine") == nil {
		t.Error("failed quarantine caused a half-prune")
	}
}
