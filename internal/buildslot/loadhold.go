package buildslot

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Load hold (2026-11-30 owner decision). Trigger: builders repeatedly started
// test runs at 1-minute load 43-47 because the load limit was instruction-only.
// Mechanism: a NEW job at the head of the queue is kept waiting while the load
// is above a threshold that scales with cores (default 2.5 x logical CPUs, 40
// on a 16-core Mac). Two exits keep a machine that is often busy for reasons
// outside Commandem (browsers, simulators) from starving builds:
//   - sole job: nothing else heavy is running and load is under a higher hard
//     ceiling (default 6 x cores), so non-build load never blocks the only job;
//   - starvation guard: after MaxWait (default 10 min) the job is admitted if
//     fewer than 2 heavy jobs run;
//   - extended guard: after ExtendedWaitFactor x MaxWait the job is admitted
//     whenever a slot is free (the slot limit is then the only cap).
//
// Running jobs are never touched. The outcome is recorded in the receipt.
const (
	DefaultLoadPerCore     = 2.5
	DefaultHardLoadPerCore = 6.0
	DefaultMaxWait         = 10 * time.Minute
	// ExtendedWaitFactor: after this many MaxWaits a head-of-queue job takes a
	// FREE slot even with 2 heavy jobs running. Without it the job waited
	// forever: the running jobs keep the load above the threshold themselves, so
	// neither the load nor the "fewer than 2 running" guard ever cleared, while
	// the slot list showed a free slot (a load-scaled limit above 2).
	ExtendedWaitFactor = 3

	EnvMaxLoad  = "COMMANDEM_SLOT_MAX_LOAD"  // absolute 1-minute load; "off" disables the hold
	EnvHardLoad = "COMMANDEM_SLOT_HARD_LOAD" // absolute ceiling for the sole-job exit
	EnvMaxWait  = "COMMANDEM_SLOT_MAX_WAIT"  // duration, e.g. 10m
)

// LoadPolicy is the effective hold configuration. Threshold 0 means no hold.
type LoadPolicy struct {
	Threshold float64
	Hard      float64
	MaxWait   time.Duration
	Source    string // disclosure of where the threshold came from
}

// PolicyFromEnv resolves the policy for a machine with cpus logical CPUs.
func PolicyFromEnv(cpus int) LoadPolicy {
	if cpus < 1 {
		cpus = runtime.NumCPU()
	}
	p := LoadPolicy{
		Threshold: DefaultLoadPerCore * float64(cpus),
		Hard:      DefaultHardLoadPerCore * float64(cpus),
		MaxWait:   DefaultMaxWait,
		Source:    fmt.Sprintf("default %.1f x %d CPUs", DefaultLoadPerCore, cpus),
	}
	if v := strings.TrimSpace(os.Getenv(EnvMaxLoad)); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			p.Threshold, p.Source = f, "env "+EnvMaxLoad
		} else if strings.EqualFold(v, "off") || v == "0" {
			p.Threshold, p.Source = 0, "env "+EnvMaxLoad+" (load hold disabled)"
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvHardLoad)); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			p.Hard = f
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvMaxWait)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			p.MaxWait = d
		}
	}
	if p.Hard < p.Threshold {
		p.Hard = p.Threshold
	}
	return p
}

// HoldInfo is what a held job records about its wait. Reason is empty when the
// job was never held.
type HoldInfo struct {
	Reason    string  // "load"
	Outcome   string  // "load dropped", "sole job", "starvation guard"
	Load      float64 // load at the last check before admission
	Threshold float64
	Running   int // heavy jobs running at admission
}

// holdDecision is the pure admission rule for a head-of-queue job.
// admit is false while the job must keep waiting; outcome names the exit.
func holdDecision(p LoadPolicy, load float64, running int, waited time.Duration) (admit bool, outcome string) {
	if p.Threshold <= 0 || load <= p.Threshold {
		return true, "load dropped"
	}
	if running == 0 && load < p.Hard {
		return true, "sole job"
	}
	if p.MaxWait > 0 && waited >= p.MaxWait && running < 2 {
		return true, "starvation guard"
	}
	if p.MaxWait > 0 && waited >= ExtendedWaitFactor*p.MaxWait {
		return true, "extended starvation guard" // the caller still needs a free slot
	}
	return false, ""
}

// releaseDecision is the admission rule for a release-priority job: it bypasses
// the adaptive hold but not the hard ceiling the starvation guard uses.
func releaseDecision(p LoadPolicy, load float64) (admit bool, outcome string) {
	if p.Threshold <= 0 || load <= p.Threshold {
		return true, "load dropped"
	}
	if p.Hard > 0 && load >= p.Hard {
		return false, ""
	}
	return true, "hold bypassed: release"
}

// Disclosure is the stderr line for an admission that overrode the threshold.
func (h HoldInfo) Disclosure(waited time.Duration) string {
	jobs := "jobs"
	if h.Running == 1 {
		jobs = "job"
	}
	switch h.Outcome {
	case "resource headroom recovered":
		return fmt.Sprintf("admitted after %s: resource headroom recovered", waited.Round(time.Second))
	case "starvation guard":
		return fmt.Sprintf("admitted after %s: load %.0f > %.0f, only %d %s running", waited.Round(time.Second), h.Load, h.Threshold, h.Running, jobs)
	case "hold bypassed: release":
		return fmt.Sprintf("admitted at release priority: load %.0f > %.0f, the load hold was bypassed (still under the hard ceiling)", h.Load, h.Threshold)
	case "extended starvation guard":
		return fmt.Sprintf("admitted after %s into a free slot: load %.0f > %.0f with %d %s running (extended starvation guard)", waited.Round(time.Second), h.Load, h.Threshold, h.Running, jobs)
	case "sole job":
		return fmt.Sprintf("admitted: load %.0f > %.0f but no other heavy job is running (under the hard ceiling)", h.Load, h.Threshold)
	}
	return fmt.Sprintf("admitted after %s: load dropped to %.0f", waited.Round(time.Second), h.Load)
}
