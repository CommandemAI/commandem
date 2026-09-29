package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
)

type collaborationSyncResponse struct {
	SchemaVersion     int                                      `json:"schema_version"`
	Action            collabsync.SurfaceAction                 `json:"action"`
	CollaborationSync *collabsync.CollaborationSurfaceSnapshot `json:"collaboration_sync"`
}

func cmdCollaborationSync(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem sync collaboration [--json]")
		return 2
	}
	for _, name := range []string{"preview", "prepare-apply", "prepare-pull", "save-binding", "save-review", "enqueue-review", "api-key-file"} {
		if value, _ := cmd.Flags().GetString(name); value != "" {
			fmt.Fprintf(os.Stderr, "commandem: --%s is not a collaboration sync operation in schema v%d\n", name, collabsync.CollaborationSurfaceSchemaVersion)
			return 2
		}
	}
	if dryRun, _ := cmd.Flags().GetBool("dry-run"); dryRun {
		fmt.Fprintln(os.Stderr, "commandem: --dry-run is not needed for the read-only collaboration contract")
		return 2
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	snapshot, err := collabsync.LoadCollaborationSurface(collabsync.DefaultOperationsStore(), time.Now().UTC())
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect collaboration sync runtime:", err)
		return 1
	}
	if err := collabsync.ValidateCollaborationSurface(snapshot); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: collaboration sync contract:", err)
		return 1
	}
	response := collaborationSyncResponse{SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion, Action: collabsync.SurfaceContract, CollaborationSync: &snapshot}
	if jsonOutput {
		if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: encode collaboration sync response:", err)
			return 1
		}
		return 0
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
