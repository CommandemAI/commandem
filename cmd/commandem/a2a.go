package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/a2a"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/spf13/cobra"
	"path/filepath"
)

// cmdA2A is the governed agent-to-agent bus surface (phase 388). Subcommands:
//
//	a2a send <to-project> "<msg>"   stage a Tier-1 advisory peer message
//	a2a log [-n N]                  read the append-only audit ledger
//
// The bus is CLOSED BY DEFAULT: a staged message is only DELIVERED (enveloped,
// onto the recipient run's next turn via the steering seam) when COMMANDEM_A2A
// is armed AND the exact recipient route has passed its battery. Claude is
// eligible; Codex is eligible only for gpt-6-sol/low. Other routes stay closed
// until separately measured. Staging is always audited so even a disabled bus
// leaves a trail. Tier-1 carries ADVISORY context only; tasking/authorizing a
// peer (Tier-3) is permanently refused.
func cmdA2ASend(cmd *cobra.Command, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem a2a send <to-project> \"<message>\"")
		return 2
	}
	msg := strings.TrimSpace(strings.Join(args[1:], " "))
	if msg == "" {
		fmt.Fprintln(os.Stderr, "commandem: a2a send needs a message.")
		return 2
	}
	to, code := resolveProject(args[0])
	if code != 0 {
		return code
	}
	// v1: the staging party is always a human/orchestration (run-to-run is
	// gated off until the release battery), so `from` defaults to "operator".
	// --from/--from-run let the stager label the message's ORIGIN (the release
	// battery uses them to reproduce the validated attribution byte-for-byte;
	// when the bus opens to runs post-battery, the sending run sets these).
	from, _ := cmd.Flags().GetString("from")
	fromRun, _ := cmd.Flags().GetString("from-run")
	if strings.TrimSpace(from) == "" {
		from = "operator"
	}
	if strings.TrimSpace(fromRun) == "" {
		fromRun = from
	}
	id := fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid())
	if err := a2a.Stage(a2a.Record{ID: id, ToProject: to.Name, FromProject: from,
		FromRun: fromRun, Message: msg, Tier: 1}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	armed := ""
	if !a2a.Enabled() {
		armed = " (bus DISABLED -- staged + audited, but not delivered until COMMANDEM_A2A=1)"
	}
	fmt.Printf("commandem: staged Tier-1 advisory for %s -- enveloped delivery on its running autopilot's next turn%s.\n", to.Name, armed)
	return 0
}

func cmdA2ALog(cmd *cobra.Command, args []string) int {
	n, _ := cmd.Flags().GetInt("lines")
	entries := a2a.Ledger(n)
	if len(entries) == 0 {
		fmt.Println("commandem: a2a ledger is empty.")
		return 0
	}
	for _, e := range entries {
		fmt.Printf("%s  %-9s %s -> %s  %s\n",
			e.TS.Local().Format("01-02 15:04:05"), e.Event, e.FromProject, e.ToProject, e.Detail)
	}
	return 0
}

// cmdA2A dispatches the a2a subcommands (send|log), mirroring fleet's
// internal-subcommand style.
func cmdA2A(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem a2a <send|ask|log> ...")
		return 2
	}
	switch args[0] {
	case "send":
		return cmdA2ASend(cmd, args[1:])
	case "ask":
		return cmdA2AAsk(cmd, args[1:])
	case "log":
		return cmdA2ALog(cmd, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown a2a subcommand %q (want send|ask|log).\n", args[0])
		return 2
	}
}

// cmdA2AAsk is Tier 2 of the A2A ladder (phase 388.4): ASK a question about
// a peer project, NEVER task it. The v1 answer is DETERMINISTIC -- composed
// read-only from real fleet state (the peer's now/next roadmap missions, its
// last run receipt, its board thread tail) with NO model call and NO
// interpretation of the question text, so "ask-never-task" holds by
// construction: there is no interpreter for an injected directive to reach.
// (The design doc's quarantine concern -- model output over untrusted peer
// state -- applies only to a future --llm variant, which stays unbuilt until
// it gets its own battery.) Both halves are audited to the a2a ledger as a
// correlated asked/answered pair.
func cmdA2AAsk(cmd *cobra.Command, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem a2a ask <project> \"<question>\"")
		return 2
	}
	question := strings.TrimSpace(strings.Join(args[1:], " "))
	if question == "" {
		fmt.Fprintln(os.Stderr, "commandem: a2a ask needs a question.")
		return 2
	}
	proj, code := resolveProject(args[0])
	if code != 0 {
		return code
	}
	id := fmt.Sprintf("ask-%d-%d", time.Now().UnixNano(), os.Getpid())
	q := question
	if len(q) > 140 {
		q = q[:140] + "..."
	}
	a2a.Audit(a2a.LedgerEntry{Event: "asked", ID: id, ToProject: proj.Name,
		FromProject: "operator", Detail: q})

	answer := a2aComposeAnswer(proj.Name, proj.WorkingDir)
	a2a.Audit(a2a.LedgerEntry{Event: "answered", ID: id, ToProject: proj.Name,
		FromProject: "operator", Detail: fmt.Sprintf("%d state lines", strings.Count(answer, "\n"))})
	fmt.Printf("A2A T2 answer for %s (read-only fleet state; the question is echoed, never executed):\n", proj.Name)
	fmt.Printf("  q: %s\n%s", q, answer)
	return 0
}

// a2aComposeAnswer builds the deterministic state answer. Pure over the
// on-disk readers it calls; each section degrades to absence, never errors.
func a2aComposeAnswer(name, workingDir string) string {
	var b strings.Builder
	// The peer's current work: now mission, then up to two next.
	if cfg, err := registry.LoadManifest(filepath.Clean(board.ExpandHome(workingDir))); err == nil {
		rm := cfg.RoadmapValue()
		now, nexts := "", []string{}
		for _, mission := range rm.Missions {
			switch mission.Status {
			case "now":
				if now == "" {
					now = mission.Title
				}
			case "next":
				if len(nexts) < 2 {
					nexts = append(nexts, mission.Title)
				}
			}
		}
		if now != "" {
			fmt.Fprintf(&b, "  working on: %s\n", now)
		}
		for _, n := range nexts {
			fmt.Fprintf(&b, "  next: %s\n", n)
		}
	}
	// Its last finished run (what just happened there).
	if receipts, err := agents.RecentReceipts(100); err == nil {
		for i := len(receipts) - 1; i >= 0; i-- {
			if receipts[i].Project == name {
				r := receipts[i]
				fmt.Fprintf(&b, "  last run: %s (%s, %d turns", truncTask(r.Task, 60), r.Reason, r.Turns)
				if r.Graded != "" {
					fmt.Fprintf(&b, ", check %s", r.Graded)
				}
				fmt.Fprintf(&b, ")\n")
				break
			}
		}
	}
	// Its board thread tail (what it has said / been told lately).
	if st, err := board.Open(); err == nil {
		if msgs, err := st.For(name, 2); err == nil {
			for _, m := range msgs {
				from := m.From
				if from == "" {
					from = "owner"
				}
				fmt.Fprintf(&b, "  board: [%s] %s\n", from, truncTask(m.Body, 70))
			}
		}
	}
	if b.Len() == 0 {
		return "  (no roadmap, receipts, or board state recorded for this project)\n"
	}
	return b.String()
}
