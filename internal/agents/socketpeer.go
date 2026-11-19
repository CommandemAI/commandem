package agents

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const approvalPeerUnknown = "Could not verify the process answering this approval."
const approvalPeerDescendant = "A process from this agent session cannot answer its own approval."

func approvalSocketPeerRefusal(ctx context.Context, peer, proxy int) string {
	if peer <= 1 || proxy <= 1 {
		return approvalPeerUnknown
	}
	if peer == proxy {
		return "" // The proxy's own code is trusted. The provider runs in a child.
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// One snapshot, as in capbroker. Unlike a positive lineage check, a
	// missing parent here must never be interpreted as an unrelated caller.
	out, err := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,ppid=").Output()
	if err != nil {
		return approvalPeerUnknown
	}
	parents := make(map[int]int)
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		pid, pidErr := strconv.Atoi(fields[0])
		parent, parentErr := strconv.Atoi(fields[1])
		if pidErr == nil && parentErr == nil {
			parents[pid] = parent
		}
	}
	return approvalPeerLineageRefusal(peer, proxy, parents)
}

func approvalPeerLineageRefusal(peer, proxy int, parents map[int]int) string {
	for hops := 0; hops < 64; hops++ {
		if peer == proxy {
			return approvalPeerDescendant
		}
		parent, ok := parents[peer]
		if !ok || parent <= 0 {
			return approvalPeerUnknown
		}
		if parent == 1 {
			return ""
		}
		peer = parent
	}
	return approvalPeerUnknown
}
