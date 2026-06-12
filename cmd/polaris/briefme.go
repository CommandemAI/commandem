package main

// `polaris brief-me` generates an AI daily briefing from your project
// state. DRY-RUN by default (never calls Claude without --execute).
// Credit-gated: without --execute it shows the prompt that would be
// sent, an estimated token count, and exits. With --execute it spawns
// `claude -p` and returns a 3-5 sentence actionable briefing.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/example-org/private-repo/internal/snapshot"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/example-org/private-repo/internal/claudebin"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/rules"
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

func cmdBriefMe(args []string) int {
	fs := flag.NewFlagSet("brief-me", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: polaris brief-me [--execute] [--period <duration>]")
		fmt.Fprintln(fs.Output(),
			"  Generate an AI daily briefing from your project state.")
		fmt.Fprintln(fs.Output(),
			"  Default: dry-run (shows the prompt without calling Claude).")
		fs.PrintDefaults()
	}
	execute := fs.Bool("execute", false, "Actually call Claude (costs quota).")
	period := fs.String("period", "1d", "Time window for digest data (e.g. 1d, 7d, 12h).")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(fs.Args()) > 0 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris brief-me` takes no positional arguments.")
		return 2
	}

	// Validate claude is available before gathering context.
	if *execute {
		if claudebin.Path() == "" {
			fmt.Fprintln(os.Stderr, "polaris: "+claudebin.NotFoundMsg)
			return 1
		}
	}

	bctx, err := gatherBriefMeContext(*period)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	prompt := buildBriefMePrompt(bctx)
	tokens := estimateTokens(prompt)

	if !*execute {
		fmt.Println("--- prompt (dry-run) ---")
		fmt.Println(prompt)
		fmt.Println("--- end prompt ---")
		fmt.Printf("\nEstimated input tokens: ~%d\n", tokens)
		fmt.Printf("Add --execute to send to Claude (estimated cost: ~$%.2f)\n",
			estimateBriefMeCost(tokens))
		return 0
	}

	// Execute: spawn claude -p.
	ctx, cancel := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer cancel()

	result, err := runBriefMeClaude(ctx, prompt)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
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
		fmt.Fprintf(os.Stderr, "polaris: warning: state load failed; ack/snooze muting disabled: %v\n", serr)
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
	since, err := parsePeriod(period)
	if err != nil {
		return nil
	}
	configs, err := registry.Load()
	if err != nil {
		return nil
	}

	now := time.Now()
	rep := digestReport{
		Period: period,
		Since:  since,
		Until:  now,
	}
	for _, c := range configs {
		commits, latestMsg, filesChanged, ins, del := gitDigest(c.WorkingDir, since)
		if commits == 0 {
			continue
		}
		stamps := gitCommitTimestamps(c.WorkingDir, since)
		sessions := clusterSessions(stamps)
		hours := totalDuration(sessions).Hours()
		rep.Projects = append(rep.Projects, digestProject{
			Name:          c.Name,
			Commits:       commits,
			LatestMessage: latestMsg,
			FilesChanged:  filesChanged,
			Insertions:    ins,
			Deletions:     del,
			EstimatedH:    hours,
		})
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

// runBriefMeClaude spawns `claude -p` with the briefing prompt.
func runBriefMeClaude(ctx context.Context, prompt string) (string, error) {
	bin := claudebin.Path()
	if bin == "" {
		return "", errors.New(claudebin.NotFoundMsg)
	}
	cmd := exec.CommandContext(ctx, bin,
		"-p",
		"--output-format", "text",
		"--max-tokens", "500",
		prompt,
	)
	cmd.Env = claudeEnvForBriefMe()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("claude failed: %s", msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// claudeEnvForBriefMe strips nested-session markers (same as agents).
func claudeEnvForBriefMe() []string {
	src := os.Environ()
	out := make([]string, 0, len(src))
	for _, kv := range src {
		drop := false
		for _, v := range []string{"CLAUDECODE", "CLAUDE_CODE_SSE_PORT"} {
			if strings.HasPrefix(kv, v+"=") {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return claudebin.EnsurePATH(out)
}
