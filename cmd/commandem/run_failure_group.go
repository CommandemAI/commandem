package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/notifications"
	"github.com/CommandemAI/commandem/internal/runreview"
)

func reportedRunFailure(r *agents.AgentRun) (*runreview.Failure, string) {
	return runreview.ClassifyRunFailure(runreview.FailureFacts{
		Err: r.Err, Task: r.Task, VerifyCmd: r.VerifyCmd, Agent: r.Agent,
		Account: r.Account, Reason: r.Reason, QuotaWindow: r.QuotaWindow,
	})
}

// Group only one origin/project/squadron and one cause. Unknown errors also
// bind task/check/provider so a generic exit code cannot merge unrelated work.
// Group identity stays stable as fresh repeats join. Its notification episode
// follows the newest member: an unchanged poll/backfill cannot consume a fresh
// failure, and a genuinely fresh failure does not reuse an old consumed alert.
func collapseRunFailures(items []inboxItem) []inboxItem {
	type group struct {
		members []inboxItem
		newest  inboxItem
		oldest  inboxItem
		notify  bool
	}
	groups := map[string]*group{}
	keys := map[int]string{}
	for i, it := range items {
		if it.Kind != "run" || it.FailureSignature == "" || it.Failure == nil {
			continue
		}
		key := it.Node + "\x00" + it.Project + "\x00" + it.SwarmID + "\x00" + it.FailureSignature
		keys[i] = key
		g := groups[key]
		if g == nil {
			g = &group{newest: it, oldest: it}
			groups[key] = g
		}
		g.members = append(g.members, it)
		g.notify = g.notify || it.Notify
		if it.Created.After(g.newest.Created) || (it.Created.Equal(g.newest.Created) && it.Ref > g.newest.Ref) {
			g.newest = it
		}
		if it.Created.Before(g.oldest.Created) || (it.Created.Equal(g.oldest.Created) && it.Ref < g.oldest.Ref) {
			g.oldest = it
		}
	}
	out := make([]inboxItem, 0, len(items))
	emitted := map[string]bool{}
	for i, it := range items {
		key, ok := keys[i]
		if !ok {
			out = append(out, it)
			continue
		}
		if emitted[key] {
			continue
		}
		emitted[key] = true
		g := groups[key]
		row := g.newest
		row.Notify = g.notify
		digest := sha256.Sum256([]byte(key + "\x00" + g.oldest.Ref))
		row.GroupID = hex.EncodeToString(digest[:])
		// Do not hash the whole membership: acknowledging or backfilling an
		// older member would re-notify the already observed newest failure.
		cause := sha256.Sum256([]byte(key))
		row.Episode = notifications.EpisodeKey(notifications.KindRun, row.Project, "cause:"+hex.EncodeToString(cause[:]), g.newest.Ref, g.newest.Created.UTC().Format(time.RFC3339Nano))
		if len(g.members) > 1 {
			row.Count = len(g.members)
			row.Title = fmt.Sprintf("%d failed runs: %s", row.Count, row.Failure.Message)
			row.RunIDs = make([]string, 0, row.Count)
			for _, m := range g.members {
				if m.Ref != "" {
					row.RunIDs = append(row.RunIDs, m.Ref)
				}
			}
			sort.Strings(row.RunIDs)
		}
		row.Detail = "failed: " + row.Failure.Message
		out = append(out, row)
	}
	return out
}
