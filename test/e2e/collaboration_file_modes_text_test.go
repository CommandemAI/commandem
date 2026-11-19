package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestCollaborationFileModesTextCLIShowsCompleteStaticEvidenceWithoutWrites(t *testing.T) {
	t.Parallel()
	for _, populated := range []bool{false, true} {
		t.Run(fmt.Sprintf("populated=%t", populated), func(t *testing.T) {
			c := newCLI(t)
			supportDir := filepath.Join(c.home, "support")
			forbidden := []string{c.home}
			if populated {
				forbidden = append(forbidden, collaborationFileModesTextFixture(t, c.home, supportDir)...)
			}
			env := []string{"COMMANDEM_HOME=" + supportDir}
			before := collaborationFileModesTree(t, c.home)
			jsonBefore := collaborationFileModesCatalog(t, c, env)
			var response struct {
				Snapshot collabsync.CollaborationSurfaceSnapshot `json:"collaboration_sync"`
			}
			if err := json.Unmarshal([]byte(jsonBefore), &response); err != nil {
				t.Fatal(err)
			}
			text, stderr, code := c.runEnv(env, "sync", "collaboration")
			if code != 0 || stderr != "" {
				t.Fatalf("text catalog exit=%d stderr=%s", code, stderr)
			}
			if !strings.HasPrefix(text, "Collaboration Sync contract\n") || strings.Count(text, "File modes (static file compatibility;") != 1 {
				t.Fatalf("static evidence boundary missing or duplicated: %s", text)
			}
			for _, adapter := range response.Snapshot.Adapters {
				qualifier := string(adapter.Status)
				if adapter.TestOnly {
					qualifier += ", test only"
				}
				header := fmt.Sprintf("  %-18s %s (%s; network=%t)\n", adapter.ID, adapter.Label, qualifier, adapter.Network)
				if strings.Count(text, header) != 1 {
					t.Fatalf("existing provider header was changed or duplicated: %q", header)
				}
				for _, mode := range adapter.FileModes {
					identity := fmt.Sprintf("%q: %q (transport=%q)", mode.ID, mode.Label, mode.Transport)
					if strings.Count(text, identity) != 1 {
						t.Fatalf("text omitted or duplicated file mode identity: %q", identity)
					}
					for _, field := range []string{"Scope: " + strconv.Quote(mode.Scope), "Evidence: " + strconv.Quote(mode.Conformance)} {
						if !strings.Contains(text, field+"\n") {
							t.Fatalf("text omitted complete quoted mode evidence: %q", field)
						}
					}
					for _, limit := range mode.Limitations {
						if !strings.Contains(text, "Limit: "+strconv.Quote(limit)+"\n") {
							t.Fatalf("text omitted a complete quoted limitation: %q", limit)
						}
					}
				}
			}
			counts := fmt.Sprintf("  %d binding(s), %d operation(s), %d pending inbound event(s), %d conflict(s), %d receipt(s)\n", len(response.Snapshot.Bindings), len(response.Snapshot.Operations), len(response.Snapshot.Inbox), len(response.Snapshot.Conflicts), len(response.Snapshot.Receipts))
			if !strings.HasSuffix(text, counts) || (populated && len(response.Snapshot.Bindings) != 1) {
				t.Fatalf("runtime counts drifted from the inspected snapshot: %s", text)
			}
			for _, value := range forbidden {
				if strings.Contains(text, value) {
					t.Fatalf("text catalog exposed a private fixture value %q", value)
				}
			}
			second, stderr, code := c.runEnv(env, "sync", "collaboration")
			if code != 0 || stderr != "" || second != text {
				t.Fatalf("repeated text catalog changed: exit=%d stderr=%s", code, stderr)
			}
			if jsonAfter := collaborationFileModesCatalog(t, c, env); jsonAfter != jsonBefore {
				t.Fatal("plain-text rendering changed the JSON catalog")
			}
			if !reflect.DeepEqual(before, collaborationFileModesTree(t, c.home)) {
				t.Fatal("text/JSON catalog reads changed fixture bytes, modes, mtimes or entries")
			}
		})
	}
}

func TestCollaborationFileModesTextCLIRefusesBeforePrintingPartialCatalog(t *testing.T) {
	t.Parallel()
	for _, corrupt := range []bool{false, true} {
		t.Run(fmt.Sprintf("corrupt=%t", corrupt), func(t *testing.T) {
			c := newCLI(t)
			supportDir := filepath.Join(c.home, "support")
			args := []string{"sync", "collaboration", "--approve-digest", "unreviewed"}
			wantCode := 2
			if corrupt {
				if err := os.MkdirAll(supportDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(supportDir, "collaboration-operations.json"), []byte("{invalid"), 0o600); err != nil {
					t.Fatal(err)
				}
				args = []string{"sync", "collaboration"}
				wantCode = 1
			}
			before := collaborationFileModesTree(t, c.home)
			out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + supportDir}, args...)
			if code != wantCode || out != "" || !strings.HasPrefix(stderr, "commandem:") {
				t.Fatalf("refusal emitted partial catalog or wrong exit: code=%d out=%q stderr=%q", code, out, stderr)
			}
			if !reflect.DeepEqual(before, collaborationFileModesTree(t, c.home)) {
				t.Fatal("refused catalog invocation changed or quarantined fixture state")
			}
		})
	}
}

func collaborationFileModesTextFixture(t *testing.T, home, supportDir string) []string {
	t.Helper()
	vault := filepath.Join(home, "private-vault-path-canary")
	canaries := map[string]string{
		filepath.Join(vault, ".obsidian", "workspace.json"):   `{"private":"text-vault-settings-canary"}`,
		filepath.Join(vault, "unrelated.md"):                  "text-unrelated-note-canary",
		filepath.Join(vault, "Commandem", "notes", "kept.md"): "text-managed-note-canary",
	}
	for path, body := range canaries {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	created := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	const body = "text-native-private-body-canary"
	sum := sha256.Sum256([]byte(body))
	author := collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-author"}
	target := collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "text-project", ObjectID: "text-project"}
	doc := collabsync.NoteDocument{ID: "text-native-note", Target: target, Title: "text-native-private-title-canary", CurrentRevision: "text-native-revision", Visibility: collabsync.VisibilityPrivate, CreatedBy: author, CreatedAt: created}
	revision := collabsync.NoteRevision{ID: doc.CurrentRevision, DocumentID: doc.ID, Body: body, BodyHash: "sha256:" + hex.EncodeToString(sum[:]), Author: author, CreatedAt: created, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}}
	native := collabsync.NewNativeStore(filepath.Join(supportDir, "collaboration.json"))
	if err := native.Update(func(state *collabsync.NativeState) error {
		state.Notes = append(state.Notes, doc)
		state.NoteRevisions = append(state.NoteRevisions, revision)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	store := collabsync.NewOperationsStore(filepath.Join(supportDir, "collaboration-operations.json"), collabsync.ClockFunc(func() time.Time { return created }))
	binding := collabsync.Binding{
		ID: "text-binding", Connection: collabsync.ConnectionRef{Provider: collabsync.LocalMarkdownProvider, Account: "folder", Profile: "fixture"},
		LocalProjectID: target.ProjectID, RemoteContainer: "opaque-text-destination", Direction: collabsync.DirectionPush,
		Authority: collabsync.AuthorityLocalPrimary, Mapping: collabsync.LocalMarkdownMapping(),
	}
	const credential = "TEXT_CREDENTIAL_REFERENCE_CANARY"
	if err := store.SaveBinding(binding, collabsync.CredentialReference{Profile: binding.Connection.Profile, Reference: credential}, collabsync.LocalMarkdownCapabilities().EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	forbidden := []string{vault, body, doc.Title, credential, binding.RemoteContainer}
	for _, value := range canaries {
		forbidden = append(forbidden, value)
	}
	return forbidden
}
