package collabsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

// The ordinary top-level edit proves that the production watcher is live.
// The independent leaf watcher proves that the nested edit emits an actual OS
// notification. Neither a manual pull nor Close may supply the missing import.
func TestLocalMarkdownNestedWatcherImportsExistingDeepDirectoryEditBeforeClose(t *testing.T) {
	store, adapter, binding, caps := localMarkdownRuntimeFixture(t)
	nestedSource := testCommentSource()
	nestedSource.ID = "nested-watch-existing"
	nestedSource.Body = "Initial nested body."
	nestedResult := nestedWatchDeliver(t, store, adapter, binding, caps, nestedSource)
	topSource := testCommentSource()
	topSource.ID = "nested-watch-top-level-canary"
	topSource.Body = "Initial top-level body."
	topResult := nestedWatchDeliver(t, store, adapter, binding, caps, topSource)

	leaf := filepath.Join(adapter.Root(), "comments", "archive", "deep")
	if err := os.MkdirAll(leaf, 0o700); err != nil {
		t.Fatal(err)
	}
	nestedPath := filepath.Join(leaf, "relocated.md")
	if err := os.Rename(filepath.Join(adapter.Root(), "comments", nestedResult.RemoteID+".md"), nestedPath); err != nil {
		t.Fatal(err)
	}
	topPath := filepath.Join(adapter.Root(), "comments", topResult.RemoteID+".md")

	evidence := make(chan LocalMarkdownWatchEvidence, 128)
	var dropped atomic.Bool
	watcher, err := StartLocalMarkdownWatcher(context.Background(), store, binding.ID, adapter, func(value LocalMarkdownWatchEvidence) {
		select {
		case evidence <- value:
		default:
			dropped.Store(true)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(watcher.Close)
	initial := nestedWatchWaitEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool { return value.Cause == "initial" })
	if initial.Added != 2 || initial.FailureCode != "" {
		t.Fatalf("initial import=%+v", initial)
	}
	nestedWatchAssertBody(t, store, binding.ID, nestedResult.RemoteID, nestedSource, nestedSource.Body, 2)

	leafWitness, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = leafWitness.Close() })
	if err := leafWitness.Add(leaf); err != nil {
		t.Fatal(err)
	}

	const topBody = "Top-level watcher canary arrived."
	nestedWatchRewriteBody(t, topPath, topBody)
	topEvidence := nestedWatchWaitEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool {
		return value.Cause == "filesystem" && value.Added == 1
	})
	if topEvidence.FailureCode != "" {
		t.Fatalf("top-level canary=%+v", topEvidence)
	}
	nestedWatchAssertBody(t, store, binding.ID, topResult.RemoteID, topSource, topBody, 3)
	nestedWatchWaitQuiet(t, evidence)
	if dropped.Load() {
		t.Fatal("watch evidence was dropped before the nested edit")
	}

	const nestedBody = "Independent deep edit preserves Unicode δ and exact body.\r\n"
	nestedWatchRewriteBody(t, nestedPath, nestedBody)
	nestedWatchWaitLeafWrite(t, leafWitness, nestedPath)
	t.Log("Independent leaf filesystem Write observed after settled top-level canary; checking durable import before Close or manual pull")
	if !nestedWatchWaitBody(t, store, binding.ID, nestedResult.RemoteID, nestedSource.ID, nestedBody) {
		t.Fatal("real nested filesystem edit was not imported before Close or manual pull")
	}
	nestedWatchAssertBody(t, store, binding.ID, nestedResult.RemoteID, nestedSource, nestedBody, 4)
	nestedWatchWaitQuiet(t, evidence)
	nestedWatchAssertBody(t, store, binding.ID, nestedResult.RemoteID, nestedSource, nestedBody, 4)
	if dropped.Load() {
		t.Fatal("watch evidence was dropped during the nested edit")
	}
}

func nestedWatchDeliver(t *testing.T, store *OperationsStore, adapter *LocalMarkdownAdapter, binding Binding, caps Capabilities, source Source) CapabilityPushResult {
	t.Helper()
	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	input := allowedPrivacyInput(source.Visibility)
	input.ProviderRetention = RetentionLocalFilesystem
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, input)
	if err != nil || !review.Allowed {
		t.Fatalf("outbound review allowed=%v err=%v", review.Allowed, err)
	}
	queued, created, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, review, review.Digest)
	if err != nil || !created {
		t.Fatalf("enqueue created=%v err=%v", created, err)
	}
	delivered, found, err := store.RunCapabilityPush(context.Background(), CollaborationCapability, queued.ID, adapter, RetryPolicy{})
	if err != nil || !found || delivered.ID != queued.ID {
		t.Fatalf("reviewed worker selected exact operation=%v found=%v err=%v", delivered.ID == queued.ID, found, err)
	}
	// The worker returns its original claimed operation, not the subsequently
	// committed completion. Require the exact terminal record read from disk.
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, operation := range state.CapabilityOutbox {
		if operation.ID != queued.ID {
			continue
		}
		if operation.Capability != CollaborationCapability || operation.BindingID != binding.ID || operation.PreviewDigest != preview.Digest || operation.ReviewDigest != review.Digest || operation.State != DeliveryDone || operation.Attempts != 1 || operation.LeaseID != "" || operation.Result == nil || operation.Result.RemoteID == "" || operation.Result.RemoteRevision == "" {
			t.Fatalf("exact durable delivery state=%s attempts=%d result=%v", operation.State, operation.Attempts, operation.Result != nil)
		}
		return *operation.Result
	}
	t.Fatal("exact reviewed operation absent from durable outbox")
	return CapabilityPushResult{}
}

// Keep the adapter-produced frontmatter byte-for-byte intact. The edit is an
// ordinary filesystem rewrite, independent of adapter parsing/render helpers.
func nestedWatchRewriteBody(t *testing.T, path, body string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const delimiter = "\n---\n"
	end := bytes.Index(raw, []byte(delimiter))
	if !bytes.HasPrefix(raw, []byte("---\n")) || end < 0 {
		t.Fatal("reviewed Markdown artifact lacks its expected framing")
	}
	edited := append(append([]byte(nil), raw[:end+len(delimiter)]...), []byte(body)...)
	if err := os.WriteFile(path, edited, 0o600); err != nil {
		t.Fatal(err)
	}
}

func nestedWatchWaitEvidence(t *testing.T, values <-chan LocalMarkdownWatchEvidence, predicate func(LocalMarkdownWatchEvidence) bool) LocalMarkdownWatchEvidence {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case value := <-values:
			if value.FailureCode != "" {
				t.Fatalf("unexpected watcher failure=%+v", value)
			}
			if predicate(value) {
				return value
			}
		case <-timer.C:
			t.Fatal("timed out waiting for nested-watch evidence")
		}
	}
}

// Exceed both the 75 ms quiet edge and the 500 ms maximum burst delay. Reset
// the quiet interval for late signals so earlier top-level events cannot
// accidentally reconcile the later independent nested write.
func nestedWatchWaitQuiet(t *testing.T, values <-chan LocalMarkdownWatchEvidence) {
	t.Helper()
	quiet := time.NewTimer(750 * time.Millisecond)
	defer quiet.Stop()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case value := <-values:
			if value.FailureCode != "" {
				t.Fatalf("unexpected watcher failure while settling=%+v", value)
			}
			if !quiet.Stop() {
				select {
				case <-quiet.C:
				default:
				}
			}
			quiet.Reset(750 * time.Millisecond)
		case <-quiet.C:
			return
		case <-deadline.C:
			t.Fatal("nested-watch signals did not settle")
		}
	}
}

func nestedWatchWaitLeafWrite(t *testing.T, witness *fsnotify.Watcher, path string) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event, ok := <-witness.Events:
			if !ok {
				t.Fatal("independent leaf filesystem witness closed")
			}
			if event.Name == path && event.Has(fsnotify.Write) {
				return
			}
		case err, ok := <-witness.Errors:
			if !ok {
				t.Fatal("independent leaf filesystem witness error channel closed")
			}
			t.Fatalf("independent leaf filesystem witness failed: %v", err)
		case <-timer.C:
			t.Fatal("independent leaf filesystem witness did not observe the delivered Write")
		}
	}
}

func nestedWatchWaitBody(t *testing.T, store *OperationsStore, bindingID, remoteID, sourceID, body string) bool {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		state, _, err := store.Load()
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range state.CapabilityInbox {
			if event.BindingID != bindingID || event.RemoteID != remoteID {
				continue
			}
			var change RemoteChange
			if err := json.Unmarshal(event.Payload, &change); err != nil {
				t.Fatal(err)
			}
			if change.Source.ID == sourceID && change.Source.Body == body {
				return true
			}
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			return false
		}
	}
}

func nestedWatchAssertBody(t *testing.T, store *OperationsStore, bindingID, remoteID string, source Source, body string, totalInbox int) {
	t.Helper()
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.CapabilityInbox) != totalInbox {
		t.Fatalf("durable inbox count=%d want=%d", len(state.CapabilityInbox), totalInbox)
	}
	matches := 0
	for _, event := range state.CapabilityInbox {
		if event.BindingID != bindingID || event.RemoteID != remoteID {
			continue
		}
		var change RemoteChange
		if err := json.Unmarshal(event.Payload, &change); err != nil {
			t.Fatal(err)
		}
		if change.Source.Body != body {
			continue
		}
		matches++
		if event.Capability != CollaborationCapability || event.Deletion != nil || change.RemoteID != remoteID || change.RemoteRevision != event.RemoteRevision || change.Source.Revision != event.RemoteRevision || change.Source.Kind != source.Kind || change.Source.ID != source.ID || change.Source.Target != source.Target || change.Source.Visibility != source.Visibility || change.Source.Tombstone || change.Source.Provenance.Provider != LocalMarkdownProvider || change.Source.Provenance.RemoteID != remoteID {
			t.Fatal("durable nested edit lost its exact source, binding, revision or provenance identity")
		}
	}
	if matches != 1 {
		t.Fatalf("exact durable body matches=%d want=1", matches)
	}
}

func TestLocalMarkdownNestedWatcherCreatedDirectorySaveBurstAndLaterEdit(t *testing.T) {
	store, adapter, binding, result, source := nestedWatchSingleRuntime(t, "nested-watch-create-burst")
	evidence, dropped := nestedWatchStartObserved(t, store, adapter, binding.ID, 1)
	path := filepath.Join(adapter.Root(), "comments", "created-after-start", "deep", "saved.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(adapter.Root(), "comments", result.RemoteID+".md"), path); err != nil {
		t.Fatal(err)
	}
	const firstBody = "Created directory and immediate save."
	nestedWatchRewriteBody(t, path, firstBody)
	if !nestedWatchWaitBody(t, store, binding.ID, result.RemoteID, source.ID, firstBody) {
		t.Fatal("creation/save burst did not reach the ordinary durable inbox")
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, firstBody, 2)
	nestedWatchWaitQuiet(t, evidence)

	witness := nestedWatchLeafWitness(t, filepath.Dir(path))
	const secondBody = "Independent edit after creation/save events settled."
	nestedWatchRewriteBody(t, path, secondBody)
	nestedWatchWaitLeafWrite(t, witness, path)
	if !nestedWatchWaitBody(t, store, binding.ID, result.RemoteID, source.ID, secondBody) {
		t.Fatal("newly created deep directory lost later independent edit coverage")
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, secondBody, 3)
	nestedWatchWaitQuiet(t, evidence)
	beforeReplay := nestedWatchStateBytes(t, store, adapter)
	nestedWatchRewriteBody(t, path, secondBody)
	nestedWatchWaitLeafWrite(t, witness, path)
	replay := nestedWatchWaitEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool { return value.Cause == "filesystem" })
	if replay.Added != 0 {
		t.Fatalf("byte-identical save duplicated logical events=%+v", replay)
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, secondBody, 3)
	if got := nestedWatchStateBytes(t, store, adapter); !bytes.Equal(got.index, beforeReplay.index) {
		t.Fatal("byte-identical save changed the durable file index/cursor")
	}
	if dropped.Load() {
		t.Fatal("creation/save test dropped watcher evidence")
	}
}

func TestLocalMarkdownNestedWatcherIntactSubtreeMoveRetainsLaterCoverage(t *testing.T) {
	store, adapter, binding, result, source := nestedWatchSingleRuntime(t, "nested-watch-subtree-move")
	oldArchive := filepath.Join(adapter.Root(), "comments", "archive")
	oldPath := filepath.Join(oldArchive, "deep", "preserved.md")
	if err := os.MkdirAll(filepath.Dir(oldPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(adapter.Root(), "comments", result.RemoteID+".md"), oldPath); err != nil {
		t.Fatal(err)
	}
	evidence, dropped := nestedWatchStartObserved(t, store, adapter, binding.ID, 1)
	beforeMove := nestedWatchStateBytes(t, store, adapter)
	newArchive := filepath.Join(adapter.Root(), "comments", "renamed-archive")
	if err := os.Rename(oldArchive, newArchive); err != nil {
		t.Fatal(err)
	}
	move := nestedWatchWaitEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool { return value.Cause == "filesystem" })
	if move.Added != 0 {
		t.Fatalf("intact subtree move changed logical content=%+v", move)
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, source.Body, 1)
	newPath := filepath.Join(newArchive, "deep", "preserved.md")
	afterMove := nestedWatchStateBytes(t, store, adapter)
	if bytes.Equal(beforeMove.index, afterMove.index) {
		t.Fatal("subtree move did not update the existing artifact's indexed location")
	}
	nestedWatchWaitQuiet(t, evidence)
	witness := nestedWatchLeafWitness(t, filepath.Dir(newPath))
	const body = "Edited independently after intact subtree relocation."
	nestedWatchRewriteBody(t, newPath, body)
	nestedWatchWaitLeafWrite(t, witness, newPath)
	if !nestedWatchWaitBody(t, store, binding.ID, result.RemoteID, source.ID, body) {
		t.Fatal("relocated subtree lost later independent edit coverage")
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, body, 2)
	if dropped.Load() {
		t.Fatal("subtree move test dropped watcher evidence")
	}
}

func TestLocalMarkdownNestedWatcherSamePathDirectoryReplacementUsesCurrentInode(t *testing.T) {
	store, adapter, binding, result, source := nestedWatchSingleRuntime(t, "nested-watch-replacement")
	leaf := filepath.Join(adapter.Root(), "comments", "replaceable")
	if err := os.Mkdir(leaf, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(leaf, "stable.md")
	if err := os.Rename(filepath.Join(adapter.Root(), "comments", result.RemoteID+".md"), path); err != nil {
		t.Fatal(err)
	}
	oldInfo, err := os.Stat(leaf)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	evidence, dropped := nestedWatchStartObserved(t, store, adapter, binding.ID, 1)
	held := filepath.Join(t.TempDir(), "held-original-directory")
	if err := os.Rename(leaf, held); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(leaf, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	newInfo, err := os.Stat(leaf)
	if err != nil || os.SameFile(oldInfo, newInfo) {
		t.Fatalf("replacement did not deliver a distinct directory identity: %v", err)
	}
	replaced := nestedWatchWaitEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool { return value.Cause == "filesystem" })
	if replaced.Added != 0 {
		t.Fatalf("intact directory replacement changed logical content=%+v", replaced)
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, source.Body, 1)
	nestedWatchWaitQuiet(t, evidence)
	witness := nestedWatchLeafWitness(t, leaf)
	const body = "Independent write to the current replacement inode."
	nestedWatchRewriteBody(t, path, body)
	nestedWatchWaitLeafWrite(t, witness, path)
	if !nestedWatchWaitBody(t, store, binding.ID, result.RemoteID, source.ID, body) {
		t.Fatal("current replacement-file Write did not reach the durable inbox before Close")
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, body, 2)
	heldPath := filepath.Join(held, "stable.md")
	if heldBytes, err := os.ReadFile(heldPath); err != nil || !bytes.Equal(heldBytes, original) {
		t.Fatalf("replacement changed the original held artifact: %v", err)
	}
	nestedWatchWaitQuiet(t, evidence)
	beforeHeldWrite := nestedWatchStateBytes(t, store, adapter)
	heldWitness := nestedWatchLeafWitness(t, held)
	// This deliberate owned-fixture write follows the original-byte canary
	// check. A retired hidden descriptor must not turn it into product work.
	nestedWatchRewriteBody(t, heldPath, "Deliberate held-old-file write outside managed scope.")
	nestedWatchWaitLeafWrite(t, heldWitness, heldPath)
	select {
	case value := <-evidence:
		t.Fatalf("held old-file Write triggered product reconciliation=%+v", value)
	case <-time.After(750 * time.Millisecond):
	}
	afterHeldWrite := nestedWatchStateBytes(t, store, adapter)
	if !bytes.Equal(beforeHeldWrite.index, afterHeldWrite.index) || !bytes.Equal(beforeHeldWrite.operations, afterHeldWrite.operations) {
		t.Fatal("held old-file Write changed durable collaboration bytes")
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, body, 2)
	if dropped.Load() {
		t.Fatal("replacement test dropped watcher evidence")
	}
}

func TestLocalMarkdownNestedWatchSetPrunesDirectoriesAndExcludesUnrelatedScope(t *testing.T) {
	_, adapter, _, _, _ := nestedWatchSingleRuntime(t, "nested-watch-prune")
	archive := filepath.Join(adapter.Root(), "comments", "archive")
	leaf := filepath.Join(archive, "deep")
	if err := os.MkdirAll(leaf, 0o700); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(adapter.Root(), "unrelated", "deep")
	if err := os.MkdirAll(unrelated, 0o700); err != nil {
		t.Fatal(err)
	}
	filesystem, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	set := newLocalMarkdownWatchSet(filesystem)
	t.Cleanup(set.close)
	if err := set.sync(adapter.Root()); err != nil {
		t.Fatal(err)
	}
	nestedWatchAssertDirectories(t, set, []string{adapter.Root(), filepath.Join(adapter.Root(), "notes"), filepath.Join(adapter.Root(), "comments"), archive, leaf})
	if err := os.Rename(archive, filepath.Join(t.TempDir(), "retired-subtree")); err != nil {
		t.Fatal(err)
	}
	if err := set.sync(adapter.Root()); err != nil {
		t.Fatal(err)
	}
	nestedWatchAssertDirectories(t, set, []string{adapter.Root(), filepath.Join(adapter.Root(), "notes"), filepath.Join(adapter.Root(), "comments")})
	if err := os.MkdirAll(leaf, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := set.sync(adapter.Root()); err != nil {
		t.Fatal(err)
	}
	nestedWatchAssertDirectories(t, set, []string{adapter.Root(), filepath.Join(adapter.Root(), "notes"), filepath.Join(adapter.Root(), "comments"), archive, leaf})
}

func TestLocalMarkdownNestedWatchGenerationStableThenLostBackendRetires(t *testing.T) {
	set, adapter, leaf, path := nestedWatchGenerationFixture(t, "nested-generation-lost-backend")
	original := set.watcher
	for i := 0; i < 3; i++ {
		if err := set.sync(adapter.Root()); err != nil {
			t.Fatal(err)
		}
		if set.watcher != original {
			t.Fatal("unchanged real directory tree replaced its watcher generation")
		}
	}
	if err := original.Remove(leaf); err != nil {
		t.Fatal(err)
	}
	if err := set.sync(adapter.Root()); err != nil {
		t.Fatal(err)
	}
	if set.watcher == original {
		t.Fatal("lost explicit backend coverage did not replace the generation")
	}
	nestedWatchAssertBackendClosed(t, original, adapter.Root())
	nestedWatchAssertDirectories(t, set, nestedWatchGenerationDirectories(adapter, leaf))
	nestedWatchRewriteBody(t, path, "Current-file Write after lost-backend generation handoff.")
	nestedWatchWaitLeafWrite(t, set.watcher, path)
	current := set.watcher
	set.close()
	nestedWatchAssertBackendClosed(t, current, adapter.Root())
}

func TestLocalMarkdownNestedWatchGenerationReplacementRetiresOldBackend(t *testing.T) {
	set, adapter, leaf, path := nestedWatchGenerationFixture(t, "nested-generation-replacement")
	original := set.watcher
	held := filepath.Join(t.TempDir(), "held-generation-directory")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(leaf, held); err != nil {
		t.Fatal(err)
	}
	nestedWatchWaitAncestorRename(t, original, leaf, held)
	if err := os.Mkdir(leaf, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := set.sync(adapter.Root()); err != nil {
		t.Fatal(err)
	}
	if set.watcher == original {
		t.Fatal("distinct directory identity did not replace the backend generation")
	}
	nestedWatchAssertBackendClosed(t, original, adapter.Root())
	nestedWatchAssertDirectories(t, set, nestedWatchGenerationDirectories(adapter, leaf))
	nestedWatchRewriteBody(t, path, "Current-file Write after directory-identity handoff.")
	nestedWatchWaitLeafWrite(t, set.watcher, path)
}

func TestLocalMarkdownNestedWatchGenerationFailureClosesCandidateAndRetainsRepairCoverage(t *testing.T) {
	for _, failure := range []string{"factory-open-candidate-error", "candidate-preflight-symlink"} {
		t.Run(failure, func(t *testing.T) {
			set, adapter, leaf, path := nestedWatchGenerationFixture(t, "nested-generation-failure-"+failure)
			original := set.watcher
			priorLeaf := set.directories[leaf]
			priorCount := len(set.directories)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			held := filepath.Join(t.TempDir(), "held-failure-directory")
			if err := os.Rename(leaf, held); err != nil {
				t.Fatal(err)
			}
			nestedWatchWaitAncestorRename(t, original, leaf, held)
			if err := os.Mkdir(leaf, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			outside := t.TempDir()
			unsafe := filepath.Join(adapter.Root(), "comments", "candidate-unsafe-link")
			var candidate *fsnotify.Watcher
			var setupErr error
			set.newWatcher = func() (*fsnotify.Watcher, error) {
				created, err := fsnotify.NewWatcher()
				if err != nil {
					setupErr = err
					return nil, err
				}
				candidate = created
				if failure == "factory-open-candidate-error" {
					return created, errors.New("private-factory-error-canary")
				}
				// Outer preflight already passed. This actual filesystem fault
				// must refuse candidate preparation and close the open candidate.
				if err := os.Symlink(outside, unsafe); err != nil {
					setupErr = err
					return created, err
				}
				return created, nil
			}
			err = set.sync(adapter.Root())
			if setupErr != nil {
				t.Fatalf("controlled candidate failure was not delivered: %v", setupErr)
			}
			if err == nil || candidate == nil || set.watcher != original {
				t.Fatal("failed candidate was not refused while retaining the predecessor")
			}
			if strings.Contains(err.Error(), "private-factory-error-canary") || strings.Contains(err.Error(), outside) {
				t.Fatal("candidate failure echoed private fault details")
			}
			if len(set.directories) != priorCount || !os.SameFile(set.directories[leaf], priorLeaf) {
				t.Fatal("failed preparation changed the predecessor's directory records")
			}
			nestedWatchAssertBackendClosed(t, candidate, adapter.Root())
			for _, ancestor := range []string{adapter.Root(), filepath.Join(adapter.Root(), "notes"), filepath.Join(adapter.Root(), "comments")} {
				found := false
				for _, watched := range original.WatchList() {
					found = found || watched == ancestor
				}
				if !found {
					t.Fatal("failed preparation lost predecessor ancestor repair registration")
				}
			}
			if failure == "candidate-preflight-symlink" {
				if err := os.Remove(unsafe); err != nil {
					t.Fatal(err)
				}
			}
			// An exact new filename separates this ordinary watched-ancestor
			// repair signal from earlier queued replacement notifications.
			signal := filepath.Join(adapter.Root(), "comments", "delivered-ancestor-repair.md")
			if err := os.WriteFile(signal, []byte("ordinary unmanaged repair signal"), 0o600); err != nil {
				t.Fatal(err)
			}
			nestedWatchWaitDirectorySignal(t, original, signal)
			set.newWatcher = fsnotify.NewWatcher
			if err := set.sync(adapter.Root()); err != nil {
				t.Fatal(err)
			}
			if set.watcher == original {
				t.Fatal("repaired preparation did not adopt a fresh generation")
			}
			nestedWatchAssertBackendClosed(t, original, adapter.Root())
			nestedWatchAssertBackendClosed(t, candidate, adapter.Root())
			nestedWatchAssertDirectories(t, set, nestedWatchGenerationDirectories(adapter, leaf))
			nestedWatchRewriteBody(t, path, "Current-file Write after controlled preparation failure and repair.")
			nestedWatchWaitLeafWrite(t, set.watcher, path)
		})
	}
}

func TestLocalMarkdownNestedWatcherSymlinkStartupRefusesAndRepairRecovers(t *testing.T) {
	store, adapter, binding, result, source := nestedWatchSingleRuntime(t, "nested-watch-symlink")
	outside := t.TempDir()
	outsidePath := filepath.Join(outside, "outside-canary.md")
	const outsideBody = "Outside namespace canary must remain unchanged."
	if err := os.WriteFile(outsidePath, []byte(outsideBody), 0o600); err != nil {
		t.Fatal(err)
	}
	unsafe := filepath.Join(adapter.Root(), "comments", "unsafe-link")
	if err := os.Symlink(outside, unsafe); err != nil {
		t.Fatal(err)
	}
	before := nestedWatchStateBytes(t, store, adapter)
	filesystem, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	set := newLocalMarkdownWatchSet(filesystem)
	if err := set.sync(adapter.Root()); err == nil {
		set.close()
		t.Fatal("unsafe managed directory discovery succeeded")
	}
	if len(set.directories) != 0 || len(set.watcher.WatchList()) != 0 {
		set.close()
		t.Fatal("unsafe preflight registered an explicit directory before refusing")
	}
	set.close()
	watcher, err := StartLocalMarkdownWatcher(context.Background(), store, binding.ID, adapter, nil)
	if err == nil || watcher != nil {
		if watcher != nil {
			watcher.Close()
		}
		t.Fatal("symlink-containing managed scope started a healthy watcher")
	}
	if strings.Contains(err.Error(), outside) || strings.Contains(err.Error(), outsideBody) {
		t.Fatal("symlink startup refusal disclosed outside content or path")
	}
	after := nestedWatchStateBytes(t, store, adapter)
	if !bytes.Equal(before.index, after.index) || !bytes.Equal(before.operations, after.operations) {
		t.Fatal("refused unsafe startup changed durable index or operations bytes")
	}
	if err := os.Remove(unsafe); err != nil {
		t.Fatal(err)
	}
	evidence, dropped := nestedWatchStartObserved(t, store, adapter, binding.ID, 1)
	path := filepath.Join(adapter.Root(), "comments", result.RemoteID+".md")
	const body = "Ordinary edit after unsafe scope repair."
	nestedWatchRewriteBody(t, path, body)
	if !nestedWatchWaitBody(t, store, binding.ID, result.RemoteID, source.ID, body) {
		t.Fatal("repair did not restore ordinary background import")
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, body, 2)
	nestedWatchWaitQuiet(t, evidence)
	if got, err := os.ReadFile(outsidePath); err != nil || string(got) != outsideBody {
		t.Fatalf("outside canary changed after repair: %v", err)
	}
	if dropped.Load() {
		t.Fatal("repair test dropped watcher evidence")
	}
}

func TestLocalMarkdownNestedWatcherUnrelatedDeepEditDoesNotReconcile(t *testing.T) {
	store, adapter, binding, result, source := nestedWatchSingleRuntime(t, "nested-watch-unrelated")
	unrelated := filepath.Join(adapter.Root(), "unrelated", "deep")
	if err := os.MkdirAll(unrelated, 0o700); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(adapter.Root(), "comments", result.RemoteID+".md"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(unrelated, "managed-looking.md")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	evidence, dropped := nestedWatchStartObserved(t, store, adapter, binding.ID, 1)
	nestedWatchWaitQuiet(t, evidence)
	before := nestedWatchStateBytes(t, store, adapter)
	witness := nestedWatchLeafWitness(t, unrelated)
	nestedWatchRewriteBody(t, path, "Outside managed namespace edit.")
	nestedWatchWaitLeafWrite(t, witness, path)
	select {
	case value := <-evidence:
		t.Fatalf("unrelated deep edit triggered product reconciliation=%+v", value)
	case <-time.After(750 * time.Millisecond):
	}
	after := nestedWatchStateBytes(t, store, adapter)
	if !bytes.Equal(before.index, after.index) || !bytes.Equal(before.operations, after.operations) {
		t.Fatal("unrelated deep edit changed durable collaboration state")
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, source.Body, 1)
	if dropped.Load() {
		t.Fatal("unrelated-scope test dropped watcher evidence")
	}
}

func TestLocalMarkdownNestedWatcherRuntimeSymlinkRefusesAndRepairsWithoutRestart(t *testing.T) {
	store, adapter, binding, result, source := nestedWatchSingleRuntime(t, "nested-watch-runtime-symlink")
	leaf := filepath.Join(adapter.Root(), "comments", "archive", "deep")
	if err := os.MkdirAll(leaf, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(leaf, "preserved.md")
	if err := os.Rename(filepath.Join(adapter.Root(), "comments", result.RemoteID+".md"), path); err != nil {
		t.Fatal(err)
	}
	evidence, dropped := nestedWatchStartObserved(t, store, adapter, binding.ID, 1)
	nestedWatchWaitQuiet(t, evidence)
	witness := nestedWatchLeafWitness(t, leaf)
	outside := t.TempDir()
	outsidePath := filepath.Join(outside, "outside-canary.md")
	const outsideBody = "Outside runtime-symlink canary remains untouched."
	if err := os.WriteFile(outsidePath, []byte(outsideBody), 0o600); err != nil {
		t.Fatal(err)
	}
	beforeFault := nestedWatchStateBytes(t, store, adapter)
	unsafe := filepath.Join(leaf, "unsafe-nested-link")
	if err := os.Symlink(outside, unsafe); err != nil {
		t.Fatal(err)
	}
	failure := nestedWatchWaitExpectedFailure(t, evidence, "pull_failed")
	if failure.Cause != "filesystem" || failure.Added != 0 || failure.Reconciliations != 1 {
		t.Fatalf("runtime unsafe scope did not refuse at the ordinary typed pull=%+v", failure)
	}
	afterFault := nestedWatchStateBytes(t, store, adapter)
	if !bytes.Equal(beforeFault.index, afterFault.index) || !bytes.Equal(beforeFault.operations, afterFault.operations) {
		t.Fatal("runtime symlink refusal changed durable index or operations bytes")
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, source.Body, 1)
	if got, err := os.ReadFile(outsidePath); err != nil || string(got) != outsideBody {
		t.Fatalf("runtime symlink refusal changed outside canary: %v", err)
	}

	if err := os.Remove(unsafe); err != nil {
		t.Fatal(err)
	}
	// Some backends do not deliver a removed symlink's notification. A normal
	// write in the already managed leaf must repair the same running watcher.
	const body = "Exact nested edit after runtime symlink repair without restart."
	nestedWatchRewriteBody(t, path, body)
	nestedWatchWaitLeafWrite(t, witness, path)
	if !nestedWatchWaitBody(t, store, binding.ID, result.RemoteID, source.ID, body) {
		t.Fatal("same running watcher did not recover after nested symlink repair")
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, body, 2)
	nestedWatchWaitExpectedRecovery(t, evidence, "pull_failed")
	if got, err := os.ReadFile(outsidePath); err != nil || string(got) != outsideBody {
		t.Fatalf("runtime symlink repair changed outside canary: %v", err)
	}
	if dropped.Load() {
		t.Fatal("runtime symlink test dropped watcher evidence")
	}
}

func TestLocalMarkdownNestedWatcherEmptyDirectoryBudgetCountsRootsAndRefusesBeforeImport(t *testing.T) {
	if localMarkdownWatchDirectoryLimit != 256 {
		t.Fatalf("accepted explicit directory ceiling changed: %d", localMarkdownWatchDirectoryLimit)
	}
	for _, directories := range []int{253, 254} {
		t.Run(fmt.Sprintf("managed-empty-directories-%d", directories), func(t *testing.T) {
			store, adapter, binding, result, source := nestedWatchSingleRuntime(t, fmt.Sprintf("nested-watch-budget-%d", directories))
			for i := 0; i < directories; i++ {
				if err := os.Mkdir(filepath.Join(adapter.Root(), "notes", fmt.Sprintf("empty-%03d", i)), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			before := nestedWatchStateBytes(t, store, adapter)
			if directories == 253 {
				filesystem, err := fsnotify.NewWatcher()
				if err != nil {
					t.Fatal(err)
				}
				set := newLocalMarkdownWatchSet(filesystem)
				t.Cleanup(set.close)
				if err := set.sync(adapter.Root()); err != nil {
					t.Fatal(err)
				}
				if len(set.directories) != 256 {
					t.Fatalf("boundary explicit registrations=%d want=256", len(set.directories))
				}
				set.close()
				// Do not double the backend descriptor demand merely to assert
				// the helper's explicit set and the production startup separately.
				_, dropped := nestedWatchStartObserved(t, store, adapter, binding.ID, 1)
				nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, source.Body, 1)
				if dropped.Load() {
					t.Fatal("boundary test dropped watcher evidence")
				}
				return
			}
			watcher, err := StartLocalMarkdownWatcher(context.Background(), store, binding.ID, adapter, nil)
			if err == nil || watcher != nil {
				if watcher != nil {
					watcher.Close()
				}
				t.Fatal("257-directory startup did not refuse before initial import")
			}
			if strings.Contains(err.Error(), adapter.Root()) || strings.Contains(err.Error(), "empty-253") {
				t.Fatal("directory budget refusal disclosed fixture paths")
			}
			after := nestedWatchStateBytes(t, store, adapter)
			if !bytes.Equal(before.index, after.index) || !bytes.Equal(before.operations, after.operations) {
				t.Fatal("over-budget startup changed index or operations before initial import")
			}
			state, _, err := store.Load()
			if err != nil || len(state.CapabilityInbox) != 0 {
				t.Fatalf("over-budget startup imported content=%d err=%v", len(state.CapabilityInbox), err)
			}
		})
	}
}

func TestLocalMarkdownNestedWatcherRuntimeDirectoryOverflowRefusesAndRepairs(t *testing.T) {
	store, adapter, binding, result, source := nestedWatchSingleRuntime(t, "nested-watch-runtime-budget")
	evidence, dropped := nestedWatchStartObserved(t, store, adapter, binding.ID, 1)
	// Stage all 254 extra directories outside managed scope, then introduce
	// the whole subtree with one rename. Incremental mkdir inside the watched
	// scope could permit valid intermediate pulls on a slow backend.
	staged := filepath.Join(t.TempDir(), "staged-overflow")
	if err := os.Mkdir(staged, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 253; i++ {
		if err := os.Mkdir(filepath.Join(staged, fmt.Sprintf("empty-%03d", i)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	beforeOverflow := nestedWatchStateBytes(t, store, adapter)
	overflow := filepath.Join(adapter.Root(), "notes", "private-cap-marker")
	if err := os.Rename(staged, overflow); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(adapter.Root(), "comments", result.RemoteID+".md")
	const body = "Queued file edit must wait for repaired directory coverage."
	nestedWatchRewriteBody(t, path, body)
	failure := nestedWatchWaitExpectedFailure(t, evidence, "watch_rearm_failed")
	if failure.Added != 0 || failure.Reconciliations != 0 {
		t.Fatalf("over-budget runtime performed an import=%+v", failure)
	}
	encoded, err := json.Marshal(failure)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "private-cap-marker") || strings.Contains(string(encoded), adapter.Root()) || strings.Contains(string(encoded), body) {
		t.Fatal("runtime budget failure disclosed content or paths")
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, source.Body, 1)
	afterOverflow := nestedWatchStateBytes(t, store, adapter)
	if !bytes.Equal(beforeOverflow.index, afterOverflow.index) || !bytes.Equal(beforeOverflow.operations, afterOverflow.operations) {
		t.Fatal("refused runtime overflow changed durable index or operations bytes")
	}
	// Let every earlier overflow/body signal finish while the scope remains
	// invalid. Otherwise a queued earlier signal could reconcile only after
	// repair, falsely attributing recovery to the separately witnessed rename.
	nestedWatchWaitDegradedQuiet(t, evidence, dropped, "watch_rearm_failed")
	children, err := os.ReadDir(overflow)
	if err != nil || len(children) != 253 {
		t.Fatalf("over-budget subtree changed before repair: children=%d err=%v", len(children), err)
	}
	for _, child := range children {
		if !child.IsDir() || child.Type()&os.ModeSymlink != 0 {
			t.Fatal("over-budget subtree lost a real empty directory before repair")
		}
	}
	afterQuiet := nestedWatchStateBytes(t, store, adapter)
	if !bytes.Equal(beforeOverflow.index, afterQuiet.index) || !bytes.Equal(beforeOverflow.operations, afterQuiet.operations) {
		t.Fatal("degraded quiet phase changed durable index or operations bytes")
	}
	if dropped.Load() {
		t.Fatal("degraded quiet phase dropped watcher evidence before repair")
	}
	if err := os.Remove(filepath.Join(overflow, "empty-252")); err != nil {
		t.Fatal(err)
	}
	// The over-budget subtree was never registered. Removing its child cannot
	// promise a signal on the retained watch set; deliver a rename on the
	// already watched notes ancestor to re-evaluate the now valid subtree.
	ancestorWitness := nestedWatchLeafWitness(t, filepath.Join(adapter.Root(), "notes"))
	repaired := filepath.Join(adapter.Root(), "notes", "repaired-private-cap-marker")
	if err := os.Rename(overflow, repaired); err != nil {
		t.Fatal(err)
	}
	nestedWatchWaitAncestorRename(t, ancestorWitness, overflow, repaired)
	t.Log("Ordinary rename on watched notes ancestor delivered after repair to exactly 256 directories")
	if !nestedWatchWaitBody(t, store, binding.ID, result.RemoteID, source.ID, body) {
		t.Fatal("ordinary ancestor repair signal did not restore import at the exact directory ceiling")
	}
	nestedWatchAssertBody(t, store, binding.ID, result.RemoteID, source, body, 2)
	nestedWatchWaitExpectedRecovery(t, evidence, "watch_rearm_failed")
	if dropped.Load() {
		t.Fatal("runtime budget test dropped watcher evidence")
	}
}

func nestedWatchSingleRuntime(t *testing.T, id string) (*OperationsStore, *LocalMarkdownAdapter, Binding, CapabilityPushResult, Source) {
	t.Helper()
	store, adapter, binding, caps := localMarkdownRuntimeFixture(t)
	source := testCommentSource()
	source.ID = id
	source.Body = "Initial exact managed body."
	result := nestedWatchDeliver(t, store, adapter, binding, caps, source)
	return store, adapter, binding, result, source
}

func nestedWatchStartObserved(t *testing.T, store *OperationsStore, adapter *LocalMarkdownAdapter, bindingID string, initialCount int) (<-chan LocalMarkdownWatchEvidence, *atomic.Bool) {
	t.Helper()
	evidence := make(chan LocalMarkdownWatchEvidence, 512)
	dropped := &atomic.Bool{}
	watcher, err := StartLocalMarkdownWatcher(context.Background(), store, bindingID, adapter, func(value LocalMarkdownWatchEvidence) {
		select {
		case evidence <- value:
		default:
			dropped.Store(true)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(watcher.Close)
	initial := nestedWatchWaitEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool { return value.Cause == "initial" })
	if initial.Added != initialCount {
		t.Fatalf("initial import count=%d want=%d", initial.Added, initialCount)
	}
	return evidence, dropped
}

func nestedWatchLeafWitness(t *testing.T, leaf string) *fsnotify.Watcher {
	t.Helper()
	witness, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = witness.Close() })
	if err := witness.Add(leaf); err != nil {
		t.Fatal(err)
	}
	return witness
}

func nestedWatchGenerationFixture(t *testing.T, id string) (*localMarkdownWatchSet, *LocalMarkdownAdapter, string, string) {
	t.Helper()
	_, adapter, _, result, _ := nestedWatchSingleRuntime(t, id)
	leaf := filepath.Join(adapter.Root(), "comments", "generation-leaf")
	if err := os.Mkdir(leaf, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(leaf, "stable.md")
	if err := os.Rename(filepath.Join(adapter.Root(), "comments", result.RemoteID+".md"), path); err != nil {
		t.Fatal(err)
	}
	filesystem, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	set := newLocalMarkdownWatchSet(filesystem)
	t.Cleanup(set.close)
	if err := set.sync(adapter.Root()); err != nil {
		t.Fatal(err)
	}
	return set, adapter, leaf, path
}

func nestedWatchGenerationDirectories(adapter *LocalMarkdownAdapter, leaf string) []string {
	return []string{adapter.Root(), filepath.Join(adapter.Root(), "notes"), filepath.Join(adapter.Root(), "comments"), leaf}
}

func nestedWatchAssertBackendClosed(t *testing.T, watcher *fsnotify.Watcher, root string) {
	t.Helper()
	if err := watcher.Add(root); !errors.Is(err, fsnotify.ErrClosed) || len(watcher.WatchList()) != 0 {
		t.Fatal("retired or failed backend was not closed")
	}
	nestedWatchAssertBackendChannelsClosed(t, watcher)
}

func nestedWatchWaitDirectorySignal(t *testing.T, watcher *fsnotify.Watcher, path string) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event, ok := <-watcher.Events:
			if !ok {
				t.Fatal("predecessor closed before ordinary ancestor repair signal")
			}
			if event.Name == path && (event.Has(fsnotify.Create) || event.Has(fsnotify.Write)) {
				return
			}
		case _, ok := <-watcher.Errors:
			if !ok {
				t.Fatal("predecessor error channel closed before repair")
			}
			t.Fatal("predecessor failed before ordinary ancestor repair signal")
		case <-timer.C:
			t.Fatal("ordinary ancestor repair signal was not delivered to retained predecessor")
		}
	}
}

func nestedWatchWaitAncestorRename(t *testing.T, witness *fsnotify.Watcher, oldPath, newPath string) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event, ok := <-witness.Events:
			if !ok {
				t.Fatal("independent ancestor filesystem witness closed")
			}
			if event.Name == oldPath && event.Has(fsnotify.Rename) || event.Name == newPath && event.Has(fsnotify.Create) {
				return
			}
		case err, ok := <-witness.Errors:
			if !ok {
				t.Fatal("independent ancestor filesystem witness error channel closed")
			}
			t.Fatalf("independent ancestor filesystem witness failed: %v", err)
		case <-timer.C:
			t.Fatal("ordinary repair rename did not notify the watched ancestor")
		}
	}
}

func nestedWatchWaitExpectedFailure(t *testing.T, values <-chan LocalMarkdownWatchEvidence, code string) LocalMarkdownWatchEvidence {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case value := <-values:
			if value.FailureCode == code {
				return value
			}
			if value.FailureCode != "" {
				t.Fatalf("unexpected failure code=%s want=%s", value.FailureCode, code)
			}
		case <-timer.C:
			t.Fatalf("expected fixed failure code=%s was not delivered", code)
		}
	}
}

func nestedWatchWaitDegradedQuiet(t *testing.T, values <-chan LocalMarkdownWatchEvidence, dropped *atomic.Bool, code string) {
	t.Helper()
	quiet := time.NewTimer(750 * time.Millisecond)
	defer quiet.Stop()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	acceptRefusal := func(value LocalMarkdownWatchEvidence) {
		if value.Cause != "filesystem" || value.FailureCode != code || value.Reconciliations != 0 || value.Added != 0 {
			t.Fatalf("invalid callback while unchanged overflow should remain degraded=%+v", value)
		}
		if !quiet.Stop() {
			select {
			case <-quiet.C:
			default:
			}
		}
		quiet.Reset(750 * time.Millisecond)
	}
	for {
		if dropped.Load() {
			t.Fatal("degraded quiet phase dropped watcher evidence")
		}
		select {
		case value := <-values:
			acceptRefusal(value)
		case <-quiet.C:
			if dropped.Load() {
				t.Fatal("degraded quiet phase dropped watcher evidence")
			}
			// Prefer draining a callback already queued at the quiet boundary
			// rather than allowing select's timer choice to hide it.
			select {
			case value := <-values:
				acceptRefusal(value)
			default:
				return
			}
		case <-deadline.C:
			t.Fatal("unchanged overflow callbacks did not reach a degraded quiet interval")
		}
	}
}

func nestedWatchWaitExpectedRecovery(t *testing.T, values <-chan LocalMarkdownWatchEvidence, precedingCode string) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case value := <-values:
			// Queued overflow evidence may precede the delivered repair signal.
			// Require an actual successful import callback, not an empty pull.
			if value.FailureCode == precedingCode {
				continue
			}
			if value.FailureCode != "" {
				t.Fatalf("unexpected recovery failure code=%s", value.FailureCode)
			}
			if value.Cause == "filesystem" && value.Added == 1 {
				return
			}
		case <-timer.C:
			t.Fatal("repair did not deliver a successful ordinary import callback")
		}
	}
}

func nestedWatchAssertDirectories(t *testing.T, set *localMarkdownWatchSet, expected []string) {
	t.Helper()
	filesystem := set.watcher
	if len(set.directories) != len(expected) || len(set.directories) > 256 || len(filesystem.WatchList()) != len(expected) {
		t.Fatalf("explicit directory count=%d actual=%d want=%d ceiling=256", len(set.directories), len(filesystem.WatchList()), len(expected))
	}
	listed := make(map[string]bool)
	for _, path := range filesystem.WatchList() {
		listed[path] = true
	}
	for _, path := range expected {
		old, ok := set.directories[path]
		current, err := os.Stat(path)
		if !ok || !listed[path] || err != nil || !current.IsDir() || !os.SameFile(old, current) {
			t.Fatal("explicit watch set did not match current real directory identities")
		}
	}
}

type nestedWatchDurableBytes struct {
	index      []byte
	operations []byte
}

func nestedWatchStateBytes(t *testing.T, store *OperationsStore, adapter *LocalMarkdownAdapter) nestedWatchDurableBytes {
	t.Helper()
	index, err := os.ReadFile(filepath.Join(adapter.Root(), ".commandem-collaboration-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	operations, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	return nestedWatchDurableBytes{index: index, operations: operations}
}

// nestedWatchAssertBackendChannelsClosed supplements the existing ErrClosed
// and empty-WatchList assertions. Call it after closing an owned retired,
// rejected, or final backend. It drains any queued notifications without
// exposing their paths or errors and requires both backend channels to close.
//
// This witnesses channel closure, not a whole-process goroutine census or
// completed descriptor teardown: kqueue readEvents closes its channels before
// the remaining deferred descriptor-close calls.
func nestedWatchAssertBackendChannelsClosed(t *testing.T, watcher *fsnotify.Watcher) {
	t.Helper()
	if watcher == nil {
		t.Fatal("owned backend missing from channel-closure witness")
	}
	events, failures := watcher.Events, watcher.Errors
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for events != nil || failures != nil {
		select {
		case _, ok := <-events:
			if !ok {
				events = nil
			}
		case _, ok := <-failures:
			if !ok {
				failures = nil
			}
		case <-deadline.C:
			t.Fatalf("owned backend channels did not close within witness bound: events_open=%t errors_open=%t", events != nil, failures != nil)
		}
	}
}

// The kind directory is directly watched even by the original non-recursive
// implementation. A separately settled notes edit proves the same product
// watcher is live before the independent current-file replacement write.
func TestLocalMarkdownWatcherDirectKindReplacementImportsCurrentFileBeforeClose(t *testing.T) {
	store, adapter, binding, caps := localMarkdownRuntimeFixture(t)
	comment := testCommentSource()
	comment.ID = "direct-kind-replacement-comment"
	comment.Body = "Initial direct-kind comment body."
	commentResult := nestedWatchDeliver(t, store, adapter, binding, caps, comment)
	note := testCommentSource()
	note.Kind = ArtifactNote
	note.ID = "direct-kind-replacement-note-canary"
	note.Body = "Initial independent notes canary."
	noteResult := nestedWatchDeliver(t, store, adapter, binding, caps, note)

	comments := filepath.Join(adapter.Root(), "comments")
	path := filepath.Join(comments, commentResult.RemoteID+".md")
	notePath := filepath.Join(adapter.Root(), "notes", noteResult.RemoteID+".md")
	oldDirectory, err := os.Stat(comments)
	if err != nil || !oldDirectory.IsDir() {
		t.Fatalf("original managed kind is not a real directory: %v", err)
	}
	oldFile, err := os.Stat(path)
	if err != nil || !oldFile.Mode().IsRegular() {
		t.Fatalf("original managed artifact is not a real file: %v", err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	evidence, dropped := nestedWatchStartObserved(t, store, adapter, binding.ID, 2)
	nestedWatchAssertBody(t, store, binding.ID, commentResult.RemoteID, comment, comment.Body, 2)
	nestedWatchAssertBody(t, store, binding.ID, noteResult.RemoteID, note, note.Body, 2)
	nestedWatchWaitQuiet(t, evidence)

	held := filepath.Join(t.TempDir(), "held-original-comments")
	if err := os.Rename(comments, held); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(comments, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	currentDirectory, err := os.Stat(comments)
	if err != nil || !currentDirectory.IsDir() || os.SameFile(oldDirectory, currentDirectory) {
		t.Fatalf("replacement did not deliver a distinct managed-directory identity: %v", err)
	}
	currentFile, err := os.Stat(path)
	if err != nil || !currentFile.Mode().IsRegular() || os.SameFile(oldFile, currentFile) {
		t.Fatalf("replacement did not deliver a distinct current-file identity: %v", err)
	}
	assertHeldOriginal := func() {
		t.Helper()
		heldDirectory, dirErr := os.Stat(held)
		heldFile, fileErr := os.Stat(filepath.Join(held, commentResult.RemoteID+".md"))
		heldBytes, readErr := os.ReadFile(filepath.Join(held, commentResult.RemoteID+".md"))
		if dirErr != nil || fileErr != nil || readErr != nil || !os.SameFile(oldDirectory, heldDirectory) || !os.SameFile(oldFile, heldFile) || !bytes.Equal(heldBytes, original) {
			t.Fatal("replacement or reconciliation changed held-original directory, file identity or exact bytes")
		}
	}
	assertHeldOriginal()
	replacement := nestedWatchWaitEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool { return value.Cause == "filesystem" })
	if replacement.Added != 0 {
		t.Fatalf("intact direct-kind replacement changed logical content=%+v", replacement)
	}
	nestedWatchWaitQuiet(t, evidence)
	nestedWatchAssertBody(t, store, binding.ID, commentResult.RemoteID, comment, comment.Body, 2)
	nestedWatchAssertBody(t, store, binding.ID, noteResult.RemoteID, note, note.Body, 2)
	assertHeldOriginal()

	notesWitness := nestedWatchLeafWitness(t, filepath.Join(adapter.Root(), "notes"))
	const canaryBody = "Separate top-level notes canary after direct-kind replacement."
	nestedWatchRewriteBody(t, notePath, canaryBody)
	nestedWatchWaitLeafWrite(t, notesWitness, notePath)
	canary := nestedWatchWaitEvidence(t, evidence, func(value LocalMarkdownWatchEvidence) bool {
		return value.Cause == "filesystem" && value.Added == 1
	})
	if canary.FailureCode != "" {
		t.Fatalf("separate notes canary failed=%+v", canary)
	}
	nestedWatchAssertBody(t, store, binding.ID, noteResult.RemoteID, note, canaryBody, 3)
	nestedWatchWaitQuiet(t, evidence)
	assertHeldOriginal()
	if dropped.Load() {
		t.Fatal("direct-kind fixture dropped watcher evidence before independent current-file edit")
	}

	currentWitness := nestedWatchLeafWitness(t, comments)
	const body = "Independent direct-kind current-file write preserves Unicode δ.\r\n"
	nestedWatchRewriteBody(t, path, body)
	nestedWatchWaitLeafWrite(t, currentWitness, path)
	t.Log("Distinct replacement directory/file and separate settled notes canary witnessed; independent current-file OS Write delivered before Close or manual pull")
	arrived := nestedWatchWaitBody(t, store, binding.ID, commentResult.RemoteID, comment.ID, body)
	assertHeldOriginal()
	if !arrived {
		t.Fatal("directly watched kind's current replacement-file Write was not imported before Close or manual pull")
	}
	nestedWatchAssertBody(t, store, binding.ID, commentResult.RemoteID, comment, body, 4)
	nestedWatchWaitQuiet(t, evidence)
	nestedWatchAssertBody(t, store, binding.ID, commentResult.RemoteID, comment, body, 4)
	assertHeldOriginal()
	if dropped.Load() {
		t.Fatal("direct-kind fixture dropped watcher evidence during independent current-file edit")
	}
}
