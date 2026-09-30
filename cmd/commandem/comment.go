package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/activity"
)

// cmdComment attaches a LOCAL note to an activity-feed event (by its stable id
// from `commandem activity --json`) -- the "comment on a feed item". Local only;
// this is NOT a GitHub PR comment (see `pr --comment` / `review --post
// comment` for those). Backs the menubar home feed's comment composer.
//
//	commandem comment <event-id> <text...>   add a comment
//	commandem comment --list [-n N]          recent comments across the feed
func cmdComment(cmd *cobra.Command, args []string) int {
	if len(args) > 0 && args[0] == "thread" {
		return cmdLocalComments(cmd, args[1:])
	}
	if len(args) > 0 && args[0] == "destination" {
		return cmdCommentDestination(cmd, args[1:])
	}
	if len(args) > 0 && args[0] == "migrate-legacy" {
		return cmdCommentMigrateLegacy(cmd, args[1:])
	}
	jsonOut, _ := cmd.Flags().GetBool("json")

	if list, _ := cmd.Flags().GetBool("list"); list {
		limit, _ := cmd.Flags().GetInt("limit")
		comments, err := activity.RecentComments(limit)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"comments": comments, "count": len(comments)})
		}
		if len(comments) == 0 {
			fmt.Println("No comments yet.")
			return 0
		}
		for _, c := range comments {
			fmt.Printf("%-4s  %-14s  %s\n", relTime(c.TS), clip(c.Project, 14), c.Text)
		}
		return 0
	}

	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem comment <event-id> <text...>  (event ids come from `commandem activity --json`)")
		return 2
	}
	eventID := args[0]
	text := strings.TrimSpace(strings.Join(args[1:], " "))
	// The stable id is kind:project:discriminator, so the project is derivable.
	project := ""
	if parts := strings.SplitN(eventID, ":", 3); len(parts) >= 2 {
		project = parts[1]
	}
	c, err := activity.AddComment(eventID, project, text)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"comment": c})
	}
	fmt.Printf("commandem: commented on %s.\n", eventID)
	return 0
}
