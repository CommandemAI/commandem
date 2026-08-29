package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/smartgroup"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

// cmdSmartgroup manages filter-defined "smart groups" (roadmap phase 148):
// named expressions over a project's snapshot fields (dirty, attention,
// tag:client, ahead>2, ...) that every shell renders as a sidebar section.
// Subcommands (registry-noun management, so positional per the CLI conventions):
//
//	smartgroup                 list rules (with live match counts)
//	smartgroup add <name> <expr>
//	smartgroup rm <name>
//	smartgroup test <expr>     evaluate an expression against live projects
func cmdSmartgroup(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")

	if len(args) == 0 {
		return smartgroupList(cmd, jsonOut)
	}
	switch args[0] {
	case "ls", "list":
		return smartgroupList(cmd, jsonOut)
	case "add":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, `commandem: smartgroup add <name> "<expr>"`)
			return 2
		}
		return smartgroupAdd(args[1], strings.Join(args[2:], " "))
	case "rm", "remove":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: smartgroup rm <name>")
			return 2
		}
		return smartgroupRemove(args[1])
	case "test":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, `commandem: smartgroup test "<expr>"`)
			return 2
		}
		return smartgroupTest(cmd, strings.Join(args[1:], " "), jsonOut)
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown smartgroup subcommand %q (ls|add|rm|test)\n", args[0])
		return 2
	}
}

func smartgroupAdd(name, expr string) int {
	cfg, err := smartgroup.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := cfg.Add(name, expr); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := smartgroup.Save(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: smart group %q = %s\n", name, expr)
	return 0
}

func smartgroupRemove(name string) int {
	cfg, err := smartgroup.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !cfg.Remove(name) {
		fmt.Fprintf(os.Stderr, "commandem: no smart group named %q\n", name)
		return 1
	}
	if err := smartgroup.Save(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: removed smart group %q\n", name)
	return 0
}

// factsFor computes the bucket + attention reason for a project -- the same
// Go-side rules every shell reads, so a smart group and the attention view
// can never disagree.
func factsFor(p project.Project) smartgroup.Facts {
	bucket := rules.Bucket(p)
	f := smartgroup.Facts{Bucket: bucket}
	if bucket == rules.BucketAttention {
		f.Reason = string(rules.AttentionReason(p))
	}
	return f
}

func smartgroupList(cmd *cobra.Command, jsonOut bool) int {
	cfg, err := smartgroup.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Live match counts require a snapshot; skip the fetch when there are no
	// rules (bare `smartgroup` on a fresh config is a cheap no-op).
	var projects []project.Project
	if len(cfg.Rules) > 0 {
		if snap, ferr := snapshot.Fetch(context.Background()); ferr == nil {
			projects = snap.Projects
		}
	}

	type ruleOut struct {
		Name    string   `json:"name"`
		Expr    string   `json:"expr"`
		Matches []string `json:"matches"`
	}
	outs := make([]ruleOut, 0, len(cfg.Rules))
	for _, r := range cfg.Rules {
		var matches []string
		for _, p := range projects {
			if ok, _ := smartgroup.Eval(r.Expr, &p, factsFor(p)); ok {
				matches = append(matches, p.Name)
			}
		}
		outs = append(outs, ruleOut{Name: r.Name, Expr: r.Expr, Matches: matches})
	}

	if jsonOut {
		return emitJSON(map[string]any{"smart_groups": outs, "count": len(outs)})
	}
	if len(outs) == 0 {
		fmt.Println("No smart groups yet.")
		fmt.Println(`Add one: commandem smartgroup add needs-me "attention and tag:client"`)
		fmt.Println("Predicates: dirty clean ahead behind attention active idle running error")
		fmt.Println("            has-open-prs review approvals stalled failing-checks passing-checks")
		fmt.Println("            tag:<name>  ahead>N  behind>N  dirty-files>N  open-prs>N")
		fmt.Println("Combine with: and / or / not")
		return 0
	}
	for _, o := range outs {
		fmt.Printf("%-20s %s\n", o.Name, o.Expr)
		if len(projects) > 0 {
			if len(o.Matches) == 0 {
				fmt.Printf("  (no matches)\n")
			} else {
				fmt.Printf("  %s\n", strings.Join(o.Matches, ", "))
			}
		}
	}
	return 0
}

func smartgroupTest(cmd *cobra.Command, expr string, jsonOut bool) int {
	if err := smartgroup.Valid(expr); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	snap, err := snapshot.Fetch(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	var matches []string
	for _, p := range snap.Projects {
		if ok, _ := smartgroup.Eval(expr, &p, factsFor(p)); ok {
			matches = append(matches, p.Name)
		}
	}
	if jsonOut {
		return emitJSON(map[string]any{"expr": expr, "matches": matches, "count": len(matches)})
	}
	fmt.Printf("%q matches %d project(s):\n", expr, len(matches))
	for _, m := range matches {
		fmt.Printf("  %s\n", m)
	}
	return 0
}
