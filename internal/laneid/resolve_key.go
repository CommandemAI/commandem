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

// Resolution reasons for a key that did not resolve to one live lane.
const (
	ReasonOffline     = "offline"     // no live row carries the key
	ReasonAmbiguous   = "ambiguous"   // more than one live row or process claims it
	ReasonUnaddressed = "unaddressed" // the one live row has no usable address
)

// Resolution explains a ResolveKey outcome. Candidates are the live rows that
// carry the key (or share the winner's process or address); it is empty when
// the key is offline.
type Resolution struct {
	Lane       chatlanes.Entry
	OK         bool
	Reason     string
	Candidates []chatlanes.Entry
}

// sameKey compares two preference keys as the same tab: an old bare pane key
// equals that pane's "tab:0" key.
func sameKey(a, b string) bool {
	return NormalizeKey(a) == NormalizeKey(b) || SameKey(NormalizeKey(a), NormalizeKey(b))
}

// ResolveKey returns the sole addressable live lane for a durable preference
// key. Even an unaddressable live row can make that key ambiguous. A process
// or address shared by multiple live rows cannot establish a unique destination.
func ResolveKey(key string, lanes []chatlanes.Entry, processMatches func(int, string) bool) (chatlanes.Entry, bool) {
	r := ResolveKeyDetailed(key, lanes, processMatches)
	return r.Lane, r.OK
}

// ResolveKeyDetailed is ResolveKey that also says why a key did not resolve
// and which live rows are involved.
func ResolveKeyDetailed(key string, lanes []chatlanes.Entry, processMatches func(int, string) bool) Resolution {
	key = NormalizeKey(key)
	if key == "" {
		return Resolution{Reason: ReasonOffline}
	}
	var matched []int
	for i, lane := range lanes {
		if sameKey(str(lane.PreferenceKey), key) && MatchesProcess(lane, processMatches) {
			matched = append(matched, i)
		}
	}
	if len(matched) == 0 {
		return Resolution{Reason: ReasonOffline}
	}
	rows := func(idx []int) []chatlanes.Entry {
		out := make([]chatlanes.Entry, 0, len(idx))
		for _, i := range idx {
			out = append(out, lanes[i])
		}
		return out
	}
	if len(matched) > 1 {
		return Resolution{Reason: ReasonAmbiguous, Candidates: rows(matched)}
	}
	found := matched[0]
	lane := lanes[found]
	if lane.Address == nil || !announce.ValidLaneAddress(*lane.Address) {
		return Resolution{Reason: ReasonUnaddressed, Candidates: rows(matched)}
	}
	for i, other := range lanes {
		if i == found {
			continue
		}
		samePID := other.PID != nil && lane.PID != nil && *other.PID == *lane.PID
		sameAddress := other.Address != nil && *other.Address == *lane.Address
		if (samePID || sameAddress) && MatchesProcess(other, processMatches) {
			return Resolution{Reason: ReasonAmbiguous, Candidates: rows([]int{found, i})}
		}
	}
	return Resolution{Lane: lane, OK: true}
}

// psBinary is the system process lister; tests point it at a missing path to
// stand in for a sandbox that denies /bin/ps.
var psBinary = "/bin/ps"

// ResolveLiveLaneKey resolves from the local chat ledger and a bounded system
// process snapshot. Address and session can change while the lane key stays
// constant. A linked workbench can own a lane on the project's squadron.
func ResolveLiveLaneKey(key string) (chatlanes.Entry, bool) {
	r := ResolveLiveLaneKeyDetailed(key)
	return r.Lane, r.OK
}

// ResolveLiveLaneKeyDetailed is ResolveLiveLaneKey that also says why a key
// did not resolve (offline or ambiguous) and which live rows are involved.
func ResolveLiveLaneKeyDetailed(key string) Resolution {
	if key == "" || (runtime.GOOS != "darwin" && runtime.GOOS != "linux") {
		return Resolution{Reason: ReasonOffline}
	}
	snapshot, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil || len(snapshot.Lanes) == 0 {
		return Resolution{Reason: ReasonOffline}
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
			return Resolution{Reason: ReasonOffline}
		}
		births = liveProcessBirths(string(raw))
	}
	return ResolveKeyDetailed(key, snapshot.Lanes, func(pid int, birth string) bool {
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
