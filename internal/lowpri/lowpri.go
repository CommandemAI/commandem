// Package lowpri self-demotes commandem's BATCH fan-outs to background
// scheduling priority, so the tool that coordinates the fleet can never
// starve its own cockpit.
//
// Field conviction (2026-08-14 05:19Z): a `commandem health --apply` sweep
// across 43 repos at DEFAULT priority saturated all 16 cores (load 16-17/16c)
// and the menubar app wedged >30s with the full instrument stack reading
// "starved, not stuck" -- views=none, layout=+0/s (zero content-layout
// passes), milliseconds of app work, machine pegged. The complementary arm
// was already measured in the 2026-08-13 starvation A/B: the SAME saturation
// at nice-19 produced ZERO wedges in 12 runs -- macOS shields interactive
// work from niced load. So batch work at nice 19 costs nothing on an idle
// machine (nice does not confine to efficiency cores; idle P-cores still
// run it) and yields exactly when the owner's GUI needs the cores.
//
// Deliberately plain setpriority(2), NOT Darwin's PRIO_DARWIN_BG QoS band:
// background QoS confines to efficiency cores and throttles I/O, which
// would slow an idle-machine sweep for no protection gain over nice.
//
// Opt-out: COMMANDEM_NO_DEMOTE=1 (CI runners that ARE dedicated machines,
// or measuring). Disclosed on stderr once per process, per the
// escape-hatch doctrine.
package lowpri

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"syscall"
)

// niceLevel is the demotion target. 19 is the value the starvation A/B
// proved harmless to the GUI (0/12 wedges under full nice-19 saturation).
const niceLevel = 19

var once sync.Once

// Demote drops this process -- and every child it subsequently spawns, which
// inherit the nice value -- to background priority. Call it at the entry of
// a BATCH fan-out (a multi-project sweep, a bulk scan), never on the hot
// status path. Idempotent; a refused request is disclosed without changing
// the caller's outcome. The reported priority distinguishes an inherited
// background priority from a process that could not be demoted at all.
func Demote(reason string) {
	demote(reason, &once, os.Stderr, setPriority, currentPriority)
}

// DemoteQuiet is Demote for an interactive run: a successful demotion prints
// nothing (the caller's output would only be noise before a prompt), while a
// refused request is still disclosed. The demotion itself is identical.
func DemoteQuiet(reason string) {
	demoteQuiet(reason, true, &once, os.Stderr, setPriority, currentPriority)
}

type priorityState struct {
	name  string
	value int
}

func demote(reason string, once *sync.Once, out io.Writer, set func() error, current func() (priorityState, error)) {
	demoteQuiet(reason, false, once, out, set, current)
}

func demoteQuiet(reason string, quiet bool, once *sync.Once, out io.Writer, set func() error, current func() (priorityState, error)) {
	if os.Getenv("COMMANDEM_NO_DEMOTE") == "1" {
		return
	}
	once.Do(func() {
		if err := set(); err == nil {
			if quiet {
				return
			}
			fmt.Fprintf(out,
				"commandem: %s runs at background priority so it cannot starve the GUI (COMMANDEM_NO_DEMOTE=1 opts out)\n",
				reason)
		} else {
			code := "unknown"
			var errno syscall.Errno
			if errors.As(err, &errno) {
				code = fmt.Sprint(uint64(errno))
			}
			state, queryErr := current()
			priority := fmt.Sprintf("current_%s=%d", state.name, state.value)
			if queryErr != nil {
				priority = fmt.Sprintf("current_%s=unknown (priority query: %q)", state.name, queryErr)
			}
			fmt.Fprintf(out,
				"commandem: %s background priority request refused: errno=%s (%q); %s (COMMANDEM_NO_DEMOTE=1 opts out)\n",
				reason, code, err, priority)
		}
	})
}
