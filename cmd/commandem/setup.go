package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/setupstate"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// setupInteractive reports whether both stdin and stdout are terminals, the
// only case the walk runs in. Tests replace it.
var setupInteractive = func() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func cmdSetup(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	check, _ := cmd.Flags().GetBool("check")
	only, _ := cmd.Flags().GetString("only")
	if len(args) == 1 && args[0] == "cli" {
		return cmdSetupCLI(cmd)
	}
	if len(args) > 0 && args[0] == "agents" {
		if len(args) != 1 || only != "" || check {
			fmt.Fprintln(os.Stderr, "commandem: usage: setup agents [--agent ID] [--json] [--install [--plan | --yes] [--sha256 HEX]]")
			return 2
		}
		agent, _ := cmd.Flags().GetString("agent")
		return cmdSetupAgents(cmd, strings.ToLower(strings.TrimSpace(agent)))
	}
	for _, name := range []string{"agent", "install", "yes", "sha256", "plan", "uninstall", "status", "dir", "source"} {
		if cmd.Flags().Changed(name) {
			fmt.Fprintf(os.Stderr, "commandem: --%s applies only to `setup agents` or `setup cli`.\n", name)
			return 2
		}
	}
	if len(args) == 0 && !jsonOut && !check && only == "" && setupInteractive() {
		// The TTY walk (roadmap 778 G3): the not-ok agent items one at a
		// time with their suggested manual actions. Read-only like --check.
		report, err := collectSetupAgentInventory(cmd.Context(), "")
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			if failure, ok := err.(*setupInventoryError); ok {
				return failure.code
			}
			return 2
		}
		setupstate.Walk(report, os.Stdin, os.Stdout)
		return 0
	}
	if len(args) != 0 || (!jsonOut && !check) {
		fmt.Fprintln(os.Stderr, "commandem: setup currently provides a read-only agent inventory; use --json or --check, or run it in a terminal for the walk (see account, doctor --deps, clis and provider).")
		return 2
	}
	var report setupstate.InventoryReport
	var err error
	switch only {
	case "gh":
		report = collectSetupGHInventory(cmd.Context())
	case "wrangler":
		report = collectSetupWranglerInventory(cmd.Context())
	case "notion":
		report = collectSetupNotionInventory(cmd.Context())
	case "linear":
		report = collectSetupLinearInventory(cmd.Context())
	case "signing":
		report = collectSetupSigningInventory(cmd.Context())
	default:
		report, err = collectSetupAgentInventory(cmd.Context(), only)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		if failure, ok := err.(*setupInventoryError); ok {
			return failure.code
		}
		return 2
	}
	if jsonOut {
		if code := emitJSON(report); code != 0 {
			return code
		}
	} else {
		switch only {
		case "gh":
			fmt.Print(setupGHInventoryText(report))
		case "wrangler", "notion", "linear", "signing":
			fmt.Print(setupVendorInventoryText(only, report))
		default:
			fmt.Print(report.Text())
		}
	}
	if check && report.NeedsAttention() {
		return 1
	}
	return 0
}

func setupIncludesVendor(selector, agent string) bool {
	if selector == "" {
		return true
	}
	for _, token := range strings.Split(selector, ",") {
		if token == "agent" || token == "agents" || token == agent || strings.HasPrefix(token, "agent."+agent+".") {
			return true
		}
	}
	return false
}
