package main

// `commandem brief-me` generates an AI daily briefing from your project
// state. DRY-RUN by default (never calls Claude without --execute).
// Credit-gated: without --execute it shows the prompt that would be
// sent, an estimated token count, and exits. With --execute it spawns
// `claude -p` and returns a 3-5 sentence actionable briefing.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

// briefMeContext is the assembled context that feeds the Claude prompt.
type briefMeContext struct {
	AttentionProjects []briefMeProject `json:"attention_projects"`
	ActiveProjects    []briefMeProject `json:"active_projects"`
	DigestSummary     json.RawMessage  `json:"digest_summary,omitempty"`
	PendingReviews    int              `json:"pending_reviews"`
	GeneratedAt       string           `json:"generated_at"`
}

type briefMeProject struct {
	Name   string `json:"name"`
	Bucket string `json:"bucket"`
	Action string `json:"action,omitempty"`
	Tags   string `json:"tags,omitempty"`
}

const briefMeSystemPrompt = "You are a developer productivity assistant. " +
	"Based on this project state, write a 3-5 sentence briefing of what I " +
	"should focus on today. Be specific and actionable. Prioritize " +
	"attention-bucket projects, then pending reviews, then active work."

func cmdBriefMe(cmd *cobra.Command, args []string) int {
	execute, _ := cmd.Flags().GetBool("execute")
	period, _ := cmd.Flags().GetString("period")
	model, _ := cmd.Flags().GetString("model")

	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem brief-me` takes no positional arguments.")
		return 2
	}

	// The --model flag is now honored (was previously read + discarded, silently
	// always running Claude). Route through the provider layer so a free
	// on-device/local model can draft the daily briefing too.
	provider, perr := llm.Resolve(model)
	if perr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", perr)
		return 2
	}
	if execute && !provider.Available() {
		fmt.Fprintf(os.Stderr, "commandem: the %s provider isn't available (configure it, or pass --model).\n", provider.Name())
		return 1
	}

	bctx, err := gatherBriefMeContext(period)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	prompt := buildBriefMePrompt(bctx)
	tokens := estimateTokens(prompt)

	if !execute {
		fmt.Println("--- prompt (dry-run) ---")
		fmt.Println(prompt)
		fmt.Println("--- end prompt ---")
		fmt.Printf("\nEstimated input tokens: ~%d\n", tokens)
		if provider.CostPerMillionTokens() > 0 {
			fmt.Printf("Add --execute to send to %s (estimated cost: ~$%.2f)\n",
				provider.Name(), estimateBriefMeCost(tokens))
		} else {
			fmt.Printf("Add --execute to send to %s (on-device / local -- free)\n", provider.Name())
		}
		return 0
	}

	// Execute via the resolved provider; its Query is self-bounded by a timeout.
	result, err := provider.Query(prompt, 500)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Println(result)
	return 0
}

// gatherBriefMeContext assembles the context from status + digest + reviews.
func gatherBriefMeContext(period string) (*briefMeContext, error) {
	ctx := context.Background()

	// Get current project state via snapshot.Fetch.
	snap, err := snapshot.Fetch(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch status: %w", err)
	}

	st, serr := loadState()
	if serr != nil {
		fmt.Fprintf(os.Stderr, "commandem: warning: state load failed; ack/snooze muting disabled: %v\n", serr)
	}
	if st == nil {
		st = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	now := time.Now()

	bctx := &briefMeContext{
		GeneratedAt: now.Format(time.RFC3339),
	}

	for _, p := range snap.Projects {
		if muted, _ := isMuted(p, st, now); muted {
			continue
		}
		bucket := rules.Bucket(p)
		bp := briefMeProject{
			Name:   p.Name,
			Bucket: bucket,
			Action: rules.Suggest(p),
			Tags:   rules.Tags(p),
		}
		switch bucket {
		case "attention":
			bctx.AttentionProjects = append(bctx.AttentionProjects, bp)
		case "active":
			bctx.ActiveProjects = append(bctx.ActiveProjects, bp)
		}
	}

	// Gather digest data (recent work summary).
	bctx.DigestSummary = gatherDigestJSON(period)

	// Count pending reviews (best-effort).
	bctx.PendingReviews = countPendingReviews(ctx)

	return bctx, nil
}

// gatherDigestJSON runs the digest logic internally and returns the JSON.
func gatherDigestJSON(period string) json.RawMessage {
	return gatherDigestJSONCtx(context.Background(), period)
}

// digestParallelism bounds the per-project git fan-out.
const digestParallelism = 8

// gatherDigestJSONCtx is gatherDigestJSON with a deadline on the diffstat
// work. Projects run concurrently (they were serial, so one slow repo plus
// the rest summed); a project whose diffstat did not finish in time is
// reported as diffstat_partial instead of silently under-counted.
func gatherDigestJSONCtx(ctx context.Context, period string) json.RawMessage {
	since, err := parsePeriod(period)
	if err != nil {
		return nil
	}
	configs, err := registry.Load()
	if err != nil {
		return nil
	}
	configs, hidden := roadmap.SelectProjects(configs, roadmap.Options{})

	now := time.Now()
	rep := digestReport{
		Period:            period,
		Since:             since,
		Until:             now,
		HiddenWorkbenches: hidden,
	}
	type row struct {
		dp     digestProject
		active bool
	}
	rows := make([]row, len(configs))
	statStore := loadDigestStatStore() // once per gather; saved once below
	sem := make(chan struct{}, digestParallelism)
	var wg sync.WaitGroup
	for i, c := range configs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, c registry.ProjectConfig) {
			defer wg.Done()
			defer func() { <-sem }()
			commits, latestMsg, filesChanged, ins, del, partial := gitDigestBounded(ctx, c.WorkingDir, since, statStore)
			if commits == 0 {
				return
			}
			stamps := gitCommitTimestamps(c.WorkingDir, since)
			sessions := clusterSessions(stamps)
			hours := totalDuration(sessions).Hours()
			nowMission, pDone, pTotal, progressErr := roadmap.ProgressChecked(c.WorkingDir)
			roadmapError := ""
			if progressErr != nil {
				roadmapError = progressErr.Error()
			}
			rows[i] = row{active: true, dp: digestProject{
				Name:            c.Name,
				Commits:         commits,
				LatestMessage:   latestMsg,
				FilesChanged:    filesChanged,
				Insertions:      ins,
				Deletions:       del,
				EstimatedH:      hours,
				RoadmapNow:      nowMission,
				RoadmapError:    roadmapError,
				MissionsDone:    pDone,
				MissionsTotal:   pTotal,
				Deploys:         deploysSince(c.Name, since),
				DiffstatPartial: partial,
			}}
		}(i, c)
	}
	wg.Wait()
	statStore.save()
	for _, r := range rows {
		if !r.active {
			// Not listed in the week widget's project rows (kept quiet by
			// design, same as before); still counted so idle_count isn't
			// silently zero while idle projects exist.
			rep.IdleCount++
			continue
		}
		rep.Projects = append(rep.Projects, r.dp)
		if r.dp.DiffstatPartial {
			rep.PartialProjects = append(rep.PartialProjects, r.dp.Name)
		}
		// Fold this row's rollup into the report header fields -- the step
		// that was previously missing entirely, leaving digest.total_commits/
		// active_count at 0 while digest.projects held real per-project data
		// (the "0 active projects - 0 commits" demo bug).
		accumulateDigestTotals(&rep, r.dp)
	}

	data, err := json.Marshal(rep)
	if err != nil {
		return nil
	}
	return data
}

// countPendingReviews counts PRs awaiting review across all projects.
// Best-effort: returns 0 if gh is unavailable or errors.
func countPendingReviews(ctx context.Context) int {
	if _, err := exec.LookPath("gh"); err != nil {
		return 0
	}
	configs, err := registry.Load()
	if err != nil {
		return 0
	}
	count := 0
	for _, c := range configs {
		if !isGitRepo(c.WorkingDir) {
			continue
		}
		prs := fetchReviewPRs(ctx, c.Name, c.WorkingDir)
		count += len(prs)
	}
	return count
}

// buildBriefMePrompt constructs the full prompt from gathered context.
func buildBriefMePrompt(bctx *briefMeContext) string {
	contextJSON, _ := json.MarshalIndent(bctx, "", "  ")
	return fmt.Sprintf("%s\n\nContext:\n%s", briefMeSystemPrompt, string(contextJSON))
}

// estimateTokens gives a rough token estimate (1 token per ~4 chars).
func estimateTokens(text string) int {
	return (len(text) + 3) / 4
}

// estimateBriefMeCost returns a rough USD estimate based on input tokens.
// Uses Claude Sonnet pricing (~$3/1M input tokens) as a baseline.
func estimateBriefMeCost(tokens int) float64 {
	return float64(tokens) * 3.0 / 1_000_000
}
