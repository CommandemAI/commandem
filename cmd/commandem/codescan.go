package main

// `commandem codescan [<pattern>]` scans registered projects' source CONTENT
// for a frozen, path-filtered set of dangerous patterns (internal/codescan):
// eval/exec injection, unsafe deserialization, shell-injection, XSS sinks,
// disabled TLS verification, weak crypto, GitHub Actions script injection,
// and hardcoded credentials. This is distinct from both existing scan
// surfaces: `vulns` scans DECLARED DEPENDENCIES for known CVEs
// (internal/vulnscan), and `policy`/the RiskyToolDenylist floor govern TOOL
// EXECUTION (what commands an agent may RUN) -- neither looks at code
// CONTENT an agent (or a human) just wrote into a file.
//
// Fleet-wide and parallel, mirroring `search`'s fan-out (git-tracked files
// only, so .gitignore is honored; non-git projects are a disclosed skip, not
// a silent empty "clean"). Read-only: it never remediates or auto-acts. A
// critical/high finding elevates the project to attention via `commandem
// status` (rules.codeScanHighSeverity) -- modeled on `vulns`/vulnCritical;
// medium/low findings are reported but stay visible-but-quiet (burst-vs-
// storm discipline).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/codescan"
	"github.com/CommandemAI/commandem/internal/match"
	"github.com/CommandemAI/commandem/internal/registry"
)

// codescanSchemaVersion is the `commandem codescan --json` envelope version.
const codescanSchemaVersion = 1

type codescanFindingJSON struct {
	RuleID   string `json:"rule_id"`
	Language string `json:"language"`
	Category string `json:"category"`
	Severity string `json:"severity"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
	Snippet  string `json:"snippet,omitempty"`
}

type codescanProjectJSON struct {
	Project      string                `json:"project"`
	ScannedAt    string                `json:"scanned_at,omitempty"`
	FilesScanned int                   `json:"files_scanned,omitempty"`
	Truncated    bool                  `json:"truncated,omitempty"`
	Skipped      bool                  `json:"skipped,omitempty"`
	SkipReason   string                `json:"skip_reason,omitempty"`
	Counts       codescan.Counts       `json:"counts"`
	Findings     []codescanFindingJSON `json:"findings"`
	Error        string                `json:"error,omitempty"`
}

type codescanJSON struct {
	SchemaVersion int                   `json:"schema_version"`
	Projects      []codescanProjectJSON `json:"projects"`
}

func cmdCodescan(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	diffOnly, _ := cmd.Flags().GetBool("diff")

	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem codescan` takes at most one pattern argument.")
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	configs = workspaceScopeConfigs(configs)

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

	var reqs []codescan.ProjectScanRequest
	for _, c := range configs {
		if c.WorkingDir == "" {
			continue
		}
		reqs = append(reqs, codescan.ProjectScanRequest{Name: c.Name, Dir: c.WorkingDir, Diff: diffOnly})
	}
	if len(reqs) == 0 {
		if jsonOut {
			return printCodescanJSON(codescanJSON{SchemaVersion: codescanSchemaVersion, Projects: []codescanProjectJSON{}})
		}
		fmt.Println("commandem: no registered projects to scan.")
		return 0
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
	defer cancel()
	outcomes := codescan.ScanAll(ctx, reqs)
	persistCodescanOutcomes(outcomes)

	if jsonOut {
		return printCodescanJSON(buildCodescanJSON(outcomes))
	}
	printCodescanText(outcomes, diffOnly)
	return 0
}

// persistCodescanOutcomes merges each scan into codescan.json under the
// cross-process lock. A per-project scan error leaves that project's prior
// state untouched (a failed scan is not evidence of clean); a NoGit project
// is recorded as a disclosed skip so staleness is never implied.
func persistCodescanOutcomes(outcomes []codescan.ScanOutcome) {
	if err := codescan.MutateState(func(s *codescan.State) {
		now := time.Now().UTC()
		for _, o := range outcomes {
			if o.Err != nil {
				continue
			}
			if o.Report.NoGit {
				s.Projects[o.Name] = codescan.ProjectScan{
					ScannedAt: now, Skipped: true, SkipReason: "not a git repository",
				}
				continue
			}
			ps := codescan.BuildProjectScan(now, o.Report.FilesScanned, o.Report.Findings)
			ps.Truncated = ps.Truncated || o.Report.Truncated
			s.Projects[o.Name] = ps
		}
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: save codescan state: %v\n", err)
	}
}

func buildCodescanJSON(outcomes []codescan.ScanOutcome) codescanJSON {
	out := codescanJSON{SchemaVersion: codescanSchemaVersion, Projects: make([]codescanProjectJSON, 0, len(outcomes))}
	for _, o := range outcomes {
		pj := codescanProjectJSON{Project: o.Name, Findings: []codescanFindingJSON{}}
		if o.Err != nil {
			pj.Error = o.Err.Error()
			out.Projects = append(out.Projects, pj)
			continue
		}
		if o.Report.NoGit {
			pj.Skipped = true
			pj.SkipReason = "not a git repository"
			out.Projects = append(out.Projects, pj)
			continue
		}
		pj.ScannedAt = o.Report.ScannedAt.Format(time.RFC3339)
		pj.FilesScanned = o.Report.FilesScanned
		pj.Truncated = o.Report.Truncated
		pj.Counts = codescan.CountBy(o.Report.Findings)
		for _, f := range o.Report.Findings {
			pj.Findings = append(pj.Findings, codescanFindingJSON{
				RuleID: f.RuleID, Language: f.Language, Category: f.Category,
				Severity: string(f.Severity), Path: f.Path, Line: f.Line,
				Message: f.Message, Snippet: f.Snippet,
			})
		}
		out.Projects = append(out.Projects, pj)
	}
	sort.Slice(out.Projects, func(a, b int) bool { return out.Projects[a].Project < out.Projects[b].Project })
	return out
}

func printCodescanJSON(v codescanJSON) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: encode json: %v\n", err)
		return 1
	}
	return 0
}

func printCodescanText(outcomes []codescan.ScanOutcome, diffOnly bool) {
	sorted := append([]codescan.ScanOutcome(nil), outcomes...)
	sort.Slice(sorted, func(a, b int) bool { return sorted[a].Name < sorted[b].Name })

	mode := "tracked tree"
	if diffOnly {
		mode = "uncommitted diff"
	}
	totalCrit, totalHigh, scanned, skipped, errored := 0, 0, 0, 0, 0
	fmt.Printf("commandem: code-content security scan (%s) -- %d project(s)\n\n", mode, len(sorted))
	for _, o := range sorted {
		if o.Err != nil {
			errored++
			fmt.Printf("  %-24s [error] %s\n", o.Name, o.Err.Error())
			continue
		}
		if o.Report.NoGit {
			skipped++
			fmt.Printf("  %-24s [skip]  not a git repository\n", o.Name)
			continue
		}
		scanned++
		c := codescan.CountBy(o.Report.Findings)
		totalCrit += c.Critical
		totalHigh += c.High
		if c.Total == 0 {
			fmt.Printf("  %-24s [ok]    no findings (%d files scanned)\n", o.Name, o.Report.FilesScanned)
			continue
		}
		fmt.Printf("  %-24s %s\n", o.Name, codescanCountSummary(c))
		for _, f := range o.Report.Findings {
			label := strings.ToUpper(string(f.Severity))
			fmt.Printf("      [%-8s] %s:%d  %s\n", label, f.Path, f.Line, f.RuleID)
			if f.Snippet != "" {
				fmt.Printf("                 %s\n", f.Snippet)
			}
		}
		if o.Report.Truncated {
			fmt.Printf("      ... (truncated: more files/findings than this run scanned)\n")
		}
	}
	fmt.Printf("\n  %d scanned, %d skipped, %d error(s) | %d critical, %d high across the fleet\n",
		scanned, skipped, errored, totalCrit, totalHigh)
	if totalCrit+totalHigh > 0 {
		fmt.Println("  critical/high findings raise the project in `commandem status`.")
	}
}

func codescanCountSummary(c codescan.Counts) string {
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
	if len(parts) == 0 {
		return "no findings"
	}
	return strings.Join(parts, ", ")
}
