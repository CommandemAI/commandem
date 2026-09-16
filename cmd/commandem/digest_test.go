package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/roadmap"
)

func TestParseDiffstatLine(t *testing.T) {
	tests := []struct {
		line                string
		wantF, wantI, wantD int
	}{
		{
			" 3 files changed, 45 insertions(+), 12 deletions(-)",
			3, 45, 12,
		},
		{
			" 1 file changed, 10 insertions(+)",
			1, 10, 0,
		},
		{
			" 2 files changed, 5 deletions(-)",
			2, 0, 5,
		},
		{
			" 1 file changed, 1 insertion(+), 1 deletion(-)",
			1, 1, 1,
		},
		{"", 0, 0, 0},
	}
	for _, tt := range tests {
		f, i, d := parseDiffstatLine(tt.line)
		if f != tt.wantF || i != tt.wantI || d != tt.wantD {
			t.Errorf("parseDiffstatLine(%q) = (%d, %d, %d), want (%d, %d, %d)",
				tt.line, f, i, d, tt.wantF, tt.wantI, tt.wantD)
		}
	}
}

func TestParseDiffstatMultiLine(t *testing.T) {
	raw := ` 3 files changed, 45 insertions(+), 12 deletions(-)

 1 file changed, 10 insertions(+)
`
	f, i, d := parseDiffstat(raw)
	if f != 4 || i != 55 || d != 12 {
		t.Errorf("parseDiffstat multi-line = (%d, %d, %d), want (4, 55, 12)", f, i, d)
	}
}

func TestParseDiffstatEmpty(t *testing.T) {
	f, i, d := parseDiffstat("")
	if f != 0 || i != 0 || d != 0 {
		t.Errorf("parseDiffstat empty = (%d, %d, %d), want (0, 0, 0)", f, i, d)
	}
}

// TestParsePeriodReuseFromTime verifies that parsePeriod (defined in
// time.go) works for digest's default period. This is a cross-file
// sanity check (both commands share the same function).
func TestParsePeriodReuseFromTime(t *testing.T) {
	_, err := parsePeriod("7d")
	if err != nil {
		t.Fatalf("parsePeriod(7d) failed: %v", err)
	}
	_, err = parsePeriod("30d")
	if err != nil {
		t.Fatalf("parsePeriod(30d) failed: %v", err)
	}
}

// --- ntfy URL construction ---

func TestNtfyURL(t *testing.T) {
	tests := []struct {
		topic string
		want  string
	}{
		{"my-polaris", "https://ntfy.sh/my-polaris"},
		{"test_topic_123", "https://ntfy.sh/test_topic_123"},
		{"a", "https://ntfy.sh/a"},
	}
	for _, tt := range tests {
		got := ntfyURL(tt.topic)
		if got != tt.want {
			t.Errorf("ntfyURL(%q) = %q, want %q", tt.topic, got, tt.want)
		}
	}
}

// --- email config validation ---

func TestLoadSMTPConfig_AllSet(t *testing.T) {
	t.Setenv("COMMANDEM_SMTP_HOST", "smtp.example.com")
	t.Setenv("COMMANDEM_SMTP_PORT", "587")
	t.Setenv("COMMANDEM_SMTP_USER", "user@example.com")
	t.Setenv("COMMANDEM_SMTP_PASS", "secret")
	t.Setenv("COMMANDEM_SMTP_TO", "dest@example.com")

	cfg, err := loadSMTPConfig()
	if err != nil {
		t.Fatalf("loadSMTPConfig() error: %v", err)
	}
	if cfg.Host != "smtp.example.com" {
		t.Errorf("Host = %q, want smtp.example.com", cfg.Host)
	}
	if cfg.Port != "587" {
		t.Errorf("Port = %q, want 587", cfg.Port)
	}
	if cfg.User != "user@example.com" {
		t.Errorf("User = %q, want user@example.com", cfg.User)
	}
	if cfg.Pass != "secret" {
		t.Errorf("Pass = %q, want secret", cfg.Pass)
	}
	if cfg.To != "dest@example.com" {
		t.Errorf("To = %q, want dest@example.com", cfg.To)
	}
}

func TestLoadSMTPConfig_MissingVars(t *testing.T) {
	// Clear all SMTP env vars.
	t.Setenv("COMMANDEM_SMTP_HOST", "")
	t.Setenv("COMMANDEM_SMTP_PORT", "587")
	t.Setenv("COMMANDEM_SMTP_USER", "")
	t.Setenv("COMMANDEM_SMTP_PASS", "secret")
	t.Setenv("COMMANDEM_SMTP_TO", "")

	_, err := loadSMTPConfig()
	if err == nil {
		t.Fatal("loadSMTPConfig() should error when vars are missing")
	}
	// The error should list the missing vars.
	errMsg := err.Error()
	if !strings.Contains(errMsg, "COMMANDEM_SMTP_HOST") {
		t.Errorf("error should mention COMMANDEM_SMTP_HOST, got: %s", errMsg)
	}
	if !strings.Contains(errMsg, "COMMANDEM_SMTP_USER") {
		t.Errorf("error should mention COMMANDEM_SMTP_USER, got: %s", errMsg)
	}
	if !strings.Contains(errMsg, "COMMANDEM_SMTP_TO") {
		t.Errorf("error should mention COMMANDEM_SMTP_TO, got: %s", errMsg)
	}
	// Present vars should NOT be listed.
	if strings.Contains(errMsg, "COMMANDEM_SMTP_PORT") {
		t.Errorf("error should NOT mention COMMANDEM_SMTP_PORT (it was set), got: %s", errMsg)
	}
}

func TestLoadSMTPConfig_AllMissing(t *testing.T) {
	t.Setenv("COMMANDEM_SMTP_HOST", "")
	t.Setenv("COMMANDEM_SMTP_PORT", "")
	t.Setenv("COMMANDEM_SMTP_USER", "")
	t.Setenv("COMMANDEM_SMTP_PASS", "")
	t.Setenv("COMMANDEM_SMTP_TO", "")

	_, err := loadSMTPConfig()
	if err == nil {
		t.Fatal("loadSMTPConfig() should error when all vars are missing")
	}
	errMsg := err.Error()
	// All five should be listed.
	for _, name := range []string{"COMMANDEM_SMTP_HOST", "COMMANDEM_SMTP_PORT", "COMMANDEM_SMTP_USER", "COMMANDEM_SMTP_PASS", "COMMANDEM_SMTP_TO"} {
		if !strings.Contains(errMsg, name) {
			t.Errorf("error should mention %s, got: %s", name, errMsg)
		}
	}
}

// --- renderDigestText ---

func TestRenderDigestText(t *testing.T) {
	now := time.Date(2026, 5, 30, 12, 0, 0, 0, time.UTC)
	since := time.Date(2026, 5, 23, 12, 0, 0, 0, time.UTC)
	rep := digestReport{
		Period: "7d",
		Since:  since,
		Until:  now,
		Projects: []digestProject{
			{Name: "polaris", Commits: 5, EstimatedH: 3.2, LatestMessage: "feat: cool", FilesChanged: 10, Insertions: 200, Deletions: 50, Branch: "master"},
			{Name: "idle-proj", Commits: 0},
		},
		IdleCount: 1,
	}

	text := renderDigestText(rep, since, now)
	if !strings.Contains(text, "Polaris Digest:") {
		t.Error("output should contain header")
	}
	if !strings.Contains(text, "polaris (5 commits") {
		t.Error("output should contain project summary")
	}
	if !strings.Contains(text, "1 project(s) idle") {
		t.Error("output should contain idle count")
	}
	// Idle project should NOT appear as a line item.
	if strings.Contains(text, "idle-proj") {
		t.Error("idle project should not appear in body (only in count)")
	}
}

// --- digestSend dispatch ---

func TestDigestSend_UnknownMethod(t *testing.T) {
	err := digestSend("carrier-pigeon", "body", time.Now(), time.Now())
	if err == nil {
		t.Fatal("digestSend should error on unknown method")
	}
	if !strings.Contains(err.Error(), "carrier-pigeon") {
		t.Errorf("error should mention the bad method, got: %v", err)
	}
}

// --- roadmap progress (digest enrichment) ---

func TestRoadmapProgress(t *testing.T) {
	dir := t.TempDir()
	manifest := `name = "x"
working_dir = "~/x"

[[phase]]
title = "A"
status = "done"

[[phase]]
title = "B"
status = "done"

[[phase]]
title = "Ship it"
status = "now"

[[phase]]
title = "C"
status = "next"
`
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	now, done, total := roadmap.Progress(dir)
	if now != "Ship it" || done != 2 || total != 4 {
		t.Errorf("roadmapProgress = (%q, %d, %d), want (Ship it, 2, 4)", now, done, total)
	}

	// No manifest -> zero values, no error.
	if n, d, tot := roadmap.Progress(t.TempDir()); n != "" || d != 0 || tot != 0 {
		t.Errorf("no-manifest roadmapProgress = (%q, %d, %d), want empty", n, d, tot)
	}
}
