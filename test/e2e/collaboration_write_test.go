package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestCollaborationCLIApplyDeliversOnlyItsReviewedOperation(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "support")
	store := collabsync.NewOperationsStore(filepath.Join(supportDir, "collaboration-operations.json"), nil)
	request := collabsync.LocalMarkdownWriteRequest{
		SchemaVersion: collabsync.LocalMarkdownWriteSchemaVersion,
		BindingID:     "first-binding", Account: "folder", Profile: "default",
		Directory: filepath.Join(c.home, "first"),
		Source: collabsync.Source{
			Kind: collabsync.ArtifactComment, ID: "first-comment", Revision: "r1", Body: "First reviewed comment",
			Target:     collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "demo", ObjectID: "demo"},
			Visibility: collabsync.VisibilityProject, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal},
		},
		Operation: collabsync.OperationCreate, Acknowledged: true,
	}
	firstPlan, err := collabsync.PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	caps := collabsync.LocalMarkdownCapabilities()
	if err := store.SaveBinding(collabsync.Binding{
		ID: request.BindingID, Connection: firstPlan.Preview.Connection,
		LocalProjectID: request.Source.Target.ProjectID, RemoteContainer: firstPlan.Request.Directory,
		Direction: collabsync.DirectionBoth, Authority: collabsync.AuthorityLocalPrimary,
		Mapping: collabsync.LocalMarkdownMapping(),
	}, collabsync.CredentialReference{Profile: request.Profile}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	queued, _, err := store.EnqueueReviewed(firstPlan.Preview, caps.EvidenceRevision, firstPlan.Review, firstPlan.Review.Digest)
	if err != nil {
		t.Fatal(err)
	}

	request.BindingID, request.Source.ID = "second-binding", "second-comment"
	request.Directory = filepath.Join(c.home, "second")
	request.Source.Body = "Second reviewed comment"
	secondPlan, err := collabsync.PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	planBytes, err := json.Marshal(secondPlan)
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(binPath, "sync", "collaboration", "--apply-local-markdown", "-", "--approve-digest", secondPlan.Review.Digest, "--json")
	command.Env = []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_HOME=" + supportDir}
	command.Stdin = bytes.NewReader(planBytes)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("real CLI apply failed: %v, stderr=%s", err, stderr.String())
	}
	var response struct {
		Write collabsync.LocalMarkdownWriteResult `json:"local_markdown_write"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil || response.Write.State != collabsync.DeliveryDone || response.Write.BindingID != request.BindingID {
		t.Fatalf("CLI response=%+v err=%v", response, err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, op := range state.CapabilityOutbox {
		if op.ID == queued.ID {
			found = true
			if op.State != collabsync.DeliveryQueued || op.Attempts != 0 {
				t.Fatalf("CLI consumed another reviewed operation: state=%s attempts=%d", op.State, op.Attempts)
			}
		}
	}
	if !found {
		t.Fatal("CLI removed the unrelated pending operation")
	}
	if _, err := os.Stat(firstPlan.Request.Directory); !os.IsNotExist(err) {
		t.Fatalf("CLI touched unrelated destination: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(request.Directory, "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("reviewed destination files=%v err=%v", files, err)
	}
}
