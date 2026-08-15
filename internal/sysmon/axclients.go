package sysmon

// Accessibility-client enumeration: WHO is capable of taxing this machine's UI.
//
// WHY THIS EXISTS -- it is the diagnostic that would have shortened a five-week
// investigation to one line. The 2026-07/08 freeze campaign spent five weeks
// bisecting SwiftUI view code. Every view-level lever was eventually refuted or
// found unreachable, and the one variable that actually moved the wedge rate was
// ENVIRONMENTAL: an attached accessibility client (measured 5/6 arms wedged with
// one attached vs 1/6 without, Fisher p=0.04). An assistive client -- a screen
// reader, but equally a window manager, input tracker, macro tool or automation
// agent -- forces the app out of lazy layout and its attribute reads are
// serviced ON THE TARGET'S MAIN THREAD. Measured on this machine: ~1109 elements
// at 280-450ms per full traversal, repeated by any continuous poller.
//
// Nobody can act on that without knowing WHO holds the grant. macOS records it,
// so commandem reads it and says so.
//
// THE HONESTY RULE, enforced at every call site: holding the grant is NOT proof
// of traversing our app. macOS exposes no API for "who is reading me", so this
// enumerates CAPABILITY, never activity. Every surface must say "may be" /
// "capable of" and never accuse. See AXClients.Note.
//
// CONSTRAINTS, all deliberate:
//   - READ-ONLY. The database is opened read-only and never written. Changing a
//     TCC grant is authority this project does not take.
//   - NO ROOT, NO PROMPT, NO FULL DISK ACCESS. The file is mode 0644
//     root:wheel, so a normal user read succeeds (verified 2026-08-15).
//   - DISCLOSED SKIP, never a silent empty. If macOS tightens the file, or
//     sqlite3 is absent, the report carries a reason and the caller prints it.
//     A silent empty result is this campaign's own recurring failure mode.
//   - ONLY kTCCServiceAccessibility. The rest of the TCC table (camera, mic,
//     screen recording, ...) is none of our business and is never queried.

import (
	"context"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// tccDBPath is the system TCC store. World-readable (0644 root:wheel) on macOS
// through at least 26.x; if that changes, Scan degrades to a disclosed skip.
const tccDBPath = "/Library/Application Support/com.apple.TCC/TCC.db"

// TraversalCostNote is the measured cost of one full accessibility traversal of
// the Commandem window on the machine this was calibrated on. Carried in the
// report so a user can judge the magnitude instead of taking "may be taxing" on
// faith. Not a live measurement -- labelled as measured, not current.
const TraversalCostNote = "a full accessibility traversal of this app measured ~1109 elements at 280-450ms, serviced on the app's main thread"

// AXClient is one app holding the accessibility grant.
type AXClient struct {
	// ID is the TCC client identifier: usually a bundle id
	// ("com.microsoft.VSCode"), sometimes an absolute path for unbundled tools.
	ID string `json:"id"`
	// Name is the human-facing short name derived from ID.
	Name string `json:"name"`
	// Running reports whether a process matching this client is alive NOW.
	// This is the cross-reference that turns a static grant list into an
	// actionable one.
	Running bool `json:"running"`
	// PIDs of the matching running processes (empty when not running).
	PIDs []int `json:"pids,omitempty"`
}

// AXClients is the enumeration result.
type AXClients struct {
	// Supported is false off macOS (clean no-op, not an error).
	Supported bool `json:"supported"`
	// SkipReason is non-empty when the scan could not run. ALWAYS surfaced by
	// callers -- the disclosed-skip rule.
	SkipReason string `json:"skip_reason,omitempty"`
	// Granted is every app holding kTCCServiceAccessibility (auth_value=2),
	// sorted running-first then by name.
	Granted []AXClient `json:"granted,omitempty"`
	// Note is the honesty caveat, carried in the payload so a JSON consumer
	// cannot render the list without it.
	Note string `json:"note,omitempty"`
}

// RunningClients returns just the granted-and-running subset -- the ones worth
// naming when the UI is wedging.
func (a AXClients) RunningClients() []AXClient {
	out := make([]AXClient, 0, len(a.Granted))
	for _, c := range a.Granted {
		if c.Running {
			out = append(out, c)
		}
	}
	return out
}

// Names returns the short names of the running clients, for a one-line summary.
func (a AXClients) Names() []string {
	var out []string
	for _, c := range a.RunningClients() {
		out = append(out, c.Name)
	}
	return out
}

// ScanAXClients enumerates accessibility grants and cross-references them
// against running processes. Free and deterministic: one sqlite3 read plus one
// `ps` snapshot, no daemon, no polling.
func ScanAXClients(ctx context.Context) AXClients {
	if runtime.GOOS != "darwin" {
		return AXClients{Supported: false,
			SkipReason: "accessibility grants are a macOS concept; nothing to read here"}
	}
	res := AXClients{Supported: true, Note: axHonestyNote}

	// sqlite3 ships with macOS. Shelling it keeps the dep discipline (the same
	// reasoning as gh/git/claude) -- a pure-Go sqlite driver for one read-only
	// SELECT would be a large dependency for a diagnostic.
	if _, err := exec.LookPath("sqlite3"); err != nil {
		res.SkipReason = "sqlite3 not found on PATH, so the accessibility grant list can't be read"
		return res
	}

	// file: URI with mode=ro + immutable=1 -- read-only by construction, and
	// immutable avoids touching -wal/-shm sidecars we have no business writing.
	uri := "file:" + tccDBPath + "?mode=ro&immutable=1"
	cmd := exec.CommandContext(ctx, "sqlite3", "-readonly", uri,
		"select client, auth_value from access where service='kTCCServiceAccessibility';")
	out, err := cmd.Output()
	if err != nil {
		// The most likely future cause is macOS tightening the file's mode.
		// Disclose it; never return a silent empty list.
		res.SkipReason = "couldn't read the TCC database (" + tccDBPath +
			"); macOS may have tightened it. No root workaround is offered by design."
		return res
	}

	granted := parseAXGrants(string(out))
	if len(granted) == 0 {
		res.SkipReason = "no apps currently hold the accessibility grant"
		return res
	}

	running := runningCommandIndex(ctx)
	for i := range granted {
		granted[i].PIDs = matchRunning(granted[i].ID, running)
		granted[i].Running = len(granted[i].PIDs) > 0
	}
	sort.SliceStable(granted, func(i, j int) bool {
		if granted[i].Running != granted[j].Running {
			return granted[i].Running // running first -- the actionable ones
		}
		return strings.ToLower(granted[i].Name) < strings.ToLower(granted[j].Name)
	})
	res.Granted = granted
	return res
}

const axHonestyNote = "holding the grant means an app CAN read this app's UI, not that it is doing so; macOS exposes no way to see who is actually reading. " + TraversalCostNote + "."

// parseAXGrants turns sqlite3's pipe-delimited rows into granted clients.
// auth_value 2 is "allowed"; 0/1 are denied/unknown and are dropped, so the
// list is only apps that actually hold the grant. Pure, so it is unit-tested
// without a database.
func parseAXGrants(raw string) []AXClient {
	seen := map[string]bool{}
	var out []AXClient
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// A client id can itself contain '|' only in pathological cases; split
		// from the RIGHT so the trailing auth_value is always the last field.
		i := strings.LastIndex(line, "|")
		if i < 0 {
			continue
		}
		id := strings.TrimSpace(line[:i])
		auth, err := strconv.Atoi(strings.TrimSpace(line[i+1:]))
		if err != nil || auth != 2 || id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, AXClient{ID: id, Name: axShortName(id)})
	}
	return out
}

// axShortName makes a TCC client id human-facing: the last dotted component of
// a bundle id ("com.hnc.Discord" -> "Discord"), or the basename of a path.
func axShortName(id string) string {
	if strings.HasPrefix(id, "/") {
		if i := strings.LastIndex(id, "/"); i >= 0 && i+1 < len(id) {
			return id[i+1:]
		}
		return id
	}
	if i := strings.LastIndex(id, "."); i >= 0 && i+1 < len(id) {
		return id[i+1:]
	}
	return id
}

// runningCommandIndex snapshots running processes as pid -> full argv.
func runningCommandIndex(ctx context.Context) map[int]string {
	idx := map[int]string{}
	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,command=").Output()
	if err != nil {
		return idx
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		sp := strings.IndexByte(line, ' ')
		if sp <= 0 {
			continue
		}
		pid, err := strconv.Atoi(line[:sp])
		if err != nil {
			continue
		}
		idx[pid] = strings.TrimSpace(line[sp+1:])
	}
	return idx
}

// matchRunning finds processes belonging to a TCC client id.
//
// Matching is deliberately CONSERVATIVE. A bundle id rarely appears in argv, so
// the app's own name is matched inside a .app bundle path -- which is how a
// running GUI app is identifiable from `ps` without extra privileges. A short
// or generic name is skipped rather than risk naming an innocent process: this
// feature accuses nobody, so a false positive is worse than a miss.
func matchRunning(id string, index map[int]string) []int {
	var pids []int
	if strings.HasPrefix(id, "/") {
		for pid, cmd := range index {
			if strings.HasPrefix(cmd, id) {
				pids = append(pids, pid)
			}
		}
		sort.Ints(pids)
		return pids
	}
	name := axShortName(id)
	if len(name) < 4 {
		return nil // too generic to match safely
	}
	needle := "/" + strings.ToLower(name) + ".app/"
	for pid, cmd := range index {
		lc := strings.ToLower(cmd)
		if strings.Contains(lc, needle) || strings.Contains(lc, strings.ToLower(id)) {
			pids = append(pids, pid)
		}
	}
	sort.Ints(pids)
	return pids
}
