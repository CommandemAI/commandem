//go:build !darwin

package sysmon

import (
	"os"
	"strconv"
	"strings"
)

// freeRAMGB reads MemAvailable from /proc/meminfo on linux (0 elsewhere).
func freeRAMGB() float64 {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "MemAvailable:"); ok {
			f := strings.Fields(v)
			if len(f) >= 1 {
				if kb, err := strconv.ParseUint(f[0], 10, 64); err == nil {
					return float64(kb) * 1024 / (1 << 30)
				}
			}
		}
	}
	return 0
}
