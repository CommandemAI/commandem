package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/vulnscan"
)

func TestAuditEmptyScannerOutputDoesNotResolveKnownVulnerabilities(t *testing.T) {
	for _, exit := range []int{0, 1} {
		t.Run(strconv.Itoa(exit), func(t *testing.T) {
			roleFixture(t, "")
			now := time.Now().Add(-time.Hour)
			prior := vulnscan.MergeReport(vulnscan.ProjectVulns{}, vulnscan.Report{ScannedAt: now, Findings: []vulnscan.Finding{{ID: "CVE-AUDIT", Package: "fixture", Version: "1", Severity: vulnscan.SeverityHigh}}}, now)
			if err := vulnscan.MutateState(func(s *vulnscan.VulnState) { s.Projects["role-fixture"] = prior }); err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(t.TempDir(), "scanner")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '  \\n'\nexit "+strconv.Itoa(exit)+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_OSV_BIN", bin)
			_, out, diag := roleVerb(t, "vulns", "role-fixture", "--json")
			if !strings.Contains(out, `"error"`) {
				t.Errorf("empty scanner output claims a clean scan: %s %s", out, diag)
			}
			after := vulnscan.LoadState().Projects["role-fixture"]
			if after.Counts.High != 1 || !after.ScannedAt.Equal(prior.ScannedAt) {
				t.Error("empty scanner output resolved known findings or advanced freshness")
			}
		})
	}
}
