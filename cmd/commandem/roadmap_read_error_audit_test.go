package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestAuditRoadmapReadFailuresAreUnavailableNotMissing(t *testing.T) {
	bad := roleFixture(t, "")
	healthy := t.TempDir()
	body := "name=\"healthy\"\n[[mission]]\nid=\"m-22222222\"\ntitle=\"readable fixture\"\nstatus=\"now\"\ndepends_on=[\"role-fixture@m-11111111\"]\n"
	if err := os.WriteFile(filepath.Join(healthy, registry.ManifestName), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "healthy", WorkingDir: healthy}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "ROADMAP.md"), []byte("# retained markdown fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, registry.ManifestName), []byte("[broken"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"roadmap", "role-fixture", "--json"}, {"roadmap", "--board", "--json"}, {"roadmap", "--json"}} {
		code, out, diag := roleVerb(t, args...)
		if code == 0 || !strings.Contains(out, `"source_errors"`) {
			t.Errorf("failed roadmap reads as successful absence: %v code=%d %s %s", args, code, out, diag)
		}
		if strings.Contains(out, "missing dependency: role-fixture") {
			t.Error("unreadable dependency was declared missing")
		}
		if len(args) > 2 && args[1] == "--board" && !strings.Contains(out, "readable fixture") {
			t.Error("readable Mission was discarded")
		}
	}
	response := httptest.NewRecorder()
	(&webServer{}).handleRoadmap(response, httptest.NewRequest(http.MethodGet, "/api/roadmap", nil))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"source_errors"`) {
		t.Error("HTTP roadmap turns unavailable sources into a successful empty view")
	}
	priorAllowlist := activeMCPAllowlist
	activeMCPAllowlist = nil
	defer func() { activeMCPAllowlist = priorAllowlist }()
	tool := mcpToolRoadmap(json.RawMessage(`{}`))
	if !strings.Contains(mcpResultText(tool), `"source_errors"`) {
		t.Error("MCP tool omits unavailable roadmap scope")
	}
	resource, _ := json.Marshal(mcpRoadmapRollupResource())
	if !strings.Contains(string(resource), `"source_errors"`) {
		t.Error("MCP resource omits unavailable roadmap scope")
	}
	if strings.Contains(response.Body.String(), bad) {
		t.Error("HTTP failure exposed host manifest path")
	}
	activeMCPAllowlist = mcpAllowlistFromFlags("", "healthy")
	tool = mcpToolRoadmap(json.RawMessage(`{}`))
	if strings.Contains(mcpResultText(tool), "source_errors") || strings.Contains(mcpResultText(tool), "role-fixture") {
		t.Error("scoped MCP error metadata leaks an excluded project")
	}
	activeMCPAllowlist = nil
	if cards, _, err := defaultPlanCollectors(time.Now()).roadmaps(); err == nil || len(cards) != 1 {
		t.Error("Plan loses roadmap failure or readable partial Mission")
	}
	if cards, err := defaultWeekCollectors(time.Now()).roadmapChecked(); err == nil || len(cards) != 1 {
		t.Error("Week loses roadmap failure or readable partial Mission")
	}
	// A measured local commit makes digest's real producer include this project.
	for _, args := range [][]string{{"init", "--quiet", bad}, {"-C", bad, "-c", "user.name=audit-fixture", "-c", "user.email=audit-fixture@users.noreply.github.com", "commit", "--quiet", "--allow-empty", "-m", "fixture"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git fixture: %v %s", err, out)
		}
	}
	_, out, diag := roleVerb(t, "digest", "--json")
	if !strings.Contains(out, `"roadmap_source_errors"`) {
		t.Errorf("digest loses roadmap read failure: %s %s", out, diag)
	}
}

func TestAuditRoadmapAbsentManifestKeepsMarkdownBridge(t *testing.T) {
	dir := roleFixture(t, "")
	if err := os.Remove(filepath.Join(dir, registry.ManifestName)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ROADMAP.md"), []byte("# existing owner markdown"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, diag := roleVerb(t, "roadmap", "role-fixture", "--json")
	if code != 0 || !strings.Contains(out, "existing owner markdown") || strings.Contains(out, "source_errors") {
		t.Fatalf("legitimate markdown bridge changed: %d %s %s", code, out, diag)
	}
}
