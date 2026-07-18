// Package sysmon reads machine compute pressure -- load, cores, memory, and the
// heaviest processes -- and attributes those processes to registered projects
// where it can. It's the "why is it laggy?" question answered in code: the
// cross-project attention thesis extended from repo state to the machine.
//
// Roots: three 2026-07 incidents where the user asked "why is it lagging?" and
// the answer was compute pressure diagnosed by hand -- a training job pinning a
// core, parallel rebuild bursts, orphaned proxies holding RAM. Commandem should
// say that itself.
//
// Free + deterministic: one `ps` snapshot + the load/RAM readers already in
// internal/llm/syscap.go. No polling daemon (a verb/tick reads it on demand).
package sysmon

import (
	"bufio"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Process is one heavy process in the snapshot.
type Process struct {
	PID     int     `json:"pid"`
	CPU     float64 `json:"cpu_pct"`           // %CPU (can exceed 100 across cores)
	RSSMB   float64 `json:"rss_mb"`            // resident memory
	Command string  `json:"command"`           // short command name
	Full    string  `json:"-"`                 // full argv (for attribution; not serialized)
	Project string  `json:"project,omitempty"` // attributed registered project, if any
	Ours    bool    `json:"ours"`              // a commandem-spawned process
}

// Snapshot is the machine pressure reading.
type Snapshot struct {
	Load1       float64   `json:"load_1"`
	Cores       int       `json:"cores"`
	LoadPerCore float64   `json:"load_per_core"`
	MemUsedPct  float64   `json:"mem_used_pct"`
	Saturated   bool      `json:"saturated"`
	Top         []Process `json:"top"`
}

// saturationThreshold: load/core above this reads as "the machine is under
// pressure". 0.6, matching llm.SaturationNote -- interactive machines degrade
// well before all-cores-busy (calibrated from the 2026-07-17 incident).
const saturationThreshold = 0.6

// Read takes a machine snapshot: load, memory, and the top-N processes by CPU,
// each attributed to a registered project when its command line lives under
// that project's working_dir. topN caps the process list.
func Read(topN int) Snapshot {
	cores := runtime.NumCPU()
	load := llm.LoadAvg1() // exported reader (see syscap)
	s := Snapshot{
		Load1:       load,
		Cores:       cores,
		LoadPerCore: safeDiv(load, float64(cores)),
		MemUsedPct:  memUsedPct(),
	}
	s.Saturated = s.LoadPerCore > saturationThreshold
	s.Top = attribute(topProcesses(topN))
	return s
}

func safeDiv(a, b float64) float64 {
	if b <= 0 {
		return 0
	}
	return a / b
}

// topProcesses parses `ps` for the heaviest processes by CPU. `ps` is on every
// unix (darwin + linux), so this is the portable path -- no per-OS syscalls.
//
// Only the FIRST three columns (pid, %cpu, rss) are space-free numerics; the
// command that follows can itself contain spaces (a path like /Applications/
// Google Chrome.app/... AND its arguments), which is why this splits off exactly
// three leading fields and keeps the whole remainder as the command rather than
// Fields()-ing the line (that produced "Go"/"Fi"/"Library" fragments).
//
// `command=` (not `comm=`) is deliberate: attribute() matches a process to a
// project by the working_dir / project-name appearing in the command line, and
// comm= is only the executable PATH -- it never carries the `<proj>` arg of a
// `commandem chat <proj>` or the repo cwd of an interpreter run, so attribution
// silently failed. -ww disables ps's truncation so the full argv survives.
func topProcesses(n int) []Process {
	out, err := exec.Command("ps", "-Awwo", "pid=,%cpu=,rss=,command=").Output()
	if err != nil {
		return nil
	}
	var procs []Process
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		pid, cpu, rssKB, comm, ok := parsePSLine(sc.Text())
		if !ok || pid == 0 || cpu <= 0 {
			continue
		}
		procs = append(procs, Process{
			PID: pid, CPU: cpu, RSSMB: rssKB / 1024,
			Command: shortName(comm), Full: comm,
		})
	}
	sort.Slice(procs, func(i, j int) bool { return procs[i].CPU > procs[j].CPU })
	if len(procs) > n {
		procs = procs[:n]
	}
	return procs
}

// parsePSLine peels the three leading numeric columns off a `ps` line and
// returns the untouched remainder as the command (which may contain spaces).
func parsePSLine(line string) (pid int, cpu, rssKB float64, comm string, ok bool) {
	rest := strings.TrimSpace(line)
	var pidStr, cpuStr, rssStr string
	pidStr, rest, ok = nextField(rest)
	if !ok {
		return
	}
	cpuStr, rest, ok = nextField(rest)
	if !ok {
		return
	}
	rssStr, rest, ok = nextField(rest)
	if !ok {
		return
	}
	pid, err1 := strconv.Atoi(pidStr)
	cpu, err2 := strconv.ParseFloat(cpuStr, 64)
	rssKB, err3 := strconv.ParseFloat(rssStr, 64)
	comm = strings.TrimSpace(rest)
	ok = err1 == nil && err2 == nil && err3 == nil && comm != ""
	return
}

// nextField splits the first whitespace-delimited token off s, returning it and
// the remainder (leading whitespace trimmed).
func nextField(s string) (field, rest string, ok bool) {
	s = strings.TrimLeft(s, " \t")
	i := strings.IndexAny(s, " \t")
	if i < 0 {
		return s, "", s != ""
	}
	return s[:i], s[i+1:], true
}

func shortName(path string) string {
	return filepath.Base(strings.TrimSpace(path))
}

// attribute tags each process with the registered project whose working_dir
// its command line lives under (a training binary under a repo's build cache,
// a `commandem chat <proj>`, an editor opened on the repo). Best-effort by path
// containment -- honest heuristic, not exhaustive.
func attribute(procs []Process) []Process {
	cfgs, _ := registry.Load()
	type proj struct{ name, dir string }
	var projects []proj
	for _, c := range cfgs {
		if d := strings.TrimSpace(c.WorkingDir); d != "" {
			projects = append(projects, proj{c.Name, filepath.Clean(d)})
		}
	}
	// Longer working_dir first, so a nested project wins over its parent.
	sort.Slice(projects, func(i, j int) bool { return len(projects[i].dir) > len(projects[j].dir) })

	for i := range procs {
		hay := procs[i].Full
		if strings.Contains(hay, "go/bin/commandem") || strings.Contains(procs[i].Command, "commandem") {
			procs[i].Ours = true
		}
		// A cargo/build cache keyed by project name (…/cargo-targets/<name>/…)
		// or a path under the project's working_dir both attribute.
		for _, p := range projects {
			if p.dir != "" && strings.Contains(hay, p.dir) {
				procs[i].Project = p.name
				break
			}
			// name token in a build-cache path (…/<name>/release/…): match on a
			// path segment, not a bare substring, to avoid false hits.
			if p.name != "" && containsPathSegment(hay, p.name) {
				procs[i].Project = p.name
				break
			}
		}
	}
	return procs
}

// containsPathSegment reports whether name appears as a full path segment in s
// (…/name/… or …/name at the end), case-insensitively -- so "hearthsim"
// matches …/cargo-targets/hearthsim/release/… but not "hearthsimulator".
func containsPathSegment(s, name string) bool {
	ls, ln := strings.ToLower(s), strings.ToLower(name)
	for _, seg := range strings.Split(ls, "/") {
		if seg == ln {
			return true
		}
	}
	return false
}

// memUsedPct returns used physical memory as a percentage (0 if unknown). A
// genuinely full machine (free ~0) reports ~100%, NOT 0 -- only an unavailable
// reader returns 0, so a saturated machine isn't misread as "no pressure".
func memUsedPct() float64 {
	total := llm.SystemRAMGB()
	if total <= 0 {
		return 0
	}
	free, ok := freeRAMGB()
	if !ok {
		return 0 // reader failed -> genuinely unknown
	}
	used := total - free
	if used < 0 {
		return 0 // free > total shouldn't happen; clamp
	}
	return used / total * 100
}
