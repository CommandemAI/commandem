package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func TestCollaborationFileModesCLIAbsentStateIsReadOnlyAndStable(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	env := []string{"COMMANDEM_HOME=" + filepath.Join(c.home, "absent-support")}
	before := collaborationFileModesTree(t, c.home)
	first := collaborationFileModesCatalog(t, c, env)
	second := collaborationFileModesCatalog(t, c, env)
	if first != second {
		t.Fatal("repeated static catalog reads changed JSON bytes")
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, c.home)) {
		t.Fatal("catalog read created or changed files in an empty HOME")
	}
}

func TestCollaborationFileModesCLIPopulatedStatePreservesPrivateEvidence(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "support")
	vault := filepath.Join(c.home, "vault-path-canary")
	canaries := map[string]string{
		filepath.Join(vault, ".obsidian", "workspace.json"):       `{"private":"vault-settings-content-canary"}`,
		filepath.Join(vault, "unrelated-note.md"):                 "unrelated-vault-body-canary",
		filepath.Join(vault, "Commandem", "notes", "existing.md"): "managed-vault-body-canary",
	}
	for path, body := range canaries {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(vault, "unrelated-note.md"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("unrelated-note.md", filepath.Join(vault, "note-alias")); err != nil {
		t.Fatal(err)
	}
	created := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	const nativeBody = "native-private-body-canary"
	sum := sha256.Sum256([]byte(nativeBody))
	author := collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-author"}
	target := collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "catalog-project", ObjectID: "catalog-project"}
	doc := collabsync.NoteDocument{ID: "native-note", Target: target, Title: "native-private-title-canary", CurrentRevision: "native-revision", Visibility: collabsync.VisibilityPrivate, CreatedBy: author, CreatedAt: created}
	revision := collabsync.NoteRevision{ID: doc.CurrentRevision, DocumentID: doc.ID, Body: nativeBody, BodyHash: "sha256:" + hex.EncodeToString(sum[:]), Author: author, CreatedAt: created, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}}
	native := collabsync.NewNativeStore(filepath.Join(supportDir, "collaboration.json"))
	if err := native.Update(func(state *collabsync.NativeState) error {
		state.Notes = append(state.Notes, doc)
		state.NoteRevisions = append(state.NoteRevisions, revision)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// The public snapshot intentionally includes saved destination metadata.
	// Use an opaque destination here, so the private path witnesses exercise
	// source/vault content boundaries rather than forbid that existing field.
	store := collabsync.NewOperationsStore(filepath.Join(supportDir, "collaboration-operations.json"), collabsync.ClockFunc(func() time.Time { return created }))
	binding := collabsync.Binding{
		ID: "catalog-binding", Connection: collabsync.ConnectionRef{Provider: collabsync.LocalMarkdownProvider, Account: "folder", Profile: "fixture"},
		LocalProjectID: target.ProjectID, RemoteContainer: "opaque-local-destination", Direction: collabsync.DirectionPush,
		Authority: collabsync.AuthorityLocalPrimary, Mapping: collabsync.LocalMarkdownMapping(),
	}
	caps := collabsync.LocalMarkdownCapabilities()
	const credentialReference = "CATALOG_CREDENTIAL_REFERENCE_CANARY"
	if err := store.SaveBinding(binding, collabsync.CredentialReference{Profile: binding.Connection.Profile, Reference: credentialReference}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	source := collabsync.Source{
		Kind: collabsync.ArtifactComment, ID: "catalog-comment", Revision: "comment-revision",
		Target: target, Body: "queued-comment-body-canary", Visibility: collabsync.VisibilityProject,
		Provenance:  collabsync.Provenance{Origin: collabsync.OriginLocal},
		Attachments: []collabsync.AttachmentRef{{ID: "file-reference", Name: "attachment-filename-canary.md", Digest: "sha256:file"}},
	}
	source.Target.DisplayPath = filepath.Join(vault, "unrelated-note.md")
	preview, err := store.Preview(source, binding.ID, caps, collabsync.OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	review, err := collabsync.ReviewOutbound(preview, caps.EvidenceRevision, collabsync.PrivacyReviewInput{
		SyncPosture: collabsync.SyncPostureBound, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal},
		ProviderPosture: privacy.StatusLocal, DestinationVisibility: collabsync.VisibilityProject,
		ProviderRetention: collabsync.RetentionLocalFilesystem, PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported},
		Acknowledged: true,
	})
	if err != nil || !review.Allowed {
		t.Fatalf("fixture review was not allowed: error=%v denials=%v", err, review.Denials)
	}
	queued, _, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, review, review.Digest)
	if err != nil {
		t.Fatal(err)
	}

	// Convict the witness before using it for a no-write verdict. A deliberate
	// mutation in the temp vault must change the snapshot; restore its bytes
	// and take the actual baseline only after this negative control.
	witness := filepath.Join(vault, "unrelated-note.md")
	control := collaborationFileModesTree(t, c.home)
	if err := os.WriteFile(witness, []byte("deliberate-control-mutation"), 0o640); err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(control, collaborationFileModesTree(t, c.home)) {
		t.Fatal("filesystem witness failed to detect a known content mutation")
	}
	if err := os.WriteFile(witness, []byte(canaries[witness]), 0o640); err != nil {
		t.Fatal(err)
	}
	before := collaborationFileModesTree(t, c.home)
	env := []string{"COMMANDEM_HOME=" + supportDir}
	first := collaborationFileModesCatalog(t, c, env)
	second := collaborationFileModesCatalog(t, c, env)
	if first != second {
		t.Fatal("repeated populated catalog reads changed JSON bytes")
	}
	for _, forbidden := range []string{c.home, vault, nativeBody, doc.Title, source.Body, source.Target.DisplayPath, source.Attachments[0].Name, credentialReference, queued.IdempotencyKey} {
		if strings.Contains(first, forbidden) {
			t.Fatalf("catalog leaked private evidence %q", forbidden)
		}
	}
	for _, body := range canaries {
		if strings.Contains(first, body) {
			t.Fatal("catalog imported a vault canary")
		}
	}
	var response struct {
		Snapshot collabsync.CollaborationSurfaceSnapshot `json:"collaboration_sync"`
	}
	if err := json.Unmarshal([]byte(first), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Snapshot.Bindings) != 1 || len(response.Snapshot.Operations) != 1 || response.Snapshot.Operations[0].ID != queued.ID || response.Snapshot.Operations[0].State != collabsync.DeliveryQueued || response.Snapshot.Operations[0].Attempts != 0 || !response.Snapshot.Bindings[0].CredentialConfigured {
		t.Fatalf("catalog failed to inspect the existing queued fixture: %+v", response.Snapshot)
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, c.home)) {
		t.Fatal("catalog changed state/vault bytes, entries, modes, links or mtimes")
	}
}

func collaborationFileModesCatalog(t *testing.T, c *cli, env []string) string {
	t.Helper()
	out, stderr, code := c.runEnv(env, "sync", "collaboration", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("catalog exit=%d stderr=%s", code, stderr)
	}
	var response struct {
		SchemaVersion int                                     `json:"schema_version"`
		Action        collabsync.SurfaceAction                `json:"action"`
		Snapshot      collabsync.CollaborationSurfaceSnapshot `json:"collaboration_sync"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatalf("decode real CLI catalog: %v", err)
	}
	if response.SchemaVersion != collabsync.CollaborationSurfaceSchemaVersion || response.Action != collabsync.SurfaceContract || len(response.Snapshot.Adapters) != 4 {
		t.Fatalf("file modes changed the existing catalog envelope: %+v", response)
	}
	if err := collabsync.ValidateCollaborationSurface(response.Snapshot); err != nil {
		t.Fatal(err)
	}
	var local *collabsync.AdapterRecord
	for i := range response.Snapshot.Adapters {
		adapter := &response.Snapshot.Adapters[i]
		if adapter.ID == collabsync.LocalMarkdownProvider {
			local = adapter
		} else {
			if len(adapter.FileModes) != 0 {
				t.Fatalf("non-file-mode transport advertised file modes: %+v", adapter)
			}
			switch adapter.ID {
			case "adversarial_fake":
				if !adapter.TestOnly || adapter.Status != collabsync.AdapterTestOnly {
					t.Fatal("fake lost its test-only posture")
				}
			case collabsync.GenericGitProvider, collabsync.WebDAVManagedFilesProvider:
				if adapter.TestOnly || adapter.Status != collabsync.AdapterReference || !adapter.Network {
					t.Fatal("network reference has a dishonest posture")
				}
				expected := collabsync.GitAdapterCapabilities()
				if adapter.ID == collabsync.WebDAVManagedFilesProvider {
					expected = collabsync.WebDAVManagedFilesCapabilities()
				}
				if !reflect.DeepEqual(adapter.Capabilities, expected) || len(adapter.Limitations) == 0 {
					t.Fatal("compiled catalog lost reference evidence")
				}
				t.Logf("compiled CLI reference provider=%s evidence=%s status=%s", adapter.ID, adapter.Capabilities.EvidenceRevision, adapter.Status)
			default:
				t.Fatalf("catalog invented an unimplemented transport: %s", adapter.ID)
			}
		}
	}
	if local == nil || local.Status != collabsync.AdapterReference || local.Network || local.TestOnly || local.Credential != "none" || !reflect.DeepEqual(local.Capabilities, collabsync.LocalMarkdownCapabilities()) {
		t.Fatalf("real CLI changed Local Markdown capability evidence: %+v", local)
	}
	modes := map[string]collabsync.AdapterFileModeRecord{}
	for _, mode := range local.FileModes {
		if mode.Transport != local.ID || mode.Scope == "" || mode.Conformance == "" || len(mode.Limitations) == 0 {
			t.Fatalf("real CLI omitted mode evidence boundaries: %+v", mode)
		}
		if _, exists := modes[mode.ID]; exists {
			t.Fatalf("real CLI repeated file mode %q", mode.ID)
		}
		modes[mode.ID] = mode
	}
	if len(modes) != 2 || modes["directory"].ID == "" || modes["obsidian_vault"].ID == "" {
		t.Fatalf("real CLI omitted implemented file modes: %+v", modes)
	}
	obsidian := modes["obsidian_vault"]
	if !strings.Contains(obsidian.Scope, "Commandem/notes") || !strings.Contains(obsidian.Scope, "Commandem/comments") || !strings.Contains(strings.ToLower(obsidian.Conformance), "synthetic") {
		t.Fatalf("catalog widened Obsidian namespace or hid synthetic evidence: %+v", obsidian)
	}
	return out
}

type collaborationFileModesEntry struct {
	Mode    fs.FileMode
	ModTime int64
	Content string
	Link    string
}

func collaborationFileModesTree(t *testing.T, root string) map[string]collaborationFileModesEntry {
	t.Helper()
	entries := map[string]collaborationFileModesEntry{}
	err := filepath.WalkDir(root, func(path string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := item.Info()
		if err != nil {
			return err
		}
		entry := collaborationFileModesEntry{Mode: info.Mode(), ModTime: info.ModTime().UnixNano()}
		if info.Mode()&os.ModeSymlink != 0 {
			entry.Link, err = os.Readlink(path)
		} else if info.Mode().IsRegular() {
			var raw []byte
			raw, err = os.ReadFile(path)
			entry.Content = string(raw)
		}
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		entries[relative] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return entries
}
