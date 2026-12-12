package main

// `commandem health`'s owner_eye signal: a cheap, in-process SUBSET of the
// full `commandem doctor --owner-eye` audit (notification budget only,
// board + inbox, no subprocess fan-out and no session-transcript scan), so
// a routine health run surfaces a taste of the presentation audit without
// paying for the full sweep. See the owners eye note (internal).

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/notifications"
	"github.com/CommandemAI/commandem/internal/ownereye"
)

// printOwnerEyeHealth projects the same categorical findings and actions as
// health's owner_eye JSON. It does not run the full doctor audit or change
// health's informational-only owner_eye exit policy.
func printOwnerEyeHealth(w io.Writer, check ownereye.Check) {
	fmt.Fprintf(w, "\nowner's-eye (notification budget): %s -- %s (full audit: `commandem doctor --owner-eye`)\n",
		colorizeGlyph(glyphFor(string(check.Status)), string(check.Status)), check.Message)
	for _, finding := range check.Findings {
		fmt.Fprintf(w, "  %s %s: %s\n",
			colorizeGlyph(glyphFor(string(finding.Status)), string(finding.Status)), finding.Name, finding.Message)
		if finding.Fix != "" {
			fmt.Fprintf(w, "    fix: %s\n", finding.Fix)
		}
	}
}

// ownerEyeHealthSignal builds the notification-budget check from in-process
// data only: notification-eligible board messages and inbox items from the
// last 7 days, gathered WITHOUT the gh PR fan-out (noPRs=true) so this never
// blocks on network. It is the same pure scorer `doctor --owner-eye` uses,
// just fed a cheaper, board+inbox-only slice of events -- activity (the
// third source) and the transcript-based truthful-status / render-sentinel
// checks are deliberately NOT part of this signal; they need the subprocess
// fan-out `commandem doctor --owner-eye` does.
func ownerEyeHealthSignal() ownereye.Check {
	var events []ownereye.NotificationEvent

	if s, err := board.Open(); err == nil {
		if msgs, err := s.List(0); err == nil {
			for _, m := range msgs {
				at, _ := time.Parse(time.RFC3339Nano, m.At)
				kind := m.Kind
				if kind == "" {
					kind = board.KindNote
				}
				if !notifications.ClassifyBoardMessage(kind) {
					continue
				}
				proj := m.From
				if proj == "" {
					proj = m.To
				}
				events = append(events, ownereye.NotificationEvent{
					Source: "board", Kind: kind, Project: proj, Title: m.Body, At: at,
				})
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	for _, it := range gatherInbox(ctx, cutoff, "", true /* noPRs: never block health on gh */) {
		if !it.Notify {
			continue
		}
		events = append(events, ownereye.NotificationEvent{
			Source: "inbox", Kind: it.Kind, Project: it.Project, Title: it.Title, At: it.Created,
		})
	}

	return ownereye.ScoreNotificationBudget(events, time.Now(), nil)
}
