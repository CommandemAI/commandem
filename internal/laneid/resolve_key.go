package laneid

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/support"
)

// ResolveKey returns the sole addressable live lane for a durable preference
// key. Even an unaddressable live row can make that key ambiguous. A process
// or address shared by multiple live rows cannot establish a unique destination.
func ResolveKey(key string, lanes []chatlanes.Entry, processMatches func(int, string) bool) (chatlanes.Entry, bool) {
	key = NormalizeKey(key)
	if key == "" {
		return chatlanes.Entry{}, false
	}
	found := -1
	for i, lane := range lanes {
		if NormalizeKey(str(lane.PreferenceKey)) != key || !MatchesProcess(lane, processMatches) {
			continue
		}
		if found >= 0 {
			return chatlanes.Entry{}, false
		}
		found = i
	}
	if found < 0 {
		return chatlanes.Entry{}, false
	}
	lane := lanes[found]
	if lane.Address == nil || !announce.ValidLaneAddress(*lane.Address) {
		return chatlanes.Entry{}, false
	}
	for i, other := range lanes {
		if i == found {
			continue
		}
		samePID := other.PID != nil && *other.PID == *lane.PID
		sameAddress := other.Address != nil && *other.Address == *lane.Address
		if (samePID || sameAddress) && MatchesProcess(other, processMatches) {
			return chatlanes.Entry{}, false
		}
	}
	return lane, true
}

// psBinary is the system process lister; tests point it at a missing path to
// stand in for a sandbox that denies /bin/ps.
var psBinary = "/bin/ps"

// ResolveLiveLaneKey resolves from the local chat ledger and a bounded system
// process snapshot. Address and session can change while the lane key stays
// constant. A linked workbench can own a lane on the project's squadron.
func ResolveLiveLaneKey(key string) (chatlanes.Entry, bool) {
	if key == "" || (runtime.GOOS != "darwin" && runtime.GOOS != "linux") {
		return chatlanes.Entry{}, false
	}
	snapshot, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil || len(snapshot.Lanes) == 0 {
		return chatlanes.Entry{}, false
	}
	// The kernel table needs no subprocess, so a lane whose sandbox denies
	// /bin/ps still resolves its own key. ps stays the fallback.
	births := darwinLiveBirths()
	if len(births) == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, psBinary, "-axo", "pid=,stat=,lstart=")
		cmd.Env = []string{"LC_ALL=C"}
		raw, err := cmd.Output()
		if err != nil {
			return chatlanes.Entry{}, false
		}
		births = liveProcessBirths(string(raw))
	}
	return ResolveKey(key, snapshot.Lanes, func(pid int, birth string) bool {
		return births[pid] != "" && births[pid] == strings.Join(strings.Fields(birth), " ")
	})
}

func liveProcessBirths(table string) map[int]string {
	births := make(map[int]string)
	for line := range strings.Lines(table) {
		fields := strings.Fields(line)
		if len(fields) < 3 || strings.HasPrefix(fields[1], "Z") {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err == nil && pid > 0 {
			births[pid] = strings.Join(fields[2:], " ")
		}
	}
	return births
}
