package laneid

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/support"
)

type processAncestor struct {
	pid   int
	birth string
}

// AuthenticatedCaller identifies the nearest ancestor process that the chat
// ledger binds to a lane. Environment identity hints, caller flags, and the
// advisory workbench owner lookup cannot establish authority. An unavailable
// ledger or process ancestry leaves the caller unverified. This identifies
// the chat process boundary, including tools that run under it. The ledger
// remains local state, and this cannot attest a distinct in-process sub-agent.
func AuthenticatedCaller() (Identity, bool) {
	return AuthenticatedCallerAt(support.InspectionPath("chat_processes.json"))
}

// AuthenticatedCallerAt uses a ledger whose location is supplied by the
// authority checking the caller.
func AuthenticatedCallerAt(ledger string) (Identity, bool) {
	snapshot, err := chatlanes.Read(ledger)
	if err != nil || len(snapshot.Lanes) == 0 {
		return Identity{}, false
	}
	return authenticatedCallerFrom(observeProcessAncestors(), snapshot.Lanes)
}

// AuthenticatedChatProcess resolves the running chat proxy itself. A process
// inside that chat is its descendant and cannot authenticate as the proxy.
func AuthenticatedChatProcess() (Identity, bool) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return Identity{}, false
	}
	snapshot, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil || len(snapshot.Lanes) == 0 {
		return Identity{}, false
	}
	pid := os.Getpid()
	birth := observeProcessBirth(pid)
	if birth == "" {
		return Identity{}, false
	}
	id, ok := authenticatedCallerFrom([]processAncestor{{pid: pid, birth: birth}}, snapshot.Lanes)
	if !ok || id.LaneKey == "" {
		return Identity{}, false
	}
	id.Source = "chat process"
	return id, true
}

func observeProcessBirth(pid int) string {
	if runtime.GOOS == "darwin" {
		return darwinProcessBirth(pid)
	}
	ctx, cancel := context.WithTimeout(context.Background(), psDeadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/ps", "-p", strconv.Itoa(pid), "-o", "lstart=")
	cmd.Env = []string{"LC_ALL=C"}
	raw, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(raw)
}

func authenticatedCallerFrom(ancestors []processAncestor, lanes []chatlanes.Entry) (Identity, bool) {
	for _, ancestor := range ancestors {
		var found *chatlanes.Entry
		for i := range lanes {
			lane := &lanes[i]
			if !MatchesProcess(*lane, func(pid int, birth string) bool {
				return pid == ancestor.pid && sameProcessBirth(birth, ancestor.birth)
			}) {
				continue
			}
			if found != nil {
				return Identity{}, false
			}
			found = lane
		}
		if found != nil {
			id := Identity{
				SessionID: str(found.SessionID), LaneKey: NormalizeKey(str(found.PreferenceKey)),
				Address: str(found.Address), Project: str(found.Project), Agent: str(found.Agent), Account: str(found.Account),
				PID: ancestor.pid, PIDStart: ancestor.birth, Source: "ancestry",
			}
			if id.Resolved() {
				return id, true
			}
			return Identity{}, false
		}
	}
	return Identity{}, false
}

func sameProcessBirth(recorded, observed string) bool {
	observed = strings.Join(strings.Fields(observed), " ")
	return observed != "" && strings.Join(strings.Fields(recorded), " ") == observed
}

// psDeadline bounds the process-table fallback on Linux.
const psDeadline = 2 * time.Second

func observeProcessAncestors() []processAncestor {
	return observeProcessAncestorsWithFallback(observePSAncestors)
}

func observeProcessAncestorsWithFallback(fallback func() []processAncestor) []processAncestor {
	if runtime.GOOS == "darwin" {
		return observeDarwinAncestors()
	}
	return fallback()
}

func observePSAncestors() []processAncestor {
	return processAncestorsFromRows(observePSRows(), os.Getpid())
}

func observePSRows() map[int]processRow {
	return observePSRowsWithName(false)
}

func observePSRowsWithName(includesName bool) map[int]processRow {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), psDeadline)
	defer cancel()
	// The system executable plus a fixed locale keep PATH and process-table
	// formatting overrides out of this authority decision.
	fields := "pid=,ppid=,lstart="
	if includesName {
		fields += ",comm="
	}
	cmd := exec.CommandContext(ctx, "/bin/ps", "-axo", fields)
	cmd.Env = []string{"LC_ALL=C"}
	raw, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseProcessRows(string(raw), includesName)
}

type processRow struct {
	ppid  int
	birth string
	name  string
}

func processAncestorsFrom(table string, caller int) []processAncestor {
	return processAncestorsFromRows(processRowsFromPS(table), caller)
}

func processRowsFromPS(table string) map[int]processRow {
	return parseProcessRows(table, false)
}

func parseProcessRows(table string, includesName bool) map[int]processRow {
	rows := make(map[int]processRow)
	for line := range strings.Lines(table) {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		pid, pidErr := strconv.Atoi(fields[0])
		ppid, parentErr := strconv.Atoi(fields[1])
		if pidErr != nil || parentErr != nil {
			continue
		}
		row := processRow{ppid: ppid}
		if includesName {
			// The fixed C-locale lstart field has five words.
			if len(fields) < 8 {
				continue
			}
			row.name = strings.Join(fields[7:], " ")
			fields = fields[:7]
		}
		row.birth = strings.Join(fields[2:], " ")
		rows[pid] = row
	}

	return rows
}

func processAncestorsFromRows(rows map[int]processRow, caller int) []processAncestor {
	var ancestors []processAncestor
	seen := map[int]bool{caller: true}
	for pid := rows[caller].ppid; pid > 1 && len(ancestors) < 64; {
		row, ok := rows[pid]
		if !ok || row.birth == "" {
			break
		}
		if seen[pid] {
			return nil
		}
		seen[pid] = true
		ancestors = append(ancestors, processAncestor{pid: pid, birth: row.birth})
		pid = row.ppid
	}
	return ancestors
}
