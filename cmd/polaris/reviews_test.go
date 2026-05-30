package main

import (
	"testing"
	"time"
)

func TestDeduplicateReviewPRs(t *testing.T) {
	prs := []reviewPR{
		{Project: "api", WorkingDir: "/code/api", Number: 42, Title: "Fix auth"},
		{Project: "api", WorkingDir: "/code/api", Number: 38, Title: "Rate limit"},
		{Project: "api", WorkingDir: "/code/api", Number: 42, Title: "Fix auth (dup)"},
		{Project: "web", WorkingDir: "/code/web", Number: 42, Title: "Different repo same number"},
	}
	got := deduplicateReviewPRs(prs)
	if len(got) != 3 {
		t.Fatalf("want 3 deduplicated PRs, got %d", len(got))
	}
	// The first occurrence of #42 in api should win.
	if got[0].Title != "Fix auth" {
		t.Errorf("want first api #42 kept (Fix auth), got %q", got[0].Title)
	}
	// #42 in web is a different repo, should be kept.
	found := false
	for _, pr := range got {
		if pr.Project == "web" && pr.Number == 42 {
			found = true
		}
	}
	if !found {
		t.Error("want web #42 kept (different repo), but it was dropped")
	}
}

func TestHumanAge(t *testing.T) {
	now := time.Date(2026, 5, 30, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		iso  string
		want string
	}{
		{now.Add(-2 * time.Minute).Format(time.RFC3339), "2m ago"},
		{now.Add(-3 * time.Hour).Format(time.RFC3339), "3h ago"},
		{now.Add(-48 * time.Hour).Format(time.RFC3339), "2d ago"},
		{"not-a-date", ""},
	}
	for _, tt := range tests {
		got := humanAge(tt.iso, now)
		if got != tt.want {
			t.Errorf("humanAge(%q) = %q, want %q", tt.iso, got, tt.want)
		}
	}
}
