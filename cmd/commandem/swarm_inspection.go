package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// newSwarmCobra is deliberately pure. Both ordinary command construction and
// the finite pre-startup inspection path use these exact flag definitions.
func newSwarmCobra() *cobra.Command {
	return withLong(leafCobra("swarm [ls|show|report|stop|kill|steer|budget|add|remove|merge|run|template] ...", "Inspect and control a bounded squadron of worker runs.",
		func(fs *pflag.FlagSet) {
			fs.Bool("json", false, "Emit a named JSON object.")
			fs.IntP("n", "n", 20, "Maximum swarms to list (0 = all).")
			fs.Bool("all", false, "List all swarms.")
			fs.Bool("md", false, "Render the report as Markdown.")
			fs.String("worker", "", "Select one worker id.")
			fs.Float64("max-budget-usd", 0, "Set the per-worker budget in USD.")
			fs.Int("max-turns", 0, "Set the per-worker turn limit.")
			fs.String("verify", "", "Completion gate for an added worker.")
			fs.Bool("execute", false, "With run: dispatch confirmed foreground template workers; merge execution is unavailable.")
			fs.Bool("assist", false, "Reserved: merge assistance is unavailable.")
			fs.StringArray("param", nil, "Template parameter k=v (repeatable).")
			fs.Bool("detach", false, "Reserved: detached template execution is unavailable.")
			fs.Bool("yes", false, "Confirm the requested action.")
			fs.String("from", "", "With template save: capture a supported local roster from one exact full squadron ID; mutually exclusive with --file.")
			fs.String("file", "", "Template input file.")
			fs.String("edges-mermaid", "", "With template save --file: replace the template's edge list from a Mermaid file in the exported subset; anything else is refused with its line number.")
			fs.Bool("mermaid", false, "With template export: write the flowchart LR subset.")
			fs.Int("version", 0, "Select a template version.")
			fs.Bool("clear", false, "With template default: remove the project's default template.")
			fs.Bool("primary", false, "With template default: write even though cwd is a different git worktree of the same repository than the resolved project.")
		}, cmdSwarm), "Squadron actions: ls (default, newest first), show (record and live workers), report (verdict and totals), stop (swarm brake), kill (one worker), steer (message), budget (worker caps), add (worker), remove (pending worker), run (template preview or explicit foreground execution), template (ls/show/graph/export/save/rm/history/default).\n\nTemplate management reads immutable versions; `template graph NAME [--version N] --json` emits the squad diagram (nodes with layer, order and canvas coordinates; edges including implied leader edges) and `template export NAME --mermaid` writes it as a flowchart LR; `save NAME --file F --edges-mermaid M` replaces the edge list from a file in that subset (anything else is refused naming its line; edges keep their exact direction and kind); save accepts exactly one of --file or --from FULL_ID, and rm requires --yes. `template default PROJECT [NAME|--clear]` reads or records the project's default squadron template in its commandem.toml (the launch sheet opens prefilled with it; an unknown template is refused). Capture is a supported local-roster projection, not transferred launch authorization. Mutations are refused inside unattended agents and plugins. Without --execute, template run renders ordered tasks and declared routing without dispatching workers. Routes remain unvalidated in preview.\n\nWith --execute, run dispatches the pinned template version and selected project/task snapshot in the foreground after confirmation; JSON or non-interactive execution requires --yes. Omitted defaults resolve at dispatch through existing runtime checks. Declared budgets are per worker, zero is uncapped, and there is no hard aggregate dollar cap. Provider readiness and budget enforcement are not certified by preview.\n\nA completion gate is installed only when the worker has a nonempty verify command; the verifier-subversion guard runs only after that verifier passes. Claude workers can finish without an explicit completion verifier. Other agents' existing verifier requirement remains separate. Branch check_command grading is separate and does not replace the explicit completion verifier.\n\nA worker's agent, model, effort and account can come from a saved Loadout (routing.loadout squadron-wide, loadout per worker; explicit fields override it); an unknown Loadout is refused, and a Loadout never lifts the tool floor (plan and default modes run read-only; privacy modes other than standard are refused). A worker (or routing) may instead name a tier (tier = super, worker, research or trivial): preview and launch pick the agent, model and account from the model pool by usage headroom, show the choice, the reason and every candidate considered, and record it on the swarm worker and squadron member (pool_reason); with no known headroom the first declared candidate is used and the preview says so. A layer that fixes the agent leaves the tier unused. Detached execution, decomposition, and public merge execution are unavailable. Existing add/budget/steer controls remain separate.")
}

// swarmInspectionSelection parses without touching process state. A true
// execution request always belongs to ordinary startup, even while execution
// remains unavailable. Future execution changes must review this boundary.
func swarmInspectionSelection(args []string) (*cobra.Command, []string, bool, bool, error) {
	allWorkspaces := false
	for len(args) > 0 && args[0] == "--all-workspaces" {
		allWorkspaces = true
		args = args[1:]
	}
	if len(args) == 0 || args[0] != "swarm" {
		return nil, nil, false, false, nil
	}
	cmd := newSwarmCobra()
	cmd.InitDefaultHelpFlag()
	normalized, global := swarmInspectionGlobals(args[1:], cmd.Flags())
	allWorkspaces = allWorkspaces || global
	if err := cmd.ParseFlags(normalized); err != nil {
		return cmd, nil, allWorkspaces, true, err
	}
	execute, _ := cmd.Flags().GetBool("execute")
	if execute {
		return nil, nil, false, false, nil
	}
	pos := cmd.Flags().Args()
	selected := len(pos) > 0 && pos[0] == "run"
	if len(pos) > 0 && pos[0] == "template" {
		selected = len(pos) == 1 || pos[1] == "ls" || pos[1] == "show" || pos[1] == "history" || pos[1] == "graph" || pos[1] == "export"
	}
	if !selected {
		return nil, nil, false, false, nil
	}
	return cmd, pos, allWorkspaces, true, nil
}

// Strip only a real global token, never a typed flag operand or a token after
// --. Flag arity comes from the same factory; no second option table exists.
func swarmInspectionGlobals(args []string, flags *pflag.FlagSet) ([]string, bool) {
	result := make([]string, 0, len(args))
	all := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			result = append(result, args[i:]...)
			break
		}
		if arg == "--all-workspaces" {
			all = true
			continue
		}
		result = append(result, arg)
		var flag *pflag.Flag
		if strings.HasPrefix(arg, "--") && !strings.Contains(arg, "=") {
			flag = flags.Lookup(strings.TrimPrefix(arg, "--"))
		}
		if len(arg) == 2 && strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") {
			flag = flags.ShorthandLookup(arg[1:])
		}
		if flag != nil && flag.NoOptDefVal == "" && i+1 < len(args) {
			i++
			result = append(result, args[i])
		}
	}
	return result, all
}

// withSwarmInspectionScope binds every nested support.Path/Dir read to the
// existing inspection root. It creates nothing, skips dotenv/preferences and
// restores exact set/unset environment state for serial direct callers/tests.
// This is a one-shot CLI scope, not a concurrency-safe environment API.
func withSwarmInspectionScope(allWorkspaces bool, run func() int) int {
	before := map[string]string{}
	for _, kv := range os.Environ() {
		if at := strings.IndexByte(kv, '='); at >= 0 {
			before[kv[:at]] = kv[at+1:]
		}
	}
	defer func() {
		for _, kv := range os.Environ() {
			if at := strings.IndexByte(kv, '='); at >= 0 {
				key := kv[:at]
				if _, ok := before[key]; !ok {
					_ = os.Unsetenv(key)
				}
			}
		}
		for key, value := range before {
			_ = os.Setenv(key, value)
		}
	}()
	support.AliasCommandemEnv()
	root := support.InspectionPath()
	if root == "" {
		fmt.Fprintln(os.Stderr, "commandem: swarm inspection cannot resolve support directory")
		return 1
	}
	if err := os.Setenv("COMMANDEM_HOME", root); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: swarm inspection cannot bind support directory")
		return 1
	}
	if allWorkspaces {
		_ = os.Setenv("COMMANDEM_ALL_WORKSPACES", "1")
	}
	return run()
}

func trySwarmInspection(args []string) (bool, int) {
	cmd, pos, all, handled, err := swarmInspectionSelection(args)
	if !handled {
		return false, 0
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return true, 2
	}
	return true, withSwarmInspectionScope(all, func() int {
		help, _ := cmd.Flags().GetBool("help")
		if help {
			parent := &cobra.Command{Use: "commandem"}
			parent.AddCommand(cmd)
			if err := cmd.Help(); err != nil {
				fmt.Fprintln(os.Stderr, "commandem:", err)
				return 2
			}
			return 0
		}
		if err := cmd.RunE(cmd, pos); err != nil {
			if e, ok := err.(*exitErr); ok {
				return e.code
			}
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 2
		}
		return 0
	})
}

// swarmForegroundArgs preserves the original typed flag operands and -- data
// for the new executable template family. The older global token stripper is
// intentionally unchanged for every other command. Parsing here selects only;
// execution still continues through ALL ordinary startup and authorization.
func swarmForegroundArgs(args []string) ([]string, bool, bool) {
	all := false
	for len(args) > 0 && args[0] == "--all-workspaces" {
		all = true
		args = args[1:]
	}
	if len(args) == 0 || args[0] != "swarm" {
		return nil, false, false
	}
	cmd := newSwarmCobra()
	normalized, global := swarmInspectionGlobals(args[1:], cmd.Flags())
	// A parse error remains in normalized argv and the ordinary Cobra execution
	// reports it. Do not repair malformed input by deleting a value token.
	_ = cmd.ParseFlags(normalized)
	execute, _ := cmd.Flags().GetBool("execute")
	pos := cmd.Flags().Args()
	if !execute || len(pos) == 0 || pos[0] != "run" {
		return nil, false, false
	}
	return append([]string{"swarm"}, normalized...), all || global, true
}
