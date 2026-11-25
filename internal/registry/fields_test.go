package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestPrivacyManifestFieldsRoundTripPreservesUnknownTables(t *testing.T) {
	dir := writeManifest(t, `name = "Demo"
working_dir = "."

[privacy]
classification = "internal"

[attention]
stale_branch_days = 9
`)
	f, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.Privacy.Classification = "confidential"
	f.Privacy.RestrictedPaths = []string{"private/**", "customer.csv"}
	f.Privacy.Categories = []string{"customer_data"}
	f.Privacy.SensitivePatterns = []string{`(?i)patient-[0-9]+`}
	if err := WriteManifestFields(dir, f); err != nil {
		t.Fatal(err)
	}
	got, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Privacy.Classification != "confidential" || len(got.Privacy.RestrictedPaths) != 2 || len(got.Privacy.SensitivePatterns) != 1 {
		t.Fatalf("privacy did not round-trip: %+v", got.Privacy)
	}
	raw, _ := os.ReadFile(ManifestPath(dir))
	if !strings.Contains(string(raw), "stale_branch_days = 9") {
		t.Fatalf("unmodeled table was changed:\n%s", raw)
	}
	got.Privacy.SensitivePatterns = []string{"["}
	if err := WriteManifestFields(dir, got); err == nil {
		t.Fatal("expected invalid regex to be refused")
	}
}

func TestLimitManifestFieldsRoundTripPreservesRoadmap(t *testing.T) {
	dir := writeManifest(t, `name = "Demo"
working_dir = "."

[[mission]]
id = "m-keep"
title = "Keep me"
status = "next"
`)
	f, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	noNotify := false
	f.Limits.OnExhausted = "failover"
	f.Limits.WaitMax = "4h"
	f.Limits.Failover = []string{"model:small", "account:personal"}
	f.Limits.Then = "queue"
	f.Limits.Notify = &noNotify
	f.Limits.Windows = map[string]string{"seven_day": "wait"}
	f.Limits.Near = support.NearLimitsConfig{Action: "prepare", MaxSignalAge: "90s", DestinationMaxUsedPct: 75,
		Thresholds: map[string]int{"five_hour": 88, "seven_day": 93}}
	f.Limits.Handback = support.HandbackConfig{Mode: "offer", MaxSignalAge: "3m"}
	if err := WriteManifestFields(dir, f); err != nil {
		t.Fatal(err)
	}
	got, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Limits.OnExhausted != "failover" || len(got.Limits.Failover) != 2 || got.Limits.Windows["seven_day"] != "wait" ||
		got.Limits.Near.Thresholds["five_hour"] != 88 || got.Limits.Handback.Mode != "offer" {
		t.Fatalf("limits did not round-trip: %+v", got.Limits)
	}
	raw, _ := os.ReadFile(ManifestPath(dir))
	if !strings.Contains(string(raw), `id = "m-keep"`) || !strings.Contains(string(raw), "[limits.windows]") ||
		!strings.Contains(string(raw), "[limits.near.thresholds]") || !strings.Contains(string(raw), "[limits.handback]") {
		t.Fatalf("roadmap or limits lost:\n%s", raw)
	}
}

func writeManifest(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestReadManifestFields(t *testing.T) {
	dir := writeManifest(t, `name = "Demo"
working_dir = "."
check_command = "go test ./..."
tags = ["go", "cli"]
mem_limit_mb = 512
`)
	f, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "Demo" || f.CheckCommand != "go test ./..." {
		t.Errorf("read wrong: %+v", f)
	}
	if len(f.Tags) != 2 || f.Tags[0] != "go" || f.MemLimitMB != 512 {
		t.Errorf("tags/mem wrong: %+v", f)
	}
}

func TestWriteManifestFieldsPreservesComments(t *testing.T) {
	dir := writeManifest(t, `# a leading comment
name = "Demo"
working_dir = "."

# --- checks ---
# check_command = "./scripts/check.sh"
run_command = "make run"

[attention]
stale_branch_days = 14
`)
	f, _ := ReadManifestFields(dir)
	f.CheckCommand = "go test ./..." // was commented -> should activate
	f.RunCommand = "make serve"      // change existing
	f.DeployCommand = "make deploy"  // new key
	if err := WriteManifestFields(dir, f); err != nil {
		t.Fatal(err)
	}
	out, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	s := string(out)

	// Comments + the table survive.
	if !strings.Contains(s, "# a leading comment") || !strings.Contains(s, "# --- checks ---") {
		t.Errorf("comments dropped:\n%s", s)
	}
	if !strings.Contains(s, "[attention]") || !strings.Contains(s, "stale_branch_days = 14") {
		t.Errorf("table dropped:\n%s", s)
	}
	// The commented check_command became active (exactly once, uncommented).
	if !strings.Contains(s, "\ncheck_command = \"go test ./...\"") {
		t.Errorf("check_command not activated:\n%s", s)
	}
	// run_command updated in place.
	if !strings.Contains(s, `run_command = "make serve"`) || strings.Contains(s, `run_command = "make run"`) {
		t.Errorf("run_command not updated:\n%s", s)
	}
	// deploy_command appended in the top-level region (before [attention]).
	if !strings.Contains(s, `deploy_command = "make deploy"`) {
		t.Errorf("deploy_command not added:\n%s", s)
	}
	if strings.Index(s, "deploy_command") > strings.Index(s, "[attention]") {
		t.Errorf("deploy_command leaked past the table:\n%s", s)
	}

	// Round-trips back through the reader.
	got, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.CheckCommand != "go test ./..." || got.RunCommand != "make serve" || got.DeployCommand != "make deploy" {
		t.Errorf("round-trip mismatch: %+v", got)
	}
}

func TestWriteManifestFieldsClearRemovesLine(t *testing.T) {
	dir := writeManifest(t, `name = "Demo"
working_dir = "."
run_command = "make run"
tags = ["go", "cli"]
`)
	f, _ := ReadManifestFields(dir)
	f.RunCommand = "" // clear
	f.Tags = nil      // clear
	if err := WriteManifestFields(dir, f); err != nil {
		t.Fatal(err)
	}
	out, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	s := string(out)
	if strings.Contains(s, "run_command") {
		t.Errorf("run_command not removed:\n%s", s)
	}
	if strings.Contains(s, "tags") {
		t.Errorf("tags not removed:\n%s", s)
	}
	if !strings.Contains(s, `name = "Demo"`) {
		t.Errorf("name clobbered:\n%s", s)
	}
}

func TestWriteManifestFieldsRefusesTwoModes(t *testing.T) {
	dir := writeManifest(t, `name = "Demo"
working_dir = "."
check_command = "go test ./..."
`)
	f, _ := ReadManifestFields(dir)
	f.ProcessPattern = "train.py" // now both modes
	err := WriteManifestFields(dir, f)
	if err == nil {
		t.Fatal("expected refusal for two modes")
	}
	// File left untouched (no process_pattern written).
	out, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if strings.Contains(string(out), "process_pattern") {
		t.Errorf("file was mutated despite refusal:\n%s", out)
	}
}

func TestWriteManifestFieldsNoOpWhenUnchanged(t *testing.T) {
	body := `name = "Demo"
working_dir = "."
check_command = "go test ./..."
`
	dir := writeManifest(t, body)
	f, _ := ReadManifestFields(dir)
	if err := WriteManifestFields(dir, f); err != nil {
		t.Fatal(err)
	}
	out, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if string(out) != body {
		t.Errorf("no-op write changed the file:\nwant %q\ngot  %q", body, string(out))
	}
}

// Mission 288: pinned_links round-trips through Write/ReadManifestFields
// comment-preservingly, exactly like tags.
func TestPinnedLinksRoundTrip(t *testing.T) {
	dir := t.TempDir()
	// Seed a manifest with a comment + an existing key to prove preservation.
	body := "# my project\nname = \"proj\"\nworking_dir = \"/tmp/proj\"\ncheck_command = \"go test ./...\"\n"
	if err := os.WriteFile(ManifestPath(dir), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cur, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	cur.PinnedLinks = []string{"https://docs.example.com", "https://dash.example.com/x"}
	if err := WriteManifestFields(dir, cur); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatalf("reread: %v", err)
	}
	if len(got.PinnedLinks) != 2 || got.PinnedLinks[0] != "https://docs.example.com" ||
		got.PinnedLinks[1] != "https://dash.example.com/x" {
		t.Fatalf("pinned_links did not round-trip: %#v", got.PinnedLinks)
	}
	// Comment + the unmodeled check_command must survive the write.
	raw, _ := os.ReadFile(ManifestPath(dir))
	if !strings.Contains(string(raw), "# my project") || !strings.Contains(string(raw), "check_command") {
		t.Fatalf("write did not preserve comments/other keys:\n%s", raw)
	}
	// Clearing removes the key.
	got.PinnedLinks = nil
	if err := WriteManifestFields(dir, got); err != nil {
		t.Fatalf("clear write: %v", err)
	}
	raw2, _ := os.ReadFile(ManifestPath(dir))
	if strings.Contains(string(raw2), "pinned_links") {
		t.Fatalf("clearing pinned_links should remove the key:\n%s", raw2)
	}
}

func TestSquadronTemplateFieldRoundTripPreservesComments(t *testing.T) {
	dir := writeManifest(t, "# keep me\nname = \"p\"\nagent = \"claude\"\n")
	if err := UpdateManifestFields(dir, func(f *ManifestFields) error { f.SquadronTemplate = "dev-team"; return nil }); err != nil {
		t.Fatal(err)
	}
	got, err := ReadManifestFields(dir)
	if err != nil || got.SquadronTemplate != "dev-team" || got.Agent != "claude" {
		t.Fatalf("read back: %+v %v", got, err)
	}
	raw, _ := os.ReadFile(ManifestPath(dir))
	if !strings.Contains(string(raw), "# keep me") {
		t.Fatalf("comment lost:\n%s", raw)
	}
	if err := UpdateManifestFields(dir, func(f *ManifestFields) error { f.SquadronTemplate = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(ManifestPath(dir))
	if strings.Contains(string(raw), "squadron_template") {
		t.Fatalf("key not removed:\n%s", raw)
	}
}
