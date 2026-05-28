package main

// Shell completion support. Cobra generates the completion scripts
// for bash, zsh, fish, and powershell; this file wires the command
// and provides dynamic project-name completion for pattern-accepting
// verbs so `polaris open <TAB>` completes to registered project names.

import (
	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/registry"
)

// completionCmd returns the hidden `polaris completion` parent with
// per-shell subcommands. Hidden because it's plumbing, not a verb
// users browse in `polaris --help`.
func completionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "completion [bash|zsh|fish]",
		Short:  "Generate shell completion scripts.",
		Hidden: true,
		Long: "Generate shell completion scripts for polaris.\n\n" +
			"  bash:  source <(polaris completion bash)\n" +
			"  zsh:   polaris completion zsh > \"${fpath[1]}/_polaris\"\n" +
			"  fish:  polaris completion fish > ~/.config/fish/completions/polaris.fish",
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
