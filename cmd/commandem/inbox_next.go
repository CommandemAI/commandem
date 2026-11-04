package main

// `commandem inbox --next` is the navigation-only walk over what is waiting on
// you: the existing inbox ranking merged with the existing stalled-session
// list, each row carrying a short why. It adds no data source and writes
// nothing. The app's next-item shortcut reads the same --json so web, iOS and
// scripts see one ordering. Ordering, wraparound and wording live in
// internal/nextitem (pure, tested); this file only gathers.

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/nextitem"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

// waitingItems gathers the merged, ordered list. Killed runs are left out:
// every kill is the owner's own action (see urgencyKilled), an FYI rather than
// something waiting on a decision.
func waitingItems(ctx context.Context, cutoff time.Time, noPRs bool) []nextitem.Item {
	inbox := []nextitem.Item{}
	for _, it := range gatherInbox(ctx, cutoff, "", noPRs) {
		tier, ok := nextitem.InboxTier(it.Kind, it.Detail)
		if !ok {
			continue
		}
		reason, rk := nextitem.InboxReason(it.Kind, it.Title, it.Detail, it.Age)
		inbox = append(inbox, nextitem.Item{
			ID: it.Kind + ":" + it.Project + ":" + it.Ref, Source: "inbox", Kind: it.Kind, Tier: tier,
			Project: it.Project, Urgency: it.Urgency, Reason: reason, ReasonKind: rk,
			Age: it.Age, Ref: it.Ref, Action: it.Action, URL: it.URL, Node: it.Node,
		})
	}
	others := []nextitem.Item{}
	checks := []nextitem.Item{}
	prTotal := 0
	if snap, err := snapshot.Fetch(ctx); err == nil {
		st, _ := loadState()
		if st == nil {
			st = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
		}
		now := time.Now()
		rows := collectStalled(snap, st, now)
		rows = append(rows, collectStalledAgents(snap, st, now)...)
		for _, s := range rows {
			src := s.Source
			if src == "" {
				src = "claude"
			}
			others = append(others, nextitem.Item{
				ID:     "stalled:" + s.Project + ":" + src + ":" + s.SessionID,
				Source: "stalled", Kind: "stalled", Tier: nextitem.TierStalled, Project: s.Project,
				Urgency: nextitem.StalledUrgency(s.State),
				Reason:  s.Reason, ReasonKind: s.ReasonKind,
				Age: s.Idle, Ref: s.SessionID, Action: s.Suggestion,
			})
		}
		for _, p := range snap.Projects {
			if muted, _ := isMuted(p, st, now); muted {
				continue
			}
			if rules.FailingChecks(p) {
				n := 0
				for _, c := range p.CheckResults {
					if !c.OK && !c.Acknowledged {
						n++
					}
				}
				checks = append(checks, nextitem.Item{
					ID: "check:" + p.Name, Source: "snapshot", Kind: "check", Tier: nextitem.TierCheck,
					Project: p.Name, Urgency: 50, Reason: nextitem.CheckReason(n),
					ReasonKind: nextitem.ReasonWaitingOnYou, Action: "commandem check " + p.Name,
				})
			}
			if p.GH != nil {
				prTotal += p.GH.AwaitingMyReview
			}
		}
	}
	// With the PR fan-out skipped the inbox holds no PR rows, so the snapshot's
	// cached per-repo "awaiting my review" counts stand in as ONE fleet-wide
	// row. (review_total is not a PR count: it is the PR-less inbox size, whose
	// rows are already listed individually.) With the fan-out on, the inbox
	// lists each PR itself.
	if noPRs && prTotal > 0 {
		others = append(others, nextitem.Item{
			ID: "review:prs", Source: "snapshot", Kind: "review", Tier: nextitem.TierReview,
			Urgency: 60, Reason: nextitem.PRReason(prTotal), ReasonKind: nextitem.ReasonWaitingOnYou,
			Action: "commandem reviews",
		})
	}
	return nextitem.FoldChecks(nextitem.Merge(inbox, others), checks)
}

func cmdInboxNext(asJSON, noPRs bool, after, sinceStr string) int {
	cutoff := time.Now().Add(-48 * time.Hour)
	if sinceStr != "" {
		d, err := time.ParseDuration(sinceStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: --since: %v\n", err)
			return 2
		}
		cutoff = time.Now().Add(-d)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	items := waitingItems(ctx, cutoff, noPRs)
	item, idx, total, ok := nextitem.After(items, after)
	line := nextitem.Line(idx, total, item.Reason)
	if asJSON {
		var next any // null when nothing is waiting
		if ok {
			next = item
		}
		return emitJSON(map[string]any{
			"next": next, "index": idx, "total": total, "line": line, "items": items,
		})
	}
	if !ok {
		fmt.Println(line)
		return 0
	}
	fmt.Printf("%s\n  %s  %s\n", line, item.Project, item.Kind)
	if item.Action != "" {
		fmt.Printf("  -> %s\n", item.Action)
	}
	return 0
}
