package diag

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Runner runs one external tool and returns its combined output. The real one
// shells out; tests inject a fake so no process is sampled.
type Runner interface {
	Run(name string, args ...string) ([]byte, error)
}

// LagOptions configures one lag capture.
type LagOptions struct {
	Dir     string // <support>/diagnostics/lag
	PID     int    // 0 finds the running app
	Seconds int    // sample duration (default 10)
	Now     func() time.Time
	Run     Runner
}

// LagResult names the files a capture wrote.
type LagResult struct {
	PID      int      `json:"pid"`
	Seconds  int      `json:"seconds"`
	Sample   string   `json:"sample"`
	Snapshot string   `json:"snapshot"`
	Notes    []string `json:"notes"`
}

const appSuffix = "/Contents/MacOS/Commandem"

// FindAppPID picks the app process out of `ps -axo pid=,command=` output. An
// installed /Applications bundle wins over any other build that is running.
func FindAppPID(psOut string) (int, error) {
	best, bestInstalled := 0, false
	for _, line := range strings.Split(psOut, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		cmd := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), f[0]))
		if !strings.HasSuffix(cmd, appSuffix) {
			continue
		}
		installed := strings.HasPrefix(cmd, "/Applications/")
		if best == 0 || (installed && !bestInstalled) {
			best, bestInstalled = pid, installed
		}
	}
	if best == 0 {
		return 0, errors.New("the Commandem app is not running")
	}
	return best, nil
}

// CaptureLag takes a `sample` of the app and a CPU snapshot (ps, per-thread ps),
// writing both under o.Dir. It never activates the app and never needs root:
// sample reads a same-user process, and spindump (which needs root) is not used.
func CaptureLag(o LagOptions) (LagResult, error) {
	if o.Seconds <= 0 {
		o.Seconds = 10
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	res := LagResult{PID: o.PID, Seconds: o.Seconds}
	if res.PID == 0 {
		out, err := o.Run.Run("ps", "-axo", "pid=,command=")
		if err != nil {
			return res, fmt.Errorf("list processes: %w", err)
		}
		pid, err := FindAppPID(string(out))
		if err != nil {
			return res, err
		}
		res.PID = pid
	}
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return res, err
	}
	stamp := o.Now().UTC().Format("2006-01-02T15-04-05Z")
	pid := strconv.Itoa(res.PID)

	// Snapshot first (cheap): a sample of a healthy second tells nothing without
	// the CPU the process was burning when it was taken.
	var snap strings.Builder
	snap.WriteString("captured " + o.Now().UTC().Format(time.RFC3339) + " pid " + pid + "\n\n")
	for _, step := range [][]string{
		{"-o", "pid,%cpu,%mem,rss,vsz,etime,state,command", "-p", pid},
		{"-M", "-p", pid},
	} {
		out, err := o.Run.Run("ps", step...)
		snap.WriteString("$ ps " + strings.Join(step, " ") + "\n")
		snap.Write(out)
		if err != nil {
			snap.WriteString("(failed: " + err.Error() + ")\n")
			res.Notes = append(res.Notes, "ps "+step[0]+" failed: "+err.Error())
		}
		snap.WriteString("\n")
	}
	res.Snapshot = filepath.Join(o.Dir, "lag_"+stamp+"_snapshot.txt")
	if err := os.WriteFile(res.Snapshot, []byte(snap.String()), 0o600); err != nil {
		return res, err
	}

	out, err := o.Run.Run("/usr/bin/sample", pid, strconv.Itoa(o.Seconds), "-mayDie")
	res.Sample = filepath.Join(o.Dir, "lag_"+stamp+"_sample.txt")
	if werr := os.WriteFile(res.Sample, out, 0o600); werr != nil {
		return res, werr
	}
	if err != nil {
		return res, fmt.Errorf("sample %s: %w", pid, err)
	}
	pruneLag(o.Dir, 10)
	return res, nil
}

// pruneLag keeps the newest `keep` capture pairs (2 files each) so repeated
// captures cannot grow diagnostics/ without bound.
func pruneLag(dir string, keep int) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "lag_") {
			names = append(names, e.Name())
		}
	}
	// Names embed a sortable UTC stamp, so lexical order is chronological.
	for len(names) > keep*2 {
		_ = os.Remove(filepath.Join(dir, names[0]))
		names = names[1:]
	}
}
