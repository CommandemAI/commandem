package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/example-org/private-repo/internal/agents"
)

// cmdEnqueue records a cross-project agent task as a queued AgentRun.
// It NEVER spawns claude - it is pure durable state, the safe
// foundation of the 15b runtime. `polaris runner` (a later, opt-in
// verb) is what actually executes queued runs; until then this is a
// durable cross-project agent todo and nothing autonomous happens.
func cmdEnqueue(args []string) int {
	flagSet := flag.NewFlagSet("enqueue", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris enqueue [--mode M] [--model M] [--effort E] <pattern> <task...>")
		fmt.Fprintln(flagSet.Output(),
			"  Records a queued agent task. Does NOT run it - `polaris runner` does.")
		flagSet.PrintDefaults()
	}
	mode := flagSet.String("mode", "plan",
		"claude --mode the runner will use (plan|acceptEdits|dontAsk|bypassPermissions|default)")
	model := flagSet.String("model", "", "claude model (empty = default)")
	effort := flagSet.String("effort", "", "claude effort (low|medium|high; empty = default)")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if !agents.ValidModes[*mode] {
		fmt.Fprintf(os.Stderr,
			"polaris: invalid --mode %q (plan|acceptEdits|dontAsk|bypassPermissions|default).\n", *mode)
		return 2
	}
	rest := flagSet.Args()
	if len(rest) < 2 {
		fmt.Fprintln(os.Stderr, "polaris: usage: polaris enqueue [--mode M] <pattern> <task...>")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	task := strings.Join(rest[1:], " ")

	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	// Self-heal: a worker that crashed/was killed mid-run can't leave
	// a run wedged in-flight - reconcile before we read or mutate.
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "polaris: reconcile warning: %v\n", rerr)
	}
	r := &agents.AgentRun{
		RunID:      agents.NewRunID(),
		Project:    cfg.Name,
		Task:       task,
		Mode:       *mode,
		Model:      *model,
		Effort:     *effort,
		Phase:      agents.Queued,
		Unattended: true,
		EnqueuedAt: time.Now().UTC(),
	}
	if err := store.PutRun(r); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: enqueue failed: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: queued %s for %s (mode %s, run %s).\n",
		shorten(task, 60), cfg.Name, *mode, r.RunID)
	fmt.Println("polaris: inspect with `polaris queue`; nothing runs until `polaris runner`.")
	return 0
}

// cmdQueue lists every AgentRun across projects, grouped by phase
// (the aggregated review surface). Read-only.
func cmdQueue(args []string) int {
	flagSet := flag.NewFlagSet("queue", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris queue [--json]")
		flagSet.PrintDefaults()
	}
	jsonOut := flagSet.Bool("json", false, "machine-readable JSON")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	// Self-heal: a worker that crashed/was killed mid-run can't leave
	// a run wedged in-flight - reconcile before we read or mutate.
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "polaris: reconcile warning: %v\n", rerr)
	}
	runs := store.ListRuns()
	sort.Slice(runs, func(i, j int) bool {
		return runs[i].EnqueuedAt.Before(runs[j].EnqueuedAt)
	})

	if *jsonOut {
		out, err := json.MarshalIndent(runs, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
		return 0
	}
	if len(runs) == 0 {
		fmt.Println("polaris: no agent runs queued. `polaris enqueue <project> <task>` to add one.")
		return 0
	}
	// Group by phase, ordered queued -> in-flight -> terminal.
	order := []agents.Phase{
		agents.Queued, agents.Planning, agents.AwaitingApproval,
		agents.Executing, agents.Done, agents.Failed, agents.Killed,
	}
	byPhase := map[agents.Phase][]*agents.AgentRun{}
	for _, r := range runs {
		byPhase[r.Phase] = append(byPhase[r.Phase], r)
	}
	for _, ph := range order {
		group := byPhase[ph]
		if len(group) == 0 {
			continue
		}
		fmt.Printf("\n%s (%d)\n", strings.ToUpper(string(ph)), len(group))
		for _, r := range group {
			fmt.Printf("  %s  %-16s  %s\n",
				r.RunID, r.Project, shorten(r.Task, 70))
		}
	}
	return 0
}

// shorten trims s to n runes with an ellipsis, single-lined.
func shorten(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n-1]) + "…"
}
