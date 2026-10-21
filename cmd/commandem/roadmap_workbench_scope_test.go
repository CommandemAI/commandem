package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/CommandemAI/commandem/internal/workspace"
)

const roadmapScopeBase = "scope-base"
const roadmapScopeOrdinary = "scope-base-feature"
const roadmapScopeTagged = "scope-tagged"
const roadmapScopeLegacy = "scope-legacy"

// Two ordinary projects and two lane detection mechanisms carry deliberately
// unequal roadmaps. Reused durable IDs model inherited workbench manifests.
func roadmapWorkbenchScopeFixture(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "CFFIXED_USER_HOME"} {
		t.Setenv(key, home)
	}
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	for _, key := range []string{"POLARIS_HOME", "COMMANDEM_WORKSPACE", "COMMANDEM_ALL_WORKSPACES", "COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Setenv(key, "")
	}
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_LANG", "en")
	withMCPAllowlist(t, nil)
	for _, item := range []struct {
		name, parent string
		tags         []string
		statuses     []string
	}{
		{roadmapScopeBase, "projects", nil, []string{"done", "now"}},
		{roadmapScopeOrdinary, "projects", nil, []string{"now"}},
		{roadmapScopeTagged, "projects", []string{workbench.Tag}, []string{"done", "now", "next"}},
		{roadmapScopeLegacy, "worktrees", nil, []string{"done", "next"}},
	} {
		dir := filepath.Join(home, item.parent, item.name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		var body strings.Builder
		fmt.Fprintf(&body, "name = %q\nforge = \"none\"\n", item.name)
		fmt.Fprintf(&body, "[[campaign]]\nid = \"c-1234abcd\"\ntitle = %q\nstatus = \"now\"\n", item.name+" campaign")
		for i, status := range item.statuses {
			fmt.Fprintf(&body, "[[mission]]\nid = \"m-%08x\"\ntitle = %q\nstatus = %q\ncampaign = %q\n", i+1, item.name+" mission "+fmt.Sprint(i+1), status, item.name+" campaign")
		}
		manifest := filepath.Join(dir, registry.ManifestName)
		before := []byte(body.String())
		if err := os.WriteFile(manifest, before, 0600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			after, err := os.ReadFile(manifest)
			if err != nil || !bytes.Equal(before, after) {
				t.Errorf("read changed fixture manifest %s: %v", item.name, err)
			}
		})
		if _, err := registry.Register(registry.ProjectConfig{Name: item.name, WorkingDir: dir, Tags: item.tags}); err != nil {
			t.Fatal(err)
		}
	}
}

type roadmapScopePayload struct {
	Hidden   *int `json:"hidden_workbenches"`
	Projects []struct {
		Project string `json:"project"`
		Name    string `json:"name"`
	} `json:"projects"`
	Missions     []struct{ Project string } `json:"missions"`
	Campaigns    []struct{ Project string } `json:"campaigns"`
	Done         int                        `json:"missions_done"`
	Total        int                        `json:"missions_total"`
	Active       int                        `json:"active"`
	MCPDone      int                        `json:"done"`
	MCPTotal     int                        `json:"total"`
	DigestDone   int                        `json:"roadmap_missions_done"`
	DigestTotal  int                        `json:"roadmap_missions_total"`
	DigestActive int                        `json:"roadmap_active"`
}

func requireRoadmapScopePayload(t *testing.T, raw, mode string, names []string, hidden, done, total, active int) {
	t.Helper()
	var p roadmapScopePayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatalf("invalid aggregate JSON: %v %q", err, raw)
	}
	var got []string
	if mode == "board" || mode == "api" {
		counts := map[string]int{}
		for _, m := range p.Missions {
			counts[m.Project]++
		}
		for name := range counts {
			got = append(got, name)
		}
		if len(p.Missions) != total || len(p.Campaigns) != len(names) {
			t.Fatalf("visible board counts: missions=%d campaigns=%d, want %d/%d; body=%s", len(p.Missions), len(p.Campaigns), total, len(names), raw)
		}
		for _, c := range p.Campaigns {
			if counts[c.Project] == 0 {
				t.Fatalf("hidden or unrelated campaign escaped board filtering: %+v", c)
			}
		}
	} else {
		for _, row := range p.Projects {
			name := row.Project
			if mode == "digest" {
				name = row.Name
			}
			got = append(got, name)
		}
	}
	want := append([]string(nil), names...)
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("visible projects=%v, want %v; body=%s", got, want, raw)
	}
	if p.Hidden == nil || *p.Hidden != hidden {
		t.Fatalf("hidden_workbenches=%v, want explicit %d; body=%s", p.Hidden, hidden, raw)
	}
	if mode == "board" {
		return
	}
	actualDone, actualTotal, actualActive := p.Done, p.Total, p.Active
	if mode == "mcp" {
		actualDone, actualTotal = p.MCPDone, p.MCPTotal
	} else if mode == "digest" {
		actualDone, actualTotal, actualActive = p.DigestDone, p.DigestTotal, p.DigestActive
	}
	if actualDone != done || actualTotal != total || actualActive != active {
		t.Fatalf("visible done/total/active=%d/%d/%d, want %d/%d/%d; body=%s", actualDone, actualTotal, actualActive, done, total, active, raw)
	}
}

func requireRoadmapHiddenNotice(t *testing.T, text string, count int) {
	t.Helper()
	line := regexp.MustCompile(fmt.Sprintf(`(?i)(\b%d\b[^\n]*workbench|workbench[^\n]*\b%d\b)`, count, count))
	if !line.MatchString(text) || !strings.Contains(text, "--include-workbenches") {
		t.Fatalf("hidden-lane notice must disclose count %d and opt-in: %q", count, text)
	}
}

func TestRoadmapWorkbenchMCPSchema(t *testing.T) {
	roadmapWorkbenchScopeFixture(t)
	for _, def := range mcpToolDefinitions() {
		if def.Name != "commandem_roadmap" {
			continue
		}
		schema, ok := def.InputSchema.(map[string]any)
		if !ok {
			t.Fatalf("roadmap MCP schema is not an object: %#v", def.InputSchema)
		}
		properties, ok := schema["properties"].(map[string]any)
		if !ok {
			t.Fatalf("roadmap MCP schema lacks properties: %#v", def.InputSchema)
		}
		flag, ok := properties["include_workbenches"].(map[string]any)
		if !ok || flag["type"] != "boolean" {
			t.Fatalf("roadmap MCP schema must declare include_workbenches boolean: %#v", properties)
		}
		return
	}
	t.Fatal("roadmap MCP tool is missing")
}

func TestRoadmapWorkbenchFlagParity(t *testing.T) {
	roadmapWorkbenchScopeFixture(t)
	root := newRootCmd()
	for _, verb := range []string{"roadmap", "digest"} {
		t.Run(verb, func(t *testing.T) {
			cmd, _, err := root.Find([]string{verb})
			if err != nil || cmd == nil {
				t.Fatalf("find %s: %v", verb, err)
			}
			f := cmd.Flags().Lookup("include-workbenches")
			if f == nil || f.Value.Type() != "bool" || f.DefValue != "false" || f.Hidden || f.Usage == "" {
				t.Fatalf("%s must expose optional include-workbenches bool: %#v", verb, f)
			}
		})
	}
}

func TestRoadmapWorkbenchScopes(t *testing.T) {
	for _, mode := range []string{"board", "rollup", "digest"} {
		for _, include := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/include_%t", mode, include), func(t *testing.T) {
				roadmapWorkbenchScopeFixture(t)
				args := []string{"roadmap", "--json"}
				if mode == "board" {
					args = append(args, "--board")
				}
				if mode == "digest" {
					args = []string{"digest", "--json", "--period", "7d"}
				}
				if include {
					args = append(args, "--include-workbenches")
				}
				code, out, diag := roleVerb(t, args...)
				if code != 0 {
					t.Fatalf("aggregate exit=%d stdout=%q stderr=%q", code, out, diag)
				}
				names, hidden, done, total, active := []string{roadmapScopeBase, roadmapScopeOrdinary}, 2, 1, 3, 2
				if include {
					names, hidden, done, total, active = []string{roadmapScopeBase, roadmapScopeOrdinary, roadmapScopeTagged, roadmapScopeLegacy}, 0, 3, 8, 3
				}
				requireRoadmapScopePayload(t, out, mode, names, hidden, done, total, active)
				if !include {
					requireRoadmapHiddenNotice(t, diag, 2)
				}
			})
		}
	}
}

func TestRoadmapWorkbenchHumanNoticesAndExplicitLane(t *testing.T) {
	for _, mode := range []string{"board", "rollup", "digest"} {
		t.Run(mode, func(t *testing.T) {
			roadmapWorkbenchScopeFixture(t)
			args := []string{"roadmap"}
			if mode == "board" {
				args = append(args, "--board")
			}
			if mode == "digest" {
				args = []string{"digest", "--period", "7d"}
			}
			code, out, diag := roleVerb(t, args...)
			if code != 0 {
				t.Fatalf("human aggregate exit=%d stdout=%q stderr=%q", code, out, diag)
			}
			requireRoadmapHiddenNotice(t, out, 2)
			if strings.Contains(out, roadmapScopeTagged) || strings.Contains(out, roadmapScopeLegacy) {
				t.Fatalf("hidden lane leaked into human output: %s", out)
			}
		})
	}
	t.Run("explicit_lane", func(t *testing.T) {
		roadmapWorkbenchScopeFixture(t)
		code, out, diag := roleVerb(t, "roadmap", roadmapScopeTagged, "--json")
		var p struct {
			Project  string
			Missions []json.RawMessage
		}
		if err := json.Unmarshal([]byte(out), &p); code != 0 || err != nil || p.Project != roadmapScopeTagged || len(p.Missions) != 3 {
			t.Fatalf("explicit lane must remain reachable: exit=%d decode=%v body=%s stderr=%s", code, err, out, diag)
		}
	})
}

func TestRoadmapWorkbenchWorkspaceCounts(t *testing.T) {
	for _, mode := range []string{"board", "rollup"} {
		t.Run(mode, func(t *testing.T) {
			roadmapWorkbenchScopeFixture(t)
			if err := workspace.Create(workspace.Workspace{Name: "scope-only", Projects: []string{roadmapScopeBase, roadmapScopeTagged}}); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_WORKSPACE", "scope-only")
			args := []string{"roadmap", "--json"}
			if mode == "board" {
				args = append(args, "--board")
			}
			code, out, diag := roleVerb(t, args...)
			if code != 0 {
				t.Fatalf("workspace aggregate exit=%d body=%s stderr=%s", code, out, diag)
			}
			requireRoadmapScopePayload(t, out, mode, []string{roadmapScopeBase}, 1, 1, 2, 1)
			requireRoadmapHiddenNotice(t, diag, 1)
		})
	}
}

func TestRoadmapWorkbenchAPIAndMCP(t *testing.T) {
	for _, include := range []bool{false, true} {
		t.Run(fmt.Sprintf("api/include_%t", include), func(t *testing.T) {
			roadmapWorkbenchScopeFixture(t)
			path := "/api/roadmap"
			if include {
				path += "?include_workbenches=true"
			}
			w := webReq(t, newTestWebServer(t), http.MethodGet, path, "test-web-token", "")
			if w.Code != http.StatusOK {
				t.Fatalf("API status=%d body=%s", w.Code, w.Body.String())
			}
			names, hidden, done, total, active := []string{roadmapScopeBase, roadmapScopeOrdinary}, 2, 1, 3, 2
			if include {
				names, hidden, done, total, active = []string{roadmapScopeBase, roadmapScopeOrdinary, roadmapScopeTagged, roadmapScopeLegacy}, 0, 3, 8, 3
			}
			requireRoadmapScopePayload(t, w.Body.String(), "api", names, hidden, done, total, active)
		})
	}
	for _, scoped := range []bool{false, true} {
		for _, include := range []bool{false, true} {
			t.Run(fmt.Sprintf("mcp/scoped_%t/include_%t", scoped, include), func(t *testing.T) {
				roadmapWorkbenchScopeFixture(t)
				if scoped {
					withMCPAllowlist(t, mcpAllowlistFromFlags("roadmap", roadmapScopeBase+","+roadmapScopeTagged))
				}
				result := mcpToolRoadmap(json.RawMessage(fmt.Sprintf(`{"include_workbenches":%t}`, include)))
				if result.IsError || len(result.Content) != 1 {
					t.Fatalf("MCP roadmap error: %+v", result)
				}
				names, hidden, done, total, active := []string{roadmapScopeBase, roadmapScopeOrdinary}, 2, 1, 3, 2
				if include {
					names, hidden, done, total, active = []string{roadmapScopeBase, roadmapScopeOrdinary, roadmapScopeTagged, roadmapScopeLegacy}, 0, 3, 8, 3
				}
				if scoped {
					names, hidden, done, total, active = []string{roadmapScopeBase}, 1, 1, 2, 1
					if include {
						names, hidden, done, total, active = []string{roadmapScopeBase, roadmapScopeTagged}, 0, 2, 5, 2
					}
				}
				requireRoadmapScopePayload(t, result.Content[0].Text, "mcp", names, hidden, done, total, active)
			})
		}
	}
	t.Run("mcp_resource_default", func(t *testing.T) {
		roadmapWorkbenchScopeFixture(t)
		withMCPAllowlist(t, mcpAllowlistFromFlags("roadmap", roadmapScopeBase+","+roadmapScopeTagged))
		body, err := json.Marshal(mcpRoadmapRollupResource())
		if err != nil {
			t.Fatal(err)
		}
		requireRoadmapScopePayload(t, string(body), "mcp", []string{roadmapScopeBase}, 1, 1, 2, 1)
	})
	t.Run("mcp_explicit_lane_and_denial", func(t *testing.T) {
		roadmapWorkbenchScopeFixture(t)
		withMCPAllowlist(t, mcpAllowlistFromFlags("roadmap", roadmapScopeBase+","+roadmapScopeTagged))
		project, rpcErr := mcpProjectRoadmapResource(roadmapScopeTagged)
		if rpcErr != nil {
			t.Fatalf("explicit permitted lane refused: %+v", rpcErr)
		}
		body, err := json.Marshal(project)
		var p struct {
			Project  string
			Missions []json.RawMessage
		}
		if err != nil || json.Unmarshal(body, &p) != nil || p.Project != roadmapScopeTagged || len(p.Missions) != 3 {
			t.Fatalf("explicit lane resource lost roadmap: %s err=%v", body, err)
		}
		if _, denied := mcpProjectRoadmapResource(roadmapScopeLegacy); denied == nil {
			t.Fatal("workbench opt-in bypassed explicit project allowlist")
		}
		denied := mcpToolRoadmap(json.RawMessage(`{"project":"scope-legacy","include_workbenches":true}`))
		if !denied.IsError {
			t.Fatal("MCP include_workbenches widened the project allowlist")
		}
	})
	t.Run("mcp_explicit_lane_tool", func(t *testing.T) {
		roadmapWorkbenchScopeFixture(t)
		withMCPAllowlist(t, mcpAllowlistFromFlags("roadmap", roadmapScopeBase+","+roadmapScopeTagged))
		result := mcpToolRoadmap(json.RawMessage(`{"project":"scope-tagged"}`))
		if result.IsError || len(result.Content) != 1 {
			t.Fatalf("explicit lane tool refused: %+v", result)
		}
		requireRoadmapScopePayload(t, result.Content[0].Text, "mcp", []string{roadmapScopeTagged}, 0, 1, 3, 1)
	})
}

func TestRoadmapWorkbenchInternalDigest(t *testing.T) {
	roadmapWorkbenchScopeFixture(t)
	configs, err := registry.Load()
	if err != nil || len(configs) != 4 {
		t.Fatalf("invalid four-project digest fixture: %v, %v", configs, err)
	}
	// This independent digest path emits only projects with recent commits.
	// Real local commits make its exclusion observable instead of an empty
	// response passing for every possible implementation.
	var gitEnv []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			gitEnv = append(gitEnv, entry)
		}
	}
	gitEnv = append(gitEnv, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	for _, config := range configs {
		for _, args := range [][]string{
			{"init", "-q", "-b", "main"},
			{"config", "user.name", "fixture"},
			{"config", "user.email", "fixture@users.noreply.github.com"},
			{"config", "commit.gpgsign", "false"},
			{"add", registry.ManifestName},
			{"commit", "-qm", "fixture"},
		} {
			argv := append([]string{"-C", config.WorkingDir, "-c", "core.hooksPath=" + os.DevNull}, args...)
			cmd := exec.Command("git", argv...)
			cmd.Env = gitEnv
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("private digest git fixture %v: %v %s", args, err, output)
			}
		}
	}
	t.Run("delivery_control", func(t *testing.T) {
		since, err := parsePeriod("7d")
		if err != nil {
			t.Fatal(err)
		}
		for _, config := range configs {
			if commits, _, _, _, _ := gitDigest(config.WorkingDir, since); commits != 1 {
				t.Fatalf("recent-commit treatment missing for %s: commits=%d", config.Name, commits)
			}
		}
	})
	t.Run("default_scope", func(t *testing.T) {
		var p struct {
			Hidden   *int `json:"hidden_workbenches"`
			Projects []struct {
				Name    string
				Commits int
			}
		}
		body := gatherDigestJSON("7d")
		if err := json.Unmarshal(body, &p); err != nil {
			t.Fatalf("internal digest JSON: %v %s", err, body)
		}
		var names []string
		for _, project := range p.Projects {
			if project.Commits != 1 {
				t.Fatalf("internal digest lost recent work: %+v", project)
			}
			names = append(names, project.Name)
		}
		sort.Strings(names)
		if !reflect.DeepEqual(names, []string{roadmapScopeBase, roadmapScopeOrdinary}) {
			t.Fatalf("internal digest must hide both lanes while retaining recent ordinary work: %s", body)
		}
		if p.Hidden == nil || *p.Hidden != 2 {
			t.Fatalf("internal digest hidden count must be 2: %s", body)
		}
	})
}
