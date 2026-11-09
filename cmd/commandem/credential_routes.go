package main

import (
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/credentialroute"
	"github.com/spf13/cobra"
	"os"
	"time"
)

func cmdCredentialRoutes(cmd *cobra.Command, args []string) int {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintln(os.Stderr, "commandem: credential route management is an owner action")
		return 1
	}
	fail := func(err error) int { fmt.Fprintln(os.Stderr, "commandem: credential route:", err); return 1 }
	s := credentialroute.Default()
	action := args[0]
	if action == "credential-list" {
		if len(args) != 1 {
			return 2
		}
		routes, e := s.List()
		if e != nil {
			return fail(e)
		}
		return emitJSON(routes)
	}
	if len(args) != 2 {
		return 2
	}
	name := args[1]
	switch action {
	case "credential-add":
		ref, _ := cmd.Flags().GetString("credential-ref")
		if e := s.Add(name, ref); e != nil {
			return fail(e)
		}
	case "credential-remove":
		if e := s.Remove(name); e != nil {
			return fail(e)
		}
	case "credential-grant", "credential-revoke", "credential-check":
		project, _ := cmd.Flags().GetString("for-project")
		if project == "" {
			return fail(fmt.Errorf("choose one exact --for-project name"))
		}
		p, code := resolveProject(project)
		if code != 0 {
			return code
		}
		if p.Name != project {
			return fail(fmt.Errorf("grant scope must be the exact registered project name"))
		}
		if action == "credential-check" {
			ctx, cancel := context.WithTimeout(cmd.Context(), 12*time.Second)
			defer cancel()
			result, e := s.Check(ctx, name, p.Name, p.WorkingDir)
			if c := emitJSON(result); c != 0 {
				return c
			}
			if e != nil {
				fmt.Fprintln(os.Stderr, "commandem: credential access denied or unavailable; values and reader diagnostics withheld")
				return 1
			}
			return 0
		}
		if e := s.Grant(name, p.Name, p.WorkingDir, action == "credential-grant"); e != nil {
			return fail(e)
		}
	default:
		return 2
	}
	return emitJSON(map[string]any{"name": name, "action": action, "changed": true})
}
