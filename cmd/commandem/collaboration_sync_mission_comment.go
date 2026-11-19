package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// missionCommentPreviewRequest is the real consumer of
// githubadapter.ComposeMissionCommentWrite: it lets a caller preview a
// roadmap Mission comment against its linked GitHub issue WITHOUT
// duplicating the owner/repo/issue/account/Profile derivation that
// --preview-forge-comment would otherwise ask every caller to re-derive by
// hand. The caller supplies the already-saved durable Planning binding
// (never looked up, probed or mutated here) and the Notes & Comments
// request; composition only reads them and hands the result to the
// existing, unmodified forge comment review path.
type missionCommentPreviewRequest struct {
	SchemaVersion int                                 `json:"schema_version"`
	Planning      collabsync.CapabilityBinding        `json:"planning"`
	Comment       githubadapter.MissionCommentRequest `json:"comment"`
}

// dispatchMissionCommentPreview handles --preview-mission-comment. It
// returns handled=false when the flag was not supplied, so the caller falls
// through to the remaining collaboration sync operations unchanged.
func dispatchMissionCommentPreview(cmd *cobra.Command) (handled bool, code int) {
	const flagName = "preview-mission-comment"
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
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by standalone Mission comment preview\n", invalid)
		return true, 2
	}
	path, _ := cmd.Flags().GetString(flagName)
	if strings.TrimSpace(path) == "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s requires a request file or - for stdin\n", flagName)
		return true, 2
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	var request missionCommentPreviewRequest
	if err := decodePlanningSyncInput(path, &request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: preview Mission comment write:", err)
		return true, 1
	}
	if request.SchemaVersion != collabsync.ForgeCommentWriteSchemaVersion {
		fmt.Fprintf(os.Stderr, "commandem: preview Mission comment write: unsupported schema version %d\n", request.SchemaVersion)
		return true, 1
	}
	composed, composition, err := githubadapter.ComposeMissionCommentWrite(request.Planning, request.Comment)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: preview Mission comment write:", err)
		return true, 1
	}
	plan, err := collabsync.PrepareForgeCommentWrite(composed)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: preview Mission comment write:", err)
		return true, 1
	}
	response := collaborationSyncResponse{
		SchemaVersion:             collabsync.CollaborationSurfaceSchemaVersion,
		Action:                    collabsync.SurfacePreview,
		ForgeCommentPlan:          &plan,
		MissionCommentComposition: &composition,
	}
	return true, printCollaborationSyncResponse(response, jsonOutput)
}
