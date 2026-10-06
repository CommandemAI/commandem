package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// This standalone operation owns its flag boundary, including explicitly
// supplied empty/false flags. It cannot fall through to content/provider sync.
func dispatchCollaborationBindingRemoval(cmd *cobra.Command) (bool, int) {
	previewSet := cmd.Flags().Changed("preview-binding-removal")
	applySet := cmd.Flags().Changed("apply-binding-removal")
	if !previewSet && !applySet {
		return false, 0
	}
	preview, _ := cmd.Flags().GetString("preview-binding-removal")
	apply, _ := cmd.Flags().GetString("apply-binding-removal")
	approved, _ := cmd.Flags().GetString("approve-digest")
	invalid := ""
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		switch flag.Name {
		case "preview-binding-removal", "apply-binding-removal", "json", "dry-run":
			return
		case "approve-digest":
			if applySet && !previewSet {
				return
			}
		}
		if invalid == "" {
			invalid = flag.Name
		}
	})
	if invalid != "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by standalone destination configuration removal\n", invalid)
		return true, 2
	}
	if previewSet == applySet || (previewSet && strings.TrimSpace(preview) == "") || (applySet && strings.TrimSpace(apply) == "") {
		fmt.Fprintln(os.Stderr, "commandem: choose exactly one binding removal operation with a request file or - for stdin")
		return true, 2
	}
	if applySet && strings.TrimSpace(approved) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --apply-binding-removal requires --approve-digest from the reviewed preview")
		return true, 2
	}
	if dryRun, _ := cmd.Flags().GetBool("dry-run"); dryRun && applySet {
		fmt.Fprintln(os.Stderr, "commandem: use --preview-binding-removal for a no-write removal review")
		return true, 2
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	response := collaborationSyncResponse{SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion}
	if previewSet {
		var request collabsync.CapabilityBindingRemovalRequest
		if err := decodeLocalMarkdownSetupInput(preview, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: preview binding removal:", bindingRemovalDiagnostic(err.Error()))
			return true, 1
		}
		plan, err := collabsync.PrepareCapabilityBindingRemoval(collabsync.DefaultOperationsStore(), request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: preview binding removal:", bindingRemovalDiagnostic(err.Error()))
			return true, 1
		}
		response.Action, response.BindingRemovalPlan = collabsync.SurfacePreview, &plan
	} else {
		var plan collabsync.CapabilityBindingRemovalPlan
		if err := decodeLocalMarkdownSetupInput(apply, &plan); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: apply binding removal:", bindingRemovalDiagnostic(err.Error()))
			return true, 1
		}
		result, err := collabsync.ApplyCapabilityBindingRemoval(collabsync.DefaultOperationsStore(), plan, approved)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: apply binding removal:", bindingRemovalDiagnostic(err.Error()))
			return true, 1
		}
		response.Action, response.BindingRemoval = collabsync.SurfaceApply, &result
	}
	return true, printCollaborationSyncResponse(response, jsonOutput)
}

func bindingRemovalDiagnostic(message string) string {
	// The package exposes fixed content-free removal errors. Shared strict
	// input decoding has fixed diagnostics too; imported JSON is never echoed.
	return strings.ReplaceAll(message, "setup input", "removal input")
}

func printBindingRemovalText(response collaborationSyncResponse) bool {
	if plan := response.BindingRemovalPlan; plan != nil {
		fmt.Printf("Destination configuration removal preview\n  binding: %s\n  allowed: %t\n  approval: %s\n", plan.Request.BindingID, plan.Allowed, plan.Digest)
		if binding := plan.Binding; binding != nil {
			fmt.Printf("  destination: %s\n  account / Profile: %s / %s\n", binding.RemoteContainer, binding.Account, binding.Profile)
		}
		for _, disclosure := range plan.Disclosures {
			fmt.Printf("  disclosure: %s\n", disclosure)
		}
		for _, denial := range plan.Denials {
			fmt.Printf("  blocked: %s\n", denial)
		}
		return true
	}
	if result := response.BindingRemoval; result != nil {
		fmt.Printf("Unused destination configuration removed\n  binding: %s\n  approval: %s\n  effect: Configuration and empty checkpoint only; content, files, provider objects and other records unchanged\n", result.BindingID, result.ReviewDigest)
		return true
	}
	return false
}
