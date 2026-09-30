package vulnscan

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// sampleOutput mirrors osv-scanner 2.6.0's --format json shape (captured from
// a real run): grouped findings with a CVSS max_severity string, GIT +
// ECOSYSTEM ranges (pip), a SEMVER range (npm), an empty summary that must
// fall back to details, and a package with a vulnerability but no group.
const sampleOutput = `{
  "results": [
    {
      "source": {"path": "/x/requirements.txt", "type": "lockfile"},
      "packages": [
        {
          "package": {"name": "requests", "version": "2.19.0", "ecosystem": "PyPI"},
          "groups": [
            {"ids": ["PYSEC-2018-28","GHSA-x84v-xcm2-53pg"], "aliases": ["CVE-2018-18074","GHSA-x84v-xcm2-53pg","PYSEC-2018-28"], "max_severity": "7.5"},
            {"ids": ["GHSA-crit-0000"], "aliases": ["CVE-2099-0001"], "max_severity": "9.8"}
          ],
          "vulnerabilities": [
            {"id":"PYSEC-2018-28","summary":"","details":"Requests before 2.20.0 leaks the Authorization header on cross-host redirect.\nSecond line ignored.","aliases":["CVE-2018-18074","GHSA-x84v-xcm2-53pg"],
             "affected":[{"package":{"name":"requests","ecosystem":"PyPI"},
               "ranges":[{"type":"GIT","events":[{"introduced":"0"},{"fixed":"deadbeefcafe"}]},
                         {"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"2.20.0"}]}]}]},
            {"id":"GHSA-crit-0000","summary":"Critical remote code execution.","aliases":["CVE-2099-0001"],
             "affected":[{"package":{"name":"requests","ecosystem":"PyPI"},
               "ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"2.32.4"}]}]}]}
          ]
        },
        {
          "package": {"name":"lodash","version":"4.17.4","ecosystem":"npm"},
          "groups": [{"ids":["GHSA-med-0000"],"aliases":["CVE-2020-0002"],"max_severity":"5.3"}],
          "vulnerabilities":[{"id":"GHSA-med-0000","summary":"Prototype pollution.","aliases":["CVE-2020-0002"],
            "affected":[{"package":{"name":"lodash","ecosystem":"npm"},
              "ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"4.17.21"}]}]}]}]
        },
        {
          "package": {"name":"nogroup","version":"1.0.0","ecosystem":"PyPI"},
          "vulnerabilities":[{"id":"OSV-NOGROUP","summary":"No group severity computed.","affected":[]}]
        }
      ]
    }
  ]
}`

func TestParseOutput(t *testing.T) {
	findings, err := parseOutput([]byte(sampleOutput))
	if err != nil {
		t.Fatalf("parseOutput: %v", err)
	}
	if len(findings) != 4 {
		t.Fatalf("got %d findings, want 4: %+v", len(findings), findings)
	}
	// parseOutput returns iteration order; index by id for order-independent
	// assertions (Scan applies the worst-first sort, verified separately).
	byID := map[string]Finding{}
	for _, f := range findings {
		byID[f.ID] = f
	}

	crit, ok := byID["CVE-2099-0001"]
	if !ok || crit.Severity != SeverityCritical {
		t.Errorf("critical finding = %+v (ok=%v), want severity critical", crit, ok)
	}
	if crit.FixedVersion != "2.32.4" {
		t.Errorf("critical fixed version = %q, want 2.32.4", crit.FixedVersion)
	}

	high, ok := byID["CVE-2018-18074"]
	if !ok || high.Severity != SeverityHigh {
		t.Errorf("high finding = %+v (ok=%v), want severity high", high, ok)
	}
	if high.FixedVersion != "2.20.0" { // ECOSYSTEM preferred over the GIT hash
		t.Errorf("high fixed version = %q, want 2.20.0 (not the GIT hash)", high.FixedVersion)
	}
	// Empty summary falls back to the first line of details (not the 2nd line).
	if high.Summary != "Requests before 2.20.0 leaks the Authorization header on cross-host redirect." {
		t.Errorf("high summary = %q, want details first line", high.Summary)
	}

	med, ok := byID["CVE-2020-0002"]
	if !ok || med.Severity != SeverityMedium || med.Package != "lodash" {
		t.Errorf("medium finding = %+v (ok=%v), want medium lodash", med, ok)
	}
	if med.FixedVersion != "4.17.21" { // npm SEMVER range
		t.Errorf("medium fixed version = %q, want 4.17.21 (SEMVER)", med.FixedVersion)
	}

	ng, ok := byID["OSV-NOGROUP"]
	if !ok || ng.Severity != SeverityUnknown {
		t.Errorf("group-less finding = %+v (ok=%v), want unknown severity", ng, ok)
	}
}

// TestSortFindingsWorstFirst pins the ordering Scan applies to its output.
func TestSortFindingsWorstFirst(t *testing.T) {
	fs := []Finding{
		{ID: "c", Severity: SeverityLow, Package: "z"},
		{ID: "b", Severity: SeverityCritical, Package: "a"},
		{ID: "a", Severity: SeverityHigh, Package: "m"},
	}
	sortFindings(fs)
	if fs[0].Severity != SeverityCritical || fs[1].Severity != SeverityHigh || fs[2].Severity != SeverityLow {
		t.Errorf("sort order = %v/%v/%v, want critical/high/low",
			fs[0].Severity, fs[1].Severity, fs[2].Severity)
	}
}

func TestParseOutputEmpty(t *testing.T) {
	for _, in := range []string{"", `{"results":[]}`, `{"results":[{"packages":[]}]}`} {
		f, err := parseOutput([]byte(in))
		if err != nil {
			t.Errorf("parseOutput(%q): %v", in, err)
		}
		if len(f) != 0 {
			t.Errorf("parseOutput(%q) = %d findings, want 0", in, len(f))
		}
	}
}

func TestSeverityLabel(t *testing.T) {
	cases := []struct {
		in   string
		want Severity
	}{
		{"9.8", SeverityCritical},
		{"9.0", SeverityCritical},
		{"8.9", SeverityHigh},
		{"7.0", SeverityHigh},
		{"6.9", SeverityMedium},
		{"4.0", SeverityMedium},
		{"3.9", SeverityLow},
		{"0.1", SeverityLow},
		{"0.0", SeverityUnknown},
		{"", SeverityUnknown},
		{"not-a-number", SeverityUnknown},
	}
	for _, c := range cases {
		if got := severityLabel(c.in); got != c.want {
			t.Errorf("severityLabel(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCountBy(t *testing.T) {
	fs := []Finding{
		{Severity: SeverityCritical}, {Severity: SeverityHigh}, {Severity: SeverityHigh},
		{Severity: SeverityMedium}, {Severity: SeverityLow}, {Severity: SeverityUnknown},
	}
	c := CountBy(fs)
	if c.Critical != 1 || c.High != 2 || c.Medium != 1 || c.Low != 1 || c.Unknown != 1 || c.Total != 6 {
		t.Errorf("CountBy = %+v", c)
	}
}

func TestRepresentativeIDPrefersCVE(t *testing.T) {
	g := osvGroup{IDs: []string{"GHSA-abc"}, Aliases: []string{"GHSA-abc", "CVE-2020-1"}}
	if got := representativeID(g); got != "CVE-2020-1" {
		t.Errorf("representativeID = %q, want the CVE alias", got)
	}
	g2 := osvGroup{IDs: []string{"PYSEC-1"}, Aliases: []string{"GHSA-x"}}
	if got := representativeID(g2); got != "PYSEC-1" {
		t.Errorf("representativeID(no CVE) = %q, want first id", got)
	}
}

// writeFakeScanner writes an executable shell script that emits `stdout` and
// exits with `code`, mirroring the COMMANDEM_CLAUDE_BIN fake-binary seam.
func writeFakeScanner(t *testing.T, stdout string, code int) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "osv-scanner")
	script := "#!/bin/sh\ncat <<'OSVEOF'\n" + stdout + "\nOSVEOF\nexit " + strconv.Itoa(code) + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake scanner: %v", err)
	}
	return path
}

func TestScanExitCodes(t *testing.T) {
	// Exit 1 = vulnerabilities FOUND (valid JSON on stdout, NOT an error).
	t.Setenv(binEnv, writeFakeScanner(t, sampleOutput, 1))
	r, err := Scan(context.Background(), "/whatever")
	if err != nil {
		t.Fatalf("Scan (exit 1) unexpected error: %v", err)
	}
	if len(r.Findings) != 4 || r.NoManifests {
		t.Errorf("Scan (exit 1) = %d findings noManifests=%v, want 4/false", len(r.Findings), r.NoManifests)
	}

	// Exit 0 = clean.
	t.Setenv(binEnv, writeFakeScanner(t, `{"results":[]}`, 0))
	r, err = Scan(context.Background(), "/whatever")
	if err != nil || len(r.Findings) != 0 || r.NoManifests {
		t.Errorf("Scan (exit 0) = %+v err=%v, want clean", r, err)
	}

	// Exit 128 = no supported manifests (a legitimate skip, not an error).
	t.Setenv(binEnv, writeFakeScanner(t, "", 128))
	r, err = Scan(context.Background(), "/whatever")
	if err != nil {
		t.Fatalf("Scan (exit 128) unexpected error: %v", err)
	}
	if !r.NoManifests {
		t.Errorf("Scan (exit 128) NoManifests = false, want true")
	}

	// Other exit = a real error.
	t.Setenv(binEnv, writeFakeScanner(t, "boom", 2))
	if _, err := Scan(context.Background(), "/whatever"); err == nil {
		t.Error("Scan (exit 2) = nil error, want a scanner error")
	}
}

func TestScanNotInstalled(t *testing.T) {
	// Point the override at a nonexistent path; with a HOME that has no
	// candidate and (in the hermetic test env) no PATH osv-scanner, Path is "".
	t.Setenv(binEnv, "/nonexistent/osv-scanner")
	t.Setenv("HOME", t.TempDir())
	// Neutralize the candidate list so a real dev-machine binary can't leak in.
	orig := candidates
	candidates = func() []string { return nil }
	defer func() { candidates = orig }()
	// If a real osv-scanner is on PATH we can't assert not-installed; skip then.
	if _, err := exec.LookPath("osv-scanner"); err == nil {
		t.Skip("osv-scanner on PATH; cannot assert not-installed")
	}
	if Available() {
		t.Error("Available() = true with no resolvable scanner")
	}
	if _, err := Scan(context.Background(), "/x"); err != ErrNotInstalled {
		t.Errorf("Scan not-installed err = %v, want ErrNotInstalled", err)
	}
}
