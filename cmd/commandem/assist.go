package main

// assist (phase 264): a project's agent REQUESTS ORCHESTRATOR HELP -- the
// bottom-up channel the attention->owner->dispatch flow lacked. Sanctioned
// plan-only escalation, NOT auto-step-in: the request STAGES a durable
// AgentRun (kind=help; the queue/runner/approve flow unchanged -- nothing
// runs until the owner's runner picks it up, the enqueue-safety class) and
// posts a board note so it is visible on the home Messages section
// immediately. Auto-intervention stays refused: no run starts here, and the
// always-on swarm door stays shut.

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/spf13/cobra"
)

func cmdAssist(cmd *cobra.Command, args []string) int {
	role, roleErr := commandRole(cmd, roles.Research)
	if roleErr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", roleErr)
		return 2
	}
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: commandem assist <project> \"<what you need help with>\"")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	if !cmd.Flags().Changed("role") {
		role = resolveTaskRunRole(*cfg, "research", strings.Join(args[1:], " "), "", "", "").Role
	}
	ask := strings.TrimSpace(strings.Join(args[1:], " "))
	if ask == "" {
		fmt.Fprintln(os.Stderr, "commandem: assist needs a non-empty request")
		return 2
	}
	agentStore, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if rerr := agents.ReconcileStaleRuns(agentStore); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}
	r := &agents.AgentRun{
		Role:       string(role),
		RunID:      agents.NewRunID(),
		Project:    cfg.Name,
		Task:       "HELP REQUEST: " + ask,
		Kind:       "help",
		Mode:       "plan",
		Phase:      agents.Queued,
		Unattended: true,
		EnqueuedAt: time.Now().UTC(),
		// The project's latest chat privacy rides along: an app helper call has
		// no COMMANDEM_PRIVACY_MODE, and must not turn incognito into standard.
		RunLinks: agents.RunLinks{Privacy: agents.StricterPrivacy(agents.LaunchPrivacy(), agentStore.SessionPrivacy(cfg.Name))},
	}
	if err := agentStore.PutRun(r); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: assist failed: %v\n", err)
		return 1
	}
	// Immediate owner visibility: the board note shows on home now; the
	// staged run enters the attention flow once the runner plans it.
	// Best-effort -- the durable run is the record.
	if st, berr := board.Open(); berr == nil {
		_, _ = st.Post(board.Message{From: cfg.Name, To: "all", Kind: board.KindHandoff,
			Body: "HELP REQUESTED: " + ask + " (staged plan-only as " + r.RunID + "; approve via the queue)"})
	}
	fmt.Printf("commandem: help request staged for %s as %s (plan-only).\n", cfg.Name, r.RunID)
	fmt.Println("commandem: nothing runs until `commandem runner` plans it and you approve. The board note is on the home screen now.")
	return 0
}
