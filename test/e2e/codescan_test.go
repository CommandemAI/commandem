package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestCodescanFindsVulnerablePattern drives a real `commandem codescan`
// against a fixture repo containing a shell-injection pattern
// (exec.Command("sh", "-c", ...)), asserting it's found with the exact rule,
// path, and line -- the acceptance scenario named in the Mission spec,
// proven at the CLI (not just internal/codescan.Check) level. No network, no
// fake binary needed (codescan is a pure Go content scan).
func TestCodescanFindsVulnerablePattern(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("codescandemo")

	if err := os.MkdirAll(filepath.Join(dir, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "internal", "run.go"),
		"package run\n\nimport \"os/exec\"\n\nfunc Run(cmd string) error {\n\treturn exec.Command(\"sh\", \"-c\", cmd).Run()\n}\n")
	for _, a := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "add vulnerable pattern"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}

	out, stderr, code := c.run("codescan", "codescandemo", "--json")
	if code != 0 {
		t.Fatalf("codescan exit %d: %s", code, stderr)
	}
	var resp struct {
		SchemaVersion int `json:"schema_version"`
		Projects      []struct {
			Project string `json:"project"`
			Counts  struct {
				Critical int `json:"critical"`
				Total    int `json:"total"`
			} `json:"counts"`
			Findings []struct {
				RuleID   string `json:"rule_id"`
				Severity string `json:"severity"`
				Path     string `json:"path"`
				Line     int    `json:"line"`
			} `json:"findings"`
		} `json:"projects"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("codescan --json invalid: %v\n%s", err, out)
	}
	if resp.SchemaVersion != 1 {
		t.Errorf("schema_version = %d, want 1", resp.SchemaVersion)
	}
	if len(resp.Projects) != 1 {
		t.Fatalf("expected one scanned project, got %+v", resp.Projects)
	}
	p := resp.Projects[0]
	if p.Counts.Critical < 1 {
		t.Fatalf("expected a critical finding, got counts %+v", p.Counts)
	}
	var found bool
	for _, f := range p.Findings {
		if f.RuleID == "go-exec-shell-injection" && f.Path == "internal/run.go" && f.Line == 6 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected go-exec-shell-injection at internal/run.go:6, got %+v", p.Findings)
	}

	// The scan persisted state; status must now bucket the project as
	// attention, mirroring vulns' wiring exactly.
	sout, sstderr, scode := c.run("status", "--json")
	if scode != 0 {
		t.Fatalf("status --json exit %d: %s", scode, sstderr)
	}
	var st struct {
		Sources struct {
			Polaris []struct {
				Name     string `json:"name"`
				CodeScan *struct {
					Critical int `json:"critical"`
				} `json:"codescan"`
			} `json:"polaris"`
		} `json:"sources"`
		Summary struct {
			AttentionProjects []string `json:"attention_projects"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(sout), &st); err != nil {
		t.Fatalf("status --json invalid: %v\n%s", err, sout)
	}
	foundProj := false
	for _, pr := range st.Sources.Polaris {
		if pr.Name != "codescandemo" {
			continue
		}
		foundProj = true
		if pr.CodeScan == nil || pr.CodeScan.Critical < 1 {
			t.Errorf("codescandemo codescan info missing/empty: %+v", pr.CodeScan)
		}
	}
	if !foundProj {
		t.Fatalf("codescandemo not present in status --json:\n%s", sout)
	}
	inAttention := false
	for _, name := range st.Summary.AttentionProjects {
		if name == "codescandemo" {
			inAttention = true
		}
	}
	if !inAttention {
		t.Errorf("codescandemo not in attention after a critical code-content finding: %v", st.Summary.AttentionProjects)
	}
}

// TestCodescanCleanRepoNoAttention: a repo with no dangerous patterns scans
// clean and must NOT enter attention -- the sibling control to the positive
// case above (a detector that only ever fires is not measured, it's asserted).
func TestCodescanCleanRepoNoAttention(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("codescanclean")

	out, stderr, code := c.run("codescan", "codescanclean", "--json")
	if code != 0 {
		t.Fatalf("codescan exit %d: %s", code, stderr)
	}
	var resp struct {
		Projects []struct {
			Counts struct {
				Total int `json:"total"`
			} `json:"counts"`
		} `json:"projects"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("codescan --json invalid: %v\n%s", err, out)
	}
	if len(resp.Projects) != 1 || resp.Projects[0].Counts.Total != 0 {
		t.Fatalf("expected a clean scan, got %+v", resp.Projects)
	}

	sout, sstderr, scode := c.run("status", "--json")
	if scode != 0 {
		t.Fatalf("status --json exit %d: %s", scode, sstderr)
	}
	var st struct {
		Summary struct {
			AttentionProjects []string `json:"attention_projects"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(sout), &st); err != nil {
		t.Fatalf("status --json invalid: %v\n%s", err, sout)
	}
	for _, name := range st.Summary.AttentionProjects {
		if name == "codescanclean" {
			t.Errorf("clean project entered attention: %v", st.Summary.AttentionProjects)
		}
	}
}
