package doctorlive

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// DefaultTurnTimeout bounds one tiny turn.
const DefaultTurnTimeout = 3 * time.Minute

// ProbeProject is the project name the turns are filed under (single-flight
// lock and privacy scope); the working directory is a private temp directory.
const ProbeProject = "doctor-live"

// AgentsRunner runs a turn through the SAME entry points autopilot and the
// queued runner use for each provider: agents.RunTurnWithAccount for Claude
// and the resume-per-turn adapters (PlanAgentTurnWithAccount) for the rest,
// bound to the selected account's name and runtime home. It is not the model
// catalog path: the Antigravity bug 4a636659b was a turn path that ignored the
// selected account while the catalog path was correct.
//
// A spawn observer records the command each turn is about to start, which is
// where check 4 reads the account home from. In a dry run the observer cancels
// the turn's context, which stops the start: nothing is spawned.
type AgentsRunner struct {
	Timeout time.Duration
}

// Run implements Runner.
func (a AgentsRunner) Run(ctx context.Context, t Turn) Observation {
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = DefaultTurnTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var obs Observation
	ctx = agents.WithSpawnObserver(ctx, func(i agents.SpawnInfo) {
		if !obs.Started {
			obs.Started, obs.Env, obs.Argv = true, i.Env, i.Args
			// Gemini's API-key route runs under a temp overlay home that is
			// removed when the turn ends, so read where it points now.
			if t.EnvName == "GEMINI_CLI_HOME" {
				for _, e := range i.Env {
					if v, ok := strings.CutPrefix(e, "GEMINI_CLI_HOME="); ok {
						obs.OverlayLinks = ReadOverlayLinks(v)
					}
				}
			}
		}
		if t.DryRun {
			cancel() // exec refuses to start a command whose context is done
		}
	})
	ctx, tally := agents.WithTokenTally(ctx)
	began := time.Now()
	var (
		reply string
		err   error
	)
	if t.Provider == "claude" {
		reply, _, _, err = agents.RunTurnWithAccount(ctx, t.Workdir, t.Prompt, t.Mode, t.Model, "", "", 0, false, nil, t.Account, t.RuntimeHome)
	} else if ta, ok := agents.LookupTurnAgent(t.Provider); ok {
		reply, _, _, err = agents.PlanAgentTurnWithAccount(ctx, ta, ProbeProject, t.Workdir, t.Model, "", t.Prompt, t.Account, t.RuntimeHome)
	} else {
		err = fmt.Errorf("no turn adapter for %s", t.Provider)
	}
	obs.Duration = time.Since(began)
	obs.Reply = reply
	obs.ActualModel = tally.ActualModel()
	if err != nil && !t.DryRun {
		obs.Err = err
	}
	if err == nil && t.DryRun {
		// A dry run that returned without error means the cancel did not stop
		// a start; surface it loudly rather than hide a spawn.
		obs.Err = fmt.Errorf("dry run completed a real turn: the spawn observer did not stop it")
	}
	return obs
}
