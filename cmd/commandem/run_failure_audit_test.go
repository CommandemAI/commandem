package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/runreview"
	"github.com/CommandemAI/commandem/internal/support"
)

// Before the minimal journal has a birth record, no existing failure becomes
// newly sticky just because this binary starts. Exercise the production backend,
// not a pre-acknowledged Memory fixture.
func TestRunFailureAuditProductionCutoverKeepsOldLiveAndArchiveBacklogHidden(t *testing.T) {
	groundworkHome(t)
	restore := runreview.UseBackend(runreview.Unseen{})
	defer restore()
	now := time.Now()
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*agents.AgentRun{
		{RunID: "legacy-live", Project: "Harbor Desk", Task: "old live task", Phase: agents.Failed, Err: "legacy error", EndedAt: now.Add(-72 * time.Hour)},
		{RunID: "current-live", Project: "Harbor Desk", Task: "fresh task", Phase: agents.Failed, Err: "new error", EndedAt: now.Add(-time.Hour)},
	} {
		if err = st.PutRun(r); err != nil {
			t.Fatal(err)
		}
	}
	archived, _ := json.Marshal(agents.AgentRun{RunID: "legacy-archive", Project: "Harbor Desk", Task: "old archived task", Phase: agents.Failed, Err: "another legacy error", EndedAt: now.Add(-96 * time.Hour)})
	path := support.Path("runs_archive.jsonl")
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, append(archived, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := inboxRunsErr(now.Add(-48 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Ref != "current-live" {
		t.Fatalf("no journal birth must preserve the legacy window, not revive the backlog: %+v", rows)
	}
}

func TestRunFailureAuditNewMemberNotifiesWithoutChangingGroupIdentity(t *testing.T) {
	now := time.Now()
	f, sig := reportedRunFailure(&agents.AgentRun{Err: "commandem.toml: toml: line 43: expected value"})
	first := inboxItem{Kind: "run", Project: "Harbor Desk", Ref: "failed-one", Created: now.Add(-time.Hour), Notify: true, Failure: f, FailureSignature: sig}
	before := collapseRunFailures([]inboxItem{first})[0]
	repeated := collapseRunFailures([]inboxItem{first})[0]
	if before.Episode != repeated.Episode {
		t.Fatal("unchanged poll churned notification identity")
	}
	second := first
	second.Ref = "failed-two"
	second.Created = now
	after := collapseRunFailures([]inboxItem{first, second})[0]
	if after.GroupID != before.GroupID {
		t.Fatal("new member changed the group's row identity")
	}
	if after.Episode == before.Episode {
		t.Error("new failure reused the consumed notification episode")
	}
	if !after.Notify {
		t.Error("fresh owner-dispatched failure stopped being notification-worthy")
	}
	again := collapseRunFailures([]inboxItem{first, second})[0]
	if again.Episode != after.Episode {
		t.Error("same group membership changed episode on a repeated poll")
	}
	backfill := first
	backfill.Ref = "older-archive-member"
	backfill.Created = now.Add(-72 * time.Hour)
	backfill.Notify = false
	withBackfill := collapseRunFailures([]inboxItem{backfill, first, second})[0]
	if withBackfill.Episode != after.Episode {
		t.Error("old archive backfill re-notified the already observed newest failure")
	}
	afterRemoval := collapseRunFailures([]inboxItem{second})[0]
	if afterRemoval.Episode != after.Episode {
		t.Error("older member removal re-notified the newest failure")
	}
	first.Notify = false
	second.Notify = false
	old := collapseRunFailures([]inboxItem{first, second})[0]
	if old.Notify {
		t.Error("historical backlog created a notification")
	}
}

// The pre-journal inventory remains raw, but its stale failure must not revive
// a waiting Bridge row merely because its phase is still failed.
func TestRunFailureAuditNoBirthObserveKeepsLegacyAging(t *testing.T) {
	groundworkHome(t)
	restore := runreview.UseBackend(runreview.Unseen{})
	defer restore()
	now := time.Now().UTC()
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*agents.AgentRun{
		{RunID: "legacy-observe", Project: "Harbor Desk", Task: "old failure", Phase: agents.Failed, EndedAt: now.Add(-39 * 24 * time.Hour)},
		{RunID: "fresh-observe", Project: "Harbor Desk", Task: "new failure", Phase: agents.Failed, EndedAt: now.Add(-time.Hour)},
	} {
		if err = st.PutRun(r); err != nil {
			t.Fatal(err)
		}
	}
	snap := gatherObserve(context.Background(), now, observeOnly("runs", collectRunSignals))
	rows := map[string]observeSignal{}
	for _, r := range snap.Signals {
		rows[r.ID] = r
	}
	old := rows["run:legacy-observe"]
	if old.ReviewPending != nil || !old.Stale || old.NeedsAction || old.Tier != bridgeQuiet {
		t.Errorf("pre-journal stale failure revived as waiting: %+v", old)
	}
	fresh := rows["run:fresh-observe"]
	if fresh.ReviewPending != nil || fresh.Stale || !fresh.NeedsAction || fresh.Severity != "critical" || fresh.Tier != bridgeWaiting {
		t.Errorf("healthy recent-failure opposite changed: %+v", fresh)
	}
}

// C1 moves pending terminal records out of the hot live store. That movement
// must not manufacture another cause/group because projection metadata vanished
// or its task/error text was truncated before the signature was computed.
func TestRunFailureAuditArchiveCauseStable(t *testing.T) {
	cases := []struct {
		name string
		run  agents.AgentRun
	}{
		{"long-generic", agents.AgentRun{Task: strings.Repeat("synthetic task context ", 20) + "tail-one", Err: strings.Repeat("synthetic reported failure ", 20) + "tail-one", Agent: "codex", Account: "fixture-profile", VerifyCmd: "synthetic-local-check"}},
		{"quota", agents.AgentRun{Task: "synthetic quota task", Err: "provider limited", Agent: "gemini", Account: "fixture-profile", Reason: "quota_exhausted", QuotaWindow: "five_hour"}},
		{"check", agents.AgentRun{Task: strings.Repeat("synthetic check task ", 20), Err: strings.Repeat("synthetic check failure ", 20) + "check-tail", Agent: "claude", Account: "fixture-profile", Reason: "verify-failed", VerifyCmd: "synthetic-local-check"}},
		{"agent-missing", agents.AgentRun{Task: "synthetic agent lookup", Err: "executable file not found", Agent: "claude", Account: "fixture-profile"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			groundworkHome(t)
			r := tc.run
			r.RunID = "cause-" + tc.name
			r.Project = "Harbor Desk"
			r.Phase = agents.Failed
			r.EndedAt = time.Now().Add(-time.Hour)
			before, signature := reportedRunFailure(&r)
			st, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			if err = st.PutRun(&r); err != nil {
				t.Fatal(err)
			}
			n, err := st.PruneTerminalRuns()
			if err != nil || n != 1 {
				t.Fatalf("archive admission did not occur: n=%d err=%v", n, err)
			}
			rows, err := agents.ArchivedReviewRuns()
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].RunID != r.RunID {
				t.Fatalf("archive receiver missing: %+v", rows)
			}
			after, archivedSignature := reportedRunFailure(rows[0])
			if !reflect.DeepEqual(before, after) || signature != archivedSignature {
				t.Errorf("live->archive changed cause/group identity: before=%+v signature=%s after=%+v signature=%s", before, signature, after, archivedSignature)
			}
		})
	}
}

// Seed bytes directly so the Inbox poll's coverage cannot be credited to the
// fixture invoking an archive reader. The opposed method below exercises that
// reader separately and proves the archive is valid, fresh, and readable.
func seedInboxLiveOnlyAudit(t *testing.T) time.Time {
	t.Helper()
	groundworkHome(t)
	restore := runreview.UseBackend(runreview.Unseen{})
	t.Cleanup(restore)
	now := time.Now().UTC()
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = st.PutRun(&agents.AgentRun{RunID: "live-poll-control", Project: "Harbor Desk", Task: "live synthetic failure", Phase: agents.Failed, Err: "live failure", EndedAt: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(agents.AgentRun{RunID: "archive-poll-opposite", Project: "Harbor API", Task: "archived synthetic failure", Phase: agents.Failed, Err: "archive failure", EndedAt: now.Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(support.Path("runs_archive.jsonl"), append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	return now
}

func TestRunFailureAuditInboxReadsLiveStoreOnly(t *testing.T) {
	now := seedInboxLiveOnlyAudit(t)
	rows, err := inboxRunsErr(now.Add(-48 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Ref != "live-poll-control" {
		t.Fatalf("pre-journal Inbox poll must return only live failures; archived recovery remains a separate reader: %+v", rows)
	}
}

func TestRunFailureAuditArchiveOppositeRemainsReadable(t *testing.T) {
	now := seedInboxLiveOnlyAudit(t)
	rows, err := agents.ArchivedReviewRuns()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].RunID != "archive-poll-opposite" || rows[0].Phase != agents.Failed || rows[0].EndedAt.Before(now.Add(-48*time.Hour)) {
		t.Fatalf("archive opposite must be a fresh readable failure: %+v", rows)
	}
}
