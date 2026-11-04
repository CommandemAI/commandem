package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/matrixrefreshjournal"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/store"
)

// Join both the injected writer and its adapter's final slot release before
// restoring process-wide test state. The timeout is only a liveness safeguard.
func matrixRefreshJoinWriter(t *testing.T, writerDone <-chan struct{}) {
	t.Helper()
	matrixRefreshWaitDone(t, writerDone)
	matrixRefreshWaitRecorderIdle(t)
}

func matrixRefreshWaitRecorderIdle(t *testing.T) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	checkpoint := time.NewTicker(time.Millisecond)
	defer checkpoint.Stop()
	for matrixRefreshWriteInFlight.Load() {
		select {
		case <-checkpoint.C:
		case <-deadline.C:
			t.Fatal("controlled writer completed but adapter did not release its slot")
		}
	}
}

func matrixRefreshReceiveRecord(t *testing.T, records <-chan matrixrefreshjournal.Record) matrixrefreshjournal.Record {
	t.Helper()
	select {
	case r := <-records:
		matrixRefreshWaitRecorderIdle(t)
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("actual refresh did not deliver a terminal observation")
		return matrixrefreshjournal.Record{}
	}
}

func TestMatrixRefreshLedgerRealCommandSurvivesHeldRecorder(t *testing.T) {
	home, state := matrixRefreshLedgerBaselineEnvironment(t)
	project := matrixRefreshLedgerBaselineProject(t, home, state)
	const native = "synthetic-held-recorder"
	writeCodexAccountSession(t, filepath.Join(home, ".codex"), project, native)
	matrixRefreshWaitRecorderIdle(t)
	old := matrixRefreshAppend
	defer func() { matrixRefreshAppend = old }()
	entered := make(chan matrixrefreshjournal.Record, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseWriter := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseWriter()
	writerDone := make(chan struct{})
	canceledAfterRelease := make(chan bool, 1)
	var lateWrites atomic.Int32
	matrixRefreshAppend = func(ctx context.Context, _ string, r matrixrefreshjournal.Record) error {
		defer close(writerDone)
		entered <- r
		<-release
		if err := ctx.Err(); err != nil {
			canceledAfterRelease <- true
			return err
		}
		canceledAfterRelease <- false
		lateWrites.Add(1)
		return errors.New("synthetic held journal failure")
	}
	type commandResult struct {
		code int
		out  string
	}
	returned := make(chan commandResult, 1)
	go func() {
		code, out := execVerb(t, "sessions", "--graph", "--all", "--json")
		returned <- commandResult{code, out}
	}()
	var result commandResult
	select {
	case result = <-returned:
	case <-time.After(5 * time.Second):
		// Always release and join the command before reporting a failure;
		// execVerb owns process-wide stdout/stderr until it returns.
		releaseWriter()
		select {
		case <-returned:
		case <-time.After(5 * time.Second):
			t.Fatal("controlled command failed to join after recorder release")
		}
		matrixRefreshJoinWriter(t, writerDone)
		t.Fatal("real command waited for the held journal writer")
	}
	var record matrixrefreshjournal.Record
	select {
	case record = <-entered:
	case <-time.After(5 * time.Second):
		releaseWriter()
		t.Fatal("real command did not deliver its observation to the held recorder")
	}
	select {
	case <-writerDone:
		t.Fatal("recorder was not held when the real command returned")
	default:
	}
	releaseWriter()
	matrixRefreshJoinWriter(t, writerDone)
	if !<-canceledAfterRelease || lateWrites.Load() != 0 {
		t.Fatal("held recorder did not receive cancellation before a late write")
	}
	var graph struct {
		Nodes []sessiongraph.Node `json:"nodes"`
	}
	if result.code != 0 || json.Unmarshal([]byte(result.out), &graph) != nil || len(graph.Nodes) != 1 || graph.Nodes[0].ProviderSessionID() != native {
		t.Fatalf("held failing recorder changed actual command result: code=%d output=%s", result.code, result.out)
	}
	if record.GraphResult != "returned" || record.InventoryPublication != "published" || record.ProjectionPublication != "published" || record.Counts.Nodes != 1 {
		t.Fatalf("held recorder did not receive the actual successful refresh facts: %+v", record)
	}
}

func TestMatrixRefreshLedgerRealGlobalInventoryLockOpposites(t *testing.T) {
	for _, retained := range []bool{false, true} {
		t.Run(fmt.Sprintf("retained_%v", retained), func(t *testing.T) {
			home, state := matrixRefreshLedgerBaselineEnvironment(t)
			project := matrixRefreshLedgerBaselineProject(t, home, state)
			const native = "synthetic-locked-refresh"
			writeCodexAccountSession(t, filepath.Join(home, ".codex"), project, native)
			matrixRefreshWaitRecorderIdle(t)
			old := matrixRefreshAppend
			defer func() { matrixRefreshAppend = old }()
			records := make(chan matrixrefreshjournal.Record, 2)
			matrixRefreshAppend = func(_ context.Context, _ string, r matrixrefreshjournal.Record) error { records <- r; return nil }
			var before []byte
			if retained {
				code, out := execVerb(t, "sessions", "--graph", "--all", "--json")
				if code != 0 {
					t.Fatalf("initial compatible index fixture failed: code=%d output=%s", code, out)
				}
				matrixRefreshReceiveRecord(t, records)
				var err error
				before, err = os.ReadFile(matrixIndexPath())
				if err != nil {
					t.Fatal(err)
				}
			}
			release, ok, err := store.TryLock(matrixIndexPath())
			if err != nil || !ok {
				t.Fatal("actual inventory lock control was not delivered")
			}
			defer release()
			code, out := execVerb(t, "sessions", "--graph", "--all", "--json")
			r := matrixRefreshReceiveRecord(t, records)
			if r.Reason != "index_lock_not_acquired" || r.ProjectionPublication != "not_attempted" || r.Coverage != "partial_unknown" {
				t.Fatalf("inventory lock observation misclassified: %+v", r)
			}
			if retained {
				var graph struct {
					Nodes []sessiongraph.Node      `json:"nodes"`
					Stats *sessiongraph.BuildStats `json:"build_stats"`
				}
				if code != 0 || json.Unmarshal([]byte(out), &graph) != nil || len(graph.Nodes) != 1 || graph.Nodes[0].ProviderSessionID() != native || graph.Stats == nil || graph.Stats.IndexState != "cached" || graph.Stats.IndexReason != "refresh_in_progress" {
					t.Fatalf("locked compatible inventory changed original graph result: code=%d output=%s", code, out)
				}
				after, err := os.ReadFile(matrixIndexPath())
				if err != nil || !bytes.Equal(before, after) {
					t.Fatal("locked fallback changed the retained index")
				}
				if r.GraphResult != "returned" || r.InventoryPublication != "retained_previous" {
					t.Fatalf("fallback observation=%+v", r)
				}
			} else {
				if code != 1 || !strings.Contains(out, "Matrix refresh is already in progress and no compatible cache is available") {
					t.Fatalf("lock without cache changed original failure: code=%d output=%s", code, out)
				}
				matrixRefreshLedgerBaselineAssertAbsent(t, matrixIndexPath())
				if r.GraphResult != "failed" || r.InventoryPublication != "failed" {
					t.Fatalf("no-fallback observation=%+v", r)
				}
			}
		})
	}
}

func TestMatrixRefreshLedgerRealProjectPublicationNotApplicable(t *testing.T) {
	for _, readError := range []bool{false, true} {
		t.Run(fmt.Sprintf("preliminary_read_error_%v", readError), func(t *testing.T) {
			home, state := matrixRefreshLedgerBaselineEnvironment(t)
			project := matrixRefreshLedgerBaselineProject(t, home, state)
			const native = "synthetic-project-refresh"
			dir := filepath.Join(home, ".claude", "projects", claude.EncodePath(project))
			body := fmt.Sprintf("{\"type\":\"user\",\"cwd\":%q,\"uuid\":\"u1\",\"message\":{\"role\":\"user\",\"content\":\"index alpha\"},\"timestamp\":\"2026-09-01T10:00:00Z\"}\n", project) +
				"{\"type\":\"assistant\",\"uuid\":\"a1\",\"message\":{\"role\":\"assistant\",\"content\":[{\"type\":\"text\",\"text\":\"one\"}]},\"timestamp\":\"2026-09-01T10:00:01Z\"}\n" +
				"{\"type\":\"user\",\"uuid\":\"u2\",\"message\":{\"role\":\"user\",\"content\":\"index beta\"},\"timestamp\":\"2026-09-01T10:00:02Z\"}\n" +
				"{\"type\":\"assistant\",\"uuid\":\"a2\",\"message\":{\"role\":\"assistant\",\"content\":[{\"type\":\"text\",\"text\":\"two\"}]},\"timestamp\":\"2026-09-01T10:00:03Z\"}\n"
			writeMatrixFixture(t, filepath.Join(dir, native+".jsonl"), body)
			if readError {
				if os.Geteuid() == 0 {
					t.Skip("permission-denial control requires an unprivileged user (root lists a mode-0300 directory)")
				}
				if err := os.Chmod(dir, 0o300); err != nil {
					t.Fatal(err)
				}
				defer os.Chmod(dir, 0o700)
				if _, err := os.ReadDir(dir); !os.IsPermission(err) {
					t.Fatal("private preliminary ReadDir error control was not delivered")
				}
			}
			matrixRefreshWaitRecorderIdle(t)
			old := matrixRefreshAppend
			defer func() { matrixRefreshAppend = old }()
			records := make(chan matrixrefreshjournal.Record, 1)
			matrixRefreshAppend = func(_ context.Context, _ string, r matrixrefreshjournal.Record) error { records <- r; return nil }
			code, out := execVerb(t, "sessions", "LedgerFixture", "--graph", "--json")
			r := matrixRefreshReceiveRecord(t, records)
			if r.Scope != "project" || r.Caller != "graph_project" || r.InventoryPublication != "not_applicable" || r.ProjectionPublication != "not_applicable" || r.Coverage != "partial_unknown" {
				t.Fatalf("project refresh fabricated global publication: %+v", r)
			}
			if readError {
				if code != 1 || !strings.Contains(out, "commandem: reading sessions for LedgerFixture:") || r.GraphResult != "failed" || r.Reason != "provider_inventory_failed" || r.ErrorClass != "unavailable" {
					t.Fatalf("project preliminary error changed: code=%d output=%s record=%+v", code, out, r)
				}
			} else {
				var graph struct {
					Nodes []sessiongraph.Node `json:"nodes"`
				}
				if code != 0 || json.Unmarshal([]byte(out), &graph) != nil || len(graph.Nodes) != 1 || graph.Nodes[0].ProviderSessionID() != native || r.GraphResult != "returned" || r.Counts.Nodes != 1 {
					t.Fatalf("project success changed: code=%d output=%s record=%+v", code, out, r)
				}
			}
			matrixRefreshLedgerBaselineAssertAbsent(t, matrixIndexPath())
		})
	}
}

func TestMatrixRefreshLedgerHumanSummaryQualifiesLatest(t *testing.T) {
	ended := time.Date(2026, 10, 23, 1, 2, 3, 0, time.UTC)
	i := matrixrefreshjournal.Inspection{ReadState: "incomplete", Reason: "partial_tail", ValidRecords: 1,
		LastGlobal: &matrixrefreshjournal.Record{EndedAt: ended, Caller: "graph_all", GraphResult: "returned",
			Coverage: "partial_unknown", InventoryPublication: "retained_previous", ProjectionPublication: "not_attempted", Reason: "provider_inventory_failed"}}
	var output bytes.Buffer
	printMatrixRefreshSummary(&output, i)
	for _, expected := range []string{"state=incomplete complete=false valid_records=1", "not exhaustive; killed/dropped attempts may leave no record", "journal observation reason: partial_tail", "last observed global refresh:", "coverage=partial_unknown", "inventory=retained_previous", "projection=not_attempted", "reason=provider_inventory_failed"} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("missing qualified observation %q", expected)
		}
	}
	if strings.Contains(output.String(), "last observed project refresh:") {
		t.Fatal("fabricated a project observation")
	}
}

func TestMatrixRefreshLedgerDisabledPublicationPreservesNilReturns(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	a := beginMatrixRefresh("global", "graph_all")
	stats := &sessiongraph.BuildStats{}
	_, _, _, _, err := refreshMatrixIndexObserved("", nil, nil, stats, a)
	if err != nil || stats.IndexState != "fresh" {
		t.Fatal("disabled index changed original in-memory refresh contract")
	}
	if a.record.InventoryPublication != "disabled" {
		t.Fatal("disabled index save was reported as published")
	}
	if err := saveMatrixProjectionObserved("", "", time.Time{}, sessiongraph.Graph{}, 0, false, a); err != nil {
		t.Fatal("disabled projection changed original nil return")
	}
	if a.record.ProjectionPublication != "disabled" || a.record.Coverage != "partial_unknown" {
		t.Fatal("disabled publication or partial observation coverage was lost")
	}
}

func TestMatrixRefreshLedgerContextErrorClasses(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"none", nil, "none_observed"},
		{"cancelled", errors.Join(errors.New("synthetic wrapper"), context.Canceled), "cancelled"},
		{"deadline", errors.Join(errors.New("synthetic wrapper"), context.DeadlineExceeded), "deadline"},
		{"unknown", errors.New("synthetic unknown"), "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := matrixRefreshErrorClass(tc.err); got != tc.want {
				t.Fatalf("error category=%s want=%s", got, tc.want)
			}
		})
	}
}

func matrixRefreshWaitDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	if done == nil {
		t.Fatal("recorder was unexpectedly dropped")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("controlled recorder did not join")
	}
}

func TestMatrixRefreshLedgerSingleRecorderAndImmutableRecord(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	matrixRefreshWaitRecorderIdle(t)
	old := matrixRefreshAppend
	defer func() { matrixRefreshAppend = old }()
	captured := make(chan matrixrefreshjournal.Record, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	matrixRefreshAppend = func(ctx context.Context, root string, r matrixrefreshjournal.Record) error {
		calls.Add(1)
		captured <- r
		<-release
		return errors.New("synthetic write failure")
	}
	a := beginMatrixRefresh("global", "graph_all")
	a.record.Counts.Nodes = 2
	done := publishMatrixRefresh(a.record)
	// The producer returned on its deadline while the actual callback remains
	// blocked. The one slot must remain occupied rather than spawning a queue.
	second := publishMatrixRefresh(a.record)
	a.record.Counts.Nodes = 99
	close(release)
	matrixRefreshWaitDone(t, done)
	if second != nil || calls.Load() != 1 {
		t.Fatalf("busy recorder was not dropped: second=%v calls=%d", second != nil, calls.Load())
	}
	got := <-captured
	if got.Counts.Nodes != 2 {
		t.Fatal("recorder retained mutable producer state")
	}
	if matrixRefreshWriteInFlight.Load() {
		t.Fatal("joined recorder did not release the slot")
	}
}

func TestMatrixRefreshLedgerRecorderReceivesBoundedContext(t *testing.T) {
	matrixRefreshWaitRecorderIdle(t)
	old := matrixRefreshAppend
	defer func() { matrixRefreshAppend = old }()
	saw := make(chan bool, 1)
	matrixRefreshAppend = func(ctx context.Context, _ string, _ matrixrefreshjournal.Record) error {
		_, hasDeadline := ctx.Deadline()
		<-ctx.Done()
		saw <- hasDeadline && ctx.Err() != nil
		return ctx.Err()
	}
	done := publishMatrixRefresh(beginMatrixRefresh("project", "graph_project").record)
	matrixRefreshWaitDone(t, done)
	if !<-saw {
		t.Fatal("recorder lacked a cancellation deadline")
	}
}

func TestMatrixRefreshLedgerCachedLoadHasNoObserver(t *testing.T) {
	_, _ = transitionFixture(t)
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	matrixRefreshWaitRecorderIdle(t)
	old := matrixRefreshAppend
	defer func() { matrixRefreshAppend = old }()
	var calls atomic.Int32
	matrixRefreshAppend = func(context.Context, string, matrixrefreshjournal.Record) error { calls.Add(1); return nil }
	g, projects, _, err := loadCombinedSessionGraph(true)
	if err != nil || projects != 1 || len(g.Nodes) != 1 {
		t.Fatalf("cached fixture was not delivered: projects=%d nodes=%d err=%v", projects, len(g.Nodes), err)
	}
	if calls.Load() != 0 || matrixRefreshWriteInFlight.Load() {
		t.Fatal("cached-only load admitted a journal recorder")
	}
}

func TestMatrixRefreshLedgerProjectionPublicationDistinguishesNil(t *testing.T) {
	for _, state := range []string{"published", "inventory_mismatch", "lock_not_acquired"} {
		t.Run(state, func(t *testing.T) {
			_, _ = transitionFixture(t)
			idx := loadMatrixIndex(matrixIndexPath())
			timestamp := idx.UpdatedAt
			if state == "inventory_mismatch" {
				timestamp = timestamp.Add(-time.Second)
			}
			if state == "lock_not_acquired" {
				release, ok, err := store.TryLock(matrixIndexPath())
				if err != nil || !ok {
					t.Fatal("synthetic Matrix lock control was not delivered")
				}
				defer release()
			}
			a := beginMatrixRefresh("global", "graph_all")
			err := saveMatrixProjectionObserved(matrixIndexPath(), idx.Registry, timestamp, sessiongraph.Graph{}, 1, false, a)
			if err != nil {
				t.Fatal("original nil-return projection contract changed")
			}
			if a.record.ProjectionPublication != state {
				t.Fatalf("nil return fabricated projection publication: got=%s want=%s", a.record.ProjectionPublication, state)
			}
			loaded := loadMatrixIndex(matrixIndexPath())
			if (loaded.Projection != nil) != (state == "published") {
				t.Fatal("publication observation disagrees with actual disk projection")
			}
		})
	}
}

func TestMatrixRefreshLedgerProjectionLockOpenFailureIsNotSaveFailure(t *testing.T) {
	_, _ = transitionFixture(t)
	path := matrixIndexPath()
	idx := loadMatrixIndex(path)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".lck", 0o700); err != nil {
		t.Fatal(err)
	}
	a := beginMatrixRefresh("global", "graph_all")
	if err := saveMatrixProjectionObserved(path, idx.Registry, idx.UpdatedAt, sessiongraph.Graph{}, 1, false, a); err == nil {
		t.Fatal("actual lock-file open error control was not delivered")
	}
	if a.record.ProjectionPublication != "failed" || a.record.Reason != "projection_lock_unavailable" {
		t.Fatalf("lock open failure was mislabeled as projection save failure: %+v", a.record)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed projection lock changed the retained index")
	}
}

func TestMatrixRefreshLedgerProjectionActualSaveFailure(t *testing.T) {
	_, _ = transitionFixture(t)
	path := matrixIndexPath()
	idx := loadMatrixIndex(path)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a := beginMatrixRefresh("global", "graph_all")
	graph := sessiongraph.Graph{Edges: []sessiongraph.Edge{{Parent: "synthetic-a", Child: "synthetic-b", Weight: math.NaN()}}}
	if err := saveMatrixProjectionObserved(path, idx.Registry, idx.UpdatedAt, graph, 1, false, a); err == nil {
		t.Fatal("actual projection JSON marshal failure control was not delivered")
	}
	if a.record.ProjectionPublication != "failed" || a.record.Reason != "projection_save_failed" {
		t.Fatalf("actual save failure misclassified: %+v", a.record)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed projection save changed the retained index")
	}
}

func TestMatrixRefreshLedgerStatusEarlyErrorsDoNotCreateJournal(t *testing.T) {
	for _, kind := range []string{"model_json", "feedback_scanner"} {
		t.Run(kind, func(t *testing.T) {
			_, state := matrixRefreshLedgerBaselineEnvironment(t)
			path, body, expected := filepath.Join(state, "matrix_link_model.json"), "{", "unexpected end of JSON input"
			if kind == "feedback_scanner" {
				// Malformed short feedback rows are intentionally ignored by the
				// existing loader. Its scanner limit supplies a real early error.
				path, body, expected = filepath.Join(state, "matrix_feedback.jsonl"), strings.Repeat("x", 70<<10)+"\n", "token too long"
			}
			writeMatrixFixture(t, path, body)
			matrixRefreshWaitRecorderIdle(t)
			old := matrixRefreshAppend
			defer func() { matrixRefreshAppend = old }()
			var calls atomic.Int32
			matrixRefreshAppend = func(context.Context, string, matrixrefreshjournal.Record) error { calls.Add(1); return nil }
			code, out := execVerb(t, "sessions", "--learning-status", "--json")
			if code != 1 || !strings.Contains(out, expected) {
				t.Fatalf("existing status early-error control changed: code=%d output=%s", code, out)
			}
			if calls.Load() != 0 || matrixRefreshWriteInFlight.Load() {
				t.Fatal("status early error started a refresh journal writer")
			}
			matrixRefreshLedgerBaselineAssertAbsent(t, filepath.Join(state, "matrix_refresh_v1"))
			matrixRefreshLedgerBaselineAssertAbsent(t, matrixIndexPath())
			after, err := os.ReadFile(path)
			if err != nil || string(after) != body {
				t.Fatal("status early error modified its existing evidence")
			}
		})
	}
}
