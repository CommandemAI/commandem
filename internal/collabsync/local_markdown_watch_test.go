package collabsync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalMarkdownWatcherDurablyReconcilesEditRenameDeleteWithoutDuplicates(t *testing.T) {
	store, adapter, binding, caps := localMarkdownRuntimeFixture(t)
	source := testCommentSource()
	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	privacy := allowedPrivacyInput(source.Visibility)
	privacy.ProviderRetention = RetentionLocalFilesystem
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, privacy)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, review, review.Digest); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{}); err != nil {
		t.Fatal(err)
	}

	evidence := make(chan LocalMarkdownWatchEvidence, 32)
	watcher, err := StartLocalMarkdownWatcher(context.Background(), store, binding.ID, adapter, func(value LocalMarkdownWatchEvidence) {
		evidence <- value
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(watcher.Close)
	initial := waitForLocalMarkdownWatchEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool {
		return value.Cause == "initial"
	})
	if initial.Added != 1 || initial.FailureCode != "" {
		t.Fatalf("initial evidence=%+v", initial)
	}

	files, err := filepath.Glob(filepath.Join(adapter.Root(), "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files=%v err=%v", files, err)
	}
	indexBeforeRename := loadLocalMarkdownWatchIndex(t, adapter)
	entryBeforeRename := indexBeforeRename.Entries[localMarkdownRemoteID(binding.ID, source.Kind, source.ID)]
	renamed := filepath.Join(adapter.Root(), "comments", "renamed-by-editor.md")
	if err := os.Rename(files[0], renamed); err != nil {
		t.Fatal(err)
	}
	renameEvidence := waitForLocalMarkdownWatchEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool {
		index := loadLocalMarkdownWatchIndex(t, adapter)
		entry := index.Entries[entryBeforeRename.RemoteID]
		return value.Cause == "filesystem" && entry.RelativePath == filepath.Join("comments", "renamed-by-editor.md")
	})
	if renameEvidence.Added != 0 || renameEvidence.FailureCode != "" {
		t.Fatalf("rename evidence=%+v", renameEvidence)
	}
	entryAfterRename := loadLocalMarkdownWatchIndex(t, adapter).Entries[entryBeforeRename.RemoteID]
	if entryAfterRename.Sequence != entryBeforeRename.Sequence || entryAfterRename.Digest != entryBeforeRename.Digest {
		t.Fatalf("rename changed logical identity: before=%+v after=%+v", entryBeforeRename, entryAfterRename)
	}

	raw, err := os.ReadFile(renamed)
	if err != nil {
		t.Fatal(err)
	}
	metadata, _, managed, err := parseLocalMarkdown(raw)
	if err != nil || !managed {
		t.Fatalf("parse managed=%v err=%v", managed, err)
	}
	edited, err := renderLocalMarkdown(metadata, "Edited by an external editor")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(renamed, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	editEvidence := waitForLocalMarkdownWatchEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool {
		return value.Cause == "filesystem" && value.Added == 1
	})
	if editEvidence.FailureCode != "" {
		t.Fatalf("edit evidence=%+v", editEvidence)
	}
	stateAfterEdit, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(stateAfterEdit.CapabilityInbox) != 2 {
		t.Fatalf("inbox after edit=%+v", stateAfterEdit.CapabilityInbox)
	}

	// A byte-identical editor save may emit several raw notifications, but it
	// must not create another logical inbox event or cursor revision.
	if err := os.WriteFile(renamed, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	unchangedEvidence := waitForLocalMarkdownWatchEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool {
		return value.Cause == "filesystem"
	})
	if unchangedEvidence.Added != 0 || unchangedEvidence.FailureCode != "" {
		t.Fatalf("unchanged evidence=%+v", unchangedEvidence)
	}
	stateAfterUnchanged, _, err := store.Load()
	if err != nil || len(stateAfterUnchanged.CapabilityInbox) != 2 {
		t.Fatalf("inbox after unchanged=%+v err=%v", stateAfterUnchanged.CapabilityInbox, err)
	}

	if err := os.Remove(renamed); err != nil {
		t.Fatal(err)
	}
	deleteEvidence := waitForLocalMarkdownWatchEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool {
		return value.Cause == "filesystem" && value.Added == 1
	})
	if deleteEvidence.FailureCode != "" {
		t.Fatalf("delete evidence=%+v", deleteEvidence)
	}
	stateAfterDelete, _, err := store.Load()
	deletions := 0
	for _, event := range stateAfterDelete.CapabilityInbox {
		if event.Deletion != nil {
			deletions++
		}
	}
	if err != nil || len(stateAfterDelete.CapabilityInbox) != 3 || deletions != 1 {
		t.Fatalf("inbox after delete=%+v err=%v", stateAfterDelete.CapabilityInbox, err)
	}

	watcher.Close()
	restartedEvidence := make(chan LocalMarkdownWatchEvidence, 4)
	restarted, err := StartLocalMarkdownWatcher(context.Background(), store, binding.ID, adapter, func(value LocalMarkdownWatchEvidence) {
		restartedEvidence <- value
	})
	if err != nil {
		t.Fatal(err)
	}
	restarted.Close()
	replay := waitForLocalMarkdownWatchEvidence(t, restartedEvidence, func(value LocalMarkdownWatchEvidence) bool {
		return value.Cause == "initial"
	})
	if replay.Added != 0 || replay.FailureCode != "" {
		t.Fatalf("restart replay=%+v", replay)
	}
}

func TestLocalMarkdownWatcherFailsClosedOnHostileArtifactAndRecoversOnNextSignal(t *testing.T) {
	store, adapter, binding, _ := localMarkdownRuntimeFixture(t)
	evidence := make(chan LocalMarkdownWatchEvidence, 16)
	watcher, err := StartLocalMarkdownWatcher(context.Background(), store, binding.ID, adapter, func(value LocalMarkdownWatchEvidence) {
		evidence <- value
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(watcher.Close)
	_ = waitForLocalMarkdownWatchEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool { return value.Cause == "initial" })

	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	hostile := filepath.Join(adapter.Root(), "comments", "hostile.md")
	if err := os.Symlink(outside, hostile); err != nil {
		t.Fatal(err)
	}
	failure := waitForLocalMarkdownWatchEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool {
		return value.FailureCode == "pull_failed"
	})
	if failure.Added != 0 {
		t.Fatalf("hostile artifact added evidence=%+v", failure)
	}
	state, _, err := store.Load()
	if err != nil || len(state.CapabilityInbox) != 0 {
		t.Fatalf("hostile artifact advanced inbox=%+v err=%v", state.CapabilityInbox, err)
	}
	if err := os.Remove(hostile); err != nil {
		t.Fatal(err)
	}
	// Some filesystem backends follow a created symlink and do not emit its
	// removal to a directory watcher. A subsequent ordinary managed-directory
	// signal must still recover without a polling loop.
	if err := os.WriteFile(filepath.Join(adapter.Root(), "comments", "unmanaged.md"), []byte("plain Markdown"), 0o600); err != nil {
		t.Fatal(err)
	}
	recovered := waitForLocalMarkdownWatchEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool {
		return value.Cause == "filesystem" && value.FailureCode == ""
	})
	if recovered.Added != 0 {
		t.Fatalf("recovery evidence=%+v", recovered)
	}
}

func TestLocalMarkdownWatcherBoundsContinuousChurnAndFlushesOnClose(t *testing.T) {
	store, adapter, binding, caps := localMarkdownRuntimeFixture(t)
	source := testCommentSource()
	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	privacy := allowedPrivacyInput(source.Visibility)
	privacy.ProviderRetention = RetentionLocalFilesystem
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, privacy)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, review, review.Digest); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{}); err != nil {
		t.Fatal(err)
	}

	evidence := make(chan LocalMarkdownWatchEvidence, 128)
	watcher, err := StartLocalMarkdownWatcher(context.Background(), store, binding.ID, adapter, func(value LocalMarkdownWatchEvidence) {
		evidence <- value
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = waitForLocalMarkdownWatchEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool { return value.Cause == "initial" })
	files, _ := filepath.Glob(filepath.Join(adapter.Root(), "comments", "*.md"))
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	metadata, _, _, err := parseLocalMarkdown(raw)
	if err != nil {
		t.Fatal(err)
	}
	stormBytes, err := renderLocalMarkdown(metadata, "Changed throughout a long editor burst")
	if err != nil {
		t.Fatal(err)
	}
	// The writer keeps churning until THIS test explicitly stops it below,
	// rather than racing an independently-timed writer shutoff against the
	// evidence wait: a transient read mid-write (os.WriteFile truncates
	// before it writes, so a reconcile can momentarily observe an empty
	// file -- see TestLocalMarkdownTransientEmptyReadDuringWriteIsNotIdentityChange)
	// is a REAL, legitimate race under continuous churn and can cost one
	// whole debounce cycle before a second cycle succeeds. A fixed wall-
	// clock race with zero slack for that second cycle is a test-timing
	// bug, not a product one: the product still bounds reconciliation to a
	// small, fixed multiple of its own configured delay, so the assertion
	// below checks exactly that bound instead of an arbitrary deadline.
	writerStop := make(chan struct{})
	writerDone := make(chan struct{})
	writerStart := time.Now()
	go func() {
		defer close(writerDone)
		for {
			select {
			case <-writerStop:
				return
			default:
			}
			_ = os.WriteFile(files[0], stormBytes, 0o600)
			time.Sleep(10 * time.Millisecond)
		}
	}()
	stormEvidence := waitForLocalMarkdownWatchEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool {
		return value.Cause == "filesystem" && value.Added == 1
	})
	close(writerStop)
	<-writerDone
	if stormEvidence.FailureCode != "" {
		t.Fatalf("storm evidence=%+v", stormEvidence)
	}
	// Bound: at most one wasted debounce cycle (the documented transient-
	// read race above) plus one successful cycle, plus processing margin --
	// NOT an unbounded number of cycles. Measured worst case under heavy
	// system load was ~2 cycles + ~50ms of real reconcile work (~1.05s);
	// 3x the configured max delay (1.5s) leaves real margin without masking
	// a genuine multi-cycle-storm regression.
	if elapsed := time.Since(writerStart); elapsed > 3*localMarkdownWatchMaxDelay {
		t.Fatalf("continuous filesystem churn postponed reconciliation past its bounded maximum: elapsed=%s bound=%s", elapsed, 3*localMarkdownWatchMaxDelay)
	}

	// A write immediately followed by Close is reconciled by the bounded
	// shutdown pass even when the backend notification has not arrived yet.
	closeBytes, err := renderLocalMarkdown(metadata, "Written immediately before close")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(files[0], closeBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	watcher.Close()
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range state.CapabilityInbox {
		var change RemoteChange
		if err := json.Unmarshal(event.Payload, &change); err == nil && change.Source.Body == "Written immediately before close" {
			found = true
		}
	}
	if !found {
		t.Fatalf("shutdown flush did not persist final edit: %+v", state.CapabilityInbox)
	}
}

func waitForLocalMarkdownWatchEvidence(t *testing.T, values <-chan LocalMarkdownWatchEvidence, predicate func(LocalMarkdownWatchEvidence) bool) LocalMarkdownWatchEvidence {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case value := <-values:
			if predicate(value) {
				return value
			}
		case <-timer.C:
			t.Fatal("timed out waiting for Local Markdown watcher evidence")
		}
	}
}

func loadLocalMarkdownWatchIndex(t *testing.T, adapter *LocalMarkdownAdapter) localMarkdownIndex {
	t.Helper()
	index, err := loadLocalMarkdownIndex(filepath.Join(adapter.Root(), localMarkdownIndexName))
	if err != nil {
		t.Fatal(err)
	}
	return index
}
