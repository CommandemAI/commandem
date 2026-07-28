package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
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
	if len(cfg.Rules) == 0 {
		fmt.Println("commandem: no triggers configured. Run `commandem triggers --init` to scaffold one.")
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

	if jsonOut {
		type fjson struct {
			Rule    string `json:"rule"`
			Project string `json:"project"`
			Action  string `json:"action"`
			Reason  string `json:"reason"`
		}
		out := make([]fjson, 0, len(firings))
		for _, f := range firings {
			out = append(out, fjson{f.Rule.Name, f.Project, f.Rule.Do, f.Reason})
		}
		return emitJSON(map[string]any{"rules": len(cfg.Rules), "would_fire": out})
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
	fmt.Fprintf(os.Stderr, "commandem: triggers armed (interval=%s, %d rule(s)). Ctrl-C to stop.\n", interval, len(cfg.Rules))

	seed, err := snapshot.Fetch(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: initial snapshot failed: %v\n", err)
		return 1
	}
	// Pre-arm dedup: conditions ALREADY true at arm time don't fire (the
	// same don't-alert-on-arm contract the old attention-edge seed had).
	fired := map[string]bool{}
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
				fired[f.Rule.Name+"\x00"+f.Project] = true
			}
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
					k := f.Rule.Name + "\x00" + f.Project
					matched[k] = true
					if !fired[k] {
						fired[k] = true
						fireTrigger(f)
					}
				}
			}
			for k := range fired {
				if !matched[k] {
					delete(fired, k) // condition cleared -> re-arm
				}
			}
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
func fireTrigger(f triggers.Firing) {
	switch triggers.Action(f.Rule.Do) {
	case triggers.ActionNotify:
		if err := sendNotification(f.Project, f.Reason); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: [%s] notify failed: %v\n", f.Rule.Name, err)
			return
		}
	case triggers.ActionSlack:
		url := resolveSlackWebhookURL("")
		if url == "" {
			fmt.Fprintf(os.Stderr, "commandem: [%s] slack skipped: no webhook configured (commandem prefs set slack_webhook_url ...)\n", f.Rule.Name)
			return
		}
		if err := slackPost(url, fmt.Sprintf("*%s* needs attention: %s", f.Project, f.Reason)); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: [%s] slack failed: %v\n", f.Rule.Name, err)
			return
		}
	case triggers.ActionEnqueue:
		if err := enqueuePlanTask(f.Project, f.Rule.Task); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: [%s] enqueue failed: %v\n", f.Rule.Name, err)
			return
		}
	}
	fmt.Fprintf(os.Stderr, "commandem: fired [%s] %s -> %s\n", f.Rule.Name, f.Project, f.Rule.Do)
}

// enqueuePlanTask queues a PLAN-ONLY agent run. It never executes -- the runner
// runs queued work only when the user starts it, so a trigger can stage work
// but not run it.
func enqueuePlanTask(projectName, task string) error {
	store, err := agents.LoadStore()
	if err != nil {
		return err
	}
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}
	return store.PutRun(&agents.AgentRun{
		RunID:      agents.NewRunID(),
		Project:    projectName,
		Task:       task,
		Mode:       "plan",
		Phase:      agents.Queued,
		Unattended: true,
		EnqueuedAt: time.Now().UTC(),
	})
}
