//go:build !darwin

package llm

import (
	"os"
	"strconv"
	"strings"
)

func ramBytes() uint64 {
	if o := envRAMOverride(); o > 0 {
		return uint64(o * (1 << 30))
	}
	// Linux: /proc/meminfo "MemTotal: N kB". Other platforms: unknown (0),
	// which disables fit verdicts gracefully.
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "MemTotal:"); ok {
			f := strings.Fields(v)
			if len(f) >= 1 {
				if kb, err := strconv.ParseUint(f[0], 10, 64); err == nil {
					return kb * 1024
				}
			}
		}
	}
	return 0
}

func loadAvg1() float64 {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(data))
	if len(f) < 1 {
		return 0
	}
	l, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return 0
	}
	return l
}
