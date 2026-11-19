package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestCollaborationObsidianSetupPersistsExplicitVaultWithoutExport(t *testing.T) {
	fixture := newCollaborationBindingSetupFixture(t)
	vault := filepath.Join(fixture.root, "vault")
	marker := filepath.Join(vault, ".obsidian")
	if err := os.MkdirAll(marker, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, "unrelated.md"), []byte("vault namespace canary\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	canonicalVault, err := filepath.EvalSymlinks(vault)
	if err != nil {
		t.Fatal(err)
	}
	fixture.request.Directory, fixture.request.ObsidianVault = "", vault
	writeCollaborationBindingSetupJSON(t, fixture.requestPath, fixture.request)
	before := collaborationBindingSetupTree(t, vault)
	code, out := execVerb(t, "sync", "collaboration", "--preview-local-markdown-setup", fixture.requestPath, "--json")
	var preview collaborationSyncResponse
	if code != 0 || json.Unmarshal([]byte(out), &preview) != nil || preview.LocalMarkdownSetupPlan == nil {
		t.Fatalf("vault setup preview exit=%d output=%s", code, out)
	}
	plan := preview.LocalMarkdownSetupPlan
	if plan.FileMode != "obsidian_vault" || plan.Binding.Connection.Provider != collabsync.ObsidianVaultFilesProvider || plan.Binding.RemoteContainer != filepath.Join(canonicalVault, "Commandem") || plan.Request.Directory != "" || plan.Request.ObsidianVault != canonicalVault {
		t.Fatalf("setup lost explicit vault scope: %+v", plan)
	}
	assertCollaborationBindingSetupTree(t, vault, before)
	planPath := filepath.Join(fixture.root, "vault-plan.json")
	writeCollaborationBindingSetupJSON(t, planPath, plan)
	// A valid earlier review must not degrade to an ordinary directory after
	// the vault prerequisite disappears, even though the parent still exists.
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	missing := collaborationBindingSetupTree(t, fixture.root)
	code, out = execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", planPath, "--approve-digest", plan.Digest, "--json")
	if code == 0 {
		t.Fatalf("setup accepted a missing vault prerequisite: %s", out)
	}
	assertCollaborationBindingSetupTree(t, fixture.root, missing)
	if err := os.Mkdir(marker, 0o700); err != nil {
		t.Fatal(err)
	}
	before = collaborationBindingSetupTree(t, vault)
	code, out = execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", planPath, "--approve-digest", plan.Digest, "--json")
	var applied collaborationSyncResponse
	if code != 0 || json.Unmarshal([]byte(out), &applied) != nil || applied.LocalMarkdownSetup == nil || !applied.LocalMarkdownSetup.Created {
		t.Fatalf("vault setup apply exit=%d output=%s", code, out)
	}
	assertCollaborationBindingSetupTree(t, vault, before)
	code, out = execVerb(t, "sync", "collaboration", "--json")
	var contract collaborationSyncResponse
	if code != 0 || json.Unmarshal([]byte(out), &contract) != nil || contract.CollaborationSync == nil {
		t.Fatalf("saved vault contract exit=%d output=%s", code, out)
	}
	if len(contract.CollaborationSync.Bindings) != 1 || contract.CollaborationSync.Bindings[0].Binding.Connection.Provider != collabsync.ObsidianVaultFilesProvider || len(contract.CollaborationSync.Operations) != 0 || len(contract.CollaborationSync.Receipts) != 0 {
		t.Fatalf("configuration exported content or lost vault identity: %+v", contract.CollaborationSync)
	}
	assertCollaborationBindingSetupTree(t, vault, before)
}
