package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// A delivery approval is distinct from the existing read-only inspection.
// Changed flags, including explicit empty/false values, refuse before reading
// private input or opening persistent state.
func dispatchSavedLocalMarkdownCommentDelivery(cmd *cobra.Command) (bool, int) {
	const previewFlag = "preview-saved-local-markdown-comment-delivery"
	const applyFlag = "apply-saved-local-markdown-comment-delivery"
	previewChanged, applyChanged := cmd.Flags().Changed(previewFlag), cmd.Flags().Changed(applyFlag)
	if !previewChanged && !applyChanged {
		return false, 0
	}
	if previewChanged && applyChanged {
		fmt.Fprintln(os.Stderr, "commandem: choose only one saved Local Markdown Comment delivery operation")
		return true, 2
	}
	selected := previewFlag
	if applyChanged {
		selected = applyFlag
	}
	invalid := ""
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if flag.Name == selected || flag.Name == "json" || (previewChanged && flag.Name == "dry-run") || (applyChanged && flag.Name == "approve-digest") {
			return
		}
		if invalid == "" {
			invalid = flag.Name
		}
	})
	if invalid != "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by standalone saved Local Markdown Comment delivery\n", invalid)
		return true, 2
	}
	path, _ := cmd.Flags().GetString(selected)
	if strings.TrimSpace(path) == "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s requires a request file or - for stdin\n", selected)
		return true, 2
	}
	approved, _ := cmd.Flags().GetString("approve-digest")
	if applyChanged && strings.TrimSpace(approved) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --apply-saved-local-markdown-comment-delivery requires --approve-digest from the reviewed delivery preview")
		return true, 2
	}
	response := collaborationSyncResponse{SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion}
	if previewChanged {
		var request collabsync.SavedLocalMarkdownCommentRequest
		if err := decodeLocalMarkdownSetupInput(path, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: preview saved Local Markdown Comment delivery:", savedLocalMarkdownCommentDeliveryDiagnostic(err))
			return true, 1
		}
		if err := collabsync.ValidateSavedLocalMarkdownCommentRequest(request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: preview saved Local Markdown Comment delivery:", savedLocalMarkdownCommentDeliveryDiagnostic(err))
			return true, 1
		}
		plan, err := collabsync.InspectSavedLocalMarkdownCommentDelivery(collabsync.DefaultOperationsStore(), request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: preview saved Local Markdown Comment delivery:", savedLocalMarkdownCommentDeliveryDiagnostic(err))
			return true, 1
		}
		response.Action, response.SavedLocalMarkdownCommentDeliveryPlan = collabsync.SurfacePreview, &plan
	} else {
		var plan collabsync.SavedLocalMarkdownCommentDeliveryPlan
		if err := decodeLocalMarkdownSetupInput(path, &plan); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: apply saved Local Markdown Comment delivery:", savedLocalMarkdownCommentDeliveryDiagnostic(err))
			return true, 1
		}
		if err := collabsync.ValidateSavedLocalMarkdownCommentDeliveryApproval(plan, approved); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: apply saved Local Markdown Comment delivery:", savedLocalMarkdownCommentDeliveryDiagnostic(err))
			return true, 1
		}
		result, err := collabsync.ApplySavedLocalMarkdownCommentDelivery(cmd.Context(), collabsync.DefaultOperationsStore(), plan, approved)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: apply saved Local Markdown Comment delivery:", savedLocalMarkdownCommentDeliveryDiagnostic(err))
			return true, 1
		}
		response.Action, response.LocalMarkdownWrite = collabsync.SurfaceApply, &result
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	return true, printCollaborationSyncResponse(response, jsonOutput)
}

// Imported diagnostics can contain Comment content, paths or provider data.
// Preserve only a fixed set of content-free causes. An execution failure is
// not a guarantee that nothing was queued; callers must inspect durable state.
func savedLocalMarkdownCommentDeliveryDiagnostic(err error) string {
	message := err.Error()
	switch message {
	case "cannot open setup input", "cannot read setup input",
		"setup input must be valid UTF-8", "setup input must be one strict JSON object",
		"setup input does not match its required schema", "setup input exceeds its nesting limit",
		"setup input contains malformed Unicode escapes", "setup input contains duplicate object members":
		return strings.ReplaceAll(message, "setup input", "saved Comment delivery input")
	case "saved Local Markdown Comment delivery cannot encode its approval",
		"saved Local Markdown Comment delivery plan exceeds its 2 MiB canonical JSON limit",
		"saved Local Markdown Comment delivery cannot digest its approval",
		"saved Local Markdown Comment delivery requires an explicit delivery approval digest",
		"saved Local Markdown Comment delivery approval does not match the complete delivery plan",
		"saved Local Markdown Comment delivery cannot construct its local adapter",
		"saved Local Markdown Comment delivery failed; inspect the durable operation state before retrying",
		"saved Local Markdown Comment delivery is not currently due or is already claimed",
		"saved Local Markdown Comment delivery cannot inspect its durable result",
		"saved Local Markdown Comment delivery operation is missing from durable state",
		"unsupported saved Local Markdown Comment delivery plan",
		"saved Local Markdown Comment delivery plan no longer matches its captured evidence",
		"saved Local Markdown Comment delivery privacy review is denied or invalid",
		"saved Local Markdown Comment delivery refuses credential-like material in its retained evidence",
		"saved Local Markdown Comment delivery requires an operations store path",
		"saved Local Markdown Comment delivery refuses ambiguous operations artifacts",
		"saved Local Markdown Comment delivery requires strict current operations state",
		"saved Local Markdown Comment delivery cannot acquire its operations lock",
		"saved Local Markdown Comment delivery cannot encode its durable proof",
		"saved Local Markdown Comment delivery operation proof collides with retained state",
		"saved Local Markdown Comment delivery review exists without its atomic operation",
		"saved Local Markdown Comment delivery requires a valid operations clock",
		"saved Local Markdown Comment delivery would invalidate retained operations state",
		"saved Local Markdown Comment delivery cannot persist its atomic operation",
		"saved Local Markdown Comment delivery binding snapshot is stale",
		"saved Local Markdown Comment delivery retained envelope is invalid",
		"saved Local Markdown Comment delivery operation does not match its retained approval":
		return message
	}
	if message == fmt.Sprintf("setup input exceeds %d bytes", planningSyncInputLimit) {
		return fmt.Sprintf("saved Comment delivery input exceeds %d bytes", planningSyncInputLimit)
	}
	if safe := savedLocalMarkdownCommentPreviewDiagnostic(err); safe == message {
		return safe
	}
	return "saved Comment delivery failed validation or execution; inspect durable operation state before retrying"
}

func printSavedLocalMarkdownCommentDeliveryText(response collaborationSyncResponse) bool {
	plan := response.SavedLocalMarkdownCommentDeliveryPlan
	if plan == nil {
		return false
	}
	inspection := plan.Inspection
	fmt.Printf("Saved Local Markdown Comment delivery preview\n  effect: Approved apply delivers only this reviewed Comment\n  binding: %q\n  project: %q\n  destination: %q\n  account / Profile: %q / %q\n  allowed: %t\n  stored contract proof: %s\n  complete binding snapshot proof: %s\n  inspection proof (not approval): %s\n  content review proof (not approval): %s\n  delivery approval: %s\n",
		inspection.Binding.ID, inspection.Binding.LocalProject, inspection.Binding.RemoteContainer,
		inspection.Binding.Account, inspection.Binding.Profile, inspection.Review.Allowed,
		inspection.Request.ContractDigest, inspection.BindingSnapshotDigest, inspection.Digest, inspection.Review.Digest, plan.Digest)
	for _, disclosure := range plan.Disclosures {
		fmt.Printf("  disclosure: %s\n", disclosure)
	}
	for _, denial := range inspection.Review.Denials {
		fmt.Printf("  blocked: %s\n", denial)
	}
	return true
}
