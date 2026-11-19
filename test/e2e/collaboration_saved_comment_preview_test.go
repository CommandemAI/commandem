package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

const savedCommentPreviewCLIFlag615 = "--preview-saved-local-markdown-comment"
const savedCommentPreviewCLIBody615 = "SUPPLIED_CLI_COMMENT_BODY_CANARY_615"

func newSavedCommentPreviewCLI615(t *testing.T) (*bindingSetupCLI, collabsync.SavedLocalMarkdownCommentRequest, collabsync.CapabilityBinding) {
	t.Helper()
	f := newBindingSetupCLI(t)
	_, setup := f.preview(f.request)
	f.apply(setup)
	raw, err := os.ReadFile(filepath.Join(f.support, "collaboration-operations.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state collabsync.OperationsState
	if err := json.Unmarshal(raw, &state); err != nil || collabsync.ValidateOperationsState(state) != nil || len(state.CapabilityBindings) != 1 {
		t.Fatal("real CLI setup did not save a valid destination")
	}
	binding := state.CapabilityBindings[0]
	// Explicit fixture path, never the test process's default user store.
	native := collabsync.NewNativeStore(filepath.Join(f.support, "collaboration.json"))
	target := collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: binding.LocalProject, ObjectID: binding.LocalProject}
	entry, err := native.AddComment(target, collabsync.CommentMutation{Body: savedCommentPreviewCLIBody615, Visibility: collabsync.VisibilityProject, Author: collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-owner"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := native.AddComment(target, collabsync.CommentMutation{Body: "UNRELATED_CLI_NATIVE_BODY_CANARY_615", Author: collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-owner"}}); err != nil {
		t.Fatal(err)
	}
	view, err := native.ReadThread(target)
	if err != nil {
		t.Fatal(err)
	}
	source, err := collabsync.SourceFromComment(view.Thread, entry)
	if err != nil {
		t.Fatal(err)
	}
	request := collabsync.SavedLocalMarkdownCommentRequest{SchemaVersion: 1, BindingID: binding.ID, ContractDigest: binding.ContractDigest, Source: source, PrivacyMode: privacy.ModeStandard, Acknowledged: true}
	return f, request, binding
}

func savedCommentPreviewCLIPlan615(t *testing.T, out string) collabsync.SavedLocalMarkdownCommentPlan {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatalf("decode actual CLI response: %v", err)
	}
	if len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatalf("actual standalone preview envelope changed: %s", out)
	}
	var plan collabsync.SavedLocalMarkdownCommentPlan
	if err := json.Unmarshal(envelope["saved_local_markdown_comment_plan"], &plan); err != nil || plan.SchemaVersion != 1 || plan.ApplyAvailable {
		t.Fatalf("actual CLI omitted preview-only plan: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(envelope["saved_local_markdown_comment_plan"], &fields); err != nil || string(fields["apply_available"]) != "false" {
		t.Fatal("actual wire omitted apply_available:false")
	}
	for _, canary := range []string{"UNRELATED_CLI_NATIVE_BODY_CANARY_615", "private-note-body-canary"} {
		if strings.Contains(out, canary) {
			t.Fatal("actual CLI copied unrelated content into preview")
		}
	}
	return plan
}

func savedCommentPreviewCLIUnchanged615(t *testing.T, f *bindingSetupCLI, before map[string]collaborationFileModesEntry) {
	t.Helper()
	f.noProvider()
	if after := collaborationFileModesTree(t, f.c.home); !reflect.DeepEqual(before, after) {
		t.Fatal("actual CLI changed fixture bytes, modes, mtimes, links or inventory")
	}
}

func TestSavedLocalMarkdownCommentPreviewCLIFileStdinAndPackageParity(t *testing.T) {
	t.Parallel()
	f, request, binding := newSavedCommentPreviewCLI615(t)
	input := bindingSetupJSON(t, request)
	path := filepath.Join(f.c.home, "saved-comment-request.json")
	f.write(path, input)
	before := collaborationFileModesTree(t, f.c.home)
	stdinOut, stderr, code := f.run(input, "sync", "collaboration", savedCommentPreviewCLIFlag615, "-", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("actual stdin preview failed: exit=%d stderr=%s", code, stderr)
	}
	plan := savedCommentPreviewCLIPlan615(t, stdinOut)
	out, stderr, code := f.run(nil, "sync", "collaboration", savedCommentPreviewCLIFlag615, path, "--json", "--dry-run")
	if code != 0 || stderr != "" || out != stdinOut || !strings.Contains(out, savedCommentPreviewCLIBody615) {
		t.Fatalf("actual file/stdin exact review drift: exit=%d stderr=%s", code, stderr)
	}
	store := collabsync.NewOperationsStore(filepath.Join(f.support, "collaboration-operations.json"), nil)
	want, err := collabsync.InspectSavedLocalMarkdownComment(store, request)
	if err != nil {
		t.Fatal(err)
	}
	// Compare every transported field. RawMessage whitespace is not promised
	// by the semantic snapshot contract and is compacted by the JSON encoder.
	planEqual := bytes.Equal(bindingSetupJSON(t, want), bindingSetupJSON(t, plan))
	bindingEqual := bytes.Equal(bindingSetupJSON(t, binding), bindingSetupJSON(t, plan.Binding))
	if !planEqual || !bindingEqual || !plan.Review.Allowed || plan.Preview.Direction != collabsync.DirectionPush {
		t.Fatalf("actual binary changed package proof or selected configuration: plan_wire_equal=%t binding_wire_equal=%t allowed=%t direction=%s", planEqual, bindingEqual, plan.Review.Allowed, plan.Preview.Direction)
	}
	savedCommentPreviewCLIUnchanged615(t, f, before)
	out, stderr, code = f.run(nil, "sync", "collaboration", savedCommentPreviewCLIFlag615, path, "--json=false")
	if code != 0 || stderr != "" || !strings.Contains(out, "apply available: false") || !strings.Contains(out, "complete binding snapshot proof: "+plan.BindingSnapshotDigest) || !strings.Contains(out, "preview plan proof: "+plan.Digest) {
		t.Fatalf("actual plain proof boundary missing: exit=%d stderr=%s", code, stderr)
	}
	for _, canary := range []string{savedCommentPreviewCLIBody615, "UNRELATED_CLI_NATIVE_BODY_CANARY_615", "private-note-body-canary"} {
		if strings.Contains(out, canary) {
			t.Fatal("actual plain preview leaked content")
		}
	}
	savedCommentPreviewCLIUnchanged615(t, f, before)
}

func TestSavedLocalMarkdownCommentPreviewCLIChangedFlagsAndRoutingAreReadOnly(t *testing.T) {
	t.Parallel()
	for _, extra := range [][]string{{"--apply-local-markdown="}, {"--preview-binding-removal="}, {"--approve-digest="}, {"--apply-migration=false"}, {"--connection-profile="}, {"--preview-task="}} {
		t.Run(strings.Join(extra, " "), func(t *testing.T) {
			t.Parallel()
			f := newBindingSetupCLI(t)
			before := collaborationFileModesTree(t, f.c.home)
			args := append([]string{"sync", "collaboration", savedCommentPreviewCLIFlag615, "PRIVATE_INPUT_PATH_CANARY_615"}, extra...)
			out, stderr, code := f.run(nil, args...)
			bindingSetupRequireRefusal(t, out, stderr, code, 2)
			name, _, _ := strings.Cut(strings.TrimPrefix(extra[0], "--"), "=")
			cause := "commandem: --" + name + " is not used by standalone saved Local Markdown Comment preview\n"
			if name == "preview-task" {
				cause = "commandem: --preview-task is only used with sync planning\n"
			}
			if stderr != cause || strings.Contains(stderr, "PRIVATE_INPUT_PATH_CANARY_615") {
				t.Fatal("actual Changed-flag refusal did not precede input")
			}
			savedCommentPreviewCLIUnchanged615(t, f, before)
		})
	}
	for _, target := range []string{"planning", "notion", "linear"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			f := newBindingSetupCLI(t)
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(nil, "sync", target, savedCommentPreviewCLIFlag615+"=")
			bindingSetupRequireRefusal(t, out, stderr, code, 2)
			savedCommentPreviewCLIUnchanged615(t, f, before)
		})
	}
}

func TestSavedLocalMarkdownCommentPreviewCLIDispatchPrecedesLegacyApply(t *testing.T) {
	t.Parallel()
	f, request, _ := newSavedCommentPreviewCLI615(t)
	directory := filepath.Join(f.c.home, "legacy-guard-only-destination")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	legacy, err := collabsync.PrepareLocalMarkdownWrite(collabsync.LocalMarkdownWriteRequest{SchemaVersion: 1, BindingID: "legacy-guard-only", Account: "fixture-account", Profile: "fixture-profile", Directory: directory, Source: request.Source, Operation: collabsync.OperationCreate, PrivacyMode: privacy.ModeStandard, Acknowledged: true})
	if err != nil || !legacy.Review.Allowed {
		t.Fatalf("controlled legacy Apply plan invalid: %v", err)
	}
	path := filepath.Join(f.c.home, "legacy-guard-only-plan.json")
	f.write(path, bindingSetupJSON(t, legacy))
	before := collaborationFileModesTree(t, f.c.home)
	out, stderr, code := f.run(bindingSetupJSON(t, request), "sync", "collaboration", savedCommentPreviewCLIFlag615, "-", "--apply-local-markdown", path, "--approve-digest", legacy.Review.Digest, "--json")
	changed := !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home))
	if code != 2 || changed || out != "" || !strings.Contains(stderr, "standalone saved Local Markdown Comment preview") {
		t.Fatalf("actual first dispatch reached legacy Apply: exit=%d fixture_changed=%t stderr=%s", code, changed, stderr)
	}
	f.noProvider()
}

func TestSavedLocalMarkdownCommentPreviewCLIStrictInputsDoNotLeakOrWrite(t *testing.T) {
	t.Parallel()
	f, request, _ := newSavedCommentPreviewCLI615(t)
	raw := bindingSetupJSON(t, request)
	for _, control := range []struct {
		name string
		raw  []byte
	}{
		{"unknown override", append([]byte(`{"directory":"PRIVATE_IMPORTED_CANARY_615",`), raw[1:]...)},
		{"duplicate source", bytes.Replace(raw, []byte(`"source":{`), []byte(`"source":{"\u0062ody":"PRIVATE_IMPORTED_CANARY_615",`), 1)},
		{"case alias", bytes.Replace(raw, []byte(`"body"`), []byte(`"Body"`), 1)},
		{"invalid UTF8", bytes.Replace(raw, []byte(savedCommentPreviewCLIBody615), []byte{0xff}, 1)},
		{"malformed surrogate", bytes.Replace(raw, []byte(savedCommentPreviewCLIBody615), []byte(`PRIVATE_IMPORTED_CANARY_615\ud800`), 1)},
		{"trailing", append(append([]byte{}, raw...), []byte(` {"private":"PRIVATE_IMPORTED_CANARY_615"}`)...)},
	} {
		t.Run(control.name, func(t *testing.T) {
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(control.raw, "sync", "collaboration", savedCommentPreviewCLIFlag615, "-", "--json")
			bindingSetupRequireRefusal(t, out, stderr, code, 1)
			if strings.Contains(stderr, "CANARY_615") || strings.Contains(stderr, f.c.home) {
				t.Fatal("actual strict diagnostics leaked imported content/path")
			}
			savedCommentPreviewCLIUnchanged615(t, f, before)
		})
	}
}

func TestSavedLocalMarkdownCommentPreviewCLIPrivacyAndUnsafeStateRemainReadOnly(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"private-default", "scan-no-ack", "credential-block", "incognito-corrupt", "corrupt", "old", "future", "missing", "future-request", "wrong-digest"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			f, request, _ := newSavedCommentPreviewCLI615(t)
			statePath := filepath.Join(f.support, "collaboration-operations.json")
			isReview := false
			switch kind {
			case "private-default":
				request.Source.Visibility = collabsync.VisibilityPrivate
				isReview = true
			case "scan-no-ack":
				request.Source.Body = "Synthetic shape: 000-00-0000"
				request.Acknowledged = false
				isReview = true
			case "credential-block":
				request.Source.Body = "Synthetic ghp_" + strings.Repeat("x", 36)
				isReview = true
			case "incognito-corrupt":
				request.PrivacyMode = privacy.ModeIncognito
				f.write(statePath, []byte("{PRIVATE_STATE_CANARY_615"))
			case "corrupt":
				f.write(statePath, []byte("{PRIVATE_STATE_CANARY_615"))
			case "old", "future":
				raw, err := os.ReadFile(statePath)
				if err != nil {
					t.Fatal(err)
				}
				var state collabsync.OperationsState
				if err := json.Unmarshal(raw, &state); err != nil {
					t.Fatal(err)
				}
				if kind == "old" {
					state.SchemaVersion--
				} else {
					state.SchemaVersion++
				}
				f.write(statePath, bindingSetupJSON(t, state))
			case "missing":
				if err := os.Remove(statePath); err != nil {
					t.Fatal(err)
				}
			case "future-request":
				request.SchemaVersion++
			case "wrong-digest":
				request.ContractDigest = "sha256:" + strings.Repeat("0", 64)
			}
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(bindingSetupJSON(t, request), "sync", "collaboration", savedCommentPreviewCLIFlag615, "-", "--json")
			if isReview {
				if code != 0 || stderr != "" {
					t.Fatalf("actual blocked review hidden: exit=%d stderr=%s", code, stderr)
				}
				plan := savedCommentPreviewCLIPlan615(t, out)
				if plan.Review.Allowed || len(plan.Review.Denials) == 0 || plan.ApplyAvailable {
					t.Fatal("actual privacy refusal became a ready/apply operation")
				}
			} else {
				bindingSetupRequireRefusal(t, out, stderr, code, 1)
				if strings.Contains(stderr, "CANARY_615") || strings.Contains(stderr, f.c.home) || (kind == "incognito-corrupt" && !strings.Contains(stderr, "Incognito")) {
					t.Fatal("actual state/Incognito refusal exposed or parsed unsafe content")
				}
			}
			savedCommentPreviewCLIUnchanged615(t, f, before)
		})
	}
}
