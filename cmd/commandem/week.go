package main

// `commandem week` is the read model for the Week product surface. It joins
// the already-authoritative roadmap, inbox, reminder, receipt, digest, and
// provider-usage stores in one process. The collectors run concurrently so a
// slow GitHub inbox fan-out or git digest cannot create the ~11 second
// subprocess waterfall measured in the phase-505 audit.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

const weekSchemaVersion = 1

type weekReceipt struct {
	Project    string    `json:"project"`
	Task       string    `json:"task"`
	Kind       string    `json:"kind"`
	Model      string    `json:"model,omitempty"`
	Reason     string    `json:"reason"`
	RunID      string    `json:"run_id,omitempty"`
	Branch     string    `json:"branch,omitempty"`
	Graded     string    `json:"graded,omitempty"`
	FinishedAt time.Time `json:"finished_at"`
}

type weekSnapshot struct {
	SchemaVersion int              `json:"schema_version"`
	Week          string           `json:"week"`
	GeneratedAt   time.Time        `json:"generated_at"`
	NeedsYou      []inboxItem      `json:"needs_you"`
	Candidates    []roadmap.Card   `json:"candidates"`
	Finished      []weekReceipt    `json:"finished"`
	Reminders     []Reminder       `json:"reminders"`
	Usage         fleetUsageReport `json:"usage"`
	Digest        json.RawMessage  `json:"digest"`
	SourceMS      map[string]int64 `json:"source_ms"`
}

type weekCollectors struct {
	inbox     func(context.Context, time.Time) []inboxItem
	roadmap   func() []roadmap.Card
	reminders func(time.Time) []Reminder
	usage     func(time.Time) fleetUsageReport
	digest    func() json.RawMessage
	receipts  func() []weekReceipt
}

func defaultWeekCollectors(now time.Time) weekCollectors {
	since := now.AddDate(0, 0, -7)
	return weekCollectors{
		inbox: func(ctx context.Context, cutoff time.Time) []inboxItem {
			return gatherInbox(ctx, cutoff, "", false)
		},
		roadmap: func() []roadmap.Card {
			cards, _ := roadmap.BoardData()
			out := make([]roadmap.Card, 0, len(cards))
			for _, card := range cards {
				if card.Status == "now" || card.Status == "next" {
					out = append(out, card)
				}
			}
			return out
		},
		reminders: collectReminders,
		usage:     readFleetUsage,
		digest: func() json.RawMessage {
			return gatherDigestJSON("7d")
		},
		receipts: func() []weekReceipt {
			receipts, _ := agents.RecentReceipts(0)
			out := make([]weekReceipt, 0, len(receipts))
			for _, receipt := range receipts {
				if receipt.FinishedAt.Before(since) || !weekReceiptCompleted(receipt) {
					continue
				}
				out = append(out, weekReceipt{
					Project: receipt.Project, Task: receipt.Task, Kind: receipt.Kind,
					Model: receipt.Model, Reason: receipt.Reason, RunID: receipt.RunID,
					Branch: receipt.Branch, Graded: receipt.Graded, FinishedAt: receipt.FinishedAt,
				})
			}
			return out
		},
	}
}

func weekReceiptCompleted(receipt agents.Receipt) bool {
	if receipt.Graded == "fail" {
		return false
	}
	switch receipt.Reason {
	case "completed", "sentinel", "verified":
		return true
	default:
		return false
	}
}

func isoWeekID(now time.Time) string {
	year, week := now.ISOWeek()
	return fmt.Sprintf("%04d-W%02d", year, week)
}

func gatherWeek(ctx context.Context, now time.Time, collectors weekCollectors) weekSnapshot {
	snapshot := weekSnapshot{
		SchemaVersion: weekSchemaVersion,
		Week:          isoWeekID(now), GeneratedAt: now.UTC(),
		NeedsYou: []inboxItem{}, Candidates: []roadmap.Card{}, Finished: []weekReceipt{},
		Reminders: []Reminder{}, SourceMS: map[string]int64{},
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	run := func(name string, collect func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			collect()
			mu.Lock()
			snapshot.SourceMS[name] = time.Since(started).Milliseconds()
			mu.Unlock()
		}()
	}

	run("inbox", func() { snapshot.NeedsYou = collectors.inbox(ctx, now.Add(-48*time.Hour)) })
	run("roadmap", func() { snapshot.Candidates = collectors.roadmap() })
	run("reminders", func() { snapshot.Reminders = collectors.reminders(now) })
	run("usage", func() { snapshot.Usage = collectors.usage(now) })
	run("digest", func() { snapshot.Digest = collectors.digest() })
	run("receipts", func() { snapshot.Finished = collectors.receipts() })
	wg.Wait()
	if snapshot.NeedsYou == nil {
		snapshot.NeedsYou = []inboxItem{}
	}
	if snapshot.Candidates == nil {
		snapshot.Candidates = []roadmap.Card{}
	}
	if snapshot.Finished == nil {
		snapshot.Finished = []weekReceipt{}
	}
	if snapshot.Reminders == nil {
		snapshot.Reminders = []Reminder{}
	}
	if snapshot.Digest == nil {
		snapshot.Digest = json.RawMessage(`{}`)
	}

	// Every source owns its slice while gathering. Sort only after joining so
	// the wire order is stable even though completion order is intentionally not.
	sort.Slice(snapshot.Candidates, func(i, j int) bool {
		if snapshot.Candidates[i].Status != snapshot.Candidates[j].Status {
			return snapshot.Candidates[i].Status == "now"
		}
		if snapshot.Candidates[i].Project != snapshot.Candidates[j].Project {
			return snapshot.Candidates[i].Project < snapshot.Candidates[j].Project
		}
		return snapshot.Candidates[i].Index < snapshot.Candidates[j].Index
	})
	sort.Slice(snapshot.Finished, func(i, j int) bool {
		if !snapshot.Finished[i].FinishedAt.Equal(snapshot.Finished[j].FinishedAt) {
			return snapshot.Finished[i].FinishedAt.After(snapshot.Finished[j].FinishedAt)
		}
		return snapshot.Finished[i].Project < snapshot.Finished[j].Project
	})
	return snapshot
}

func cmdWeek(cmd *cobra.Command, args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem week` takes no positional arguments.")
		return 2
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	now := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	snapshot := gatherWeek(ctx, now, defaultWeekCollectors(now))
	if jsonOut {
		return emitJSON(snapshot)
	}
	fmt.Printf("Week %s: %d need you, %d roadmap candidates, %d verified completions, %d reminders.\n",
		snapshot.Week, len(snapshot.NeedsYou), len(snapshot.Candidates), len(snapshot.Finished), len(snapshot.Reminders))
	fmt.Println("Use `commandem week --json` for the complete Week snapshot.")
	return 0
}
