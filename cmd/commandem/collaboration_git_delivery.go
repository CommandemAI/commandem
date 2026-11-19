package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type collaborationGitPullResult struct {
	BindingID  string `json:"binding_id"`
	EventCount int    `json:"event_count"`
}

// Reject incompatible operations before parsing private input, opening saved
// state or invoking Git. Explicit empty/false flags also count as supplied.
func dispatchCollaborationGitDelivery(cmd *cobra.Command) (bool, int) {
	selected := ""
	for _, name := range []string{"preview-git-delivery", "apply-git-delivery", "pull-git-binding"} {
		if cmd.Flags().Changed(name) {
			if selected != "" {
				fmt.Fprintln(os.Stderr, "commandem: choose only one Git delivery operation")
				return true, 2
			}
			selected = name
		}
	}
	if selected == "" {
		return false, 0
	}
	invalid := ""
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if flag.Name == selected || flag.Name == "json" || (flag.Name == "approve-digest" && selected == "apply-git-delivery") || (flag.Name == "dry-run" && selected == "preview-git-delivery") {
			return
		}
		if invalid == "" {
			invalid = flag.Name
		}
	})
	if invalid != "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by this standalone Git delivery operation\n", invalid)
		return true, 2
	}
	value, _ := cmd.Flags().GetString(selected)
	if strings.TrimSpace(value) == "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s requires an explicit input\n", selected)
		return true, 2
	}
	approved, _ := cmd.Flags().GetString("approve-digest")
	if selected == "apply-git-delivery" && strings.TrimSpace(approved) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --apply-git-delivery requires --approve-digest from the reviewed plan")
		return true, 2
	}
	response := collaborationSyncResponse{SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion}
	switch selected {
	case "preview-git-delivery":
		var request collabsync.GitDeliveryRequest
		if err := decodeLocalMarkdownSetupInput(value, &request); err != nil {
			return true, gitDeliveryInputFailure(err)
		}
		plan, err := collabsync.PrepareGitDelivery(cmd.Context(), request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: Git delivery preview failed destination, source or privacy validation; no delivery attempted")
			return true, 1
		}
		response.Action, response.GitDeliveryPlan = collabsync.SurfacePreview, &plan
	case "apply-git-delivery":
		var plan collabsync.GitDeliveryPlan
		if err := decodeLocalMarkdownSetupInput(value, &plan); err != nil {
			return true, gitDeliveryInputFailure(err)
		}
		result, err := collabsync.ApplyGitDelivery(cmd.Context(), collabsync.DefaultOperationsStore(), plan, approved)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: Git delivery refused or could not complete; inspect the saved delivery state before retrying")
			return true, 1
		}
		response.Action, response.GitDelivery = collabsync.SurfaceApply, &result
	case "pull-git-binding":
		events, err := collabsync.PullGitDelivery(cmd.Context(), collabsync.DefaultOperationsStore(), value, 100)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: saved Git binding or remote observation failed validation; no native content import attempted")
			return true, 1
		}
		response.Action, response.GitPull = collabsync.SurfaceApply, &collaborationGitPullResult{BindingID: value, EventCount: len(events)}
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	return true, printCollaborationSyncResponse(response, jsonOutput)
}

func gitDeliveryInputFailure(err error) int {
	// The shared strict input parser emits only fixed causes. The fallback
	// inspector diagnostic suppresses every imported value/path/Git error.
	fmt.Fprintln(os.Stderr, "commandem: Git delivery input:", gitWorkspaceInspectionDiagnostic(err))
	return 1
}

func printGitDeliveryText(response collaborationSyncResponse) bool {
	if p := response.GitDeliveryPlan; p != nil {
		fmt.Printf("Git delivery preview\n  allowed: %t\n  remote / branch / path: %s / %s / %s\n  expected revision: %s\n  approval: %s\n", p.Review.Allowed, p.Request.Selection.Remote, p.Request.Selection.Branch, p.Request.Selection.Namespace, p.ExpectedRevision, p.Digest)
		for _, denial := range p.Review.Denials {
			fmt.Printf("  blocked: %s\n", denial)
		}
		for _, disclosure := range p.Disclosures {
			fmt.Printf("  scope: %s\n", disclosure)
		}
		return true
	}
	if r := response.GitDelivery; r != nil {
		fmt.Printf("Git delivery\n  operation: %s\n  state: %s\n  remote revision: %s\n", r.OperationID, r.State, r.RemoteRevision)
		return true
	}
	if r := response.GitPull; r != nil {
		fmt.Printf("Git observation\n  binding: %s\n  events recorded: %d\n  native content import: not attempted\n", r.BindingID, r.EventCount)
		return true
	}
	return false
}
