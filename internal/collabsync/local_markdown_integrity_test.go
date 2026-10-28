package collabsync

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func markdownIntegrityFixture(t *testing.T) (*OperationsStore, *LocalMarkdownAdapter, Binding, Capabilities, Source, string) {
	t.Helper()
	store, adapter, binding, caps := localMarkdownRuntimeFixture(t)
	source := testCommentSource()
	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	input := allowedPrivacyInput(source.Visibility)
	input.ProviderRetention = RetentionLocalFilesystem
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, input)
	if err != nil || !review.Allowed {
		t.Fatalf("review allowed=%v err=%v", review.Allowed, err)
	}
	if _, _, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, review, review.Digest); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(adapter.Root(), "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files=%v err=%v", files, err)
	}
	return store, adapter, binding, caps, source, files[0]
}

func TestLocalMarkdownUnknownMetadataRefusesPullAndWriteWithoutLoss(t *testing.T) {
	for _, nested := range []bool{false, true} {
		t.Run(map[bool]string{false: "top_level", true: "nested"}[nested], func(t *testing.T) {
			store, adapter, binding, caps, source, path := markdownIntegrityFixture(t)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			metadata, body, _, err := parseLocalMarkdown(raw)
			if err != nil {
				t.Fatal(err)
			}
			data, _ := json.Marshal(metadata)
			var object map[string]any
			if err := json.Unmarshal(data, &object); err != nil {
				t.Fatal(err)
			}
			destination := object
			if nested {
				destination = object["target"].(map[string]any)
			}
			destination["unknown_editor_metadata"] = "private-editor-value"
			data, _ = json.Marshal(object)
			edited := append(append(append([]byte("---\n"), data...), []byte("\n---\n")...), []byte(body)...)
			if err := os.WriteFile(path, edited, 0o600); err != nil {
				t.Fatal(err)
			}
			indexPath := filepath.Join(adapter.Root(), localMarkdownIndexName)
			indexBefore, _ := os.ReadFile(indexPath)
			operationsBefore, _ := os.ReadFile(store.path)
			_, err = store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter)
			if err == nil {
				t.Fatal("pull accepted unknown metadata that would be discarded")
			}
			for _, forbidden := range []string{"unknown_editor_metadata", "private-editor-value"} {
				if strings.Contains(err.Error(), forbidden) {
					t.Fatalf("diagnostic disclosed unsupported metadata: %v", err)
				}
			}
			assertMarkdownIntegrityBytes(t, path, edited)
			assertMarkdownIntegrityBytes(t, indexPath, indexBefore)
			assertMarkdownIntegrityBytes(t, store.path, operationsBefore)
			source.Revision = "r2"
			source.Body = "A reviewed later edit"
			preview, err := store.Preview(source, binding.ID, caps, OperationEdit)
			if err != nil {
				t.Fatal(err)
			}
			input := allowedPrivacyInput(source.Visibility)
			input.ProviderRetention = RetentionLocalFilesystem
			review, err := ReviewOutbound(preview, caps.EvidenceRevision, input)
			if err != nil || !review.Allowed {
				t.Fatalf("review=%v err=%v", review.Allowed, err)
			}
			if _, _, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, review, review.Digest); err != nil {
				t.Fatal(err)
			}
			if _, _, err := store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{}); err == nil {
				t.Fatal("write accepted unsupported metadata")
			}
			assertMarkdownIntegrityBytes(t, path, edited)
			assertMarkdownIntegrityBytes(t, indexPath, indexBefore)
		})
	}
}

func TestLocalMarkdownUnknownIndexRefusesRewrite(t *testing.T) {
	store, adapter, binding, _, _, _ := markdownIntegrityFixture(t)
	path := filepath.Join(adapter.Root(), localMarkdownIndexName)
	raw, _ := os.ReadFile(path)
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	object["unknown_editor_metadata"] = "private-editor-value"
	edited, _ := json.Marshal(object)
	if err := os.WriteFile(path, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err == nil {
		t.Fatal("unknown index field was silently dropped")
	}
	assertMarkdownIntegrityBytes(t, path, edited)
}

func TestLocalMarkdownCRLFHeaderPreservesBodyAndIdentity(t *testing.T) {
	store, adapter, binding, _, _, path := markdownIntegrityFixture(t)
	raw, _ := os.ReadFile(path)
	metadata, _, _, _ := parseLocalMarkdown(raw)
	framingOnly := bytes.ReplaceAll(raw[:bytes.Index(raw[4:], []byte("\n---\n"))+4+len("\n---\n")], []byte("\n"), []byte("\r\n"))
	_, originalBody, _, _ := parseLocalMarkdown(raw)
	framingOnly = append(framingOnly, []byte(originalBody)...)
	if err := os.WriteFile(path, framingOnly, 0o600); err != nil {
		t.Fatal(err)
	}
	if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err != nil || len(added) != 0 {
		t.Fatalf("header-only newline change produced an event: events=%d err=%v", len(added), err)
	}
	body := "Unicode café\r\nBody with mixed endings\n---\nnot metadata\r\n"
	data, _ := json.Marshal(metadata)
	edited := append(append(append([]byte("---\r\n"), data...), []byte("\r\n---\r\n")...), []byte(body)...)
	if err := os.WriteFile(path, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	_, gotBody, managed, err := parseLocalMarkdown(edited)
	if err != nil || !managed || gotBody != body {
		t.Fatalf("CRLF framing failed: managed=%v exactBody=%v err=%v", managed, gotBody == body, err)
	}
	added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter)
	if err != nil || len(added) != 1 || added[0].Change.Source.Tombstone || added[0].Change.Source.Body != body {
		t.Fatalf("CRLF edit treated as loss: events=%d err=%v", len(added), err)
	}
	assertMarkdownIntegrityBytes(t, path, edited)
}

func TestLocalMarkdownPresentTrackedFileCannotBecomeDeletion(t *testing.T) {
	for _, mode := range []string{"no_header", "yaml_rewrite", "other_binding", "other_identity"} {
		t.Run(mode, func(t *testing.T) {
			store, adapter, binding, _, _, path := markdownIntegrityFixture(t)
			original, _ := os.ReadFile(path)
			metadata, body, _, _ := parseLocalMarkdown(original)
			edited := []byte("private-editor-value")
			switch mode {
			case "yaml_rewrite":
				edited = []byte("---\nbinding_id: unsupported-editor-format\n---\nprivate-editor-value")
			case "other_binding":
				metadata.BindingID = "another-binding"
				edited, _ = renderLocalMarkdown(metadata, body)
			case "other_identity":
				metadata.SourceID = "another-artifact"
				metadata.RemoteID = localMarkdownRemoteID(binding.ID, metadata.Kind, metadata.SourceID)
				edited, _ = renderLocalMarkdown(metadata, body)
			}
			if err := os.WriteFile(path, edited, 0o600); err != nil {
				t.Fatal(err)
			}
			indexPath := filepath.Join(adapter.Root(), localMarkdownIndexName)
			indexBefore, _ := os.ReadFile(indexPath)
			operationsBefore, _ := os.ReadFile(store.path)
			if _, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err == nil {
				t.Fatal("present tracked artifact became a deletion or changed identity")
			}
			assertMarkdownIntegrityBytes(t, path, edited)
			assertMarkdownIntegrityBytes(t, indexPath, indexBefore)
			assertMarkdownIntegrityBytes(t, store.path, operationsBefore)
			if err := os.WriteFile(path, original, 0o600); err != nil {
				t.Fatal(err)
			}
			if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err != nil || len(added) != 0 {
				t.Fatalf("restored file cannot recover: events=%d err=%v", len(added), err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err != nil || len(added) != 1 || !added[0].Change.Source.Tombstone {
				t.Fatalf("actual deletion stopped working: events=%d err=%v", len(added), err)
			}
		})
	}
}

func assertMarkdownIntegrityBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("file bytes unexpectedly changed: %s err=%v", filepath.Base(path), err)
	}
}

// TestLocalMarkdownTransientEmptyReadDuringWriteIsNotIdentityChange guards
// against a real race: os.WriteFile (and any editor that truncates in place
// rather than writing to a temp file and renaming) opens with O_TRUNC before
// its Write lands, so a reconcile that reads an indexed artifact in that gap
// observes a genuinely empty file. That is indistinguishable from a deliberate
// identity change only if the reconciler refuses to tell them apart; a 0-byte
// read of a path that was a real, non-tombstoned managed artifact a moment
// ago is never a plausible deliberate replacement (no editor saves zero bytes
// to intentionally strip a managed header), so it must be treated as
// inconclusive -- preserve the prior entry and retry on a later signal --
// never as a confirmed deletion or a hard identity_changed refusal.
func TestLocalMarkdownTransientEmptyReadDuringWriteIsNotIdentityChange(t *testing.T) {
	store, adapter, binding, _, _, path := markdownIntegrityFixture(t)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(adapter.Root(), localMarkdownIndexName)
	indexBefore, _ := os.ReadFile(indexPath)
	operationsBefore, _ := os.ReadFile(store.path)

	// Simulate the truncate-before-write gap: the file momentarily exists
	// with zero bytes, as os.WriteFile leaves it between opening with
	// O_TRUNC and completing its Write.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter)
	if err != nil {
		t.Fatalf("transient empty read during a write was refused as an identity change: %v", err)
	}
	if len(added) != 0 {
		t.Fatalf("transient empty read during a write produced a spurious event: %+v", added)
	}
	assertMarkdownIntegrityBytes(t, indexPath, indexBefore)
	assertMarkdownIntegrityBytes(t, store.path, operationsBefore)

	// The write completes; the artifact is back to its real content and
	// nothing was lost by the transient empty observation.
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err != nil || len(added) != 0 {
		t.Fatalf("restored file after a transient empty read produced an event: events=%d err=%v", len(added), err)
	}

	// A genuine deletion must still be detected afterward.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err != nil || len(added) != 1 || !added[0].Change.Source.Tombstone {
		t.Fatalf("actual deletion stopped working after the transient-empty fix: events=%d err=%v", len(added), err)
	}
}

// TestLocalMarkdownStableEmptyFileEscalatesToIdentityChangeOnSecondPass is the
// companion edge case to the transient-read test above: a USER can
// deliberately and permanently empty a tracked file (not a mid-write race).
// The one-pass grace must not swallow that forever. A write race resolves in
// microseconds, long before a SEPARATE, later reconcile call runs (a distinct
// debounce cycle, tens to hundreds of ms later in the real watcher), so a
// remote id still reading empty on a SECOND consecutive reconcile pass is not
// racing anything -- it must surface as the same identity-changed refusal any
// other unsupported content gets, not be silently re-adopted forever.
func TestLocalMarkdownStableEmptyFileEscalatesToIdentityChangeOnSecondPass(t *testing.T) {
	store, adapter, binding, _, _, path := markdownIntegrityFixture(t)
	indexPath := filepath.Join(adapter.Root(), localMarkdownIndexName)

	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	indexBeforeFirstPass, _ := os.ReadFile(indexPath)
	operationsBeforeFirstPass, _ := os.ReadFile(store.path)

	// First pass: grace, exactly like the transient-read case.
	added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter)
	if err != nil || len(added) != 0 {
		t.Fatalf("first empty pass should be inconclusive, not refused or an event: events=%d err=%v", len(added), err)
	}
	assertMarkdownIntegrityBytes(t, indexPath, indexBeforeFirstPass)
	assertMarkdownIntegrityBytes(t, store.path, operationsBeforeFirstPass)

	// Second pass, file still empty, nothing rewritten in between: the
	// grace is spent. This is now a real identity change.
	indexBeforeSecondPass, _ := os.ReadFile(indexPath)
	operationsBeforeSecondPass, _ := os.ReadFile(store.path)
	if _, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err == nil {
		t.Fatal("a stably empty tracked file was never surfaced as an identity change")
	}
	assertMarkdownIntegrityBytes(t, indexPath, indexBeforeSecondPass)
	assertMarkdownIntegrityBytes(t, store.path, operationsBeforeSecondPass)

	// The refusal must keep recurring, like any other identity-changed
	// artifact, until the user fixes it -- never resolve itself silently.
	if _, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err == nil {
		t.Fatal("a stably empty tracked file stopped being refused on a third pass")
	}
}

func TestLocalMarkdownTrackedFileReplacedByDirectoryRefusesDeletion(t *testing.T) {
	store, adapter, binding, _, _, path := markdownIntegrityFixture(t)
	indexPath := filepath.Join(adapter.Root(), localMarkdownIndexName)
	indexBefore, _ := os.ReadFile(indexPath)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err == nil {
		t.Fatal("a directory occupying the indexed artifact path became deletion evidence")
	}
	assertMarkdownIntegrityBytes(t, indexPath, indexBefore)
}
