package collabsync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordingLocalMarkdownWatch struct {
	mu     sync.Mutex
	closed int
}

func (w *recordingLocalMarkdownWatch) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed++
}

func (w *recordingLocalMarkdownWatch) closeCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

func TestLocalMarkdownWatchManagerStartsOnlyConfiguredPullBindingsAndRearmsOnIdentityChange(t *testing.T) {
	dir := t.TempDir()
	store := NewOperationsStore(filepath.Join(dir, "operations.json"), systemClock{})
	health := NewLocalMarkdownWatchHealthStore(filepath.Join(dir, "watch-health.json"))
	configured := saveWatchManagerBinding(t, store, "watch-me", filepath.Join(dir, "first"), "account-a", true)
	_ = saveWatchManagerBinding(t, store, "push-only", filepath.Join(dir, "push"), "account-a", false)

	type startRecord struct {
		bindingID string
		root      string
		watch     *recordingLocalMarkdownWatch
	}
	var starts []startRecord
	manager := NewLocalMarkdownWatchManager(store, health)
	manager.start = func(_ context.Context, _ *OperationsStore, bindingID string, adapter *LocalMarkdownAdapter, callback func(LocalMarkdownWatchEvidence)) (localMarkdownWatchCloser, error) {
		watch := &recordingLocalMarkdownWatch{}
		starts = append(starts, startRecord{bindingID: bindingID, root: adapter.Root(), watch: watch})
		callback(LocalMarkdownWatchEvidence{Cause: "initial", Reconciliations: 1})
		return watch, nil
	}

	if err := manager.reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(starts) != 1 || starts[0].bindingID != configured.ID || starts[0].root != configured.RemoteContainer {
		t.Fatalf("starts=%+v", starts)
	}
	if err := manager.reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(starts) != 1 {
		t.Fatalf("unchanged reconcile restarted watcher: %+v", starts)
	}

	configured.Connection.Account = "account-b"
	configured.RemoteContainer = filepath.Join(dir, "second")
	if err := store.SaveBinding(configured, CredentialReference{Profile: configured.Connection.Profile}, LocalMarkdownEvidenceRevision); err != nil {
		t.Fatal(err)
	}
	if err := manager.reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(starts) != 2 || starts[0].watch.closeCount() != 1 || starts[1].root != configured.RemoteContainer {
		t.Fatalf("rearm starts=%+v first closes=%d", starts, starts[0].watch.closeCount())
	}

	manager.closeAll()
	if starts[1].watch.closeCount() != 1 {
		t.Fatalf("shutdown close count=%d", starts[1].watch.closeCount())
	}
	records, err := health.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := records[configured.ID]; got.State != LocalMarkdownWatchStopped || got.FailureCode != "" {
		t.Fatalf("shutdown health=%+v", got)
	}
}

func TestLocalMarkdownWatchManagerPublishesFixedContentFreeFailureAndRecovers(t *testing.T) {
	dir := t.TempDir()
	store := NewOperationsStore(filepath.Join(dir, "operations.json"), systemClock{})
	healthPath := filepath.Join(dir, "watch-health.json")
	health := NewLocalMarkdownWatchHealthStore(healthPath)
	binding := saveWatchManagerBinding(t, store, "watch-failure", filepath.Join(dir, "private-folder-name"), "private-account-name", true)
	manager := NewLocalMarkdownWatchManager(store, health)
	attempt := 0
	var liveEvidence func(LocalMarkdownWatchEvidence)
	manager.start = func(_ context.Context, _ *OperationsStore, _ string, _ *LocalMarkdownAdapter, callback func(LocalMarkdownWatchEvidence)) (localMarkdownWatchCloser, error) {
		attempt++
		if attempt == 1 {
			return nil, os.ErrPermission
		}
		watch := &recordingLocalMarkdownWatch{}
		liveEvidence = callback
		callback(LocalMarkdownWatchEvidence{Cause: "initial", Reconciliations: 1})
		return watch, nil
	}

	if err := manager.reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	records, err := health.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := records[binding.ID]; got.State != LocalMarkdownWatchDegraded || got.FailureCode != "watch_start_failed" || got.LastReconciliationAt != "" {
		t.Fatalf("failed health=%+v", got)
	}
	raw, err := os.ReadFile(healthPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{binding.RemoteContainer, binding.Connection.Account, "permission"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("content/identity leaked into watcher health: %s", raw)
		}
	}
	info, err := os.Stat(healthPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("health mode=%v err=%v", info.Mode(), err)
	}

	if err := manager.reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	records, err = health.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := records[binding.ID]; got.State != LocalMarkdownWatchRunning || got.FailureCode != "" || got.LastReconciliationAt == "" {
		t.Fatalf("recovered health=%+v", got)
	}
	lastSuccess := records[binding.ID].LastReconciliationAt
	liveEvidence(LocalMarkdownWatchEvidence{Cause: "filesystem", FailureCode: "pull_failed"})
	records, err = health.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := records[binding.ID]; got.State != LocalMarkdownWatchDegraded || got.FailureCode != "pull_failed" || got.LastReconciliationAt != lastSuccess {
		t.Fatalf("failure lost last successful reconciliation: %+v", got)
	}
}

func TestLocalMarkdownWatchManagerRunClosesWatcherOnContextShutdown(t *testing.T) {
	dir := t.TempDir()
	store := NewOperationsStore(filepath.Join(dir, "operations.json"), systemClock{})
	health := NewLocalMarkdownWatchHealthStore(filepath.Join(dir, "watch-health.json"))
	binding := saveWatchManagerBinding(t, store, "daemon-owned", filepath.Join(dir, "root"), "account", true)
	watch := &recordingLocalMarkdownWatch{}
	started := make(chan struct{})
	manager := NewLocalMarkdownWatchManager(store, health)
	manager.interval = time.Hour
	manager.start = func(_ context.Context, _ *OperationsStore, _ string, _ *LocalMarkdownAdapter, callback func(LocalMarkdownWatchEvidence)) (localMarkdownWatchCloser, error) {
		callback(LocalMarkdownWatchEvidence{Cause: "initial", Reconciliations: 1})
		close(started)
		return watch, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- manager.Run(ctx) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("manager did not start configured watcher")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if watch.closeCount() != 1 {
		t.Fatalf("shutdown close count=%d", watch.closeCount())
	}
	records, err := health.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := records[binding.ID]; got.State != LocalMarkdownWatchStopped || got.FailureCode != "" {
		t.Fatalf("shutdown health=%+v", got)
	}
}

func TestCollaborationSurfaceMergesWatcherHealthWithoutExposingWatcherIdentity(t *testing.T) {
	dir := t.TempDir()
	store := NewOperationsStore(filepath.Join(dir, "operations.json"), systemClock{})
	binding := saveWatchManagerBinding(t, store, "surface-watch", filepath.Join(dir, "hidden-root"), "hidden-account", true)
	health := NewLocalMarkdownWatchHealthStore(filepath.Join(dir, "watch-health.json"))
	when := time.Date(2026, 9, 29, 15, 0, 0, 0, time.UTC)
	if err := health.Put(LocalMarkdownWatchHealth{
		BindingID: binding.ID, State: LocalMarkdownWatchDegraded,
		LastReconciliationAt: when.Format(time.RFC3339Nano), FailureCode: "pull_failed",
		UpdatedAt: when.Format(time.RFC3339Nano),
	}); err != nil {
		t.Fatal(err)
	}

	snapshot, err := LoadCollaborationSurfaceWithWatchHealth(store, health, when)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Health) != 1 {
		t.Fatalf("health=%+v", snapshot.Health)
	}
	got := snapshot.Health[0]
	if got.WatcherState != string(LocalMarkdownWatchDegraded) || got.WatcherFailureCode != "pull_failed" || got.WatcherLastReconciliationAt == "" {
		t.Fatalf("watcher projection=%+v", got)
	}
	raw, _ := json.Marshal(got)
	for _, forbidden := range []string{binding.RemoteContainer, binding.Connection.Account} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("identity leaked into surface health: %s", raw)
		}
	}
}

func TestCollaborationSurfaceNamesMissingStaleStoppedAndUnreadableWatcherHealth(t *testing.T) {
	dir := t.TempDir()
	store := NewOperationsStore(filepath.Join(dir, "operations.json"), systemClock{})
	binding := saveWatchManagerBinding(t, store, "health-states", filepath.Join(dir, "root"), "account", true)
	healthPath := filepath.Join(dir, "watch-health.json")
	health := NewLocalMarkdownWatchHealthStore(healthPath)
	now := time.Date(2026, 9, 29, 16, 0, 0, 0, time.UTC)

	assertCode := func(want string) {
		t.Helper()
		snapshot, err := LoadCollaborationSurfaceWithWatchHealth(store, health, now)
		if err != nil || len(snapshot.Health) != 1 || snapshot.Health[0].WatcherFailureCode != want || snapshot.Health[0].WatcherState != string(LocalMarkdownWatchDegraded) {
			t.Fatalf("want %s, health=%+v err=%v", want, snapshot.Health, err)
		}
	}
	assertCode("watcher_not_started")

	old := now.Add(-localMarkdownWatchStaleAfter - time.Second).Format(time.RFC3339Nano)
	if err := health.Put(LocalMarkdownWatchHealth{BindingID: binding.ID, State: LocalMarkdownWatchRunning, LastReconciliationAt: old, UpdatedAt: old}); err != nil {
		t.Fatal(err)
	}
	assertCode("watcher_stale")

	if err := health.Put(LocalMarkdownWatchHealth{BindingID: binding.ID, State: LocalMarkdownWatchStopped, LastReconciliationAt: old, UpdatedAt: now.Format(time.RFC3339Nano)}); err != nil {
		t.Fatal(err)
	}
	assertCode("watcher_stopped")

	if err := os.WriteFile(healthPath, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertCode("watcher_health_unavailable")
}

func saveWatchManagerBinding(t *testing.T, store *OperationsStore, id, root, account string, pull bool) Binding {
	t.Helper()
	direction := DirectionPush
	if pull {
		direction = DirectionBoth
	}
	binding := Binding{
		ID:             id,
		Connection:     ConnectionRef{Provider: LocalMarkdownProvider, Account: account, Profile: "local"},
		LocalProjectID: "project", RemoteContainer: root, Direction: direction,
		Authority: AuthorityLocalPrimary, Mapping: LocalMarkdownMapping(),
	}
	if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, LocalMarkdownEvidenceRevision); err != nil {
		t.Fatal(err)
	}
	return binding
}
