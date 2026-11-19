package main

// `commandem review comment|comments|send|discard|turn-base`: the owner's
// line comments on a project's diff, queued and then sent to the project's
// chat as ONE message. The rules (anchoring, outdated, one message) live in
// internal/diffcomments; this file only parses arguments and prints.

import (
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/diffcomments"
	"github.com/spf13/cobra"
)

func isReviewCommentVerb(s string) bool {
	switch s {
	case "comment", "comments", "send", "discard", "turn-base":
		return true
	}
	return false
}

func reviewCommentErr(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
	return 1
}

func cmdReviewComments(cmd *cobra.Command, args []string) int {
	verb := args[0]
	asJSON, _ := cmd.Flags().GetBool("json")
	need := map[string]int{"comment": 3, "comments": 1, "send": 1, "discard": 1, "turn-base": 1}[verb]
	if len(args)-1 < need {
		fmt.Fprintf(os.Stderr, "commandem: review %s: usage: review comment <project> <file>:<line> \"text\" | comments <project> | send <project> | discard <project> [id] | turn-base <project> --since <time>\n", verb)
		return 2
	}
	if verb == "send" && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		fmt.Fprintln(os.Stderr, "commandem: review send dispatches a message and is refused inside an unattended agent run or a plugin.")
		return 2
	}
	p, code := resolveProject(args[1])
	if code != 0 {
		return code
	}
	switch verb {
	case "comment":
		file, line, err := diffcomments.ParseRef(args[2])
		if err != nil {
			return reviewCommentErr("%v", err)
		}
		c, err := diffcomments.Add(p.Name, p.WorkingDir, file, line, args[3], time.Now())
		if err != nil {
			return reviewCommentErr("%v", err)
		}
		if asJSON {
			return emitJSON(map[string]any{"comment": c})
		}
		fmt.Printf("queued %s:%d on %s (%s)\n", c.File, c.Line, p.Name, c.ID)
	case "comments":
		list, err := diffcomments.Pending(p.Name, p.WorkingDir)
		if err != nil {
			return reviewCommentErr("%v", err)
		}
		if asJSON {
			return emitJSON(map[string]any{"project": p.Name, "comments": list})
		}
		if len(list) == 0 {
			fmt.Println("no pending comments")
		}
		for _, c := range list {
			fmt.Printf("%s:%d [%s] %s\n", c.File, c.Line, c.Status, c.Text)
		}
	case "send":
		var annID string
		msg, sent, err := diffcomments.Send(p.Name, p.WorkingDir, time.Now(), func(m string) error {
			annID = newAnnounceID()
			return announce.Write(announce.Record{
				ID: annID, Project: p.Name, Message: m, Draft: true, CreatedAt: time.Now().UTC(),
			})
		})
		if err != nil {
			return reviewCommentErr("%v", err)
		}
		if asJSON {
			return emitJSON(map[string]any{"sent": map[string]any{
				"project": p.Name, "count": len(sent), "message": msg, "announce_id": annID, "comments": sent}})
		}
		fmt.Printf("sent %d comment(s) to %s as one message\n", len(sent), p.Name)
	case "discard":
		id := ""
		if len(args) > 2 {
			id = args[2]
		}
		n, err := diffcomments.Discard(p.Name, id)
		if err != nil {
			return reviewCommentErr("%v", err)
		}
		if asJSON {
			return emitJSON(map[string]any{"discarded": n})
		}
		fmt.Printf("discarded %d comment(s)\n", n)
	case "turn-base":
		since, _ := cmd.Flags().GetString("since")
		at, err := time.Parse(time.RFC3339, since)
		if err != nil {
			return reviewCommentErr("--since must be an RFC 3339 time (the chat turn's start): %v", err)
		}
		sha, how, err := diffcomments.TurnBase(p.WorkingDir, at)
		if err != nil {
			return reviewCommentErr("%v", err)
		}
		if asJSON {
			return emitJSON(map[string]any{"turn_base": map[string]any{"project": p.Name, "sha": sha, "how": how, "since": at.UTC()}})
		}
		fmt.Printf("%s\n  %s\n", sha, how)
	}
	return 0
}
