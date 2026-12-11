package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/spf13/cobra"
)

// landCommand exposes the primary-checkout merge guard to authorized callers.
func landCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "land <sha>", Short: "Land a commit on primary main through the write-window guard and Git hooks.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			message, _ := cmd.Flags().GetString("message")
			if err := executeLand(cmd, args[0], message); err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "commandem: land refused: %v\n", err)
				return &exitErr{code: 1}
			}
			return nil
		},
	}
	cmd.Flags().StringP("message", "m", "", "Required merge message, including applicable Mission trailers.")
	cmd.AddCommand(landRequestCommand(), landStatusCommand())
	cmd.AddCommand(landControlCommands()...)
	return cmd
}

func executeLand(cmd *cobra.Command, sha, message string) error {
	if err := validateLandInput(sha, message); err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	primary, err := workbench.PrimaryDirContext(cmd.Context(), dir)
	if err != nil {
		return err
	}
	a, err := os.Stat(dir)
	if err != nil {
		return err
	}
	b, err := os.Stat(primary)
	if err != nil {
		return err
	}
	if !os.SameFile(a, b) {
		return fmt.Errorf("run land from the primary checkout root")
	}
	project, err := registeredWindowRepo(primary)
	if err != nil {
		return err
	}
	if project == "" {
		return fmt.Errorf("primary checkout must be registered before landing")
	}
	git := func(write bool, args ...string) (string, error) {
		proc := safegit.Command(cmd.Context(), primary, args...)
		if write {
			proc = safegit.CommandWithHooks(cmd.Context(), primary, args...)
		}
		out, err := proc.CombinedOutput()
		if err != nil {
			return string(out), fmt.Errorf("git %s failed: %w: %s", args[0], err, strings.TrimSpace(string(out)))
		}
		return strings.TrimSpace(string(out)), nil
	}
	check := func() error {
		if err := checkWriteWindow(project); err != nil {
			return err
		}
		// Resolve using hook-enabled Git: the inspection helper intentionally
		// overrides hooksPath, which would otherwise inspect /dev/null.
		for _, name := range []string{"pre-merge-commit", "commit-msg"} {
			out, err := safegit.CommandWithHooks(cmd.Context(), primary, "rev-parse", "--git-path", "hooks/"+name).Output()
			if err != nil {
				return err
			}
			path := strings.TrimSpace(string(out))
			if !filepath.IsAbs(path) {
				path = filepath.Join(primary, path)
			}
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
				return fmt.Errorf("required %s hook is missing or not executable; install the repository hooks", name)
			}
		}
		return nil
	}
	out, err := runLand(sha, message, check, git)
	if out != "" {
		fmt.Fprintln(cmd.OutOrStdout(), out)
	}
	return err
}
