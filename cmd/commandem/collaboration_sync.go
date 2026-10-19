package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/spf13/cobra"
)

type collaborationSyncResponse struct {
	SchemaVersion                         int                                               `json:"schema_version"`
	Action                                collabsync.SurfaceAction                          `json:"action"`
	CollaborationSync                     *collabsync.CollaborationSurfaceSnapshot          `json:"collaboration_sync"`
	SavedLocalMarkdownCommentPlan         *collabsync.SavedLocalMarkdownCommentPlan         `json:"saved_local_markdown_comment_plan,omitempty"`
	SavedLocalMarkdownCommentDeliveryPlan *collabsync.SavedLocalMarkdownCommentDeliveryPlan `json:"saved_local_markdown_comment_delivery_plan,omitempty"`
	LocalMarkdownPlan                     *collabsync.LocalMarkdownWritePlan                `json:"local_markdown_plan,omitempty"`
	LocalMarkdownWrite                    *collabsync.LocalMarkdownWriteResult              `json:"local_markdown_write,omitempty"`
	LocalMarkdownSetupPlan                *collabsync.LocalMarkdownBindingSetupPlan         `json:"local_markdown_setup_plan,omitempty"`
	LocalMarkdownSetup                    *collabsync.LocalMarkdownBindingSetupResult       `json:"local_markdown_setup,omitempty"`
	BindingRemovalPlan                    *collabsync.CapabilityBindingRemovalPlan          `json:"binding_removal_plan,omitempty"`
	BindingRemoval                        *collabsync.CapabilityBindingRemovalResult        `json:"binding_removal,omitempty"`
	ForgeCommentPlan                      *collabsync.ForgeCommentWritePlan                 `json:"forge_comment_plan,omitempty"`
	ForgeCommentWrite                     *collabsync.ForgeCommentWriteResult               `json:"forge_comment_write,omitempty"`
	MissionCommentComposition             *githubadapter.CommentComposition                 `json:"mission_comment_composition,omitempty"`
	ObsidianVault                         *collabsync.ObsidianVaultInspection               `json:"obsidian_vault,omitempty"`
	GitWorkspace                          *collabsync.GitWorkspaceInspection                `json:"git_workspace,omitempty"`
	GitDeliveryPlan                       *collabsync.GitDeliveryPlan                       `json:"git_delivery_plan,omitempty"`
	GitDelivery                           *collabsync.GitDeliveryResult                     `json:"git_delivery,omitempty"`
	GitPull                               *collaborationGitPullResult                       `json:"git_pull,omitempty"`
	WebDAVDeliveryPlan                    *collabsync.WebDAVDeliveryPlan                    `json:"webdav_delivery_plan,omitempty"`
	WebDAVDelivery                        *collabsync.WebDAVDeliveryResult                  `json:"webdav_delivery,omitempty"`
	WebDAVPull                            *collaborationWebDAVPullResult                    `json:"webdav_pull,omitempty"`
	NativeSourceCapture                   *collabsync.NativeSourceCapture                   `json:"native_source_capture,omitempty"`
	NativeNoteInventory                   *collabsync.NativeNoteInventory                   `json:"native_note_inventory,omitempty"`
	NativeCatalog                         *collabsync.NativeCatalogInspection               `json:"native_catalog,omitempty"`
	NativeCommentInventory                *collabsync.NativeCommentInventory                `json:"native_comment_inventory,omitempty"`
	NoteResolutionPlan                    *collabsync.NoteResolutionPlan                    `json:"note_resolution_plan,omitempty"`
	NoteResolution                        *collabsync.NoteConflictResolution                `json:"note_resolution,omitempty"`
	DeliveryRetryPlan                     *collabsync.DeliveryRetryPlan                     `json:"delivery_retry_plan,omitempty"`
	DeliveryRetry                         *collabsync.DeliveryRetryResult                   `json:"delivery_retry,omitempty"`
}

func cmdCollaborationSync(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem sync collaboration [--json | --preview-git-delivery FILE | --apply-git-delivery FILE --approve-digest DIGEST | --pull-git-binding ID | --preview-webdav-delivery FILE | --apply-webdav-delivery FILE --approve-digest DIGEST | --pull-webdav-binding ID | --retry-webdav-delivery OP_ID | --preview-native-local-markdown-comment-delivery FILE | --inspect-native-source FILE | --inspect-native-note-inventory FILE | --inspect-native-catalog FILE | --inspect-native-comment-inventory FILE | --inspect-git-workspace FILE | --preview-saved-local-markdown-comment FILE | --preview-saved-local-markdown-comment-delivery FILE | --apply-saved-local-markdown-comment-delivery FILE --approve-digest DIGEST | --preview-local-markdown-setup FILE | --apply-local-markdown-setup FILE --approve-digest DIGEST | --inspect-obsidian-vault PATH | --preview-local-markdown FILE | --apply-local-markdown FILE --approve-digest DIGEST | --preview-forge-comment FILE | --apply-forge-comment FILE --approve-digest DIGEST | --preview-mission-comment FILE | --preview-note-resolution FILE | --apply-note-resolution FILE --approve-digest DIGEST | --preview-delivery-retry FILE | --apply-delivery-retry FILE --approve-digest DIGEST]")
		return 2
	}
	if handled, code := dispatchCollaborationRecoveryInbox(cmd); handled {
		return code
	}
	if handled, code := dispatchCollaborationGitWorkspaceInspection(cmd); handled {
		return code
	}
	if handled, code := dispatchSavedLocalMarkdownCommentPreview(cmd); handled {
		return code
	}
	if handled, code := dispatchSavedLocalMarkdownCommentDelivery(cmd); handled {
		return code
	}
	if handled, code := dispatchCollaborationBindingRemoval(cmd); handled {
		return code
	}
	if handled, code := dispatchNativeSourceCapture(cmd); handled {
		return code
	}
	if handled, code := dispatchNativeSavedLocalMarkdownCommentDelivery(cmd); handled {
		return code
	}
	if handled, code := dispatchNativeNoteInventory(cmd); handled {
		return code
	}
	if handled, code := dispatchNativeCatalog(cmd); handled {
		return code
	}
	if handled, code := dispatchNativeCommentInventory(cmd); handled {
		return code
	}
	if handled, code := dispatchMissionCommentPreview(cmd); handled {
		return code
	}
	// Preserve existing standalone refusal causes when conflicting changed
	// flags select an older boundary, including explicitly empty flags.
	if handled, code := dispatchCollaborationGitDelivery(cmd); handled {
		return code
	}
	if handled, code := dispatchCollaborationWebDAVDelivery(cmd); handled {
		return code
	}
	for _, name := range []string{"preview", "preview-mission", "preview-campaign", "prepare-apply", "prepare-pull", "save-binding", "save-review", "enqueue-review", "prepare-github-campaign", "api-key-file"} {
		if value, _ := cmd.Flags().GetString(name); value != "" {
			fmt.Fprintf(os.Stderr, "commandem: --%s is not a collaboration sync operation in schema v%d\n", name, collabsync.CollaborationSurfaceSchemaVersion)
			return 2
		}
	}
	previewPath, _ := cmd.Flags().GetString("preview-local-markdown")
	previewSetupPath, _ := cmd.Flags().GetString("preview-local-markdown-setup")
	applySetupPath, _ := cmd.Flags().GetString("apply-local-markdown-setup")
	for _, name := range []string{"preview-local-markdown-setup", "apply-local-markdown-setup"} {
		if value, _ := cmd.Flags().GetString(name); cmd.Flags().Changed(name) && strings.TrimSpace(value) == "" {
			fmt.Fprintf(os.Stderr, "commandem: --%s requires a request file or - for stdin\n", name)
			return 2
		}
	}
	if (previewSetupPath != "" || applySetupPath != "") && !validateLocalMarkdownSetupFlags(cmd, applySetupPath) {
		return 2
	}
	vaultPath, _ := cmd.Flags().GetString("inspect-obsidian-vault")
	previewNotePath, _ := cmd.Flags().GetString("preview-note-resolution")
	applyNotePath, _ := cmd.Flags().GetString("apply-note-resolution")
	previewRetryPath, _ := cmd.Flags().GetString("preview-delivery-retry")
	applyRetryPath, _ := cmd.Flags().GetString("apply-delivery-retry")
	applyPath, _ := cmd.Flags().GetString("apply-local-markdown")
	previewForgePath, _ := cmd.Flags().GetString("preview-forge-comment")
	applyForgePath, _ := cmd.Flags().GetString("apply-forge-comment")
	approvedDigest, _ := cmd.Flags().GetString("approve-digest")
	operations := 0
	for _, path := range []string{previewPath, applyPath, previewForgePath, applyForgePath, vaultPath, previewNotePath, applyNotePath, previewRetryPath, applyRetryPath, previewSetupPath, applySetupPath} {
		if strings.TrimSpace(path) != "" {
			operations++
		}
	}
	if operations > 1 {
		fmt.Fprintln(os.Stderr, "commandem: choose only one collaboration sync operation")
		return 2
	}
	if strings.TrimSpace(approvedDigest) != "" && strings.TrimSpace(applyPath) == "" && strings.TrimSpace(applyForgePath) == "" && strings.TrimSpace(applyNotePath) == "" && strings.TrimSpace(applyRetryPath) == "" && strings.TrimSpace(applySetupPath) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --approve-digest requires a reviewed collaboration apply operation")
		return 2
	}
	anyApply := strings.TrimSpace(applyPath) != "" || strings.TrimSpace(applyForgePath) != "" || strings.TrimSpace(applyNotePath) != "" || strings.TrimSpace(applyRetryPath) != "" || strings.TrimSpace(applySetupPath) != ""
	anyPreview := strings.TrimSpace(previewPath) != "" || strings.TrimSpace(previewForgePath) != "" || strings.TrimSpace(vaultPath) != "" || strings.TrimSpace(previewNotePath) != "" || strings.TrimSpace(previewRetryPath) != "" || strings.TrimSpace(previewSetupPath) != ""
	if dryRun, _ := cmd.Flags().GetBool("dry-run"); dryRun && anyApply {
		fmt.Fprintln(os.Stderr, "commandem: use --preview-local-markdown-setup, --preview-local-markdown, --preview-forge-comment, --preview-note-resolution or --preview-delivery-retry for a no-write preview")
		return 2
	} else if dryRun && !anyPreview {
		fmt.Fprintln(os.Stderr, "commandem: --dry-run is not needed for the read-only collaboration contract")
		return 2
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	if previewSetupPath != "" || applySetupPath != "" {
		if applySetupPath != "" && strings.TrimSpace(approvedDigest) == "" {
			fmt.Fprintln(os.Stderr, "commandem: --apply-local-markdown-setup requires --approve-digest from the reviewed preview")
			return 2
		}
		return cmdLocalMarkdownBindingSetup(previewSetupPath, applySetupPath, approvedDigest, jsonOutput)
	}
	response := collaborationSyncResponse{SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion}
	if previewRetryPath != "" || applyRetryPath != "" {
		store := collabsync.DefaultOperationsStore()
		if previewRetryPath != "" {
			var request collabsync.DeliveryRetryRequest
			if err := decodePlanningSyncInput(previewRetryPath, &request); err != nil {
				fmt.Fprintln(os.Stderr, "commandem: preview delivery retry:", err)
				return 1
			}
			plan, err := collabsync.PrepareDeliveryRetry(store, request)
			if err != nil {
				fmt.Fprintln(os.Stderr, "commandem: preview delivery retry:", err)
				return 1
			}
			response.Action, response.DeliveryRetryPlan = collabsync.SurfacePreview, &plan
		} else {
			if approvedDigest == "" {
				fmt.Fprintln(os.Stderr, "commandem: --apply-delivery-retry requires --approve-digest from the reviewed preview")
				return 2
			}
			var plan collabsync.DeliveryRetryPlan
			if err := decodePlanningSyncInput(applyRetryPath, &plan); err != nil {
				fmt.Fprintln(os.Stderr, "commandem: apply delivery retry:", err)
				return 1
			}
			result, err := collabsync.ApplyDeliveryRetry(cmd.Context(), store, plan, approvedDigest)
			if err != nil {
				fmt.Fprintln(os.Stderr, "commandem: apply delivery retry:", err)
				return 1
			}
			response.Action, response.DeliveryRetry = collabsync.SurfaceApply, &result
		}
		return printCollaborationSyncResponse(response, jsonOutput)
	}
	if previewNotePath != "" || applyNotePath != "" {
		engine := collabsync.NewAuthorityEngine(collabsync.DefaultNativeStore(), collabsync.DefaultOperationsStore())
		if previewNotePath != "" {
			var request collabsync.NoteResolutionRequest
			if err := decodePlanningSyncInput(previewNotePath, &request); err != nil {
				fmt.Fprintln(os.Stderr, "commandem: preview Note resolution:", err)
				return 1
			}
			plan, err := engine.PrepareNoteResolution(request)
			if err != nil {
				fmt.Fprintln(os.Stderr, "commandem: preview Note resolution:", err)
				return 1
			}
			response.Action, response.NoteResolutionPlan = collabsync.SurfacePreview, &plan
		} else {
			if approvedDigest == "" {
				fmt.Fprintln(os.Stderr, "commandem: --apply-note-resolution requires --approve-digest from the reviewed preview")
				return 2
			}
			var plan collabsync.NoteResolutionPlan
			if err := decodePlanningSyncInput(applyNotePath, &plan); err != nil {
				fmt.Fprintln(os.Stderr, "commandem: apply Note resolution:", err)
				return 1
			}
			result, err := engine.ApplyNoteResolution(plan, approvedDigest)
			if err != nil {
				fmt.Fprintln(os.Stderr, "commandem: apply Note resolution:", err)
				return 1
			}
			response.Action, response.NoteResolution = collabsync.SurfaceApply, &result
		}
		return printCollaborationSyncResponse(response, jsonOutput)
	}
	if strings.TrimSpace(vaultPath) != "" {
		inspection, err := collabsync.InspectObsidianVault(vaultPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: inspect Obsidian vault:", err)
			return 1
		}
		response.Action, response.ObsidianVault = collabsync.SurfacePreview, &inspection
		return printCollaborationSyncResponse(response, jsonOutput)
	}
	if strings.TrimSpace(previewPath) != "" {
		var request collabsync.LocalMarkdownWriteRequest
		if err := decodePlanningSyncInput(previewPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: preview Local Markdown write:", err)
			return 1
		}
		plan, err := collabsync.PrepareLocalMarkdownWrite(request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: preview Local Markdown write:", err)
			return 1
		}
		response.Action, response.LocalMarkdownPlan = collabsync.SurfacePreview, &plan
		return printCollaborationSyncResponse(response, jsonOutput)
	}
	if strings.TrimSpace(applyPath) != "" {
		if strings.TrimSpace(approvedDigest) == "" {
			fmt.Fprintln(os.Stderr, "commandem: --apply-local-markdown requires --approve-digest from the reviewed preview")
			return 2
		}
		var plan collabsync.LocalMarkdownWritePlan
		if err := decodePlanningSyncInput(applyPath, &plan); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: apply Local Markdown write:", err)
			return 1
		}
		result, err := collabsync.ApplyLocalMarkdownWrite(cmd.Context(), collabsync.DefaultOperationsStore(), plan, approvedDigest)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: apply Local Markdown write:", err)
			return 1
		}
		response.Action, response.LocalMarkdownWrite = collabsync.SurfaceApply, &result
		return printCollaborationSyncResponse(response, jsonOutput)
	}
	if strings.TrimSpace(previewForgePath) != "" {
		var request collabsync.ForgeCommentWriteRequest
		if err := decodePlanningSyncInput(previewForgePath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: preview forge comment write:", err)
			return 1
		}
		plan, err := collabsync.PrepareForgeCommentWrite(request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: preview forge comment write:", err)
			return 1
		}
		response.Action, response.ForgeCommentPlan = collabsync.SurfacePreview, &plan
		return printCollaborationSyncResponse(response, jsonOutput)
	}
	if strings.TrimSpace(applyForgePath) != "" {
		if strings.TrimSpace(approvedDigest) == "" {
			fmt.Fprintln(os.Stderr, "commandem: --apply-forge-comment requires --approve-digest from the reviewed preview")
			return 2
		}
		var plan collabsync.ForgeCommentWritePlan
		if err := decodePlanningSyncInput(applyForgePath, &plan); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: apply forge comment write:", err)
			return 1
		}
		result, err := collabsync.ApplyForgeCommentWrite(cmd.Context(), collabsync.DefaultOperationsStore(), plan, approvedDigest)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: apply forge comment write:", err)
			return 1
		}
		response.Action, response.ForgeCommentWrite = collabsync.SurfaceApply, &result
		return printCollaborationSyncResponse(response, jsonOutput)
	}
	snapshot, err := collabsync.LoadCollaborationSurfaceWithWatchHealth(
		collabsync.DefaultOperationsStore(), collabsync.DefaultLocalMarkdownWatchHealthStore(), time.Now().UTC())
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect collaboration sync runtime:", err)
		return 1
	}
	if err := collabsync.ValidateCollaborationSurface(snapshot); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: collaboration sync contract:", err)
		return 1
	}
	response = collaborationSyncResponse{SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion, Action: collabsync.SurfaceContract, CollaborationSync: &snapshot}
	return printCollaborationSyncResponse(response, jsonOutput)
}

func printCollaborationSyncResponse(response collaborationSyncResponse, jsonOutput bool) int {
	if jsonOutput {
		if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: encode collaboration sync response:", err)
			return 1
		}
		return 0
	}
	if printGitDeliveryText(response) || printWebDAVDeliveryText(response) || printNativeNoteInventoryText(response) || printNativeCatalogText(response) || printNativeCommentInventoryText(response) || printNativeSavedCommentDeliveryText(response) || printNativeSourceCaptureText(response) || printGitWorkspaceInspectionText(response) || printSavedLocalMarkdownCommentPreviewText(response) || printSavedLocalMarkdownCommentDeliveryText(response) || printBindingRemovalText(response) || printLocalMarkdownSetupText(response) {
		return 0
	}
	if response.ObsidianVault != nil {
		vault := response.ObsidianVault
		fmt.Printf("Obsidian file compatibility via %s\n  managed folder: %s\n  scope: %s\n", vault.Transport, vault.ManagedDirectory, vault.Scope)
		for _, limit := range vault.Limitations {
			fmt.Printf("  limit: %s\n", limit)
		}
		return 0
	}
	if response.DeliveryRetryPlan != nil {
		p := response.DeliveryRetryPlan
		fmt.Printf("Delivery retry preview\n  operation: %s\n  destination: %s\n  account / Profile: %s / %s\n  original revision: %s\n  attempts: %d\n  not before: %s\n  approval: %s\n  effect: %s\n", p.Request.OperationID, p.Destination, p.Account, p.Profile, p.SourceRevision, p.Attempts, p.NotBefore.Format(time.RFC3339), p.Digest, p.Effect)
		return 0
	}
	if response.DeliveryRetry != nil {
		r := response.DeliveryRetry
		fmt.Printf("Original delivery confirmed\n  operation: %s\n  state: %s\n  remote id: %s\n  retry approval: %s\n", r.Delivery.OperationID, r.Delivery.State, r.Delivery.RemoteID, r.RetryDigest)
		return 0
	}
	if response.NoteResolutionPlan != nil {
		p := response.NoteResolutionPlan
		fmt.Printf("Note resolution preview\n  choice: %s\n  conflict: %s\n  local: %s\n  remote: %s\n  review: %s\n  effect: %s\n", p.Request.Choice, p.Request.ConflictID, p.LocalRevision, p.RemoteRevision, p.Digest, p.Effect)
		return 0
	}
	if response.NoteResolution != nil {
		r := response.NoteResolution
		fmt.Printf("Note conflict resolved locally\n  choice: %s\n  result revision: %s\n  external delivery: not requested\n", r.Choice, r.ResultRevision)
		return 0
	}
	if response.LocalMarkdownPlan != nil {
		plan := response.LocalMarkdownPlan
		fmt.Printf("Local Markdown write preview\n  binding: %s\n  destination: %s\n  operation: %s %s/%s\n  review: %s\n  allowed: %t\n", plan.Preview.BindingID, plan.Preview.RemoteContainer, plan.Preview.Operation, plan.Preview.SourceKind, plan.Preview.SourceID, plan.Review.Digest, plan.Review.Allowed)
		for _, denial := range plan.Review.Denials {
			fmt.Printf("  blocked: %s\n", denial)
		}
		return 0
	}
	if response.LocalMarkdownWrite != nil {
		result := response.LocalMarkdownWrite
		fmt.Printf("Local Markdown write %s\n  operation: %s\n  binding: %s\n  state: %s\n", result.State, result.OperationID, result.BindingID, result.State)
		return 0
	}
	if response.ForgeCommentPlan != nil {
		plan := response.ForgeCommentPlan
		fmt.Printf("Forge comment write preview\n  binding: %s\n  destination: %s\n  operation: %s %s/%s\n  review: %s\n  allowed: %t\n", plan.Preview.BindingID, plan.Preview.RemoteContainer, plan.Preview.Operation, plan.Preview.SourceKind, plan.Preview.SourceID, plan.Review.Digest, plan.Review.Allowed)
		for _, denial := range plan.Review.Denials {
			fmt.Printf("  blocked: %s\n", denial)
		}
		return 0
	}
	if response.ForgeCommentWrite != nil {
		result := response.ForgeCommentWrite
		fmt.Printf("Forge comment write %s\n  operation: %s\n  binding: %s\n  state: %s\n", result.State, result.OperationID, result.BindingID, result.State)
		return 0
	}
	snapshot := response.CollaborationSync
	if snapshot == nil {
		fmt.Fprintln(os.Stderr, "commandem: collaboration sync response has no payload")
		return 1
	}
	writeCollaborationSyncContract(os.Stdout, *snapshot)
	return 0
}

func writeCollaborationSyncContract(w io.Writer, snapshot collabsync.CollaborationSurfaceSnapshot) {
	fmt.Fprintln(w, "Collaboration Sync contract")
	for _, adapter := range snapshot.Adapters {
		qualifier := string(adapter.Status)
		if adapter.TestOnly {
			qualifier += ", test only"
		}
		fmt.Fprintf(w, "  %-18s %s (%s; network=%t)\n", adapter.ID, adapter.Label, qualifier, adapter.Network)
		if adapter.TestOnly || adapter.Status == collabsync.AdapterTestOnly || len(adapter.FileModes) == 0 {
			continue
		}
		fmt.Fprintln(w, "    File modes (static file compatibility; configured modes and live providers are not verified):")
		for _, mode := range adapter.FileModes {
			fmt.Fprintf(w, "      %q: %q (transport=%q)\n", mode.ID, mode.Label, mode.Transport)
			fmt.Fprintf(w, "        Scope: %q\n", mode.Scope)
			fmt.Fprintf(w, "        Evidence: %q\n", mode.Conformance)
			for _, limit := range mode.Limitations {
				fmt.Fprintf(w, "        Limit: %q\n", limit)
			}
		}
	}
	if len(snapshot.Health) > 0 {
		fmt.Fprintln(w, "  Health scope: local runtime records; provider health: unknown (not checked)")
	}
	fmt.Fprintf(w, "  %d binding(s), %d operation(s), %d pending inbound event(s), %d conflict(s), %d receipt(s)\n", len(snapshot.Bindings), len(snapshot.Operations), len(snapshot.Inbox), len(snapshot.Conflicts), len(snapshot.Receipts))
}
