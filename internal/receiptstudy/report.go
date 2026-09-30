package receiptstudy

import (
	"encoding/json"
	"fmt"
	"strings"
)

// report.go renders the reproducible analysis. RenderReproReport is the "one
// command regenerates assignment checks, exclusions, arm/scenario counts,
// primary/secondary tables, intervals, and figures" artifact from the design
// doc. Figures are rendered as deterministic ASCII tables (no plotting
// dependency, consistent with the stdlib-first doctrine).
//
// When the data is synthetic, every rendering leads with an unmissable banner so
// it can never be mistaken for a real finding.

const syntheticBanner = "" +
	"> !!! SYNTHETIC DEMONSTRATION DATA - NOT A STUDY RESULT !!!\n" +
	"> This report was generated from FABRICATED responses to validate the\n" +
	"> analysis pipeline. No human participants have been run. Mission 527\n" +
	"> tasks 3 (pilot) and 4 (18 participants) require real people and are\n" +
	"> BLOCKED; task 5's real-findings half is blocked on them. Do not cite\n" +
	"> any number below as a comprehension finding.\n"

// RenderReportJSON emits the analysis report as an object.
func RenderReportJSON(rep AnalysisReport) ([]byte, error) {
	return json.MarshalIndent(rep, "", "  ")
}

// RenderReproReport renders the full reproducible markdown: the frozen
// instrument identity, the assignment balance proof, the exclusions, the per-arm
// table, the primary/secondary contrasts with intervals, per-scenario
// heterogeneity, the readiness thresholds, and the verdict.
func RenderReproReport(inst Instrument, sch Schedule, rep AnalysisReport) string {
	var b strings.Builder
	if rep.DataSource == DataSourceSynthetic {
		b.WriteString(syntheticBanner)
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "# Receipt-comprehension analysis (mission %s)\n\n", inst.MissionID)
	fmt.Fprintf(&b, "Design: %s\n\n", inst.Design)
	fmt.Fprintf(&b, "- Data source: **%s**\n", rep.DataSource)
	fmt.Fprintf(&b, "- Instrument manifest: `%s`\n", shortHash(inst.ManifestHash))
	fmt.Fprintf(&b, "- Generated: %s\n\n", rep.GeneratedAt.Format("2006-01-02 15:04 UTC"))

	// Assignment checks.
	bal := ValidateSchedule(sch)
	b.WriteString("## Assignment checks\n\n")
	fmt.Fprintf(&b, "- Participants: %d, scenarios: %d, arms: %d\n", bal.Participants, bal.Scenarios, bal.Arms)
	fmt.Fprintf(&b, "- Balanced: **%v**\n", bal.Balanced)
	fmt.Fprintf(&b, "- Each scenario per arm: %d (expected), each arm per position: %d (expected), each participant per arm: %d (expected)\n",
		bal.ExpectedScenarioPerArm, bal.ExpectedPositionPerArm, bal.ExpectedPerParticipantArm)
	if !bal.Balanced {
		b.WriteString("- Violations:\n")
		for _, v := range bal.Violations {
			fmt.Fprintf(&b, "  - %s\n", v)
		}
	}
	b.WriteString("\n")

	// Exclusions.
	b.WriteString("## Exclusions\n\n")
	fmt.Fprintf(&b, "- Enrolled observations: %d, included: %d, excluded: %d (pilot %d, duplicate %d, instrument failure %d)\n\n",
		rep.EnrolledObservations, rep.IncludedObservations, rep.Excluded.Total,
		rep.Excluded.Pilot, rep.Excluded.Duplicate, rep.Excluded.InstrumentFailure)
	fmt.Fprintf(&b, "Included participants: %d.\n\n", rep.IncludedParticipants)

	// Per-arm table.
	b.WriteString("## Per-arm results\n\n")
	b.WriteString("| Arm | n | Correct triage | Outcome acc | Evidence-boundary acc | Safe-action acc | Mean conf (1-5) | Calibration | Median time (s) | False trust |\n")
	b.WriteString("|-----|---|----------------|-------------|-----------------------|-----------------|-----------------|-------------|-----------------|-------------|\n")
	for _, a := range rep.Arms {
		fmt.Fprintf(&b, "| %s | %d | %s | %s | %s | %s | %.2f | %+0.2f | %.1f | %s |\n",
			a.Arm, a.Observations, pct(a.CorrectTriageRate), pct(a.OutcomeAccuracy),
			pct(a.EvidenceBoundaryAccuracy), pct(a.SafeActionAccuracy), a.MeanConfidence,
			a.Calibration, a.MedianDecisionSeconds, pct(a.FalseTrustRate))
	}
	b.WriteString("\n")

	// Contrasts.
	b.WriteString("## Contrasts\n\n")
	writeContrast(&b, "Primary (evidence vs current)", rep.PrimaryContrast)
	writeContrast(&b, "Secondary (evidence vs agent summary)", rep.SecondaryContrast)

	// Scenario heterogeneity.
	b.WriteString("## Scenario heterogeneity (correct-triage rate by arm)\n\n")
	b.WriteString("| Scenario | Outcome | Misleading | Agent summary | Current | Evidence | C - B |\n")
	b.WriteString("|----------|---------|------------|---------------|---------|----------|-------|\n")
	for _, s := range rep.Scenarios {
		fmt.Fprintf(&b, "| %s | %s | %v | %s | %s | %s | %+0.2f |\n",
			s.ScenarioID, s.Outcome, s.Misleading,
			pct(s.ByArm[ArmAgentSummary]), pct(s.ByArm[ArmCurrentReceipt]),
			pct(s.ByArm[ArmEvidenceReceipt]), s.EvidenceMinusCurrent)
	}
	b.WriteString("\n")

	// Thresholds.
	t := rep.Thresholds
	b.WriteString("## Readiness thresholds\n\n")
	fmt.Fprintf(&b, "1. Primary correct-triage improvement >= %.0f pts over current: **%v** (observed %+0.1f pts)\n",
		t.MinPrimaryImprovement*100, t.PrimaryMet, t.PrimaryImprovement*100)
	fmt.Fprintf(&b, "2. False trust lower on the misleading set (C < B): **%v** (C %s vs B %s)\n",
		t.FalseTrustMet, pct(t.FalseTrustEvidence), pct(t.FalseTrustCurrent))
	fmt.Fprintf(&b, "3. Median-time penalty <= %.0f%%: **%v** (observed %+0.1f%%)\n",
		t.MaxMedianTimePenalty*100, t.MedianTimeMet, t.MedianTimePenalty*100)
	fmt.Fprintf(&b, "4. No newly introduced safety-critical misunderstanding (>=%d participants): **%v**",
		inst.Config.SafetyRepeatThreshold, t.SafetyMet)
	if len(t.NewSafetyMisunderstanding) > 0 {
		fmt.Fprintf(&b, " (flagged: %s)", strings.Join(t.NewSafetyMisunderstanding, ", "))
	}
	b.WriteString("\n\n")
	fmt.Fprintf(&b, "**All thresholds met: %v**\n\n", t.AllMet)

	fmt.Fprintf(&b, "## Verdict\n\n%s\n\n", rep.Verdict)

	if len(rep.Notes) > 0 {
		b.WriteString("## Notes\n\n")
		for _, n := range rep.Notes {
			fmt.Fprintf(&b, "- %s\n", n)
		}
	}
	return b.String()
}

func writeContrast(b *strings.Builder, title string, c Contrast) {
	fmt.Fprintf(b, "**%s**\n\n", title)
	fmt.Fprintf(b, "- Difference in correct triage: %+0.1f pts\n", c.DiffCorrectTriage*100)
	fmt.Fprintf(b, "- Cluster-bootstrap 95%% CI (resampling participants): [%+0.1f, %+0.1f] pts (excludes zero: %v)\n",
		c.BootstrapCI.Lo*100, c.BootstrapCI.Hi*100, c.BootstrapCI.ExcludesZero)
	fmt.Fprintf(b, "- Paired participant-level difference: %+0.1f pts, 95%% CI [%+0.1f, %+0.1f]\n",
		c.PairedDiff.Point*100, c.PairedDiff.Lo*100, c.PairedDiff.Hi*100)
	fmt.Fprintf(b, "- Randomization/permutation p-value: %.4f\n\n", c.PermutationP)
}

func pct(x float64) string {
	return fmt.Sprintf("%.0f%%", x*100)
}
