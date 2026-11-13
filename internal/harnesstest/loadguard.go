package harnesstest

import (
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Reading is one machine-load sample.
type Reading struct {
	Load1  float64 // 1-minute load average
	FreeGB float64 // free + inactive memory
}

// Guard enforces PREREGISTRATION 7: before each real run the 1-minute load is
// below MaxLoad and free+inactive memory exceeds the model size plus HeadGB;
// otherwise wait up to MaxWait, then report INFRA load_guard.
type Guard struct {
	MaxLoad float64
	HeadGB  float64
	MaxWait time.Duration
	Poll    time.Duration
	Read    func() (Reading, error)
	Sleep   func(time.Duration)
}

// DefaultGuard is the preregistered guard: load < half the cores, +16 GB.
func DefaultGuard() Guard {
	return Guard{MaxLoad: float64(runtime.NumCPU()) / 2, HeadGB: 16, MaxWait: 10 * time.Minute, Poll: 15 * time.Second, Read: ReadMachine, Sleep: time.Sleep}
}

// Wait blocks until the machine is quiet enough for a model of modelGB, and
// returns the reading that passed. After MaxWait it returns the last reading
// and an error naming load_guard.
func (g Guard) Wait(modelGB float64) (Reading, error) {
	var last Reading
	waited := time.Duration(0)
	for {
		r, err := g.Read()
		if err != nil {
			return r, fmt.Errorf("load_guard: cannot read machine load: %w", err)
		}
		last = r
		if r.Load1 < g.MaxLoad && r.FreeGB > modelGB+g.HeadGB {
			return r, nil
		}
		if waited >= g.MaxWait {
			return last, fmt.Errorf("load_guard: load %.1f (need < %.1f), free %.1f GB (need > %.1f) after waiting %s", r.Load1, g.MaxLoad, r.FreeGB, modelGB+g.HeadGB, waited)
		}
		g.Sleep(g.Poll)
		waited += g.Poll
	}
}

var loadRe = regexp.MustCompile(`[0-9]+\.[0-9]+`)

// ParseLoad1 reads the first number of `sysctl -n vm.loadavg` ("{ 1.2 1.3 1.4 }").
func ParseLoad1(s string) (float64, error) {
	m := loadRe.FindString(s)
	if m == "" {
		return 0, fmt.Errorf("no load average in %q", s)
	}
	return strconv.ParseFloat(m, 64)
}

var vmRe = regexp.MustCompile(`(?m)^(Pages free|Pages inactive):\s+(\d+)\.`)
var pageRe = regexp.MustCompile(`page size of (\d+) bytes`)

// ParseVMStat returns free+inactive memory in GB from `vm_stat` output.
func ParseVMStat(s string) (float64, error) {
	page := 4096.0
	if m := pageRe.FindStringSubmatch(s); m != nil {
		page, _ = strconv.ParseFloat(m[1], 64)
	}
	pages := 0.0
	found := 0
	for _, m := range vmRe.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.ParseFloat(m[2], 64)
		pages += n
		found++
	}
	if found == 0 {
		return 0, fmt.Errorf("no free/inactive pages in vm_stat output")
	}
	return pages * page / (1 << 30), nil
}

// ReadMachine samples the real machine (macOS; elsewhere /proc).
func ReadMachine() (Reading, error) {
	var r Reading
	out, err := exec.Command("sysctl", "-n", "vm.loadavg").Output()
	if err != nil {
		return r, err
	}
	if r.Load1, err = ParseLoad1(string(out)); err != nil {
		return r, err
	}
	vm, err := exec.Command("vm_stat").Output()
	if err != nil {
		return r, err
	}
	r.FreeGB, err = ParseVMStat(string(vm))
	return r, err
}

// Summary renders a reading for meta.json.
func (r Reading) String() string {
	return fmt.Sprintf("load1=%.2f free_gb=%.1f", r.Load1, r.FreeGB)
}

var _ = strings.TrimSpace
