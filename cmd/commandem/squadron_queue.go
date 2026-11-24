package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/spf13/cobra"
)

func squadronQueueTarget(cmd *cobra.Command, rest []string) (*squadron.Squadron, int) {
	if len(rest) > 2 {
		return nil, squadronUsage("expected at most a project and a squadron reference")
	}
	project, ref := squadronSplit(rest)
	sq, code := squadronResolveRef(cmd, ref)
	if sq == nil {
		return nil, code
	}
	if code := squadronCheckProject(project, sq); code != 0 {
		return nil, code
	}
	return sq, 0
}

func squadronClaimOrDone(cmd *cobra.Command, rest []string, done bool) int {
	if os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return squadronUsage("Squadron task claims are unavailable to plugins.")
	}
	sq, code := squadronQueueTarget(cmd, rest)
	if sq == nil {
		return code
	}
	memberID := squadronMemberName(cmd)
	member := sq.Member(memberID)
	if member == nil || !member.Live() {
		return squadronUsage("join this squadron first and identify the member with --as")
	}
	ref, _ := cmd.Flags().GetString("task-ref")
	attempt, _ := cmd.Flags().GetInt("attempt")
	failure, _ := cmd.Flags().GetString("failed")
	check, _ := cmd.Flags().GetString("check")
	if done && (strings.TrimSpace(ref) == "" || attempt < 1) {
		return squadronUsage("done needs the --task-ref and --attempt printed when the task was claimed")
	}
	if !done && (ref != "" || attempt != 0 || cmd.Flags().Changed("failed") || cmd.Flags().Changed("check")) {
		return squadronUsage("claim takes the next pending task. Use --task-ref, --attempt, --failed and --check with done")
	}
	if cmd.Flags().Changed("failed") && strings.TrimSpace(failure) == "" {
		return squadronUsage("--failed requires a short reason")
	}

	now := time.Now().UTC()
	deps := squadronDepsFor(true)
	known, limited := squadronCachedLimit(member, now)
	constraints := squadron.ClaimConstraints{
		UsageKnown: known, UsageLimited: limited,
		Observations: squadron.ObserveClaims(sq, now, deps),
	}
	var outcome squadron.QueueOutcome
	err := squadronUpdate(sq.ID, func(current *squadron.Squadron) error {
		constraints.GlobalStop = agents.StopRequested()
		// Do not apply an account verdict observed for a different binding.
		observed := current.Member(memberID)
		if observed != nil && (observed.Agent != member.Agent || observed.Account != member.Account) {
			constraints.UsageKnown, constraints.UsageLimited = false, false
		}
		var err error
		if done {
			outcome, err = current.CompleteAndClaim(memberID, squadron.ClaimToken{Ref: ref, Attempt: attempt},
				squadron.TaskCompletion{Failure: strings.TrimSpace(failure), Check: strings.TrimSpace(check)}, now, constraints)
		} else {
			outcome, err = current.ClaimNext(memberID, now, constraints)
		}
		return err
	})
	if err != nil {
		return squadronErr(err)
	}
	if !done && outcome.BlockedReason != "" {
		return squadronErr(fmt.Errorf("%s", outcome.BlockedReason))
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		if code := emitJSON(map[string]any{"queue": outcome}); code != 0 {
			return code
		}
	} else {
		if done {
			fmt.Printf("Recorded task %s, attempt %d.\n", ref, attempt)
		}
		if outcome.Next != nil {
			next := outcome.Next
			fmt.Printf("Next: task %s (attempt %d): %s\n", next.Ref, next.Attempts, next.Title)
		} else if outcome.BlockedReason != "" {
			fmt.Println(outcome.BlockedReason)
		} else if outcome.Finished {
			fmt.Println("The squadron board is finished.")
		} else {
			fmt.Println("No pending task is available.")
		}
		if outcome.UsageUnknown && outcome.Next != nil {
			fmt.Println("Cached account usage is unavailable.")
		}
	}
	return 0
}

func squadronCachedLimit(member *squadron.Member, now time.Time) (known, limited bool) {
	if member.Agent == "" {
		return false, false
	}
	account := strings.TrimSpace(member.Account)
	if account == "" {
		account = "default"
	}
	for _, row := range readFleetUsageNoProbe(now).Rows {
		rowAccount := strings.TrimSpace(row.Account)
		if rowAccount == "" {
			rowAccount = "default"
		}
		if !strings.EqualFold(row.Provider, member.Agent) || !strings.EqualFold(rowAccount, account) ||
			row.CacheState != fleetCacheFresh || row.UsedPct == nil {
			continue
		}
		known = true
		if row.LimitState == fleetLimitAt {
			return true, true
		}
	}
	return known, false
}

func squadronQueueControl(cmd *cobra.Command, rest []string, release bool) int {
	if squadronUnattended() {
		return squadronUsage("Change the squadron queue from an attended session.")
	}
	sq, code := squadronQueueTarget(cmd, rest)
	if sq == nil {
		return code
	}
	pause, _ := cmd.Flags().GetBool("pause")
	resume, _ := cmd.Flags().GetBool("resume")
	off, _ := cmd.Flags().GetBool("off")
	reason, _ := cmd.Flags().GetString("reason")
	task, _ := cmd.Flags().GetString("task")
	count := 0
	for _, selected := range []bool{pause, resume, off} {
		if selected {
			count++
		}
	}
	if release {
		if count != 0 || strings.TrimSpace(task) == "" {
			return squadronUsage("release requires --task N")
		}
	} else if count != 1 {
		return squadronUsage("queue requires exactly one of --pause, --resume or --off")
	}
	now := time.Now().UTC()
	err := squadronUpdate(sq.ID, func(current *squadron.Squadron) error {
		switch {
		case release:
			return current.ReleaseTask(task, now)
		case pause:
			if strings.TrimSpace(reason) == "" {
				reason = "Paused by the owner"
			}
			return current.SetPause(now, reason)
		case resume:
			return current.Resume(now)
		default:
			return current.Off(now)
		}
	})
	if err != nil {
		return squadronErr(err)
	}
	current, err := squadron.Open().Load(sq.ID)
	if err != nil {
		return squadronErr(err)
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"squadron": squadron.Derive(current, now, squadronDepsFor(true))})
	}
	switch {
	case release:
		fmt.Printf("Released task %s.\n", task)
	case current.Queue != nil && current.Queue.FinishedAt != nil:
		fmt.Println("The squadron board is finished.")
	case current.Queue == nil || !current.Queue.Enabled:
		fmt.Println("The squadron queue is off.")
	case current.Queue.PausedAt != nil:
		fmt.Println("The squadron queue is paused.")
	default:
		fmt.Println("The squadron queue is ready for claims.")
	}
	return 0
}
