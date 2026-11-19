package squadron

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DefaultWaitersDir is where heavy.sh records one ticket file per waiting
// build. heavy.sh waits on lockf locks with no ticket of its own, so this
// directory is the only record of who is queued and in what order.
// COMMANDEM_HEAVY_WAITERS_DIR overrides it (heavy.sh and tests).
func DefaultWaitersDir() string {
	if d := os.Getenv("COMMANDEM_HEAVY_WAITERS_DIR"); d != "" {
		return d
	}
	return "/tmp/commandem-heavy-waiters"
}

// Waiter is one queued heavy.sh build.
type Waiter struct {
	PID   int
	Label string
	CWD   string
	Since time.Time
}

// ReadWaiters lists the live waiters in queue order (oldest ticket first).
// A ticket whose process is gone (alive reports false) is skipped, so killing
// the first waiter promotes the second without any cleanup step. Ticket format:
// one KEY=VALUE per line (pid, label, cwd). Unreadable tickets are ignored.
func ReadWaiters(dir string, alive func(pid int) bool) []Waiter {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type ticket struct {
		w    Waiter
		name string
	}
	var ts []ticket
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		w := Waiter{Since: info.ModTime().UTC()}
		for _, line := range strings.Split(string(b), "\n") {
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			switch strings.TrimSpace(k) {
			case "pid":
				w.PID, _ = strconv.Atoi(strings.TrimSpace(v))
			case "label":
				w.Label = strings.TrimSpace(v)
			case "cwd":
				w.CWD = strings.TrimSpace(v)
			}
		}
		if w.PID <= 0 || (alive != nil && !alive(w.PID)) {
			continue
		}
		ts = append(ts, ticket{w, e.Name()})
	}
	sort.SliceStable(ts, func(i, j int) bool {
		if !ts[i].w.Since.Equal(ts[j].w.Since) {
			return ts[i].w.Since.Before(ts[j].w.Since)
		}
		return ts[i].name < ts[j].name
	})
	out := make([]Waiter, len(ts))
	for i, t := range ts {
		out[i] = t.w
	}
	return out
}

// WaitFor finds the member's place in the queue: by the build label it
// reported, else by a waiter whose cwd is inside its workbench. position is
// 1-based among live waiters.
func WaitFor(ws []Waiter, m Member) (position, of int, ok bool) {
	for i, w := range ws {
		if (m.BuildLabel != "" && w.Label == m.BuildLabel) ||
			(m.WorkbenchDir != "" && w.CWD != "" && (w.CWD == m.WorkbenchDir || strings.HasPrefix(w.CWD, strings.TrimSuffix(m.WorkbenchDir, "/")+"/"))) {
			return i + 1, len(ws), true
		}
	}
	return 0, len(ws), false
}
