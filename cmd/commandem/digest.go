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
	// Roadmap + deploy activity (composed from the in-repo [[phase]] block and
	// the deploy receipts). Zero values omit from JSON + the text render.
	RoadmapNow  string `json:"roadmap_now,omitempty"`
	PhasesDone  int    `json:"phases_done,omitempty"`
	PhasesTotal int    `json:"phases_total,omitempty"`
	Deploys     int    `json:"deploys,omitempty"`
}

type digestReport struct {
	Period    string          `json:"period"`
	Since     time.Time       `json:"since"`
	Until     time.Time       `json:"until"`
	Projects  []digestProject `json:"projects"`
	IdleCount int             `json:"idle_count"`
	// Roll-up totals across the active projects, for the digest header.
	TotalCommits int `json:"total_commits"`
	TotalDeploys int `json:"total_deploys"`
	ActiveCount  int `json:"active_count"`
	// Cross-project roadmap rollup (across ALL projects with a roadmap, not just
	// the active ones): phases done / total, and how many have a "now" phase.
	RoadmapDone   int `json:"roadmap_phases_done"`
	RoadmapTotal  int `json:"roadmap_phases_total"`
	RoadmapActive int `json:"roadmap_active"`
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

// roadmapProgress reads the project's in-repo [[phase]] block and returns the
// current "now" phase title (if any) plus done/total phase counts. Zero values
// when there's no manifest or no roadmap.
func roadmapProgress(workingDir string) (nowPhase string, done, total int) {
	cfg, err := registry.LoadManifest(workingDir)
	if err != nil {
		return "", 0, 0
	}
	total = len(cfg.Phases)
	for _, ph := range cfg.Phases {
		switch ph.Status {
		case "done":
			done++
		case "now":
			if nowPhase == "" {
				nowPhase = ph.Title
			}
		}
	}
	return nowPhase, done, total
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

	now := time.Now()
	rep := digestReport{
		Period: period,
		Since:  since,
		Until:  now,
	}

	for _, c := range configs {
		commits, latestMsg, filesChanged, ins, del := gitDigest(c.WorkingDir, since)

		// Time estimate reuses the same clustering as `commandem time`.
		stamps := gitCommitTimestamps(c.WorkingDir, since)
		sessions := clusterSessions(stamps)
		hours := totalDuration(sessions).Hours()

		branch := gitCurrentBranch(c.WorkingDir)
		attnHits := countAttentionHits(c.Name, since)
		nowPhase, pDone, pTotal := roadmapProgress(c.WorkingDir)
		deploys := deploysSince(c.Name, since)

		// Roadmap rollup accumulates across ALL projects with a roadmap.
		rep.RoadmapDone += pDone
		rep.RoadmapTotal += pTotal
		if nowPhase != "" {
			rep.RoadmapActive++
		}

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
			RoadmapNow:    nowPhase,
			PhasesDone:    pDone,
			PhasesTotal:   pTotal,
			Deploys:       deploys,
		}
		rep.Projects = append(rep.Projects, dp)
	}

	// Active projects first (by commits descending), idle at the end.
	sort.Slice(rep.Projects, func(i, j int) bool {
		return rep.Projects[i].Commits > rep.Projects[j].Commits
	})

	idle := 0
	for _, p := range rep.Projects {
		if p.Commits == 0 && p.Deploys == 0 {
			idle++
		} else {
			rep.ActiveCount++
			rep.TotalCommits += p.Commits
			rep.TotalDeploys += p.Deploys
		}
	}
	rep.IdleCount = idle

	if jsonOut {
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
	fmt.Fprintf(&b, "Polaris Digest: %s - %s\n", sinceStr, nowStr)
	fmt.Fprintf(&b, "%d active project(s), %d commit(s), %d deploy(s).\n",
		rep.ActiveCount, rep.TotalCommits, rep.TotalDeploys)
	if rep.RoadmapTotal > 0 {
		fmt.Fprintf(&b, "Roadmaps: %d/%d phases done across %d project(s) with active work.\n",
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
		if p.PhasesTotal > 0 {
			line := fmt.Sprintf("  Roadmap: %d/%d phases done", p.PhasesDone, p.PhasesTotal)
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
	req.Header.Set("Title", "Polaris Digest")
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

	subject := fmt.Sprintf("Polaris Digest: %s - %s",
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
