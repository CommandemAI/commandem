package main

// `commandem plan` is the fleet-wide planning read model. Roadmaps remain the
// source of truth; this command joins their mission and campaign identities to
// the current Week commitments, needs-you inbox, and provider capacity in one
// concurrent snapshot. The app can therefore render Plan without launching a
// subprocess per project or inventing a second task store.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/roadmap"
)

const planSchemaVersion = 1
const planInboxPartialMessage = "PR reviews omitted from Plan; use commandem inbox to request PR reviews."

type planInboxCoverage struct {
	Partial bool     `json:"partial"`
	Omitted []string `json:"omitted"`
}

type planSnapshot struct {
	SchemaVersion int                    `json:"schema_version"`
	GeneratedAt   time.Time              `json:"generated_at"`
	Week          string                 `json:"week"`
	Missions      []roadmap.MissionCard  `json:"missions"`
	Campaigns     []roadmap.CampaignCard `json:"campaigns"`
	Committed     []weekCommitment       `json:"committed"`
	NeedsYou      []inboxItem            `json:"needs_you"`
	ActiveNow     []planActiveWork       `json:"active_now"`
	// MissionLastRun maps "Project@m-id" to the newest run/receipt time.
	MissionLastRun map[string]string      `json:"mission_last_run"`
	Usage          fleetUsageReport       `json:"usage"`
	Resources      []planResourceCapacity `json:"resource_capacity"`
	SourceMS       map[string]int64       `json:"source_ms"`
	SourceErrors   map[string]string      `json:"source_errors,omitempty"`
	InboxCoverage  *planInboxCoverage     `json:"inbox_coverage,omitempty"`
}

type planCollectors struct {
	roadmaps      func() ([]roadmap.MissionCard, []roadmap.CampaignCard, error)
	committed     func() ([]weekCommitment, error)
	inbox         func(context.Context, time.Time) ([]inboxItem, error)
	usage         func(time.Time) (fleetUsageReport, error)
	resources     func(context.Context) ([]planResourceCapacity, error)
	inboxCoverage *planInboxCoverage
	// activity derives Active now and last-run times from the loaded
	// Missions; nil in collectors that do not supply it.
	activity func([]roadmap.MissionCard, time.Time) ([]planActiveWork, map[string]string, error)
}

func defaultPlanCollectors(now time.Time) planCollectors {
	collectors := planCollectors{
		roadmaps: func() ([]roadmap.MissionCard, []roadmap.CampaignCard, error) {
			missions, campaigns, _, sourceErrors := roadmap.BoardDataChecked(roadmap.Options{})
			return missions, campaigns, roadmap.SourceReadError(sourceErrors)
		},
		committed: func() ([]weekCommitment, error) {
			state, err := loadWeekState(isoWeekID(now))
			if err != nil {
				return nil, err
			}
			return resolveWeekCommitments(state.Committed)
		},
		inbox: func(ctx context.Context, cutoff time.Time) ([]inboxItem, error) {
			// Plan is a partial planning read: PR review fan-out belongs to inbox.
			return gatherInbox(ctx, cutoff, "", true), errors.New(planInboxPartialMessage)
		},
		inboxCoverage: &planInboxCoverage{Partial: true, Omitted: []string{"prs"}},
		usage: func(at time.Time) (fleetUsageReport, error) {
			return readFleetUsage(at), nil
		},
		resources: readPlanResourceCapacity,
		activity:  readPlanActivity,
	}
	return seededDemoPlanCollectors(collectors, os.Getenv("COMMANDEM_SEEDED_DEMO") == "1")
}

// A fixture workspace is not a fixture machine or provider account. Do not
// contact those collectors and then merely hide the measured host values.
// Errors keep the real Plan JSON partial rather than forging empty success.
const demoPlanUnavailable = "Not available in demo"

func seededDemoPlanCollectors(collectors planCollectors, demo bool) planCollectors {
	if !demo {
		return collectors
	}
	collectors.usage = func(time.Time) (fleetUsageReport, error) {
		return fleetUsageReport{SchemaVersion: 1, Rows: []fleetUsageRow{}}, errors.New(demoPlanUnavailable)
	}
	collectors.resources = func(context.Context) ([]planResourceCapacity, error) {
		return []planResourceCapacity{}, errors.New(demoPlanUnavailable)
	}
	return collectors
}

func gatherPlan(ctx context.Context, now time.Time, collectors planCollectors) planSnapshot {
	snapshot := planSnapshot{
		SchemaVersion:  planSchemaVersion,
		GeneratedAt:    now.UTC(),
		Week:           isoWeekID(now),
		Missions:       []roadmap.MissionCard{},
		Campaigns:      []roadmap.CampaignCard{},
		Committed:      []weekCommitment{},
		NeedsYou:       []inboxItem{},
		ActiveNow:      []planActiveWork{},
		MissionLastRun: map[string]string{},
		Resources:      []planResourceCapacity{},
		SourceMS:       map[string]int64{},
		SourceErrors:   map[string]string{},
		InboxCoverage:  collectors.inboxCoverage,
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	run := func(name string, collect func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			err := collect()
			mu.Lock()
			defer mu.Unlock()
			snapshot.SourceMS[name] = time.Since(started).Milliseconds()
			if err != nil {
				snapshot.SourceErrors[name] = err.Error()
			}
		}()
	}

	run("roadmaps", func() error {
		missions, campaigns, err := collectors.roadmaps()
		if missions != nil {
			snapshot.Missions = missions
		}
		if campaigns != nil {
			snapshot.Campaigns = campaigns
		}
		return err
	})
	run("committed", func() error {
		committed, err := collectors.committed()
		if committed != nil {
			snapshot.Committed = committed
		}
		return err
	})
	run("inbox", func() error {
		// Fixed, content-free leg names only; omitted legs have no measured key.
		timedCtx := context.WithValue(ctx, inboxTimingKey{}, func(name string, elapsed time.Duration) {
			mu.Lock()
			snapshot.SourceMS["inbox."+name] = elapsed.Milliseconds()
			mu.Unlock()
		})
		items, err := collectors.inbox(timedCtx, now.Add(-48*time.Hour))
		if items != nil {
			snapshot.NeedsYou = items
		}
		return err
	})
	run("usage", func() error {
		usage, err := collectors.usage(now)
		snapshot.Usage = usage
		return err
	})
	run("resources", func() error {
		resources, err := collectors.resources(ctx)
		if resources != nil {
			snapshot.Resources = resources
		}
		return err
	})
	wg.Wait()

	if collectors.activity != nil {
		active, last, err := collectors.activity(snapshot.Missions, now)
		if active != nil {
			snapshot.ActiveNow = active
		}
		if last != nil {
			snapshot.MissionLastRun = last
		}
		if err != nil {
			snapshot.SourceErrors["activity"] = err.Error()
		}
	}

	sort.Slice(snapshot.Missions, func(i, j int) bool {
		if snapshot.Missions[i].Project != snapshot.Missions[j].Project {
			return snapshot.Missions[i].Project < snapshot.Missions[j].Project
		}
		return snapshot.Missions[i].Index < snapshot.Missions[j].Index
	})
	sort.Slice(snapshot.Campaigns, func(i, j int) bool {
		if snapshot.Campaigns[i].Project != snapshot.Campaigns[j].Project {
			return snapshot.Campaigns[i].Project < snapshot.Campaigns[j].Project
		}
		return snapshot.Campaigns[i].Index < snapshot.Campaigns[j].Index
	})
	sort.Slice(snapshot.Committed, func(i, j int) bool {
		if snapshot.Committed[i].Project != snapshot.Committed[j].Project {
			return snapshot.Committed[i].Project < snapshot.Committed[j].Project
		}
		return snapshot.Committed[i].Mission < snapshot.Committed[j].Mission
	})
	return snapshot
}

func cmdPlan(cmd *cobra.Command, args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem plan` takes no positional arguments.")
		return 2
	}
	now := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	snapshot := gatherPlan(ctx, now, defaultPlanCollectors(now))
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		return emitJSON(snapshot)
	}
	fmt.Printf("Plan: %d Missions across the Fleet, %d Campaigns, %d committed to %s, %d need you.\n",
		len(snapshot.Missions), len(snapshot.Campaigns), len(snapshot.Committed), snapshot.Week, len(snapshot.NeedsYou))
	fmt.Println(planInboxPartialMessage)
	fmt.Println("Use `commandem plan --json` for the planning snapshot and coverage details.")
	return 0
}
