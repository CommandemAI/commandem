package main

import (
	"bytes"
	"encoding/json"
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

const nativeSavedCommentDeliveryFlag615 = "--preview-native-local-markdown-comment-delivery"
const nativeSavedCommentDeliveryBody615 = "CURRENT_NATIVE_DELIVERY_COMMENT_CANARY_615"
const nativeSavedCommentDeliveryMetadata615 = "NATIVE_DELIVERY_METADATA_CANARY_615"
const nativeSavedCommentDeliveryDiagnosticPrefix615 = "commandem: preview native Comment delivery: "

type nativeSavedCommentDeliveryCobraFixture615 struct {
	f       collaborationBindingSetupFixture
	native  *collabsync.NativeStore
	request collabsync.NativeSavedLocalMarkdownCommentDeliveryRequest
	binding collabsync.CapabilityBinding
}

func newNativeSavedCommentDeliveryCobra615(t *testing.T) nativeSavedCommentDeliveryCobraFixture615 {
	t.Helper()
	f, saved, binding := newSavedCommentPreviewCobra615(t)
	native := collabsync.NewNativeStore(filepath.Join(f.support, "collaboration.json"))
	entry, err := native.EditComment(saved.Source.Target, saved.Source.ID, nativeSavedCommentDeliveryBody615, collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-owner"})
	if err != nil {
		t.Fatal(err)
	}
	mentioned := collabsync.AuthorRef{Kind: collabsync.AuthorProviderUser, ID: "fixture-reviewer", Provider: "fixture", Account: "fixture-account"}
	if err := native.Update(func(state *collabsync.NativeState) error {
		for i := range state.Threads {
			if state.Threads[i].ID == entry.ThreadID {
				state.Threads[i].Target.DisplayPath = nativeSavedCommentDeliveryMetadata615
				state.Threads[i].Resolved = true
				state.Threads[i].Watchers = []collabsync.AuthorRef{{Kind: collabsync.AuthorAgent, ID: "UNMAPPED_NATIVE_WATCHER_CANARY_615"}}
			}
		}
		for i := range state.Comments {
			if state.Comments[i].ID == entry.ID {
				state.Comments[i].Mentions = []collabsync.MentionRef{{ID: "fixture-mention", Label: nativeSavedCommentDeliveryMetadata615, Author: mentioned}}
				state.Comments[i].Attachments = []collabsync.AttachmentRef{{ID: "fixture-attachment", Name: nativeSavedCommentDeliveryMetadata615, MediaType: "text/plain", SizeBytes: 9007199254740995, Digest: "sha256:fixture-evidence"}}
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
	request.NativeSource.Target.DisplayPath = "IGNORED_NATIVE_DELIVERY_PRESENTATION_CANARY_615"
	writeCollaborationBindingSetupJSON(t, f.requestPath, request)
	return nativeSavedCommentDeliveryCobraFixture615{f: f, native: native, request: request, binding: binding}
}

func nativeSavedCommentDeliveryCobraWire615(t *testing.T, out string) (collabsync.NativeSourceCapture, collabsync.SavedLocalMarkdownCommentDeliveryPlan) {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || len(envelope) != 5 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("native delivery preview did not return both distinct existing payloads")
	}
	var capture collabsync.NativeSourceCapture
	var plan collabsync.SavedLocalMarkdownCommentDeliveryPlan
	if err := json.Unmarshal(envelope["native_source_capture"], &capture); err != nil || capture.SchemaVersion != 1 || capture.NativeSchemaVersion != collabsync.NativeStoreSchemaVersion || capture.SourceDigest == "" || capture.StateDigest == "" {
		t.Fatal("native delivery preview omitted its separate point-in-time capture proof")
	}
	if err := json.Unmarshal(envelope["saved_local_markdown_comment_delivery_plan"], &plan); err != nil || plan.SchemaVersion != 1 || plan.Kind != "saved_local_markdown_comment_delivery" || plan.Digest == "" || plan.Inspection.ApplyAvailable {
		t.Fatal("native delivery preview changed the existing saved delivery approval")
	}
	if !bytes.Equal(nativeCaptureJSON615(t, capture.Source), nativeCaptureJSON615(t, plan.Inspection.Request.Source)) || plan.Digest == capture.SourceDigest || plan.Digest == capture.StateDigest || plan.Digest == plan.Inspection.Digest || plan.Digest == plan.Inspection.Review.Digest {
		t.Fatal("delivery changed exact native Source or conflated separate proofs with approval")
	}
	for _, value := range []string{"UNRELATED_NATIVE_BODY_CANARY_615", "UNMAPPED_NATIVE_WATCHER_CANARY_615", "IGNORED_NATIVE_DELIVERY_PRESENTATION_CANARY_615", savedCommentPreviewBody615, "Untouched synthetic note."} {
		if strings.Contains(out, value) {
			t.Fatal("native delivery preview exposed unrelated, prior or unrepresented content")
		}
	}
	return capture, plan
}

func nativeSavedCommentDeliveryCobraRefusal615(t *testing.T, fixture nativeSavedCommentDeliveryCobraFixture615, payload []byte, cause string) {
	t.Helper()
	before := nativeCaptureInventory615(t, fixture.f.root)
	withGateStdin(t, string(payload), func() {
		code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeSavedCommentDeliveryFlag615, "-", "--json")
		if code != 1 || out != "" || stderr != nativeSavedCommentDeliveryDiagnosticPrefix615+cause+"\n" {
			t.Fatalf("native delivery refusal did not preserve fixed cause and empty stdout: exit=%d diagnostic=%q", code, stderr)
		}
		for _, value := range []string{nativeSavedCommentDeliveryBody615, nativeSavedCommentDeliveryMetadata615, "IMPORTED_NATIVE_DELIVERY_CANARY_615", fixture.f.root} {
			if strings.Contains(stderr, value) {
				t.Fatal("native delivery refusal echoed content or filesystem context")
			}
		}
	})
	if !reflect.DeepEqual(before, nativeCaptureInventory615(t, fixture.f.root)) {
		t.Fatal("native delivery refusal wrote, recovered, quarantined or locked fixture state")
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryCobraFileStdinExactSourceAndPlain(t *testing.T) {
	fixture := newNativeSavedCommentDeliveryCobra615(t)
	wantCapture, err := collabsync.InspectNativeSource(fixture.native, fixture.request.NativeSource)
	if err != nil {
		t.Fatal(err)
	}
	wantPlan, err := collabsync.InspectSavedLocalMarkdownCommentDelivery(collabsync.DefaultOperationsStore(), collabsync.SavedLocalMarkdownCommentRequest{
		SchemaVersion: 1, BindingID: fixture.binding.ID, ContractDigest: fixture.binding.ContractDigest,
		Source: wantCapture.Source, PrivacyMode: privacy.ModeStandard, Acknowledged: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	before := nativeCaptureInventory615(t, fixture.f.root)
	code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeSavedCommentDeliveryFlag615, fixture.f.requestPath, "--json", "--dry-run")
	if code != 0 || stderr != "" {
		t.Fatalf("healthy native delivery preview failed: exit=%d diagnostic=%q", code, stderr)
	}
	capture, plan := nativeSavedCommentDeliveryCobraWire615(t, out)
	if !reflect.DeepEqual(capture, wantCapture) || !bytes.Equal(nativeCaptureJSON615(t, plan), nativeCaptureJSON615(t, wantPlan)) || !plan.Inspection.Review.Allowed || !strings.Contains(out, nativeSavedCommentDeliveryBody615) || !strings.Contains(out, nativeSavedCommentDeliveryMetadata615) || !capture.Source.Resolved || len(capture.Source.Reactions) != 1 || capture.Source.Attachments[0].SizeBytes != 9007199254740995 {
		t.Fatal("native delivery CLI changed represented metadata or existing delivery proof")
	}
	withGateStdin(t, string(nativeCaptureJSON615(t, fixture.request)), func() {
		stdinCode, stdinOut, stdinErr := nativeCaptureCobra615(t, "sync", "collaboration", nativeSavedCommentDeliveryFlag615, "-", "--json", "--dry-run=false")
		if stdinCode != 0 || stdinErr != "" || stdinOut != out {
			t.Fatal("native delivery file/stdin outputs differed")
		}
	})
	code, plain, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeSavedCommentDeliveryFlag615, fixture.f.requestPath, "--json=false")
	if code != 0 || stderr != "" || !strings.Contains(strings.ToLower(plain), "point-in-time") || !strings.Contains(strings.ToLower(plain), "does not recheck native") {
		t.Fatal("plain native delivery preview omitted snapshot/apply temporal boundary")
	}
	for _, proof := range []string{capture.SourceDigest, capture.StateDigest, plan.Digest, plan.Inspection.BindingSnapshotDigest} {
		if !strings.Contains(plain, proof) {
			t.Fatal("plain native delivery preview omitted distinct proof")
		}
	}
	for _, value := range []string{fixture.binding.ID, fixture.binding.LocalProject, fixture.binding.RemoteContainer, fixture.binding.Account, fixture.binding.Profile} {
		if !strings.Contains(plain, strconv.Quote(value)) {
			t.Fatal("plain native delivery preview did not quote saved metadata")
		}
	}
	for _, value := range []string{nativeSavedCommentDeliveryBody615, nativeSavedCommentDeliveryMetadata615, "UNRELATED_NATIVE_BODY_CANARY_615", "UNMAPPED_NATIVE_WATCHER_CANARY_615", "Untouched synthetic note."} {
		if strings.Contains(plain, value) {
			t.Fatal("plain native delivery preview exposed body or unrepresented content")
		}
	}
	if !reflect.DeepEqual(before, nativeCaptureInventory615(t, fixture.f.root)) {
		t.Fatal("native delivery preview changed stores, destination, inventory, modes or mtimes")
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryCobraChangedFlagsRefuseBeforeInput(t *testing.T) {
	syncCmd, _, err := newRootCmd().Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	var flags []string
	syncCmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if "--"+flag.Name == nativeSavedCommentDeliveryFlag615 || flag.Name == "json" || flag.Name == "dry-run" {
			return
		}
		value := ""
		if flag.Value.Type() == "bool" {
			value = "false"
		}
		flags = append(flags, "--"+flag.Name+"="+value)
	})
	if len(flags) < 30 {
		t.Fatal("all irrelevant Changed flags were not delivered")
	}
	for _, flag := range flags {
		t.Run(flag, func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeSavedCommentDeliveryFlag615, "UNREAD_NATIVE_DELIVERY_CANARY_615", flag, "--json")
			if code != 2 || out != "" || !strings.HasPrefix(stderr, "commandem: --") || strings.Count(stderr, "\n") != 1 || strings.Contains(stderr, "UNREAD_NATIVE_DELIVERY_CANARY_615") || strings.Contains(stderr, "cannot open") || (!strings.Contains(stderr, "is not used by standalone") && !strings.Contains(stderr, "is only used with sync planning")) {
				t.Fatalf("explicit empty/false flag did not refuse before input read: exit=%d diagnostic=%q", code, stderr)
			}
			if !reflect.DeepEqual(before, nativeCaptureInventory615(t, f.root)) {
				t.Fatal("irrelevant flag refusal changed the isolated fixture")
			}
		})
	}
	for _, args := range [][]string{
		{"collaboration", nativeSavedCommentDeliveryFlag615 + "="},
		{"collaboration", nativeSavedCommentDeliveryFlag615 + "= \t"},
		{"collaboration", "unexpected", nativeSavedCommentDeliveryFlag615, "UNREAD_NATIVE_DELIVERY_CANARY_615"},
		{"planning", nativeSavedCommentDeliveryFlag615 + "="},
		{"notion", nativeSavedCommentDeliveryFlag615 + "="},
		{"linear", nativeSavedCommentDeliveryFlag615 + "="},
		{"foo", nativeSavedCommentDeliveryFlag615, "UNREAD_NATIVE_DELIVERY_CANARY_615"},
		{nativeSavedCommentDeliveryFlag615 + "="},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, append([]string{"sync"}, args...)...)
			if code != 2 || out != "" || !strings.HasPrefix(stderr, "commandem:") || strings.Contains(stderr, "UNREAD_NATIVE_DELIVERY_CANARY_615") {
				t.Fatal("native delivery routing/empty flag refusal did not precede input")
			}
			if !reflect.DeepEqual(before, nativeCaptureInventory615(t, f.root)) {
				t.Fatal("native delivery routing refusal changed fixture state")
			}
		})
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryCobraExactSelectorRefusalsAndHealthyControl(t *testing.T) {
	for _, treatment := range []struct{ name, cause string }{
		{"stale", "native-source capture expected revision is stale"},
		{"wrong-target", "native-source capture target does not match the native artifact"},
		{"missing", "native-source capture artifact is missing"},
		{"schema", "native saved Local Markdown Comment delivery preview request schema is unsupported"},
		{"native-schema", "native-source capture request schema is unsupported"},
		{"note", "native saved Local Markdown Comment delivery preview requires a Comment selector"},
		{"wrong-contract", "saved Local Markdown Comment preview requires the exact saved collaboration binding and contract digest"},
		{"wrong-binding", "saved Local Markdown Comment preview binding was not found"},
		{"unknown-privacy", "native saved Local Markdown Comment delivery preview privacy mode is unsupported"},
	} {
		t.Run(treatment.name, func(t *testing.T) {
			fixture := newNativeSavedCommentDeliveryCobra615(t)
			request := fixture.request
			switch treatment.name {
			case "stale":
				request.NativeSource.ExpectedRevision = "IMPORTED_NATIVE_DELIVERY_CANARY_615"
			case "wrong-target":
				request.NativeSource.Target.ProjectID = "IMPORTED_NATIVE_DELIVERY_CANARY_615"
				request.NativeSource.Target.ObjectID = request.NativeSource.Target.ProjectID
			case "missing":
				request.NativeSource.ArtifactID = "IMPORTED_NATIVE_DELIVERY_CANARY_615"
			case "schema":
				request.SchemaVersion++
			case "native-schema":
				request.NativeSource.SchemaVersion++
			case "note":
				request.NativeSource.ArtifactKind = collabsync.ArtifactNote
			case "wrong-contract":
				request.ContractDigest = "sha256:" + strings.Repeat("0", 64)
			case "wrong-binding":
				request.BindingID = "IMPORTED_NATIVE_DELIVERY_CANARY_615"
			case "unknown-privacy":
				request.NativeSource.PrivacyMode = privacy.Mode("IMPORTED_NATIVE_DELIVERY_CANARY_615")
			}
			nativeSavedCommentDeliveryCobraRefusal615(t, fixture, nativeCaptureJSON615(t, request), treatment.cause)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeSavedCommentDeliveryFlag615, fixture.f.requestPath, "--json")
			if code != 0 || stderr != "" {
				t.Fatal("healthy exact selector opposite failed after refusal")
			}
			nativeSavedCommentDeliveryCobraWire615(t, out)
		})
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryCobraStrictSchemaCannotSupplySource(t *testing.T) {
	fixture := newNativeSavedCommentDeliveryCobra615(t)
	raw := nativeCaptureJSON615(t, fixture.request)
	for _, treatment := range []struct {
		name, cause string
		payload     []byte
	}{
		{"supplied-source", "native Comment delivery input does not match its required schema", append([]byte(`{"source":{"body":"IMPORTED_NATIVE_DELIVERY_CANARY_615"},`), raw[1:]...)},
		{"privacy-override", "native Comment delivery input does not match its required schema", append([]byte(`{"privacy_mode":"incognito",`), raw[1:]...)},
		{"config-override", "native Comment delivery input does not match its required schema", append([]byte(`{"directory":"IMPORTED_NATIVE_DELIVERY_CANARY_615",`), raw[1:]...)},
		{"duplicate", "native Comment delivery input contains duplicate object members", append([]byte(`{"schema_version":1,`), raw[1:]...)},
		{"case", "native Comment delivery input does not match its required schema", bytes.Replace(raw, []byte(`"native_source"`), []byte(`"Native_Source"`), 1)},
		{"trailing", "native Comment delivery input must be one strict JSON object", append(append([]byte{}, raw...), []byte(` {"body":"IMPORTED_NATIVE_DELIVERY_CANARY_615"}`)...)},
		{"invalid-utf8", "native Comment delivery input must be valid UTF-8", []byte{'{', '"', 0xff, '"', ':', '0', '}'}},
		{"surrogate", "native Comment delivery input contains malformed Unicode escapes", []byte(`{"binding_id":"IMPORTED_NATIVE_DELIVERY_CANARY_615\ud800"}`)},
		{"deep", "native Comment delivery input exceeds its nesting limit", []byte(`{"source":` + strings.Repeat("[", 65) + "0" + strings.Repeat("]", 65) + "}")},
		{"oversized", "native Comment delivery input exceeds 2097152 bytes", bytes.Repeat([]byte(" "), (2<<20)+1)},
	} {
		t.Run(treatment.name, func(t *testing.T) {
			nativeSavedCommentDeliveryCobraRefusal615(t, fixture, treatment.payload, treatment.cause)
		})
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryCobraCorruptStateAndEarlyIncognito(t *testing.T) {
	for _, treatment := range []string{"corrupt-native", "corrupt-operations", "missing-native", "future-native", "incognito-absent", "incognito-corrupt"} {
		t.Run(treatment, func(t *testing.T) {
			fixture := newNativeSavedCommentDeliveryCobra615(t)
			request := fixture.request
			operationsPath := filepath.Join(fixture.f.support, "collaboration-operations.json")
			cause := "native-source capture state JSON is invalid or unsupported"
			switch treatment {
			case "corrupt-native":
				nativeCaptureWrite615(t, fixture.native.Path(), []byte(`{"IMPORTED_NATIVE_DELIVERY_CANARY_615":`))
			case "corrupt-operations":
				nativeCaptureWrite615(t, operationsPath, []byte(`{"IMPORTED_NATIVE_DELIVERY_CANARY_615":`))
				cause = "saved Local Markdown Comment preview cannot inspect strict operations state"
			case "missing-native":
				if err := os.Remove(fixture.native.Path()); err != nil {
					t.Fatal(err)
				}
				cause = "native-source capture requires readable existing native state"
			case "future-native":
				raw, err := os.ReadFile(fixture.native.Path())
				if err != nil {
					t.Fatal(err)
				}
				nativeCaptureWrite615(t, fixture.native.Path(), bytes.Replace(raw, []byte(`"schema_version": 2`), []byte(`"schema_version": 3`), 1))
				cause = "native-source capture requires the current native schema"
			case "incognito-absent", "incognito-corrupt":
				request.NativeSource.PrivacyMode = privacy.ModeIncognito
				cause = "Incognito refuses native saved Local Markdown Comment delivery preview"
				for _, path := range []string{fixture.native.Path(), operationsPath} {
					if treatment == "incognito-absent" {
						if err := os.Remove(path); err != nil {
							t.Fatal(err)
						}
					} else {
						nativeCaptureWrite615(t, path, []byte(`{"IMPORTED_NATIVE_DELIVERY_CANARY_615":`))
					}
				}
			}
			nativeSavedCommentDeliveryCobraRefusal615(t, fixture, nativeCaptureJSON615(t, request), cause)
		})
	}
}
