package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/registry"
)

// cmdCommentMigrateLegacy is the CLI entry point for CollectLegacy/
// MigrateLegacy (Task 9: both previously had zero non-test callers). It reads
// every registered project's scratchpad Note plus its roadmap Campaign/Mission
// comments and legacy activity-feed comments, and migrates them into the
// native collabsync store used by `commandem comments <project>` (thread
// reads/writes) and the desktop/mobile comment sheets. Idempotent: a second
// run reports AlreadyMigrated rather than duplicating.
//
//	commandem comment migrate-legacy [--apply] [--json]
func cmdCommentMigrateLegacy(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem comment migrate-legacy [--apply] [--json]")
		return 2
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	apply, _ := cmd.Flags().GetBool("apply")

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: comment migrate-legacy: load registry:", err)
		return 1
	}
	var manifestErrors []string
	for i := range configs {
		manifest, mErr := registry.LoadManifest(configs[i].WorkingDir)
		if mErr != nil {
			// Best-effort: a project with no in-repo commandem.toml (or an
			// unreadable one) simply contributes no Campaign/Mission comments
			// to this migration; its scratchpad Note and activity comments
			// still migrate.
			manifestErrors = append(manifestErrors, fmt.Sprintf("%s: %v", configs[i].Name, mErr))
			continue
		}
		configs[i].Campaigns, configs[i].Missions = manifest.Campaigns, manifest.Missions
	}
	input, err := collabsync.CollectLegacy(configs, collabsync.DefaultLegacyPaths())
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: comment migrate-legacy: read legacy sources:", err)
		return 1
	}

	if !apply {
		report, err := collabsync.DefaultNativeStore().PreviewLegacy(input)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: comment migrate-legacy preview:", err)
			return 1
		}
		result := map[string]any{
			"dry_run":            true,
			"projects":           len(input.Projects),
			"activity_comments":  len(input.ActivityComments),
			"manifest_skip_note": manifestErrors,
			"migration":          report,
		}
		if jsonOut {
			return emitJSON(result)
		}
		fmt.Printf("Legacy migration preview: %d project(s), %d activity comment(s).\n", len(input.Projects), len(input.ActivityComments))
		fmt.Printf("  Current plan: %d note(s), %d revision(s), %d thread(s), %d comment(s) (%d already migrated).\n",
			report.NotesAdded, report.RevisionsAdded, report.ThreadsAdded, report.CommentsAdded, report.AlreadyMigrated)
		for _, note := range manifestErrors {
			fmt.Printf("  no roadmap manifest, migrating Notes/activity only: %s\n", note)
		}
		fmt.Println("Run with --apply to migrate into the native local-comment store (a mode-0600 backup is written first).")
		fmt.Println("Apply rechecks the sources and native history; changes since this preview can change the plan or block migration.")
		return 0
	}

	report, err := collabsync.DefaultNativeStore().MigrateLegacy(input)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: comment migrate-legacy:", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"dry_run": false, "migration": report})
	}
	fmt.Printf("Migrated: %d note(s), %d revision(s), %d thread(s), %d comment(s) (%d already migrated).\n",
		report.NotesAdded, report.RevisionsAdded, report.ThreadsAdded, report.CommentsAdded, report.AlreadyMigrated)
	if report.BackupPath != "" {
		fmt.Printf("Backup: %s\n", report.BackupPath)
	}
	return 0
}
