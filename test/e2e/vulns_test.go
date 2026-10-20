package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestVulnsNoScanner: with osv-scanner unresolvable, `vulns --json` is a
// disclosed skip (exit 0, scanner_available=false), never a silent no-op or a
// false "clean". If the host happens to have osv-scanner installed we can't
// assert absence, so those assertions are guarded.
func TestVulnsNoScanner(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("vulndemo")

	out, stderr, code := c.run("vulns", "--json")
	if code != 0 {
		t.Fatalf("vulns --json exit %d: %s", code, stderr)
	}
	var resp struct {
		SchemaVersion    int    `json:"schema_version"`
		ScannerAvailable bool   `json:"scanner_available"`
		SkipReason       string `json:"skip_reason"`
		Projects         []struct {
			Project string `json:"project"`
		} `json:"projects"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("vulns --json not valid JSON: %v\n%s", err, out)
	}
	if resp.SchemaVersion != 1 {
		t.Errorf("schema_version = %d, want 1", resp.SchemaVersion)
	}
	if !resp.ScannerAvailable {
		// Deterministic in the hermetic env (no osv-scanner on the minimal PATH).
		if resp.SkipReason == "" {
			t.Error("scanner unavailable but no disclosed skip_reason")
		}
		if len(resp.Projects) != 0 {
			t.Errorf("scanner unavailable but %d projects reported (should skip)", len(resp.Projects))
		}
	}
}

// TestVulnsCriticalRaisesAttention drives a real `vulns` scan through a FAKE
// osv-scanner (pinned via COMMANDEM_OSV_BIN) emitting a canned critical
// finding, then asserts the project enters `commandem status`'s attention
// bucket -- the monitor-modeled wiring, proven end to end with no network.
func TestVulnsCriticalRaisesAttention(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("vulndemo")

	fake := filepath.Join(c.home, "fake-osv-scanner")
	script := "#!/bin/sh\ncat <<'OSVEOF'\n" + criticalJSON + "\nOSVEOF\nexit 1\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	// Run the scan with the fake pinned; it persists vulnscan.json.
	out, stderr, code := c.runEnv([]string{"COMMANDEM_OSV_BIN=" + fake}, "vulns", "vulndemo", "--json")
	if code != 0 {
		t.Fatalf("vulns exit %d: %s", code, stderr)
	}
	var scan struct {
		ScannerAvailable bool `json:"scanner_available"`
		Projects         []struct {
			Project  string                        `json:"project"`
			Counts   struct{ Critical, Total int } `json:"counts"`
			Findings []struct {
				ID           string `json:"id"`
				Severity     string `json:"severity"`
				FixedVersion string `json:"fixed_version"`
				Remediation  string `json:"remediation"`
			} `json:"findings"`
		} `json:"projects"`
	}
	if err := json.Unmarshal([]byte(out), &scan); err != nil {
		t.Fatalf("vulns --json invalid: %v\n%s", err, out)
	}
	if !scan.ScannerAvailable || len(scan.Projects) != 1 {
		t.Fatalf("expected one scanned project with scanner available: %+v", scan)
	}
	p := scan.Projects[0]
	if p.Counts.Critical < 1 {
		t.Fatalf("expected a critical finding, got counts %+v", p.Counts)
	}
	if len(p.Findings) == 0 || p.Findings[0].Severity != "critical" {
		t.Fatalf("expected a critical finding: %+v", p.Findings)
	}
	// A fixable finding pre-fills an enqueue suggestion (string only, never run).
	if !strings.Contains(p.Findings[0].Remediation, "commandem enqueue vulndemo") {
		t.Errorf("expected an enqueue remediation suggestion, got %q", p.Findings[0].Remediation)
	}

	// The scan persisted state; status must now bucket the project as attention.
	sout, sstderr, scode := c.run("status", "--json")
	if scode != 0 {
		t.Fatalf("status --json exit %d: %s", scode, sstderr)
	}
	var st struct {
		Sources struct {
			Polaris []struct {
				Name string `json:"name"`
				Vuln *struct {
					Critical int `json:"critical"`
				} `json:"vuln"`
			} `json:"polaris"`
		} `json:"sources"`
		Summary struct {
			AttentionProjects []string `json:"attention_projects"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(sout), &st); err != nil {
		t.Fatalf("status --json invalid: %v\n%s", err, sout)
	}
	// The vuln merge stamped the project's VulnInfo from vulnscan.json.
	found := false
	for _, pr := range st.Sources.Polaris {
		if pr.Name != "vulndemo" {
			continue
		}
		found = true
		if pr.Vuln == nil || pr.Vuln.Critical < 1 {
			t.Errorf("vulndemo vuln info missing/empty: %+v", pr.Vuln)
		}
	}
	if !found {
		t.Fatalf("vulndemo not present in status --json:\n%s", sout)
	}
	// The critical finding elevated it to attention (rules.vulnCritical).
	inAttention := false
	for _, name := range st.Summary.AttentionProjects {
		if name == "vulndemo" {
			inAttention = true
		}
	}
	if !inAttention {
		t.Errorf("vulndemo not in attention after a critical finding: %v", st.Summary.AttentionProjects)
	}
}

// criticalJSON is a minimal osv-scanner --format json payload with one
// critical (CVSS 9.8) finding and an npm SEMVER fixed version.
const criticalJSON = `{
  "results": [
    {
      "source": {"path": "/x/package-lock.json", "type": "lockfile"},
      "packages": [
        {
          "package": {"name": "evil-dep", "version": "1.0.0", "ecosystem": "npm"},
          "groups": [{"ids": ["GHSA-crit"], "aliases": ["CVE-2099-9999"], "max_severity": "9.8"}],
          "vulnerabilities": [
            {"id": "GHSA-crit", "summary": "Remote code execution.", "aliases": ["CVE-2099-9999"],
             "affected": [{"package": {"name": "evil-dep", "ecosystem": "npm"},
               "ranges": [{"type": "SEMVER", "events": [{"introduced": "0"}, {"fixed": "2.0.0"}]}]}]}
          ]
        }
      ]
    }
  ]
}`
