package collabsync

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalMarkdownDuplicateMetadataRefusesPullAndWrite(t *testing.T) {
	for _, mode := range []string{"top_level", "nested", "escaped_key", "case_alias", "escaped_case_alias", "unicode_case_alias", "nested_case_alias", "array_case_alias"} {
		t.Run(mode, func(t *testing.T) {
			store, adapter, binding, caps, source, path := markdownIntegrityFixture(t)
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var edited []byte
			switch mode {
			case "top_level":
				edited = bytes.Replace(original, []byte(`"source_revision":`), []byte(`"source_revision":"private-first-value","source_revision":`), 1)
			case "nested":
				edited = bytes.Replace(original, []byte(`"target":{`), []byte(`"target":{"display_path":"private-first-value","display_path":"private-last-value",`), 1)
			case "escaped_key":
				edited = bytes.Replace(original, []byte(`"source_revision":`), []byte(`"source_revis\u0069on":"private-first-value","source_revision":`), 1)
			case "case_alias":
				edited = bytes.Replace(original, []byte(`"source_revision":`), []byte(`"SOURCE_REVISION":"private-first-value","source_revision":`), 1)
			case "escaped_case_alias":
				edited = bytes.Replace(original, []byte(`"source_revision":`), append([]byte(`"`), append([]byte{'\\', 'u', '0', '0', '5', '3'}, []byte(`OURCE_REVISION":"private-first-value","source_revision":`)...)...), 1)
			case "unicode_case_alias":
				edited = bytes.Replace(original, []byte(`"source_revision":`), []byte("\"ſource_revision\":\"private-first-value\",\"source_revision\":"), 1)
			case "nested_case_alias":
				edited = bytes.Replace(original, []byte(`"target":{`), []byte(`"target":{"DISPLAY_PATH":"private-first-value","display_path":"private-last-value",`), 1)
			case "array_case_alias":
				edited = bytes.Replace(original, []byte(`"schema_version":1`), []byte(`"reactions":[{"KEY":"private-first-value","key":"eyes","actor":{"kind":"human","id":"actor"}}],"schema_version":1`), 1)
			}
			if bytes.Equal(edited, original) {
				t.Fatal("duplicate fixture was not delivered")
			}
			if err := os.WriteFile(path, edited, 0o600); err != nil {
				t.Fatal(err)
			}
			indexPath := filepath.Join(adapter.Root(), localMarkdownIndexName)
			indexBefore, _ := os.ReadFile(indexPath)
			operationsBefore, _ := os.ReadFile(store.path)
			_, pullErr := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter)
			if pullErr == nil {
				t.Error("pull accepted duplicate metadata that typed serialization discards")
			}
			assertDuplicateMetadataDiagnostic(t, pullErr)
			assertMarkdownIntegrityBytes(t, path, edited)
			assertDuplicateIntegrityBytes(t, indexPath, indexBefore)
			assertDuplicateIntegrityBytes(t, store.path, operationsBefore)

			source.Revision, source.Body = "duplicate-edit-r2", "reviewed later body"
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
			_, _, pushErr := store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{})
			if pushErr == nil {
				t.Error("reviewed push accepted duplicate metadata")
			}
			assertDuplicateMetadataDiagnostic(t, pushErr)
			assertDuplicateIntegrityBytes(t, path, edited)
			assertDuplicateIntegrityBytes(t, indexPath, indexBefore)
			if err := os.WriteFile(path, original, 0o600); err != nil {
				t.Fatal(err)
			}
			if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err != nil || len(added) != 0 {
				t.Fatalf("restoration events=%d err=%v", len(added), err)
			}
		})
	}
}

func TestLocalMarkdownDuplicateIndexRefusesRewrite(t *testing.T) {
	for _, mode := range []string{"exact", "case_alias", "nested_case_alias"} {
		t.Run(mode, func(t *testing.T) {
			store, adapter, binding, _, _, artifactPath := markdownIntegrityFixture(t)
			path := filepath.Join(adapter.Root(), localMarkdownIndexName)
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			edited := bytes.Replace(original, []byte(`"schema_version": 1`), []byte(`"schema_version": 1, "schema_version": 1`), 1)
			if mode == "case_alias" {
				edited = bytes.Replace(original, []byte(`"schema_version": 1`), []byte(`"SCHEMA_VERSION": 1, "schema_version": 1`), 1)
			} else if mode == "nested_case_alias" {
				edited = bytes.Replace(original, []byte(`"source_revision":`), []byte(`"SOURCE_REVISION":"private-first-value","source_revision":`), 1)
			}
			if bytes.Equal(edited, original) {
				t.Fatal("duplicate index fixture was not delivered")
			}
			if err := os.WriteFile(path, edited, 0o600); err != nil {
				t.Fatal(err)
			}
			artifactBefore, _ := os.ReadFile(artifactPath)
			operationsBefore, _ := os.ReadFile(store.path)
			if _, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter); err == nil {
				t.Error("duplicate index member was silently erased")
			}
			assertMarkdownIntegrityBytes(t, path, edited)
			assertMarkdownIntegrityBytes(t, artifactPath, artifactBefore)
			assertMarkdownIntegrityBytes(t, store.path, operationsBefore)
		})
	}
}

func assertDuplicateMetadataDiagnostic(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	for _, forbidden := range []string{"private-first-value", "private-last-value", "display_path", "source_revision"} {
		if strings.Contains(err.Error(), forbidden) {
			t.Fatalf("diagnostic disclosed duplicate metadata: %v", err)
		}
	}
}

func assertDuplicateIntegrityBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("file bytes unexpectedly changed: %s err=%v", filepath.Base(path), err)
	}
}

func TestOwnedMarkdownJSONDistinctObjectsAndArrayValues(t *testing.T) {
	var value any
	if err := decodeOwnedMarkdownJSON([]byte(`{"first":{"name":"same"},"second":{"name":"same"},"values":["same","same"]}`), &value); err != nil {
		t.Fatalf("unambiguous JSON refused: %v", err)
	}
}

func TestOwnedMarkdownJSONCaseDistinctMapKeysAndSingleAliases(t *testing.T) {
	var index localMarkdownIndex
	if err := decodeOwnedMarkdownJSON([]byte(`{"SCHEMA_VERSION":1,"entries":{"case":{"SEQUENCE":1},"CASE":{"sequence":2}}}`), &index); err != nil {
		t.Fatalf("distinct map keys or single field aliases refused: %v", err)
	}
	if index.SchemaVersion != 1 || len(index.Entries) != 2 || index.Entries["case"].Sequence != 1 || index.Entries["CASE"].Sequence != 2 {
		t.Fatal("case-distinct map identities or single field aliases collapsed")
	}
	var value map[string]any
	if err := decodeOwnedMarkdownJSON([]byte(`{"source_revision":"first","SOURCE_REVISION":"second","nested":{"kind":"first","KIND":"second"}}`), &value); err != nil {
		t.Fatalf("arbitrary map keys refused: %v", err)
	}
	if len(value) != 3 || value["source_revision"] != "first" || value["SOURCE_REVISION"] != "second" {
		t.Fatal("arbitrary map keys collapsed")
	}
	var fields struct {
		Lower string `json:"name"`
		Upper string `json:"NAME"`
	}
	if err := decodeOwnedMarkdownJSON([]byte(`{"name":"first","NAME":"second"}`), &fields); err != nil {
		t.Fatalf("exact matches for different fields refused: %v", err)
	}
	if fields.Lower != "first" || fields.Upper != "second" {
		t.Fatal("distinct exact schema fields collapsed")
	}
}
