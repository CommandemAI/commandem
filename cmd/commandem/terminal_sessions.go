package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/termhistory"
	"github.com/CommandemAI/commandem/internal/terminals"
	"github.com/CommandemAI/commandem/internal/termshare"
	"github.com/spf13/cobra"
)

func cmdTerminalSession(cmd *cobra.Command, args []string) int {
	if runtime.GOOS != "darwin" {
		fmt.Fprintln(os.Stderr, "commandem: persistent terminal holders require macOS screen")
		return 1
	}
	action, _ := cmd.Flags().GetString("shell-session")
	id, _ := cmd.Flags().GetString("session-id")
	fleet, _ := cmd.Flags().GetBool("fleet")
	for _, flag := range []string{"claude", "code", "terminal", "pathem", "agent", "print", "list-agents", "cloud", "teleport"} {
		// --agent names the requesting agent when a tab is created.
		if flag == "agent" && action == "create" {
			continue
		}
		if cmd.Flags().Changed(flag) {
			fmt.Fprintln(os.Stderr, "commandem: terminal session actions cannot combine with another open target")
			return 2
		}
	}
	if action != "create" {
		for _, flag := range []string{"label", "origin", "lane", "request", "no-integration", "restore"} {
			if cmd.Flags().Changed(flag) {
				fmt.Fprintf(os.Stderr, "commandem: --%s applies only to shell-session create\n", flag)
				return 2
			}
		}
	}
	if action != "list" && action != "create" && action != "attach" && action != "close" && action != "close-all" && action != "purge-scrollback" {
		fmt.Fprintln(os.Stderr, "commandem: shell-session requires list, create, attach, close, close-all or purge-scrollback")
		return 2
	}
	if (action == "attach" || action == "close") != (id != "") {
		fmt.Fprintln(os.Stderr, "commandem: only attach/close require an exact session-id")
		return 2
	}
	if (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") && action != "list" {
		fmt.Fprintln(os.Stderr, "commandem: persistent terminals are explicit owner actions")
		return 1
	}
	save, _ := cmd.Flags().GetBool("save-scrollback")
	restore, _ := cmd.Flags().GetBool("restore")
	skip, _ := cmd.Flags().GetStringArray("skip-project")
	exclude, _ := cmd.Flags().GetBool("exclude-scrollback")
	if save && action != "close-all" || len(skip) > 0 && !save {
		return terminalFail(2, "--save-scrollback and --skip-project require shell-session close-all")
	}
	if exclude && (action != "create" && action != "purge-scrollback" || restore) {
		return terminalFail(2, "--exclude-scrollback requires shell-session create or purge-scrollback and cannot combine with --restore")
	}
	if save || restore || exclude || action == "purge-scrollback" {
		if why := termshare.ShareRefusal(os.Getenv, os.Getppid()); why != "" {
			return terminalFail(1, "terminal history is an owner action: %s", why)
		}
	}
	history := termhistory.Store{}
	if dir := support.Dir(); dir != "" {
		history.Root = filepath.Join(dir, "terminal-scrollback")
	}
	manager := terminals.Default()
	manager.AfterClose = func(s terminals.Session) {
		reportScrollbackCleanup(history.RemoveRestore(s.Project, s.Root, s.ID))
	}
	if action == "purge-scrollback" {
		if fleet || len(args) > 1 {
			return terminalFail(2, "purge-scrollback takes at most one project")
		}
		project, root := "", ""
		if len(args) == 1 {
			p, code := resolveProject(args[0])
			if code != 0 {
				return code
			}
			project, root = p.Name, p.WorkingDir
		}
		var exclusionErr error
		if exclude {
			exclusionErr = manager.ExcludeScrollback(project)
		}
		if err := errors.Join(exclusionErr, history.Purge(project, root)); err != nil {
			return terminalFail(1, "terminal scrollback could not be removed")
		}
		return emitJSON(map[string]bool{"purged": true})
	}
	if action == "close-all" {
		if len(args) != 0 || fleet {
			fmt.Fprintln(os.Stderr, "commandem: close-all takes no project or --fleet")
			return 2
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Second)
		defer cancel()
		reportScrollbackCleanup(history.Sweep(time.Now()))
		configs, registryErr := registry.Load()
		if registryErr == nil {
			for _, p := range configs {
				if history.HasArchive(p.Name, p.WorkingDir) &&
					(slices.Contains(skip, p.Name) || !terminalHistoryPolicyAllows(p, p.WorkingDir)) {
					reportScrollbackCleanup(history.Purge(p.Name, p.WorkingDir))
				}
			}
		}
		for _, project := range skip {
			reportScrollbackCleanup(manager.ExcludeScrollback(project))
		}
		var before func(terminals.Session)
		if save && history.Root != "" {
			before = func(s terminals.Session) {
				if slices.Contains(skip, s.Project) || manager.ScrollbackExcluded(s.ID) || !terminalHistoryAllowed(s.Project, s.Root) {
					return
				}
				capture, stop := context.WithTimeout(ctx, 350*time.Millisecond)
				defer stop()
				raw, e := manager.Hardcopy(capture, s.Project, s.Root, s.ID)
				if e == nil && !manager.ScrollbackExcluded(s.ID) && terminalHistoryAllowed(s.Project, s.Root) {
					if e = history.Save(s.Project, s.Root, raw, time.Now()); e != nil {
						fmt.Fprintln(os.Stderr, "commandem: terminal scrollback could not be saved")
					} else if manager.ScrollbackExcluded(s.ID) {
						reportScrollbackCleanup(history.Purge(s.Project, s.Root))
					}
				}
			}
		}
		closed, retained, e := manager.CloseAllBeforeQuit(ctx, before)
		if e != nil {
			fmt.Fprintln(os.Stderr, "commandem: terminal:", e)
			return 1
		}
		return emitJSON(map[string]any{"closed": closed, "retained": retained})
	}
	project, root := "@fleet", ""
	var err error
	if fleet {
		if len(args) != 0 {
			fmt.Fprintln(os.Stderr, "commandem: fleet terminal does not take a project")
			return 2
		}
		root, err = os.UserHomeDir()
	} else {
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: terminal session needs one project or --fleet")
			return 2
		}
		p, code := resolveProject(args[0])
		if code != 0 {
			return code
		}
		project, root = p.Name, p.WorkingDir
	}
	if err != nil || root == "" {
		fmt.Fprintln(os.Stderr, "commandem: terminal working directory unavailable")
		return 1
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Second)
	defer cancel()
	switch action {
	case "list":
		list, e := manager.List(project, root)
		if e != nil {
			err = e
		} else {
			return emitJSON(list)
		}
	case "create":
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/zsh"
		}
		opts := terminals.StartOptions{}
		opts.Label, _ = cmd.Flags().GetString("label")
		opts.Origin, _ = cmd.Flags().GetString("origin")
		opts.Agent, _ = cmd.Flags().GetString("agent")
		opts.Lane, _ = cmd.Flags().GetString("lane")
		opts.RequestID, _ = cmd.Flags().GetString("request")
		opts.NoIntegration, _ = cmd.Flags().GetBool("no-integration")
		reportScrollbackCleanup(history.Sweep(time.Now()))
		allowed := terminalHistoryAllowed(project, root)
		opts.ExcludeScrollback = exclude || !allowed
		if opts.ExcludeScrollback && project != "@fleet" {
			reportScrollbackCleanup(manager.ExcludeScrollback(project))
			reportScrollbackCleanup(history.Purge(project, root))
		}
		if restore && opts.Origin != "agent" && allowed && history.Root != "" {
			opts.RestorePrefix = func(s terminals.Session) ([]string, func()) {
				prefix, cleanup, err := history.RestorePrefix(s.Project, s.Root, s.ID, time.Now())
				if err != nil {
					fmt.Fprintln(os.Stderr, "commandem: terminal scrollback could not be restored")
				}
				return prefix, cleanup
			}
		}
		s, e := manager.CreateWith(ctx, project, root, shell, []string{"-l"}, opts)
		if e != nil {
			err = e
		} else {
			return emitJSON(s)
		}
	case "attach":
		argv, env, e := manager.Attach(project, root, id)
		if e != nil {
			err = e
		} else {
			err = terminals.Exec(argv, env)
		}
	case "close":
		err = manager.Close(ctx, project, root, id)
		if err == nil {
			return emitJSON(map[string]any{"id": id, "closed": true})
		}
	}
	fmt.Fprintln(os.Stderr, "commandem: terminal:", err)
	return 1
}

// Archive only recognized projects with a readable, eligible policy. A
// registry copy and its live manifest must both permit local retention.
func terminalHistoryAllowed(project, root string) bool {
	if project == "@fleet" {
		return false
	}
	configs, err := registry.Load()
	if err != nil {
		return false
	}
	for _, c := range configs {
		if c.Name != project {
			continue
		}
		return terminalHistoryPolicyAllows(c, root)
	}
	return false
}

func terminalHistoryPolicyAllows(c registry.ProjectConfig, root string) bool {
	dir, err := filepath.EvalSymlinks(c.WorkingDir)
	actual, rootErr := filepath.EvalSymlinks(root)
	if err != nil || rootErr != nil || dir != actual || !termhistory.Eligible(c.Privacy) {
		return false
	}
	manifest, err := registry.LoadManifest(root)
	return err == nil && termhistory.Eligible(manifest.Privacy)
}

func reportScrollbackCleanup(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: terminal scrollback cleanup could not complete")
	}
}
