package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestObsidianCLIInspectsAndAppliesOnlyAnExactReviewedVaultPlan(t *testing.T) {
	c := newCLI(t)
	vault := filepath.Join(c.home, "vault")
	if err := os.MkdirAll(filepath.Join(vault, ".obsidian"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, "unrelated.md"), []byte("Leave this alone"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.run("sync", "collaboration", "--inspect-obsidian-vault", vault, "--json")
	var inspection struct {
		Vault collabsync.ObsidianVaultInspection `json:"obsidian_vault"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &inspection) != nil || inspection.Vault.Transport != collabsync.LocalMarkdownProvider {
		t.Fatalf("inspect code=%d stdout=%s stderr=%s", code, out, stderr)
	}
	if _, err := os.Stat(inspection.Vault.ManagedDirectory); !os.IsNotExist(err) {
		t.Fatal("inspection created files")
	}
	request := collabsync.LocalMarkdownWriteRequest{
		SchemaVersion: 1, BindingID: "vault-binding", Account: "folder", Profile: "default", ObsidianVault: vault,
		Source: collabsync.Source{Kind: collabsync.ArtifactComment, ID: "comment-1", Revision: "r1", Body: "Reviewed vault comment",
			Target:     collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "demo", ObjectID: "demo"},
			Visibility: collabsync.VisibilityProject, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}},
		Operation: collabsync.OperationCreate, Acknowledged: true,
	}
	raw, _ := json.Marshal(request)
	out, stderr, code = c.runStdin(string(raw), "sync", "collaboration", "--preview-local-markdown", "-", "--json")
	var preview struct {
		Plan collabsync.LocalMarkdownWritePlan `json:"local_markdown_plan"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &preview) != nil || !preview.Plan.Review.Allowed {
		t.Fatalf("preview code=%d stdout=%s stderr=%s", code, out, stderr)
	}
	if _, err := os.Stat(inspection.Vault.ManagedDirectory); !os.IsNotExist(err) {
		t.Fatal("preview created files")
	}
	plan, _ := json.Marshal(preview.Plan)
	_, _, code = c.runStdin(string(plan), "sync", "collaboration", "--apply-local-markdown", "-", "--approve-digest", "wrong", "--json")
	if code == 0 {
		t.Fatal("unapproved CLI write succeeded")
	}
	out, stderr, code = c.runStdin(string(plan), "sync", "collaboration", "--apply-local-markdown", "-", "--approve-digest", preview.Plan.Review.Digest, "--json")
	var result struct {
		Write collabsync.LocalMarkdownWriteResult `json:"local_markdown_write"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &result) != nil || result.Write.State != collabsync.DeliveryDone {
		t.Fatalf("apply code=%d stdout=%s stderr=%s", code, out, stderr)
	}
	files, _ := filepath.Glob(filepath.Join(inspection.Vault.ManagedDirectory, "comments", "*.md"))
	if len(files) != 1 {
		t.Fatalf("files=%v", files)
	}
	untouched, _ := os.ReadFile(filepath.Join(vault, "unrelated.md"))
	if string(untouched) != "Leave this alone" {
		t.Fatal("unrelated note changed")
	}
	if _, _, code := c.run("sync", "collaboration", "--inspect-obsidian-vault", vault, "--preview-local-markdown", "-", "--json"); code != 2 {
		t.Fatal("mixed operations accepted")
	}
	for _, target := range []string{"planning", "notion", "linear"} {
		if _, _, code := c.run("sync", target, "--inspect-obsidian-vault", vault, "--json"); code != 2 {
			t.Fatalf("vault inspection routed to %s", target)
		}
	}
}
