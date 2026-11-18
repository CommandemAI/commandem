package main

import (
	"fmt"
	"net/http"
	"net/smtp"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/support"
)

// digestProject is the per-project summary for the digest report.
type digestProject struct {
	Name          string  `json:"name"`
	Commits       int     `json:"commits"`
	LatestMessage string  `json:"latest_message,omitempty"`
	FilesChanged  int     `json:"files_changed"`
	Insertions    int     `json:"insertions"`
	Deletions     int     `json:"deletions"`
	Branch        string  `json:"branch,omitempty"`
	EstimatedH    float64 `json:"estimated_hours"`
	AttentionHits int     `json:"attention_hits"`
	// Roadmap + deploy activity (composed from the in-repo [[mission]] block and
	// the deploy receipts). Zero values omit from JSON + the text render.
	RoadmapNow    string `json:"roadmap_now,omitempty"`
	RoadmapError  string `json:"roadmap_error,omitempty"`
	MissionsDone  int    `json:"missions_done,omitempty"`
	MissionsTotal int    `json:"missions_total,omitempty"`
	Deploys       int    `json:"deploys,omitempty"`
	// DiffstatPartial marks that the files/insertions/deletions totals are a
	// lower bound: the diffstat deadline ended before every commit was read.
	DiffstatPartial bool `json:"diffstat_partial,omitempty"`
}

type digestReport struct {
	Period    string          `json:"period"`
	Since     time.Time       `json:"since"`
	Until     time.Time       `json:"until"`
	Projects  []digestProject `json:"projects"`
	IdleCount int             `json:"idle_count"`

	HiddenWorkbenches int `json:"hidden_workbenches"`
	// Roll-up totals across the active projects, for the digest header.
	TotalCommits int `json:"total_commits"`
	TotalDeploys int `json:"total_deploys"`
	ActiveCount  int `json:"active_count"`
	// Cross-project roadmap rollup (across ALL projects with a roadmap, not just
	// the active ones): missions done / total, and how many have a "now" mission.
	RoadmapSourceErrors map[string]string `json:"roadmap_source_errors,omitempty"`
	RoadmapDone         int               `json:"roadmap_missions_done"`
	RoadmapTotal        int               `json:"roadmap_missions_total"`
	RoadmapActive       int               `json:"roadmap_active"`
	// PartialProjects names projects whose diffstat is a lower bound.
	PartialProjects []string `json:"partial_projects,omitempty"`
}

// accumulateDigestTotals folds one already-built digestProject row into the
// report's roll-up fields (total_commits/total_deploys/active_count/
// idle_count, plus the cross-project roadmap rollup). This is the one place
// that aggregation runs, so `commandem digest` and the week digest summary
// (gatherDigestJSON) can no longer drift the way they did: gatherDigestJSON
// used to build its own per-project rows and never ran an aggregation step
// at all, so `week --json`'s digest.total_commits/active_count stayed 0
// while digest.projects held real per-project numbers.
func accumulateDigestTotals(rep *digestReport, dp digestProject) {
	// Roadmap rollup accumulates across ALL rows passed in, active or not
	// (the struct's own contract: "not just the active ones").
	if dp.RoadmapError != "" {
		if rep.RoadmapSourceErrors == nil {
			rep.RoadmapSourceErrors = map[string]string{}
		}
		rep.RoadmapSourceErrors[dp.Name] = dp.RoadmapError
	}
	rep.RoadmapDone += dp.MissionsDone
	rep.RoadmapTotal += dp.MissionsTotal
	if dp.RoadmapNow != "" {
		rep.RoadmapActive++
	}
	if dp.Commits == 0 && dp.Deploys == 0 {
		rep.IdleCount++
		return
	}
	rep.ActiveCount++
	rep.TotalCommits += dp.Commits
	rep.TotalDeploys += dp.Deploys
}

// gitDigest collects commit count, latest message, and diffstat for a
// project's working dir within the given period.
func gitDigest(dir string, since time.Time) (commits int, latestMsg string, filesChanged, ins, del int) {
	sinceStr := since.Format(time.RFC3339)

	// Commit count.
	countOut := gitOut(dir, "rev-list", "--count", "--since="+sinceStr, "HEAD")
	if countOut != "" {
		fmt.Sscanf(countOut, "%d", &commits)
	}

	// Latest commit message.
	if commits > 0 {
		latestMsg = gitOut(dir, "log", "-1", "--since="+sinceStr, "--format=%s")
	}

	// Diffstat: files changed, insertions, deletions.
	statOut := gitOut(dir, "log", "--since="+sinceStr, "--pretty=tformat:", "--shortstat")
	if statOut != "" {
		filesChanged, ins, del = parseDiffstat(statOut)
	}

	return
}

// parseDiffstat sums the --shortstat lines from git log output. Each
// non-empty line looks like:
//
//	3 files changed, 45 insertions(+), 12 deletions(-)
//
// Pure function for testability.
func parseDiffstat(raw string) (files, ins, del int) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f, i, d := parseDiffstatLine(line)
		files += f
		ins += i
		del += d
	}
	return
}

// parseDiffstatLine parses one --shortstat summary line.
func parseDiffstatLine(line string) (files, ins, del int) {
	// "3 files changed, 45 insertions(+), 12 deletions(-)"
	// Not all parts are always present (e.g. no deletions).
	parts := strings.Split(line, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		switch {
		case strings.Contains(p, "file"):
			fmt.Sscanf(p, "%d", &files)
		case strings.Contains(p, "insertion"):
			fmt.Sscanf(p, "%d", &ins)
		case strings.Contains(p, "deletion"):
			fmt.Sscanf(p, "%d", &del)
		}
	}
	return
}

// gitCurrentBranch returns the current branch name for a repo.
func gitCurrentBranch(dir string) string {
	return gitOut(dir, "rev-parse", "--abbrev-ref", "HEAD")
}

// countAttentionHits scans history.jsonl for events matching the given
// project name within the period. Returns the count, or 0 if history
// is unavailable. Best-effort (never errors).
func countAttentionHits(projectName string, since time.Time) int {
	history, err := checks.OpenHistory()
	if err != nil {
		return 0
	}
	entries, err := history.Tail(0) // 0 = all
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if e.Project == projectName && !e.TS.Before(since) {
			count++
		}
	}
	return count
}

// deploysSince counts deploy receipts for project on/after since (from the
// deploys.jsonl the deploy verb writes).
func deploysSince(project string, since time.Time) int {
	n := 0
	for _, r := range readDeployReceipts(project, 0) {
		if ts, err := time.Parse(time.RFC3339, r.TS); err == nil && !ts.Before(since) {
			n++
		}
	}
	return n
}

func cmdDigest(cmd *cobra.Command, args []string) int {
	period, _ := cmd.Flags().GetString("period")
	jsonOut, _ := cmd.Flags().GetBool("json")
	includeWorkbenches, _ := cmd.Flags().GetBool("include-workbenches")
	tag, _ := cmd.Flags().GetString("tag")
	group, _ := cmd.Flags().GetString("group")
	send, _ := cmd.Flags().GetString("send")

	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem digest` takes no positional arguments.")
		return 2
	}

	if send != "" && send != "ntfy" && send != "email" {
		fmt.Fprintf(os.Stderr, "commandem: --send must be \"ntfy\" or \"email\", got %q.\n", send)
		return 2
	}

	since, err := parsePeriod(period)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	configs = filterConfigsByGroup(filterConfigsByTag(configs, tag), group)
	configs, hidden := roadmap.SelectProjects(configs, roadmap.Options{IncludeWorkbenches: includeWorkbenches})

	now := time.Now()
	rep := digestReport{
		Period:            period,
		Since:             since,
		Until:             now,
		HiddenWorkbenches: hidden,
	}

	for _, c := range configs {
		commits, latestMsg, filesChanged, ins, del := gitDigest(c.WorkingDir, since)

		// Time estimate reuses the same clustering as `commandem time`.
		stamps := gitCommitTimestamps(c.WorkingDir, since)
		sessions := clusterSessions(stamps)
		hours := totalDuration(sessions).Hours()

		branch := gitCurrentBranch(c.WorkingDir)
		attnHits := countAttentionHits(c.Name, since)
		nowMission, pDone, pTotal, progressErr := roadmap.ProgressChecked(c.WorkingDir)
		roadmapError := ""
		if progressErr != nil {
			roadmapError = progressErr.Error()
		}
		deploys := deploysSince(c.Name, since)

		dp := digestProject{
			Name:          c.Name,
			Commits:       commits,
			LatestMessage: latestMsg,
			FilesChanged:  filesChanged,
			Insertions:    ins,
			Deletions:     del,
			Branch:        branch,
			EstimatedH:    hours,
			AttentionHits: attnHits,
			RoadmapNow:    nowMission,
			RoadmapError:  roadmapError,
			MissionsDone:  pDone,
			MissionsTotal: pTotal,
			Deploys:       deploys,
		}
		rep.Projects = append(rep.Projects, dp)
		accumulateDigestTotals(&rep, dp)
	}

	// Active projects first (by commits descending), idle at the end.
	// (Rollup totals were already accumulated per-row above, order-independent.)
	sort.Slice(rep.Projects, func(i, j int) bool {
		return rep.Projects[i].Commits > rep.Projects[j].Commits
	})

	if jsonOut {
		printRoadmapWorkbenchNote(os.Stderr, rep.HiddenWorkbenches)
		return emitJSON(rep)
	}

	// Build the human-readable digest text.
	digestText := renderDigestText(rep, since, now)

	// If --send is specified, deliver and exit.
	if send != "" {
		if err := digestSend(send, digestText, since, now); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		return 0
	}

	// Default: print to stdout.
	fmt.Print(digestText)
	return 0
}

// renderDigestText produces the human-readable digest output as a string.
func renderDigestText(rep digestReport, since, now time.Time) string {
	var b strings.Builder
	sinceStr := since.Format("Jan 2")
	nowStr := now.Format("Jan 2, 2006")
	fmt.Fprintf(&b, "Commandem Digest: %s - %s\n", sinceStr, nowStr)
	fmt.Fprintf(&b, "%d active project(s), %d commit(s), %d deploy(s).\n",
		rep.ActiveCount, rep.TotalCommits, rep.TotalDeploys)
	if cause := roadmap.SourceReadError(rep.RoadmapSourceErrors); cause != nil {
		fmt.Fprintf(&b, "Roadmap totals incomplete: %v\n", cause)
	}
	if rep.RoadmapTotal > 0 {
		fmt.Fprintf(&b, "Roadmaps: %d/%d Missions done across %d project(s) with active work.\n",
			rep.RoadmapDone, rep.RoadmapTotal, rep.RoadmapActive)
	}
	b.WriteString("\n")

	for _, p := range rep.Projects {
		if p.Commits == 0 && p.Deploys == 0 {
			continue
		}
		fmt.Fprintf(&b, "%s (%d commits, ~%.1fh estimated)\n", p.Name, p.Commits, p.EstimatedH)
		if p.LatestMessage != "" {
			fmt.Fprintf(&b, "  Latest: %s\n", p.LatestMessage)
		}
		if p.FilesChanged > 0 {
			fmt.Fprintf(&b, "  Files: %d changed (+%d, -%d)\n",
				p.FilesChanged, p.Insertions, p.Deletions)
		}
		if p.Branch != "" {
			fmt.Fprintf(&b, "  Branch: %s\n", p.Branch)
		}
		if p.MissionsTotal > 0 {
			line := fmt.Sprintf("  Roadmap: %d/%d Missions done", p.MissionsDone, p.MissionsTotal)
			if p.RoadmapNow != "" {
				line += ", now: " + p.RoadmapNow
			}
			fmt.Fprintln(&b, line)
		}
		if p.Deploys > 0 {
			fmt.Fprintf(&b, "  Deploys: %d\n", p.Deploys)
		}
		if p.AttentionHits > 0 {
			fmt.Fprintf(&b, "  Attention events: %d\n", p.AttentionHits)
		}
		fmt.Fprintln(&b)
	}
	if rep.IdleCount > 0 {
		fmt.Fprintf(&b, "%d project(s) idle (no commits or deploys in period)\n", rep.IdleCount)
	}
	printRoadmapWorkbenchNote(&b, rep.HiddenWorkbenches)
	return b.String()
}

// digestSend dispatches the digest text via the requested method.
func digestSend(method, body string, since, now time.Time) error {
	switch method {
	case "ntfy":
		return digestSendNtfy(body)
	case "email":
		return digestSendEmail(body, since, now)
	default:
		return fmt.Errorf("unknown send method %q (expected ntfy or email)", method)
	}
}

// digestSendNtfy posts the digest to ntfy.sh.
func digestSendNtfy(body string) error {
	topic := os.Getenv("COMMANDEM_NTFY_TOPIC")
	if topic == "" {
		prefs, err := support.LoadPreferences()
		if err == nil && prefs.NtfyTopic != "" {
			topic = prefs.NtfyTopic
		}
	}
	if topic == "" {
		return fmt.Errorf("ntfy topic not configured (set COMMANDEM_NTFY_TOPIC env or `commandem prefs ntfy_topic <topic>`)")
	}

	if err := sendNtfy(topic, body); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "commandem: digest sent via ntfy (topic: %s)\n", topic)
	return nil
}

// sendNtfy performs the HTTP POST to ntfy.sh. Exported logic for testability.
func sendNtfy(topic, body string) error {
	url := ntfyURL(topic)
	req, err := http.NewRequest("POST", url, strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("ntfy request: %w", err)
	}
	req.Header.Set("Title", "Commandem Digest")
	req.Header.Set("Priority", "default")

	// Bound the request: the default client has no timeout and this
	// request carries no deadline context, so an unresponsive ntfy
	// endpoint would hang the digest indefinitely.
	cl := &http.Client{Timeout: 15 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return fmt.Errorf("ntfy send: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy: server returned %d", resp.StatusCode)
	}
	return nil
}

// ntfyURL constructs the ntfy.sh endpoint URL for a topic.
func ntfyURL(topic string) string {
	return "https://ntfy.sh/" + topic
}

// digestSendEmail sends the digest via SMTP.
func digestSendEmail(body string, since, now time.Time) error {
	cfg, err := loadSMTPConfig()
	if err != nil {
		return err
	}

	subject := fmt.Sprintf("Commandem Digest: %s - %s",
		since.Format("Jan 2"), now.Format("Jan 2, 2006"))

	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s",
		cfg.User, cfg.To, subject, body)

	auth := smtp.PlainAuth("", cfg.User, cfg.Pass, cfg.Host)
	addr := cfg.Host + ":" + cfg.Port
	if err := smtp.SendMail(addr, auth, cfg.User, []string{cfg.To}, []byte(msg)); err != nil {
		return fmt.Errorf("smtp send: %w", err)
	}

	fmt.Fprintf(os.Stderr, "commandem: digest sent via email (to: %s)\n", cfg.To)
	return nil
}

// smtpConfig holds the SMTP settings for digest email delivery.
type smtpConfig struct {
	Host string
	Port string
	User string
	Pass string
	To   string
}

// loadSMTPConfig reads SMTP config from environment variables.
// Returns a descriptive error listing missing vars.
func loadSMTPConfig() (smtpConfig, error) {
	cfg := smtpConfig{
		Host: os.Getenv("COMMANDEM_SMTP_HOST"),
		Port: os.Getenv("COMMANDEM_SMTP_PORT"),
		User: os.Getenv("COMMANDEM_SMTP_USER"),
		Pass: os.Getenv("COMMANDEM_SMTP_PASS"),
		To:   os.Getenv("COMMANDEM_SMTP_TO"),
	}

	var missing []string
	if cfg.Host == "" {
		missing = append(missing, "COMMANDEM_SMTP_HOST")
	}
	if cfg.Port == "" {
		missing = append(missing, "COMMANDEM_SMTP_PORT")
	}
	if cfg.User == "" {
		missing = append(missing, "COMMANDEM_SMTP_USER")
	}
	if cfg.Pass == "" {
		missing = append(missing, "COMMANDEM_SMTP_PASS")
	}
	if cfg.To == "" {
		missing = append(missing, "COMMANDEM_SMTP_TO")
	}
	if len(missing) > 0 {
		return cfg, fmt.Errorf("email delivery requires env vars: %s", strings.Join(missing, ", "))
	}
	return cfg, nil
}
