package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Use on-disk registry declarations and actual manifests, without creating
// real workbenches or running git/provider/setup commands. The untagged lane
// has the migration layout; the ordinary dashed project must stay visible.
func newRoadmapWorkbenchCLI(t *testing.T) (*cli, []string) {
	t.Helper()
	c := newCLI(t)
	support := filepath.Join(c.home, "support")
	for _, item := range []struct {
		name, parent string
		tagged       bool
		statuses     []string
	}{
		{"scope-base", "projects", false, []string{"done", "now"}},
		{"scope-base-feature", "projects", false, []string{"now"}},
		{"scope-tagged", "projects", true, []string{"done", "now", "next"}},
		{"scope-legacy", "worktrees", false, []string{"done", "next"}},
	} {
		dir := filepath.Join(c.home, item.parent, item.name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		var body strings.Builder
		fmt.Fprintf(&body, "name = %q\nforge = \"none\"\n", item.name)
		fmt.Fprintf(&body, "[[campaign]]\nid = \"c-1234abcd\"\ntitle = %q\nstatus = \"now\"\n", item.name+" campaign")
		for i, status := range item.statuses {
			fmt.Fprintf(&body, "[[mission]]\nid = \"m-%08x\"\ntitle = %q\nstatus = %q\ncampaign = %q\n", i+1, item.name+" mission "+fmt.Sprint(i+1), status, item.name+" campaign")
		}
		manifest, before := filepath.Join(dir, "commandem.toml"), []byte(body.String())
		if err := os.WriteFile(manifest, before, 0600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			after, err := os.ReadFile(manifest)
			if err != nil || !bytes.Equal(before, after) {
				t.Errorf("aggregate read changed fixture manifest %s: %v", item.name, err)
			}
		})
		registryPath := filepath.Join(support, "projects", item.name+".toml")
		if err := os.MkdirAll(filepath.Dir(registryPath), 0700); err != nil {
			t.Fatal(err)
		}
		decl := fmt.Sprintf("name = %q\nworking_dir = %q\nforge = \"none\"\n", item.name, dir)
		if item.tagged {
			decl += "tags = [\"agent-worktree\"]\n"
		}
		if err := os.WriteFile(registryPath, []byte(decl), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return c, []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "COMMANDEM_LANG=en"}
}

func requireRoadmapWorkbenchCLI(t *testing.T, out, mode string, include bool) {
	t.Helper()
	var p struct {
		Hidden   *int `json:"hidden_workbenches"`
		Projects []struct {
			Project string
			Name    string
		} `json:"projects"`
		Missions     []struct{ Project string } `json:"missions"`
		Campaigns    []struct{ Project string } `json:"campaigns"`
		Done         int                        `json:"missions_done"`
		Total        int                        `json:"missions_total"`
		Active       int                        `json:"active"`
		DigestDone   int                        `json:"roadmap_missions_done"`
		DigestTotal  int                        `json:"roadmap_missions_total"`
		DigestActive int                        `json:"roadmap_active"`
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("invalid aggregate JSON: %v %s", err, out)
	}
	names, hidden, done, total, active := []string{"scope-base", "scope-base-feature"}, 2, 1, 3, 2
	if include {
		names, hidden, done, total, active = []string{"scope-base", "scope-base-feature", "scope-tagged", "scope-legacy"}, 0, 3, 8, 3
	}
	var got []string
	if mode == "board" {
		projects := map[string]bool{}
		for _, m := range p.Missions {
			projects[m.Project] = true
		}
		for name := range projects {
			got = append(got, name)
		}
		if len(p.Missions) != total || len(p.Campaigns) != len(names) {
			t.Fatalf("board has %d Missions/%d campaigns, want %d/%d; body=%s", len(p.Missions), len(p.Campaigns), total, len(names), out)
		}
		for _, c := range p.Campaigns {
			if !projects[c.Project] {
				t.Fatalf("hidden/unrelated campaign leaked: %+v", c)
			}
		}
	} else {
		for _, project := range p.Projects {
			name := project.Project
			if mode == "digest" {
				name = project.Name
			}
			got = append(got, name)
		}
		if mode == "digest" {
			p.Done, p.Total, p.Active = p.DigestDone, p.DigestTotal, p.DigestActive
		}
		if p.Done != done || p.Total != total || p.Active != active {
			t.Fatalf("visible done/total/active=%d/%d/%d, want %d/%d/%d; body=%s", p.Done, p.Total, p.Active, done, total, active, out)
		}
	}
	sort.Strings(got)
	sort.Strings(names)
	if !reflect.DeepEqual(got, names) {
		t.Fatalf("visible projects=%v, want %v; body=%s", got, names, out)
	}
	if p.Hidden == nil || *p.Hidden != hidden {
		t.Fatalf("hidden_workbenches=%v, want %d; body=%s", p.Hidden, hidden, out)
	}
}

func TestRoadmapWorkbenchScopes(t *testing.T) {
	for _, mode := range []string{"board", "rollup", "digest"} {
		for _, include := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/include_%t", mode, include), func(t *testing.T) {
				c, env := newRoadmapWorkbenchCLI(t)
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
				out, diag, code := c.runEnv(env, args...)
				if code != 0 {
					t.Fatalf("aggregate exit=%d stdout=%q stderr=%q", code, out, diag)
				}
				requireRoadmapWorkbenchCLI(t, out, mode, include)
				if !include && (!regexp.MustCompile(`(?i)(\b2\b[^\n]*workbench|workbench[^\n]*\b2\b)`).MatchString(diag) || !strings.Contains(diag, "--include-workbenches")) {
					t.Fatalf("JSON diagnostic must disclose exactly the hidden scope and opt-in: %q", diag)
				}
			})
		}
	}
	t.Run("explicit_lane", func(t *testing.T) {
		c, env := newRoadmapWorkbenchCLI(t)
		out, diag, code := c.runEnv(env, "roadmap", "scope-tagged", "--json")
		var p struct {
			Project  string
			Missions []json.RawMessage
		}
		if err := json.Unmarshal([]byte(out), &p); code != 0 || err != nil || p.Project != "scope-tagged" || len(p.Missions) != 3 {
			t.Fatalf("explicit lane no longer readable: exit=%d decode=%v body=%s stderr=%s", code, err, out, diag)
		}
	})
	for _, mode := range []string{"board", "rollup", "digest"} {
		t.Run("human/"+mode, func(t *testing.T) {
			c, env := newRoadmapWorkbenchCLI(t)
			args := []string{"roadmap"}
			if mode == "board" {
				args = append(args, "--board")
			}
			if mode == "digest" {
				args = []string{"digest", "--period", "7d"}
			}
			out, diag, code := c.runEnv(env, args...)
			if code != 0 || !regexp.MustCompile(`(?i)(\b2\b[^\n]*workbench|workbench[^\n]*\b2\b)`).MatchString(out) || !strings.Contains(out, "--include-workbenches") || strings.Contains(out, "scope-tagged") || strings.Contains(out, "scope-legacy") {
				t.Fatalf("human aggregate must hide lanes and disclose opt-in: exit=%d stdout=%q stderr=%q", code, out, diag)
			}
		})
	}
}
