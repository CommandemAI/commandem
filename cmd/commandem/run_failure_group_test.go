package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/runreview"
	"github.com/CommandemAI/commandem/internal/support"
)

func failureGroupRows(t *testing.T) []map[string]any {
	t.Helper()
	rows, err := inboxRunsErr(time.Now().Add(-48 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rows)
	var v []map[string]any
	if err = json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func TestRunFailureGroupManifestCauseAndOpposedProjects(t *testing.T) {
	groundworkHome(t)
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 7; i++ {
		r := &agents.AgentRun{RunID: fmt.Sprintf("syntax-%d", i), Project: "broken-workbench", Task: fmt.Sprintf("task %d", i), Phase: agents.Failed, Err: `load commandem.toml: toml: line 43 (last key "mission"): expected value but found ']'`, EndedAt: time.Now().Add(-time.Minute + time.Duration(i)*time.Second)}
		if err = st.PutRun(r); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []*agents.AgentRun{{RunID: "other-line", Project: "broken-workbench", Phase: agents.Failed, Err: `load commandem.toml: toml: line 44: expected value`, EndedAt: time.Now()}, {RunID: "other-project", Project: "other-workbench", Phase: agents.Failed, Err: `load commandem.toml: toml: line 43: expected value`, EndedAt: time.Now()}} {
		if err = st.PutRun(r); err != nil {
			t.Fatal(err)
		}
	}
	rows := failureGroupRows(t)
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want one repeated group plus two distinct causes/projects", len(rows))
	}
	found := false
	for _, r := range rows {
		if r["count"] == float64(7) {
			found = true
			f, ok := r["failure"].(map[string]any)
			if !ok || f["file"] != "commandem.toml" || f["line"] != float64(43) || f["action"] != "open-file" {
				t.Errorf("missing cause/action: %v", r)
			}
			if !strings.Contains(r["detail"].(string), "syntax error") {
				t.Errorf("opaque wording: %v", r)
			}
			if len(r["run_ids"].([]any)) != 7 {
				t.Errorf("group lost member ids: %v", r)
			}
		}
	}
	if !found {
		t.Fatal("seven failures were not grouped")
	}
}

func TestRunFailureGroupArchiveCapCannotEvictUnseen(t *testing.T) {
	groundworkHome(t)
	var b strings.Builder
	for i := 0; i < 5000; i++ {
		data, _ := json.Marshal(agents.AgentRun{RunID: fmt.Sprintf("unseen-%04d", i), Project: "fixture", Task: "Synthetic", Phase: agents.Failed, EndedAt: time.Now().Add(-30 * 24 * time.Hour)})
		b.Write(data)
		b.WriteByte('\n')
	}
	if err := os.MkdirAll(filepath.Dir(support.Path("runs_archive.jsonl")), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(support.Path("runs_archive.jsonl"), []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = st.PutRun(&agents.AgentRun{RunID: "done", Project: "fixture", Phase: agents.Done, EndedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err = st.PruneTerminalRuns(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(support.Path("runs_archive.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(`"run_id":"unseen-0000"`)) {
		t.Error("archive cap silently removed the oldest unseen failure")
	}
}

func TestRunFailureGroupOldBacklogQuietAndEpisodesTrackFreshFailures(t *testing.T) {
	groundworkHome(t)
	st, _ := agents.LoadStore()
	base := time.Now().Add(-30 * 24 * time.Hour)
	memory := &runreview.Memory{}
	memory.SetBirth(base.Add(-time.Hour))
	restore := runreview.UseBackend(memory)
	defer restore()
	add := func(id string, at time.Time) {
		t.Helper()
		if err := st.PutRun(&agents.AgentRun{RunID: id, Project: "P", Task: id, Phase: agents.Failed, Kind: "runner", Err: `commandem.toml: toml: line 43: expected value`, EndedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	add("old-1", base)
	add("old-2", base.Add(time.Second))
	before := failureGroupRows(t)
	if len(before) != 1 || before[0]["notify"] != false {
		t.Fatalf("old backlog caused alerts: %v", before)
	}
	episode := before[0]["episode"]
	add("fresh-1", time.Now().Add(-time.Minute))
	after := failureGroupRows(t)
	if len(after) != 1 || after[0]["episode"] == episode || after[0]["group_id"] != before[0]["group_id"] {
		t.Fatalf("fresh failure must have a new episode in the same group: %v", after)
	}
	repeated := failureGroupRows(t)
	if repeated[0]["episode"] != after[0]["episode"] {
		t.Fatal("unchanged poll churned episode")
	}
	add("fresh-2", time.Now())
	latest := failureGroupRows(t)
	if latest[0]["episode"] == after[0]["episode"] || latest[0]["group_id"] != before[0]["group_id"] {
		t.Fatal("second fresh failure did not change episode while keeping the group")
	}
}
func TestRunFailureGroupLiveCapAndArchiveReaderPreservePendingRecords(t *testing.T) {
	groundworkHome(t)
	memory := &runreview.Memory{}
	memory.SetBirth(time.Now().Add(-31 * 24 * time.Hour))
	restore := runreview.UseBackend(memory)
	defer restore()
	st, _ := agents.LoadStore()
	for i := 0; i < 205; i++ {
		if err := st.PutRun(&agents.AgentRun{RunID: fmt.Sprintf("pending-%03d", i), Project: "P", Phase: agents.Failed, EndedAt: time.Now().Add(-30 * 24 * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	st, _ = agents.LoadStore()
	if len(st.ListRuns()) != 200 {
		t.Fatalf("live terminal records=%d want hard ceiling200", len(st.ListRuns()))
	}
	archived, err := agents.RecentArchivedRuns(0)
	if err != nil || len(archived) != 5 {
		t.Fatalf("cap did not preserve five archived failures: n=%d err=%v", len(archived), err)
	}
	memory.Record("pending-000", runreview.Acknowledgment{Kind: "seen", Actor: "owner", Source: "test", At: time.Now()})
	n, err := st.PruneTerminalRunsOlderThan(time.Now().Add(-7 * 24 * time.Hour))
	if err != nil || n != 200 {
		t.Fatalf("age prune must archive all old live terminals: n=%d err=%v", n, err)
	}
	st, _ = agents.LoadStore()
	if len(st.ListRuns()) != 0 {
		t.Fatalf("age prune retained %d old live terminals", len(st.ListRuns()))
	}
	// Retention and explicit archive recovery do not imply archive exposure in
	// the Inbox poll. The journal adapter will own that future integration.
	rows, err := agents.ArchivedReviewRuns()
	if err != nil {
		t.Fatal(err)
	}
	members := map[string]bool{}
	for _, r := range rows {
		members[r.RunID] = true
	}
	if len(members) != 205 || !members["pending-000"] || !members["pending-001"] || !members["pending-204"] {
		t.Fatalf("explicit archive reader lost retained records: count=%d members=%v", len(members), members)
	}
	reviews, err := memory.Read()
	if err != nil || !reviews.Reviewed("pending-000") || reviews.Reviewed("pending-001") {
		t.Fatalf("future acknowledgment projection lost its boundary: %+v %v", reviews, err)
	}
	poll, err := inboxRunsErr(time.Now().Add(-48 * time.Hour))
	if err != nil || len(poll) != 0 {
		t.Fatalf("pre-journal Inbox must not read archive after live prune: %+v %v", poll, err)
	}
}
func TestRunFailureGroupUnreadableArchiveCannotHalfPrune(t *testing.T) {
	groundworkHome(t)
	path := support.Path("runs_archive.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	before := []byte("{broken\n")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	st, _ := agents.LoadStore()
	if err := st.PutRun(&agents.AgentRun{RunID: "keep-on-error", Phase: agents.Done, EndedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	n, err := st.PruneTerminalRuns()
	if err != nil || n != 1 {
		t.Fatalf("recoverable fragment blocked prune: n=%d err=%v", n, err)
	}
	st, _ = agents.LoadStore()
	if st.GetRun("keep-on-error") != nil {
		t.Fatal("successfully archived record stayed live")
	}
	archived, err := agents.RecentArchivedRuns(0)
	if err != nil || len(archived) != 1 || archived[0].RunID != "keep-on-error" {
		t.Fatalf("successful quarantine lost valid history: %+v %v", archived, err)
	}
	quarantines, err := filepath.Glob(path + ".*.corrupt")
	if err != nil || len(quarantines) != 1 {
		t.Fatalf("quarantine files=%v err=%v", quarantines, err)
	}
	bad, err := os.ReadFile(quarantines[0])
	if err != nil || !bytes.Equal(bad, before) {
		t.Fatalf("original bad bytes not preserved: %q %v", bad, err)
	}
	info, err := os.Stat(quarantines[0])
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("quarantine must stay private: %v %v", info, err)
	}
	if n, err = st.PruneTerminalRuns(); err != nil || n != 0 {
		t.Fatalf("repeat prune should be a healthy no-op: %d %v", n, err)
	}
	if err = st.PutRun(&agents.AgentRun{RunID: "later-valid", Phase: agents.Done, EndedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if n, err = st.PruneTerminalRuns(); err != nil || n != 1 {
		t.Fatalf("archive did not recover for later writes: %d %v", n, err)
	}
}

func TestRunFailureGroupExplicitArchiveReaderKeepsReadableFailures(t *testing.T) {
	groundworkHome(t)
	path := support.Path("runs_archive.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	row, _ := json.Marshal(agents.AgentRun{RunID: "archive-readable", Project: "P", Phase: agents.Failed, EndedAt: time.Now().Add(-30 * 24 * time.Hour)})
	if err := os.WriteFile(path, append(append(row, '\n'), []byte("{broken\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := agents.ArchivedReviewRuns()
	if err == nil {
		t.Fatal("incomplete archive was reported healthy")
	}
	if len(rows) != 1 || rows[0].RunID != "archive-readable" {
		t.Fatalf("explicit archive reader lost readable failure: %+v", rows)
	}
	poll, err := inboxRunsErr(time.Now().Add(-48 * time.Hour))
	if err != nil || len(poll) != 0 {
		t.Fatalf("unreadable archive must not affect pre-journal live-only Inbox: %+v %v", poll, err)
	}
}

func TestRunFailureGroupKeepsUnrelatedGenericErrorsAndOriginsSeparate(t *testing.T) {
	a := &agents.AgentRun{RunID: "a", Project: "P", Task: "one", Err: "exit status 1"}
	b := *a
	b.RunID = "b"
	b.Task = "two"
	fa, sa := reportedRunFailure(a)
	fb, sb := reportedRunFailure(&b)
	rows := collapseRunFailures([]inboxItem{{Kind: "run", Project: "P", Ref: "a", Failure: fa, FailureSignature: sa}, {Kind: "run", Project: "P", Ref: "b", Failure: fb, FailureSignature: sb}, {Kind: "run", Project: "P", Node: "outpost", Ref: "c", Failure: fa, FailureSignature: sa}, {Kind: "run", Project: "P", SwarmID: "squadron", Ref: "d", Failure: fa, FailureSignature: sa}})
	if len(rows) != 4 {
		t.Fatalf("distinct task/origin/squadron merged: %+v", rows)
	}
	if strings.Contains(fa.Message, "exit status") {
		t.Fatal("raw error substituted for safe cause")
	}
}
