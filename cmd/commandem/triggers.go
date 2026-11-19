package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/automations"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/triggers"
)

// cmdTriggers is commandem's declarative reaction layer (internal/triggers): rules
// that fire a commandem action when a project ENTERS attention. It is dry-run by
// default (lists rules + what WOULD fire right now); `--watch` is the
// user-started loop that actually dispatches actions on attention-entry
// transitions. Actions are a closed set -- notify, slack, or enqueue a PLAN-ONLY
// task -- so a trigger can get your attention or stage work for review, but
// never executes code on its own (guardrails before autonomy; never
// status-triggered execution).
func cmdTriggers(cmd *cobra.Command, _ []string) int {
	watch, _ := cmd.Flags().GetBool("watch")
	initFile, _ := cmd.Flags().GetBool("init")
	force, _ := cmd.Flags().GetBool("force")
	jsonOut, _ := cmd.Flags().GetBool("json")
	interval, _ := cmd.Flags().GetDuration("interval")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")

	if uninstall {
		if err := launchd.AutomationsUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: automations uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("commandem: automation watcher removed; rules remain configured and paused.")
		return 0
	}

	if initFile {
		p, err := triggers.ScaffoldExample(force)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Printf("commandem: wrote example triggers to %s\n", p)
		fmt.Println("commandem: edit it, then `commandem triggers` to preview or `--watch` to arm.")
		return 0
	}

	cfg, err := triggers.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	catchAll := cfg.CatchAllNotifyWarnings()
	if catchAll == nil {
		catchAll = []string{}
	}
	for _, w := range catchAll {
		fmt.Fprintf(os.Stderr, "commandem: warning: %s\n", w)
	}
	if len(cfg.Rules) == 0 {
		fmt.Println("commandem: no triggers configured. Run `commandem triggers --init` to scaffold one.")
		return 0
	}
	if watch || install {
		warnings := cfg.DependencyWarnings()
		if len(warnings) > 0 {
			for name, rows := range warnings {
				for _, warning := range rows {
					fmt.Fprintf(os.Stderr, "commandem: automation %q: %s\n", name, warning)
				}
			}
			fmt.Fprintln(os.Stderr, "commandem: refusing to arm until dependency/fallback warnings are resolved.")
			return 1
		}
	}
	if install {
		if interval < 250*time.Millisecond {
			interval = 30 * time.Second
		}
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot resolve own path: %v\n", err)
			return 1
		}
		if err := launchd.AutomationsInstall(bin, []string{"--interval", interval.String()}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: automations install failed: %v\n", err)
			return 1
		}
		path, _ := launchd.AutomationsPlistPath()
		fmt.Printf("commandem: automation watcher installed (%s).\n", path)
		fmt.Println("commandem: this explicitly arms the same notify/slack/stage-plan-only effects across login; undo with `commandem triggers --uninstall`.")
		return 0
	}

	if watch {
		if interval < 250*time.Millisecond {
			interval = 30 * time.Second
		}
		return runTriggerWatcher(cfg, interval)
	}

	// Dry-run: which rules match the projects currently in attention.
	snap, err := snapshot.Fetch(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	state, _ := loadState()
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	att := attentionSet(snap.Projects, state, time.Now())
	pm := projectMap(snap.Projects)

	var firings []triggers.Firing
	now := time.Now()
	for _, p := range snap.Projects {
		_, inAtt := att[p.Name]
		reason := ""
		if inAtt {
			reason = notifyReason(pm, p.Name)
		}
		since := state.AttentionTimestamps[p.Name].EnteredAt
		firings = append(firings, cfg.MatchProject(p, inAtt, reason, since, now)...)
	}
	// Agent-run-lifecycle rules (Mission 847) read commandem's own run store,
	// not the project snapshot -- best-effort: an unreadable/missing
	// agents.json just means no run-lifecycle rule can match yet, same as an
	// empty registry meaning no attention rule matches.
	if runStore, serr := agents.LoadStore(); serr == nil {
		firings = append(firings, cfg.MatchRuns(runStatesFromStore(runStore), now)...)
	}

	if jsonOut {
		type fjson struct {
			Rule    string `json:"rule"`
			Project string `json:"project"`
			Action  string `json:"action"`
			Reason  string `json:"reason"`
			RunID   string `json:"run_id,omitempty"`
		}
		out := make([]fjson, 0, len(firings))
		for _, f := range firings {
			out = append(out, fjson{f.Rule.Name, f.Project, f.Rule.Do, f.Reason, f.RunID})
		}
		return emitJSON(map[string]any{"rules": len(cfg.Rules), "would_fire": out, "warnings": catchAll})
	}

	fmt.Printf("commandem: %d trigger rule(s) loaded.\n", len(cfg.Rules))
	if len(firings) == 0 {
		fmt.Println("commandem: nothing in attention matches a rule right now.")
		fmt.Println("commandem: `commandem triggers --watch` to fire on future attention events.")
		return 0
	}
	fmt.Println("commandem: would fire now:")
	for _, f := range firings {
		fmt.Printf("  [%s] %s -> %s  (%s)\n", f.Rule.Name, f.Project, f.Rule.Do, f.Reason)
	}
	fmt.Println("commandem: this is a preview. `--watch` arms the rules.")
	return 0
}

func runTriggerWatcher(cfg triggers.Config, interval time.Duration) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// Binary-swap watchdog (roadmap Mission m-95821360 follow-up): `triggers
	// --install` arms launchd.AutomationsInstall with KeepAlive=true
	// (automationsSpec), the same long-lived-loop shape as daemon/notify/
	// slack, so without this it would keep running stale-attention trigger
	// logic indefinitely after an install -- the exact exposure daemon/web/
	// node/notify were fixed for, left unwired there as an explicit scope
	// note. No HTTP server here, so a plain clean exit (no extended grace)
	// is enough.
	startBinaryWatch(ctx, stop, "triggers", "", "", nil)
	fmt.Fprintf(os.Stderr, "commandem: triggers armed (interval=%s, %d rule(s)). Ctrl-C to stop.\n", interval, len(cfg.Rules))

	seed, err := snapshot.Fetch(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: initial snapshot failed: %v\n", err)
		return 1
	}
	// Pre-arm dedup: conditions ALREADY true at arm time don't fire (the
	// same don't-alert-on-arm contract the old attention-edge seed had).
	// runFired is a SEPARATE map from fired: the project loop below clears
	// any `fired` key absent from ITS OWN per-tick matched set, so sharing
	// one map would wipe every run-lifecycle dedup entry on the very next
	// tick (the project matched set never contains a run-keyed entry).
	fired := map[string]bool{}
	runFired := map[string]bool{}
	lastScheduleCheck := time.Now()
	{
		sstate, _ := loadState()
		if sstate == nil {
			sstate = &State{}
		}
		att0 := currentAttention(seed.Projects)
		pm0 := projectMap(seed.Projects)
		n0 := time.Now()
		for _, p := range seed.Projects {
			_, inAtt := att0[p.Name]
			reason := ""
			if inAtt {
				reason = notifyReason(pm0, p.Name)
			}
			for _, f := range cfg.MatchProject(p, inAtt, reason,
				sstate.AttentionTimestamps[p.Name].EnteredAt, n0) {
				fired[firingKey(f)] = true
			}
		}
		// Agent-run-lifecycle rules pre-arm the same way: a run already sitting
		// in a matching terminal/awaiting phase when the watcher (re)starts
		// must not immediately fire -- only a FUTURE transition should.
		if runStore, serr := agents.LoadStore(); serr == nil {
			evalRunFirings(cfg, runStatesFromStore(runStore), n0, runFired)
		}
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			fmt.Fprintln(os.Stderr, "commandem: triggers stopped.")
			return 0
		case <-ticker.C:
			snap, ferr := snapshot.Fetch(ctx)
			if ferr != nil {
				if ctx.Err() != nil {
					return 0
				}
				fmt.Fprintf(os.Stderr, "commandem: snapshot error: %v (retry next tick)\n", ferr)
				continue
			}
			cur := currentAttention(snap.Projects)
			pm := projectMap(snap.Projects)
			// LEVEL-triggered with per-episode dedup (needed for the
			// duration-conditioned rules: "stalled > 24h" becomes true
			// mid-state, not at an entry edge). A (rule, project) fires
			// once when its condition first holds and re-arms when the
			// condition clears -- attention rules keep their old
			// fire-once-per-entry behavior as a special case.
			wstate, _ := loadState()
			if wstate == nil {
				wstate = &State{}
			}
			nowT := time.Now()
			matched := map[string]bool{}
			for _, p := range snap.Projects {
				_, inAtt := cur[p.Name]
				reason := ""
				if inAtt {
					reason = notifyReason(pm, p.Name)
				}
				since := wstate.AttentionTimestamps[p.Name].EnteredAt
				for _, f := range cfg.MatchProject(p, inAtt, reason, since, nowT) {
					k := firingKey(f)
					matched[k] = true
					if !fired[k] {
						fired[k] = true
						fireTriggerRecorded(f, cfg.Revision(), nowT)
					}
				}
			}
			for k := range fired {
				if !matched[k] {
					delete(fired, k) // condition cleared -> re-arm
				}
			}
			// Agent-run-lifecycle rules (Mission 847): dedup per (rule,
			// project, run id) so a run's own terminal/awaiting phase fires
			// its matching rule exactly once, not once per tick while it sits
			// in that phase. Best-effort: an unreadable store skips this tick
			// only, never the project-based rules above.
			if runStore, serr := agents.LoadStore(); serr == nil {
				for _, f := range evalRunFirings(cfg, runStatesFromStore(runStore), nowT, runFired) {
					fireTriggerRecorded(f, cfg.Revision(), nowT)
				}
			}
			// Schedule rules share the same watcher and closed action set. The
			// watermark advances only after this tick, so each due occurrence is
			// evaluated once; arming never backfills work that predates arming.
			for _, r := range cfg.Rules {
				if r.Disabled || strings.TrimSpace(r.Schedule) == "" {
					continue
				}
				due, derr := triggers.NextScheduled(r.Schedule, lastScheduleCheck)
				if derr != nil || due.After(nowT) {
					continue
				}
				for _, p := range snap.Projects {
					if !triggerProjectMatches(r.Project, p.Name) {
						continue
					}
					fireTriggerRecorded(triggers.Firing{Rule: r, Project: p.Name, Reason: "schedule " + r.Schedule + " due " + due.Format(time.RFC3339)}, cfg.Revision(), nowT)
				}
			}
			lastScheduleCheck = nowT
			_ = cur
		}
	}
}

// currentAttention is the attention set with ack/snooze applied (re-read each
// tick so a `commandem ack` elsewhere takes effect immediately).
func currentAttention(projects []project.Project) map[string]struct{} {
	state, _ := loadState()
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	return attentionSet(projects, state, time.Now())
}

// fireTrigger dispatches one matched rule's action. Failures are logged, not
// fatal -- one broken action must not stop the watcher.
func fireTrigger(f triggers.Firing) (string, error) {
	if triggers.Action(f.Rule.Do) == triggers.ActionEnqueue {
		if pause, until, reason := agents.RunnerShouldPause(time.Now()); pause {
			return "", fmt.Errorf("quota paused until %s: %s", until.Format(time.RFC3339), reason)
		}
	}
	switch triggers.Action(f.Rule.Do) {
	case triggers.ActionNotify:
		err := sendNotification(f.Project, f.Reason)
		interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "system", notificationSurface(), err)
		if err != nil {
			return "", err
		}
	case triggers.ActionSlack:
		url, err := resolveSlackWebhookURL("", "")
		if err != nil {
			return "", err
		}
		if url == "" {
			return "", fmt.Errorf("no Slack webhook configured")
		}
		if err := slackPost(url, fmt.Sprintf("*%s* needs attention: %s", f.Project, f.Reason)); err != nil {
			return "", err
		}
	case triggers.ActionEnqueue:
		return enqueuePlanTask(f.Project, f.Rule.Task, f.Rule.Profile)
	}
	return "", nil
}

func fireTriggerRecorded(f triggers.Firing, configRevision string, now time.Time) {
	runID, err := fireTrigger(f)
	status, errText := "succeeded", ""
	if err != nil {
		status, errText = "failed", err.Error()
		if strings.HasPrefix(errText, "quota paused") {
			status = "paused"
		}
	}
	entry := automations.NewHistory(f.Rule, configRevision, f.Project, status, f.Reason, runID, errText, now)
	if herr := automations.AppendHistory(entry); herr != nil {
		fmt.Fprintf(os.Stderr, "commandem: [%s] history failed: %v\n", f.Rule.Name, herr)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: [%s] %s failed: %v\n", f.Rule.Name, f.Rule.Do, err)
		return
	}
	fmt.Fprintf(os.Stderr, "commandem: fired [%s] %s -> %s\n", f.Rule.Name, f.Project, f.Rule.Do)
}

// enqueuePlanTask queues a PLAN-ONLY agent run. It never executes -- the runner
// runs queued work only when the user starts it, so a trigger can stage work
// but not run it.
func enqueuePlanTask(projectName, task, profile string) (string, error) {
	store, err := agents.LoadStore()
	if err != nil {
		return "", err
	}
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}
	runID := agents.NewRunID()
	err = store.PutRun(&agents.AgentRun{
		RunID:      runID,
		Project:    projectName,
		Task:       task,
		Account:    profile,
		Mode:       "plan",
		Phase:      agents.Queued,
		Unattended: true,
		EnqueuedAt: time.Now().UTC(),
	})
	return runID, err
}

func triggerProjectMatches(pattern, name string) bool {
	pattern = strings.TrimSpace(pattern)
	return pattern == "" || pattern == "*" || strings.Contains(strings.ToLower(name), strings.ToLower(pattern))
}

// runStatesFromStore adapts the agent run store's records into the minimal
// triggers.RunState shape (Mission 847). Best-effort: a nil store yields no
// run states, never an error -- the same "no project source yet" tolerance
// the dry-run preview already has for an empty registry.
func runStatesFromStore(store *agents.Store) []triggers.RunState {
	if store == nil {
		return nil
	}
	runs := store.ListRuns()
	out := make([]triggers.RunState, 0, len(runs))
	for _, r := range runs {
		out = append(out, triggers.RunState{
			RunID:        r.RunID,
			Project:      r.Project,
			Phase:        string(r.Phase),
			Reason:       r.Reason,
			Err:          r.Err,
			StartedAt:    r.StartedAt,
			VerifyFailed: r.VerifyFailed,
		})
	}
	return out
}

// firingKey is the dedup key for one matched (rule, project, run) -- RunID is
// empty for a project/threshold/schedule Firing, so the same key shape works
// for every Firing kind without branching.
func firingKey(f triggers.Firing) string {
	return f.Rule.Name + "\x00" + f.Project + "\x00" + f.RunID
}

// evalRunFirings computes which agent-run-lifecycle rules fire THIS call,
// updating fired (the caller's OWN dedup map -- runFired in
// runTriggerWatcher, kept separate from the project/threshold fired map; see
// the comment there) in place: a newly-matching (rule, project, run) is
// recorded and returned for dispatch, and one that stopped matching is
// dropped so a run that somehow re-enters the same phase later (e.g. a
// WaitingQuota resume re-entering "executing") can fire again. Pure aside
// from the map mutation, so it is unit-tested without a live store or
// watcher loop -- this is what makes "fires exactly once across repeated
// polls" directly testable.
func evalRunFirings(cfg triggers.Config, runs []triggers.RunState, now time.Time, fired map[string]bool) []triggers.Firing {
	var newly []triggers.Firing
	matched := map[string]bool{}
	for _, f := range cfg.MatchRuns(runs, now) {
		k := firingKey(f)
		matched[k] = true
		if !fired[k] {
			fired[k] = true
			newly = append(newly, f)
		}
	}
	for k := range fired {
		if !matched[k] {
			delete(fired, k)
		}
	}
	return newly
}
