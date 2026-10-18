package main

// Findings inspection uses the real agents flag table and bypasses ordinary
// startup, including abandoned-session cleanup and support migration.
import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// The text prefilter only avoids constructing the pure Cobra tree in ordinary
// invocations. It is never authority to select an inspection invocation.
func agentFindingsPotential(args []string) bool {
	for _, arg := range args {
		if arg == "--check-findings" || strings.HasPrefix(arg, "--check-findings=") {
			return true
		}
	}
	return false
}

// Inspect exactly the same flag arity as ordinary agents parsing. A recognized
// value-taking option owns its next token EVEN when it spells the selector or
// --. Inline values and attached shorthand operands never consume another arg.
// Unknown options do not hide a later selector; ParseFlags will refuse them.
func agentFindingsSelectorTokens(args []string, flags *pflag.FlagSet) (verb string, count int) {
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			break
		}
		if strings.HasPrefix(token, "--") {
			name, _, inline := strings.Cut(token[2:], "=")
			flag := flags.Lookup(name)
			if flag != nil && name == "check-findings" {
				count++
			}
			if flag != nil && !inline && flag.NoOptDefVal == "" && i+1 < len(args) {
				i++
			}
			continue
		}
		if strings.HasPrefix(token, "-") && token != "-" {
			short := token[1:]
			for j := 0; j < len(short); j++ {
				flag := flags.ShorthandLookup(short[j : j+1])
				if flag == nil {
					break
				}
				if flag.NoOptDefVal == "" {
					if j == len(short)-1 && i+1 < len(args) {
						i++
					}
					break
				}
			}
			continue
		}
		if verb == "" {
			verb = token
		}
	}
	return verb, count
}

// Pure selection/admission. Do not call root.Execute, command RunE, completion,
// registry.Load, support.Dir, dotenv, settings, or mutate any environment here.
// ParseFlags receives the original complete argv including the verb, making
// agents the first positional; it does not execute any Cobra callback.
func agentFindingsSelection(args []string) (*cobra.Command, []string, bool, error) {
	if !agentFindingsPotential(args) {
		return nil, nil, false, nil
	}
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"agents"})
	if err != nil || cmd.Name() != "agents" {
		return nil, nil, false, nil
	}
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.InitDefaultHelpFlag()
	verb, count := agentFindingsSelectorTokens(args, cmd.Flags())
	if verb != "agents" || count == 0 {
		return nil, nil, false, nil
	}
	// Invalid selected argv MUST stay in the early path. Never fall through to
	// normal startup due to parse failure, duplicate selector, or effect flags.
	if err := cmd.ParseFlags(args); err != nil {
		return cmd, nil, true, fmt.Errorf("invalid findings check invocation")
	}
	if count != 1 {
		return cmd, nil, true, fmt.Errorf("findings check selector must occur exactly once")
	}
	pos := cmd.Flags().Args()
	if len(pos) != 2 || pos[0] != "agents" {
		return cmd, nil, true, fmt.Errorf("findings check requires exactly one project")
	}
	source, err := cmd.Flags().GetString("check-findings")
	if err != nil || source != "-" {
		return cmd, nil, true, fmt.Errorf("findings check accepts stdin only")
	}
	unsupported := ""
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if flag.Name != "check-findings" && flag.Name != "json" {
			if unsupported == "" {
				unsupported = flag.Name
			}
		}
	})
	if unsupported != "" {
		return cmd, nil, true, fmt.Errorf("findings check does not support --%s; stdin-only location check, no writes", unsupported)
	}
	// Set the real process streams only after pure admission. cmd never Executes.
	cmd.SetIn(os.Stdin)
	cmd.SetOut(os.Stdout)
	cmd.SetErr(os.Stderr)
	return cmd, append([]string(nil), pos[1:]...), true, nil
}

// Insert this at the beginning of BOTH main() and execute(), before their
// existing early dispatches. The source draft consumer repeats effect admission
// for direct in-process dispatch callers; duplicate argv checks belong here.
func tryAgentFindingsCheck(args []string) (bool, int) {
	cmd, pos, selected, err := agentFindingsSelection(args)
	if !selected {
		return false, 0
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: agents --check-findings: %s; no effects.\n", err)
		return true, 2
	}
	return true, cmdAgentsFindingsCheck(cmd, pos)
}
