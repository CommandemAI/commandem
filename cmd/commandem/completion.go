package main

// Shell completion support. Cobra generates the completion scripts
// for bash, zsh, fish, and powershell; this file wires the command
// and provides dynamic project-name completion for pattern-accepting
// verbs so `commandem open <TAB>` completes to registered project names.

import (
	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
)

// enumFlagValues maps a flag name to its fixed candidate set, so
// `commandem ask foo --mode <TAB>` offers plan/acceptEdits/... instead of
// falling back to filename completion. Suggestions, not validation: --model's
// union covers every verb that takes it (providers differ per verb, but a
// superset is the right completion behavior). ModeNames is the live source of
// truth for --mode, so a new mode auto-appears here.
func enumFlagValues() map[string][]string {
	return map[string][]string{
		"mode":    agents.ModeNames,
		"effort":  {"low", "medium", "high"},
		"agent":   {"claude", "codex", "gemini", "copilot", "aider"},
		"model":   {"claude", "gemini", "openai", "local", "auto"},
		"quality": {"high", "low"},
	}
}

// registerFlagValueCompletions walks the command tree and attaches a static
// completion function to every enum flag it recognizes. Done as a post-build
// walk (not per-verb wiring) so a verb that adds a --mode/--effort/etc. flag
// gets completion for free, with no risk of drift between the flag and its
// candidate list.
func registerFlagValueCompletions(root *cobra.Command) {
	values := enumFlagValues()
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for name, vals := range values {
			if c.Flags().Lookup(name) == nil {
				continue
			}
			vals := vals // capture
			_ = c.RegisterFlagCompletionFunc(name, func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
				return vals, cobra.ShellCompDirectiveNoFileComp
			})
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
}

// completionCmd returns the hidden `commandem completion` parent with
// per-shell subcommands. Hidden because it's plumbing, not a verb
// users browse in `commandem --help`.
func completionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "completion [bash|zsh|fish]",
		Short:  "Generate shell completion scripts.",
		Hidden: true,
		Long: "Generate shell completion scripts for commandem.\n\n" +
			"  bash:  source <(commandem completion bash)\n" +
			"  zsh:   commandem completion zsh > \"${fpath[1]}/_commandem\"\n" +
			"  fish:  commandem completion fish > ~/.config/fish/completions/commandem.fish",
	}

	cmd.AddCommand(
		&cobra.Command{
			Use:           "bash",
			Short:         "Generate bash completion script.",
			SilenceUsage:  true,
			SilenceErrors: true,
			Args:          cobra.NoArgs,
			RunE: func(c *cobra.Command, _ []string) error {
				return c.Root().GenBashCompletion(c.OutOrStdout())
			},
		},
		&cobra.Command{
			Use:           "zsh",
			Short:         "Generate zsh completion script.",
			SilenceUsage:  true,
			SilenceErrors: true,
			Args:          cobra.NoArgs,
			RunE: func(c *cobra.Command, _ []string) error {
				return c.Root().GenZshCompletion(c.OutOrStdout())
			},
		},
		&cobra.Command{
			Use:           "fish",
			Short:         "Generate fish completion script.",
			SilenceUsage:  true,
			SilenceErrors: true,
			Args:          cobra.NoArgs,
			RunE: func(c *cobra.Command, _ []string) error {
				return c.Root().GenFishCompletion(c.OutOrStdout(), true)
			},
		},
	)

	return cmd
}

// projectCompletionFunc returns a ValidArgsFunction that completes
// registered project names. It loads the registry on each invocation
// (completions are infrequent, and the registry may change between
// calls). Errors are swallowed: a failed load just means no
// completions, which is the correct degradation.
func projectCompletionFunc(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	// Only complete the first positional (the pattern). Commands
	// like `ask <pattern> <task...>` should not complete the task
	// words as project names.
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	configs, err := registry.Load()
	if err != nil || len(configs) == 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, len(configs))
	for i, c := range configs {
		names[i] = c.Name
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}
