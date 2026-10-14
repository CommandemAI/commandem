package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mission 836: `mcp add <project> --bundle <name>` -- named starter groups
// of already-verified catalog presets. Dry-run (preview) by default;
// --apply writes. A bundle never multiplexes --bearer/--header/--env
// across different members needing different vendor credentials: it
// attaches every ZERO-CONFIG member and reports exactly which ones it
// skipped and why, per the Mission's acceptance criteria.

func TestMCPBundleUnknownNameRefuses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mcpTestProject(t, "bundleprojbad")

	code, out := execVerb(t, "mcp", "add", "bundleprojbad", "--bundle", "nonexistent-bundle")
	if code == 0 {
		t.Fatalf("expected refusal for an unknown bundle, got exit 0: %s", out)
	}
	if !strings.Contains(out, "web-app") || !strings.Contains(out, "data") {
		t.Errorf("refusal doesn't list the available bundles: %s", out)
	}
}

func TestMCPBundlePreviewByDefaultWritesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "bundlepreviewproj")

	code, out := execVerb(t, "mcp", "add", "bundlepreviewproj", "--bundle", "web-app")
	if code != 0 {
		t.Fatalf("mcp add --bundle exit %d: %s", code, out)
	}
	if !strings.Contains(out, "preview") {
		t.Errorf("default (no --apply) run doesn't say it's a preview: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".mcp.json")); err == nil {
		t.Error(".mcp.json was written without --apply")
	}
}

// web-app = playwright + chrome-devtools + github-readonly. The first two
// are zero-config and attach; github-readonly needs a token the bundle
// never collects, so it's reported as a named skip -- a PARTIAL success,
// not a hard failure, and the file holds exactly the two safe members.
func TestMCPBundleApplyAttachesZeroConfigSkipsAuthNeeding(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "bundleapplyproj")

	code, out := execVerb(t, "mcp", "add", "bundleapplyproj", "--bundle", "web-app", "--apply")
	if code != 0 {
		t.Fatalf("mcp add --bundle --apply exit %d: %s", code, out)
	}
	servers := readMCPServers(t, dir)
	if _, ok := servers["playwright"]; !ok {
		t.Error("playwright (zero-config) not attached")
	}
	if _, ok := servers["chrome-devtools"]; !ok {
		t.Error("chrome-devtools (zero-config) not attached")
	}
	if _, ok := servers["github-readonly"]; ok {
		t.Error("github-readonly (needs a token) should NOT have been silently attached")
	}
	if !strings.Contains(out, "github-readonly") {
		t.Errorf("output doesn't name the skipped member: %s", out)
	}
	if !strings.Contains(out, "mcp add bundleapplyproj github-readonly") {
		t.Errorf("output doesn't give the exact follow-up command: %s", out)
	}
}

// data = supabase + sentry, BOTH needing their own vendor token -- a bundle
// with zero auto-attachable members is still a valid, honest outcome.
func TestMCPBundleDataAllMembersNeedAuth(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "bundledataproj")

	code, out := execVerb(t, "mcp", "add", "bundledataproj", "--bundle", "data", "--apply", "--json")
	if code != 0 {
		t.Fatalf("mcp add --bundle data --apply --json exit %d: %s", code, out)
	}
	var payload struct {
		Bundle  string `json:"bundle"`
		Applied bool   `json:"applied"`
		Members []struct {
			Name    string `json:"name"`
			Wrote   bool   `json:"wrote"`
			Skipped string `json:"skipped"`
		} `json:"members"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, out)
	}
	if payload.Bundle != "data" || !payload.Applied {
		t.Errorf("payload = %+v", payload)
	}
	if len(payload.Members) != 2 {
		t.Fatalf("want 2 members, got %d", len(payload.Members))
	}
	for _, m := range payload.Members {
		if m.Wrote {
			t.Errorf("member %q wrote=true, want false (both data members need auth)", m.Name)
		}
		if m.Skipped == "" {
			t.Errorf("member %q has no skip reason", m.Name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".mcp.json")); err == nil {
		raw, _ := os.ReadFile(filepath.Join(dir, ".mcp.json"))
		if strings.Contains(string(raw), "supabase") || strings.Contains(string(raw), "sentry") {
			t.Fatalf("a member needing auth was written: %s", raw)
		}
	}
}

// Re-applying a bundle whose members are already wired is a no-op per
// member (never a silent replace), mirroring ensureMCPServer's own
// already-wired discipline.
func TestMCPBundleReapplyIsNoOpWithoutForce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mcpTestProject(t, "bundlereapplyproj")

	code, out := execVerb(t, "mcp", "add", "bundlereapplyproj", "--bundle", "web-app", "--apply")
	if code != 0 {
		t.Fatalf("first apply exit %d: %s", code, out)
	}
	code, out = execVerb(t, "mcp", "add", "bundlereapplyproj", "--bundle", "web-app", "--apply")
	if code != 0 {
		t.Fatalf("second apply exit %d: %s", code, out)
	}
	if !strings.Contains(out, "already wired") {
		t.Errorf("second apply doesn't report the already-wired members: %s", out)
	}
}
