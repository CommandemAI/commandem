package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/planningoutcomes"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

func interactionJournalPaths() []string {
	return []string{
		support.Path("interaction_go.jsonl"),
		support.Path("interaction_events.jsonl"),
		support.Path("interaction_ios_import.jsonl"),
		support.Path(interactionevents.NotificationJournalFile),
	}
}

func cmdMetrics(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem metrics [--family FAMILY] [--json|--export PATH|--verify-installed]")
		return 2
	}
	family, _ := cmd.Flags().GetString("family")
	planningProject, _ := cmd.Flags().GetString("planning")
	week, _ := cmd.Flags().GetString("week")
	exportPath, _ := cmd.Flags().GetString("export")
	asJSON, _ := cmd.Flags().GetBool("json")
	verifyInstalled, _ := cmd.Flags().GetBool("verify-installed")
	reliability, _ := cmd.Flags().GetBool("reliability")
	if ops, _ := cmd.Flags().GetBool("ops"); ops {
		if reliability || planningProject != "" || exportPath != "" || verifyInstalled || family != "" {
			fmt.Fprintln(os.Stderr, "commandem: --ops is mutually exclusive with --reliability, --planning, --family, --export and --verify-installed")
			return 2
		}
		return cmdMetricsOps(asJSON)
	}
	if cmd.Flags().Changed("report-privacy") && !reliability {
		fmt.Fprintln(os.Stderr, "commandem: --report-privacy requires --reliability")
		return 2
	}
	if reliability {
		if planningProject != "" || exportPath != "" || verifyInstalled {
			fmt.Fprintln(os.Stderr, "commandem: --reliability is mutually exclusive with --planning, --export and --verify-installed")
			return 2
		}
		mode, _ := cmd.Flags().GetString("report-privacy")
		return cmdReliability(family, mode, asJSON)
	}
	if planningProject != "" {
		if family != "" || exportPath != "" || verifyInstalled {
			fmt.Fprintln(os.Stderr, "commandem: --planning is mutually exclusive with --family, --export, and --verify-installed")
			return 2
		}
		return cmdPlanningOutcomes(planningProject, week, asJSON)
	}
	if verifyInstalled {
		if exportPath != "" || (family != "" && family != "app") {
			fmt.Fprintln(os.Stderr, "commandem: --verify-installed accepts only --family app and is mutually exclusive with --export")
			return 2
		}
		family = "app"
	}
	if family != "" {
		known := false
		for _, candidate := range interactionevents.Families {
			if family == candidate {
				known = true
				break
			}
		}
		if !known {
			fmt.Fprintln(os.Stderr, "commandem: unknown interaction family", family)
			return 2
		}
	}
	if exportPath != "" {
		if asJSON {
			fmt.Fprintln(os.Stderr, "commandem: --json and --export are mutually exclusive")
			return 2
		}
		if exportPath == "-" {
			fmt.Fprintln(os.Stderr, "commandem: --export requires a file path so mode 0600 can be enforced")
			return 2
		}
		maxEvents, _ := cmd.Flags().GetInt("max-events")
		bundle, err := interactionevents.BuildDiagnosticBundle(interactionJournalPaths(), time.Now(), family, maxEvents)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: metrics export:", err)
			return 2
		}
		b, err := json.MarshalIndent(bundle, "", "  ")
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: metrics export:", err)
			return 1
		}
		b = append(b, '\n')
		if err := store.WriteAtomic(exportPath, b, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: metrics export:", err)
			return 1
		}
		fmt.Printf("commandem: wrote %d redacted interaction event(s) to %s (%d omitted by export cap)\n", len(bundle.Events), exportPath, bundle.OmittedEvents)
		return 0
	}
	report := interactionevents.BuildReport(interactionJournalPaths(), time.Now(), family)
	var installedVerification installedAppVerification
	if verifyInstalled {
		installedVerification = verifyInstalledApp(report)
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		payload := map[string]any{"metrics": report}
		if verifyInstalled {
			payload["installed_app"] = installedVerification
		}
		if err := enc.Encode(payload); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: metrics:", err)
			return 1
		}
		if verifyInstalled && installedVerification.Status != "verified" {
			return 1
		}
		return 0
	}
	if verifyInstalled {
		printInstalledAppVerification(installedVerification)
		if installedVerification.Status != "verified" {
			return 1
		}
		return 0
	}
	fmt.Printf("Interactive evidence · %d unique events · %d invalid · %d duplicate · %d expired · %d volume-omitted rows\n", report.UniqueEvents, report.InvalidRows, report.DuplicateRows, report.ExpiredRows, report.TruncatedRows)
	fmt.Println("Privacy: " + report.Privacy)
	for _, coverage := range report.Coverage {
		detail := coverage.Status
		if coverage.Events > 0 {
			detail = fmt.Sprintf("%d events · %d lifecycles", coverage.Events, coverage.Lifecycles)
		}
		if len(coverage.Stages) > 0 {
			detail += " · " + strings.Join(coverage.Stages, ", ")
		}
		fmt.Printf("  %-14s %s\n", coverage.Family, detail)
	}
	if report.Approvals != nil {
		a := report.Approvals
		fmt.Printf("Approval decisions: %d · p50 %d ms · p95 %d ms · timeouts %.1f%% · same-class recurrence %.1f%% · capture loss %d\n",
			a.Decisions, a.DecisionLatencyP50MS, a.DecisionLatencyP95MS,
			a.TimeoutRate*100, a.ActionClassRecurrenceRate*100, a.DroppedEvents)
	}
	if family == "" || family == "approval" {
		writeFullAutonomyApprovalHistory(os.Stdout, report)
	}
	if report.Notifications != nil {
		n := report.Notifications
		fmt.Printf("Notification funnel: %d requests (%d duplicate, %.1f%%) · %d submitted · %d observed presentations · %d opened (p50/p95 %d/%d ms from submission) · %d acted (p50/p95 %d/%d ms from presentation) · %d/%d native submissions stale after 24h · %d cleared · %d suppressed · %d failed · %.1f%% submission-to-open\n",
			n.Requests, n.DuplicateRequests, n.DuplicateRequestRate*100,
			n.Submitted, n.Presented, n.Opened, n.SubmissionToOpenP50,
			n.SubmissionToOpenP95, n.Acted, n.PresentationActionP50,
			n.PresentationActionP95, n.StaleSubmissions, n.NativeSubmissions,
			n.Cleared, n.Suppressed, n.Failed, n.SubmissionToOpenRate*100)
	}
	if report.Suggestions != nil {
		s := report.Suggestions
		fmt.Printf("Suggestion funnel: %d eligible · %d generated / %d candidates · %d impressed · %d inserted · %d sent · %.1f%% impression-to-send · p50/p95 %d/%d ms\n",
			s.EligibleRequests, s.GeneratedRequests, s.GeneratedCandidates, s.Impressions,
			s.Insertions, s.Sent, s.ImpressionToSendRate*100,
			s.GenerationLatencyP50MS, s.GenerationLatencyP95MS)
	}
	if report.Voice != nil {
		v := report.Voice
		fmt.Printf("Voice funnel: %d captures · %d recognized · %d wake matches · %d previews · %d confirmed · %d executed · %d playback starts · %d completed · %d cancelled · %d failures · %.1f%% recognition · %.1f%% preview-to-execution\n",
			v.Captures, v.Recognized, v.WakeMatched, v.Previews, v.Confirmed, v.Executed,
			v.PlaybackStarted, v.PlaybackCompleted, v.PlaybackCancelled, v.Failures,
			v.RecognitionRate*100, v.PreviewToExecution*100)
	}
	if report.App != nil {
		for _, a := range report.App.Releases {
			fmt.Printf("App %s (%s, %.8s): launches %d/%d ready (%d/%d ms) · first usable %d (p50/p95 %d/%d ms) · project switches %d/%d ready (%d/%d ms) · pane loads %d/%d ready (%d/%d ms) · pressure %d/%d recovered · graceful exits %d · abnormal recoveries %d\n",
				a.Version, a.Build, a.Revision, a.Launches, a.LaunchReady,
				a.LaunchReadyP50MS, a.LaunchReadyP95MS, a.FirstUsable,
				a.FirstUsableP50MS, a.FirstUsableP95MS,
				a.ProjectSwitchStarts, a.ProjectSwitchReady,
				a.ProjectSwitchP50MS, a.ProjectSwitchP95MS,
				a.PaneLoadStarts, a.PaneReady, a.PaneLoadP50MS, a.PaneLoadP95MS,
				a.PressureEpisodes, a.PressureRecoveries,
				a.GracefulTerminations, a.AbnormalRecoveries)
		}
	}
	if report.Matrix != nil {
		m := report.Matrix
		fmt.Printf("Matrix bridge feedback: %d bridge-outcome ratings (%d useful, %d distracting, %d stale) · %d relationship ratings (%d related, %d unrelated, %d unsure) across %d transitions\n",
			m.BridgeOutcomeRatings, m.BridgeUseful, m.BridgeDistracting, m.BridgeStale,
			m.RelationshipRatings, m.RelationshipRelated, m.RelationshipUnrelated, m.RelationshipUnsure, m.Transitions)
	}
	return 0
}

// writeFullAutonomyApprovalHistory describes retained records, never a current
// permission or completed tool action. JSON carries the same additive metric
// together with the existing source, capture-loss and retention/read counters.
func writeFullAutonomyApprovalHistory(out io.Writer, report interactionevents.Report) {
	captureLoss := 0
	if report.Approvals == nil {
		fmt.Fprintln(out, "Full-autonomy auto-approvals: not observed in retained evidence.")
	} else {
		fmt.Fprintf(out, "Full-autonomy auto-approvals recorded: %d (retained evidence, up to %d days; not an executed-command count).\n",
			report.Approvals.FullAutonomyAutoApproved, report.Limits.RetentionDays)
		captureLoss = report.Approvals.DroppedEvents
	}
	fmt.Fprintf(out, "Approval history is not exhaustive: incognito excluded; asynchronous capture, retention and bounded reads apply (up to %d rows / %d bytes per source).\n",
		report.Limits.MaxRowsPerSource, report.Limits.MaxBytesPerSource)
	missing, unavailable := 0, 0
	for _, source := range report.Sources {
		if source.Missing {
			missing++
		}
		if source.Unavailable {
			unavailable++
		}
	}
	// Source counters cover the shared journals, not only approval-family rows.
	fmt.Fprintf(out, "Evidence source limits: %d missing sources, %d unavailable sources, %d invalid rows, %d expired rows, %d volume-omitted rows, %d omitted bytes, %d recorded capture losses.\n",
		missing, unavailable, report.InvalidRows, report.ExpiredRows,
		report.TruncatedRows, report.TruncatedBytes, captureLoss)
}

func cmdReliability(family, posture string, asJSON bool) int {
	mode, err := privacy.ParseMode(posture)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: reliability privacy:", err)
		return 2
	}
	report, err := interactionevents.BuildReliability(interactionJournalPaths(), time.Now(), family, mode)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: reliability:", err)
		return 2
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{"reliability": report}); err != nil {
			return 1
		}
		return 0
	}
	fmt.Printf("Interactive reliability · %s · %s · %d invalid · %d duplicate · %d expired\n", report.Status, report.PrivacyMode, report.Invalid, report.Duplicates, report.Expired)
	fmt.Printf("Retained window: %d days; at most %d rows and %d bytes per source\n", report.Retention.RetentionDays, report.Retention.MaxRowsPerSource, report.Retention.MaxBytesPerSource)
	for _, name := range []string{"interaction_go.jsonl", "interaction_events.jsonl", "interaction_ios_import.jsonl", interactionevents.NotificationJournalFile} {
		if status, ok := report.SourceStatus[name]; ok {
			fmt.Printf("  source %-32s %s\n", name, status)
		}
	}
	for _, m := range report.Metrics {
		latency := "unknown"
		if m.Latency.P50 != nil {
			latency = fmt.Sprintf("%d/%d ms", *m.Latency.P50, *m.Latency.P95)
		}
		fmt.Printf("  %s/%s [%s]: %s · %d/%d completed · %d incomplete · %d orphan · %d ambiguous · %d clock anomalies · latency p50/p95 %s (%d samples, %d unknown)\n", m.Family, m.Name, m.Release, m.Status, m.Completed, m.Starts, m.Incomplete, m.OrphanTerminals, m.Ambiguous, m.ClockAnomalies, latency, m.Latency.Samples, m.Latency.Unknown)
		if m.SuccessRate != nil {
			fmt.Printf("    successful recorded outcomes: %d/%d starts (%.1f%%)\n", m.Successes, m.Starts, *m.SuccessRate*100)
		}
		if len(m.Outcomes) > 0 {
			fmt.Printf("    recorded outcomes: %v\n", m.Outcomes)
		}
		if len(m.DecisionSources) > 0 {
			fmt.Printf("    recorded decision sources: %v (labels, not physical tap proof)\n", m.DecisionSources)
		}
	}
	for _, limit := range report.Limits {
		fmt.Println("  Limit: " + limit)
	}
	return 0
}

func cmdPlanningOutcomes(projectPattern, week string, asJSON bool) int {
	cfg, code := resolveConfig(projectPattern)
	if cfg == nil {
		return code
	}
	if strings.TrimSpace(week) == "" {
		week = isoWeekID(time.Now())
	}
	start, end, err := planningoutcomes.WeekBoundsIn(week, time.Local)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: metrics:", err)
		return 2
	}
	snapshots, err := planningoutcomes.LoadGitHistory(cfg.WorkingDir, start, end)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: metrics: roadmap history unavailable:", err)
		return 1
	}
	weekState, err := loadWeekState(week)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: metrics: Week state unavailable:", err)
		return 1
	}
	commitments := make([]planningoutcomes.Commitment, 0, len(weekState.Committed))
	for _, item := range weekState.Committed {
		if item.Project == cfg.Name {
			commitments = append(commitments, planningoutcomes.Commitment{Ref: item.Ref, RolledFrom: item.RolledFrom})
		}
	}
	report := planningoutcomes.Project(cfg.Name, week, start, end, snapshots, commitments)
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{"planning_outcomes": report}); err != nil {
			return 1
		}
		return 0
	}
	fmt.Printf("Plan & Week outcomes · %s · %s\n", report.Project, report.Week)
	fmt.Printf("  current commitments %d · started %d · done %d · carryover %d · reprioritized %d\n", report.Counts.CommittedCurrent, report.Counts.Started, report.Counts.Done, report.Counts.Carryover, report.Counts.Reprioritized)
	fmt.Printf("  evidence: %d committed roadmap snapshots; local only, no content upload\n", report.Snapshots)
	keys := []string{"committed", "started", "done", "carryover", "reprioritization", "blocked", "elapsed"}
	for _, key := range keys {
		item := report.Availability[key]
		fmt.Printf("  %-16s %s — %s\n", key, item.Status, item.Reason)
	}
	return 0
}

func flagBool(cmd *cobra.Command, name string) bool {
	value, _ := cmd.Flags().GetBool(name)
	return value
}
