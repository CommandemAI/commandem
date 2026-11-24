package main

// GET /api/bridge: the web Bridge's four tile counts and its capped
// per-project cards, computed once in Go (Mission m-92ecc379).
//
// Trigger: the web dashboard audit (2026-11-24) found no tile or count summary
// anywhere in the web client, and named "counts drifting from the Mac app" as
// the risk of adding one. Mechanism: the Mac Bridge derives its tiles in Swift
// (BridgeDashboard.counts, menubar/.../BridgeDashboard.swift) from three CLI
// reads. This endpoint reads the same three sources in-process and applies the
// same rules, so a browser never recounts anything:
//
//   - Waiting on you: gatherWaiting, the body of `commandem inbox --next --json
//     --no-prs` (NeedsYouStore.refresh), filtered like BridgePlan.isWaitingOnYou:
//     approvals, plans, blocked runs and failed runs whose reason kind is
//     waiting_on_you. Quiet sessions, reviews and checks are not counted.
//   - Running and Queued: the run store plus registered Outpost nodes, the
//     `commandem queue --json` set (BridgeDashboardCache.load). Running is the
//     in-flight phases of WireVocab.swift AgentPhase.inFlight.
//   - Failed, last 24h: run receipts, the `commandem queue --receipts --json`
//     source, filtered by ReviewPlan.isFailure and a 24-hour window
//     (BridgeDashboardCache.finished).
//
// Rules held here, the same ones the Mac states: unknown is never zero (a
// source that could not be read gives a null value and a reason, and a
// partial read gives a lower bound), and cards are capped (bridgeCardCap is
// BridgeDashboard.cardCap) with the totals reported so the client can say
// what is hidden.
//
// Read-only: GET, so the mechanical device-scope gate treats it as read. It
// writes nothing and dispatches nothing.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/nextitem"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// The route is appended here rather than edited into web.go's table literal:
// another lane is changing web.go for the binding and content policy work,
// and this keeps the two changes from colliding. It is the same table, so
// the auth gate and the method-derived scope gate apply unchanged.
func init() {
	webRoutes = append(webRoutes, webRoute{http.MethodGet, "/api/bridge", false, (*webServer).handleBridge})
}

const (
	// bridgeCardCap mirrors BridgeDashboard.cardCap (six cards, then "Show all").
	bridgeCardCap = 6
	// bridgeRowCap bounds the rows inside one project card.
	bridgeRowCap = 3
	// bridgeReceiptBound is how many recent receipts the failed count reads.
	// A read that fills it without reaching back 24 hours is reported as a
	// lower bound, never as an exact count.
	bridgeReceiptBound = 500
	bridgeFailedWindow = 24 * time.Hour

	bridgeStateOK      = "ok"
	bridgeStatePartial = "partial"
	bridgeStateUnknown = "unknown"
)

// bridgeTileJSON is one tile. Value is null when State is "unknown"; with
// "partial" it is a lower bound. Reason says why a tile is not exact.
type bridgeTileJSON struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	State  string `json:"state"`
	Value  *int   `json:"value"`
	Detail string `json:"detail"`
	Help   string `json:"help"`
	Reason string `json:"reason,omitempty"`
}

type bridgeRowJSON struct {
	// Kind is the tile the row belongs to: waiting, running, queued or failed.
	Kind string `json:"kind"`
	// ItemKind is the waiting item's own kind (approval, plan, blocked, run).
	ItemKind string `json:"item_kind,omitempty"`
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty"`
	Age      string `json:"age,omitempty"`
	RunID    string `json:"run_id,omitempty"`
	Node     string `json:"node,omitempty"`
}

// bridgeCardJSON is one active project. A count is null when its source
// could not be read.
type bridgeCardJSON struct {
	Project   string          `json:"project"`
	Waiting   *int            `json:"waiting"`
	Running   *int            `json:"running"`
	Queued    *int            `json:"queued"`
	Failed    *int            `json:"failed"`
	Rows      []bridgeRowJSON `json:"rows"`
	RowsTotal int             `json:"rows_total"`
}

type bridgeSourceJSON struct {
	Status string `json:"status"` // ok | error
	Error  string `json:"error,omitempty"`
}

type bridgeResponse struct {
	GeneratedAt string           `json:"generated_at"`
	Tiles       []bridgeTileJSON `json:"tiles"`
	Cards       []bridgeCardJSON `json:"cards"`
	CardsTotal  int              `json:"cards_total"`
	CardCap     int              `json:"card_cap"`
	RowCap      int              `json:"row_cap"`
	// Sources names each read and whether it worked: waiting, runs, receipts.
	Sources map[string]bridgeSourceJSON `json:"sources"`
	// Stale is set when the waiting list was built from an older project
	// snapshot while a refresh runs (the /api/status cold-cache rule).
	Stale bool `json:"stale,omitempty"`
}

// bridgeInput is everything buildBridge reads, already gathered, so the
// derivation is pure and each source can be made to fail in a test.
type bridgeInput struct {
	Waiting        []nextitem.Item
	WaitingSources map[string]nextitem.Source
	Runs           []*agents.AgentRun
	RunsErr        error
	// RunsNote is set when some runs could not be reached (an Outpost down).
	RunsNote    string
	Receipts    []agents.Receipt
	ReceiptsErr error
	// ReceiptsBounded is true when the receipt read returned its full bound,
	// so older receipts may exist.
	ReceiptsBounded bool
	Stale           bool
}

// bridgeIsWaitingOnYou mirrors BridgePlan.isWaitingOnYou: the run-shaped
// decision kinds, and only when Go marked the row waiting_on_you. A "run" row
// counts when it is a failed run (the blocked tier); a finished run to review
// belongs to Review, not here.
func bridgeIsWaitingOnYou(it nextitem.Item) bool {
	if it.ReasonKind != "" && it.ReasonKind != nextitem.ReasonWaitingOnYou {
		return false
	}
	switch it.Kind {
	case "approval", "plan", "blocked":
		return true
	case "run":
		return it.Tier == nextitem.TierBlocked
	}
	return false
}

// bridgeInFlight mirrors AgentPhase.inFlight (WireVocab.swift).
func bridgeInFlight(p agents.Phase) bool {
	return p == agents.Planning || p == agents.Executing || p == agents.WaitingQuota || p == agents.Running
}

// bridgeFailureReasons mirrors ReviewPlan.isFailure (ReviewDoc.swift): the
// receipt reasons that ended a run as failed, stopped or rejected by its check.
var bridgeFailureReasons = map[string]bool{
	"error": true, "quota_exhausted": true, "verify-failed": true, "max-turns": true,
	"budget": true, "stopped": true, "killed": true, "failed": true,
	"gate-rejected": true, "gate-vacuous": true, "gate-inconclusive": true, "gate-tampered": true,
}

func bridgeInt(n int) *int { return &n }

func bridgeErrText(err error) string {
	return clipLine(secrets.Apply(err.Error()), 160)
}

func buildBridge(in bridgeInput, now time.Time) bridgeResponse {
	resp := bridgeResponse{
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Cards:       []bridgeCardJSON{},
		CardCap:     bridgeCardCap,
		RowCap:      bridgeRowCap,
		Sources:     map[string]bridgeSourceJSON{},
		Stale:       in.Stale,
	}

	type acc struct {
		waiting, running, queued, failed int
		rows                             []bridgeRowJSON
	}
	projects := map[string]*acc{}
	of := func(name string) *acc {
		a := projects[name]
		if a == nil {
			a = &acc{}
			projects[name] = a
		}
		return a
	}

	// Waiting on you.
	waitingN := 0
	for _, it := range in.Waiting {
		if !bridgeIsWaitingOnYou(it) {
			continue
		}
		waitingN++
		if it.Project == "" {
			continue
		}
		a := of(it.Project)
		a.waiting++
		a.rows = append(a.rows, bridgeRowJSON{
			Kind: "waiting", ItemKind: it.Kind, Title: it.Reason, Detail: it.Detail,
			Age: it.Age, RunID: bridgeRunRef(it), Node: it.Node,
		})
	}
	failedSources := nextitem.Failed(in.WaitingSources)
	waitingKnown := len(failedSources) == 0
	waitingReason := ""
	if !waitingKnown {
		waitingReason = "Could not read: " + strings.Join(failedSources, ", ") + "."
		resp.Sources["waiting"] = bridgeSourceJSON{Status: nextitem.SourceError, Error: waitingReason}
	} else {
		resp.Sources["waiting"] = bridgeSourceJSON{Status: nextitem.SourceOK}
	}

	// Running and Queued.
	runsKnown := in.RunsErr == nil
	runningN, queuedN := 0, 0
	failedRows := map[string][]bridgeRowJSON{}
	if runsKnown {
		running, queued := map[string][]bridgeRowJSON{}, map[string][]bridgeRowJSON{}
		// Newest first, with the run id as the tie-break, so a card's rows do
		// not reorder between polls.
		runs := append([]*agents.AgentRun(nil), in.Runs...)
		sort.SliceStable(runs, func(i, j int) bool {
			if !runs[i].EnqueuedAt.Equal(runs[j].EnqueuedAt) {
				return runs[i].EnqueuedAt.After(runs[j].EnqueuedAt)
			}
			return runs[i].RunID < runs[j].RunID
		})
		for _, run := range runs {
			row := bridgeRowJSON{Title: shorten(run.Task, 80), Detail: string(run.Phase), RunID: run.RunID, Node: run.Node}
			switch {
			case bridgeInFlight(run.Phase):
				runningN++
				row.Kind = "running"
				of(run.Project).running++
				running[run.Project] = append(running[run.Project], row)
			case run.Phase == agents.Queued:
				queuedN++
				row.Kind = "queued"
				of(run.Project).queued++
				queued[run.Project] = append(queued[run.Project], row)
			}
		}
		for name, rows := range running {
			of(name).rows = append(of(name).rows, rows...)
		}
		for name, rows := range queued {
			of(name).rows = append(of(name).rows, rows...)
		}
		if in.RunsNote != "" {
			resp.Sources["runs"] = bridgeSourceJSON{Status: nextitem.SourceError, Error: in.RunsNote}
		} else {
			resp.Sources["runs"] = bridgeSourceJSON{Status: nextitem.SourceOK}
		}
	} else {
		resp.Sources["runs"] = bridgeSourceJSON{Status: nextitem.SourceError, Error: bridgeErrText(in.RunsErr)}
	}

	// Failed, last 24h.
	failedN := 0
	oldest := now
	recent := append([]agents.Receipt(nil), in.Receipts...)
	sort.SliceStable(recent, func(i, j int) bool { return recent[i].FinishedAt.After(recent[j].FinishedAt) })
	for _, r := range recent {
		if !r.FinishedAt.IsZero() && r.FinishedAt.Before(oldest) {
			oldest = r.FinishedAt
		}
		if !bridgeFailureReasons[r.Reason] || r.FinishedAt.IsZero() || now.Sub(r.FinishedAt) > bridgeFailedWindow {
			continue
		}
		failedN++
		of(r.Project).failed++
		failedRows[r.Project] = append(failedRows[r.Project], bridgeRowJSON{
			Kind: "failed", Title: shorten(r.Task, 80), Detail: r.Reason,
			Age: formatDuration(now.Sub(r.FinishedAt)), RunID: r.RunID,
		})
	}
	for name, rows := range failedRows {
		of(name).rows = append(of(name).rows, rows...)
	}
	failedState, failedReason := bridgeStateOK, ""
	switch {
	case in.ReceiptsErr != nil && len(in.Receipts) == 0:
		failedState, failedReason = bridgeStateUnknown, bridgeErrText(in.ReceiptsErr)
	case in.ReceiptsErr != nil:
		failedState, failedReason = bridgeStatePartial, bridgeErrText(in.ReceiptsErr)
	case in.ReceiptsBounded && now.Sub(oldest) < bridgeFailedWindow:
		failedState = bridgeStatePartial
		failedReason = fmt.Sprintf("Only the newest %d receipts were read and they do not reach back 24 hours.", len(in.Receipts))
	}
	if failedState == bridgeStateOK {
		resp.Sources["receipts"] = bridgeSourceJSON{Status: nextitem.SourceOK}
	} else {
		resp.Sources["receipts"] = bridgeSourceJSON{Status: nextitem.SourceError, Error: failedReason}
	}

	// Tiles, in the Mac's order and wording (BridgeDashboard.tiles).
	waitingState := bridgeStateOK
	if !waitingKnown {
		waitingState = bridgeStateUnknown
		if waitingN > 0 {
			waitingState = bridgeStatePartial
		}
	}
	runsState, runsReason := bridgeStateOK, in.RunsNote
	if !runsKnown {
		runsState, runsReason = bridgeStateUnknown, bridgeErrText(in.RunsErr)
	} else if in.RunsNote != "" {
		runsState = bridgeStatePartial
	}
	resp.Tiles = []bridgeTileJSON{
		bridgeCountTile("waiting", "Waiting on you", waitingState, waitingN, waitingReason,
			func(n int) string {
				switch n {
				case 0:
					return "Nothing waiting"
				case 1:
					return "1 decision"
				}
				return fmt.Sprintf("%d decisions", n)
			},
			"Approvals, plans, blocked runs and failed runs that are waiting on you. Quiet sessions are not counted here."),
		bridgeCountTile("running", "Running", runsState, runningN, runsReason,
			func(n int) string {
				if n == 0 {
					return "No run in flight"
				}
				return "Planning or executing"
			},
			"Agent runs planning or executing now, from the run queue."),
		bridgeCountTile("queued", "Queued", runsState, queuedN, runsReason,
			func(n int) string {
				if n == 0 {
					return "Queue is empty"
				}
				return "Waiting for the runner"
			},
			"Runs waiting in the queue for the runner."),
		bridgeCountTile("failed", "Failed, last 24h", failedState, failedN, failedReason,
			func(n int) string {
				if n == 0 {
					return "None failed"
				}
				return "Failed or stopped"
			},
			"Runs that ended failed, stopped or rejected by their check in the last 24 hours, from the run receipts."),
	}

	// Cards: one per active project, decisions first, capped.
	names := make([]string, 0, len(projects))
	for name, a := range projects {
		if name == "" || a.waiting+a.running+a.queued+a.failed == 0 {
			continue
		}
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := projects[names[i]], projects[names[j]]
		if a.waiting != b.waiting {
			return a.waiting > b.waiting
		}
		if a.failed != b.failed {
			return a.failed > b.failed
		}
		if a.running != b.running {
			return a.running > b.running
		}
		if a.queued != b.queued {
			return a.queued > b.queued
		}
		return names[i] < names[j]
	})
	resp.CardsTotal = len(names)
	for i, name := range names {
		if i >= bridgeCardCap {
			break
		}
		a := projects[name]
		card := bridgeCardJSON{Project: name, RowsTotal: len(a.rows), Rows: a.rows}
		if len(card.Rows) > bridgeRowCap {
			card.Rows = card.Rows[:bridgeRowCap]
		}
		// A count is only stated when its source was read. A lower bound is
		// still a number; the tile and the note above the cards say it is one.
		if waitingKnown || a.waiting > 0 {
			card.Waiting = bridgeInt(a.waiting)
		}
		if runsKnown {
			card.Running, card.Queued = bridgeInt(a.running), bridgeInt(a.queued)
		}
		if failedState != bridgeStateUnknown {
			card.Failed = bridgeInt(a.failed)
		}
		resp.Cards = append(resp.Cards, card)
	}
	return resp
}

// bridgeRunRef is the run a waiting row acts on, when it names one.
func bridgeRunRef(it nextitem.Item) string {
	switch it.Kind {
	case "plan", "blocked", "run":
		return it.Ref
	}
	return ""
}

func bridgeCountTile(id, label, state string, n int, reason string, known func(int) string, help string) bridgeTileJSON {
	tile := bridgeTileJSON{ID: id, Label: label, State: state, Help: help, Reason: reason}
	switch state {
	case bridgeStateUnknown:
		tile.Detail = "Could not be read"
		tile.Help = help + " The source could not be read, so the count is unknown, not zero."
		if tile.Reason == "" {
			tile.Reason = "The source could not be read."
		}
	case bridgeStatePartial:
		tile.Value = bridgeInt(n)
		tile.Detail = fmt.Sprintf("At least %d; a source failed", n)
	default:
		tile.Value = bridgeInt(n)
		tile.Detail = known(n)
		tile.Reason = ""
	}
	return tile
}

// bridgeSnapshotSource is the project snapshot the waiting list needs. A
// cold cache would block on the full source fan-out (the /api/status
// finding), so it serves the last persisted snapshot, marks the response
// stale and starts the shared background refresh instead.
func (s *webServer) bridgeSnapshotSource(stale *bool) func(ctx context.Context) (*snapshot.Snapshot, error) {
	return func(ctx context.Context) (*snapshot.Snapshot, error) {
		if cache.Read(snapshot.FreshTTL) == nil {
			if projects, _, ok := snapshot.LastPersisted(); ok {
				s.triggerBackgroundStatusRefresh()
				*stale = true
				return &snapshot.Snapshot{Projects: projects}, nil
			}
		}
		return snapshot.Fetch(ctx)
	}
}

func (s *webServer) gatherBridge(ctx context.Context) bridgeInput {
	var in bridgeInput

	src := realNextSources()
	src.snapshot = s.bridgeSnapshotSource(&in.Stale)
	waiting := gatherWaiting(ctx, src, time.Now().Add(-48*time.Hour), true)
	in.Waiting, in.WaitingSources = waiting.Items, waiting.Sources

	members := workspace.MemberNames() // nil when no workspace is active
	store, err := agents.LoadStoreReadOnly()
	if err != nil {
		in.RunsErr = err
	} else {
		runs := store.ListRuns()
		remote, _, unreachable := s.remoteQueueCached()
		runs = append(runs, remote...)
		for _, run := range runs {
			if members == nil || members[run.Project] {
				in.Runs = append(in.Runs, run)
			}
		}
		if len(unreachable) > 0 {
			in.RunsNote = "Could not reach: " + strings.Join(unreachable, ", ") + "."
		}
	}

	receipts, err := agents.RecentReceiptsStrict(bridgeReceiptBound)
	if err != nil {
		in.ReceiptsErr = err
	}
	in.ReceiptsBounded = len(receipts) >= bridgeReceiptBound
	for _, r := range receipts {
		if members == nil || members[r.Project] {
			in.Receipts = append(in.Receipts, r)
		}
	}
	return in
}

func (s *webServer) handleBridge(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	in := s.gatherBridge(ctx)
	if err := ctx.Err(); err != nil && !errors.Is(err, context.Canceled) {
		// A timed-out gather is not an empty Bridge.
		http.Error(w, `{"error":"the Bridge could not be read in time"}`, http.StatusGatewayTimeout)
		return
	}
	writeJSON(w, buildBridge(in, time.Now()))
}
