package main

// `commandem week` is the read model for the Week product surface. It joins
// the already-authoritative roadmap, inbox, reminder, receipt, digest, and
// provider-usage stores in one process. The collectors run concurrently so a
// slow GitHub inbox fan-out or git digest cannot create the ~11 second
// subprocess waterfall measured in the mission-505 audit.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/experiment"
	"github.com/CommandemAI/commandem/internal/missiongrade"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workspace"
)

const weekSchemaVersion = 1

type weekReceipt struct {
	Project     string   `json:"project"`
	Task        string   `json:"task"`
	Kind        string   `json:"kind"`
	Agent       string   `json:"agent,omitempty"`
	Account     string   `json:"account,omitempty"`
	Model       string   `json:"model,omitempty"`
	Reason      string   `json:"reason"`
	RunID       string   `json:"run_id,omitempty"`
	SessionID   string   `json:"session_id,omitempty"`
	Branch      string   `json:"branch,omitempty"`
	RoadmapRefs []string `json:"roadmap_refs,omitempty"`
	Graded      string   `json:"graded,omitempty"`
	// The strict trust state for this receipt (missionstep.ReceiptTrust, the
	// same rule as the Mission card). Additive, 2026-11-13: a review item's
	// frozen status "verified" only means a done commitment has a linked
	// run; these fields say what, if anything, checked that run.
	Trust      string    `json:"trust,omitempty"`
	TrustState string    `json:"trust_state,omitempty"`
	TrustLabel string    `json:"trust_label,omitempty"`
	KnownBy    string    `json:"known_by,omitempty"`
	FinishedAt time.Time `json:"finished_at"`
}

type weekCommitment struct {
	Ref         string    `json:"ref"`
	Project     string    `json:"project"`
	Mission     int       `json:"mission"`
	Title       string    `json:"title"`
	Status      string    `json:"status,omitempty"`
	CommittedAt time.Time `json:"committed_at"`
	RolledFrom  string    `json:"rolled_from,omitempty"`
	Missing     bool      `json:"missing,omitempty"`
	SourceError string    `json:"source_error,omitempty"`
}

type weekReviewItem struct {
	Ref     string       `json:"ref"`
	Project string       `json:"project"`
	Mission int          `json:"mission"`
	Title   string       `json:"title"`
	Status  string       `json:"status"` // verified | unverified | unfinished | missing | not_checked
	Receipt *weekReceipt `json:"receipt,omitempty"`
}

// The review status values (contract/vocab.json week_review_statuses). They
// are frozen wire values. weekReviewLinked ("verified") only means a done
// commitment has a linked run; it is not a grade. What checked that run is
// on the receipt's trust fields.
const (
	weekReviewLinked     = "verified"
	weekReviewNoReceipt  = "unverified"
	weekReviewUnfinished = "unfinished"
	weekReviewMissing    = "missing"
	weekReviewNotChecked = "not_checked"
)

func allWeekReviewStatuses() []string {
	return []string{weekReviewLinked, weekReviewNoReceipt, weekReviewUnfinished, weekReviewMissing, weekReviewNotChecked}
}

// weekFinishedSummary is the count of finished runs for the text summary. It
// counts as verified only runs the one rule calls verified
// (missionstep.ReceiptTrust, on each receipt's trust fields) and names what
// the rest are, in first-seen order.
//
// Trigger: branch audit 2026-11-13. The line read "N verified completions"
// for every finished receipt, whatever checked it.
func weekFinishedSummary(finished []weekReceipt) string {
	if len(finished) == 0 {
		return "0 finished runs"
	}
	verified := 0
	var order []string
	counts := map[string]int{}
	for _, r := range finished {
		if r.TrustState == string(missiongrade.TrustStateVerified) {
			verified++
			continue
		}
		label := r.TrustLabel
		if label == "" {
			label = "trust not recorded"
		}
		label = strings.ToLower(label[:1]) + label[1:]
		if counts[label] == 0 {
			order = append(order, label)
		}
		counts[label]++
	}
	parts := []string{fmt.Sprintf("%d verified by check", verified)}
	for _, label := range order {
		parts = append(parts, fmt.Sprintf("%d %s", counts[label], label))
	}
	noun := "runs"
	if len(finished) == 1 {
		noun = "run"
	}
	return fmt.Sprintf("%d finished %s (%s)", len(finished), noun, strings.Join(parts, "; "))
}

type weekState struct {
	SchemaVersion int              `json:"schema_version"`
	Week          string           `json:"week"`
	Committed     []weekCommitment `json:"committed"`
	Review        *weekSnapshot    `json:"review,omitempty"`
}

type weekSnapshot struct {
	WindowStart                 string                            `json:"window_start,omitempty"`
	WindowEnd                   string                            `json:"window_end,omitempty"`
	ViewKind                    string                            `json:"view_kind,omitempty"`
	Source                      string                            `json:"source,omitempty"`
	SourceNote                  string                            `json:"source_note,omitempty"`
	CalendarItems               []weekCalendarItem                `json:"calendar_items,omitempty"`
	Experiments                 []experimentPlanningLink          `json:"experiments"`
	ExperimentCampaigns         []experimentCampaignRollup        `json:"experiment_campaigns"`
	ExperimentSourceErrors      []experiment.FleetManifestError   `json:"experiment_source_errors,omitempty"`
	ExperimentRepositoryAliases []experiment.FleetRepositoryAlias `json:"experiment_repository_aliases,omitempty"`
	SchemaVersion               int                               `json:"schema_version"`
	Week                        string                            `json:"week"`
	GeneratedAt                 time.Time                         `json:"generated_at"`
	NeedsYou                    []inboxItem                       `json:"needs_you"`
	// PRReviews says how current the PR part of needs_you is (additive,
	// omitted when no PR source ran): Week serves PRs from a last-good cache
	// and never waits for GitHub.
	PRReviews *weekPRStatus    `json:"pr_reviews,omitempty"`
	Committed []weekCommitment `json:"committed"`
	// Checkpoints are dated committed/carryover Missions, derived from each
	// Mission's own `due` date (see week_checkpoints.go). Always an array.
	Checkpoints []weekCheckpoint      `json:"checkpoints"`
	Carryover   []weekCommitment      `json:"carryover"`
	Review      []weekReviewItem      `json:"review"`
	Candidates  []roadmap.MissionCard `json:"candidates"`
	Finished    []weekReceipt         `json:"finished"`
	Reminders   []Reminder            `json:"reminders"`
	Usage       fleetUsageReport      `json:"usage"`
	Digest      json.RawMessage       `json:"digest"`
	// TheaterProgress is the per-theater Mission/Campaign done/total rollup
	// (theater synergy #2, orchestration/evidence/theater-synergies-20261029/
	// DESIGN.md section 2): additive, omitempty -- a fleet with no theaters
	// declared omits the field entirely rather than emitting an empty array,
	// so an older client's parse is unaffected either way.
	TheaterProgress []roadmap.TheaterRollupRow `json:"theater_progress,omitempty"`
	SourceMS        map[string]int64           `json:"source_ms"`
	SourceErrors    map[string]string          `json:"source_errors,omitempty"`
}

type weekCollectors struct {
	// Optional: old callers/tests retain their original eight-source behavior.
	experiments func() (experimentLinksProjection, error)
	inbox       func(context.Context, time.Time) []inboxItem
	// prReviews is optional: nil skips the PR cache (older test literals).
	prReviews      func(time.Time) ([]inboxItem, weekPRStatus)
	roadmap        func() []roadmap.MissionCard
	roadmapChecked func() ([]roadmap.MissionCard, error)
	// theaterProgress is optional like experiments; a nil value skips the
	// source entirely (no SourceMS entry), matching the existing experiments
	// optionality so pre-existing collector literals in tests keep compiling
	// unchanged.
	theaterProgress func() ([]roadmap.TheaterRollupRow, error)
	reminders       func(time.Time) []Reminder
	usage           func(time.Time) fleetUsageReport
	digest          func() json.RawMessage
	receipts        func() []weekReceipt
	receiptsChecked func() ([]weekReceipt, error)
	committed       func() ([]weekCommitment, error)
	carryover       func() ([]weekCommitment, error)
	// missionDue is optional: nil skips checkpoints (no SourceMS entry), like
	// experiments/theaterProgress, so older collector literals are unchanged.
	missionDue func(weekCommitment) string
}

func defaultWeekCollectors(now time.Time) weekCollectors {
	since := now.AddDate(0, 0, -7)
	return weekCollectors{
		experiments: func() (experimentLinksProjection, error) {
			links := loadExperimentLinks(workspace.MemberNames())
			if len(links.SourceErrors) > 0 {
				return links, fmt.Errorf("%d experiment source(s) unavailable", len(links.SourceErrors))
			}
			return links, nil
		},
		inbox: func(ctx context.Context, cutoff time.Time) []inboxItem {
			// PRs come from the last-good cache (readWeekPRs), never from a
			// live gh fan-out Week would have to wait for.
			return gatherInbox(ctx, cutoff, "", true)
		},
		roadmapChecked: func() ([]roadmap.MissionCard, error) {
			cards, _, _, sourceErrors := roadmap.BoardDataChecked(roadmap.Options{})
			out := make([]roadmap.MissionCard, 0, len(cards))
			for _, card := range cards {
				if card.Status == "now" || card.Status == "next" {
					out = append(out, card)
				}
			}
			return out, roadmap.SourceReadError(sourceErrors)
		},
		prReviews:       readWeekPRs,
		theaterProgress: roadmap.TheaterRollup,
		reminders:       collectReminders,
		usage:           readFleetUsageCached,
		digest: func() json.RawMessage {
			ctx, cancel := context.WithTimeout(context.Background(), weekDigestBudget)
			defer cancel()
			return gatherDigestJSONCtx(ctx, "7d")
		},
		receiptsChecked: func() ([]weekReceipt, error) {
			receipts, receiptErr := agents.RecentReceiptsStrict(0)
			anchors, anchorErr := sessiongraph.LoadAnchors()
			return joinWeekReceiptRefs(receipts, anchors, since), errors.Join(receiptErr, anchorErr)
		},
		committed: func() ([]weekCommitment, error) {
			state, err := loadWeekState(isoWeekID(now))
			if err != nil {
				return nil, err
			}
			return resolveWeekCommitments(state.Committed)
		},
		missionDue: weekMissionDueLookup(),
		carryover: func() ([]weekCommitment, error) {
			state, err := loadWeekState(isoWeekID(now.AddDate(0, 0, -7)))
			if err != nil {
				return nil, err
			}
			resolved, resolveErr := resolveWeekCommitments(state.Committed)
			out := make([]weekCommitment, 0, len(resolved))
			for _, item := range resolved {
				if !item.Missing && (item.Status != "done" || item.SourceError != "") {
					out = append(out, item)
				}
			}
			return out, resolveErr
		},
	}
}

// joinWeekReceiptRefs uses durable IDs already shared by the receipt and chat
// graph. It deliberately does not scrape task prose: an unanchored receipt is
// still valid evidence, while a session anchor is an explicit successful join.
func joinWeekReceiptRefs(receipts []agents.Receipt, anchors []sessiongraph.Anchor, since time.Time) []weekReceipt {
	type sessionKey struct{ project, session string }
	refsBySession := make(map[sessionKey][]string)
	seen := make(map[sessionKey]map[string]bool)
	for _, anchor := range anchors {
		ref, ok := sessiongraph.NormalizeMissionRef(anchor.Project, anchor.MissionRef)
		key := sessionKey{anchor.Project, anchor.Session}
		if !ok || key.project == "" || key.session == "" {
			continue
		}
		if seen[key] == nil {
			seen[key] = make(map[string]bool)
		}
		if !seen[key][ref] {
			refsBySession[key] = append(refsBySession[key], ref)
			seen[key][ref] = true
		}
	}

	out := make([]weekReceipt, 0, len(receipts))
	for _, receipt := range receipts {
		if receipt.FinishedAt.Before(since) || !weekReceiptCompleted(receipt) {
			continue
		}
		// A receipt that already carries its own durable Mission reference
		// (Mission m-fed79cd3: set at dispatch time by `enqueue --mission`,
		// `autopilot --mission`, or an op lane's own MissionRef) joins on
		// THAT directly -- no session anchor needed, and it wins over one
		// even when both exist, since it's the exact link the run was
		// dispatched under. Absent, fall back to the session-anchor join
		// unchanged.
		var refs []string
		if ref, ok := sessiongraph.NormalizeMissionRef(receipt.Project, receipt.MissionRef); ok {
			refs = []string{ref}
		} else {
			refs = refsBySession[sessionKey{receipt.Project, receipt.SessionID}]
		}
		tr := missionstep.ReceiptTrust(receipt)
		out = append(out, weekReceipt{
			Project: receipt.Project, Task: receipt.Task, Kind: receipt.Kind,
			Agent: receipt.Agent, Account: receipt.Account,
			Model: receipt.Model, Reason: receipt.Reason, RunID: receipt.RunID,
			SessionID: receipt.SessionID,
			Branch:    receipt.Branch, RoadmapRefs: append([]string(nil), refs...),
			Graded: receipt.Graded, FinishedAt: receipt.FinishedAt,
			Trust: tr.Card, TrustState: string(tr.State), TrustLabel: tr.Label, KnownBy: tr.KnownBy,
		})
	}
	return out
}

func weekStatePath(week string) string {
	return support.Path(filepath.Join("weeks", week+".json"))
}

func loadWeekState(week string) (weekState, error) {
	state := weekState{SchemaVersion: weekSchemaVersion, Week: week, Committed: []weekCommitment{}}
	b, err := os.ReadFile(weekStatePath(week))
	if os.IsNotExist(err) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(b, &state); err != nil {
		return weekState{}, fmt.Errorf("decode Week state: %w", err)
	}
	if state.Week != week {
		return weekState{}, fmt.Errorf("Week state key %q does not match file %q", state.Week, week)
	}
	if state.Committed == nil {
		state.Committed = []weekCommitment{}
	}
	return state, nil
}

func saveWeekState(state weekState) error {
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(weekStatePath(state.Week), append(b, '\n'), 0o600)
}

func mutateWeekCommitment(week string, commitment weekCommitment, remove bool) error {
	lock := support.Path("weeks.lock")
	return store.WithLock(lock, func() error {
		state, err := loadWeekState(week)
		if err != nil {
			return err
		}
		kept := state.Committed[:0]
		found := false
		for _, current := range state.Committed {
			if current.Ref == commitment.Ref {
				found = true
				continue
			}
			kept = append(kept, current)
		}
		if !remove {
			kept = append(kept, commitment)
		}
		if remove && !found {
			return fmt.Errorf("%s is not committed to %s", commitment.Ref, week)
		}
		state.Committed = kept
		return saveWeekState(state)
	})
}

func rollWeekCommitments(now time.Time) (int, error) {
	previousWeek := isoWeekID(now.AddDate(0, 0, -7))
	previous, err := loadWeekState(previousWeek)
	if err != nil {
		return 0, fmt.Errorf("load %s: %w", previousWeek, err)
	}
	eligible, resolveErr := resolveWeekCommitments(previous.Committed)
	if resolveErr != nil {
		return 0, fmt.Errorf("cannot roll commitments while their scope is unavailable: %w", resolveErr)
	}
	currentWeek := isoWeekID(now)
	rolled := 0
	err = store.WithLock(support.Path("weeks.lock"), func() error {
		current, err := loadWeekState(currentWeek)
		if err != nil {
			return err
		}
		existing := make(map[string]bool, len(current.Committed))
		for _, item := range current.Committed {
			existing[item.Ref] = true
		}
		for _, item := range eligible {
			if item.Missing || item.Status == "done" || existing[item.Ref] {
				continue
			}
			item.CommittedAt = now.UTC()
			item.RolledFrom = previousWeek
			current.Committed = append(current.Committed, item)
			existing[item.Ref] = true
			rolled++
		}
		return saveWeekState(current)
	})
	if err != nil {
		return 0, err
	}
	return rolled, nil
}

func buildWeekReview(committed []weekCommitment, finished []weekReceipt) []weekReviewItem {
	return buildWeekReviewChecked(committed, finished, true)
}

// buildWeekReviewChecked is buildWeekReview that knows whether the receipts
// source loaded. With receipts unavailable a done commitment is "not_checked",
// never "unverified": no exact receipt being linked is a claim about data we
// did not read.
func buildWeekReviewChecked(committed []weekCommitment, finished []weekReceipt, receiptsAvailable bool) []weekReviewItem {
	latest := make(map[string]weekReceipt)
	for _, receipt := range finished {
		for _, ref := range receipt.RoadmapRefs {
			current, ok := latest[ref]
			if !ok || receipt.FinishedAt.After(current.FinishedAt) {
				latest[ref] = receipt
			}
		}
	}
	out := make([]weekReviewItem, 0, len(committed))
	for _, item := range committed {
		review := weekReviewItem{Ref: item.Ref, Project: item.Project, Mission: item.Mission, Title: item.Title}
		switch {
		case item.SourceError != "":
			review.Status = weekReviewNotChecked
		case item.Missing:
			review.Status = weekReviewMissing
		case item.Status != "done":
			review.Status = weekReviewUnfinished
		case !receiptsAvailable:
			review.Status = weekReviewNotChecked
		case latest[item.Ref].RunID != "":
			// A linked run, not a grade: see the receipt's trust fields.
			review.Status = weekReviewLinked
			receipt := latest[item.Ref]
			review.Receipt = &receipt
		default:
			review.Status = weekReviewNoReceipt
		}
		out = append(out, review)
	}
	return out
}

func resolveWeekCommitments(committed []weekCommitment) ([]weekCommitment, error) {
	configs, invalid, registryErr := registry.LoadFromCollect(registry.Dir())
	if registryErr == nil && len(invalid) > 0 {
		registryErr = fmt.Errorf("commitment registry is incomplete (%d invalid registration(s))", len(invalid))
	}
	if registryErr != nil {
		for i := range committed {
			committed[i].Missing = false
			committed[i].SourceError = registryErr.Error()
		}
		return committed, registryErr
	}
	var sourceErrors []error
	byProject := make(map[string]registry.ProjectConfig, len(configs))
	for _, config := range configs {
		byProject[config.Name] = config
	}
	for i := range committed {
		item := &committed[i]
		item.Missing, item.SourceError = false, ""
		config, ok := byProject[item.Project]
		if !ok {
			item.Missing = true
			continue
		}
		manifest, err := registry.LoadManifest(config.WorkingDir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				item.Missing = true
			} else {
				cause := fmt.Errorf("commitment %s manifest unavailable: %w", item.Ref, err)
				item.SourceError = cause.Error()
				sourceErrors = append(sourceErrors, cause)
			}
			continue
		}
		ref, ok := roadmap.ParseRef(item.Ref)
		if !ok {
			item.Missing = true
			continue
		}
		index, ok := ref.Resolve(manifest.Missions)
		if !ok {
			item.Missing = true
			continue
		}
		mission := manifest.Missions[index]
		if mission.Title != item.Title {
			// Retain the captured title and flag drift instead of silently
			// accepting a malformed manifest that reused a durable ID.
			item.Missing = true
			continue
		}
		item.Mission = index + 1 // current display position, never identity
		item.Status = mission.Status
	}
	return committed, errors.Join(sourceErrors...)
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

// weekCollectorDeadline bounds each Week section. The desktop app gives the
// whole call 35 s; sections finishing inside this return normally, the rest
// are marked unavailable. A var so tests can shrink it.
var weekCollectorDeadline = 22 * time.Second

// weekDigestBudget bounds the digest's diffstat work, inside the section
// deadline above so a partial digest still arrives (flagged) rather than lost.
// weekUnavailableMarker is the phrase clients match to tell a section that
// produced no data (timed out) from one that is merely partial.
const weekUnavailableMarker = "section unavailable"

const weekDigestBudget = 14 * time.Second

func gatherWeek(ctx context.Context, now time.Time, collectors weekCollectors) weekSnapshot {
	snapshot := weekSnapshot{
		SchemaVersion: weekSchemaVersion,
		Week:          isoWeekID(now), GeneratedAt: now.UTC(),
		NeedsYou: []inboxItem{}, Candidates: []roadmap.MissionCard{}, Finished: []weekReceipt{},
		Committed: []weekCommitment{}, Carryover: []weekCommitment{}, Review: []weekReviewItem{},
		Reminders: []Reminder{}, SourceMS: map[string]int64{}, SourceErrors: map[string]string{},
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	// run gathers one section under weekCollectorDeadline. A collector computes
	// off to the side and returns an apply func; apply runs under mu only if the
	// collector finished in time. A late collector therefore can never mutate
	// the snapshot after it was returned, and an overdue section is reported as
	// unavailable in source_errors (and its source_ms is the deadline) instead
	// of failing the whole call or being shown as fresh.
	run := func(name string, collect func(context.Context) func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			// A child context cancelled on timeout stops the section's own
			// subprocesses (gh, git) instead of leaving them running.
			rctx, cancel := context.WithCancel(ctx)
			defer cancel()
			done := make(chan func(), 1)
			go func() { done <- collect(rctx) }()
			timer := time.NewTimer(weekCollectorDeadline)
			defer timer.Stop()
			select {
			case apply := <-done:
				mu.Lock()
				if apply != nil {
					apply()
				}
				snapshot.SourceMS[name] = time.Since(started).Milliseconds()
				mu.Unlock()
			case <-timer.C:
				mu.Lock()
				snapshot.SourceMS[name] = time.Since(started).Milliseconds()
				snapshot.SourceErrors[name] = fmt.Sprintf("timed out after %s; %s, not fresh data", weekCollectorDeadline.Round(time.Millisecond), weekUnavailableMarker)
				cancel()
				mu.Unlock()
			}
		}()
	}

	if collectors.inbox != nil {
		run("inbox", func(ctx context.Context) func() {
			// Per-leg timing so a slow inbox names its leg.
			legs := map[string]int64{}
			var legMu sync.Mutex
			timed := context.WithValue(ctx, inboxTimingKey{}, func(name string, elapsed time.Duration) {
				legMu.Lock()
				legs[name] = elapsed.Milliseconds()
				legMu.Unlock()
			})
			items := collectors.inbox(timed, now.Add(-48*time.Hour))
			return func() {
				snapshot.NeedsYou = items
				legMu.Lock()
				for name, ms := range legs {
					snapshot.SourceMS["inbox."+name] = ms
				}
				legMu.Unlock()
			}
		})
	}
	var prItems []inboxItem
	if collectors.prReviews != nil {
		run("pr_reviews", func(ctx context.Context) func() {
			items, status := collectors.prReviews(now)
			return func() {
				prItems = items
				snapshot.PRReviews = &status
			}
		})
	}
	run("roadmap", func(ctx context.Context) func() {
		var v []roadmap.MissionCard
		var err error
		if collectors.roadmapChecked != nil {
			v, err = collectors.roadmapChecked()
		} else if collectors.roadmap != nil {
			v = collectors.roadmap()
		}
		return func() {
			snapshot.Candidates = v
			if err != nil {
				snapshot.SourceErrors["roadmap"] = err.Error()
			}
		}
	})
	if collectors.reminders != nil {
		run("reminders", func(ctx context.Context) func() {
			v := collectors.reminders(now)
			return func() { snapshot.Reminders = v }
		})
	}
	if collectors.usage != nil {
		run("usage", func(ctx context.Context) func() { v := collectors.usage(now); return func() { snapshot.Usage = v } })
	}
	run("digest", func(ctx context.Context) func() { v := collectors.digest(); return func() { snapshot.Digest = v } })
	run("receipts", func(ctx context.Context) func() {
		var v []weekReceipt
		var err error
		if collectors.receiptsChecked != nil {
			v, err = collectors.receiptsChecked()
		} else if collectors.receipts != nil {
			v = collectors.receipts()
		} else {
			err = fmt.Errorf("receipt collector unavailable")
		}
		return func() {
			snapshot.Finished = v
			if err != nil {
				snapshot.SourceErrors["receipts"] = err.Error()
			}
		}
	})
	run("committed", func(ctx context.Context) func() {
		committed, err := collectors.committed()
		return func() {
			snapshot.Committed = committed
			if err != nil {
				snapshot.SourceErrors["committed"] = err.Error()
			}
		}
	})
	run("carryover", func(ctx context.Context) func() {
		carryover, err := collectors.carryover()
		return func() {
			snapshot.Carryover = carryover
			if err != nil {
				snapshot.SourceErrors["carryover"] = err.Error()
			}
		}
	})
	if collectors.experiments != nil {
		run("experiments", func(ctx context.Context) func() {
			links, err := collectors.experiments()
			return func() {
				snapshot.Experiments = links.Experiments
				snapshot.ExperimentCampaigns = links.Campaigns
				snapshot.ExperimentSourceErrors = links.SourceErrors
				snapshot.ExperimentRepositoryAliases = links.RepositoryAliases
				if err == nil && len(links.SourceErrors) > 0 {
					err = fmt.Errorf("%d experiment source(s) unavailable", len(links.SourceErrors))
				}
				if err != nil {
					snapshot.SourceErrors["experiments"] = err.Error()
				}
			}
		})
	}
	if collectors.theaterProgress != nil {
		run("theater_progress", func(ctx context.Context) func() {
			progress, err := collectors.theaterProgress()
			return func() {
				snapshot.TheaterProgress = progress
				if err != nil {
					snapshot.SourceErrors["theater_progress"] = err.Error()
				}
			}
		})
	}
	wg.Wait()
	if len(prItems) > 0 {
		snapshot.NeedsYou = append(snapshot.NeedsYou, prItems...)
		sortInboxItems(snapshot.NeedsYou)
	}
	if snapshot.Experiments == nil {
		snapshot.Experiments = []experimentPlanningLink{}
	}
	if snapshot.ExperimentCampaigns == nil {
		snapshot.ExperimentCampaigns = []experimentCampaignRollup{}
	}
	sort.Slice(snapshot.Experiments, func(i, j int) bool {
		a, b := snapshot.Experiments[i], snapshot.Experiments[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.Name < b.Name
	})
	if snapshot.NeedsYou == nil {
		snapshot.NeedsYou = []inboxItem{}
	}
	if snapshot.Candidates == nil {
		snapshot.Candidates = []roadmap.MissionCard{}
	}
	if snapshot.Committed == nil {
		snapshot.Committed = []weekCommitment{}
	}
	if snapshot.Carryover == nil {
		snapshot.Carryover = []weekCommitment{}
	}
	if snapshot.Finished == nil {
		snapshot.Finished = []weekReceipt{}
	}
	if snapshot.Reminders == nil {
		snapshot.Reminders = []Reminder{}
	}
	if snapshot.Digest == nil {
		// Keep the keys clients require, and say the digest produced nothing:
		// without this a failed digest reads as "0 projects, 0 commits".
		snapshot.Digest = json.RawMessage(`{"projects":[]}`)
		if _, has := snapshot.SourceErrors["digest"]; !has {
			snapshot.SourceErrors["digest"] = "digest returned no data; " + weekUnavailableMarker
		}
	}
	if snapshot.Usage.Rows == nil {
		snapshot.Usage.Rows = []fleetUsageRow{}
	}
	// A digest whose diffstat ran out of time is a lower bound, not fresh
	// data: say so beside every other source error.
	var digestNote struct {
		Partial []string `json:"partial_projects"`
	}
	if json.Unmarshal(snapshot.Digest, &digestNote) == nil && len(digestNote.Partial) > 0 {
		if _, timedOut := snapshot.SourceErrors["digest"]; !timedOut {
			snapshot.SourceErrors["digest"] = "diffstat incomplete (lower bound) for: " + strings.Join(digestNote.Partial, ", ")
		}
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
	sort.Slice(snapshot.Committed, func(i, j int) bool {
		if snapshot.Committed[i].Project != snapshot.Committed[j].Project {
			return snapshot.Committed[i].Project < snapshot.Committed[j].Project
		}
		return snapshot.Committed[i].Mission < snapshot.Committed[j].Mission
	})
	committedRefs := make(map[string]bool, len(snapshot.Committed))
	for _, item := range snapshot.Committed {
		committedRefs[item.Ref] = true
	}
	keptCarryover := snapshot.Carryover[:0]
	for _, item := range snapshot.Carryover {
		if !committedRefs[item.Ref] {
			keptCarryover = append(keptCarryover, item)
		}
	}
	snapshot.Carryover = keptCarryover
	sort.Slice(snapshot.Carryover, func(i, j int) bool {
		if snapshot.Carryover[i].Project != snapshot.Carryover[j].Project {
			return snapshot.Carryover[i].Project < snapshot.Carryover[j].Project
		}
		return snapshot.Carryover[i].Mission < snapshot.Carryover[j].Mission
	})
	sort.Slice(snapshot.Finished, func(i, j int) bool {
		if !snapshot.Finished[i].FinishedAt.Equal(snapshot.Finished[j].FinishedAt) {
			return snapshot.Finished[i].FinishedAt.After(snapshot.Finished[j].FinishedAt)
		}
		return snapshot.Finished[i].Project < snapshot.Finished[j].Project
	})
	_, receiptsDown := snapshot.SourceErrors["receipts"]
	snapshot.Review = buildWeekReviewChecked(snapshot.Committed, snapshot.Finished, !receiptsDown)
	snapshot.Checkpoints = []weekCheckpoint{}
	if collectors.missionDue != nil {
		gatherWeekCheckpoints(&snapshot, collectors.missionDue, now)
	}
	return snapshot
}

func cmdWeek(cmd *cobra.Command, args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem week` takes no positional arguments.")
		return 2
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	commitRef, _ := cmd.Flags().GetString("commit")
	uncommitRef, _ := cmd.Flags().GetString("uncommit")
	rollover, _ := cmd.Flags().GetBool("rollover")
	if (cmd.Flags().Changed("commit") || cmd.Flags().Changed("uncommit") || cmd.Flags().Changed("rollover")) &&
		os.Getenv("COMMANDEM_AGENT_RUN") != "" {
		fmt.Fprintln(os.Stderr, "commandem: Week calendar writes are refused in an agent run.")
		return 2
	}
	if os.Getenv(weekBackgroundEnv) == "1" {
		return runWeekBackgroundRefresh()
	}
	selection, _ := cmd.Flags().GetString("week")
	monthSelection, _ := cmd.Flags().GetString("month")
	mutations := 0
	if commitRef != "" {
		mutations++
	}
	if uncommitRef != "" {
		mutations++
	}
	if rollover {
		mutations++
	}
	if mutations > 1 {
		fmt.Fprintln(os.Stderr, "commandem: --commit, --uncommit, and --rollover are mutually exclusive.")
		return 2
	}
	now := time.Now()
	ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
	defer cancel()
	if cmd.Flags().Changed("month") {
		if cmd.Flags().Changed("week") || mutations > 0 {
			fmt.Fprintln(os.Stderr, "commandem: --month is a read-only view and cannot be combined with --week or edits.")
			return 2
		}
		month, err := readWeekCalendarMonth(now, monthSelection)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		if jsonOut {
			return emitJSON(month)
		}
		fmt.Printf("Month %s: %d calendar items.\n", month.Month, len(month.CalendarItems))
		for _, item := range month.CalendarItems {
			fmt.Printf("  %s  %s: %s\n", item.Due, item.Project, item.Title)
		}
		if len(month.SourceErrors) > 0 {
			fmt.Fprintln(os.Stderr, "commandem: some calendar items are unavailable.")
		}
		return 0
	}
	window, err := selectWeekWindow(now, selection)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if mutations > 0 && window.kind(now) == "past" {
		fmt.Fprintln(os.Stderr, "commandem: past weeks are read-only.")
		return 2
	}
	if rollover && window.kind(now) != "current" {
		fmt.Fprintln(os.Stderr, "commandem: --rollover applies only to the current week.")
		return 2
	}
	if rollover {
		if err := archivePreviousWeek(ctx, now); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: archive previous Week: %v\n", err)
			return 1
		}
		if _, err := rollWeekCommitments(now); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: roll Week commitments: %v\n", err)
			return 1
		}
	}
	if rawRef := commitRef + uncommitRef; rawRef != "" {
		ref, ok := roadmap.ParseRef(rawRef)
		if !ok {
			fmt.Fprintln(os.Stderr, "commandem: Week Mission references use <project>@m-xxxxxxxx or the legacy <project>#<n> alias.")
			return 2
		}
		project, code := resolveProject(ref.Project)
		if project == nil {
			return code
		}
		manifest, err := registry.LoadManifest(project.WorkingDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		ref.Project = project.Name // resolveProject accepts a unique alias; persistence does not
		canonical, ok := roadmap.CanonicalizeRef(project.Name, ref.String(), manifest.Missions)
		if !ok {
			fmt.Fprintf(os.Stderr, "commandem: %s does not resolve to a current Mission in %s.\n", rawRef, project.Name)
			return 2
		}
		index, _ := canonical.Resolve(manifest.Missions)
		commitment := weekCommitment{Ref: canonical.String(), Project: project.Name, Mission: index + 1, Title: manifest.Missions[index].Title, CommittedAt: now.UTC()}
		if err := mutateWeekCommitment(isoWeekID(window.start), commitment, uncommitRef != ""); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	}
	var snapshot weekSnapshot
	if cmd.Flags().Changed("week") {
		snapshot, err = readSelectedWeek(ctx, now, window)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: read Week: %v\n", err)
			return 1
		}
	} else {
		snapshot = gatherWeek(ctx, now, defaultWeekCollectors(now))
	}
	if mutations == 0 && snapshot.PRReviews != nil && snapshot.ViewKind != "past" {
		// After the snapshot is built (and printed below), refresh the PR
		// cache in the background; Week itself never waits for it.
		defer func() {
			if t := time.Now(); weekRefreshWanted(*snapshot.PRReviews, t) {
				markWeekRefreshStarted(t)
				weekSpawnRefresh()
			}
		}()
	}
	if jsonOut {
		return emitJSON(snapshot)
	}
	fmt.Printf("Week %s: %d need you, %d committed, %d roadmap candidates, %s, %d reminders.\n",
		snapshot.Week, len(snapshot.NeedsYou), len(snapshot.Committed), len(snapshot.Candidates), weekFinishedSummary(snapshot.Finished), len(snapshot.Reminders))
	for _, c := range snapshot.Checkpoints {
		fmt.Println("  " + weekCheckpointLine(c))
	}
	if snapshot.SourceNote != "" {
		fmt.Println(snapshot.SourceNote)
	}
	for _, item := range snapshot.CalendarItems {
		fmt.Printf("  %s  %s: %s\n", item.Due, item.Project, item.Title)
	}
	fmt.Println("Use `commandem week --json` for the complete Week snapshot.")
	return 0
}
