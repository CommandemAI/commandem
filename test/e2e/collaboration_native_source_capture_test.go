package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

const nativeSourceCLIFlag615 = "--inspect-native-source"
const nativeSourceCLINoteBody615 = "SELECTED_NATIVE_NOTE_BODY_615"
const nativeSourceCLICommentBody615 = "SELECTED_NATIVE_COMMENT_BODY_615"
const nativeSourceCLIUnrelated615 = "UNRELATED_NATIVE_SOURCE_CONTENT_615"

type nativeSourceCLIFixture615 struct {
	f        *bindingSetupCLI
	store    *collabsync.NativeStore
	target   collabsync.TargetRef
	document collabsync.NoteDocument
	comment  collabsync.CommentEntry
}

func nativeSourceCLIHash615(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// The setup helper supplies only isolated paths and available tool tripwires.
// No binding preview, operations setup, agent or export command is invoked.
func newNativeSourceCLI615(t *testing.T) nativeSourceCLIFixture615 {
	t.Helper()
	f := newBindingSetupCLI(t)
	store := collabsync.NewNativeStore(filepath.Join(f.support, "collaboration.json"))
	target := collabsync.TargetRef{Kind: collabsync.TargetMission, ProjectID: "native-source-project", ObjectID: "m-bf5eb082", DisplayPath: "PRIVATE_NATIVE_DISPLAY_PATH_615"}
	author := collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-owner"}
	mentioned := collabsync.AuthorRef{Kind: collabsync.AuthorProviderUser, ID: "fixture-reviewer", Provider: "fixture_service", Account: "fixture_account"}
	created := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	revision := collabsync.NoteRevision{
		ID: "native-note-revision", DocumentID: "native-note", Body: nativeSourceCLINoteBody615,
		BodyHash: nativeSourceCLIHash615([]byte(nativeSourceCLINoteBody615)), Author: author, CreatedAt: created,
		Provenance:  collabsync.Provenance{Origin: collabsync.OriginLegacy, Provider: "PRIVATE_NATIVE_PROVENANCE_615", Account: "fixture_account", RemoteID: "legacy-note"},
		Mentions:    []collabsync.MentionRef{{ID: "native-mention", Label: "PRIVATE_MENTION_LABEL_615", Author: mentioned}},
		Attachments: []collabsync.AttachmentRef{{ID: "native-attachment", Name: "PRIVATE_ATTACHMENT_NAME_615", MediaType: "text/plain", SizeBytes: 9007199254740993, Digest: "sha256:native-evidence"}},
		Tombstone:   true,
	}
	document := collabsync.NoteDocument{ID: revision.DocumentID, Target: target, Title: "PRIVATE_NOTE_TITLE_615", CurrentRevision: revision.ID, Visibility: collabsync.VisibilityPrivate, CreatedBy: author, CreatedAt: created}
	if err := store.Update(func(state *collabsync.NativeState) error {
		state.Notes = append(state.Notes, document)
		state.NoteRevisions = append(state.NoteRevisions, revision)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	parent, err := store.AddComment(target, collabsync.CommentMutation{Body: nativeSourceCLIUnrelated615, Author: author, Visibility: collabsync.VisibilityProject})
	if err != nil {
		t.Fatal(err)
	}
	comment, err := store.AddComment(target, collabsync.CommentMutation{Body: "Earlier native Comment", ParentID: parent.ID, Author: author, Visibility: collabsync.VisibilityProject})
	if err != nil {
		t.Fatal(err)
	}
	comment, err = store.EditComment(target, comment.ID, nativeSourceCLICommentBody615, author)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(state *collabsync.NativeState) error {
		for i := range state.Threads {
			if state.Threads[i].ID == comment.ThreadID {
				state.Threads[i].Resolved = true
			}
		}
		for i := range state.Comments {
			if state.Comments[i].ID == comment.ID {
				state.Comments[i].Mentions = revision.Mentions
				state.Comments[i].Attachments = revision.Attachments
				state.Comments[i].Reactions = []collabsync.ReactionRef{{Key: "eyes", Actor: mentioned}}
				state.Comments[i].Provenance = collabsync.Provenance{Origin: collabsync.OriginProvider, Provider: "PRIVATE_NATIVE_PROVENANCE_615", Account: "fixture_account", RemoteID: "remote-comment"}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return nativeSourceCLIFixture615{f: f, store: store, target: target, document: document, comment: comment}
}

func (f nativeSourceCLIFixture615) request(kind collabsync.ArtifactKind) collabsync.NativeSourceCaptureRequest {
	request := collabsync.NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: kind, Target: f.target}
	request.Target.DisplayPath = "IGNORED_CALLER_DISPLAY_PATH_615"
	if kind == collabsync.ArtifactNote {
		request.ArtifactID, request.ExpectedRevision = f.document.ID, f.document.CurrentRevision
	} else {
		request.ArtifactID, request.ExpectedRevision = f.comment.ID, f.comment.Revision
	}
	return request
}

func nativeSourceCLIResponse615(t *testing.T, out string) collabsync.NativeSourceCapture {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("real CLI did not return the standalone native-source inspection envelope")
	}
	var capture collabsync.NativeSourceCapture
	if err := json.Unmarshal(envelope["native_source_capture"], &capture); err != nil || capture.SchemaVersion != 1 || capture.NativeSchemaVersion != collabsync.NativeStoreSchemaVersion || capture.SourceDigest == "" || capture.StateDigest == "" {
		t.Fatal("real CLI omitted native Source or snapshot evidence")
	}
	if strings.Contains(out, nativeSourceCLIUnrelated615) || strings.Contains(out, "private-note-body-canary") || strings.Contains(out, "IGNORED_CALLER_DISPLAY_PATH_615") {
		t.Fatal("real CLI exposed unrelated content or substituted a caller presentation label")
	}
	return capture
}

func nativeSourceCLIUnchanged615(t *testing.T, f *bindingSetupCLI, before map[string]collaborationFileModesEntry) {
	t.Helper()
	f.noProvider()
	if after := collaborationFileModesTree(t, f.c.home); !reflect.DeepEqual(before, after) {
		t.Fatal("native inspection changed owned bytes, modes, mtimes, links or inventory")
	}
}

func nativeSourceCLIRefusal615(t *testing.T, f *bindingSetupCLI, payload []byte, code int, extra ...string) string {
	t.Helper()
	before := collaborationFileModesTree(t, f.c.home)
	args := append([]string{"sync", "collaboration", nativeSourceCLIFlag615, "-", "--json"}, extra...)
	out, stderr, gotCode := f.run(payload, args...)
	bindingSetupRequireRefusal(t, out, stderr, gotCode, code)
	for _, value := range []string{nativeSourceCLINoteBody615, nativeSourceCLICommentBody615, nativeSourceCLIUnrelated615, "IMPORTED_INPUT_CANARY_615", f.c.home} {
		if strings.Contains(stderr, value) {
			t.Fatal("native inspection refusal echoed private input or filesystem context")
		}
	}
	nativeSourceCLIUnchanged615(t, f, before)
	return stderr
}

func TestNativeSourceCaptureCLIFileStdinCurrentKindsAndPackageParity(t *testing.T) {
	t.Parallel()
	fixture := newNativeSourceCLI615(t)
	for _, kind := range []collabsync.ArtifactKind{collabsync.ArtifactNote, collabsync.ArtifactComment} {
		for _, mode := range []privacy.Mode{"", privacy.ModeStrict} {
			t.Run(string(kind)+"/"+string(mode), func(t *testing.T) {
				request := fixture.request(kind)
				request.PrivacyMode = mode
				payload := bindingSetupJSON(t, request)
				path := filepath.Join(fixture.f.c.home, "native-source-request.json")
				fixture.f.write(path, payload)
				before := collaborationFileModesTree(t, fixture.f.c.home)
				out, stderr, code := fixture.f.run(payload, "sync", "collaboration", nativeSourceCLIFlag615, "-", "--json", "--dry-run=false")
				if code != 0 || stderr != "" {
					t.Fatalf("healthy native capture must succeed: exit=%d stderr=%q", code, stderr)
				}
				capture := nativeSourceCLIResponse615(t, out)
				fileOut, fileErr, fileCode := fixture.f.run(nil, "sync", "collaboration", nativeSourceCLIFlag615, path, "--json", "--dry-run")
				if fileCode != 0 || fileErr != "" || fileOut != out {
					t.Fatal("actual file/stdin native capture differs")
				}
				want, err := collabsync.InspectNativeSource(fixture.store, request)
				if err != nil || !reflect.DeepEqual(capture, want) {
					t.Fatalf("actual CLI lost complete package Source/proof parity: %v", err)
				}
				raw, err := os.ReadFile(fixture.store.Path())
				if err != nil || capture.StateDigest != nativeSourceCLIHash615(raw) || capture.SourceDigest != nativeSourceCLIHash615(bindingSetupJSON(t, capture.Source)) || len(capture.Source.Attachments) != 1 || capture.Source.Attachments[0].SizeBytes != 9007199254740993 {
					t.Fatal("actual CLI changed exact raw-state or direct typed integer proof")
				}
				if capture.Source.Body == "" || !strings.Contains(out, capture.Source.Body) || capture.Source.Visibility == "" || capture.Source.Provenance.Provider != "PRIVATE_NATIVE_PROVENANCE_615" || len(capture.Source.Mentions) != 1 {
					t.Fatal("explicit content response stripped represented source metadata")
				}
				if kind == collabsync.ArtifactComment && (capture.Source.ParentID == "" || !capture.Source.Resolved || len(capture.Source.Reactions) != 1) {
					t.Fatal("actual Comment capture lost reply or thread metadata")
				}
				nativeSourceCLIUnchanged615(t, fixture.f, before)
			})
		}
	}
}

func TestNativeSourceCaptureCLIPlainQuotedMetadataOmitsContent(t *testing.T) {
	t.Parallel()
	fixture := newNativeSourceCLI615(t)
	for _, kind := range []collabsync.ArtifactKind{collabsync.ArtifactNote, collabsync.ArtifactComment} {
		t.Run(string(kind), func(t *testing.T) {
			request := fixture.request(kind)
			want, err := collabsync.InspectNativeSource(fixture.store, request)
			if err != nil {
				t.Fatal(err)
			}
			before := collaborationFileModesTree(t, fixture.f.c.home)
			out, stderr, code := fixture.f.run(bindingSetupJSON(t, request), "sync", "collaboration", nativeSourceCLIFlag615, "-", "--json=false")
			if code != 0 || stderr != "" {
				t.Fatalf("plain native capture exit=%d stderr=%q", code, stderr)
			}
			for _, value := range []string{want.Source.ID, want.Source.Revision, string(want.Source.Target.Kind), want.Source.Target.ProjectID, want.Source.Target.ObjectID} {
				if !strings.Contains(out, strconv.Quote(value)) {
					t.Fatal("plain exact native identities are not quoted")
				}
			}
			for _, private := range []string{nativeSourceCLINoteBody615, nativeSourceCLICommentBody615, nativeSourceCLIUnrelated615, "PRIVATE_NOTE_TITLE_615", "PRIVATE_NATIVE_DISPLAY_PATH_615", "PRIVATE_NATIVE_PROVENANCE_615", "PRIVATE_MENTION_LABEL_615", "PRIVATE_ATTACHMENT_NAME_615", "IGNORED_CALLER_DISPLAY_PATH_615"} {
				if strings.Contains(out, private) {
					t.Fatal("plain native capture exposed content-bearing fields")
				}
			}
			lower := strings.ToLower(out)
			if !strings.Contains(out, want.SourceDigest) || !strings.Contains(out, want.StateDigest) || !strings.Contains(lower, "point-in-time") || !strings.Contains(lower, "outbound approval") || !strings.Contains(lower, "future") {
				t.Fatal("plain capture omitted proofs or their local-only/currentness limits")
			}
			nativeSourceCLIUnchanged615(t, fixture.f, before)
		})
	}
}

func TestNativeSourceCaptureCLIExactSelectorsRefuseWithHealthyOpposite(t *testing.T) {
	t.Parallel()
	fixture := newNativeSourceCLI615(t)
	for _, kind := range []collabsync.ArtifactKind{collabsync.ArtifactNote, collabsync.ArtifactComment} {
		for _, treatment := range []string{"stale", "missing", "wrong-kind", "wrong-target-kind", "wrong-project", "wrong-object", "padded-id"} {
			t.Run(string(kind)+"/"+treatment, func(t *testing.T) {
				request := fixture.request(kind)
				switch treatment {
				case "stale":
					request.ExpectedRevision = "IMPORTED_INPUT_CANARY_615"
				case "missing":
					request.ArtifactID = "IMPORTED_INPUT_CANARY_615"
				case "wrong-kind":
					if kind == collabsync.ArtifactNote {
						request.ArtifactKind = collabsync.ArtifactComment
					} else {
						request.ArtifactKind = collabsync.ArtifactNote
					}
				case "wrong-target-kind":
					request.Target.Kind = collabsync.TargetCampaign
				case "wrong-project":
					request.Target.ProjectID = "IMPORTED_INPUT_CANARY_615"
				case "wrong-object":
					request.Target.ObjectID = "m-00000000"
				case "padded-id":
					request.ArtifactID += " "
				}
				nativeSourceCLIRefusal615(t, fixture.f, bindingSetupJSON(t, request), 1)
				out, stderr, code := fixture.f.run(bindingSetupJSON(t, fixture.request(kind)), "sync", "collaboration", nativeSourceCLIFlag615, "-", "--json")
				if code != 0 || stderr != "" || nativeSourceCLIResponse615(t, out).Source.ID != fixture.request(kind).ArtifactID {
					t.Fatal("healthy exact selector opposite failed after a refusal")
				}
			})
		}
	}
}

func TestNativeSourceCaptureCLINativeStateRefusalsPreserveOriginal(t *testing.T) {
	t.Parallel()
	for _, treatment := range []string{"corrupt", "old", "future", "missing", "directory", "symlink", "oversize"} {
		t.Run(treatment, func(t *testing.T) {
			fixture := newNativeSourceCLI615(t)
			path := fixture.store.Path()
			switch treatment {
			case "corrupt":
				fixture.f.write(path, []byte(`{"IMPORTED_INPUT_CANARY_615":`))
			case "old", "future":
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				version := "1"
				if treatment == "future" {
					version = "3"
				}
				fixture.f.write(path, bytes.Replace(raw, []byte(`"schema_version": 2`), []byte(`"schema_version": `+version), 1))
			case "missing", "directory", "symlink":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if treatment == "directory" {
					if err := os.Mkdir(path, 0o700); err != nil {
						t.Fatal(err)
					}
				} else if treatment == "symlink" {
					if err := os.Symlink(filepath.Join(fixture.f.c.home, "IMPORTED_INPUT_CANARY_615"), path); err != nil {
						t.Fatal(err)
					}
				}
			case "oversize":
				fixture.f.write(path, bytes.Repeat([]byte(" "), (8<<20)+1))
			}
			nativeSourceCLIRefusal615(t, fixture.f, bindingSetupJSON(t, fixture.request(collabsync.ArtifactComment)), 1)
		})
	}
}

func TestNativeSourceCaptureCLIIncognitoAndUnknownPrivacyRefuse(t *testing.T) {
	t.Parallel()
	for _, treatment := range []string{"directory", "broken-symlink", "unknown-mode"} {
		t.Run(treatment, func(t *testing.T) {
			fixture := newNativeSourceCLI615(t)
			request := fixture.request(collabsync.ArtifactComment)
			request.PrivacyMode = privacy.ModeIncognito
			if treatment == "unknown-mode" {
				request.PrivacyMode = privacy.Mode("IMPORTED_INPUT_CANARY_615")
			} else {
				if err := os.Remove(fixture.store.Path()); err != nil {
					t.Fatal(err)
				}
				if treatment == "directory" {
					if err := os.Mkdir(fixture.store.Path(), 0o700); err != nil {
						t.Fatal(err)
					}
				} else if err := os.Symlink(filepath.Join(fixture.f.c.home, "IMPORTED_INPUT_CANARY_615"), fixture.store.Path()); err != nil {
					t.Fatal(err)
				}
			}
			stderr := nativeSourceCLIRefusal615(t, fixture.f, bindingSetupJSON(t, request), 1)
			if treatment != "unknown-mode" && !strings.Contains(stderr, "Incognito") {
				t.Fatal("privacy refusal did not take precedence over unusable native state")
			}
		})
	}
}

func TestNativeSourceCaptureCLIChangedFlagsTargetsAndMissingSelectorAreEarly(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"collaboration", nativeSourceCLIFlag615 + "="},
		{"collaboration", nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615", "--approve-digest="},
		{"collaboration", nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615", "--apply-local-markdown="},
		{"collaboration", nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615", "--preview-saved-local-markdown-comment="},
		{"collaboration", nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615", "--apply-migration=false"},
		{"collaboration", nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615", "--connection-profile="},
		{"collaboration", nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615", "--credential-ref="},
		{"collaboration", nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615", "--api-key-file="},
		{"collaboration", nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615", "extra"},
		{"planning", nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615"},
		{"notion", nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615"},
		{"linear", nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615"},
		{nativeSourceCLIFlag615, "UNREAD_NATIVE_INPUT_615"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			f := newBindingSetupCLI(t)
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(nil, append([]string{"sync"}, args...)...)
			bindingSetupRequireRefusal(t, out, stderr, code, 2)
			if strings.Contains(stderr, "UNREAD_NATIVE_INPUT_615") || strings.Contains(strings.ToLower(stderr), "cannot open") {
				t.Fatal("standalone usage refusal did not precede selected input access")
			}
			nativeSourceCLIUnchanged615(t, f, before)
		})
	}
}

func TestNativeSourceCaptureCLIStrictImportedJSONRefusalsDoNotEcho(t *testing.T) {
	t.Parallel()
	fixture := newNativeSourceCLI615(t)
	base := bindingSetupJSON(t, fixture.request(collabsync.ArtifactComment))
	for _, treatment := range []string{"unknown", "duplicate", "case-alias", "trailing", "array", "invalid-utf8", "unpaired-surrogate", "oversize"} {
		t.Run(treatment, func(t *testing.T) {
			payload := append([]byte(nil), base...)
			switch treatment {
			case "unknown":
				payload = append([]byte(`{"IMPORTED_INPUT_CANARY_615":true,`), base[1:]...)
			case "duplicate":
				payload = append([]byte(`{"artifact_id":"IMPORTED_INPUT_CANARY_615",`), base[1:]...)
			case "case-alias":
				payload = bytes.Replace(payload, []byte(`"artifact_id"`), []byte(`"Artifact_ID"`), 1)
			case "trailing":
				payload = append(payload, []byte(` {"IMPORTED_INPUT_CANARY_615":true}`)...)
			case "array":
				payload = []byte(`[{"IMPORTED_INPUT_CANARY_615":true}]`)
			case "invalid-utf8":
				payload = bytes.Replace(payload, []byte(fixture.comment.ID), []byte{'I', 0xff, 'D'}, 1)
			case "unpaired-surrogate":
				payload = bytes.Replace(payload, []byte(fixture.comment.ID), []byte(`\ud800`), 1)
			case "oversize":
				payload = append(bytes.Repeat([]byte(" "), 2<<20), base...)
			}
			nativeSourceCLIRefusal615(t, fixture.f, payload, 1)
		})
	}
}

func TestNativeSourceCaptureCLIUnusableOperationsStateDoesNotAffectCapture(t *testing.T) {
	t.Parallel()
	for _, treatment := range []string{"corrupt", "future", "directory", "broken-symlink"} {
		t.Run(treatment, func(t *testing.T) {
			fixture := newNativeSourceCLI615(t)
			path := filepath.Join(fixture.f.support, "collaboration-operations.json")
			switch treatment {
			case "corrupt":
				fixture.f.write(path, []byte(`{"IMPORTED_INPUT_CANARY_615":`))
			case "future":
				fixture.f.write(path, []byte(`{"schema_version":999,"IMPORTED_INPUT_CANARY_615":true}`))
			case "directory":
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
			case "broken-symlink":
				if err := os.Symlink(filepath.Join(fixture.f.c.home, "IMPORTED_INPUT_CANARY_615"), path); err != nil {
					t.Fatal(err)
				}
			}
			before := collaborationFileModesTree(t, fixture.f.c.home)
			request := fixture.request(collabsync.ArtifactComment)
			out, stderr, code := fixture.f.run(bindingSetupJSON(t, request), "sync", "collaboration", nativeSourceCLIFlag615, "-", "--json")
			if code != 0 || stderr != "" || nativeSourceCLIResponse615(t, out).Source.ID != fixture.comment.ID {
				t.Fatal("read-only native capture incorrectly depends on operations state")
			}
			nativeSourceCLIUnchanged615(t, fixture.f, before)
		})
	}
}
