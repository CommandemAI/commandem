package main

// `commandem week` is the read model for the Week product surface. It joins
// the already-authoritative roadmap, inbox, reminder, receipt, digest, and
// provider-usage stores in one process. The collectors run concurrently so a
// slow GitHub inbox fan-out or git digest cannot create the ~11 second
// subprocess waterfall measured in the mission-505 audit.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/experiment"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workspace"
)

const weekSchemaVersion = 1

type weekReceipt struct {
	Project     string    `json:"project"`
	Task        string    `json:"task"`
	Kind        string    `json:"kind"`
	Agent       string    `json:"agent,omitempty"`
	Account     string    `json:"account,omitempty"`
	Model       string    `json:"model,omitempty"`
	Reason      string    `json:"reason"`
	RunID       string    `json:"run_id,omitempty"`
	SessionID   string    `json:"session_id,omitempty"`
	Branch      string    `json:"branch,omitempty"`
	RoadmapRefs []string  `json:"roadmap_refs,omitempty"`
	Graded      string    `json:"graded,omitempty"`
	FinishedAt  time.Time `json:"finished_at"`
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
}

type weekReviewItem struct {
	Ref     string       `json:"ref"`
	Project string       `json:"project"`
	Mission int          `json:"mission"`
	Title   string       `json:"title"`
	Status  string       `json:"status"` // verified | unverified | unfinished | missing
	Receipt *weekReceipt `json:"receipt,omitempty"`
}

type weekState struct {
	SchemaVersion int              `json:"schema_version"`
	Week          string           `json:"week"`
	Committed     []weekCommitment `json:"committed"`
}

type weekSnapshot struct {
	Experiments                 []experimentPlanningLink          `json:"experiments"`
	ExperimentCampaigns         []experimentCampaignRollup        `json:"experiment_campaigns"`
	ExperimentSourceErrors      []experiment.FleetManifestError   `json:"experiment_source_errors,omitempty"`
	ExperimentRepositoryAliases []experiment.FleetRepositoryAlias `json:"experiment_repository_aliases,omitempty"`
	SchemaVersion               int                               `json:"schema_version"`
	Week                        string                            `json:"week"`
	GeneratedAt                 time.Time                         `json:"generated_at"`
	NeedsYou                    []inboxItem                       `json:"needs_you"`
	Committed                   []weekCommitment                  `json:"committed"`
	Carryover                   []weekCommitment                  `json:"carryover"`
	Review                      []weekReviewItem                  `json:"review"`
	Candidates                  []roadmap.MissionCard             `json:"candidates"`
	Finished                    []weekReceipt                     `json:"finished"`
	Reminders                   []Reminder                        `json:"reminders"`
	Usage                       fleetUsageReport                  `json:"usage"`
	Digest                      json.RawMessage                   `json:"digest"`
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
	roadmap     func() []roadmap.MissionCard
	// theaterProgress is optional like experiments; a nil value skips the
	// source entirely (no SourceMS entry), matching the existing experiments
	// optionality so pre-existing collector literals in tests keep compiling
	// unchanged.
	theaterProgress func() ([]roadmap.TheaterRollupRow, error)
	reminders       func(time.Time) []Reminder
	usage           func(time.Time) fleetUsageReport
	digest          func() json.RawMessage
	receipts        func() []weekReceipt
	committed       func() ([]weekCommitment, error)
	carryover       func() ([]weekCommitment, error)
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
			return gatherInbox(ctx, cutoff, "", false)
		},
		roadmap: func() []roadmap.MissionCard {
			cards, _ := roadmap.BoardData()
			out := make([]roadmap.MissionCard, 0, len(cards))
			for _, card := range cards {
				if card.Status == "now" || card.Status == "next" {
					out = append(out, card)
				}
			}
			return out
		},
		theaterProgress: roadmap.TheaterRollup,
		reminders:       collectReminders,
		usage:           readFleetUsage,
		digest: func() json.RawMessage {
			return gatherDigestJSON("7d")
		},
		receipts: func() []weekReceipt {
			receipts, _ := agents.RecentReceipts(0)
			anchors, _ := sessiongraph.LoadAnchors()
			return joinWeekReceiptRefs(receipts, anchors, since)
		},
		committed: func() ([]weekCommitment, error) {
			state, err := loadWeekState(isoWeekID(now))
			if err != nil {
				return nil, err
			}
			return resolveWeekCommitments(state.Committed), nil
		},
		carryover: func() ([]weekCommitment, error) {
			state, err := loadWeekState(isoWeekID(now.AddDate(0, 0, -7)))
			if err != nil {
				return nil, err
			}
			resolved := resolveWeekCommitments(state.Committed)
			out := make([]weekCommitment, 0, len(resolved))
			for _, item := range resolved {
				if !item.Missing && item.Status != "done" {
					out = append(out, item)
				}
			}
			return out, nil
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
		out = append(out, weekReceipt{
			Project: receipt.Project, Task: receipt.Task, Kind: receipt.Kind,
			Agent: receipt.Agent, Account: receipt.Account,
			Model: receipt.Model, Reason: receipt.Reason, RunID: receipt.RunID,
			SessionID: receipt.SessionID,
			Branch:    receipt.Branch, RoadmapRefs: append([]string(nil), refs...),
			Graded: receipt.Graded, FinishedAt: receipt.FinishedAt,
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
	eligible := resolveWeekCommitments(previous.Committed)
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
		case item.Missing:
			review.Status = "missing"
		case item.Status != "done":
			review.Status = "unfinished"
		case latest[item.Ref].RunID != "":
			review.Status = "verified"
			receipt := latest[item.Ref]
			review.Receipt = &receipt
		default:
			review.Status = "unverified"
		}
		out = append(out, review)
	}
	return out
}

func resolveWeekCommitments(committed []weekCommitment) []weekCommitment {
	configs, _ := registry.Load()
	byProject := make(map[string]registry.ProjectConfig, len(configs))
	for _, config := range configs {
		byProject[config.Name] = config
	}
	for i := range committed {
		item := &committed[i]
		config, ok := byProject[item.Project]
		if !ok {
			item.Missing = true
			continue
		}
		manifest, err := registry.LoadManifest(config.WorkingDir)
		if err != nil {
			item.Missing = true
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
	return committed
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
		NeedsYou: []inboxItem{}, Candidates: []roadmap.MissionCard{}, Finished: []weekReceipt{},
		Committed: []weekCommitment{}, Carryover: []weekCommitment{}, Review: []weekReviewItem{},
		Reminders: []Reminder{}, SourceMS: map[string]int64{}, SourceErrors: map[string]string{},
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
	run("committed", func() {
		committed, err := collectors.committed()
		snapshot.Committed = committed
		if err != nil {
			mu.Lock()
			snapshot.SourceErrors["committed"] = err.Error()
			mu.Unlock()
		}
	})
	run("carryover", func() {
		carryover, err := collectors.carryover()
		snapshot.Carryover = carryover
		if err != nil {
			mu.Lock()
			snapshot.SourceErrors["carryover"] = err.Error()
			mu.Unlock()
		}
	})
	if collectors.experiments != nil {
		run("experiments", func() {
			links, err := collectors.experiments()
			snapshot.Experiments = links.Experiments
			snapshot.ExperimentCampaigns = links.Campaigns
			snapshot.ExperimentSourceErrors = links.SourceErrors
			snapshot.ExperimentRepositoryAliases = links.RepositoryAliases
			if err == nil && len(links.SourceErrors) > 0 {
				err = fmt.Errorf("%d experiment source(s) unavailable", len(links.SourceErrors))
			}
			if err != nil {
				mu.Lock()
				snapshot.SourceErrors["experiments"] = err.Error()
				mu.Unlock()
			}
		})
	}
	if collectors.theaterProgress != nil {
		run("theater_progress", func() {
			progress, err := collectors.theaterProgress()
			snapshot.TheaterProgress = progress
			if err != nil {
				mu.Lock()
				snapshot.SourceErrors["theater_progress"] = err.Error()
				mu.Unlock()
			}
		})
	}
	wg.Wait()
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
	snapshot.Review = buildWeekReview(snapshot.Committed, snapshot.Finished)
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
	if rollover {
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
		if err := mutateWeekCommitment(isoWeekID(now), commitment, uncommitRef != ""); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	snapshot := gatherWeek(ctx, now, defaultWeekCollectors(now))
	if jsonOut {
		return emitJSON(snapshot)
	}
	fmt.Printf("Week %s: %d need you, %d committed, %d roadmap candidates, %d verified completions, %d reminders.\n",
		snapshot.Week, len(snapshot.NeedsYou), len(snapshot.Committed), len(snapshot.Candidates), len(snapshot.Finished), len(snapshot.Reminders))
	fmt.Println("Use `commandem week --json` for the complete Week snapshot.")
	return 0
}
