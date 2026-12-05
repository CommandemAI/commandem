package buildslot

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
)

const (
	DefaultMinCPUIdlePercent = 20
	// Indexing and OS services can inflate the load average while CPU is
	// available. Keep a separate, higher ceiling for runaway conditions.
	DefaultResourceHardLoadPerCore = 24
)

// ResourcePolicy admits heavy jobs by measured CPU headroom and memory
// pressure, with a separate runaway load ceiling.
type ResourcePolicy struct {
	MinCPUIdlePercent int
	HardLoad          float64
}

func ResourcePolicyFor(cpus, minCPUIdlePercent int) ResourcePolicy {
	if cpus < 1 {
		cpus = runtime.NumCPU()
	}
	if minCPUIdlePercent < 1 || minCPUIdlePercent > 100 {
		minCPUIdlePercent = DefaultMinCPUIdlePercent
	}
	hard := float64(cpus) * DefaultResourceHardLoadPerCore
	if configured, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv(EnvHardLoad)), 64); err == nil &&
		configured > 0 && !math.IsInf(configured, 0) {
		hard = configured
	}
	return ResourcePolicy{MinCPUIdlePercent: minCPUIdlePercent, HardLoad: hard}
}

// HoldReason reports the first unmet admission condition. An empty reason
// means the resource gate permits a new job, subject to FIFO and slot limits.
func (p ResourcePolicy) HoldReason(sample MachineSample) string {
	switch {
	case sample.Load > p.HardLoad:
		return fmt.Sprintf("load %.0f over ceiling %.0f", sample.Load, p.HardLoad)
	case !sample.MemoryKnown:
		return "memory pressure unavailable"
	case sample.MemoryCritical:
		return "memory pressure critical"
	case !sample.CPUKnown:
		return "cpu idle unavailable"
	case sample.CPUIdle < float64(p.MinCPUIdlePercent):
		return fmt.Sprintf("cpu idle %.1f%% < %d%%", sample.CPUIdle, p.MinCPUIdlePercent)
	default:
		return ""
	}
}
