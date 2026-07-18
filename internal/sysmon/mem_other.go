//go:build !darwin

package sysmon

import (
	"os"
	"strconv"
	"strings"
)

// freeRAMGB reads MemAvailable from /proc/meminfo on linux. The bool is false
// when unavailable (not linux, or the field is missing) -- distinct from a
// genuine ~0 free, so the caller doesn't misreport a full machine.
func freeRAMGB() (float64, bool) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "MemAvailable:"); ok {
			f := strings.Fields(v)
			if len(f) >= 1 {
				if kb, err := strconv.ParseUint(f[0], 10, 64); err == nil {
					return float64(kb) * 1024 / (1 << 30), true
				}
			}
		}
	}
	return 0, false
}
