package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/ownereye"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Exercise the real Cobra -> cmdHealth -> inbox -> scorer -> output path.
// The one registered directory deliberately does not exist, so project checks
// stop at working_dir without inspecting repositories or running tools.
func TestHealthOwnerEyeHumanMatchesJSON(t *testing.T) {
	for _, tc := range []struct {
		name             string
		approvals, plans int
		wantStatus       ownereye.Status
		wantFindings     int
	}{
		{"empty_healthy", 0, 0, ownereye.StatusPass, 0},
		{"within_budget_no_invented_fix", 1, 0, ownereye.StatusPass, 1},
		{"approval_over_budget", 11, 0, ownereye.StatusFail, 1},
		{"every_mixed_finding", 11, 11, ownereye.StatusFail, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ownerEyeEligibilityFixture(t)
			const project = "Owner Eye Health Fixture"
			if _, err := registry.Register(registry.ProjectConfig{Name: project,
				WorkingDir: filepath.Join(t.TempDir(), "missing-project")}); err != nil {
				t.Fatal("INVALID fixture registry:", err)
			}
			at := time.Now().UTC().Add(-time.Minute)
			if err := os.MkdirAll(approvals.Dir(), 0o700); err != nil {
				t.Fatal("INVALID fixture approvals:", err)
			}
			for i := 0; i < tc.approvals; i++ {
				id := fmt.Sprintf("health-fixture-%02d", i)
				// Direct fixture serialization leaves ProcStarted empty: List can
				// check this live test PID without invoking ps. No socket exists.
				entry := approvals.Entry{ID: id, Project: project, OwnerPID: os.Getpid(),
					Tool: fmt.Sprintf("synthetic-tool-%02d", i), CreatedAt: at}
				raw, err := json.Marshal(entry)
				if err != nil {
					t.Fatal("INVALID fixture marshal:", err)
				}
				if err := os.WriteFile(filepath.Join(approvals.Dir(), id+".json"), raw, 0o600); err != nil {
					t.Fatal("INVALID fixture write:", err)
				}
			}
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal("INVALID fixture runs:", err)
			}
			for i := 0; i < tc.plans; i++ {
				if err := store.PutRun(&agents.AgentRun{RunID: fmt.Sprintf("health-plan-%02d", i),
					Project: project, Task: fmt.Sprintf("synthetic-plan-%02d", i),
					Phase: agents.AwaitingApproval, EnqueuedAt: at}); err != nil {
					t.Fatal("INVALID fixture run write:", err)
				}
			}
			jsonCode, raw, diagnostic := healthOwnerEyeCaptureCLI(t, "health", project, "--json")
			if diagnostic != "" {
				t.Fatalf("INVALID JSON command diagnostic: %s", diagnostic)
			}
			var report struct {
				Projects []health.Project `json:"projects"`
				OwnerEye ownereye.Check   `json:"owner_eye"`
			}
			if err := json.Unmarshal([]byte(raw), &report); err != nil {
				t.Fatalf("INVALID real JSON output: %v: %s", err, raw)
			}
			if len(report.Projects) != 1 || len(report.Projects[0].Checks) != 1 ||
				report.Projects[0].Checks[0].Name != "working_dir" {
				t.Fatalf("INVALID project check isolation: %+v", report.Projects)
			}
			check := report.OwnerEye
			if check.Status != tc.wantStatus || len(check.Findings) != tc.wantFindings {
				t.Fatalf("INVALID real fixture delivery: status=%s findings=%+v", check.Status, check.Findings)
			}
			wantCounts := map[string]int{}
			if tc.approvals > 0 {
				wantCounts["inbox:approval"] = tc.approvals
			}
			if tc.plans > 0 {
				wantCounts["inbox:plan"] = tc.plans
			}
			for _, finding := range check.Findings {
				count, ok := wantCounts[finding.Name]
				if !ok || finding.Evidence["collapsed_24h"] != float64(count) {
					t.Fatalf("INVALID finding delivery: name=%q evidence=%+v want=%v", finding.Name, finding.Evidence, wantCounts)
				}
				delete(wantCounts, finding.Name)
			}
			if len(wantCounts) != 0 {
				t.Fatalf("INVALID missing fixture kinds: %v", wantCounts)
			}
			humanCode, human, diagnostic := healthOwnerEyeCaptureCLI(t, "health", project)
			if diagnostic != "" || humanCode != jsonCode {
				t.Fatalf("CLI code/diagnostic changed: human=%d JSON=%d stderr=%q", humanCode, jsonCode, diagnostic)
			}
			if !strings.Contains(human, check.Message) || !strings.Contains(human, "commandem doctor --owner-eye") {
				t.Errorf("missing summary/full-audit action: %q", human)
			}
			fixes := 0
			for _, finding := range check.Findings {
				if !strings.Contains(human, finding.Name) || !strings.Contains(human, finding.Message) {
					t.Errorf("human omitted JSON finding %q (%s): %q", finding.Name, finding.Message, human)
				}
				if finding.Fix != "" {
					fixes++
					if !strings.Contains(human, "fix: "+finding.Fix) {
						t.Errorf("human omitted JSON finding fix %q: %q", finding.Fix, human)
					}
				}
			}
			if got := strings.Count(human, "fix: "); got != fixes {
				t.Errorf("human fix rows=%d want JSON nonempty fixes=%d (no invented fix): %q", got, fixes, human)
			}
		})
	}
}

func healthOwnerEyeCaptureCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "stdout-")
	if err != nil {
		t.Fatal("INVALID capture stdout:", err)
	}
	diagnostic, err := os.CreateTemp(t.TempDir(), "stderr-")
	if err != nil {
		_ = out.Close()
		t.Fatal("INVALID capture stderr:", err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, diagnostic
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	root := newRootCmd()
	root.SetOut(out)
	root.SetErr(diagnostic)
	root.SetIn(strings.NewReader(""))
	root.SetArgs(args)
	returned := root.Execute()
	if err := out.Close(); err != nil {
		t.Fatal("INVALID capture close:", err)
	}
	if err := diagnostic.Close(); err != nil {
		t.Fatal("INVALID capture close:", err)
	}
	raw, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal("INVALID capture read:", err)
	}
	rawErr, err := os.ReadFile(diagnostic.Name())
	if err != nil {
		t.Fatal("INVALID capture read:", err)
	}
	if returned == nil {
		return 0, string(raw), string(rawErr)
	}
	var exit *exitErr
	if !errors.As(returned, &exit) {
		t.Fatalf("INVALID Cobra execution: %v", returned)
	}
	return exit.code, string(raw), string(rawErr)
}
