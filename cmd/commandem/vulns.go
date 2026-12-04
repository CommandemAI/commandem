package main

// `commandem vulns` scans each project's declared dependencies for known
// vulnerabilities by shelling OSV-Scanner (internal/vulnscan), records the
// result in vulnscan.json, and reports findings. Read-only: it never
// remediates. A critical/high finding elevates the project to attention via
// `commandem status` (rules.vulnCritical) -- modeled on `monitor`, not on
// `health` (health findings do not raise attention). Remediation stays a
// human decision: a finding with a known fix pre-fills an `enqueue`
// suggestion string, but the verb never stages the bump itself (that would be
// unattended execution triggered by a scan result).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/match"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/vulnscan"
)

// vulnsSchemaVersion is the `commandem vulns --json` envelope version.
const vulnsSchemaVersion = 1

type vulnFindingJSON struct {
	Package      string `json:"package"`
	Version      string `json:"version"`
	Ecosystem    string `json:"ecosystem,omitempty"`
	ID           string `json:"id"`
	Severity     string `json:"severity"`
	Summary      string `json:"summary,omitempty"`
	FixedVersion string `json:"fixed_version,omitempty"`
	Remediation  string `json:"remediation,omitempty"`
}

type vulnProjectJSON struct {
	Project    string            `json:"project"`
	ScannedAt  string            `json:"scanned_at,omitempty"`
	Skipped    bool              `json:"skipped,omitempty"`
	SkipReason string            `json:"skip_reason,omitempty"`
	Counts     vulnscan.Counts   `json:"counts"`
	Findings   []vulnFindingJSON `json:"findings"`
	Error      string            `json:"error,omitempty"`
}

type vulnsJSON struct {
	SchemaVersion    int               `json:"schema_version"`
	ScannerAvailable bool              `json:"scanner_available"`
	SkipReason       string            `json:"skip_reason,omitempty"`
	Projects         []vulnProjectJSON `json:"projects"`
}

func cmdVulns(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	watch, _ := cmd.Flags().GetBool("watch")
	intervalStr, _ := cmd.Flags().GetString("interval")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")

	interval, err := time.ParseDuration(intervalStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --interval %q: %v\n", intervalStr, err)
		return 2
	}

	// Mirrors links --install/--uninstall: vulnerability databases change
	// daily, not per-commit, so this schedules the existing on-demand scan
	// rather than adding new scan infra.
	if uninstall {
		if err := launchd.VulnsUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: vulns launchd uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("commandem: dependency-scan launchd agent removed.")
		return 0
	}
	if install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: resolve binary: %v\n", err)
			return 1
		}
		var extra []string
		if len(args) == 1 {
			extra = append(extra, args[0]) // schedule a single-project routine
		}
		if err := launchd.VulnsInstall(bin, int(interval.Seconds()), extra); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: vulns launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.VulnsPlistPath()
		fmt.Printf("commandem: dependency-scan routine installed (%s), every %s.\n", plist, interval)
		fmt.Println("commandem: undo with `commandem vulns --uninstall`.")
		return 0
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}

	// Optional pattern filter (at most one positional, per CLI convention).
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem vulns` takes at most one pattern argument.")
		return 2
	}
	if len(args) == 1 {
		pattern := strings.ToLower(args[0])
		var filtered []registry.ProjectConfig
		for _, c := range configs {
			lower := strings.ToLower(c.Name)
			if lower == pattern || strings.Contains(lower, pattern) {
				filtered = append(filtered, c)
			}
		}
		if len(filtered) == 0 {
			fmt.Fprintln(os.Stderr, match.NoProjectLine(args[0]))
			return 1
		}
		configs = filtered
	}

	// Build the scan list (registered projects with a real working dir).
	var scans []vulnscan.ProjectScan
	for _, c := range configs {
		if c.WorkingDir == "" {
			continue
		}
		scans = append(scans, vulnscan.ProjectScan{Name: c.Name, Dir: c.WorkingDir})
	}
	if len(scans) == 0 {
		if jsonOut {
			return printVulnsJSON(vulnsJSON{
				SchemaVersion:    vulnsSchemaVersion,
				ScannerAvailable: vulnscan.Available(),
				Projects:         []vulnProjectJSON{},
			})
		}
		fmt.Println("commandem: no registered projects to scan.")
		return 0
	}

	// osv-scanner is NOT a commandem dependency: a disclosed skip, never a
	// silent no-op or a false "clean". Nothing is written to state (a missing
	// scanner must not wipe prior findings).
	if !vulnscan.Available() {
		if jsonOut {
			return printVulnsJSON(vulnsJSON{
				SchemaVersion:    vulnsSchemaVersion,
				ScannerAvailable: false,
				SkipReason:       vulnscan.InstallHint,
				Projects:         []vulnProjectJSON{},
			})
		}
		fmt.Printf("commandem: %s\n", vulnscan.InstallHint)
		fmt.Println("commandem: scanning skipped (no scanner). Nothing scanned, no state changed.")
		return 0
	}

	if watch {
		return watchVulns(scans, interval, jsonOut)
	}

	outcomes := vulnscan.ScanAll(context.Background(), scans)
	persistVulnOutcomes(outcomes)

	if jsonOut {
		return printVulnsJSON(buildVulnsJSON(outcomes))
	}
	printVulnsText(outcomes)
	return 0
}

// persistVulnOutcomes merges each scan into vulnscan.json under the
// cross-process lock, preserving FirstSeen and resolving disappeared findings
// (vulnscan.MergeReport). A per-project scan error leaves that project's prior
// state untouched (we don't know it's clean).
func persistVulnOutcomes(outcomes []vulnscan.ScanOutcome) {
	if err := vulnscan.MutateState(func(s *vulnscan.VulnState) {
		now := time.Now().UTC()
		for _, o := range outcomes {
			if o.Err != nil {
				continue // keep prior state; a failed scan is not evidence of clean
			}
			s.Projects[o.Name] = vulnscan.MergeReport(s.Projects[o.Name], o.Report, now)
		}
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: save vuln state: %v\n", err)
	}
}

func buildVulnsJSON(outcomes []vulnscan.ScanOutcome) vulnsJSON {
	out := vulnsJSON{
		SchemaVersion:    vulnsSchemaVersion,
		ScannerAvailable: true,
		Projects:         make([]vulnProjectJSON, 0, len(outcomes)),
	}
	for _, o := range outcomes {
		pj := vulnProjectJSON{Project: o.Name, Findings: []vulnFindingJSON{}}
		if o.Err != nil {
			pj.Error = o.Err.Error()
			out.Projects = append(out.Projects, pj)
			continue
		}
		pj.ScannedAt = o.Report.ScannedAt.Format(time.RFC3339)
		pj.Skipped = o.Report.NoManifests
		if o.Report.NoManifests {
			pj.SkipReason = "no supported manifests found"
		}
		pj.Counts = vulnscan.CountBy(o.Report.Findings)
		for _, f := range o.Report.Findings {
			pj.Findings = append(pj.Findings, vulnFindingJSON{
				Package:      f.Package,
				Version:      f.Version,
				Ecosystem:    f.Ecosystem,
				ID:           f.ID,
				Severity:     string(f.Severity),
				Summary:      f.Summary,
				FixedVersion: f.FixedVersion,
				Remediation:  remediation(o.Name, f),
			})
		}
		out.Projects = append(out.Projects, pj)
	}
	sort.Slice(out.Projects, func(a, b int) bool { return out.Projects[a].Project < out.Projects[b].Project })
	return out
}

// remediation pre-fills the suggested `enqueue` command for a fixable
// finding. It is a STRING ONLY -- the verb never runs it; staging a bump is
// the owner's decision (see the package doc + the design's "no silent
// execution" line). Empty when there is no known fixed version.
func remediation(project string, f vulnscan.Finding) string {
	if f.FixedVersion == "" {
		return ""
	}
	return fmt.Sprintf("commandem enqueue %s \"bump %s to %s to resolve %s\"",
		project, f.Package, f.FixedVersion, f.ID)
}

func printVulnsJSON(v vulnsJSON) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: encode json: %v\n", err)
		return 1
	}
	return 0
}

func printVulnsText(outcomes []vulnscan.ScanOutcome) {
	sorted := append([]vulnscan.ScanOutcome(nil), outcomes...)
	sort.Slice(sorted, func(a, b int) bool { return sorted[a].Name < sorted[b].Name })

	totalCrit, totalHigh, scanned, skipped, errored := 0, 0, 0, 0, 0
	fmt.Printf("commandem: dependency vulnerability scan -- %d project(s)\n\n", len(sorted))
	for _, o := range sorted {
		if o.Err != nil {
			errored++
			fmt.Printf("  %-24s [error] %s\n", o.Name, o.Err.Error())
			continue
		}
		if o.Report.NoManifests {
			skipped++
			fmt.Printf("  %-24s [skip]  no supported manifests\n", o.Name)
			continue
		}
		scanned++
		c := vulnscan.CountBy(o.Report.Findings)
		totalCrit += c.Critical
		totalHigh += c.High
		if c.Total == 0 {
			fmt.Printf("  %-24s [ok]    no known vulnerabilities\n", o.Name)
			continue
		}
		fmt.Printf("  %-24s %s\n", o.Name, vulnCountSummary(c))
		for _, f := range o.Report.Findings {
			label := strings.ToUpper(string(f.Severity))
			fix := ""
			if f.FixedVersion != "" {
				fix = "  -> fix " + f.FixedVersion
			}
			fmt.Printf("      [%-8s] %s@%s  %s%s\n", label, f.Package, f.Version, f.ID, fix)
			if f.Summary != "" {
				fmt.Printf("                 %s\n", f.Summary)
			}
			if rem := remediation(o.Name, f); rem != "" {
				fmt.Printf("                 stage: %s\n", rem)
			}
		}
	}
	fmt.Printf("\n  %d scanned, %d skipped, %d error(s) | %d critical, %d high across the fleet\n",
		scanned, skipped, errored, totalCrit, totalHigh)
	if totalCrit+totalHigh > 0 {
		fmt.Println("  critical/high findings raise the project in `commandem status`.")
	}
}

func vulnCountSummary(c vulnscan.Counts) string {
	var parts []string
	if c.Critical > 0 {
		parts = append(parts, fmt.Sprintf("%d critical", c.Critical))
	}
	if c.High > 0 {
		parts = append(parts, fmt.Sprintf("%d high", c.High))
	}
	if c.Medium > 0 {
		parts = append(parts, fmt.Sprintf("%d medium", c.Medium))
	}
	if c.Low > 0 {
		parts = append(parts, fmt.Sprintf("%d low", c.Low))
	}
	if c.Unknown > 0 {
		parts = append(parts, fmt.Sprintf("%d unknown", c.Unknown))
	}
	if len(parts) == 0 {
		return "no known vulnerabilities"
	}
	return strings.Join(parts, ", ")
}

func watchVulns(scans []vulnscan.ProjectScan, interval time.Duration, jsonOut bool) int {
	// Vulnerability databases change on the order of hours, not seconds; a
	// floor keeps a fat-fingered --interval from hammering the scanner.
	if interval < time.Minute {
		fmt.Fprintln(os.Stderr,
			"commandem: --interval below 1m is too aggressive for dependency scans; clamping to 1m.")
		interval = time.Minute
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	tick := 0
	for {
		outcomes := vulnscan.ScanAll(ctx, scans)
		if ctx.Err() != nil {
			return 0
		}
		persistVulnOutcomes(outcomes)

		if jsonOut {
			_ = printVulnsJSON(buildVulnsJSON(outcomes))
		} else {
			if tick > 0 {
				fmt.Print("\033[2J\033[H")
			}
			printVulnsText(outcomes)
			fmt.Printf("\n  next scan in %s\n", interval)
		}
		tick++
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(interval):
		}
	}
}
