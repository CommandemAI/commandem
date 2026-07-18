//go:build darwin

package sysmon

import (
	"os/exec"
	"strconv"
	"strings"
)

// freeRAMGB approximates available memory on darwin from `vm_stat`: (free +
// inactive + speculative) pages * page size. Inactive counts as reclaimable,
// matching how macOS reports "available". The bool is false ONLY when the read
// fails -- distinct from a genuine ~0 free (a full machine), so the caller
// doesn't misreport a saturated machine as "no memory pressure".
func freeRAMGB() (float64, bool) {
	out, err := exec.Command("vm_stat").Output()
	if err != nil {
		return 0, false
	}
	pageSize := 16384.0 // Apple Silicon default; refined from the header below
	var freePages, inactive, spec float64
	for _, line := range strings.Split(string(out), "\n") {
		if i := strings.Index(line, "page size of "); i >= 0 {
			f := strings.Fields(line[i+len("page size of "):])
			if len(f) > 0 {
				if v, err := strconv.ParseFloat(f[0], 64); err == nil && v > 0 {
					pageSize = v
				}
			}
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(val), "."), 64)
		if err != nil {
			continue
		}
		switch {
		case strings.Contains(key, "Pages free"):
			freePages = n
		case strings.Contains(key, "Pages inactive"):
			inactive = n
		case strings.Contains(key, "Pages speculative"):
			spec = n
		}
	}
	return (freePages + inactive + spec) * pageSize / (1 << 30), true
}
