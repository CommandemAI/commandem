package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/credentialroute"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// parseSpan reads "90m", "1h", "36h" or "7d" (days) into a duration.
func parseSpan(v string) (time.Duration, error) {
	if strings.HasSuffix(v, "d") {
		n, e := strconv.Atoi(strings.TrimSuffix(v, "d"))
		if e != nil || n <= 0 || n > 3650 {
			return 0, fmt.Errorf("use a duration such as 1h, 90m or 7d")
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, e := time.ParseDuration(v)
	if e != nil || d <= 0 {
		return 0, fmt.Errorf("use a duration such as 1h, 90m or 7d")
	}
	return d, nil
}

// presenceAvailable is the helper self-check; tests replace it.
var presenceAvailable = credentialroute.PresenceAvailable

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
	if action == "credential-capabilities" {
		if len(args) != 1 {
			return 2
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
		defer cancel()
		available := presenceAvailable(ctx) == nil
		reason := ""
		if !available {
			reason = "presence_helper_unavailable"
		}
		return emitJSON(map[string]any{"presence": map[string]any{"available": available, "reason": reason}})
	}
	if action == "credential-audit" {
		if len(args) != 1 {
			return 2
		}
		var since time.Time
		if v, _ := cmd.Flags().GetString("since"); v != "" {
			if d, e := parseSpan(v); e == nil {
				since = time.Now().Add(-d)
			} else if t, e2 := time.Parse(time.RFC3339, v); e2 == nil {
				since = t
			} else if t, e3 := time.Parse("2006-01-02", v); e3 == nil {
				since = t
			} else {
				return fail(fmt.Errorf("--since takes a duration such as 24h or 7d, or a date such as 2026-11-19"))
			}
		}
		reads, e := s.Audit(since)
		if e != nil {
			return fail(e)
		}
		if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
			return emitJSON(map[string]any{"reads": reads})
		}
		for _, r := range reads {
			agent := r.Agent
			if agent == "" {
				agent = "owner"
			}
			fmt.Printf("%s  %s  project=%s  agent=%s  %s (%s)\n", r.At.Local().Format("2006-01-02 15:04:05"), r.Name, r.Project, agent, r.Outcome, r.Reason)
		}
		if len(reads) == 0 {
			fmt.Println("No credential reads recorded.")
		}
		return 0
	}
	if len(args) != 2 {
		return 2
	}
	name := args[1]
	switch action {
	case "credential-add":
		ref, _ := cmd.Flags().GetString("credential-ref")
		presence, _ := cmd.Flags().GetString("presence")
		if presence != "" && presence != credentialroute.PresenceNeeded {
			return fail(fmt.Errorf("--presence takes only \"required\""))
		}
		if presence != "" {
			ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
			defer cancel()
			if presenceAvailable(ctx) != nil {
				return fail(fmt.Errorf("presence_helper_unavailable: Touch ID per read is not available here (the Keychain helper is missing, or this build is not signed to store protected items); nothing was saved"))
			}
		}
		if e := s.AddRoute(name, ref, presence); e != nil {
			return fail(e)
		}
	case "credential-store":
		// Writes the value of a presence-required Keychain reference through
		// the Touch ID helper. The value comes from stdin, never argv.
		routes, e := s.List()
		if e != nil {
			return fail(e)
		}
		var route *credentialroute.Route
		for i := range routes {
			if routes[i].Name == name {
				route = &routes[i]
			}
		}
		if route == nil || route.Presence != credentialroute.PresenceNeeded {
			return fail(fmt.Errorf("credential-store works only for a reference added with --presence required"))
		}
		var in io.Reader = os.Stdin
		if term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Fprint(os.Stderr, "Credential value (hidden): ")
			b, e := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			if e != nil {
				return fail(fmt.Errorf("could not read the value"))
			}
			in = strings.NewReader(string(b))
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
		defer cancel()
		if e := credentialroute.StorePresence(ctx, route.Reference, in); e != nil {
			return fail(e)
		}
		return emitJSON(map[string]any{"name": name, "action": action, "changed": true})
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
		agents, _ := cmd.Flags().GetStringSlice("agent")
		runID, _ := cmd.Flags().GetString("for-run")
		if action == "credential-check" {
			if len(agents) > 1 {
				return fail(fmt.Errorf("check as one agent at a time"))
			}
			agent := ""
			if len(agents) == 1 {
				agent = agents[0]
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 100*time.Second)
			defer cancel()
			result, e := s.WithCredentialFor(ctx, credentialroute.Request{Name: name, Project: p.Name, Root: p.WorkingDir, Agent: agent, RunID: runID}, nil)
			if c := emitJSON(result); c != 0 {
				return c
			}
			if e != nil {
				fmt.Fprintln(os.Stderr, "commandem: credential access denied or unavailable; values and reader diagnostics withheld")
				return 1
			}
			return 0
		}
		spec := credentialroute.GrantSpec{Project: p.Name, Root: p.WorkingDir, Agents: agents, RunID: runID}
		if v, _ := cmd.Flags().GetString("for"); v != "" {
			d, e := parseSpan(v)
			if e != nil {
				return fail(e)
			}
			spec.ExpiresAt = time.Now().Add(d)
		}
		if e := s.GrantWith(name, spec, action == "credential-grant"); e != nil {
			return fail(e)
		}
	default:
		return 2
	}
	return emitJSON(map[string]any{"name": name, "action": action, "changed": true})
}
