package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/spf13/pflag"
)

const savedCommentDeliveryPreviewFlag615 = "--preview-saved-local-markdown-comment-delivery"
const savedCommentDeliveryApplyFlag615 = "--apply-saved-local-markdown-comment-delivery"

func savedCommentDeliveryCobraPlan615(t *testing.T, out string) collabsync.SavedLocalMarkdownCommentDeliveryPlan {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatalf("decode delivery review: %v", err)
	}
	if len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("delivery review must retain its standalone preview envelope")
	}
	var plan collabsync.SavedLocalMarkdownCommentDeliveryPlan
	if err := json.Unmarshal(envelope["saved_local_markdown_comment_delivery_plan"], &plan); err != nil || plan.SchemaVersion != 1 || plan.Kind != "saved_local_markdown_comment_delivery" || plan.Digest == "" {
		t.Fatalf("delivery review omitted its distinct plan: %v", err)
	}
	if plan.Inspection.ApplyAvailable || plan.Digest == plan.Inspection.Digest || plan.Digest == plan.Inspection.Review.Digest {
		t.Fatal("delivery authorization must not alter or reuse read-only inspection/privacy approval")
	}
	return plan
}

func savedCommentDeliveryCobraPreview615(t *testing.T, f collaborationBindingSetupFixture) collabsync.SavedLocalMarkdownCommentDeliveryPlan {
	t.Helper()
	code, out := execVerb(t, "sync", "collaboration", savedCommentDeliveryPreviewFlag615, f.requestPath, "--json")
	if code != 0 {
		t.Fatalf("delivery preview exit=%d output=%s", code, out)
	}
	return savedCommentDeliveryCobraPlan615(t, out)
}

func savedCommentDeliveryCobraResult615(t *testing.T, out string) collabsync.LocalMarkdownWriteResult {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || len(envelope) != 4 || string(envelope["action"]) != `"apply"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("delivery result must use the existing content-free apply envelope")
	}
	var result collabsync.LocalMarkdownWriteResult
	if err := json.Unmarshal(envelope["local_markdown_write"], &result); err != nil || result.SchemaVersion != 1 || result.OperationID == "" || result.BindingID == "" {
		t.Fatal("delivery result omitted its durable identity")
	}
	if strings.Contains(out, savedCommentPreviewBody615) || strings.Contains(out, "UNRELATED_NATIVE_BODY_CANARY_615") {
		t.Fatal("delivery result exposed Comment content")
	}
	return result
}

func TestSavedLocalMarkdownCommentDeliveryCobraPreviewFileStdinPlainAndLegacy(t *testing.T) {
	f, request, binding := newSavedCommentPreviewCobra615(t)
	before := collaborationBindingSetupTree(t, f.root)
	plan := savedCommentDeliveryCobraPreview615(t, f)
	want, err := collabsync.InspectSavedLocalMarkdownCommentDelivery(collabsync.DefaultOperationsStore(), request)
	if err != nil || !bytes.Equal(savedCommentPreviewWire615(t, plan), savedCommentPreviewWire615(t, want)) {
		t.Fatalf("delivery preview differs from complete package evidence: %v", err)
	}
	withGateStdin(t, string(savedCommentPreviewWire615(t, request)), func() {
		code, out := execVerb(t, "sync", "collaboration", savedCommentDeliveryPreviewFlag615, "-", "--json", "--dry-run=false")
		if code != 0 || !bytes.Equal(savedCommentPreviewWire615(t, plan), savedCommentPreviewWire615(t, savedCommentDeliveryCobraPlan615(t, out))) {
			t.Fatal("file/stdin delivery review changed")
		}
	})
	code, plain := execVerb(t, "sync", "collaboration", savedCommentDeliveryPreviewFlag615, f.requestPath, "--dry-run", "--json=false")
	if code != 0 || !strings.Contains(plain, "delivery approval: "+plan.Digest) || !strings.Contains(plain, "inspection proof (not approval): "+plan.Inspection.Digest) {
		t.Fatal("plain delivery review hides its distinct approval")
	}
	for _, value := range []string{binding.ID, binding.Account, binding.Profile, binding.LocalProject, binding.RemoteContainer} {
		if !strings.Contains(plain, strconv.Quote(value)) {
			t.Fatal("plain delivery metadata is not quoted")
		}
	}
	if strings.Contains(plain, savedCommentPreviewBody615) || strings.Contains(plain, "UNRELATED_NATIVE_BODY_CANARY_615") {
		t.Fatal("plain review leaked Comment content")
	}
	code, legacyOut := execVerb(t, "sync", "collaboration", savedCommentPreviewFlag615, f.requestPath, "--json")
	if code != 0 {
		t.Fatal("existing read-only inspector no longer works")
	}
	legacy := savedCommentPreviewCobraPlan615(t, legacyOut)
	if !bytes.Equal(savedCommentPreviewWire615(t, legacy), savedCommentPreviewWire615(t, plan.Inspection)) {
		t.Fatal("new delivery preview altered the existing apply-unavailable contract")
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestSavedLocalMarkdownCommentDeliveryCobraApplyExactlyOncePreservesSavedBinding(t *testing.T) {
	for _, input := range []string{"file", "stdin"} {
		t.Run(input, func(t *testing.T) {
			f, request, binding := newSavedCommentPreviewCobra615(t)
			plan := savedCommentDeliveryCobraPreview615(t, f)
			planPath := filepath.Join(f.root, "reviewed-delivery.json")
			raw := writeCollaborationBindingSetupJSON(t, planPath, plan)
			nativePath := filepath.Join(f.support, "collaboration.json")
			nativeBefore, err := os.ReadFile(nativePath)
			if err != nil {
				t.Fatal(err)
			}
			untouchedBefore, err := os.ReadFile(filepath.Join(f.directory, "existing-note.md"))
			if err != nil {
				t.Fatal(err)
			}
			var result collabsync.LocalMarkdownWriteResult
			apply := func(path string) {
				code, out := execVerb(t, "sync", "collaboration", savedCommentDeliveryApplyFlag615, path, "--approve-digest", plan.Digest, "--json")
				if code != 0 {
					t.Fatalf("delivery apply exit=%d output=%s", code, out)
				}
				result = savedCommentDeliveryCobraResult615(t, out)
			}
			if input == "stdin" {
				withGateStdin(t, string(raw), func() { apply("-") })
			} else {
				apply(planPath)
			}
			if result.State != collabsync.DeliveryDone || !result.Created || result.BindingID != binding.ID || result.ReviewDigest != plan.Digest {
				t.Fatal("real approved Comment did not finish one durable operation")
			}
			state, _, err := collabsync.InspectOperationsState(collabsync.DefaultOperationsStore())
			if err != nil || len(state.CapabilityBindings) != 1 || len(state.CapabilityOutbox) != 1 || !bytes.Equal(savedCommentPreviewWire615(t, binding), savedCommentPreviewWire615(t, state.CapabilityBindings[0])) {
				t.Fatalf("delivery reconfigured the saved destination or duplicated operations: %v", err)
			}
			comments := 0
			if err := filepath.WalkDir(f.directory, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if !entry.IsDir() && filepath.Ext(path) == ".md" && path != filepath.Join(f.directory, "existing-note.md") {
					body, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					if bytes.Count(body, []byte(request.Source.Body)) != 1 || bytes.Contains(body, []byte("UNRELATED_NATIVE_BODY_CANARY_615")) {
						t.Fatal("managed file did not contain exactly the selected Comment")
					}
					comments++
				}
				return nil
			}); err != nil || comments != 1 {
				t.Fatalf("managed Comment count=%d error=%v", comments, err)
			}
			if nativeAfter, err := os.ReadFile(nativePath); err != nil || !bytes.Equal(nativeBefore, nativeAfter) {
				t.Fatal("delivery changed native Comments")
			}
			if untouchedAfter, err := os.ReadFile(filepath.Join(f.directory, "existing-note.md")); err != nil || !bytes.Equal(untouchedBefore, untouchedAfter) {
				t.Fatal("delivery changed unrelated destination content")
			}
			destinationBefore := collaborationBindingSetupTree(t, f.directory)
			code, out := execVerb(t, "sync", "collaboration", savedCommentDeliveryApplyFlag615, planPath, "--approve-digest", plan.Digest, "--json")
			if code != 0 {
				t.Fatal("completed replay failed")
			}
			again := savedCommentDeliveryCobraResult615(t, out)
			if again.OperationID != result.OperationID || again.Created || again.State != collabsync.DeliveryDone {
				t.Fatal("completed replay duplicated or misreported the original operation")
			}
			assertCollaborationBindingSetupTree(t, f.directory, destinationBefore)
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryCobraEarlyFlagRefusals(t *testing.T) {
	syncCmd, _, err := newRootCmd().Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	for _, selected := range []string{savedCommentDeliveryPreviewFlag615, savedCommentDeliveryApplyFlag615} {
		var extras []string
		syncCmd.Flags().VisitAll(func(flag *pflag.Flag) {
			if "--"+flag.Name == selected || flag.Name == "json" || (selected == savedCommentDeliveryPreviewFlag615 && flag.Name == "dry-run") || (selected == savedCommentDeliveryApplyFlag615 && flag.Name == "approve-digest") {
				return
			}
			value := ""
			if flag.Value.Type() == "bool" {
				value = "false"
			}
			extras = append(extras, "--"+flag.Name+"="+value)
		})
		for _, extra := range extras {
			t.Run(selected+extra, func(t *testing.T) {
				f := newCollaborationBindingSetupFixture(t)
				before := collaborationBindingSetupTree(t, f.root)
				args := []string{"sync", "collaboration", selected, "UNREAD_PRIVATE_DELIVERY_CANARY_615", extra, "--json"}
				if selected == savedCommentDeliveryApplyFlag615 {
					args = append(args, "--approve-digest", "unreviewed")
				}
				code, out := execVerb(t, args...)
				if code != 2 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, "UNREAD_PRIVATE_DELIVERY_CANARY_615") || strings.Contains(out, "cannot open") {
					t.Fatalf("incompatible empty/false flag did not refuse before input: exit=%d output=%s", code, out)
				}
				assertCollaborationBindingSetupTree(t, f.root, before)
			})
		}
	}
	for _, args := range [][]string{
		{"collaboration", savedCommentDeliveryPreviewFlag615 + "="},
		{"collaboration", savedCommentDeliveryApplyFlag615 + "= \t", "--approve-digest", "unreviewed"},
		{"collaboration", savedCommentDeliveryApplyFlag615, "UNREAD_PRIVATE_DELIVERY_CANARY_615"},
		{"collaboration", savedCommentDeliveryApplyFlag615, "UNREAD_PRIVATE_DELIVERY_CANARY_615", "--approve-digest="},
		{"collaboration", savedCommentDeliveryApplyFlag615, "UNREAD_PRIVATE_DELIVERY_CANARY_615", "--approve-digest= \t"},
		{"collaboration", "unexpected", savedCommentDeliveryPreviewFlag615, "UNREAD_PRIVATE_DELIVERY_CANARY_615"},
		{"planning", savedCommentDeliveryPreviewFlag615 + "="},
		{"notion", savedCommentDeliveryApplyFlag615 + "="},
		{"linear", savedCommentDeliveryApplyFlag615 + "="},
		{savedCommentDeliveryApplyFlag615 + "="},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			before := collaborationBindingSetupTree(t, f.root)
			code, out := execVerb(t, append([]string{"sync"}, args...)...)
			if code != 2 || strings.Contains(out, "UNREAD_PRIVATE_DELIVERY_CANARY_615") || strings.Contains(out, "cannot open") {
				t.Fatal("path/approval/target refusal did not precede input")
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryCobraApprovalAndStaleMetadataRefuseWithoutWrites(t *testing.T) {
	for _, mutation := range []string{"inspection-proof", "privacy-proof", "wrong-proof", "body", "timestamp"} {
		t.Run(mutation, func(t *testing.T) {
			f, _, _ := newSavedCommentPreviewCobra615(t)
			plan := savedCommentDeliveryCobraPreview615(t, f)
			approved := plan.Digest
			switch mutation {
			case "inspection-proof":
				approved = plan.Inspection.Digest
			case "privacy-proof":
				approved = plan.Inspection.Review.Digest
			case "wrong-proof":
				approved = "sha256:" + strings.Repeat("0", 64)
			case "body":
				plan.Inspection.Request.Source.Body = "MODIFIED_DELIVERY_BODY_CANARY_615"
			case "timestamp":
				state, _, err := collabsync.InspectOperationsState(collabsync.DefaultOperationsStore())
				if err != nil {
					t.Fatal(err)
				}
				state.CapabilityBindings[0].UpdatedAt = state.CapabilityBindings[0].UpdatedAt.Add(time.Second)
				writeCollaborationBindingSetupJSON(t, collabsync.DefaultOperationsStore().Path(), state)
			}
			path := filepath.Join(f.root, "stale-delivery.json")
			writeCollaborationBindingSetupJSON(t, path, plan)
			before := collaborationBindingSetupTree(t, f.root)
			code, out := execVerb(t, "sync", "collaboration", savedCommentDeliveryApplyFlag615, path, "--approve-digest", approved, "--json")
			if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, savedCommentPreviewBody615) || strings.Contains(out, "MODIFIED_DELIVERY_BODY_CANARY_615") {
				t.Fatalf("unsafe approval/stale proof did not refuse cleanly: exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryCobraPrivacyAndUnsafeState(t *testing.T) {
	for _, mutation := range []string{"private", "credential", "incognito", "future-state", "corrupt-state"} {
		t.Run(mutation, func(t *testing.T) {
			f, request, _ := newSavedCommentPreviewCobra615(t)
			switch mutation {
			case "private":
				request.Source.Visibility = collabsync.VisibilityPrivate
			case "credential":
				request.Source.Body = "Synthetic ghp_" + strings.Repeat("x", 36)
			case "incognito":
				request.PrivacyMode = privacy.ModeIncognito
			}
			var plan collabsync.SavedLocalMarkdownCommentDeliveryPlan
			if mutation != "incognito" {
				writeCollaborationBindingSetupJSON(t, f.requestPath, request)
				plan = savedCommentDeliveryCobraPreview615(t, f)
				if (mutation == "private" || mutation == "credential") && plan.Inspection.Review.Allowed {
					t.Fatal("denied privacy treatment did not reach delivery review")
				}
			}
			if mutation == "incognito" || mutation == "corrupt-state" {
				if err := os.WriteFile(collabsync.DefaultOperationsStore().Path(), []byte("{CORRUPT_DELIVERY_STATE_CANARY_615"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if mutation == "future-state" {
				state, _, err := collabsync.InspectOperationsState(collabsync.DefaultOperationsStore())
				if err != nil {
					t.Fatal(err)
				}
				state.SchemaVersion++
				writeCollaborationBindingSetupJSON(t, collabsync.DefaultOperationsStore().Path(), state)
			}
			path := filepath.Join(f.root, "blocked-delivery.json")
			writeCollaborationBindingSetupJSON(t, path, plan)
			writeCollaborationBindingSetupJSON(t, f.requestPath, request)
			before := collaborationBindingSetupTree(t, f.root)
			args := []string{"sync", "collaboration", savedCommentDeliveryApplyFlag615, path, "--approve-digest", plan.Digest, "--json"}
			if mutation == "incognito" {
				args = []string{"sync", "collaboration", savedCommentDeliveryPreviewFlag615, f.requestPath, "--json"}
			}
			code, out := execVerb(t, args...)
			if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, request.Source.Body) || strings.Contains(out, "CORRUPT_DELIVERY_STATE_CANARY_615") {
				t.Fatal("privacy/unsafe state did not refuse without imported diagnostics")
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryCobraStrictBoundedInputAndDiagnostics(t *testing.T) {
	f, request, _ := newSavedCommentPreviewCobra615(t)
	plan := savedCommentDeliveryCobraPreview615(t, f)
	for _, operation := range []string{savedCommentDeliveryPreviewFlag615, savedCommentDeliveryApplyFlag615} {
		var value any = request
		if operation == savedCommentDeliveryApplyFlag615 {
			value = plan
		}
		valid := savedCommentPreviewWire615(t, value)
		for name, raw := range map[string][]byte{
			"duplicate":    append([]byte(`{"schema_version":1,`), valid[1:]...),
			"unknown":      append([]byte(`{"PRIVATE_DECODER_CANARY_615":"PRIVATE_VALUE_CANARY_615",`), valid[1:]...),
			"case":         bytes.Replace(valid, []byte(`"schema_version"`), []byte(`"SCHEMA_VERSION"`), 1),
			"trailing":     append(append([]byte(nil), valid...), []byte(` {"PRIVATE_DECODER_CANARY_615":true}`)...),
			"invalid-utf8": append([]byte{'{', '"', 0xff, '"', ':', '0', '}'}, valid...),
			"unicode":      []byte(`{"schema_version":1,"PRIVATE_DECODER_CANARY_615":"\ud800"}`),
			"depth":        []byte(`{"PRIVATE_DECODER_CANARY_615":` + strings.Repeat("[", localMarkdownSetupInputDepth+1) + "0" + strings.Repeat("]", localMarkdownSetupInputDepth+1) + "}"),
			"limit":        []byte(strings.Repeat(" ", planningSyncInputLimit+1)),
		} {
			t.Run(operation+name, func(t *testing.T) {
				path := filepath.Join(f.root, "strict-delivery-input.json")
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
				before := collaborationBindingSetupTree(t, f.root)
				args := []string{"sync", "collaboration", operation, path, "--json"}
				if operation == savedCommentDeliveryApplyFlag615 {
					args = append(args, "--approve-digest", plan.Digest)
				}
				code, out := execVerb(t, args...)
				if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, "PRIVATE_DECODER_CANARY_615") || strings.Contains(out, "PRIVATE_VALUE_CANARY_615") || strings.Contains(out, path) || strings.Contains(out, savedCommentPreviewBody615) {
					t.Fatalf("strict delivery decoder leaked or accepted input: exit=%d output=%s", code, out)
				}
				assertCollaborationBindingSetupTree(t, f.root, before)
			})
		}
	}
	unsafe := errors.New("unexpected filesystem PRIVATE_PATH_CANARY_615 and PRIVATE_BODY_CANARY_615")
	if got := savedLocalMarkdownCommentDeliveryDiagnostic(unsafe); strings.Contains(got, "CANARY_615") || !strings.Contains(got, "inspect durable operation state") {
		t.Fatal("unexpected execution diagnostics leaked content or promised no queue mutation")
	}
}
