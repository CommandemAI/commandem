package main

// local-turn is the HIDDEN subprocess half of `chat --agent local` (phase
// 412): the localAgent TurnAgent spawns `commandem local-turn` per turn, and
// this verb runs one chat-completions round against the local model server
// (internal/localchat), printing ChatEvent-shaped JSONL to stdout. Hidden
// because it is plumbing (the __chat-permission-hook precedent), not a verb
// users browse.

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/CommandemAI/commandem/internal/localchat"
)

func cmdLocalTurn(args []string) int {
	fs := flag.NewFlagSet("local-turn", flag.ContinueOnError)
	resume := fs.String("resume", "", "session id to continue (empty = new session)")
	model := fs.String("model", "", "server model name (empty = configured/first listed)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	prompt := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if prompt == "" {
		fmt.Fprintln(os.Stderr, "commandem: local-turn needs a prompt")
		return 2
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := localchat.RunTurn(ctx, os.Stdout, localchat.TurnOpts{
		WorkingDir: wd,
		Project:    os.Getenv("COMMANDEM_PROJECT"),
		ResumeID:   *resume,
		Model:      *model,
		Prompt:     prompt,
	}); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "commandem: local-turn: %v\n", err)
		return 1
	}
	return 0
}
