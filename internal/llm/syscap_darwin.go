//go:build darwin

package llm

import (
	"encoding/binary"
	"syscall"
)

func ramBytes() uint64 {
	if o := envRAMOverride(); o > 0 {
		return uint64(o * (1 << 30))
	}
	// syscall.Sysctl returns the value as a raw byte string (trailing NULs
	// trimmed); hw.memsize is a native-order uint64.
	raw, err := syscall.Sysctl("hw.memsize")
	if err != nil {
		return 0
	}
	b := make([]byte, 8)
	copy(b, raw)
	return binary.LittleEndian.Uint64(b)
}

// loadAvg1 reads the 1-minute load average via sysctl vm.loadavg: a
// struct { uint32 ldavg[3]; int64 fscale } in native byte order.
func loadAvg1() float64 {
	raw, err := syscall.Sysctl("vm.loadavg")
	if err != nil || len(raw) < 12 {
		return 0
	}
	b := []byte(raw)
	// struct loadavg { fixpt_t ldavg[3]; long fscale; }: three uint32s
	// (12 bytes), 4 bytes alignment padding, then fscale as a 64-bit long at
	// offset 16. (First cut read fscale at offset 8 -- i.e. divided load[0]
	// by load[2] -- and reported 0.99 on a machine at load 10.41; verified
	// against `sysctl -n vm.loadavg` before trusting.) syscall.Sysctl trims
	// trailing NULs, so fall back to the kernel's canonical LSCALE (2048)
	// when the buffer comes back short.
	ld := binary.LittleEndian.Uint32(b[0:4])
	fscale := float64(2048)
	if len(b) >= 24 {
		if fs := binary.LittleEndian.Uint64(b[16:24]); fs > 0 {
			fscale = float64(fs)
		}
	}
	return float64(ld) / fscale
}
