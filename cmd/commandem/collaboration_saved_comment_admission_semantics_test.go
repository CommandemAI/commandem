package main

import (
	"context"
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"strings"
	"testing"
)

// Independent current package call with a nil store proves the exact pure
// rejection is reached without needing a support locator or persistent reader.
func savedAdmissionPureRefusal615(t *testing.T, raw, selector string, extra []string, diagnostic string) {
	t.Helper()
	var err error
	var prefix string
	switch selector {
	case "preview-saved-local-markdown-comment", "preview-saved-local-markdown-comment-delivery":
		var request collabsync.SavedLocalMarkdownCommentRequest
		if decodeErr := json.Unmarshal([]byte(raw), &request); decodeErr != nil {
			t.Fatal("INVALID_PURE_DELIVERY_ADMISSION_615: fixture JSON", decodeErr)
		}
		if selector == "preview-saved-local-markdown-comment" {
			_, err = collabsync.InspectSavedLocalMarkdownComment(nil, request)
			prefix = "commandem: preview saved Local Markdown Comment: "
		} else {
			_, err = collabsync.InspectSavedLocalMarkdownCommentDelivery(nil, request)
			prefix = "commandem: preview saved Local Markdown Comment delivery: "
		}
	case "apply-saved-local-markdown-comment-delivery":
		var plan collabsync.SavedLocalMarkdownCommentDeliveryPlan
		if decodeErr := json.Unmarshal([]byte(raw), &plan); decodeErr != nil {
			t.Fatal("INVALID_PURE_DELIVERY_ADMISSION_615: fixture JSON", decodeErr)
		}
		if len(extra) != 1 || !strings.HasPrefix(extra[0], "--approve-digest=") {
			t.Fatal("INVALID_PURE_DELIVERY_ADMISSION_615: approval fixture")
		}
		_, err = collabsync.ApplySavedLocalMarkdownCommentDelivery(context.Background(), nil, plan, strings.TrimPrefix(extra[0], "--approve-digest="))
		prefix = "commandem: apply saved Local Markdown Comment delivery: "
	default:
		t.Fatal("INVALID_PURE_DELIVERY_ADMISSION_615: unknown selector")
	}
	want := strings.TrimSuffix(strings.TrimPrefix(diagnostic, prefix), "\n")
	if err == nil || err.Error() != want {
		t.Fatal("INVALID_PURE_DELIVERY_ADMISSION_615: nil-store pure refusal not delivered", err)
	}
	t.Logf("SAVED_ADMISSION_PURE_REFUSAL_615 selector=%s store_nil=true exact_cause=%q", selector, err.Error())
}

func TestSavedCommentAdmission615C1(t *testing.T) {
	validProof := "sha256:" + strings.Repeat("0", 64)
	for _, arm := range []struct {
		name, raw, selector, want string
		extra                     []string
		dispatch                  func(*cobra.Command) (bool, int)
	}{
		{"saved-preview-incognito", `{"schema_version":999,"privacy_mode":"incognito"}`, "preview-saved-local-markdown-comment", "commandem: preview saved Local Markdown Comment: Incognito refuses saved Local Markdown Comment preview before persistent state is read\n", nil, dispatchSavedLocalMarkdownCommentPreview},
		{"delivery-preview-incognito", `{"schema_version":999,"privacy_mode":"incognito"}`, "preview-saved-local-markdown-comment-delivery", "commandem: preview saved Local Markdown Comment delivery: Incognito refuses saved Local Markdown Comment preview before persistent state is read\n", nil, dispatchSavedLocalMarkdownCommentDelivery},
		{"saved-preview-schema", `{"schema_version":999,"privacy_mode":"standard"}`, "preview-saved-local-markdown-comment", "commandem: preview saved Local Markdown Comment: unsupported saved Local Markdown Comment preview request schema\n", nil, dispatchSavedLocalMarkdownCommentPreview},
		{"delivery-preview-schema", `{"schema_version":999,"privacy_mode":"standard"}`, "preview-saved-local-markdown-comment-delivery", "commandem: preview saved Local Markdown Comment delivery: unsupported saved Local Markdown Comment preview request schema\n", nil, dispatchSavedLocalMarkdownCommentDelivery},
		{"apply-approval-grammar", `{}`, "apply-saved-local-markdown-comment-delivery", "commandem: apply saved Local Markdown Comment delivery: saved Local Markdown Comment delivery requires an explicit delivery approval digest\n", []string{"--approve-digest=not-a-proof"}, dispatchSavedLocalMarkdownCommentDelivery},
		{"apply-plan-schema", `{}`, "apply-saved-local-markdown-comment-delivery", "commandem: apply saved Local Markdown Comment delivery: unsupported saved Local Markdown Comment delivery plan\n", []string{"--approve-digest=" + validProof}, dispatchSavedLocalMarkdownCommentDelivery},
		{"apply-incognito", `{"schema_version":1,"kind":"saved_local_markdown_comment_delivery","inspection":{"request":{"schema_version":999,"privacy_mode":"incognito"}}}`, "apply-saved-local-markdown-comment-delivery", "commandem: apply saved Local Markdown Comment delivery: Incognito refuses saved Local Markdown Comment preview before persistent state is read\n", []string{"--approve-digest=" + validProof}, dispatchSavedLocalMarkdownCommentDelivery},
	} {
		t.Run(arm.name, func(t *testing.T) {
			savedAdmissionPureRefusal615(t, arm.raw, arm.selector, arm.extra, arm.want)
			f := savedAdmissionFixtureBuild615(t, arm.raw)
			args := append([]string{"--" + arm.selector, f.request, "--json"}, arm.extra...)
			cmd := f.parsedCommand(t, args...)
			handled, code, out, diagnostic := savedAdmissionCapture615(t, cmd, arm.dispatch)
			classification := f.classify(t)
			savedAdmissionLog615(t, arm.name, args, handled, code, out, diagnostic, classification)
			if !handled || code != 1 || out != "" || diagnostic != arm.want {
				t.Fatal("INVALID_SEMANTIC_ADMISSION_615: expected pure privacy/schema/approval refusal was not delivered", handled, code, out, diagnostic)
			}
			if classification == "migrated" {
				t.Fatal("SAVED_COMMENT_PRE_ADMISSION_MIGRATION_615: exact owned legacy directory renamed before genuine pure semantic refusal")
			}
			if classification != "preserved" {
				t.Fatal("INVALID_WITNESS_ADMISSION_615: unclassified fixture outcome")
			}
		})
	}
}
