package collabsync

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func obsidianFixture(t *testing.T) string {
	t.Helper()
	vault := filepath.Join(t.TempDir(), "vault")
	if err := os.MkdirAll(filepath.Join(vault, ".obsidian"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, "personal.md"), []byte("Unrelated [[note]]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, ".obsidian", "workspace.json"), []byte(`{"untouched":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return vault
}

func TestObsidianInspectionAndPreviewAreReadOnly(t *testing.T) {
	vault := obsidianFixture(t)
	before, _ := os.ReadDir(vault)
	inspection, err := InspectObsidianVault(vault)
	if err != nil || inspection.Transport != LocalMarkdownProvider || filepath.Base(inspection.ManagedDirectory) != ObsidianManagedFolder {
		t.Fatalf("inspection=%+v err=%v", inspection, err)
	}
	request := localMarkdownWriteRequest("")
	request.ObsidianVault = vault
	plan, err := PrepareLocalMarkdownWrite(request)
	if err != nil || !plan.Review.Allowed || plan.Request.Directory != inspection.ManagedDirectory || plan.Request.ObsidianVault == "" {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	after, _ := os.ReadDir(vault)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("inspection/preview created a namespace")
	}
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), nil)
	if _, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, "wrong"); err == nil {
		t.Fatal("wrong approval accepted")
	}
	if _, err := os.Stat(inspection.ManagedDirectory); !os.IsNotExist(err) {
		t.Fatal("rejected approval created vault files")
	}
	if _, err := os.Stat(store.path); !os.IsNotExist(err) {
		t.Fatal("rejected approval created operations state")
	}
	if !strings.Contains(strings.Join(inspection.Limitations, " "), "outside Commandem") {
		t.Fatal("cloud-replication limitation missing")
	}
}

func TestObsidianReviewedRoundTripPreservesUnrelatedFilesAndRenameIdentity(t *testing.T) {
	vault := obsidianFixture(t)
	request := localMarkdownWriteRequest("")
	request.ObsidianVault = vault
	request.Source.Body = "Portable **Markdown**, [[existing note]], and Unicode λ."
	plan, err := PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), nil)
	result, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, plan.Review.Digest)
	if err != nil || result.State != DeliveryDone {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	replay, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, plan.Review.Digest)
	if err != nil || replay.Created || replay.OperationID != result.OperationID {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	adapter, err := NewObsidianVaultAdapter(vault)
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.RunCollaborationPullPage(context.Background(), plan.Preview.BindingID, 10, adapter)
	if err != nil || len(first) != 1 || first[0].Change.Source.Body != request.Source.Body {
		t.Fatalf("pull=%+v err=%v", first, err)
	}
	files, _ := filepath.Glob(filepath.Join(adapter.Root(), "comments", "*.md"))
	if len(files) != 1 {
		t.Fatalf("files=%v", files)
	}
	renamed := filepath.Join(adapter.Root(), "comments", "human-renamed.md")
	if err := os.Rename(files[0], renamed); err != nil {
		t.Fatal(err)
	}
	if changed, err := store.RunCollaborationPullPage(context.Background(), plan.Preview.BindingID, 10, adapter); err != nil || len(changed) != 0 {
		t.Fatalf("rename=%+v err=%v", changed, err)
	}
	raw, _ := os.ReadFile(renamed)
	metadata, _, managed, err := parseLocalMarkdown(raw)
	if err != nil || !managed {
		t.Fatal("managed frontmatter lost")
	}
	edited, _ := renderLocalMarkdown(metadata, "Edited in a file editor")
	if err := os.WriteFile(renamed, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := store.RunCollaborationPullPage(context.Background(), plan.Preview.BindingID, 10, adapter)
	if err != nil || len(changed) != 1 || changed[0].Change.Source.Body != "Edited in a file editor" || changed[0].Change.RemoteID != first[0].Change.RemoteID {
		t.Fatalf("edit=%+v err=%v", changed, err)
	}
	for name, want := range map[string]string{"personal.md": "Unrelated [[note]]", ".obsidian/workspace.json": `{"untouched":true}`} {
		raw, err := os.ReadFile(filepath.Join(vault, name))
		if err != nil || string(raw) != want {
			t.Fatalf("unrelated file %s changed", name)
		}
	}
}

func TestObsidianRefusesMissingSettingsRetargetAndSymlinkNamespace(t *testing.T) {
	if _, err := InspectObsidianVault(t.TempDir()); err == nil {
		t.Fatal("ordinary folder claimed as an existing vault")
	}
	vault := obsidianFixture(t)
	request := localMarkdownWriteRequest(filepath.Join(t.TempDir(), "elsewhere"))
	request.ObsidianVault = vault
	if _, err := PrepareLocalMarkdownWrite(request); err == nil {
		t.Fatal("retargeted directory accepted")
	}
	request.Directory = ""
	plan, err := PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(vault, ".obsidian"), filepath.Join(vault, "settings-removed")); err != nil {
		t.Fatal(err)
	}
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), nil)
	if _, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, plan.Review.Digest); err == nil {
		t.Fatal("vanished vault evidence accepted")
	}
	if _, err := os.Stat(store.path); !os.IsNotExist(err) {
		t.Fatal("stale vault apply created operations state")
	}
	vault = obsidianFixture(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(vault, ObsidianManagedFolder)); err != nil {
		t.Fatal(err)
	}
	if _, err := NewObsidianVaultAdapter(vault); err == nil {
		t.Fatal("symlink namespace accepted")
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 0 {
		t.Fatal("outside directory was mutated")
	}
}
