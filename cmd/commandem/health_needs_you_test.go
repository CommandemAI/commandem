package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/attnfeedback"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Exercise real health output. The missing project directory keeps unrelated
// project checks local and supplies a control for health's existing exit code.
func TestHealthReportsWeeklyNeedsYouFeedback(t *testing.T) {
	ownerEyeEligibilityFixture(t)
	const project = "Needs You Health Fixture"
	if _, err := registry.Register(registry.ProjectConfig{Name: project,
		WorkingDir: filepath.Join(t.TempDir(), "missing-project")}); err != nil {
		t.Fatal(err)
	}
	const marker = "synthetic-corpus-text-must-not-leave-feedback"
	now := time.Now().UTC()
	f, err := os.Create(attnfeedback.Path())
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	fixtures := []attnfeedback.Example{
		{V: 1, At: now, TurnID: "a", Label: attnfeedback.LabelFalseFlag, Project: project, Text: marker, TextStored: true},
		{V: 1, At: now, TurnID: "a", Label: attnfeedback.LabelFalseFlag, Project: project},
		{V: 1, At: now, TurnID: "b", Label: attnfeedback.LabelMissedAsk, Project: project},
		{V: 1, At: now.AddDate(0, 0, -7), TurnID: "old", Label: attnfeedback.LabelFalseFlag, Project: project},
	}
	for _, row := range fixtures {
		if err := enc.Encode(row); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	code, raw, diagnostic := healthOwnerEyeCaptureCLI(t, "health", project, "--json")
	if code != 1 || diagnostic != "" {
		t.Fatalf("unexpected health exit or diagnostic: code %d, stderr %q", code, diagnostic)
	}
	var report struct {
		NeedsYouFeedback struct {
			Status                 string  `json:"status"`
			FalseFlags             int     `json:"false_flags"`
			MissedAsks             int     `json:"missed_asks"`
			FalseFlagReportedShare float64 `json:"false_flag_reported_share"`
		} `json:"needs_you_feedback"`
	}
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		t.Fatal(err)
	}
	feedback := report.NeedsYouFeedback
	if feedback.Status != "available" || feedback.FalseFlags != 1 || feedback.MissedAsks != 1 ||
		feedback.FalseFlagReportedShare != 0.5 {
		t.Fatalf("expected weekly feedback in health JSON, got %+v", feedback)
	}
	_, human, _ := healthOwnerEyeCaptureCLI(t, "health", project)
	if !strings.Contains(human, "50% of reported verdicts") {
		t.Fatalf("human health did not explain the denominator: %q", human)
	}
	if strings.Contains(raw, marker) || strings.Contains(human, marker) {
		t.Fatal("health exposed stored feedback text")
	}
}
