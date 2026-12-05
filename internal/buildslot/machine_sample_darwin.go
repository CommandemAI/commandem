//go:build darwin

package buildslot

import (
	"context"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func sampleMachineResources(ctx context.Context) MachineSample {
	ctx, cancel := context.WithTimeout(ctx, 1450*time.Millisecond)
	defer cancel()

	// The first reading spans the lifetime of the counters. The second is the
	// one-second delta, using the same window as the macOS lane gate.
	// iostat avoids the process enumeration that makes top costly under load.
	cmd := exec.CommandContext(ctx, "/usr/sbin/iostat", "-C", "-n", "0", "-c", "2", "-w", "1")
	cmd.Env = []string{"LC_ALL=C"}
	out, cpuErr := cmd.Output()

	var sample MachineSample
	if cpuErr == nil {
		sample.CPUIdle, sample.CPUKnown = parseDarwinCPUIdle(string(out))
	}
	if level, err := unix.SysctlUint32("kern.memorystatus_vm_pressure_level"); err == nil {
		sample.MemoryCritical, sample.MemoryKnown = darwinMemoryPressure(level)
	}
	return sample
}

func parseDarwinCPUIdle(output string) (float64, bool) {
	var reading []string
	count := 0
	header := false
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) >= 3 && fields[0] == "us" && fields[1] == "sy" && fields[2] == "id" {
			header = true
			continue
		}
		if header {
			reading = fields
			count++
		}
	}
	if count < 2 || len(reading) < 3 {
		return 0, false
	}
	idle, err := strconv.ParseFloat(reading[2], 64)
	if err != nil || math.IsNaN(idle) || idle < 0 || idle > 100 {
		return 0, false
	}
	return idle, true
}

func darwinMemoryPressure(level uint32) (critical, known bool) {
	switch level {
	case 1, 2:
		return false, true
	case 4:
		return true, true
	default:
		return false, false
	}
}
