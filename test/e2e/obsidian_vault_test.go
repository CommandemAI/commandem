package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestObsidianCLIInspectsAndAppliesOnlyAnExactReviewedVaultPlan(t *testing.T) {
	t.Parallel()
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

func TestObsidianCLIRealBinaryDurableSetupRefusalAndReplay(t *testing.T) {
	t.Parallel()
	f := newBindingSetupCLI(t)
	vault := filepath.Join(f.c.home, "configured-vault")
	marker := filepath.Join(vault, ".obsidian")
	if err := os.MkdirAll(marker, 0700); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(vault, "unrelated.md"), []byte("UNRELATED_VAULT_DOCUMENT_610\n"))
	canonical, err := filepath.EvalSymlinks(vault)
	if err != nil {
		t.Fatal(err)
	}
	f.request.Directory, f.request.ObsidianVault = "", vault
	before := collaborationFileModesTree(t, f.c.home)
	out, stderr, code := f.run(bindingSetupJSON(t, f.request), "sync", "collaboration", "--preview-local-markdown-setup", "-", "--json")
	var response bindingSetupCLIResponse
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &response) != nil || response.Plan == nil {
		t.Fatal("actual binary could not review explicit configuration-only vault setup", code, stderr)
	}
	plan := response.Plan
	if plan.FileMode != "obsidian_vault" || plan.Binding.Connection.Provider != collabsync.ObsidianVaultFilesProvider || plan.Binding.RemoteContainer != filepath.Join(canonical, "Commandem") || plan.Request.ObsidianVault != canonical {
		t.Fatal("actual vault setup preview lost its explicit saved scope")
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("configuration preview wrote state or vault content")
	}
	raw := bindingSetupJSON(t, plan)
	out, stderr, code = f.run(raw, "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", "wrong", "--json")
	if code == 0 || out != "" {
		t.Fatal("wrong setup approval was accepted", code, stderr)
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("wrong setup approval changed state or content")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	missing := collaborationFileModesTree(t, f.c.home)
	out, stderr, code = f.run(raw, "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", plan.Digest, "--json")
	if code == 0 || out != "" {
		t.Fatal("lost vault scope silently degraded to an ordinary directory", code, stderr)
	}
	if !reflect.DeepEqual(missing, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("lost vault scope changed state or content")
	}
	if err := os.Mkdir(marker, 0700); err != nil {
		t.Fatal(err)
	}
	vaultBefore := collaborationFileModesTree(t, vault)
	out, stderr, code = f.run(raw, "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", plan.Digest, "--json")
	response = bindingSetupCLIResponse{}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &response) != nil || response.Result == nil || !response.Result.Created {
		t.Fatal("restored vault did not accept the same reviewed configuration", code, stderr)
	}
	if !reflect.DeepEqual(vaultBefore, collaborationFileModesTree(t, vault)) {
		t.Fatal("configuration-only apply exported or changed vault bytes")
	}
	statePath := filepath.Join(f.support, "collaboration-operations.json")
	stateBefore, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, code = f.run(raw, "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", plan.Digest, "--json")
	response = bindingSetupCLIResponse{}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &response) != nil || response.Result == nil || response.Result.Created {
		t.Fatal("exact setup replay duplicated configuration", code, stderr)
	}
	stateAfter, err := os.ReadFile(statePath)
	if err != nil || !bytes.Equal(stateBefore, stateAfter) {
		t.Fatal("setup replay changed retained bytes", err)
	}
	out, stderr, code = f.run(nil, "sync", "collaboration", "--json")
	var saved struct {
		Snapshot *collabsync.CollaborationSurfaceSnapshot `json:"collaboration_sync"`
	}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &saved) != nil || saved.Snapshot == nil || len(saved.Snapshot.Bindings) != 1 || saved.Snapshot.Bindings[0].Binding.Connection.Provider != collabsync.ObsidianVaultFilesProvider || len(saved.Snapshot.Operations) != 0 || len(saved.Snapshot.Receipts) != 0 {
		t.Fatal("actual saved read lost vault mode or claimed an exported operation", code, stderr)
	}
	if !reflect.DeepEqual(vaultBefore, collaborationFileModesTree(t, vault)) {
		t.Fatal("saved read changed the unrelated vault documents")
	}
	f.noProvider()
}
