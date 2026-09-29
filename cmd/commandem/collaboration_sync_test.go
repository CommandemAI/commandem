package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestCollaborationSyncJSONExposesVersionedProviderNeutralContractWithoutWriting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	code, out := execVerb(t, "sync", "collaboration", "--json")
	if code != 0 {
		t.Fatalf("exit=%d output=%s", code, out)
	}
	var response collaborationSyncResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatalf("decode response: %v\n%s", err, out)
	}
	if response.SchemaVersion != collabsync.CollaborationSurfaceSchemaVersion || response.Action != collabsync.SurfaceContract || response.CollaborationSync == nil {
		t.Fatalf("response=%+v", response)
	}
	if err := collabsync.ValidateCollaborationSurface(*response.CollaborationSync); err != nil {
		t.Fatal(err)
	}
	if response.CollaborationSync.Bindings == nil || response.CollaborationSync.Operations == nil || response.CollaborationSync.Inbox == nil || response.CollaborationSync.Health == nil || response.CollaborationSync.Conflicts == nil || response.CollaborationSync.Receipts == nil || response.CollaborationSync.Tombstones == nil {
		t.Fatalf("empty runtime collections must remain arrays: %s", out)
	}
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 0 {
		t.Fatalf("read-only contract created state: entries=%v err=%v", entries, err)
	}
}

func TestCollaborationSyncLocalMarkdownWriteIsPreviewThenExplicitApply(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	root := filepath.Join(home, "shared-markdown")
	request := collabsync.LocalMarkdownWriteRequest{
		SchemaVersion: collabsync.LocalMarkdownWriteSchemaVersion,
		BindingID:     "cli-local-markdown", Account: "folder", Profile: "focused", Directory: root,
		Source: collabsync.Source{
			Kind: collabsync.ArtifactComment, ID: "comment-cli",
			Target:   collabsync.TargetRef{Kind: collabsync.TargetMission, ProjectID: "project-commandem", ObjectID: "m-db5d3c91"},
			Revision: "revision-1", Body: "Reviewed CLI write", Visibility: collabsync.VisibilityProject,
			Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal},
		},
		Operation: collabsync.OperationCreate, Acknowledged: true,
	}
	raw, _ := json.Marshal(request)
	requestPath := filepath.Join(home, "request.json")
	if err := os.WriteFile(requestPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "sync", "collaboration", "--preview-local-markdown", requestPath, "--json")
	if code != 0 {
		t.Fatalf("preview exit=%d output=%s", code, out)
	}
	var preview collaborationSyncResponse
	if err := json.Unmarshal([]byte(out), &preview); err != nil || preview.Action != collabsync.SurfacePreview || preview.LocalMarkdownPlan == nil || !preview.LocalMarkdownPlan.Review.Allowed {
		t.Fatalf("preview=%+v err=%v output=%s", preview, err, out)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("preview mutated destination: %v", err)
	}
	planRaw, _ := json.Marshal(preview.LocalMarkdownPlan)
	planPath := filepath.Join(home, "plan.json")
	if err := os.WriteFile(planPath, planRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	code, out = execVerb(t, "sync", "collaboration", "--apply-local-markdown", planPath, "--json")
	if code != 2 || !strings.Contains(out, "requires --approve-digest") {
		t.Fatalf("unapproved apply exit=%d output=%s", code, out)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("unapproved apply mutated destination: %v", err)
	}
	code, out = execVerb(t, "sync", "collaboration", "--apply-local-markdown", planPath, "--approve-digest", preview.LocalMarkdownPlan.Review.Digest, "--json")
	if code != 0 {
		t.Fatalf("apply exit=%d output=%s", code, out)
	}
	var applied collaborationSyncResponse
	if err := json.Unmarshal([]byte(out), &applied); err != nil || applied.Action != collabsync.SurfaceApply || applied.LocalMarkdownWrite == nil || applied.LocalMarkdownWrite.State != collabsync.DeliveryDone {
		t.Fatalf("applied=%+v err=%v output=%s", applied, err, out)
	}
	files, err := filepath.Glob(filepath.Join(root, "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files=%v err=%v", files, err)
	}
}

func TestCollaborationSyncTextNamesReferenceAndTestOnlyBoundaries(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	code, out := execVerb(t, "sync", "collaboration")
	if code != 0 {
		t.Fatalf("exit=%d output=%s", code, out)
	}
	for _, want := range []string{"Collaboration Sync contract", "local_markdown", "reference", "adversarial_fake", "test only", "network=false"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
}
