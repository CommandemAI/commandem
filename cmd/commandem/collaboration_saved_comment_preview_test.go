package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/spf13/pflag"
)

const savedCommentPreviewFlag615 = "--preview-saved-local-markdown-comment"
const savedCommentPreviewBody615 = "SUPPLIED_COMMENT_BODY_CANARY_615"

func newSavedCommentPreviewCobra615(t *testing.T) (collaborationBindingSetupFixture, collabsync.SavedLocalMarkdownCommentRequest, collabsync.CapabilityBinding) {
	t.Helper()
	f := newCollaborationBindingSetupFixture(t)
	setup, err := collabsync.PrepareLocalMarkdownBindingSetup(f.request)
	if err != nil {
		t.Fatal(err)
	}
	store := collabsync.DefaultOperationsStore()
	if _, err := collabsync.ApplyLocalMarkdownBindingSetup(store, setup, setup.Digest); err != nil {
		t.Fatal(err)
	}
	state, _, err := collabsync.InspectOperationsState(store)
	if err != nil || len(state.CapabilityBindings) != 1 {
		t.Fatalf("saved setup fixture was not delivered: %v", err)
	}
	binding := state.CapabilityBindings[0]
	native := collabsync.NewNativeStore(filepath.Join(f.support, "collaboration.json"))
	target := collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: binding.LocalProject, ObjectID: binding.LocalProject}
	entry, err := native.AddComment(target, collabsync.CommentMutation{Body: savedCommentPreviewBody615, Visibility: collabsync.VisibilityProject, Author: collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-owner"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := native.AddComment(target, collabsync.CommentMutation{Body: "UNRELATED_NATIVE_BODY_CANARY_615", Author: collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-owner"}}); err != nil {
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
	writeCollaborationBindingSetupJSON(t, f.requestPath, request)
	return f, request, binding
}

func savedCommentPreviewCobraPlan615(t *testing.T, out string) collabsync.SavedLocalMarkdownCommentPlan {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatalf("decode standalone preview: %v\n%s", err, out)
	}
	if len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatalf("standalone preview became an ordinary contract/apply envelope: %s", out)
	}
	var plan collabsync.SavedLocalMarkdownCommentPlan
	if err := json.Unmarshal(envelope["saved_local_markdown_comment_plan"], &plan); err != nil || plan.SchemaVersion != 1 || plan.ApplyAvailable {
		t.Fatalf("missing or apply-capable saved preview: %v\n%s", err, out)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(envelope["saved_local_markdown_comment_plan"], &fields); err != nil || string(fields["apply_available"]) != "false" {
		t.Fatal("apply_available:false must remain explicit")
	}
	for _, canary := range []string{"UNRELATED_NATIVE_BODY_CANARY_615", "Untouched synthetic note."} {
		if strings.Contains(out, canary) {
			t.Fatal("preview exposed unrelated native/destination content")
		}
	}
	return plan
}

func savedCommentPreviewWire615(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSavedLocalMarkdownCommentPreviewCobraFileStdinAndPackageParity(t *testing.T) {
	f, request, binding := newSavedCommentPreviewCobra615(t)
	before := collaborationBindingSetupTree(t, f.root)
	code, out := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, f.requestPath, "--json")
	if code != 0 {
		t.Fatalf("file preview exit=%d output=%s", code, out)
	}
	plan := savedCommentPreviewCobraPlan615(t, out)
	want, err := collabsync.InspectSavedLocalMarkdownComment(collabsync.DefaultOperationsStore(), request)
	if err != nil {
		t.Fatal(err)
	}
	// RawMessage indentation is compacted by JSON transport. Compare every
	// encoded field, not raw-buffer reflect equality or selected proof fields.
	planEqual := bytes.Equal(savedCommentPreviewWire615(t, want), savedCommentPreviewWire615(t, plan))
	bindingEqual := bytes.Equal(savedCommentPreviewWire615(t, binding), savedCommentPreviewWire615(t, plan.Binding))
	if !planEqual || !bindingEqual || !plan.Review.Allowed || plan.Preview.Direction != collabsync.DirectionPush {
		t.Fatalf("CLI changed the strict package preview: plan_wire_equal=%t binding_wire_equal=%t allowed=%t direction=%s", planEqual, bindingEqual, plan.Review.Allowed, plan.Preview.Direction)
	}
	if !strings.Contains(out, savedCommentPreviewBody615) {
		t.Fatal("explicit JSON review did not receive the supplied Comment content")
	}
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	withGateStdin(t, string(raw), func() {
		stdinCode, stdinOut := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, "-", "--json", "--dry-run=false")
		if stdinCode != 0 || stdinOut != out {
			t.Fatalf("file/stdin artifact changed: exit=%d", stdinCode)
		}
	})
	code, again := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, f.requestPath, "--json", "--dry-run")
	if code != 0 || again != out {
		t.Fatal("explicit dry-run changed the read-only artifact")
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestSavedLocalMarkdownCommentPreviewCobraPlainOutputQuotesMetadataAndProofs(t *testing.T) {
	f, request, binding := newSavedCommentPreviewCobra615(t)
	plan, err := collabsync.InspectSavedLocalMarkdownComment(collabsync.DefaultOperationsStore(), request)
	if err != nil {
		t.Fatal(err)
	}
	before := collaborationBindingSetupTree(t, f.root)
	code, out := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, f.requestPath, "--json=false")
	if code != 0 {
		t.Fatalf("plain preview exit=%d output=%s", code, out)
	}
	for _, text := range []string{"Saved Local Markdown Comment preview", "apply available: false", "apply unavailable", "stored contract proof: " + request.ContractDigest, "complete binding snapshot proof: " + plan.BindingSnapshotDigest, "preview plan proof: " + plan.Digest, "content review proof: " + plan.Review.Digest} {
		if !strings.Contains(out, text) {
			t.Fatalf("plain preview omitted its distinct proof/boundary label: %q", text)
		}
	}
	for _, value := range []string{binding.ID, binding.LocalProject, binding.RemoteContainer, binding.Account, binding.Profile} {
		if !strings.Contains(out, strconv.Quote(value)) {
			t.Fatal("plain selected identity was not quoted")
		}
	}
	for _, canary := range []string{savedCommentPreviewBody615, "UNRELATED_NATIVE_BODY_CANARY_615", "Untouched synthetic note."} {
		if strings.Contains(out, canary) {
			t.Fatal("plain preview leaked Comment or unrelated content")
		}
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestSavedLocalMarkdownCommentPreviewCobraChangedFlagsRefuseBeforeInput(t *testing.T) {
	syncCmd, _, err := newRootCmd().Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	var flags []string
	syncCmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Name != "preview-saved-local-markdown-comment" && flag.Name != "json" && flag.Name != "dry-run" {
			value := ""
			if flag.Value.Type() == "bool" {
				value = "false"
			}
			flags = append(flags, "--"+flag.Name+"="+value)
		}
	})
	if len(flags) < 30 {
		t.Fatal("incompatible Changed-flag inventory was not delivered")
	}
	for _, flag := range flags {
		t.Run(flag, func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			privatePath := filepath.Join(f.root, "UNREAD_PRIVATE_INPUT_CANARY_615")
			before := collaborationBindingSetupTree(t, f.root)
			code, out := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, privatePath, flag, "--json")
			name, _, _ := strings.Cut(strings.TrimPrefix(flag, "--"), "=")
			cause := "commandem: --" + name + " is not used by standalone saved Local Markdown Comment preview\n"
			switch name {
			case "inspect-git-workspace":
				// The earlier standalone Git inspection boundary refuses this
				// mixed operation before either private input can be opened.
				cause = "commandem: --preview-saved-local-markdown-comment is not used by standalone Git workspace inspection\n"
			case "preview-mission", "preview-campaign", "preview-task", "prepare-github-campaign":
				cause = "commandem: --" + name + " is only used with sync planning\n"
			case "github-login":
				cause = "commandem: --github-login is only used with sync planning --discover-github PROJECT\n"
			}
			if code != 2 || out != cause || strings.Contains(out, privatePath) {
				t.Fatalf("explicit empty/false flag did not refuse before private input: exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
	for _, args := range [][]string{
		{"collaboration", savedCommentPreviewFlag615 + "="},
		{"collaboration", savedCommentPreviewFlag615 + "= \t"},
		{"planning", savedCommentPreviewFlag615 + "="},
		{"notion", savedCommentPreviewFlag615 + "="},
		{"linear", savedCommentPreviewFlag615 + "="},
		{savedCommentPreviewFlag615 + "="},
		{"collaboration", "unexpected", savedCommentPreviewFlag615, "PRIVATE_INPUT_CANARY_615"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			before := collaborationBindingSetupTree(t, f.root)
			code, out := execVerb(t, append([]string{"sync"}, args...)...)
			if code != 2 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, "PRIVATE_INPUT_CANARY_615") {
				t.Fatalf("target/argument refusal did not precede input: exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

// This control is intentionally executable: the legacy plan is valid, but
// correct first dispatch must reject its mixed Apply flags before touching it.
// A privately authorized missing-dispatch mutant may write ONLY this TempDir.
func TestSavedLocalMarkdownCommentPreviewCobraDispatchPrecedesLegacyApply(t *testing.T) {
	f, request, _ := newSavedCommentPreviewCobra615(t)
	legacyDirectory := filepath.Join(f.root, "legacy-guard-only-destination")
	if err := os.Mkdir(legacyDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	legacy, err := collabsync.PrepareLocalMarkdownWrite(collabsync.LocalMarkdownWriteRequest{
		SchemaVersion: 1, BindingID: "legacy-guard-only", Account: "fixture-account", Profile: "fixture-profile",
		Directory: legacyDirectory, Source: request.Source, Operation: collabsync.OperationCreate,
		PrivacyMode: privacy.ModeStandard, Acknowledged: true,
	})
	if err != nil || !legacy.Review.Allowed {
		t.Fatalf("valid controlled legacy Apply treatment was not delivered: %v", err)
	}
	legacyPath := filepath.Join(f.root, "legacy-guard-only-plan.json")
	writeCollaborationBindingSetupJSON(t, legacyPath, legacy)
	before := collaborationBindingSetupTree(t, f.root)
	code, out := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, f.requestPath,
		"--apply-local-markdown", legacyPath, "--approve-digest", legacy.Review.Digest, "--json")
	changed := !reflect.DeepEqual(before, collaborationBindingSetupTree(t, f.root))
	if code != 2 || changed || !strings.Contains(out, "is not used by standalone saved Local Markdown Comment preview") {
		t.Fatalf("first dispatch did not prevent legacy Apply: exit=%d fixture_changed=%t output=%s", code, changed, out)
	}
}

func TestSavedLocalMarkdownCommentPreviewCobraPrivacyReviewsAndIncognito(t *testing.T) {
	for _, posture := range []string{"ordinary-no-ack", "private-default", "scan-no-ack", "credential-block", "incognito"} {
		t.Run(posture, func(t *testing.T) {
			f, request, _ := newSavedCommentPreviewCobra615(t)
			switch posture {
			case "ordinary-no-ack":
				request.Acknowledged = false
			case "private-default":
				request.Source.Visibility = collabsync.VisibilityPrivate
			case "scan-no-ack":
				request.Source.Body = "Synthetic shape: 000-00-0000"
				request.Acknowledged = false
			case "credential-block":
				request.Source.Body = "Synthetic ghp_" + strings.Repeat("x", 36)
			case "incognito":
				request.PrivacyMode = privacy.ModeIncognito
				if err := os.WriteFile(collabsync.DefaultOperationsStore().Path(), []byte("{CORRUPT_STATE_CANARY_615"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			writeCollaborationBindingSetupJSON(t, f.requestPath, request)
			before := collaborationBindingSetupTree(t, f.root)
			code, out := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, f.requestPath, "--json")
			if posture == "incognito" {
				if code != 1 || !strings.Contains(out, "Incognito") || strings.Contains(out, "CORRUPT_STATE_CANARY_615") {
					t.Fatalf("Incognito did not precede persistent-state parsing: exit=%d output=%s", code, out)
				}
			} else {
				if code != 0 {
					t.Fatalf("blocked review should remain visible: exit=%d output=%s", code, out)
				}
				plan := savedCommentPreviewCobraPlan615(t, out)
				if plan.Review.Allowed != (posture == "ordinary-no-ack") || (posture != "ordinary-no-ack" && len(plan.Review.Denials) == 0) || plan.Review.Acknowledged != request.Acknowledged || plan.Review.PrivateSyncEnabled {
					t.Fatal("CLI inherited approval or suppressed a blocked review")
				}
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestSavedLocalMarkdownCommentPreviewCobraStrictInputAndContentFreeDiagnostics(t *testing.T) {
	f, request, _ := newSavedCommentPreviewCobra615(t)
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	marker := "PRIVATE_IMPORTED_CANARY_615"
	for _, control := range []struct {
		name string
		raw  []byte
	}{
		{"null", []byte(`null`)}, {"array", []byte(`[]`)}, {"truncated", []byte(`{"source":{"body":"` + marker)},
		{"unknown override", append([]byte(`{"account":"`+marker+`",`), raw[1:]...)},
		{"duplicate root", append([]byte(`{"binding_id":"`+marker+`",`), raw[1:]...)},
		{"escaped duplicate root", append([]byte(`{"\u0062inding_id":"`+marker+`",`), raw[1:]...)},
		{"case alias", bytes.Replace(raw, []byte(`"binding_id"`), []byte(`"Binding_ID"`), 1)},
		{"unknown source", bytes.Replace(raw, []byte(`"source":{`), []byte(`"source":{"unknown":"`+marker+`",`), 1)},
		{"escaped duplicate source body", bytes.Replace(raw, []byte(`"source":{`), []byte(`"source":{"\u0062ody":"`+marker+`",`), 1)},
		{"source case alias", bytes.Replace(raw, []byte(`"body"`), []byte(`"Body"`), 1)},
		{"invalid UTF8", bytes.Replace(raw, []byte(savedCommentPreviewBody615), []byte{0xff}, 1)},
		{"high surrogate", bytes.Replace(raw, []byte(savedCommentPreviewBody615), []byte(marker+`\ud800`), 1)},
		{"low surrogate", bytes.Replace(raw, []byte(savedCommentPreviewBody615), []byte(marker+`\udfff`), 1)},
		{"surrogate key", append([]byte(`{"\ud800":"`+marker+`",`), raw[1:]...)},
		{"trailing object", append(append([]byte{}, raw...), []byte(` {"private":"`+marker+`"}`)...)},
		{"depth", []byte(`{"unknown":` + strings.Repeat("[", 64) + `"` + marker + `"` + strings.Repeat("]", 64) + `}`)},
	} {
		t.Run(control.name, func(t *testing.T) {
			path := filepath.Join(f.root, "PRIVATE_INPUT_PATH_CANARY_615.json")
			if err := os.WriteFile(path, control.raw, 0600); err != nil {
				t.Fatal(err)
			}
			before := collaborationBindingSetupTree(t, f.root)
			for _, stdin := range []bool{false, true} {
				check := func(inputPath string) {
					code, out := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, inputPath, "--json")
					if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, marker) || strings.Contains(out, path) || strings.Contains(out, savedCommentPreviewBody615) || strings.Contains(out, `"schema_version"`) {
						t.Fatalf("strict refusal leaked or accepted altered evidence: exit=%d output=%s", code, out)
					}
					if control.name == "depth" && out != "commandem: preview saved Local Markdown Comment: saved Comment input exceeds its nesting limit\n" {
						t.Fatalf("depth control did not reach the structural-first nesting guard: %s", out)
					}
				}
				if stdin {
					withGateStdin(t, string(control.raw), func() { check("-") })
				} else {
					check(path)
				}
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
	// Unicode controls demonstrate that the strict decoder does not reject all
	// escapes: paired surrogates, literal replacement and literal backslash-u work.
	for _, body := range []string{`paired \ud83d\ude80`, `literal \ufffd`, `literal \\ud800`} {
		payload := bytes.Replace(raw, []byte(savedCommentPreviewBody615), []byte(body), 1)
		withGateStdin(t, string(payload), func() {
			code, out := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, "-", "--json")
			if code != 0 {
				t.Fatalf("valid Unicode spelling refused: exit=%d output=%s", code, out)
			}
			savedCommentPreviewCobraPlan615(t, out)
		})
	}
}

func TestSavedLocalMarkdownCommentPreviewCobraInputByteBudget(t *testing.T) {
	f, request, _ := newSavedCommentPreviewCobra615(t)
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{planningSyncInputLimit - 1, planningSyncInputLimit, planningSyncInputLimit + 1} {
		t.Run(fmt.Sprintf("bytes_%d", size), func(t *testing.T) {
			path := filepath.Join(f.root, "sized-input.json")
			payload := append(append([]byte{}, raw...), bytes.Repeat([]byte(" "), size-len(raw))...)
			if err := os.WriteFile(path, payload, 0600); err != nil {
				t.Fatal(err)
			}
			before := collaborationBindingSetupTree(t, f.root)
			code, out := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, path, "--json")
			if size <= planningSyncInputLimit {
				if code != 0 {
					t.Fatalf("inclusive budget refused: exit=%d", code)
				}
				savedCommentPreviewCobraPlan615(t, out)
			} else if code != 1 || !strings.Contains(out, "exceeds") {
				t.Fatalf("over-budget input accepted: exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestSavedLocalMarkdownCommentPreviewCobraUnsafeStateRefusesWithoutMutation(t *testing.T) {
	for _, kind := range []string{"missing", "corrupt", "old", "future", "temporary", "symlink", "wrong digest", "missing ID", "valid credential reference", "future request"} {
		t.Run(kind, func(t *testing.T) {
			f, request, _ := newSavedCommentPreviewCobra615(t)
			store := collabsync.DefaultOperationsStore()
			raw, err := os.ReadFile(store.Path())
			if err != nil {
				t.Fatal(err)
			}
			var state collabsync.OperationsState
			if err := json.Unmarshal(raw, &state); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "missing":
				if err := os.Remove(store.Path()); err != nil {
					t.Fatal(err)
				}
			case "corrupt":
				if err := os.WriteFile(store.Path(), []byte("{PRIVATE_STATE_BODY_CANARY_615"), 0600); err != nil {
					t.Fatal(err)
				}
			case "old", "future", "valid credential reference":
				if kind == "old" {
					state.SchemaVersion--
				} else if kind == "future" {
					state.SchemaVersion++
				} else {
					state.CapabilityBindings[0].Credential.Reference = "FIXTURE_ONLY_REFERENCE"
					if err := collabsync.ValidateOperationsState(state); err != nil {
						t.Fatalf("valid credential eligibility fixture was not delivered: %v", err)
					}
				}
				writeCollaborationBindingSetupJSON(t, store.Path(), state)
			case "temporary":
				if err := os.WriteFile(store.Path()+".tmp", []byte("PRIVATE_TEMP_CANARY_615"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				old := filepath.Join(f.root, "preserved-operations.json")
				if err := os.Rename(store.Path(), old); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(old, store.Path()); err != nil {
					t.Fatal(err)
				}
			case "wrong digest":
				request.ContractDigest = "sha256:" + strings.Repeat("0", 64)
			case "missing ID":
				request.BindingID = "PRIVATE_IMPORTED_ID_CANARY_615"
			case "future request":
				request.SchemaVersion++
			}
			writeCollaborationBindingSetupJSON(t, f.requestPath, request)
			before := collaborationBindingSetupTree(t, f.root)
			code, out := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, f.requestPath, "--json")
			if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, "CANARY_615") || strings.Contains(out, f.root) || strings.Contains(out, `"saved_local_markdown_comment_plan"`) {
				t.Fatalf("state refusal exposed or rewrote unsafe evidence: exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}
