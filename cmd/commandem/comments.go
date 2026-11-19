package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/registry"
)

var localCommentAuthor = collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "local-owner"}

func cmdLocalComments(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem comments <project> [--campaign-id c-xxxxxxxx|--mission-id m-xxxxxxxx] [--add TEXT|--edit ID --body TEXT|--delete ID]")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	countsOnly, _ := cmd.Flags().GetBool("counts")
	campaignID, missionID := flagString(cmd, "campaign-id"), flagString(cmd, "mission-id")
	if countsOnly {
		for _, name := range []string{"campaign-id", "mission-id", "add", "edit", "delete", "body", "reply-to"} {
			if strings.TrimSpace(flagString(cmd, name)) != "" {
				fmt.Fprintln(os.Stderr, "commandem: comments: --counts cannot be combined with a target or mutation")
				return 2
			}
		}
		ensure, _ := cmd.Flags().GetBool("ensure")
		if ensure {
			fmt.Fprintln(os.Stderr, "commandem: comments: --counts cannot be combined with --ensure")
			return 2
		}
		counts, recovery, err := collabsync.DefaultNativeStore().ThreadCounts(cfg.Name)
		if err != nil {
			return reportLocalCommentError(err)
		}
		return emitJSON(map[string]any{"local_comment_counts": counts, "recovery": recovery})
	}
	if strings.TrimSpace(campaignID) != "" || strings.TrimSpace(missionID) != "" {
		manifest, err := registry.LoadManifest(cfg.WorkingDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: comments: cannot read target roadmap:", err)
			return 1
		}
		cfg.Campaigns, cfg.Missions = manifest.Campaigns, manifest.Missions
	}
	target, err := resolveLocalCommentTarget(*cfg, campaignID, missionID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: comments:", err)
		return 2
	}
	actions := 0
	for _, name := range []string{"add", "edit", "delete"} {
		if strings.TrimSpace(flagString(cmd, name)) != "" {
			actions++
		}
	}
	ensure, _ := cmd.Flags().GetBool("ensure")
	if ensure {
		actions++
	}
	if actions > 1 {
		fmt.Fprintln(os.Stderr, "commandem: comments: choose only one of --add, --edit, --delete, or --ensure")
		return 2
	}
	store := collabsync.DefaultNativeStore()
	switch {
	case ensure:
		if _, err := store.EnsureThread(target, collabsync.VisibilityProject); err != nil {
			return reportLocalCommentError(err)
		}
	case strings.TrimSpace(flagString(cmd, "add")) != "":
		if _, err := store.AddComment(target, collabsync.CommentMutation{Body: flagString(cmd, "add"), ParentID: flagString(cmd, "reply-to"), Author: localCommentAuthor, Visibility: collabsync.VisibilityProject}); err != nil {
			return reportLocalCommentError(err)
		}
	case strings.TrimSpace(flagString(cmd, "edit")) != "":
		if !cmd.Flags().Changed("body") {
			fmt.Fprintln(os.Stderr, "commandem: comments: --edit requires --body (an empty body is refused; use --delete)")
			return 2
		}
		if _, err := store.EditComment(target, flagString(cmd, "edit"), flagString(cmd, "body"), localCommentAuthor); err != nil {
			return reportLocalCommentError(err)
		}
	case strings.TrimSpace(flagString(cmd, "delete")) != "":
		if _, err := store.DeleteComment(target, flagString(cmd, "delete"), localCommentAuthor); err != nil {
			return reportLocalCommentError(err)
		}
	}
	view, err := store.ReadThread(target)
	if err != nil {
		return reportLocalCommentError(err)
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		payload := map[string]any{"local_comments": view, "comment_destinations": collabsync.DestinationPlans()}
		if destination, _, destinationErr := collabsync.DefaultDestinationDefaultsStore().Resolve(cfg.Name); destinationErr == nil {
			payload["comment_destination"] = destination
		}
		return emitJSON(payload)
	}
	if view.Recovery.QuarantinedPath != "" {
		fmt.Printf("Recovered an invalid local comment store; original preserved at %s.\n", view.Recovery.QuarantinedPath)
	}
	if !view.Exists || len(view.Comments) == 0 {
		fmt.Printf("No local comments for %s %s.\n", target.Kind, target.ObjectID)
		return 0
	}
	for _, comment := range view.Comments {
		if comment.Tombstone {
			fmt.Printf("%s  [deleted]\n", comment.ID)
			continue
		}
		fmt.Printf("%s  %s\n", comment.ID, comment.Body)
	}
	return 0
}

func cmdCommentDestination(cmd *cobra.Command, args []string) int {
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem comment destination [project] [--set local_only|local_and_tracker|tracker_only|--clear] [--json]")
		return 2
	}
	project := ""
	if len(args) == 1 {
		cfg, code := resolveConfig(args[0])
		if cfg == nil {
			return code
		}
		project = cfg.Name
	}
	setMode, clear := strings.TrimSpace(flagString(cmd, "destination-set")), false
	clear, _ = cmd.Flags().GetBool("destination-clear")
	if setMode != "" && clear {
		fmt.Fprintln(os.Stderr, "commandem: comment destination: choose --set or --clear, not both")
		return 2
	}
	store := collabsync.DefaultDestinationDefaultsStore()
	if setMode != "" {
		mode := collabsync.DestinationMode(setMode)
		if _, err := collabsync.PlanDestination(mode); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: comment destination:", err)
			return 2
		}
		var err error
		if project == "" {
			err = store.SetGlobal(mode)
		} else {
			err = store.SetProject(project, mode)
		}
		if err != nil {
			return reportLocalCommentError(err)
		}
	} else if clear {
		var err error
		if project == "" {
			err = store.ClearGlobal()
		} else {
			err = store.ClearProject(project)
		}
		if err != nil {
			return reportLocalCommentError(err)
		}
	}
	resolution, recovery, err := store.Resolve(project)
	if err != nil {
		return reportLocalCommentError(err)
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		return emitJSON(map[string]any{"comment_destination": resolution, "comment_destinations": collabsync.DestinationPlans(), "recovery": recovery})
	}
	scope := "built-in"
	if resolution.Source == collabsync.DestinationSourceGlobal {
		scope = "global default"
	} else if resolution.Source == collabsync.DestinationSourceProject {
		scope = "project default"
	}
	fmt.Printf("%s (%s)\n", resolution.Mode, scope)
	return 0
}

func resolveLocalCommentTarget(cfg registry.ProjectConfig, campaignID, missionID string) (collabsync.TargetRef, error) {
	campaignID = strings.TrimSpace(campaignID)
	missionID = strings.TrimSpace(missionID)
	if campaignID != "" && missionID != "" {
		return collabsync.TargetRef{}, fmt.Errorf("--campaign-id and --mission-id are mutually exclusive")
	}
	if campaignID != "" {
		for _, campaign := range cfg.Campaigns {
			if campaign.Id == campaignID {
				target := collabsync.TargetRef{Kind: collabsync.TargetCampaign, ProjectID: cfg.Name, ObjectID: campaign.Id, DisplayPath: cfg.Name + " / " + campaign.Title}
				return target, collabsync.ValidateStableTargetIdentity(target)
			}
		}
		return collabsync.TargetRef{}, fmt.Errorf("Campaign id %q does not belong to project %q", campaignID, cfg.Name)
	}
	if missionID != "" {
		for _, mission := range cfg.Missions {
			if mission.Id == missionID {
				target := collabsync.TargetRef{Kind: collabsync.TargetMission, ProjectID: cfg.Name, ObjectID: mission.Id, DisplayPath: cfg.Name + " / " + mission.Title}
				return target, collabsync.ValidateStableTargetIdentity(target)
			}
		}
		return collabsync.TargetRef{}, fmt.Errorf("Mission id %q does not belong to project %q", missionID, cfg.Name)
	}
	target := collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: cfg.Name, ObjectID: cfg.Name, DisplayPath: cfg.Name}
	return target, collabsync.ValidateStableTargetIdentity(target)
}

func reportLocalCommentError(err error) int {
	fmt.Fprintln(os.Stderr, "commandem: comments:", err)
	return 1
}

func flagString(cmd *cobra.Command, name string) string {
	value, _ := cmd.Flags().GetString(name)
	return value
}
