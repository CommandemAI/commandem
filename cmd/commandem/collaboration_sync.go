package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
)

type collaborationSyncResponse struct {
	SchemaVersion      int                                      `json:"schema_version"`
	Action             collabsync.SurfaceAction                 `json:"action"`
	CollaborationSync  *collabsync.CollaborationSurfaceSnapshot `json:"collaboration_sync"`
	LocalMarkdownPlan  *collabsync.LocalMarkdownWritePlan       `json:"local_markdown_plan,omitempty"`
	LocalMarkdownWrite *collabsync.LocalMarkdownWriteResult     `json:"local_markdown_write,omitempty"`
}

func cmdCollaborationSync(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem sync collaboration [--json | --preview-local-markdown FILE | --apply-local-markdown FILE --approve-digest DIGEST]")
		return 2
	}
	for _, name := range []string{"preview", "prepare-apply", "prepare-pull", "save-binding", "save-review", "enqueue-review", "api-key-file"} {
		if value, _ := cmd.Flags().GetString(name); value != "" {
			fmt.Fprintf(os.Stderr, "commandem: --%s is not a collaboration sync operation in schema v%d\n", name, collabsync.CollaborationSurfaceSchemaVersion)
			return 2
		}
	}
	previewPath, _ := cmd.Flags().GetString("preview-local-markdown")
	applyPath, _ := cmd.Flags().GetString("apply-local-markdown")
	approvedDigest, _ := cmd.Flags().GetString("approve-digest")
	if strings.TrimSpace(previewPath) != "" && strings.TrimSpace(applyPath) != "" {
		fmt.Fprintln(os.Stderr, "commandem: choose only one collaboration sync operation")
		return 2
	}
	if strings.TrimSpace(approvedDigest) != "" && strings.TrimSpace(applyPath) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --approve-digest requires --apply-local-markdown")
		return 2
	}
	if dryRun, _ := cmd.Flags().GetBool("dry-run"); dryRun && strings.TrimSpace(applyPath) != "" {
		fmt.Fprintln(os.Stderr, "commandem: use --preview-local-markdown for a no-write preview")
		return 2
	} else if dryRun && strings.TrimSpace(previewPath) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --dry-run is not needed for the read-only collaboration contract")
		return 2
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	response := collaborationSyncResponse{SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion}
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
	snapshot := response.CollaborationSync
	if snapshot == nil {
		fmt.Fprintln(os.Stderr, "commandem: collaboration sync response has no payload")
		return 1
	}
	fmt.Println("Collaboration Sync contract")
	for _, adapter := range snapshot.Adapters {
		qualifier := string(adapter.Status)
		if adapter.TestOnly {
			qualifier += ", test only"
		}
		fmt.Printf("  %-18s %s (%s; network=%t)\n", adapter.ID, adapter.Label, qualifier, adapter.Network)
	}
	fmt.Printf("  %d binding(s), %d operation(s), %d pending inbound event(s), %d conflict(s), %d receipt(s)\n", len(snapshot.Bindings), len(snapshot.Operations), len(snapshot.Inbox), len(snapshot.Conflicts), len(snapshot.Receipts))
	return 0
}
