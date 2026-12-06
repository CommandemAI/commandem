package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/donereceipt"
	"github.com/CommandemAI/commandem/internal/opsmetrics"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/support"
)

// collectOps reads the existing sources (no provider probe) and rolls them
// into the ops rollup. record appends today's samples and daily line.
func collectOps(now time.Time, record bool) opsmetrics.Rollup {
	in := opsmetrics.Inputs{Now: now, StaleAfter: 6 * time.Hour}
	in.Usage = readFleetUsageNoProbe(now).Rows
	snap, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	in.Lanes, in.LanesErr = snap.Lanes, err
	in.LastLanding, in.LandingErr = lastTrunkCommit()
	open := donereceipt.OpenHandoffs(now)
	in.ReadyHeads = len(open)
	for _, h := range open {
		if in.OldestReady == "" {
			in.OldestReady = h.Branch + "@" + shortSHA(h.Head)
		}
	}
	in.ReadyKnown = true
	samplesPath := support.Path("ops_samples.jsonl")
	in.Samples, _ = opsmetrics.ReadSamples(samplesPath, now.Add(-opsmetrics.PaceWindow))
	in.Support = opsmetrics.SupportSize(support.Dir(), 2*time.Second, 200000)
	dailyPath := support.Path("metrics_daily.jsonl")
	in.PrevDaily, _ = opsmetrics.ReadDaily(dailyPath, now.UTC().Format("2006-01-02"))
	r := opsmetrics.Collect(in)
	if record && !recentSample(in.Samples, now, 15*time.Minute) {
		// At most one sample set per 15 min, so frequent Admiral reads do
		// not grow the file without bound.
		_ = opsmetrics.AppendSamples(samplesPath, opsmetrics.SamplesFor(r))
		_, _ = opsmetrics.AppendDaily(dailyPath, r, now)
	}
	return r
}

// admiralOpsSource feeds the Admiral's fleet-metrics triggers.
func admiralOpsSource() (*rules.OpsSnapshot, error) {
	r := collectOps(time.Now(), true)
	return &r.Snapshot, nil
}

// cmdMetricsOps prints the ops rollup (`metrics --ops`).
func cmdMetricsOps(asJSON bool) int {
	r := collectOps(time.Now(), false)
	if asJSON {
		b, err := json.MarshalIndent(map[string]any{"ops": r}, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println(string(b))
		return 0
	}
	fmt.Printf("Fleet metrics (as of %s)\n", r.AsOf)
	for k, f := range r.Fields {
		fmt.Printf("  %-24s %v  [%s]\n", k, f.Value, f.Source)
	}
	for _, a := range r.Accounts {
		used, rate := "?", "?"
		if a.UsedPct != nil {
			used = fmt.Sprintf("%.0f%%", *a.UsedPct)
		}
		if a.RatePerHour != nil {
			rate = fmt.Sprintf("%.1f%%/h", *a.RatePerHour)
		}
		fmt.Printf("  %-30s %-6s %s  pace %s\n", a.Provider+"/"+a.Account, a.Window, used, rate)
	}
	for _, u := range r.Unavailable {
		fmt.Printf("  unavailable: %s\n", u)
	}
	return 0
}

func recentSample(samples []opsmetrics.Sample, now time.Time, within time.Duration) bool {
	for _, x := range samples {
		if t, err := time.Parse(time.RFC3339, x.At); err == nil && now.Sub(t) < within {
			return true
		}
	}
	return false
}

// lastTrunkCommit is the commit time of main in the primary Commandem
// checkout: the last landing. Zero with an error when it cannot be read.
func lastTrunkCommit() (time.Time, error) {
	cfgs, err := registry.Load()
	if err != nil {
		return time.Time{}, err
	}
	dir := ""
	for _, c := range cfgs {
		if c.Name == "Commandem" {
			dir = c.WorkingDir
		}
	}
	// Absent, not unreadable: on a fresh machine there is no registered
	// Commandem checkout or no main yet, so there is nothing to report and
	// T18 must not fire. Only a failed read of an existing main is an error.
	if dir == "" {
		return time.Time{}, nil
	}
	if exec.Command("git", "-C", dir, "rev-parse", "--verify", "--quiet", "refs/heads/main").Run() != nil {
		return time.Time{}, nil
	}
	out, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%cI", "main").Output()
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, strings.TrimSpace(string(out)))
}
