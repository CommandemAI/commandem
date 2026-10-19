package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Validate this standalone flag boundary before any legacy content or
// configuration dispatcher, including explicitly supplied empty/false flags.
func dispatchSavedLocalMarkdownCommentPreview(cmd *cobra.Command) (bool, int) {
	const flagName = "preview-saved-local-markdown-comment"
	if !cmd.Flags().Changed(flagName) {
		return false, 0
	}
	invalid := ""
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		switch flag.Name {
		case flagName, "json", "dry-run":
			return
		}
		if invalid == "" {
			invalid = flag.Name
		}
	})
	if invalid != "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by standalone saved Local Markdown Comment preview\n", invalid)
		return true, 2
	}
	path, _ := cmd.Flags().GetString(flagName)
	if strings.TrimSpace(path) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --preview-saved-local-markdown-comment requires a request file or - for stdin")
		return true, 2
	}
	var request collabsync.SavedLocalMarkdownCommentRequest
	if err := decodeLocalMarkdownSetupInput(path, &request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: preview saved Local Markdown Comment:", savedLocalMarkdownCommentPreviewDiagnostic(err))
		return true, 1
	}
	if err := collabsync.ValidateSavedLocalMarkdownCommentRequest(request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: preview saved Local Markdown Comment:", savedLocalMarkdownCommentPreviewDiagnostic(err))
		return true, 1
	}
	plan, err := collabsync.InspectSavedLocalMarkdownComment(collabsync.DefaultOperationsStore(), request)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: preview saved Local Markdown Comment:", savedLocalMarkdownCommentPreviewDiagnostic(err))
		return true, 1
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	response := collaborationSyncResponse{
		SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion,
		Action:        collabsync.SurfacePreview, SavedLocalMarkdownCommentPlan: &plan,
	}
	return true, printCollaborationSyncResponse(response, jsonOutput)
}

// Only exact content-free causes cross this boundary. Unexpected decoder,
// filesystem or future package errors must never echo imported data or paths.
func savedLocalMarkdownCommentPreviewDiagnostic(err error) string {
	message := err.Error()
	switch message {
	case "cannot open setup input", "cannot read setup input",
		"setup input must be valid UTF-8", "setup input must be one strict JSON object",
		"setup input does not match its required schema", "setup input exceeds its nesting limit",
		"setup input contains malformed Unicode escapes", "setup input contains duplicate object members":
		return strings.ReplaceAll(message, "setup input", "saved Comment input")
	case "saved Local Markdown Comment preview requires the exact saved project identity",
		"saved Local Markdown Comment preview requires an operations store path",
		"saved Local Markdown Comment preview cannot inspect operations artifacts",
		"saved Local Markdown Comment preview cannot inspect strict operations state",
		"saved Local Markdown Comment preview binding was not found",
		"saved Local Markdown Comment preview request contains invalid UTF-8",
		"saved Local Markdown Comment preview privacy mode is invalid",
		"Incognito refuses saved Local Markdown Comment preview before persistent state is read",
		"unsupported saved Local Markdown Comment preview request schema",
		"saved Local Markdown Comment preview requires exact binding identity and stored contract digest",
		"saved Local Markdown Comment preview requires a valid local top-level non-tombstone Comment create",
		"saved Local Markdown Comment preview binding contains invalid UTF-8",
		"saved Local Markdown Comment preview requires the exact saved collaboration binding and contract digest",
		"saved Local Markdown Comment preview binding identity is invalid",
		"saved Local Markdown Comment preview requires credential-free push-only local-primary configuration",
		"saved Local Markdown Comment preview requires a clean absolute saved container",
		"saved Local Markdown Comment preview requires valid nonzero stored timestamps",
		"saved Local Markdown Comment preview contract is not strict configuration",
		"saved Local Markdown Comment preview contract metadata is invalid",
		"saved Local Markdown Comment preview contract disagrees with its saved envelope",
		"saved Local Markdown Comment preview requires current Local Markdown mapping and capability evidence":
		return message
	}
	if message == fmt.Sprintf("setup input exceeds %d bytes", planningSyncInputLimit) {
		return fmt.Sprintf("saved Comment input exceeds %d bytes", planningSyncInputLimit)
	}
	return "saved destination or Comment preview failed validation; no content written or queued"
}

func printSavedLocalMarkdownCommentPreviewText(response collaborationSyncResponse) bool {
	plan := response.SavedLocalMarkdownCommentPlan
	if plan == nil {
		return false
	}
	fmt.Printf("Saved Local Markdown Comment preview\n  effect: Preview only; apply unavailable\n  binding: %q\n  project: %q\n  destination: %q\n  account / Profile: %q / %q\n  apply available: %t\n  allowed: %t\n  stored contract proof: %s\n  complete binding snapshot proof: %s\n  preview plan proof: %s\n  content review proof: %s\n",
		plan.Binding.ID, plan.Binding.LocalProject, plan.Binding.RemoteContainer,
		plan.Binding.Account, plan.Binding.Profile, plan.ApplyAvailable, plan.Review.Allowed,
		plan.Request.ContractDigest, plan.BindingSnapshotDigest, plan.Digest, plan.Review.Digest)
	for _, disclosure := range plan.Disclosures {
		fmt.Printf("  disclosure: %s\n", disclosure)
	}
	for _, denial := range plan.Review.Denials {
		fmt.Printf("  blocked: %s\n", denial)
	}
	return true
}
