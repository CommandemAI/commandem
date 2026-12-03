package main

// `commandem vm lease`: the fleet-wide lease on a Tart VM or simulator. The
// logic lives in internal/vmlease; this file only parses flags and prints.
//
// Exit codes: 0 ok, 1 failure (including a reap that could not stop a VM),
// 2 usage, 3 refused (held by a live other owner, or two leased VMs already
// running).

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/vmlease"
	"github.com/spf13/cobra"
)

const vmLeaseUsage = "usage: commandem vm lease <take|renew|release|ls|reap> [<vm>] [flags]"

func cmdVM(cmd *cobra.Command, args []string) int {
	if len(args) < 2 || args[0] != "lease" {
		fmt.Fprintln(os.Stderr, "commandem: "+vmLeaseUsage)
		return 2
	}
	env := vmlease.NewEnv(support.Dir())
	jsonOut, _ := cmd.Flags().GetBool("json")
	dry, _ := cmd.Flags().GetBool("dry-run")
	env.DryRun = dry
	sub, rest := args[1], args[2:]

	owner, _ := cmd.Flags().GetString("owner")
	session := strings.TrimSpace(os.Getenv("COMMANDEM_SESSION_ID"))
	if strings.TrimSpace(owner) == "" {
		owner = session
	}
	needVM := func() (string, bool) {
		if len(rest) != 1 {
			fmt.Fprintf(os.Stderr, "commandem: vm lease %s needs one VM name.\n%s\n", sub, "commandem: "+vmLeaseUsage)
			return "", false
		}
		return rest[0], true
	}
	needOwner := func() bool {
		if strings.TrimSpace(owner) == "" {
			fmt.Fprintln(os.Stderr, "commandem: vm lease needs --owner <lane> (or COMMANDEM_SESSION_ID).")
			return false
		}
		return true
	}
	ttl, _ := cmd.Flags().GetDuration("ttl")

	switch sub {
	case "take":
		name, ok := needVM()
		if !ok || !needOwner() {
			return 2
		}
		kind, _ := cmd.Flags().GetString("kind")
		project, _ := cmd.Flags().GetString("for-project")
		purpose, _ := cmd.Flags().GetString("purpose")
		pid, _ := cmd.Flags().GetInt("pid")
		l, err := env.Take(vmlease.TakeInput{Name: name, Kind: kind, Owner: owner, Session: session,
			Project: project, Purpose: purpose, PID: pid, TTL: ttl})
		if err != nil {
			return leaseErr(err)
		}
		return printLease("take", l, dry, jsonOut)
	case "renew":
		name, ok := needVM()
		if !ok || !needOwner() {
			return 2
		}
		l, err := env.Renew(name, owner, ttl)
		if err != nil {
			return leaseErr(err)
		}
		return printLease("renew", l, dry, jsonOut)
	case "release":
		name, ok := needVM()
		if !ok || !needOwner() {
			return 2
		}
		force, _ := cmd.Flags().GetBool("force")
		if err := env.Release(name, owner, force); err != nil {
			return leaseErr(err)
		}
		if jsonOut {
			return emitJSON(map[string]any{"release": map[string]any{"name": name, "dry_run": dry}})
		}
		fmt.Printf("commandem: %sreleased lease on %s\n", dryPrefix(dry), name)
		return 0
	case "ls":
		rows, err := env.List()
		if err != nil {
			return leaseErr(err)
		}
		if jsonOut {
			if rows == nil {
				rows = []vmlease.Row{}
			}
			return emitJSON(map[string]any{"leases": rows})
		}
		if len(rows) == 0 {
			fmt.Println("commandem: no leases and no running VMs.")
			return 0
		}
		for _, r := range rows {
			who := r.Owner
			if who == "" {
				who = "-"
			}
			run := ""
			if r.Running {
				run = " running"
			}
			extra := ""
			if r.RunnerOwner != "" {
				extra = fmt.Sprintf(" runner=%s", r.RunnerOwner)
				if r.RunnerLabel != "" {
					extra += "(" + r.RunnerLabel + ")"
				}
			}
			fmt.Printf("%-28s %-11s %-9s%s owner=%s project=%s purpose=%q expires=%s%s\n",
				r.Name, r.State, r.Kind, run, who, orDash(r.Project), r.Purpose, orDash(r.Expires), extra)
		}
		return 0
	case "reap":
		apply, _ := cmd.Flags().GetBool("apply")
		res, err := env.Reap(apply)
		if res != nil {
			if jsonOut {
				emitJSON(map[string]any{"reap": res})
			} else {
				printReap(res)
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown vm lease action %q (take|renew|release|ls|reap).\n", sub)
		return 2
	}
}

func printReap(res *vmlease.ReapResult) {
	mode := "dry run (pass --apply to act)"
	if res.Applied {
		mode = "applied"
	}
	fmt.Printf("commandem: vm lease reap, %s: %d lease(s)\n", mode, len(res.Reaped))
	for _, it := range res.Reaped {
		d := ""
		if it.Detail != "" {
			d = " (" + it.Detail + ")"
		}
		fmt.Printf("  %-28s %-11s owner=%s -> %s%s\n", it.Name, it.Reason, it.Owner, it.Action, d)
	}
	for _, r := range res.Untouched {
		fmt.Printf("  not touched: %s is running with no lease (runner owner: %s)\n", r.Name, orDash(r.RunnerOwner))
	}
}

func printLease(action string, l *vmlease.Lease, dry, jsonOut bool) int {
	if jsonOut {
		return emitJSON(map[string]any{"lease": l, "action": action, "dry_run": dry})
	}
	fmt.Printf("commandem: %s%s lease on %s for %s until %s\n", dryPrefix(dry), action, l.Name, l.Owner,
		l.Expires.Local().Format(time.RFC3339))
	return 0
}

func dryPrefix(dry bool) string {
	if dry {
		return "dry run: would have "
	}
	return ""
}

func leaseErr(err error) int {
	fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
	if errors.Is(err, vmlease.ErrHeld) || errors.Is(err, vmlease.ErrCap) {
		return 3
	}
	return 1
}
