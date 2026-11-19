package e2e

import (
	"bytes"
	"encoding/json"
	"io/fs"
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

const savedCommentDeliveryPreviewCLIFlag615 = "--preview-saved-local-markdown-comment-delivery"
const savedCommentDeliveryApplyCLIFlag615 = "--apply-saved-local-markdown-comment-delivery"

func savedCommentDeliveryCLIPlan615(t *testing.T, out string) collabsync.SavedLocalMarkdownCommentDeliveryPlan {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("real binary did not produce a distinct delivery preview envelope")
	}
	var plan collabsync.SavedLocalMarkdownCommentDeliveryPlan
	if err := json.Unmarshal(envelope["saved_local_markdown_comment_delivery_plan"], &plan); err != nil || plan.SchemaVersion != 1 || plan.Kind != "saved_local_markdown_comment_delivery" || plan.Digest == "" || plan.Inspection.ApplyAvailable || plan.Digest == plan.Inspection.Digest || plan.Digest == plan.Inspection.Review.Digest {
		t.Fatal("real binary lost the distinct delivery approval or changed read-only inspection")
	}
	return plan
}

func savedCommentDeliveryCLIResult615(t *testing.T, out string) collabsync.LocalMarkdownWriteResult {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || len(envelope) != 4 || string(envelope["action"]) != `"apply"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("real binary did not produce the existing content-free write result envelope")
	}
	var result collabsync.LocalMarkdownWriteResult
	if err := json.Unmarshal(envelope["local_markdown_write"], &result); err != nil || result.OperationID == "" || result.SchemaVersion != 1 || result.BindingID == "" {
		t.Fatal("real binary omitted durable delivery identity")
	}
	for _, canary := range []string{savedCommentPreviewCLIBody615, "UNRELATED_CLI_NATIVE_BODY_CANARY_615", "private-note-body-canary"} {
		if strings.Contains(out, canary) {
			t.Fatal("real delivery result leaked Comment or unrelated content")
		}
	}
	return result
}

func savedCommentDeliveryCLIPreview615(t *testing.T, f *bindingSetupCLI, request collabsync.SavedLocalMarkdownCommentRequest) collabsync.SavedLocalMarkdownCommentDeliveryPlan {
	t.Helper()
	out, stderr, code := f.run(bindingSetupJSON(t, request), "sync", "collaboration", savedCommentDeliveryPreviewCLIFlag615, "-", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("real delivery review exit=%d stderr=%s", code, stderr)
	}
	return savedCommentDeliveryCLIPlan615(t, out)
}

func TestSavedLocalMarkdownCommentDeliveryCLIReviewFileStdinLegacyAndPlain(t *testing.T) {
	t.Parallel()
	f, request, binding := newSavedCommentPreviewCLI615(t)
	path := filepath.Join(f.c.home, "delivery-request.json")
	f.write(path, bindingSetupJSON(t, request))
	before := collaborationFileModesTree(t, f.c.home)
	stdinOut, stderr, code := f.run(bindingSetupJSON(t, request), "sync", "collaboration", savedCommentDeliveryPreviewCLIFlag615, "-", "--json", "--dry-run=false")
	if code != 0 || stderr != "" {
		t.Fatalf("real stdin delivery review exit=%d stderr=%s", code, stderr)
	}
	plan := savedCommentDeliveryCLIPlan615(t, stdinOut)
	out, stderr, code := f.run(nil, "sync", "collaboration", savedCommentDeliveryPreviewCLIFlag615, path, "--json", "--dry-run")
	if code != 0 || stderr != "" || out != stdinOut || !strings.Contains(out, request.Source.Body) {
		t.Fatal("real file/stdin delivery review mismatch or explicit review omitted selected content")
	}
	store := collabsync.NewOperationsStore(filepath.Join(f.support, "collaboration-operations.json"), nil)
	want, err := collabsync.InspectSavedLocalMarkdownCommentDelivery(store, request)
	if err != nil || !bytes.Equal(bindingSetupJSON(t, plan), bindingSetupJSON(t, want)) {
		t.Fatalf("real CLI changed complete delivery proof: %v", err)
	}
	out, stderr, code = f.run(nil, "sync", "collaboration", savedCommentDeliveryPreviewCLIFlag615, path, "--json=false")
	if code != 0 || stderr != "" || !strings.Contains(out, "delivery approval: "+plan.Digest) || strings.Contains(out, request.Source.Body) {
		t.Fatal("real plain review hides approval or exposes selected content")
	}
	for _, value := range []string{binding.ID, binding.RemoteContainer, binding.Profile, binding.Account, binding.LocalProject} {
		if !strings.Contains(out, strconv.Quote(value)) {
			t.Fatal("real plain metadata is not quoted")
		}
	}
	out, stderr, code = f.run(bindingSetupJSON(t, request), "sync", "collaboration", savedCommentPreviewCLIFlag615, "-", "--json")
	if code != 0 || stderr != "" || !bytes.Equal(bindingSetupJSON(t, savedCommentPreviewCLIPlan615(t, out)), bindingSetupJSON(t, plan.Inspection)) {
		t.Fatal("existing read-only preview contract changed")
	}
	savedCommentPreviewCLIUnchanged615(t, f, before)
}

func TestSavedLocalMarkdownCommentDeliveryCLIApprovedApplyFileStdinExactlyOnce(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"file", "stdin"} {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			f, request, binding := newSavedCommentPreviewCLI615(t)
			plan := savedCommentDeliveryCLIPreview615(t, f, request)
			path := filepath.Join(f.c.home, "approved-delivery.json")
			payload := bindingSetupJSON(t, plan)
			f.write(path, payload)
			nativePath := filepath.Join(f.support, "collaboration.json")
			nativeBefore, err := os.ReadFile(nativePath)
			if err != nil {
				t.Fatal(err)
			}
			untouchedBefore, err := os.ReadFile(filepath.Join(f.dir, "existing-note.md"))
			if err != nil {
				t.Fatal(err)
			}
			var stdin []byte
			selected := path
			if input == "stdin" {
				stdin, selected = payload, "-"
			}
			out, stderr, code := f.run(stdin, "sync", "collaboration", savedCommentDeliveryApplyCLIFlag615, selected, "--approve-digest", plan.Digest, "--json")
			if code != 0 || stderr != "" {
				t.Fatalf("real delivery exit=%d stderr=%s", code, stderr)
			}
			result := savedCommentDeliveryCLIResult615(t, out)
			if !result.Created || result.State != collabsync.DeliveryDone || result.ReviewDigest != plan.Digest || result.BindingID != binding.ID {
				t.Fatal("real Comment delivery omitted complete approval or durable success")
			}
			stateRaw, err := os.ReadFile(filepath.Join(f.support, "collaboration-operations.json"))
			if err != nil {
				t.Fatal(err)
			}
			var state collabsync.OperationsState
			if err := json.Unmarshal(stateRaw, &state); err != nil || collabsync.ValidateOperationsState(state) != nil || len(state.CapabilityBindings) != 1 || len(state.CapabilityOutbox) != 1 || !bytes.Equal(bindingSetupJSON(t, binding), bindingSetupJSON(t, state.CapabilityBindings[0])) {
				t.Fatal("real apply reconfigured the saved push-only binding or duplicated operations")
			}
			files := 0
			if err := filepath.WalkDir(f.dir, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if !entry.IsDir() && filepath.Ext(path) == ".md" && path != filepath.Join(f.dir, "existing-note.md") {
					body, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					if bytes.Count(body, []byte(request.Source.Body)) != 1 || bytes.Contains(body, []byte("UNRELATED_CLI_NATIVE_BODY_CANARY_615")) {
						t.Fatal("real managed file did not deliver exactly selected Comment content")
					}
					files++
				}
				return nil
			}); err != nil || files != 1 {
				t.Fatalf("real managed Comment files=%d error=%v", files, err)
			}
			if nativeAfter, err := os.ReadFile(nativePath); err != nil || !bytes.Equal(nativeBefore, nativeAfter) {
				t.Fatal("real delivery changed native Comment bytes")
			}
			if untouchedAfter, err := os.ReadFile(filepath.Join(f.dir, "existing-note.md")); err != nil || !bytes.Equal(untouchedBefore, untouchedAfter) {
				t.Fatal("real delivery changed unrelated destination bytes")
			}
			before := collaborationFileModesTree(t, f.dir)
			out, stderr, code = f.run(payload, "sync", "collaboration", savedCommentDeliveryApplyCLIFlag615, "-", "--approve-digest", plan.Digest, "--json")
			if code != 0 || stderr != "" {
				t.Fatal("real completed replay failed")
			}
			again := savedCommentDeliveryCLIResult615(t, out)
			if again.OperationID != result.OperationID || again.Created || again.State != collabsync.DeliveryDone {
				t.Fatal("real completed replay duplicated or changed operation identity")
			}
			if after := collaborationFileModesTree(t, f.dir); !reflect.DeepEqual(before, after) {
				t.Fatal("completed replay touched the managed destination")
			}
			f.noProvider()
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryCLIEarlyFlagsApprovalAndTargets(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"collaboration", savedCommentDeliveryPreviewCLIFlag615 + "="},
		{"collaboration", savedCommentDeliveryApplyCLIFlag615, "UNREAD_DELIVERY_PATH_CANARY_615"},
		{"collaboration", savedCommentDeliveryApplyCLIFlag615, "UNREAD_DELIVERY_PATH_CANARY_615", "--approve-digest= \t"},
		{"collaboration", savedCommentDeliveryApplyCLIFlag615, "UNREAD_DELIVERY_PATH_CANARY_615", "--approve-digest", "proof", "--dry-run=false"},
		{"collaboration", savedCommentDeliveryPreviewCLIFlag615, "UNREAD_DELIVERY_PATH_CANARY_615", "--approve-digest="},
		{"collaboration", savedCommentDeliveryPreviewCLIFlag615, "UNREAD_DELIVERY_PATH_CANARY_615", "--apply-local-markdown="},
		{"collaboration", savedCommentDeliveryPreviewCLIFlag615, "UNREAD_DELIVERY_PATH_CANARY_615", "--apply-migration=false"},
		{"collaboration", savedCommentDeliveryApplyCLIFlag615, "UNREAD_DELIVERY_PATH_CANARY_615", "--approve-digest", "proof", "--connection-profile="},
		{"collaboration", savedCommentDeliveryPreviewCLIFlag615, "UNREAD_DELIVERY_PATH_CANARY_615", savedCommentDeliveryApplyCLIFlag615 + "="},
		{"collaboration", "unexpected", savedCommentDeliveryPreviewCLIFlag615, "UNREAD_DELIVERY_PATH_CANARY_615"},
		{"planning", savedCommentDeliveryPreviewCLIFlag615 + "="},
		{"notion", savedCommentDeliveryApplyCLIFlag615 + "="},
		{"linear", savedCommentDeliveryApplyCLIFlag615 + "="},
		{savedCommentDeliveryPreviewCLIFlag615 + "="},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			f := newBindingSetupCLI(t)
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(nil, append([]string{"sync"}, args...)...)
			bindingSetupRequireRefusal(t, out, stderr, code, 2)
			if strings.Contains(stderr, "UNREAD_DELIVERY_PATH_CANARY_615") || strings.Contains(stderr, "cannot open") {
				t.Fatal("real flags/approval refusal did not precede private input")
			}
			savedCommentPreviewCLIUnchanged615(t, f, before)
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryCLIStalePrivacyAndStrictInputRefusals(t *testing.T) {
	t.Parallel()
	for _, treatment := range []string{"wrong-approval", "inspection-approval", "privacy-approval", "stale-timestamp", "private", "credential", "incognito", "future-state", "corrupt-state", "duplicate-plan", "unknown-plan", "case-plan", "trailing-plan", "invalid-utf8-plan", "malformed-surrogate-plan", "depth-plan", "oversized-plan"} {
		t.Run(treatment, func(t *testing.T) {
			t.Parallel()
			f, request, _ := newSavedCommentPreviewCLI615(t)
			if treatment == "private" {
				request.Source.Visibility = collabsync.VisibilityPrivate
			} else if treatment == "credential" {
				request.Source.Body = "Synthetic ghp_" + strings.Repeat("x", 36)
			}
			plan := savedCommentDeliveryCLIPreview615(t, f, request)
			approved := plan.Digest
			payload := bindingSetupJSON(t, plan)
			switch treatment {
			case "wrong-approval":
				approved = "sha256:" + strings.Repeat("0", 64)
			case "inspection-approval":
				approved = plan.Inspection.Digest
			case "privacy-approval":
				approved = plan.Inspection.Review.Digest
			case "stale-timestamp", "future-state":
				path := filepath.Join(f.support, "collaboration-operations.json")
				stateRaw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var state collabsync.OperationsState
				if err := json.Unmarshal(stateRaw, &state); err != nil {
					t.Fatal(err)
				}
				if treatment == "future-state" {
					state.SchemaVersion++
				} else {
					state.CapabilityBindings[0].UpdatedAt = state.CapabilityBindings[0].UpdatedAt.Add(time.Second)
				}
				f.write(path, bindingSetupJSON(t, state))
			case "corrupt-state", "incognito":
				f.write(filepath.Join(f.support, "collaboration-operations.json"), []byte("{CORRUPT_DELIVERY_STATE_CANARY_615"))
			case "duplicate-plan":
				payload = append([]byte(`{"schema_version":1,`), payload[1:]...)
			case "unknown-plan":
				payload = append([]byte(`{"PRIVATE_DECODER_KEY_CANARY_615":"PRIVATE_DECODER_VALUE_CANARY_615",`), payload[1:]...)
			case "case-plan":
				payload = bytes.Replace(payload, []byte(`"schema_version"`), []byte(`"SCHEMA_VERSION"`), 1)
			case "trailing-plan":
				payload = append(payload, []byte(` {"PRIVATE_DECODER_KEY_CANARY_615":true}`)...)
			case "invalid-utf8-plan":
				payload = []byte{'{', '"', 0xff, '"', ':', '0', '}'}
			case "malformed-surrogate-plan":
				payload = []byte(`{"schema_version":1,"kind":"\ud800"}`)
			case "depth-plan":
				payload = []byte(`{"PRIVATE_DECODER_KEY_CANARY_615":` + strings.Repeat("[", 65) + "0" + strings.Repeat("]", 65) + "}")
			case "oversized-plan":
				payload = []byte(strings.Repeat(" ", (2<<20)+1))
			}
			if (treatment == "private" || treatment == "credential") && plan.Inspection.Review.Allowed {
				t.Fatal("actual review did not receive denied privacy treatment")
			}
			args := []string{"sync", "collaboration", savedCommentDeliveryApplyCLIFlag615, "-", "--approve-digest", approved, "--json"}
			if treatment == "incognito" {
				request.PrivacyMode = privacy.ModeIncognito
				payload = bindingSetupJSON(t, request)
				args = []string{"sync", "collaboration", savedCommentDeliveryPreviewCLIFlag615, "-", "--json"}
			}
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(payload, args...)
			bindingSetupRequireRefusal(t, out, stderr, code, 1)
			for _, canary := range []string{request.Source.Body, "CORRUPT_DELIVERY_STATE_CANARY_615", "PRIVATE_DECODER_KEY_CANARY_615", "PRIVATE_DECODER_VALUE_CANARY_615"} {
				if strings.Contains(stderr, canary) {
					t.Fatal("actual refusal exposed imported content or state")
				}
			}
			savedCommentPreviewCLIUnchanged615(t, f, before)
		})
	}
}
