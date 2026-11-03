package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// quotaFromStall converts a turn that HUNG at an exhausted window into the
// quota error withQuotaWait can park on.
//
// Live probe 2026-09-27 (quota-wait-probe, run 1790527158): at 99% of the
// five-hour window `claude -p` did not refuse -- it kept the stream open
// with no result until the 20-minute turn cap killed it ("was killed after
// 20m0s with no output or error text"), so the run FAILED and the new
// wait-by-default never saw a reset time. The CLI evidently retries the
// API's limit responses internally instead of surfacing them. The window
// state is known from the usage file the proxy keeps fresh, so a stall
// while that window reads >= 99% with a future reset is treated as the
// exhaustion it almost certainly is; a stall at ordinary usage stays a
// stall. Pure; unit-tested.
func quotaFromStall(err error, account string, usage map[string]agents.RateWindowUsage, capturedAt, now time.Time, shape agents.WindowShape) error {
	if err == nil || !isStallKill(err) {
		return err
	}
	// The usage file is only as fresh as the last turn that reported a
	// window. A reading older than maxUsageAge cannot vouch for the window
	// this stall happened in; keep the stall a stall.
	if capturedAt.IsZero() || now.Sub(capturedAt) > maxUsageAge {
		return err
	}
	// Any window the account actually has can be the one that hung the turn:
	// five_hour on a plan that has it, seven_day on every plan. A cached window
	// the shape evidence says the account does NOT have is a ghost and cannot
	// vouch for anything. When two are exhausted the later reset is the one
	// that must be waited out.
	var bestKey string
	var best agents.RateWindowUsage
	for _, key := range []string{agents.WindowFiveHour, agents.WindowSevenDay} {
		w, ok := usage[key]
		if !ok || w.UsedPercentage < 99 || w.ResetsAt <= now.Unix() || shape.State(key) == agents.WindowNotApplicable {
			continue
		}
		if bestKey == "" || w.ResetsAt > best.ResetsAt {
			bestKey, best = key, w
		}
	}
	if bestKey == "" {
		return err
	}
	reset := time.Unix(best.ResetsAt, 0).UTC().Format(time.RFC3339)
	label := "session limit"
	if bestKey == agents.WindowSevenDay {
		label = "7-day usage limit"
	}
	return agents.ClassifyQuotaError("claude", account, fmt.Errorf(
		"%v; %s: the %s window is %d%% used; resets at %s",
		err, label, bestKey, best.UsedPercentage, reset))
}

// maxUsageAge bounds how old a usage reading may be to reclassify a stall.
const maxUsageAge = 2 * time.Hour

func isStallKill(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "no output or error text") ||
		strings.Contains(msg, "produced no output for")
}
