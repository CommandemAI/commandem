package collabsync

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func markdownRenameFixture(t *testing.T, vault bool) (*OperationsStore, *LocalMarkdownAdapter, Binding, Capabilities, [2]Source, [2]string) {
	t.Helper()
	var store *OperationsStore
	var adapter *LocalMarkdownAdapter
	var binding Binding
	var caps Capabilities
	if vault {
		var err error
		adapter, err = NewObsidianVaultAdapter(obsidianFixture(t))
		if err != nil {
			t.Fatal(err)
		}
		store, binding, caps = obsidianRuntimeStore(t, adapter)
	} else {
		store, adapter, binding, caps = localMarkdownRuntimeFixture(t)
	}
	first := testCommentSource()
	first.ID, first.Revision, first.Body = "rename-parent", "parent-r1", "Parent café\r\n---\nexact body."
	first.Attachments = []AttachmentRef{{ID: "rename-reference", Name: "evidence.txt", Digest: "sha256:rename-reference", SizeBytes: 19}}
	second := first
	second.ID, second.Revision, second.Body, second.ParentID = "rename-reply", "reply-r1", "Reply [[reference]] δ.", first.ID
	sources := [2]Source{first, second}
	var paths [2]string
	for i, source := range sources {
		operation := OperationCreate
		if i == 1 {
			operation = OperationReply
		}
		queued := enqueueObsidianFixtureSource(t, store, binding, caps, source, operation)
		deliverObsidianFixtureOperation(t, store, adapter, queued)
		paths[i] = filepath.Join(adapter.Root(), "comments", localMarkdownRemoteID(binding.ID, source.Kind, source.ID)+".md")
	}
	if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err != nil || len(added) != 2 {
		t.Fatalf("initial real pull events=%d err=%v", len(added), err)
	}
	return store, adapter, binding, caps, sources, paths
}

func TestLocalMarkdownRenameExchangePreservesIdentityAndLaterWrites(t *testing.T) {
	for _, vault := range []bool{false, true} {
		t.Run(map[bool]string{false: "directory", true: "obsidian_vault"}[vault], func(t *testing.T) {
			store, adapter, binding, caps, sources, paths := markdownRenameFixture(t, vault)
			firstBytes, err := os.ReadFile(paths[0])
			if err != nil {
				t.Fatal(err)
			}
			secondBytes, err := os.ReadFile(paths[1])
			if err != nil {
				t.Fatal(err)
			}
			stateBefore, _, err := store.Load()
			if err != nil {
				t.Fatal(err)
			}
			temporary := filepath.Join(adapter.Root(), "comments", "exchange.tmp")
			for _, move := range [][2]string{{paths[0], temporary}, {paths[1], paths[0]}, {temporary, paths[1]}} {
				if err := os.Rename(move[0], move[1]); err != nil {
					t.Fatal(err)
				}
			}
			if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err != nil || len(added) != 0 {
				t.Fatalf("intact filename exchange events=%d err=%v", len(added), err)
			}
			assertMarkdownIntegrityBytes(t, paths[0], secondBytes)
			assertMarkdownIntegrityBytes(t, paths[1], firstBytes)
			stateAfter, _, err := store.Load()
			checkpointID := capabilityCheckpointID(CollaborationCapability, binding.ID)
			beforeCheckpoint, afterCheckpoint := checkpointFor(stateBefore, checkpointID), checkpointFor(stateAfter, checkpointID)
			if err != nil || beforeCheckpoint.PullCursor != afterCheckpoint.PullCursor || beforeCheckpoint.PushCursor != afterCheckpoint.PushCursor ||
				!reflect.DeepEqual(stateAfter.CapabilityInbox, stateBefore.CapabilityInbox) || !reflect.DeepEqual(stateAfter.CapabilityOutbox, stateBefore.CapabilityOutbox) ||
				!reflect.DeepEqual(stateAfter.CapabilityTombstones, stateBefore.CapabilityTombstones) {
				t.Fatalf("rename changed logical shared runtime state: err=%v", err)
			}
			store = NewOperationsStore(store.Path(), nil)
			if vault {
				adapter, err = NewObsidianVaultAdapter(adapter.vaultRoot)
			} else {
				adapter, err = NewLocalMarkdownAdapter(adapter.Root())
			}
			if err != nil {
				t.Fatal(err)
			}
			if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err != nil || len(added) != 0 {
				t.Fatalf("reopened rename replay events=%d err=%v", len(added), err)
			}
			metadata, _, _, err := parseLocalMarkdown(firstBytes)
			if err != nil {
				t.Fatal(err)
			}
			sources[0].Body = "Externally edited parent λ.\r\n"
			edited, err := renderLocalMarkdown(metadata, sources[0].Body)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(paths[1], edited, 0o600); err != nil {
				t.Fatal(err)
			}
			pullObsidianFixtureSource(t, store, adapter, binding, sources[0])
			sources[1].Revision, sources[1].Body = "reply-r2", "Reviewed reply update π."
			deliverObsidianFixtureOperation(t, store, adapter, enqueueObsidianFixtureSource(t, store, binding, caps, sources[1], OperationEdit))
			pullObsidianFixtureSource(t, store, adapter, binding, sources[1])
			assertMarkdownIntegrityBytes(t, paths[1], edited)
			replyBytes, err := os.ReadFile(paths[0])
			if err != nil {
				t.Fatal(err)
			}
			reply, body, managed, err := parseLocalMarkdown(replyBytes)
			if err != nil || !managed || reply.SourceID != sources[1].ID || reply.ParentID != sources[0].ID || body != sources[1].Body || !reflect.DeepEqual(reply.Attachments, sources[1].Attachments) {
				t.Fatalf("reviewed write lost renamed reply identity/references: err=%v", err)
			}
			files, err := filepath.Glob(filepath.Join(adapter.Root(), "comments", "*.md"))
			if err != nil || len(files) != 2 {
				t.Fatalf("reviewed write created an extra filename: count=%d err=%v", len(files), err)
			}
			state, _, err := store.Load()
			if err != nil || len(state.CapabilityTombstones) != 0 {
				t.Fatalf("rename generated a tombstone: err=%v", err)
			}
		})
	}
}

func TestLocalMarkdownRenameReuseIndexedPathBeforeReviewedWrite(t *testing.T) {
	store, adapter, binding, caps, sources, paths := markdownRenameFixture(t, false)
	firstBytes, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(adapter.Root(), "comments", "intact-original-moved.md")
	if err := os.Rename(paths[0], moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(paths[1], paths[0]); err != nil {
		t.Fatal(err)
	}
	// The first adapter observation is a real reviewed push, not an earlier
	// pull that has already repaired the path index.
	sources[1].Revision, sources[1].Body = "reply-reused-r2", "Reviewed edit after indexed path reuse."
	deliverObsidianFixtureOperation(t, store, adapter, enqueueObsidianFixtureSource(t, store, binding, caps, sources[1], OperationEdit))
	pullObsidianFixtureSource(t, store, adapter, binding, sources[1])
	assertMarkdownIntegrityBytes(t, moved, firstBytes)
	if _, err := os.Stat(paths[1]); !os.IsNotExist(err) {
		t.Fatalf("reviewed write recreated old default filename: err=%v", err)
	}
	state, _, err := store.Load()
	if err != nil || len(state.CapabilityTombstones) != 0 {
		t.Fatalf("indexed path reuse created a tombstone: err=%v", err)
	}
}

func TestLocalMarkdownRenameDisplacementRefusesIdentityLoss(t *testing.T) {
	for _, mode := range []string{"overwritten_original", "unseen_identity", "missing_header", "cross_binding", "duplicate_identity"} {
		t.Run(mode, func(t *testing.T) {
			store, adapter, binding, caps, sources, paths := markdownRenameFixture(t, false)
			first, err := os.ReadFile(paths[0])
			if err != nil {
				t.Fatal(err)
			}
			second, err := os.ReadFile(paths[1])
			if err != nil {
				t.Fatal(err)
			}
			candidate := second
			switch mode {
			case "unseen_identity", "missing_header", "cross_binding":
				if err := os.Rename(paths[0], filepath.Join(adapter.Root(), "comments", "original-moved.md")); err != nil {
					t.Fatal(err)
				}
				metadata, body, _, err := parseLocalMarkdown(second)
				if err != nil {
					t.Fatal(err)
				}
				if mode == "unseen_identity" {
					metadata.SourceID = "unseen-replacement"
					metadata.RemoteID = localMarkdownRemoteID(binding.ID, metadata.Kind, metadata.SourceID)
				} else if mode == "cross_binding" {
					metadata.BindingID = "another-binding"
				}
				candidate, err = renderLocalMarkdown(metadata, body)
				if err != nil {
					t.Fatal(err)
				}
				if mode == "missing_header" {
					candidate = []byte("unsupported editor body")
				}
			case "overwritten_original":
				if err := os.Remove(paths[1]); err != nil {
					t.Fatal(err)
				}
			case "duplicate_identity":
				candidate = first
				if err := os.WriteFile(paths[1], first, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(paths[0], candidate, 0o600); err != nil {
				t.Fatal(err)
			}
			files, err := filepath.Glob(filepath.Join(adapter.Root(), "comments", "*.md"))
			if err != nil {
				t.Fatal(err)
			}
			artifactBytes := make(map[string][]byte, len(files))
			for _, path := range files {
				artifactBytes[path], err = os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
			}
			indexPath := filepath.Join(adapter.Root(), localMarkdownIndexName)
			indexBefore, err := os.ReadFile(indexPath)
			if err != nil {
				t.Fatal(err)
			}
			operationsBefore, err := os.ReadFile(store.Path())
			if err != nil {
				t.Fatal(err)
			}
			if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err == nil || len(added) != 0 {
				t.Errorf("identity-loss control accepted: events=%d err=%v", len(added), err)
			}
			for path, original := range artifactBytes {
				assertMarkdownIntegrityBytes(t, path, original)
			}
			assertMarkdownIntegrityBytes(t, indexPath, indexBefore)
			assertMarkdownIntegrityBytes(t, store.Path(), operationsBefore)
			sources[0].Revision, sources[0].Body = "refused-rename-r2", "Later reviewed edit must retain both files."
			queued := enqueueObsidianFixtureSource(t, store, binding, caps, sources[0], OperationEdit)
			if _, found, err := store.RunCapabilityPush(context.Background(), CollaborationCapability, queued.ID, adapter, RetryPolicy{}); err == nil || !found {
				t.Errorf("reviewed push accepted identity loss: found=%v err=%v", found, err)
			}
			for path, original := range artifactBytes {
				assertMarkdownIntegrityBytes(t, path, original)
			}
			assertMarkdownIntegrityBytes(t, indexPath, indexBefore)
			if mode == "unseen_identity" || mode == "missing_header" || mode == "cross_binding" {
				if err := os.Remove(filepath.Join(adapter.Root(), "comments", "original-moved.md")); err != nil {
					t.Fatal(err)
				}
			}
			for i, raw := range [2][]byte{first, second} {
				if err := os.WriteFile(paths[i], raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err != nil || len(added) != 0 {
				t.Fatalf("restored identities cannot recover: events=%d err=%v", len(added), err)
			}
		})
	}
}
