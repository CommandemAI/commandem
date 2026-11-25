package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// terminalActions is the public action list for the smart terminal router.
var terminalActions = []string{"ls", "read", "blocks", "check", "run", "type", "share", "log", "evidence", "commands"}

func registerTerminalFlags(fs *pflag.FlagSet) {
	fs.Bool("json", false, "Emit machine-readable JSON (one top-level named key).")
	fs.String("tab", "", "read, blocks, type, share, check: the terminal tab (session id).")
	fs.Int("lines", 0, "read: how many trailing lines to return.")
	fs.Int("last", 0, "blocks: how many recent command blocks to return.")
	fs.String("source", "", "check: where the text came from: chat, repo or saved.")
	fs.String("request", "", "check: judge a staged request by id instead of --tab.")
	fs.String("label", "", "run: the label for the new tab.")
	fs.String("wait", "120s", "run, type: how long to wait for the owner's decision.")
	fs.Bool("no-wait", false, "run, type: stage the request and return at once.")
	fs.Bool("dry-run", false, "run, type: print what would be staged and stage nothing.")
	fs.Bool("enter", false, "type: press Enter after the text.")
	fs.Bool("on", false, "share: share the tab with agents.")
	fs.Bool("off", false, "share: stop sharing the tab.")
	fs.String("since", "", "log: only accesses newer than this (e.g. 24h).")
	fs.Bool("save", false, "evidence: save redacted output read from stdin.")
	fs.String("add", "", "commands: add a personal saved command with this name (command after --).")
	fs.String("rm", "", "commands: remove the personal saved command with this name.")
	fs.Bool("to-project", false, "commands --add: preview an additive project script.")
	fs.Bool("apply", false, "commands --add --to-project: write the previewed project script.")
	fs.Bool("last-command", false, "commands: read the last completed command from the selected owner tab.")
	fs.String("mark-used", "", "commands: record an owner's use of a personal command.")
	registerTerminalReadFlags(fs)
}

func terminalCobra() *cobra.Command {
	return withProjectCompletion(leafCobra("terminal <ls|read|blocks|check|run|type|share|log|evidence|commands> <pattern> [flags] [-- TEXT]",
		"Smart terminals: list and read shared terminal tabs, stage commands for the owner to run, and keep content-free access receipts.",
		registerTerminalFlags, cmdTerminal))
}

func cmdTerminal(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "commandem: usage: commandem terminal <action> <pattern> [flags]; actions: %s\n", joinWords(terminalActions))
		return 2
	}
	action := args[0]
	known := false
	for _, a := range terminalActions {
		if a == action {
			known = true
		}
	}
	if !known {
		fmt.Fprintf(os.Stderr, "commandem: unknown terminal action %q (%s).\n", action, joinWords(terminalActions))
		return 2
	}
	switch action {
	case "ls":
		return terminalLs(cmd, args)
	case "read":
		return terminalRead(cmd, args)
	case "share":
		return terminalShare(cmd, args)
	case "blocks":
		return cmdTerminalBlocks(cmd, args[1:])
	case "log":
		return terminalLog(cmd, args)
	case "evidence":
		return terminalEvidence(cmd, args)
	case "check", "run", "type":
		code, _ := terminalRequestAction(cmd, action, args[1:])
		return code
	case "commands":
		return cmdTerminalCommands(cmd, args[1:])
	}
	return 2
}

func joinWords(w []string) string {
	out := ""
	for i, s := range w {
		if i > 0 {
			out += "|"
		}
		out += s
	}
	return out
}
