package main

import (
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/CommandemAI/commandem/internal/terminals"
	"github.com/spf13/cobra"
)

const blocksDefaultLast, blocksMaxLast = 20, 200

// cmdTerminalBlocks prints the recent command blocks (command, directory, exit
// code, duration) of one terminal tab, built from the marks file its shell
// integration appends to. Sharing, redaction for agents and access receipts
// arrive with the read slice, so until then agent runs and plugins are
// refused: command text can carry secrets.
func cmdTerminalBlocks(cmd *cobra.Command, args []string) int {
	if runtime.GOOS != "darwin" {
		fmt.Fprintln(os.Stderr, "commandem: persistent terminal holders require macOS screen")
		return 1
	}
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintln(os.Stderr, "commandem: terminal blocks is an owner action until terminal sharing is built")
		return 1
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem terminal blocks <pattern> --tab <id> [--last N] [--json]")
		return 2
	}
	tab, _ := cmd.Flags().GetString("tab")
	last, _ := cmd.Flags().GetInt("last")
	asJSON, _ := cmd.Flags().GetBool("json")
	if tab == "" {
		fmt.Fprintln(os.Stderr, "commandem: terminal blocks needs --tab <id> (see: commandem open --shell-session list <pattern>)")
		return 2
	}
	if last < 0 || last > blocksMaxLast {
		fmt.Fprintf(os.Stderr, "commandem: --last must be between 1 and %d\n", blocksMaxLast)
		return 2
	}
	if last == 0 {
		last = blocksDefaultLast
	}
	p, code := resolveProject(args[0])
	if code != 0 {
		return code
	}
	m := terminals.Default()
	list, err := m.List(p.Name, p.WorkingDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: terminal:", err)
		return 1
	}
	var found *terminals.Session
	for i := range list {
		if list[i].ID == tab {
			found = &list[i]
		}
	}
	if found == nil {
		fmt.Fprintln(os.Stderr, "commandem: terminal: no such tab in this project")
		return 1
	}
	if found.Integration != "zsh" && found.Integration != "bash" && found.Integration != "fish" {
		fmt.Fprintf(os.Stderr, "commandem: terminal: this tab has no command marks (integration %q)\n", found.Integration)
		return 1
	}
	marks, err := m.ReadMarks(tab)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: terminal:", err)
		return 1
	}
	blocks := terminals.BuildBlocks(marks)
	if blocks == nil {
		blocks = []terminals.Block{}
	}
	if len(blocks) > last {
		blocks = blocks[len(blocks)-last:]
	}
	if asJSON {
		return emitJSON(map[string]any{"tab": tab, "integration": found.Integration, "blocks": blocks})
	}
	if len(blocks) == 0 {
		fmt.Println("no commands recorded yet")
		return 0
	}
	for _, b := range blocks {
		status := "running"
		if b.Exit != nil {
			status = fmt.Sprintf("exit %d", *b.Exit)
		} else if !b.Running {
			status = "interrupted"
		}
		fmt.Printf("%s  %-9s %8s  %s\n", time.UnixMilli(b.StartedMs).Format("15:04:05"), status,
			(time.Duration(b.DurationMs) * time.Millisecond).String(), b.Command)
	}
	return 0
}
