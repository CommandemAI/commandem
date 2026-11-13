package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/handoff"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/spf13/cobra"
)

// handoffResult is the `--json` shape for a staged handoff: the dispatch
// facts (run id, mode, project) plus the full structured Briefing (Mission
// 809) so a caller gets the stable, additive JSON shape directly rather
// than having to scrape it back out of the rendered task text.
type handoffResult struct {
	Project  string           `json:"project"`
	Origin   string           `json:"origin,omitempty"`
	RunID    string           `json:"run_id"`
	Mode     string           `json:"mode"`
	Briefing handoff.Briefing `json:"briefing"`
}

// cmdHandoff hands a task from the ORIGIN project (the cwd's project, or
// --from) to a TARGET project. It is the "handoff as a first-class verb" half of
// agent-to-agent interop (roadmap phase 157): cooperation via the shared
// substrate (the queue + the board), NOT a new message bus or a chat channel.
//
// Two effects, both pull-based (nothing runs until the runner picks it up):
//  1. it STAGES an unattended AgentRun on the target (Kind="handoff") with the
//     originating context attached to the task, so the target agent knows where
//     the work came from and can pull more via `commandem board <target>` /
//     `commandem recall`;
//  2. it POSTS a visible handoff note on the cross-project board (origin ->
//     target), so the handoff is auditable in `commandem board`.
//
// It deliberately does NOT execute: a handoff stages work for the recipient's
// runner, exactly like `enqueue`. The gate premise holds -- one project's agent
// cannot authorize another's run.
func cmdHandoff(cmd *cobra.Command, args []string) int {
	role, roleErr := commandRole(cmd, roles.Worker)
	if roleErr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", roleErr)
		return 2
	}
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem handoff [flags] <target> <task...>")
		return 2
	}
	fromFlag, _ := cmd.Flags().GetString("from")
	mode, _ := cmd.Flags().GetString("mode")
	model, _ := cmd.Flags().GetString("model")
	note, _ := cmd.Flags().GetString("note")
	verifyCmd, _ := cmd.Flags().GetString("verify")
	typeFlag, _ := cmd.Flags().GetString("type")
	jsonOut, _ := cmd.Flags().GetBool("json")

	typeFlag = strings.TrimSpace(typeFlag)
	if !handoff.ValidType(typeFlag) {
		fmt.Fprintf(os.Stderr, "commandem: --type must be one of investigate|fix|refactor|build (got %q).\n", typeFlag)
		return 2
	}

	task := strings.TrimSpace(strings.Join(args[1:], " "))
	if task == "" {
		fmt.Fprintln(os.Stderr, "commandem: handoff needs a task.")
		return 2
	}

	// Target: the project receiving the work.
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	if !cmd.Flags().Changed("role") {
		role = resolveTaskRunRole(*cfg, "implement", task, "", model, "").Role
	}

	// Origin: --from (a project pattern) else the cwd's project else the owner ("").
	origin := ""
	if strings.TrimSpace(fromFlag) == "" {
		origin = projectForCwdName()
	} else {
		p, c := resolveProject(fromFlag)
		if p == nil {
			return c
		}
		origin = p.Name
	}
	if strings.EqualFold(origin, cfg.Name) {
		fmt.Fprintln(os.Stderr, "commandem: a project can't hand off to itself.")
		return 2
	}

	// Attach the originating context so the recipient agent knows the provenance.
	originLabel := origin
	if originLabel == "" {
		originLabel = "the owner"
	}
	ctxTask := task + "\n\n---\nHanded off from " + originLabel + "."

	// Build the structured briefing (Mission 809) regardless of --type: it's
	// cheap and deterministic (no model call), and a --json caller wants it
	// even in plain mode. It only changes the STAGED task text when --type
	// is given -- omitting --type reproduces today's exact output, so this
	// stays purely additive (the roadmap Mission's own acceptance bar).
	briefing := handoff.Build(handoff.Input{
		Origin: origin, Target: cfg.Name, Task: task, Type: typeFlag, Note: note,
	})
	if typeFlag != "" {
		ctxTask += "\n\n" + handoff.EnvelopePreamble + handoff.Render(briefing)
	} else if strings.TrimSpace(note) != "" {
		ctxTask += " Context: " + strings.TrimSpace(note)
	}

	// Stage the run (unattended, plan-mode default), like enqueue.
	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}
	if strings.TrimSpace(mode) == "" {
		mode = "plan"
	}
	r := &agents.AgentRun{
		Role:       string(role),
		RunID:      agents.NewRunID(),
		Project:    cfg.Name,
		Task:       ctxTask,
		Mode:       mode,
		Model:      model,
		Phase:      agents.Queued,
		Unattended: true,
		Kind:       "handoff",
		EnqueuedAt: time.Now().UTC(),
		VerifyCmd:  verifyCmd,
		// The originating project's latest chat privacy rides along (see assist).
		RunLinks: agents.RunLinks{Privacy: agents.StricterPrivacy(agents.LaunchPrivacy(), store.SessionPrivacy(origin))},
	}
	if err := store.PutRun(r); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: handoff enqueue failed: %v\n", err)
		return 1
	}

	// Post a visible board note linking origin -> target (best-effort: a board
	// failure must not lose the staged run).
	if bs, berr := board.Open(); berr == nil {
		body := "Handed off: " + shorten(task, 80)
		if strings.TrimSpace(note) != "" {
			body += " (" + strings.TrimSpace(note) + ")"
		}
		_, _ = bs.Post(board.Message{From: origin, To: cfg.Name, Kind: board.KindHandoff, Body: body})
	}

	if jsonOut {
		return emitJSON(handoffResult{
			Project: cfg.Name, Origin: origin, RunID: r.RunID, Mode: mode, Briefing: briefing,
		})
	}

	who := origin
	if who == "" {
		who = "you"
	}
	fmt.Printf("Handed off to %s from %s (run %s, staged %s). Nothing runs until `commandem runner`.\n",
		cfg.Name, who, r.RunID, mode)
	return 0
}
