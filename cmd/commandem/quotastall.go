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
func quotaFromStall(err error, account string, usage map[string]agents.RateWindowUsage, capturedAt, now time.Time) error {
	if err == nil || !isStallKill(err) {
		return err
	}
	// The usage file is only as fresh as the last turn that reported a
	// window. A reading older than maxUsageAge cannot vouch for the window
	// this stall happened in; keep the stall a stall.
	if capturedAt.IsZero() || now.Sub(capturedAt) > maxUsageAge {
		return err
	}
	w, ok := usage["five_hour"]
	if !ok || w.UsedPercentage < 99 || w.ResetsAt <= now.Unix() {
		return err
	}
	reset := time.Unix(w.ResetsAt, 0).UTC().Format(time.RFC3339)
	return agents.ClassifyQuotaError("claude", account, fmt.Errorf(
		"%v; session limit: the five_hour window is %d%% used; resets at %s",
		err, w.UsedPercentage, reset))
}

// maxUsageAge bounds how old a usage reading may be to reclassify a stall.
const maxUsageAge = 2 * time.Hour

func isStallKill(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "no output or error text") ||
		strings.Contains(msg, "produced no output for")
}
