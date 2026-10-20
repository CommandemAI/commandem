package e2e

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

const nativeSavedCommentDeliveryCLIFlag615 = "--preview-native-local-markdown-comment-delivery"
const nativeSavedCommentDeliveryCLIBody615 = "CURRENT_CLI_NATIVE_DELIVERY_COMMENT_CANARY_615"
const nativeSavedCommentDeliveryCLIMetadata615 = "CLI_NATIVE_DELIVERY_METADATA_CANARY_615"
const nativeSavedCommentDeliveryCLIPrefix615 = "commandem: preview native Comment delivery: "

type nativeSavedCommentDeliveryCLIFixture615 struct {
	f       *bindingSetupCLI
	native  *collabsync.NativeStore
	request collabsync.NativeSavedLocalMarkdownCommentDeliveryRequest
	binding collabsync.CapabilityBinding
}

func newNativeSavedCommentDeliveryCLI615(t *testing.T) nativeSavedCommentDeliveryCLIFixture615 {
	t.Helper()
	f, saved, binding := newSavedCommentPreviewCLI615(t)
	native := collabsync.NewNativeStore(filepath.Join(f.support, "collaboration.json"))
	entry, err := native.EditComment(saved.Source.Target, saved.Source.ID, nativeSavedCommentDeliveryCLIBody615, collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-owner"})
	if err != nil {
		t.Fatal(err)
	}
	mentioned := collabsync.AuthorRef{Kind: collabsync.AuthorProviderUser, ID: "fixture-reviewer", Provider: "fixture", Account: "fixture-account"}
	if err := native.Update(func(state *collabsync.NativeState) error {
		for i := range state.Threads {
			if state.Threads[i].ID == entry.ThreadID {
				state.Threads[i].Target.DisplayPath = nativeSavedCommentDeliveryCLIMetadata615
				state.Threads[i].Resolved = true
				state.Threads[i].Watchers = []collabsync.AuthorRef{{Kind: collabsync.AuthorAgent, ID: "UNMAPPED_CLI_NATIVE_WATCHER_CANARY_615"}}
			}
		}
		for i := range state.Comments {
			if state.Comments[i].ID == entry.ID {
				state.Comments[i].Mentions = []collabsync.MentionRef{{ID: "fixture-mention", Label: nativeSavedCommentDeliveryCLIMetadata615, Author: mentioned}}
				state.Comments[i].Attachments = []collabsync.AttachmentRef{{ID: "fixture-attachment", Name: nativeSavedCommentDeliveryCLIMetadata615, MediaType: "text/plain", SizeBytes: 9007199254740995, Digest: "sha256:fixture-evidence"}}
				state.Comments[i].Reactions = []collabsync.ReactionRef{{Key: "eyes", Actor: mentioned}}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	request := collabsync.NativeSavedLocalMarkdownCommentDeliveryRequest{
		SchemaVersion: 1, BindingID: binding.ID, ContractDigest: binding.ContractDigest, Acknowledged: true,
		NativeSource: collabsync.NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: collabsync.ArtifactComment, ArtifactID: entry.ID, ExpectedRevision: entry.Revision, Target: saved.Source.Target, PrivacyMode: privacy.ModeStandard},
	}
	request.NativeSource.Target.DisplayPath = "IGNORED_CLI_NATIVE_DELIVERY_PRESENTATION_CANARY_615"
	return nativeSavedCommentDeliveryCLIFixture615{f: f, native: native, request: request, binding: binding}
}

func nativeSavedCommentDeliveryCLIWire615(t *testing.T, out string) (collabsync.NativeSourceCapture, collabsync.SavedLocalMarkdownCommentDeliveryPlan, []byte) {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || len(envelope) != 5 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("real native delivery CLI did not return capture and existing delivery plan together")
	}
	var capture collabsync.NativeSourceCapture
	var plan collabsync.SavedLocalMarkdownCommentDeliveryPlan
	if err := json.Unmarshal(envelope["native_source_capture"], &capture); err != nil || capture.SchemaVersion != 1 || capture.NativeSchemaVersion != collabsync.NativeStoreSchemaVersion || capture.SourceDigest == "" || capture.StateDigest == "" {
		t.Fatal("real native delivery CLI omitted point-in-time capture evidence")
	}
	if err := json.Unmarshal(envelope["saved_local_markdown_comment_delivery_plan"], &plan); err != nil || plan.SchemaVersion != 1 || plan.Kind != "saved_local_markdown_comment_delivery" || plan.Digest == "" || plan.Inspection.ApplyAvailable {
		t.Fatal("real native delivery CLI changed saved delivery approval")
	}
	if !bytes.Equal(bindingSetupJSON(t, capture.Source), bindingSetupJSON(t, plan.Inspection.Request.Source)) || plan.Digest == capture.SourceDigest || plan.Digest == capture.StateDigest || plan.Digest == plan.Inspection.Digest || plan.Digest == plan.Inspection.Review.Digest {
		t.Fatal("real native delivery changed Source or represented separate capture proof as approval")
	}
	for _, value := range []string{"UNRELATED_CLI_NATIVE_BODY_CANARY_615", "UNMAPPED_CLI_NATIVE_WATCHER_CANARY_615", "IGNORED_CLI_NATIVE_DELIVERY_PRESENTATION_CANARY_615", savedCommentPreviewCLIBody615, "private-note-body-canary"} {
		if strings.Contains(out, value) {
			t.Fatal("real native delivery preview exposed prior, unrelated or unrepresented content")
		}
	}
	// Apply consumes the actual transported plan, not a separately regenerated
	// fixture or a package result that could conceal a CLI encoding defect.
	return capture, plan, append([]byte{}, envelope["saved_local_markdown_comment_delivery_plan"]...)
}

func nativeSavedCommentDeliveryCLIRefusal615(t *testing.T, fixture nativeSavedCommentDeliveryCLIFixture615, payload []byte, cause string) {
	t.Helper()
	before := collaborationFileModesTree(t, fixture.f.c.home)
	out, stderr, code := fixture.f.run(payload, "sync", "collaboration", nativeSavedCommentDeliveryCLIFlag615, "-", "--json")
	bindingSetupRequireRefusal(t, out, stderr, code, 1)
	if stderr != nativeSavedCommentDeliveryCLIPrefix615+cause+"\n" {
		t.Fatalf("real native delivery refusal lost its fixed cause: %q", stderr)
	}
	for _, value := range []string{nativeSavedCommentDeliveryCLIBody615, nativeSavedCommentDeliveryCLIMetadata615, "IMPORTED_CLI_NATIVE_DELIVERY_CANARY_615", fixture.f.c.home} {
		if strings.Contains(stderr, value) {
			t.Fatal("real native delivery refusal echoed content or filesystem context")
		}
	}
	savedCommentPreviewCLIUnchanged615(t, fixture.f, before)
}

func TestNativeSavedLocalMarkdownCommentDeliveryCLIFileStdinExactSourceAndPlain(t *testing.T) {
	t.Parallel()
	fixture := newNativeSavedCommentDeliveryCLI615(t)
	payload := bindingSetupJSON(t, fixture.request)
	path := filepath.Join(fixture.f.c.home, "native-delivery-request.json")
	fixture.f.write(path, payload)
	before := collaborationFileModesTree(t, fixture.f.c.home)
	out, stderr, code := fixture.f.run(payload, "sync", "collaboration", nativeSavedCommentDeliveryCLIFlag615, "-", "--json", "--dry-run=false")
	if code != 0 || stderr != "" {
		t.Fatalf("real native delivery preview failed: exit=%d diagnostic=%q", code, stderr)
	}
	capture, plan, _ := nativeSavedCommentDeliveryCLIWire615(t, out)
	fileOut, fileErr, fileCode := fixture.f.run(nil, "sync", "collaboration", nativeSavedCommentDeliveryCLIFlag615, path, "--json", "--dry-run")
	if fileCode != 0 || fileErr != "" || fileOut != out {
		t.Fatal("real native delivery file/stdin artifacts differed")
	}
	wantCapture, err := collabsync.InspectNativeSource(fixture.native, fixture.request.NativeSource)
	if err != nil || !reflect.DeepEqual(capture, wantCapture) || capture.Source.Body != nativeSavedCommentDeliveryCLIBody615 || capture.Source.Target.DisplayPath != nativeSavedCommentDeliveryCLIMetadata615 || !capture.Source.Resolved || len(capture.Source.Mentions) != 1 || len(capture.Source.Reactions) != 1 || len(capture.Source.Attachments) != 1 || capture.Source.Attachments[0].SizeBytes != 9007199254740995 {
		t.Fatalf("real CLI did not preserve full current native Source: %v", err)
	}
	operations := collabsync.NewOperationsStore(filepath.Join(fixture.f.support, "collaboration-operations.json"), nil)
	wantPlan, err := collabsync.InspectSavedLocalMarkdownCommentDelivery(operations, collabsync.SavedLocalMarkdownCommentRequest{SchemaVersion: 1, BindingID: fixture.binding.ID, ContractDigest: fixture.binding.ContractDigest, Source: wantCapture.Source, PrivacyMode: privacy.ModeStandard, Acknowledged: true})
	if err != nil || !bytes.Equal(bindingSetupJSON(t, plan), bindingSetupJSON(t, wantPlan)) || !plan.Inspection.Review.Allowed {
		t.Fatalf("real CLI changed existing complete saved delivery proof: %v", err)
	}
	plain, stderr, code := fixture.f.run(nil, "sync", "collaboration", nativeSavedCommentDeliveryCLIFlag615, path, "--json=false")
	if code != 0 || stderr != "" || !strings.Contains(strings.ToLower(plain), "point-in-time") || !strings.Contains(strings.ToLower(plain), "does not recheck native") {
		t.Fatal("real plain native delivery output omitted snapshot/apply boundary")
	}
	for _, proof := range []string{capture.SourceDigest, capture.StateDigest, plan.Digest, plan.Inspection.BindingSnapshotDigest} {
		if !strings.Contains(plain, proof) {
			t.Fatal("real plain native delivery output omitted distinct proof")
		}
	}
	for _, value := range []string{nativeSavedCommentDeliveryCLIBody615, nativeSavedCommentDeliveryCLIMetadata615, "UNRELATED_CLI_NATIVE_BODY_CANARY_615", "UNMAPPED_CLI_NATIVE_WATCHER_CANARY_615", "private-note-body-canary"} {
		if strings.Contains(plain, value) {
			t.Fatal("real plain native delivery output exposed selected or unrelated content")
		}
	}
	savedCommentPreviewCLIUnchanged615(t, fixture.f, before)
}

func TestNativeSavedLocalMarkdownCommentDeliveryCLIActualPlanApplySnapshotExactlyOnce(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"file", "stdin"} {
		t.Run(input, func(t *testing.T) {
			fixture := newNativeSavedCommentDeliveryCLI615(t)
			out, stderr, code := fixture.f.run(bindingSetupJSON(t, fixture.request), "sync", "collaboration", nativeSavedCommentDeliveryCLIFlag615, "-", "--json")
			if code != 0 || stderr != "" {
				t.Fatalf("real native preview failed before apply: exit=%d diagnostic=%q", code, stderr)
			}
			capture, plan, payload := nativeSavedCommentDeliveryCLIWire615(t, out)
			path := filepath.Join(fixture.f.c.home, "approved-native-delivery.json")
			fixture.f.write(path, payload)
			// This edit discriminates the documented temporal boundary: apply
			// must deliver captured bytes even though native revision changed.
			if _, err := fixture.native.EditComment(capture.Source.Target, capture.Source.ID, "LATER_NATIVE_COMMENT_CANARY_615", collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-owner"}); err != nil {
				t.Fatal(err)
			}
			nativeBefore, err := os.ReadFile(fixture.native.Path())
			if err != nil {
				t.Fatal(err)
			}
			untouchedBefore, err := os.ReadFile(filepath.Join(fixture.f.dir, "existing-note.md"))
			if err != nil {
				t.Fatal(err)
			}
			var stdin []byte
			selected := path
			if input == "stdin" {
				stdin, selected = payload, "-"
			}
			out, stderr, code = fixture.f.run(stdin, "sync", "collaboration", savedCommentDeliveryApplyCLIFlag615, selected, "--approve-digest", plan.Digest, "--json")
			if code != 0 || stderr != "" {
				t.Fatalf("actual extracted native delivery plan failed apply: exit=%d diagnostic=%q", code, stderr)
			}
			result := savedCommentDeliveryCLIResult615(t, out)
			if !result.Created || result.State != collabsync.DeliveryDone || result.ReviewDigest != plan.Digest || result.BindingID != fixture.binding.ID || strings.Contains(out, capture.Source.Body) || strings.Contains(out, "LATER_NATIVE_COMMENT_CANARY_615") {
				t.Fatal("actual native snapshot apply did not return one content-free durable success")
			}
			stateRaw, err := os.ReadFile(filepath.Join(fixture.f.support, "collaboration-operations.json"))
			if err != nil {
				t.Fatal(err)
			}
			var state collabsync.OperationsState
			if err := json.Unmarshal(stateRaw, &state); err != nil || collabsync.ValidateOperationsState(state) != nil || len(state.CapabilityBindings) != 1 || len(state.CapabilityOutbox) != 1 || !bytes.Equal(bindingSetupJSON(t, fixture.binding), bindingSetupJSON(t, state.CapabilityBindings[0])) {
				t.Fatal("native snapshot delivery changed configuration or duplicated an operation")
			}
			comments := 0
			if err := filepath.WalkDir(fixture.f.dir, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if !entry.IsDir() && filepath.Ext(path) == ".md" && path != filepath.Join(fixture.f.dir, "existing-note.md") {
					body, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					if bytes.Count(body, []byte(capture.Source.Body)) != 1 || bytes.Contains(body, []byte("LATER_NATIVE_COMMENT_CANARY_615")) || bytes.Contains(body, []byte("UNRELATED_CLI_NATIVE_BODY_CANARY_615")) {
						t.Fatal("managed Comment did not contain exactly the approved native snapshot")
					}
					comments++
				}
				return nil
			}); err != nil || comments != 1 {
				t.Fatalf("native snapshot managed Comment count=%d error=%v", comments, err)
			}
			if after, err := os.ReadFile(fixture.native.Path()); err != nil || !bytes.Equal(nativeBefore, after) {
				t.Fatal("native snapshot apply changed current native Comment state")
			}
			if after, err := os.ReadFile(filepath.Join(fixture.f.dir, "existing-note.md")); err != nil || !bytes.Equal(untouchedBefore, after) {
				t.Fatal("native snapshot apply changed unrelated destination content")
			}
			before := collaborationFileModesTree(t, fixture.f.dir)
			out, stderr, code = fixture.f.run(payload, "sync", "collaboration", savedCommentDeliveryApplyCLIFlag615, "-", "--approve-digest", plan.Digest, "--json")
			if code != 0 || stderr != "" {
				t.Fatal("actual native snapshot completed replay failed")
			}
			again := savedCommentDeliveryCLIResult615(t, out)
			if again.Created || again.State != collabsync.DeliveryDone || again.OperationID != result.OperationID || !reflect.DeepEqual(before, collaborationFileModesTree(t, fixture.f.dir)) {
				t.Fatal("actual native snapshot completed replay duplicated or rewrote content")
			}
			fixture.f.noProvider()
		})
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryCLIEarlyAllFlagsAndWrongTargets(t *testing.T) {
	t.Parallel()
	f := newBindingSetupCLI(t)
	help, stderr, code := f.run(nil, "sync", "--help")
	if code != 0 || stderr != "" {
		t.Fatal("real sync help inventory was not available")
	}
	// Inspect the real binary's flag inventory so newly added irrelevant flags
	// receive explicit empty/false controls without maintaining a shadow list.
	pattern := regexp.MustCompile(`(?m)^\s+(?:-[a-zA-Z],\s+)?--([a-z0-9-]+)\s+(\S+)`)
	var flags []string
	for _, match := range pattern.FindAllStringSubmatch(help, -1) {
		name := match[1]
		if "--"+name == nativeSavedCommentDeliveryCLIFlag615 || name == "json" || name == "dry-run" || name == "help" {
			continue
		}
		value := "false"
		if match[2] == "string" {
			value = ""
		}
		flags = append(flags, "--"+name+"="+value)
	}
	if len(flags) < 30 {
		t.Fatal("real binary did not deliver its complete irrelevant flag inventory")
	}
	for _, flag := range flags {
		t.Run(flag, func(t *testing.T) {
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(nil, "sync", "collaboration", nativeSavedCommentDeliveryCLIFlag615, "UNREAD_CLI_NATIVE_DELIVERY_CANARY_615", flag, "--json")
			bindingSetupRequireRefusal(t, out, stderr, code, 2)
			if strings.Count(stderr, "\n") != 1 || strings.Contains(stderr, "UNREAD_CLI_NATIVE_DELIVERY_CANARY_615") || strings.Contains(stderr, "cannot open") || (!strings.Contains(stderr, "is not used by standalone") && !strings.Contains(stderr, "is only used with sync planning")) {
				t.Fatal("real explicit empty/false conflict did not refuse before private input read")
			}
			savedCommentPreviewCLIUnchanged615(t, f, before)
		})
	}
	for _, args := range [][]string{
		{"collaboration", nativeSavedCommentDeliveryCLIFlag615 + "="},
		{"collaboration", nativeSavedCommentDeliveryCLIFlag615 + "= \t"},
		{"collaboration", "unexpected", nativeSavedCommentDeliveryCLIFlag615, "UNREAD_CLI_NATIVE_DELIVERY_CANARY_615"},
		{"planning", nativeSavedCommentDeliveryCLIFlag615 + "="},
		{"notion", nativeSavedCommentDeliveryCLIFlag615 + "="},
		{"linear", nativeSavedCommentDeliveryCLIFlag615 + "="},
		{"foo", nativeSavedCommentDeliveryCLIFlag615, "UNREAD_CLI_NATIVE_DELIVERY_CANARY_615"},
		{nativeSavedCommentDeliveryCLIFlag615 + "="},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(nil, append([]string{"sync"}, args...)...)
			bindingSetupRequireRefusal(t, out, stderr, code, 2)
			if strings.Contains(stderr, "UNREAD_CLI_NATIVE_DELIVERY_CANARY_615") {
				t.Fatal("real native delivery routing refusal exposed private input")
			}
			savedCommentPreviewCLIUnchanged615(t, f, before)
		})
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryCLISelectorSchemaPrivacyStateRefusals(t *testing.T) {
	t.Parallel()
	for _, treatment := range []struct{ name, cause string }{
		{"stale", "native-source capture expected revision is stale"},
		{"target", "native-source capture target does not match the native artifact"},
		{"schema", "native saved Local Markdown Comment delivery preview request schema is unsupported"},
		{"native-schema", "native-source capture request schema is unsupported"},
		{"note", "native saved Local Markdown Comment delivery preview requires a Comment selector"},
		{"unknown-privacy", "native saved Local Markdown Comment delivery preview privacy mode is unsupported"},
		{"corrupt-native", "native-source capture state JSON is invalid or unsupported"},
		{"corrupt-operations", "saved Local Markdown Comment preview cannot inspect strict operations state"},
		{"incognito-absent", "Incognito refuses native saved Local Markdown Comment delivery preview"},
		{"supplied-source", "native Comment delivery input does not match its required schema"},
		{"privacy-override", "native Comment delivery input does not match its required schema"},
		{"duplicate", "native Comment delivery input contains duplicate object members"},
		{"oversized", "native Comment delivery input exceeds 2097152 bytes"},
	} {
		t.Run(treatment.name, func(t *testing.T) {
			fixture := newNativeSavedCommentDeliveryCLI615(t)
			request := fixture.request
			switch treatment.name {
			case "stale":
				request.NativeSource.ExpectedRevision = "IMPORTED_CLI_NATIVE_DELIVERY_CANARY_615"
			case "target":
				request.NativeSource.Target.ProjectID = "IMPORTED_CLI_NATIVE_DELIVERY_CANARY_615"
				request.NativeSource.Target.ObjectID = request.NativeSource.Target.ProjectID
			case "schema":
				request.SchemaVersion++
			case "native-schema":
				request.NativeSource.SchemaVersion++
			case "note":
				request.NativeSource.ArtifactKind = collabsync.ArtifactNote
			case "unknown-privacy":
				request.NativeSource.PrivacyMode = privacy.Mode("IMPORTED_CLI_NATIVE_DELIVERY_CANARY_615")
			case "corrupt-native":
				fixture.f.write(fixture.native.Path(), []byte(`{"IMPORTED_CLI_NATIVE_DELIVERY_CANARY_615":`))
			case "corrupt-operations":
				fixture.f.write(filepath.Join(fixture.f.support, "collaboration-operations.json"), []byte(`{"IMPORTED_CLI_NATIVE_DELIVERY_CANARY_615":`))
			case "incognito-absent":
				request.NativeSource.PrivacyMode = privacy.ModeIncognito
				for _, path := range []string{fixture.native.Path(), filepath.Join(fixture.f.support, "collaboration-operations.json")} {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
			}
			payload := bindingSetupJSON(t, request)
			switch treatment.name {
			case "supplied-source":
				payload = append([]byte(`{"source":{"body":"IMPORTED_CLI_NATIVE_DELIVERY_CANARY_615"},`), payload[1:]...)
			case "privacy-override":
				payload = append([]byte(`{"privacy_mode":"incognito",`), payload[1:]...)
			case "duplicate":
				payload = append([]byte(`{"schema_version":1,`), payload[1:]...)
			case "oversized":
				payload = bytes.Repeat([]byte(" "), (2<<20)+1)
			}
			nativeSavedCommentDeliveryCLIRefusal615(t, fixture, payload, treatment.cause)
			if treatment.name == "stale" || treatment.name == "target" {
				out, stderr, code := fixture.f.run(bindingSetupJSON(t, fixture.request), "sync", "collaboration", nativeSavedCommentDeliveryCLIFlag615, "-", "--json")
				if code != 0 || stderr != "" {
					t.Fatal("healthy exact selector opposite failed after real CLI refusal")
				}
				nativeSavedCommentDeliveryCLIWire615(t, out)
			}
		})
	}
}
