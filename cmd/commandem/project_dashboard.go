package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/projectdashboard"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func projectDashboardCommand() *cobra.Command {
	return leafCobra("dashboard PROJECT", "Read the bounded project dashboard from stored evidence; no provider probes, dispatch, cleanup or migration.", func(f *pflag.FlagSet) {
		f.Bool("fleet", false, "Read the fleet Bridge command view instead of one project.")
		f.Bool("json", false, "Emit dashboard schema v1 with explicit unavailable/unknown source states.")
	}, cmdProjectDashboard)
}
func cmdProjectDashboard(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	fleet, _ := cmd.Flags().GetBool("fleet")
	if !jsonOut || (fleet && len(args) != 0) || (!fleet && len(args) != 1) {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: projects dashboard requires PROJECT --json or --fleet --json; no state was changed.")
		return 2
	}
	configs, err := registry.LoadFrom(support.InspectionPath("projects"))
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: dashboard registry unavailable; no state was changed.")
		return 1
	}
	if fleet {
		view := projectdashboard.CollectFleet(cmd.Context(), configs, projectdashboard.InspectionPaths(), time.Now())
		if err := json.NewEncoder(cmd.OutOrStdout()).Encode(view); err != nil {
			return 1
		}
		return 0
	}
	cfg, err := checks.MatchConfig(args[0], configs)
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: dashboard project is missing or ambiguous; no unrelated fallback returned.")
		return 2
	}
	v := projectdashboard.Collect(cmd.Context(), *cfg, projectdashboard.InspectionPaths(), time.Now())
	wire, encodeErr := projectdashboard.Encode(v)
	if encodeErr != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: dashboard summary exceeded its encoded response budget; no partial output.")
		return 1
	}
	if _, err := cmd.OutOrStdout().Write(wire); err != nil {
		return 1
	}
	return 0
}

// A selected dashboard route must never reach normal startup, including bad
// flags/help/arity. Parse this child directly, without root pre-run hooks.
func tryProjectsDashboard(args []string) (bool, int) {
	return projectsDashboardEarly(args, os.Stdout, os.Stderr)
}
func projectsDashboardEarly(args []string, out, errout io.Writer) (bool, int) {

	// Only the actual top-level command owns its child tokens. In particular,
	// values after status --tag/--group are never considered command names.
	// Known root value flags own the next token; unknown leading flags are
	// refused later for a selected read route, without running normal startup.
	root := newRootCmd()
	topIndex := -1
	endFlags := false
	for i := 0; i < len(args); i++ {
		token := args[i]
		if !endFlags && token == "--" {
			endFlags = true
			continue
		}
		if !endFlags && strings.HasPrefix(token, "-") {
			name, _, hasValue := strings.Cut(strings.TrimLeft(token, "-"), "=")
			flag := root.PersistentFlags().Lookup(name)
			if flag == nil {
				flag = root.Flags().Lookup(name)
			}
			if flag != nil && flag.NoOptDefVal == "" && !hasValue && i+1 < len(args) {
				i++
			}
			continue
		}
		topIndex = i
		break
	}
	if topIndex < 0 {
		return false, 0
	}
	if args[topIndex] == "help" && len(args) > topIndex+2 && (args[topIndex+1] == "projects" || args[topIndex+1] == "ls") && args[topIndex+2] == "dashboard" {
		fmt.Fprintln(out, "Usage: commandem projects dashboard PROJECT --json | --fleet --json")
		return true, 0
	}
	if args[topIndex] != "projects" && args[topIndex] != "ls" {
		return false, 0
	}
	selected := false
	for _, arg := range args[topIndex+1:] {
		if arg == "dashboard" {
			selected = true
			break
		}
	}
	if !selected {
		return false, 0
	}
	if len(args) < 2 || (args[0] != "projects" && args[0] != "ls") || args[1] != "dashboard" {
		fmt.Fprintln(errout, "commandem: projects dashboard accepts only PROJECT --json or --help; no state was changed.")
		return true, 2
	}
	cmd := projectDashboardCommand()
	cmd.SetOut(out)
	cmd.SetErr(errout)
	cmd.SetContext(context.Background())
	cmd.InitDefaultHelpFlag()
	if err := cmd.ParseFlags(args[2:]); err != nil {
		fmt.Fprintln(errout, "commandem: projects dashboard: invalid flags; no state was changed.")
		return true, 2
	}
	help, _ := cmd.Flags().GetBool("help")
	if help {
		fmt.Fprintln(out, "Usage: commandem projects dashboard PROJECT --json | --fleet --json\nRead-only stored project observations; unavailable account slots remain unknown. No probes, dispatch or startup cleanup.")
		return true, 0
	}
	for _, arg := range cmd.Flags().Args() {
		if strings.HasPrefix(arg, "--") {
			fmt.Fprintln(errout, "commandem: dashboard invalid argument; no state was changed.")
			return true, 2
		}
	}
	return true, cmdProjectDashboard(cmd, cmd.Flags().Args())
}
