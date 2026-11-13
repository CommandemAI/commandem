package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/notifications"
	"github.com/CommandemAI/commandem/internal/runreview"
)

var failureLine = regexp.MustCompile(`(?i)\bline\s+([0-9]+)\b`)

func reportedRunFailure(r *agents.AgentRun) (*runreview.Failure, string) {
	f := &runreview.Failure{Kind: runreview.RunFailed, Message: "The run failed. Open its Debrief for the recorded error.", Action: "debrief"}
	signature := r.Err + "\x00" + r.Task + "\x00" + r.VerifyCmd + "\x00" + r.Agent + "\x00" + r.Account
	lower := strings.ToLower(r.Err)
	if strings.Contains(lower, "commandem.toml") && strings.Contains(lower, "toml:") {
		if m := failureLine.FindStringSubmatch(r.Err); len(m) == 2 {
			line, _ := strconv.Atoi(m[1])
			if line > 0 && line <= 10000000 {
				f = &runreview.Failure{Kind: runreview.ManifestSyntax, Message: fmt.Sprintf("The run could not parse commandem.toml: syntax error on line %d.", line), File: "commandem.toml", Line: line, Action: "open-file"}
				signature = fmt.Sprintf("manifest-syntax:commandem.toml:%d", line)
			}
		}
	} else if r.Reason == "quota_exhausted" {
		f = &runreview.Failure{Kind: runreview.Quota, Message: "The provider reported a quota limit. Check usage before retrying.", Action: "usage"}
		signature = "quota:" + r.Agent + ":" + r.Account + ":" + r.QuotaWindow
	} else if strings.Contains(lower, "executable file not found") || strings.Contains(lower, "executable not found") {
		f = &runreview.Failure{Kind: runreview.AgentMissing, Message: "The agent executable could not be started. Check its installation in Settings.", Action: "settings-agents"}
		signature = "agent-missing:" + r.Agent
	} else if r.Reason == "verify" || r.Reason == "verify-failed" {
		f = &runreview.Failure{Kind: runreview.CheckFailed, Message: "The run's verification check failed. Open its Debrief for the result.", Action: "debrief"}
		signature = "verify:" + r.VerifyCmd + ":" + r.Err
	}
	h := sha256.New()
	_, _ = io.WriteString(h, signature)
	return f, hex.EncodeToString(h.Sum(nil))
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
