package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestCollaborationCLIProtectsEditedMarkdownMetadata(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"unknown_metadata", "missing_header", "crlf_header", "duplicate_metadata", "duplicate_nested", "duplicate_escaped", "case_alias", "nested_case_alias", "unicode_case_alias"} {
		t.Run(mode, func(t *testing.T) {
			c := newCLI(t)
			request := collabsync.LocalMarkdownWriteRequest{
				SchemaVersion: collabsync.LocalMarkdownWriteSchemaVersion,
				BindingID:     "editor-binding", Account: "folder", Profile: "default",
				Directory: filepath.Join(c.home, "shared-markdown"),
				Source: collabsync.Source{
					Kind: collabsync.ArtifactComment, ID: "editor-comment", Revision: "r1", Body: "Original local comment",
					Target:     collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "demo", ObjectID: "demo"},
					Visibility: collabsync.VisibilityProject, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal},
				},
				Operation: collabsync.OperationCreate, Acknowledged: true,
			}
			var reviewedPreviewDigest string
			run := func() ([]byte, string, error) {
				t.Helper()
				plan, err := collabsync.PrepareLocalMarkdownWrite(request)
				if err != nil {
					t.Fatal(err)
				}
				reviewedPreviewDigest = plan.Preview.Digest
				data, err := json.Marshal(plan)
				if err != nil {
					t.Fatal(err)
				}
				command := exec.Command(binPath, "sync", "collaboration", "--apply-local-markdown", "-", "--approve-digest", plan.Review.Digest, "--json")
				command.Env = []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_HOME=" + filepath.Join(c.home, "support")}
				command.Stdin = bytes.NewReader(data)
				var stdout, stderr bytes.Buffer
				command.Stdout, command.Stderr = &stdout, &stderr
				err = command.Run()
				return stdout.Bytes(), stderr.String(), err
			}
			if _, stderr, err := run(); err != nil {
				t.Fatalf("create failed: %v stderr=%s", err, stderr)
			}
			files, err := filepath.Glob(filepath.Join(request.Directory, "comments", "*.md"))
			if err != nil || len(files) != 1 {
				t.Fatalf("files=%v err=%v", files, err)
			}
			raw, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			end := bytes.Index(raw[4:], []byte("\n---\n")) + 4
			edited := []byte("private-editor-value")
			switch mode {
			case "unknown_metadata":
				var metadata map[string]any
				if err := json.Unmarshal(raw[4:end], &metadata); err != nil {
					t.Fatal(err)
				}
				metadata["unknown_editor_metadata"] = "private-editor-value"
				data, _ := json.Marshal(metadata)
				edited = append(append(append([]byte("---\n"), data...), []byte("\n---\n")...), raw[end+len("\n---\n"):]...)
			case "crlf_header":
				headerEnd := end + len("\n---\n")
				edited = append(bytes.ReplaceAll(raw[:headerEnd], []byte("\n"), []byte("\r\n")), raw[headerEnd:]...)
			case "duplicate_metadata":
				edited = bytes.Replace(raw, []byte(`"source_revision":`), []byte(`"source_revision":"private-editor-value","source_revision":`), 1)
			case "case_alias":
				edited = bytes.Replace(raw, []byte(`"source_revision":`), []byte(`"SOURCE_REVISION":"private-editor-value","source_revision":`), 1)
			case "nested_case_alias":
				edited = bytes.Replace(raw, []byte(`"target":{`), []byte(`"target":{"DISPLAY_PATH":"private-editor-value","display_path":"",`), 1)
			case "unicode_case_alias":
				edited = bytes.Replace(raw, []byte(`"source_revision":`), []byte("\"ſource_revision\":\"private-editor-value\",\"source_revision\":"), 1)
			case "duplicate_nested":
				edited = bytes.Replace(raw, []byte(`"target":{`), []byte(`"target":{"display_path":"private-editor-value","display_path":"",`), 1)
			case "duplicate_escaped":
				edited = bytes.Replace(raw, []byte(`"source_revision":`), []byte(`"source_revis\u0069on":"private-editor-value","source_revision":`), 1)
			}
			if err := os.WriteFile(files[0], edited, 0o600); err != nil {
				t.Fatal(err)
			}
			indexPath := filepath.Join(request.Directory, ".commandem-collaboration-index.json")
			indexBefore, err := os.ReadFile(indexPath)
			if err != nil {
				t.Fatal(err)
			}
			request.Source.Revision, request.Source.Body, request.Operation = "r2", "Reviewed later comment", collabsync.OperationEdit
			stdout, stderr, err := run()
			if mode == "crlf_header" {
				var result struct {
					Write collabsync.LocalMarkdownWriteResult `json:"local_markdown_write"`
				}
				if err != nil || json.Unmarshal(stdout, &result) != nil || result.Write.State != collabsync.DeliveryDone {
					t.Fatalf("supported CRLF edit failed: %v stderr=%s", err, stderr)
				}
				final, readErr := os.ReadFile(files[0])
				if readErr != nil || !bytes.HasSuffix(final, []byte(request.Source.Body)) {
					t.Fatalf("supported edit missing: %v", readErr)
				}
				return
			}
			if err == nil || len(stdout) != 0 {
				t.Fatal("CLI reported completion for unsupported managed metadata")
			}
			for _, forbidden := range []string{"private-editor-value", "unknown_editor_metadata"} {
				if strings.Contains(stderr, forbidden) {
					t.Fatal("CLI diagnostic exposed metadata content")
				}
			}
			final, readErr := os.ReadFile(files[0])
			if readErr != nil || !bytes.Equal(final, edited) {
				t.Fatal("CLI overwrote the externally edited file")
			}
			indexAfter, readErr := os.ReadFile(indexPath)
			if readErr != nil || !bytes.Equal(indexAfter, indexBefore) {
				t.Fatal("CLI changed index on refused delivery")
			}
			store := collabsync.NewOperationsStore(filepath.Join(c.home, "support", "collaboration-operations.json"), nil)
			state, _, loadErr := store.Load()
			if loadErr != nil || len(state.CapabilityOutbox) != 2 {
				t.Fatalf("failure not durable: operations=%d err=%v", len(state.CapabilityOutbox), loadErr)
			}
			found := false
			for _, operation := range state.CapabilityOutbox {
				if operation.PreviewDigest == reviewedPreviewDigest {
					found = true
					if operation.State == collabsync.DeliveryDone || operation.Attempts != 1 || operation.LastFailureCode == "" {
						t.Fatalf("reviewed failure not retained: state=%s attempts=%d code=%s", operation.State, operation.Attempts, operation.LastFailureCode)
					}
				}
			}
			if !found {
				t.Fatal("reviewed operation missing from durable outbox")
			}
		})
	}
}
