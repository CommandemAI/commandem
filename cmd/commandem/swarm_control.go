package main

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/steer"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/spf13/cobra"
)

// Live controls reuse the run-boundary brakes and stores. In particular, a
// worker kill must never signal the launcher PID shared by its siblings.
func init() {
	swarmActions["stop"] = swarmAction{run: swarmStop, usage: "swarm stop <swarm> [--json]"}
	swarmActions["kill"] = swarmAction{run: swarmKill, usage: "swarm kill <swarm> --worker W [--json]"}
	swarmActions["remove"] = swarmAction{run: swarmRemove, usage: "swarm remove <swarm> --worker W [--json]"}
	swarmActions["steer"] = swarmAction{run: swarmSteer, selfGated: true, usage: "swarm steer <swarm> [--worker W] <message> [--yes] [--json]"}
	swarmActions["budget"] = swarmAction{run: swarmBudget, selfGated: true, usage: "swarm budget <swarm> [--worker W] [--max-budget-usd X] [--max-turns N] [--yes] [--json]"}
	swarmActions["add"] = swarmAction{run: swarmAdd, selfGated: true, usage: "swarm add <swarm> <project> <task> [--verify CMD] [--yes] [--json]"}
}

func swarmControlResult(cmd *cobra.Command, action string, value any, message string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return swarmJSON(cmd, action, value)
	}
	fmt.Fprintln(cmd.OutOrStdout(), message)
	return 0
}

func swarmControlConfirm(cmd *cobra.Command, message string) error {
	yes, _ := cmd.Flags().GetBool("yes")
	if yes {
		return nil
	}
	if !stdinIsInteractive() {
		return fmt.Errorf("%s requires confirmation; pass --yes in non-interactive mode", message)
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "commandem: %s? [y/N] ", message)
	if !confirmYes() {
		return errors.New("swarm control aborted")
	}
	return nil
}

func swarmStop(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		return swarmUsage(cmd, "stop")
	}
	st, err := agents.LoadStore()
	if err != nil {
		return swarmError(cmd, err)
	}
	s, killed, err := killSwarmMembers(st, args[0], time.Now().UTC())
	if err != nil {
		return swarmError(cmd, err)
	}
	remote := []string{}
	for _, w := range s.Workers {
		if swarmControlRemote(w) && w.State == swarm.WorkerLaunched {
			remote = append(remote, w.Surface+":"+w.RunID)
		}
	}
	if len(remote) > 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: remote members not stopped: %s; use commandem kill --run <node>:<id>.\n", strings.Join(remote, ", "))
	}
	return swarmControlResult(cmd, "stop", struct {
		ID     string   `json:"id"`
		Killed int      `json:"killed"`
		Remote []string `json:"remote"`
	}{s.ID, killed, remote}, fmt.Sprintf("commandem: swarm %s: stop requested; killed %d run(s). Workers halt at their next turn boundary.", s.ID, killed))
}

func swarmControlRemote(w swarm.Worker) bool { return w.Surface != "" && w.Surface != "local" }

func swarmKill(cmd *cobra.Command, args []string) int {
	wid, _ := cmd.Flags().GetString("worker")
	if len(args) != 1 || wid == "" {
		return swarmUsage(cmd, "kill")
	}
	s, err := swarm.Open().Resolve(args[0])
	if err != nil {
		return swarmError(cmd, err)
	}
	w := s.Worker(wid)
	if w == nil {
		return swarmError(cmd, fmt.Errorf("%w: %s", swarm.ErrNoWorker, wid))
	}
	if w.State != swarm.WorkerLaunched || w.RunID == "" {
		return swarmError(cmd, fmt.Errorf("worker %s has no launched run", wid))
	}
	if swarmControlRemote(*w) {
		return swarmError(cmd, fmt.Errorf("worker %s is remote; use commandem kill --run %s:%s", wid, w.Surface, w.RunID))
	}
	st, err := agents.LoadStore()
	if err != nil {
		return swarmError(cmd, err)
	}
	r := st.GetRun(w.RunID)
	if r == nil {
		return swarmError(cmd, fmt.Errorf("worker %s run %s is unavailable", wid, w.RunID))
	}
	if !killInFlight(r.Phase) {
		return swarmError(cmd, fmt.Errorf("worker %s run is terminal or not in flight (%s)", wid, r.Phase))
	}
	// Same targeted marking as kill --run, without signaling the shared PID.
	now := time.Now().UTC()
	r.Phase, r.Err, r.EndedAt = agents.Killed, "killed via commandem swarm kill", now
	if err := st.PutRun(r); err != nil {
		return swarmError(cmd, fmt.Errorf("persist kill of %s: %w", r.RunID, err))
	}
	if err := swarm.Open().Update(s.ID, func(s *swarm.Swarm) error {
		s.AppendEvent(swarm.Event{At: now, Kind: swarm.EventWorkerKilled, Worker: wid, Actor: "owner"})
		return nil
	}); err != nil {
		return swarmError(cmd, fmt.Errorf("worker killed but event not recorded: %w", err))
	}
	return swarmControlResult(cmd, "kill", map[string]string{"id": s.ID, "worker": wid, "run_id": r.RunID}, fmt.Sprintf("commandem: worker %s killed; halts at its next turn boundary.", wid))
}

// Select from the roster, never all runs in a project. Missing/terminal runs
// are not live targets; an explicit worker selector must resolve to live work.
func swarmControlLive(s *swarm.Swarm, st *agents.Store, wid string) ([]swarm.Worker, error) {
	if wid != "" && s.Worker(wid) == nil {
		return nil, fmt.Errorf("%w: %s", swarm.ErrNoWorker, wid)
	}
	workers := []swarm.Worker{}
	for _, w := range s.Workers {
		if (wid != "" && w.ID != wid) || w.State != swarm.WorkerLaunched || w.RunID == "" {
			continue
		}
		if swarmControlRemote(w) {
			return nil, fmt.Errorf("worker %s is remote; live controls on fleet nodes are not supported here", w.ID)
		}
		r := st.GetRun(w.RunID)
		if r != nil && r.Phase != agents.Done && r.Phase != agents.Failed && r.Phase != agents.Killed {
			workers = append(workers, w)
		}
	}
	if wid != "" && len(workers) == 0 {
		return nil, fmt.Errorf("worker %s has no live launched run", wid)
	}
	return workers, nil
}

func swarmSteer(cmd *cobra.Command, args []string) int {
	if len(args) != 2 || strings.TrimSpace(args[1]) == "" {
		return swarmUsage(cmd, "steer")
	}
	s, err := swarm.Open().Resolve(args[0])
	if err != nil {
		return swarmError(cmd, err)
	}
	st, err := agents.LoadStore()
	if err != nil {
		return swarmError(cmd, err)
	}
	wid, _ := cmd.Flags().GetString("worker")
	workers, err := swarmControlLive(s, st, wid)
	if err != nil {
		return swarmError(cmd, err)
	}
	if len(workers) == 0 {
		return swarmError(cmd, errors.New("swarm has no live workers to steer"))
	}
	if len(workers) > 1 {
		if err := swarmControlConfirm(cmd, fmt.Sprintf("steer %d live workers", len(workers))); err != nil {
			return swarmError(cmd, err)
		}
	}
	for _, w := range workers {
		now := time.Now().UTC()
		if err := steer.Write(steer.Record{ID: swarm.NewID(), Project: w.Project, RunID: w.RunID, Message: args[1], CreatedAt: now}); err != nil {
			return swarmError(cmd, fmt.Errorf("steer worker %s: %w", w.ID, err))
		}
		if err := swarm.Open().Update(s.ID, func(s *swarm.Swarm) error {
			s.AppendEvent(swarm.Event{At: now, Kind: swarm.EventSteered, Worker: w.ID, Actor: "owner", Detail: "run-scoped operator note staged"})
			return nil
		}); err != nil {
			return swarmError(cmd, fmt.Errorf("note staged for %s but event not recorded: %w", w.ID, err))
		}
	}
	return swarmControlResult(cmd, "steer", map[string]any{"id": s.ID, "staged": len(workers)}, fmt.Sprintf("commandem: staged run-scoped notes for %d worker(s); delivered at the next turn, expires in 2h.", len(workers)))
}

func swarmBudget(cmd *cobra.Command, args []string) int {
	budgetSet, turnsSet := cmd.Flags().Changed("max-budget-usd"), cmd.Flags().Changed("max-turns")
	budget, _ := cmd.Flags().GetFloat64("max-budget-usd")
	turns, _ := cmd.Flags().GetInt("max-turns")
	if len(args) != 1 || (!budgetSet && !turnsSet) {
		return swarmUsage(cmd, "budget")
	}
	// Overrides use zero to mean unchanged, so accepting zero as a new cap
	// would claim a change the worker cannot receive.
	if (budgetSet && (budget <= 0 || math.IsNaN(budget) || math.IsInf(budget, 0))) || (turnsSet && turns <= 0) {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: swarm budget caps must be positive and finite")
		return 2
	}
	s, err := swarm.Open().Resolve(args[0])
	if err != nil {
		return swarmError(cmd, err)
	}
	// A worker never runs past the caps it was launched with: autopilot pins
	// them in memory because the override file is agent-writable. Refuse such
	// a raise here, with the reason, instead of writing an override the
	// worker would clamp. Records from before authorized_caps fall back to
	// the swarm caps.
	auth := s.Caps
	if s.AuthorizedCaps != nil {
		auth = *s.AuthorizedCaps
	}
	if (budgetSet && auth.MaxBudgetUSD > 0 && budget > auth.MaxBudgetUSD) || (turnsSet && auth.MaxTurns > 0 && turns > auth.MaxTurns) {
		return swarmError(cmd, fmt.Errorf("swarm budget: above the caps this swarm was authorized with (max_turns %d, max_budget_usd %g); a running worker never exceeds its launch caps, so relaunch with higher caps", auth.MaxTurns, auth.MaxBudgetUSD))
	}
	st, err := agents.LoadStore()
	if err != nil {
		return swarmError(cmd, err)
	}
	wid, _ := cmd.Flags().GetString("worker")
	workers, err := swarmControlLive(s, st, wid)
	if err != nil {
		return swarmError(cmd, err)
	}
	type capChange struct {
		worker        swarm.Worker
		before, after agents.CapsOverride
	}
	changes := []capChange{}
	raise := false
	change := func(old agents.CapsOverride) agents.CapsOverride {
		next := old
		if budgetSet {
			next.MaxBudgetUSD = budget
			// A zero budget means no cap: setting one restricts spend.
			raise = raise || (old.MaxBudgetUSD > 0 && budget > old.MaxBudgetUSD)
		}
		if turnsSet {
			next.MaxTurns = turns
			// A zero turn cap means the loop default, which this verb cannot
			// see: treat any value as a possible raise and confirm.
			raise = raise || old.MaxTurns == 0 || turns > old.MaxTurns
		}
		next.Actor, next.UpdatedAt = "owner", time.Now().UTC()
		return next
	}
	defaults := agents.CapsOverride{MaxTurns: s.Caps.MaxTurns, MaxBudgetUSD: s.Caps.MaxBudgetUSD}
	for _, w := range workers {
		old := defaults
		o, ok, err := agents.ReadCapsOverride(w.RunID)
		if err != nil {
			return swarmError(cmd, err)
		}
		if ok {
			if o.MaxTurns > 0 {
				old.MaxTurns = o.MaxTurns
			}
			if o.MaxBudgetUSD > 0 {
				old.MaxBudgetUSD = o.MaxBudgetUSD
			}
		}
		changes = append(changes, capChange{w, old, change(old)})
	}
	nextDefaults := defaults
	if wid == "" {
		nextDefaults = change(defaults)
	}
	// All targets have been checked before any override or event is written.
	if raise {
		if err := swarmControlConfirm(cmd, "raise swarm worker caps"); err != nil {
			return swarmError(cmd, err)
		}
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: raising swarm worker caps; applies at the next turn boundary. An in-flight turn can still overshoot.")
	}
	detail := func(label string, old, next agents.CapsOverride) string {
		parts := []string{label}
		if budgetSet {
			parts = append(parts, fmt.Sprintf("max_budget_usd %g -> %g", old.MaxBudgetUSD, next.MaxBudgetUSD))
		}
		if turnsSet {
			parts = append(parts, fmt.Sprintf("max_turns %d -> %d", old.MaxTurns, next.MaxTurns))
		}
		return strings.Join(parts, " ")
	}
	for _, c := range changes {
		if err := agents.WriteCapsOverride(c.worker.RunID, c.after); err != nil {
			return swarmError(cmd, fmt.Errorf("worker %s caps: %w", c.worker.ID, err))
		}
		if err := swarm.Open().Update(s.ID, func(s *swarm.Swarm) error {
			s.AppendEvent(swarm.Event{Kind: swarm.EventCapsChanged, Worker: c.worker.ID, Actor: "owner", Detail: detail(c.worker.ID, c.before, c.after)})
			return nil
		}); err != nil {
			return swarmError(cmd, fmt.Errorf("caps applied to %s but event not recorded: %w", c.worker.ID, err))
		}
	}
	if wid == "" {
		if err := swarm.Open().Update(s.ID, func(s *swarm.Swarm) error {
			if budgetSet {
				s.Caps.MaxBudgetUSD = nextDefaults.MaxBudgetUSD
			}
			if turnsSet {
				s.Caps.MaxTurns = nextDefaults.MaxTurns
			}
			s.AppendEvent(swarm.Event{Kind: swarm.EventCapsChanged, Actor: "owner", Detail: detail("pending workers", defaults, nextDefaults)})
			return nil
		}); err != nil {
			return swarmError(cmd, err)
		}
	}
	return swarmControlResult(cmd, "budget", map[string]any{"id": s.ID, "workers": len(changes), "pending_caps_updated": wid == "", "raised": raise}, "commandem: swarm caps updated; running workers apply them at the next turn boundary.")
}

func swarmControlCanAdd(s *swarm.Swarm, st *agents.Store) error {
	if s.StopRequested != nil {
		return swarm.ErrStopped
	}
	if s.Origin == swarm.OriginOrchestrate {
		return errors.New("origin orchestrate does not pull added workers")
	}
	alive := swarmLauncherAlive(s)
	if !alive {
		return errors.New("swarm launcher is not alive; cannot launch added workers")
	}
	if status := swarm.Derive(s, runPhaseLookup(st), alive); status.Terminal() {
		return fmt.Errorf("swarm is terminal (%s); cannot add workers", status)
	}
	return nil
}

func swarmAdd(cmd *cobra.Command, args []string) int {
	if len(args) != 3 || strings.TrimSpace(args[2]) == "" {
		return swarmUsage(cmd, "add")
	}
	s, err := swarm.Open().Resolve(args[0])
	if err != nil {
		return swarmError(cmd, err)
	}
	st, err := agents.LoadStore()
	if err != nil {
		return swarmError(cmd, err)
	}
	if err := swarmControlCanAdd(s, st); err != nil {
		return swarmError(cmd, err)
	}
	cfg, code := resolveConfig(args[1])
	if cfg == nil {
		return code
	}
	if err := swarmControlConfirm(cmd, fmt.Sprintf("add worker for project %s", cfg.Name)); err != nil {
		return swarmError(cmd, err)
	}
	verify, _ := cmd.Flags().GetString("verify")
	var added swarm.Worker
	if err := swarm.Open().Update(s.ID, func(s *swarm.Swarm) error {
		// Confirmation may take time. Recheck lifecycle under the roster lock.
		fresh, err := agents.LoadStore()
		if err != nil {
			return err
		}
		if err := swarmControlCanAdd(s, fresh); err != nil {
			return err
		}
		if !cmd.Flags().Changed("verify") {
			verify = s.Verify
		}
		added, err = s.AddWorker(swarm.Worker{Project: cfg.Name, Task: args[2], Verify: verify}, "owner", time.Now().UTC())
		return err
	}); err != nil {
		return swarmError(cmd, err)
	}
	return swarmControlResult(cmd, "add", added, fmt.Sprintf("commandem: added pending worker %s for %s.", added.ID, added.Project))
}

func swarmRemove(cmd *cobra.Command, args []string) int {
	wid, _ := cmd.Flags().GetString("worker")
	if len(args) != 1 || wid == "" {
		return swarmUsage(cmd, "remove")
	}
	s, err := swarm.Open().Resolve(args[0])
	if err != nil {
		return swarmError(cmd, err)
	}
	if err := swarm.Open().Update(s.ID, func(s *swarm.Swarm) error {
		return s.RemoveWorker(wid, "owner", time.Now().UTC())
	}); err != nil {
		if errors.Is(err, swarm.ErrNotPending) {
			err = fmt.Errorf("use swarm kill for a launched worker: %w", err)
		}
		return swarmError(cmd, err)
	}
	return swarmControlResult(cmd, "remove", map[string]string{"id": s.ID, "worker": wid}, fmt.Sprintf("commandem: removed pending worker %s.", wid))
}
