package main

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/CommandemAI/commandem/internal/terminals"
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
		for _, flag := range []string{"label", "origin", "lane", "request", "no-integration"} {
			if cmd.Flags().Changed(flag) {
				fmt.Fprintf(os.Stderr, "commandem: --%s applies only to shell-session create\n", flag)
				return 2
			}
		}
	}
	if action != "list" && action != "create" && action != "attach" && action != "close" && action != "close-all" {
		fmt.Fprintln(os.Stderr, "commandem: shell-session requires list, create, attach, close or close-all")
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
	if action == "close-all" {
		if len(args) != 0 || fleet {
			fmt.Fprintln(os.Stderr, "commandem: close-all takes no project or --fleet")
			return 2
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Second)
		defer cancel()
		closed, retained, e := terminals.Default().CloseAll(ctx)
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
	manager := terminals.Default()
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
