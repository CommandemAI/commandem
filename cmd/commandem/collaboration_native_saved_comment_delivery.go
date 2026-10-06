package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func dispatchNativeSavedLocalMarkdownCommentDelivery(cmd *cobra.Command) (bool, int) {
	const flagName = "preview-native-local-markdown-comment-delivery"
	if !cmd.Flags().Changed(flagName) {
		return false, 0
	}
	invalid := ""
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if flag.Name != flagName && flag.Name != "json" && flag.Name != "dry-run" && invalid == "" {
			invalid = flag.Name
		}
	})
	if invalid != "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by standalone native Comment delivery preview\n", invalid)
		return true, 2
	}
	path, _ := cmd.Flags().GetString(flagName)
	if strings.TrimSpace(path) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --preview-native-local-markdown-comment-delivery requires a request file or - for stdin")
		return true, 2
	}
	var request collabsync.NativeSavedLocalMarkdownCommentDeliveryRequest
	if err := decodeLocalMarkdownSetupInput(path, &request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: preview native Comment delivery:", nativeSavedCommentDeliveryDiagnostic(err))
		return true, 1
	}
	// The default support locator may migrate a legacy directory. Invalid and
	// Incognito requests must refuse before either locator is invoked.
	if err := collabsync.ValidateNativeSavedLocalMarkdownCommentDeliveryRequest(request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: preview native Comment delivery:", nativeSavedCommentDeliveryDiagnostic(err))
		return true, 1
	}
	capture, plan, err := collabsync.InspectNativeSavedLocalMarkdownCommentDelivery(
		collabsync.DefaultNativeStore(), collabsync.DefaultOperationsStore(), request)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: preview native Comment delivery:", nativeSavedCommentDeliveryDiagnostic(err))
		return true, 1
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	return true, printCollaborationSyncResponse(collaborationSyncResponse{
		SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion, Action: collabsync.SurfacePreview,
		NativeSourceCapture: &capture, SavedLocalMarkdownCommentDeliveryPlan: &plan,
	}, jsonOutput)
}

func nativeSavedCommentDeliveryDiagnostic(err error) string {
	message := err.Error()
	switch message {
	case "native saved Local Markdown Comment delivery preview privacy mode is unsupported",
		"Incognito refuses native saved Local Markdown Comment delivery preview",
		"native saved Local Markdown Comment delivery preview request schema is unsupported",
		"native saved Local Markdown Comment delivery preview requires exact binding identity and stored contract digest",
		"native saved Local Markdown Comment delivery preview requires a Comment selector":
		return message
	}
	if safe := nativeSourceCaptureDiagnostic(err); safe != "native source inspection failed validation; no capture returned" {
		return strings.ReplaceAll(safe, "native source input", "native Comment delivery input")
	}
	if safe := savedLocalMarkdownCommentDeliveryDiagnostic(err); safe != "saved Comment delivery failed validation or execution; inspect durable operation state before retrying" {
		return safe
	}
	return "native Comment delivery preview failed validation; no capture or plan returned"
}

func printNativeSavedCommentDeliveryText(response collaborationSyncResponse) bool {
	if response.NativeSourceCapture == nil || response.SavedLocalMarkdownCommentDeliveryPlan == nil {
		return false
	}
	fmt.Printf("Stored native Comment delivery preview\n  source proof: %s\n  native state proof: %s\n  limit: Point-in-time source capture, not an atomic cross-store snapshot or authenticated proof.\n  limit: Apply delivers the approved snapshot and does not recheck native currentness. Preview again to send later edits.\n  limit: JSON contains selected Comment content; keep review artifacts private.\n",
		response.NativeSourceCapture.SourceDigest, response.NativeSourceCapture.StateDigest)
	printSavedLocalMarkdownCommentDeliveryText(response)
	return true
}
