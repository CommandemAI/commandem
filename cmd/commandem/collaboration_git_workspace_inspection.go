package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Pointer members distinguish required strings from absent or null input.
// Preserve their exact values for the existing inspector's selection rules.
type collaborationGitWorkspaceInspectionRequest struct {
	SchemaVersion int     `json:"schema_version"`
	Repository    *string `json:"repository"`
	Branch        *string `json:"branch"`
	Namespace     *string `json:"namespace"`
}

// This standalone boundary precedes legacy dispatch and persistent-state reads.
// Explicit incompatible empty or false flags are still incompatible operations.
func dispatchCollaborationGitWorkspaceInspection(cmd *cobra.Command) (bool, int) {
	const flagName = "inspect-git-workspace"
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
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by standalone Git workspace inspection\n", invalid)
		return true, 2
	}
	path, _ := cmd.Flags().GetString(flagName)
	if strings.TrimSpace(path) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-git-workspace requires a request file or - for stdin")
		return true, 2
	}
	var request collaborationGitWorkspaceInspectionRequest
	if err := decodeLocalMarkdownSetupInput(path, &request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect Git workspace:", gitWorkspaceInspectionDiagnostic(err))
		return true, 1
	}
	if request.SchemaVersion != 1 {
		fmt.Fprintln(os.Stderr, "commandem: inspect Git workspace: unsupported Git workspace inspection request schema")
		return true, 1
	}
	if request.Repository == nil || request.Branch == nil || request.Namespace == nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect Git workspace: Git workspace inspection requires repository, branch and namespace strings")
		return true, 1
	}
	inspection, err := collabsync.InspectGitWorkspace(cmd.Context(), collabsync.GitWorkspaceRequest{
		Repository: *request.Repository,
		Branch:     *request.Branch,
		Namespace:  *request.Namespace,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect Git workspace:", gitWorkspaceInspectionDiagnostic(err))
		return true, 1
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	response := collaborationSyncResponse{
		SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion,
		Action:        collabsync.SurfacePreview,
		GitWorkspace:  &inspection,
	}
	return true, printCollaborationSyncResponse(response, jsonOutput)
}

// Only fixed recognized causes cross this boundary. Imported field values,
// filesystem paths and raw Git diagnostics must never become routine output.
func gitWorkspaceInspectionDiagnostic(err error) string {
	message := err.Error()
	switch message {
	case "cannot open setup input", "cannot read setup input",
		"setup input must be valid UTF-8", "setup input must be one strict JSON object",
		"setup input does not match its required schema", "setup input exceeds its nesting limit",
		"setup input contains malformed Unicode escapes", "setup input contains duplicate object members":
		return strings.ReplaceAll(message, "setup input", "Git workspace input")
	case "Git workspace inspection requires a context",
		"Git workspace inspection canceled or timed out",
		"Git workspace inspection output exceeds limit",
		"Git workspace inspection command unavailable or output unreadable":
		return message
	}
	if message == fmt.Sprintf("setup input exceeds %d bytes", planningSyncInputLimit) {
		return fmt.Sprintf("Git workspace input exceeds %d bytes", planningSyncInputLimit)
	}
	return "Git workspace inspection failed validation; no synchronization attempted"
}

func printGitWorkspaceInspectionText(response collaborationSyncResponse) bool {
	inspection := response.GitWorkspace
	if inspection == nil {
		return false
	}
	fmt.Printf("Git workspace prerequisite inspection\n  state: %s\n  reason: %s\n  local prerequisite: %t\n  linked worktree: %t\n  namespace exists: %t\n  authentication: %s\n  synchronization: %s\n",
		inspection.State, inspection.Reason, inspection.LocalPrerequisite,
		inspection.LinkedWorktree, inspection.NamespaceExists,
		inspection.Authentication, inspection.Synchronization)
	for _, limit := range inspection.Limitations {
		fmt.Printf("  limit: %s\n", limit)
	}
	return true
}
