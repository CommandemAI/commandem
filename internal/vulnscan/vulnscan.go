// Package vulnscan runs known-vulnerability scanning of a project's
// declared dependencies by shelling Google's OSV-Scanner (Apache-2.0, a
// single static binary that reads npm/pnpm/yarn, pip/poetry, go.mod,
// Cargo.lock and more against the public OSV.dev database).
//
// This is "route, never rebuild" executed (see CLAUDE.md's pruning
// mandate): known-vulnerability scanning against lockfiles is a commodity
// problem with mature open tools, so commandem dispatches to one rather
// than building a proprietary scanner + database. The package owns the
// dispatch, the JSON parse, and the severity classification; it owns no
// vulnerability data of its own.
//
// Honest scope: it finds KNOWN vulnerabilities in DECLARED dependencies. It
// does not find vulnerabilities in a project's own source (that is SAST, a
// different tool class, out of scope). osv-scanner is NOT a commandem
// dependency: Available() reports whether the binary is resolvable so a
// project without it gets a DISCLOSED skip, never a silent "clean".
package vulnscan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

// Severity is the classified risk level of a finding. It is derived from
// osv-scanner's per-group CVSS max_severity score (a numeric string), NOT
// asserted, so a finding with no score is honestly "unknown" rather than
// silently downgraded. Only Critical/High raise attention (rules.Bucket);
// Medium/Low/Unknown stay visible-but-quiet.
type Severity string

const (
	SeverityCritical Severity = "critical" // CVSS >= 9.0
	SeverityHigh     Severity = "high"     // CVSS 7.0 - 8.9
	SeverityMedium   Severity = "medium"   // CVSS 4.0 - 6.9
	SeverityLow      Severity = "low"      // CVSS 0.1 - 3.9
	SeverityUnknown  Severity = "unknown"  // no score reported
)

// severityRank orders severities for sorting + rollups (higher = worse).
func severityRank(s Severity) int {
	switch s {
	case SeverityCritical:
		return 4
	case SeverityHigh:
		return 3
	case SeverityMedium:
		return 2
	case SeverityLow:
		return 1
	default:
		return 0
	}
}

// Finding is one deduplicated vulnerability affecting one declared package.
// One Finding per osv-scanner GROUP (a group folds a vulnerability's
// aliases -- CVE/GHSA/PYSEC -- into one logical finding), so the same CVE
// isn't reported three times under three IDs.
type Finding struct {
	Package      string   `json:"package"`
	Version      string   `json:"version"`
	Ecosystem    string   `json:"ecosystem,omitempty"`
	ID           string   `json:"id"` // a CVE alias when available, else the OSV id
	Severity     Severity `json:"severity"`
	Summary      string   `json:"summary,omitempty"`
	FixedVersion string   `json:"fixed_version,omitempty"`
}

// key uniquely identifies a finding across scans, so FirstSeen can carry
// forward and a resolved finding can be detected. The package version is
// included: a finding against 2.19.0 is distinct from the same CVE reported
// after a partial bump to 2.20.0.
func (f Finding) key() string { return f.ID + "@" + f.Package + "@" + f.Version }

// Report is one project's scan outcome. NoManifests distinguishes "scanned,
// nothing to scan" (osv-scanner exit 128) from "scanned, no findings" (exit
// 0, Findings empty) -- so the state merge can clear stale findings on the
// former without a false "clean" on the latter.
type Report struct {
	Findings    []Finding `json:"findings"`
	ScannedAt   time.Time `json:"scanned_at"`
	NoManifests bool      `json:"no_manifests,omitempty"`
}

// Counts rolls a slice of findings up by severity.
type Counts struct {
	Critical int `json:"critical,omitempty"`
	High     int `json:"high,omitempty"`
	Medium   int `json:"medium,omitempty"`
	Low      int `json:"low,omitempty"`
	Unknown  int `json:"unknown,omitempty"`
	Total    int `json:"total,omitempty"`
}

// CountBy tallies findings by severity.
func CountBy(findings []Finding) Counts {
	var c Counts
	for _, f := range findings {
		switch f.Severity {
		case SeverityCritical:
			c.Critical++
		case SeverityHigh:
			c.High++
		case SeverityMedium:
			c.Medium++
		case SeverityLow:
			c.Low++
		default:
			c.Unknown++
		}
		c.Total++
	}
	return c
}

// ErrNotInstalled is returned by Scan when osv-scanner cannot be resolved.
// Callers should check Available() first and present a disclosed skip.
var ErrNotInstalled = errors.New("osv-scanner not installed")

// COMMANDEM_OSV_BIN pins the scanner binary ahead of the search below. Two
// uses: forcing a non-standard install, and hermetic tests that must never
// reach the real binary (a fake shell script emits canned JSON). Mirrors
// claudebin's COMMANDEM_CLAUDE_BIN seam. A set-but-nonexistent value falls
// THROUGH to the normal search rather than hard-failing.
const binEnv = "COMMANDEM_OSV_BIN"

// candidates is the ordered search list: the Go-tool install dir (where
// `go install github.com/google/osv-scanner/...` lands, and where this
// project's dev install lives), then homebrew, then the standard locations.
// A package var so tests can substitute it.
var candidates = func() []string {
	var c []string
	if home, err := os.UserHomeDir(); err == nil {
		c = append(c,
			filepath.Join(home, "go", "bin", "osv-scanner"),
			filepath.Join(home, ".local", "bin", "osv-scanner"))
	}
	return append(c, "/opt/homebrew/bin/osv-scanner", "/usr/local/bin/osv-scanner")
}

// Path returns the absolute path to osv-scanner, or "" if none is found.
// COMMANDEM_OSV_BIN wins; then the candidate list; then the inherited PATH.
// Returning an absolute path makes the subsequent exec PATH-independent (the
// menubar app inherits a minimal GUI PATH, the same reason claudebin exists).
func Path() string {
	if p := strings.TrimSpace(os.Getenv(binEnv)); p != "" && isExecutable(p) {
		return p
	}
	for _, c := range candidates() {
		if isExecutable(c) {
			return c
		}
	}
	if p, err := exec.LookPath("osv-scanner"); err == nil {
		return p
	}
	return ""
}

// Available reports whether osv-scanner can be resolved. Used to present a
// disclosed skip ("osv-scanner not installed") instead of a silent no-op.
func Available() bool { return Path() != "" }

// InstallHint is the shared, actionable message shown when the scanner is
// absent, so every surface points at the same fix.
const InstallHint = "osv-scanner not installed -- `brew install osv-scanner` " +
	"or `go install github.com/google/osv-scanner/cmd/osv-scanner@latest` " +
	"(see https://google.github.io/osv-scanner)"

// Scan shells `osv-scanner --format json <workingDir>` and parses the
// result. Exit-code contract (verified against osv-scanner 2.6.0):
//
//	0   -> scanned, no vulnerabilities (valid JSON, empty results)
//	1   -> scanned, vulnerabilities FOUND (valid JSON on stdout; NOT an error)
//	128 -> no supported manifests here (empty stdout; a legitimate skip)
//	else-> a real scanner error
//
// The ctx bounds the scan (a slow repo); a cancelled ctx surfaces as an
// error, never a fabricated clean report.
func Scan(ctx context.Context, workingDir string) (Report, error) {
	bin := Path()
	if bin == "" {
		return Report{}, ErrNotInstalled
	}
	// --format json emits the structured report; the positional dir scans it
	// recursively for supported manifests.
	cmd := exec.CommandContext(ctx, bin, "--format", "json", workingDir)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	now := time.Now().UTC()
	err := cmd.Run()

	exitCode := 0
	if err != nil {
		if ctx.Err() != nil {
			return Report{}, fmt.Errorf("osv-scanner: %w", ctx.Err())
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exitCode = ee.ExitCode()
		} else {
			return Report{}, fmt.Errorf("run osv-scanner: %w", err)
		}
	}

	switch exitCode {
	case 0, 1:
		// scanned; parse below (1 = vulns found, still valid JSON)
	case 128:
		return Report{ScannedAt: now, NoManifests: true}, nil
	default:
		return Report{}, fmt.Errorf("osv-scanner exit %d: %s", exitCode, firstLine(stderr.String()))
	}

	if len(bytes.TrimSpace(stdout.Bytes())) == 0 {
		return Report{}, fmt.Errorf("osv-scanner exit %d returned no JSON report; prior findings are retained", exitCode)
	}
	findings, perr := parseOutput(stdout.Bytes())
	if perr != nil {
		return Report{}, fmt.Errorf("parse osv-scanner output: %w", perr)
	}
	sortFindings(findings)
	return Report{Findings: findings, ScannedAt: now}, nil
}

// ProjectScan pairs a project name with the working dir to scan.
type ProjectScan struct {
	Name string
	Dir  string
}

// ScanOutcome is one project's scan result (or the error that prevented it).
type ScanOutcome struct {
	Name   string
	Report Report
	Err    error
}

// scanFanout caps concurrent osv-scanner processes. Lower than the HTTP
// monitor's fan-out: each scan is a subprocess that may query the OSV
// database, so 4 in flight is plenty and avoids a process storm.
const scanFanout = 4

// ScanAll scans each project concurrently (bounded) and returns one outcome
// per project, in the input order. A per-project scan error is captured in
// its outcome (never aborts the batch) so one broken repo can't blank the
// fleet -- the same offline-tolerant discipline as the snapshot fan-out.
func ScanAll(ctx context.Context, scans []ProjectScan) []ScanOutcome {
	outcomes := make([]ScanOutcome, len(scans))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(scanFanout)
	for i, s := range scans {
		i, s := i, s
		g.Go(func() error {
			r, err := Scan(gctx, s.Dir)
			outcomes[i] = ScanOutcome{Name: s.Name, Report: r, Err: err}
			return nil
		})
	}
	_ = g.Wait()
	return outcomes
}

// --- osv-scanner JSON wire types (the subset we consume; unknown keys drop) ---

type osvOutput struct {
	Results []osvResult `json:"results"`
}

type osvResult struct {
	Packages []osvPackage `json:"packages"`
}

type osvPackage struct {
	Package         osvPkgInfo `json:"package"`
	Groups          []osvGroup `json:"groups"`
	Vulnerabilities []osvVuln  `json:"vulnerabilities"`
}

type osvPkgInfo struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Ecosystem string `json:"ecosystem"`
}

// osvGroup folds a vulnerability's aliases into one logical finding and
// carries the computed CVSS max_severity (a numeric string, e.g. "7.5", or
// "" when no score is known).
type osvGroup struct {
	IDs         []string `json:"ids"`
	Aliases     []string `json:"aliases"`
	MaxSeverity string   `json:"max_severity"`
}

type osvVuln struct {
	ID       string        `json:"id"`
	Summary  string        `json:"summary"`
	Details  string        `json:"details"`
	Aliases  []string      `json:"aliases"`
	Affected []osvAffected `json:"affected"`
}

type osvAffected struct {
	Package osvAffPkg  `json:"package"`
	Ranges  []osvRange `json:"ranges"`
}

type osvAffPkg struct {
	Name      string `json:"name"`
	Ecosystem string `json:"ecosystem"`
}

type osvRange struct {
	Type   string     `json:"type"`
	Events []osvEvent `json:"events"`
}

type osvEvent struct {
	Introduced string `json:"introduced"`
	Fixed      string `json:"fixed"`
}

// parseOutput converts osv-scanner's JSON into deduplicated Findings: one
// per group (the deduplicated unit), enriched with summary + fixed version
// looked up from the package's full vulnerability list.
func parseOutput(data []byte) ([]Finding, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	var out osvOutput
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	var findings []Finding
	for _, res := range out.Results {
		for _, pkg := range res.Packages {
			// Index vulnerabilities by every id + alias so a group's ids
			// resolve to the detail record regardless of which id form matches.
			vulnByID := make(map[string]osvVuln)
			for _, v := range pkg.Vulnerabilities {
				if _, ok := vulnByID[v.ID]; !ok {
					vulnByID[v.ID] = v
				}
				for _, a := range v.Aliases {
					if _, ok := vulnByID[a]; !ok {
						vulnByID[a] = v
					}
				}
			}

			if len(pkg.Groups) > 0 {
				for _, g := range pkg.Groups {
					f := Finding{
						Package:   pkg.Package.Name,
						Version:   pkg.Package.Version,
						Ecosystem: pkg.Package.Ecosystem,
						ID:        representativeID(g),
						Severity:  severityLabel(g.MaxSeverity),
					}
					if v, ok := matchVuln(vulnByID, g.IDs, g.Aliases); ok {
						f.Summary = summaryOf(v)
						f.FixedVersion = fixedVersionFor(v, pkg.Package.Name)
					}
					findings = append(findings, f)
				}
				continue
			}

			// Fallback: a package with vulnerabilities but no groups (rare) --
			// emit one finding per vulnerability so nothing is dropped. No group
			// means no computed severity, so these are honestly "unknown".
			for _, v := range pkg.Vulnerabilities {
				findings = append(findings, Finding{
					Package:      pkg.Package.Name,
					Version:      pkg.Package.Version,
					Ecosystem:    pkg.Package.Ecosystem,
					ID:           v.ID,
					Severity:     SeverityUnknown,
					Summary:      summaryOf(v),
					FixedVersion: fixedVersionFor(v, pkg.Package.Name),
				})
			}
		}
	}
	return findings, nil
}

// representativeID prefers a CVE alias (the id a human recognizes), then the
// first OSV id in the group.
func representativeID(g osvGroup) string {
	for _, a := range g.Aliases {
		if strings.HasPrefix(a, "CVE-") {
			return a
		}
	}
	if len(g.IDs) > 0 {
		return g.IDs[0]
	}
	if len(g.Aliases) > 0 {
		return g.Aliases[0]
	}
	return "UNKNOWN"
}

// severityLabel maps osv-scanner's CVSS max_severity numeric string to a
// bucket. An empty/unparseable score is "unknown" (never a silent downgrade
// -- it must not raise attention on a guess).
func severityLabel(maxSeverity string) Severity {
	s := strings.TrimSpace(maxSeverity)
	if s == "" {
		return SeverityUnknown
	}
	score, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return SeverityUnknown
	}
	switch {
	case score >= 9.0:
		return SeverityCritical
	case score >= 7.0:
		return SeverityHigh
	case score >= 4.0:
		return SeverityMedium
	case score > 0:
		return SeverityLow
	default:
		return SeverityUnknown
	}
}

// matchVuln finds the detail record for a group by any of its ids/aliases.
func matchVuln(byID map[string]osvVuln, ids, aliases []string) (osvVuln, bool) {
	for _, id := range ids {
		if v, ok := byID[id]; ok {
			return v, true
		}
	}
	for _, a := range aliases {
		if v, ok := byID[a]; ok {
			return v, true
		}
	}
	return osvVuln{}, false
}

// summaryOf prefers the vuln's summary; falls back to the first line of its
// details (many PYSEC entries have an empty summary). Bounded so a long
// details blob never bloats state or output.
func summaryOf(v osvVuln) string {
	if s := strings.TrimSpace(v.Summary); s != "" {
		return truncate(s, 160)
	}
	if d := strings.TrimSpace(v.Details); d != "" {
		line := d
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line = line[:i]
		}
		return truncate(strings.TrimSpace(line), 160)
	}
	return ""
}

// fixedVersionFor returns the published fixed version for a package from a
// vuln's affected ranges, or "" if none. It reads real-version ranges
// (ECOSYSTEM for pip/go, SEMVER for npm -- both verified against
// osv-scanner 2.6.0) and SKIPS the GIT range, whose "fixed" is a commit hash,
// not a version a human bumps to. ECOSYSTEM is preferred over SEMVER; within a
// range the last "fixed" event is the resolving version.
func fixedVersionFor(v osvVuln, pkgName string) string {
	semver := ""
	for _, aff := range v.Affected {
		if aff.Package.Name != "" && aff.Package.Name != pkgName {
			continue
		}
		for _, rng := range aff.Ranges {
			fixed := ""
			for _, ev := range rng.Events {
				if ev.Fixed != "" {
					fixed = ev.Fixed
				}
			}
			if fixed == "" {
				continue
			}
			switch rng.Type {
			case "ECOSYSTEM":
				return fixed // a real version; the strongest signal
			case "SEMVER":
				if semver == "" {
					semver = fixed
				}
			}
		}
	}
	return semver
}

// sortFindings orders by severity (worst first), then package, then id, so
// output and state are deterministic.
func sortFindings(fs []Finding) {
	sort.Slice(fs, func(a, b int) bool {
		ra, rb := severityRank(fs[a].Severity), severityRank(fs[b].Severity)
		if ra != rb {
			return ra > rb
		}
		if fs[a].Package != fs[b].Package {
			return fs[a].Package < fs[b].Package
		}
		return fs[a].ID < fs[b].ID
	})
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-3] + "..."
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return truncate(s, 200)
}

func isExecutable(path string) bool {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return false
	}
	return fi.Mode()&0o111 != 0
}
