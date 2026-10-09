package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const recoveryRetryPreviewFlag = "preview-recovery-retries"

type collaborationRecoveryRetryPreviewResponse struct {
	SchemaVersion int                             `json:"schema_version"`
	Preview       collabsync.RecoveryRetryPreview `json:"recovery_retry_preview"`
}

func recoveryRetryPreviewRequested(args []string) bool {
	return readOnlySyncModeRequested(args, recoveryRetryPreviewFlag)
}

func executeRecoveryRetryPreview(args []string) int {
	root := newRootCmd()
	root.SilenceErrors, root.SilenceUsage = true, true
	syncCmd, _, err := root.Find([]string{"sync"})
	if err != nil {
		return 2
	}
	for _, command := range root.Commands() {
		if command != syncCmd {
			root.RemoveCommand(command)
		}
	}
	syncCmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if !cmd.Flags().Changed(recoveryRetryPreviewFlag) {
			fmt.Fprintln(os.Stderr, "commandem: retry preview mode flag is required")
			return &exitErr{code: 2}
		}
		return nil
	}
	root.SetArgs(args)
	err = root.Execute()
	if err == nil {
		return 0
	}
	if exit, ok := err.(*exitErr); ok {
		return exit.code
	}
	fmt.Fprintln(os.Stderr, "commandem: invalid retry preview invocation")
	return 2
}

func cmdRecoveryRetryPreview(cmd *cobra.Command, args []string) int {
	if len(args) != 1 || args[0] != "collaboration" {
		fmt.Fprintln(os.Stderr, "commandem: --preview-recovery-retries is only used with sync collaboration")
		return 2
	}
	invalid := false
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if flag.Name != recoveryRetryPreviewFlag && flag.Name != "dry-run" && flag.Name != "json" {
			invalid = true
		}
	})
	path, _ := cmd.Flags().GetString(recoveryRetryPreviewFlag)
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	jsonOutput, _ := cmd.Flags().GetBool("json")
	if invalid || strings.TrimSpace(path) == "" || !dryRun || !jsonOutput {
		fmt.Fprintln(os.Stderr, "commandem: retry preview requires a request, --dry-run and --json; other sync flags are refused")
		return 2
	}
	var request collabsync.RecoveryRetryPreviewRequest
	// The shared structural decoder enforces UTF-8, exact field spelling,
	// duplicate/depth limits, one JSON object and the 2 MiB input cap.
	if decodeLocalMarkdownSetupInput(path, &request) != nil {
		fmt.Fprintln(os.Stderr, "commandem: retry preview request is unreadable or invalid")
		return 2
	}
	store := collabsync.NewOperationsStore(support.InspectionPath("collaboration-operations.json"), nil)
	preview, err := collabsync.PreviewRecoveryRetries(store, request, time.Now().UTC())
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	response := collaborationRecoveryRetryPreviewResponse{SchemaVersion: 1, Preview: preview}
	if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: cannot encode retry preview")
		return 1
	}
	return 0
}
