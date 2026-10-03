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
