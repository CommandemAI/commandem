package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/spf13/cobra"
)

// satProposal is one candidate unit of roadmap work sized into the saturation
// batch. Package-scoped so the JSON and text paths share it.
type satProposal struct {
	Project string  `json:"project"`
	Mission string  `json:"mission"`
	Status  string  `json:"status"`
	Task    string  `json:"task"`
	EstCost float64 `json:"est_cost_usd"`
}

// cmdSaturate is the quota-maximizing worker (owner: "a feature for workers
// like trying to queue up a roadmap that could get them to use more of their
// weekly limits"). It turns UNUSED weekly Claude allowance into a reviewable
// batch of roadmap-derived agent work: read the remaining headroom, walk the
// cross-project roadmap (now before next), and propose tasks sized to the
// headroom. Guardrails-first, exactly like `enqueue`: DRY-RUN by default
// (proposes, spends + stages NOTHING) and `--stage` only ENQUEUES plan-only
// AgentRuns -- nothing executes until you start `commandem runner`. It is the
// INVERSE of a budget CAP: it fills the allowance you already pay for.
//
// Honest limitation (surfaced in the output): on a flat subscription there is
// no dollar-quota API, so sizing is a transparent HEURISTIC over the weekly
// headroom signal, not an invoice.
// saturationPlan is the fully computed dry-run proposal batch: headroom, the
// ordered now/next candidates, and the headroom-sized selection. Pure (no
// staging, no spend), so the verb, the --json path, and the MCP tool share it.
type saturationPlan struct {
	HeadroomPct int
	HeadroomSrc string
	RunsPerWeek int
	Fit         int
	Ordered     []satProposal
	Chosen      []satProposal
	Capped      string
	TotalCost   float64
}

// computeSaturation reads the weekly headroom, walks the cross-project roadmap
// (now before next), and sizes a proposal batch to the headroom (capped by -n
// and by available missions). Read-only: it proposes, it never stages or spends.
func computeSaturation(group, tag string, limit, runsPerWeek int, avgCost float64) (saturationPlan, error) {
	headroomPct, headroomSrc := weeklyHeadroom()

	projs, err := candidateProjects(group, tag)
	if err != nil {
		return saturationPlan{}, err
	}

	// now-missions first (highest priority), then next-missions. done/later are
	// excluded: a saturating worker advances CURRENT work, it does not
	// resurrect finished missions or pull in speculative ones.
	var nows, nexts []satProposal
	for _, p := range projs {
		missions := p.Missions
		// The registry entry may not carry the roadmap; the in-repo manifest is
		// the source of truth. Backfill from it when the entry has none.
		if len(missions) == 0 && p.WorkingDir != "" {
			if m, err := registry.LoadManifest(p.WorkingDir); err == nil {
				missions = m.Missions
			}
		}
		for _, mission := range missions {
			pr := satProposal{Project: p.Name, Mission: mission.Title, Status: mission.Status, EstCost: avgCost}
			pr.Task = fmt.Sprintf(
				"Advance the roadmap Mission %q. Make concrete, verifiable progress toward it. "+
					"When you complete or materially advance it, update the roadmap via `commandem roadmap`. "+
					"If the Mission is already done or cannot be advanced honestly, say so and stop.",
				mission.Title)
			switch mission.Status {
			case "now":
				nows = append(nows, pr)
			case "next":
				nexts = append(nexts, pr)
			}
		}
	}
	ordered := append(nows, nexts...)

	// Size the batch to the headroom, capped by -n and by missions available.
	fit := headroomToRuns(headroomPct, runsPerWeek)
	target := fit
	capped := "sized to headroom"
	if limit > 0 && limit < target {
		target = limit
		capped = "limited by -n"
	}
	if target > len(ordered) {
		target = len(ordered)
		capped = "limited by available now/next Missions"
	}
	if target < 0 {
		target = 0
	}
	chosen := ordered[:target]

	totalCost := 0.0
	for _, c := range chosen {
		totalCost += c.EstCost
	}
	return saturationPlan{
		HeadroomPct: headroomPct, HeadroomSrc: headroomSrc, RunsPerWeek: runsPerWeek,
		Fit: fit, Ordered: ordered, Chosen: chosen, Capped: capped, TotalCost: totalCost,
	}, nil
}

// saturationPayload is the --json/MCP shape of a computed plan. `staged` is 0
// unless the caller staged the proposals (the MCP tool never does -- it is
// read-only).
func saturationPayload(plan saturationPlan, staged int) map[string]any {
	return map[string]any{
		"schema_version": 1,
		"headroom_pct":   plan.HeadroomPct,
		"headroom_src":   plan.HeadroomSrc,
		"runs_per_week":  plan.RunsPerWeek,
		"fit_runs":       plan.Fit,
		"proposed":       plan.Chosen,
		"count":          len(plan.Chosen),
		"est_total_usd":  plan.TotalCost,
		"staged":         staged,
		"note":           "sizing is a heuristic over the weekly headroom signal, not an invoice",
	}
}

func cmdSaturate(cmd *cobra.Command, args []string) int {
	stage, _ := cmd.Flags().GetBool("stage")
	jsonOut, _ := cmd.Flags().GetBool("json")
	limit, _ := cmd.Flags().GetInt("n")
	group, _ := cmd.Flags().GetString("group")
	tag, _ := cmd.Flags().GetString("tag")
	avgCost, _ := cmd.Flags().GetFloat64("avg-cost")
	runsPerWeek, _ := cmd.Flags().GetInt("runs-per-week")
	force, _ := cmd.Flags().GetBool("force")

	plan, err := computeSaturation(group, tag, limit, runsPerWeek, avgCost)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	ordered, chosen := plan.Ordered, plan.Chosen

	if jsonOut {
		staged := 0
		if stage {
			staged = stageProposals(chosen, force)
		}
		b, _ := json.MarshalIndent(saturationPayload(plan, staged), "", "  ")
		fmt.Println(string(b))
		return 0
	}

	fmt.Printf("Weekly headroom: %d%% (%s)\n", plan.HeadroomPct, plan.HeadroomSrc)
	if len(ordered) == 0 {
		fmt.Println("No now/next roadmap Missions across the candidate projects -- nothing to saturate.")
		fmt.Println("Add roadmap work with `commandem roadmap <project> --add ... --status next`.")
		return 0
	}
	fmt.Printf("Proposing %d of %d available now/next Missions (~%d runs fit the headroom; %s)\n",
		len(chosen), len(ordered), plan.Fit, plan.Capped)
	fmt.Println()
	for i, c := range chosen {
		fmt.Printf("  %2d. [%s] %-24s %s (~$%.2f)\n", i+1, c.Status, c.Project, c.Mission, c.EstCost)
	}
	fmt.Printf("\nEstimated batch cost: ~$%.2f (assumes $%.2f/run; a flat-plan heuristic, not an invoice).\n", plan.TotalCost, avgCost)

	if !stage {
		fmt.Println("\nDRY-RUN. Nothing staged, nothing spent. Re-run with --stage to enqueue these")
		fmt.Println("plan-only (they run only when you start `commandem runner`).")
		return 0
	}

	n := stageProposals(chosen, force)
	fmt.Printf("\nStaged %d plan-only task(s). Review with `commandem queue`; run with `commandem runner`.\n", n)
	return 0
}

// stageProposals enqueues each proposal as a plan-only queued AgentRun (the
// SAME safe path as `commandem enqueue`: durable state, executes nothing).
// Returns how many were staged.
func stageProposals(chosen []satProposal, force bool) int {
	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 0
	}
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}
	staged := 0
	for _, p := range chosen {
		if err := checkHealthy(p.Project, force); err != nil {
			fmt.Fprintf(os.Stderr, "commandem:   skip %s: %v\n", p.Project, err)
			continue
		}
		r := &agents.AgentRun{
			RunID:      agents.NewRunID(),
			Project:    p.Project,
			Task:       p.Task,
			Mode:       "plan",
			Phase:      agents.Queued,
			Unattended: true,
			EnqueuedAt: time.Now().UTC(),
		}
		if err := store.PutRun(r); err != nil {
			fmt.Fprintf(os.Stderr, "commandem:   skip %s: %v\n", p.Project, err)
			continue
		}
		staged++
	}
	return staged
}

// weeklyHeadroom returns remaining weekly Claude allowance as a percent (0-100)
// and its source. Prefers the exact statusLine harvest (ground truth when
// fresh); falls back to the headless weekly traffic light; else assumes a
// conservative mid headroom and says so.
func weeklyHeadroom() (int, string) {
	if u := loadClaudeRealUsage(); u != nil && u.SevenDay != nil {
		rem := 100 - int(u.SevenDay.UsedPercentage)
		if rem < 0 {
			rem = 0
		}
		if rem > 100 {
			rem = 100
		}
		return rem, "exact (statusLine harvest)"
	}
	switch weeklyLightStatus() {
	case "rejected":
		return 0, "weekly traffic light (limit reached)"
	case "allowed_warning":
		return 15, "weekly traffic light (approaching limit)"
	case "allowed":
		return 70, "weekly traffic light (allowed)"
	}
	return 50, "no telemetry -- assuming mid headroom (run a chat/agent or `commandem statusline` to refresh)"
}

// weeklyLightStatus is the headless three-state weekly rate-limit signal
// (allowed / allowed_warning / rejected), from the same rate_limit_events the
// Usage traffic light reads. "" when no weekly event has been observed. A
// window that already rolled (Stale) is treated as fresh headroom.
func weeklyLightStatus() string {
	w, ok := agents.LatestWindows()["seven_day"]
	if !ok || w.Stale {
		return ""
	}
	return w.Status
}

// headroomToRuns maps a headroom percentage to a target run count under a
// transparent, tunable assumption of runs-per-full-week.
func headroomToRuns(pct, runsPerWeek int) int {
	n := (pct * runsPerWeek) / 100
	if n < 0 {
		return 0
	}
	return n
}

// candidateProjects returns the registered projects to draw roadmap work from,
// optionally filtered by --group/--tag (reusing the shared resolver).
func candidateProjects(group, tag string) ([]registry.ProjectConfig, error) {
	all, err := registry.Load()
	if err != nil {
		return nil, err
	}
	if group == "" && tag == "" {
		sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
		return all, nil
	}
	set, err := projectsMatchingTagGroup(tag, group)
	if err != nil {
		return nil, err
	}
	var out []registry.ProjectConfig
	for _, p := range all {
		if set[p.Name] {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
