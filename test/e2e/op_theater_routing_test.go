package e2e

// TestTheaterRoutingAcrossRolesAndOpPlan is theater synergy #5's e2e case
// (orchestration/evidence/theater-synergies-20261029/DESIGN.md section 5):
// it drives the REAL compiled binary through the whole new surface --
// `roles set --theater` writing the global [roles.theater.<name>] table,
// `roles <pattern>` auto-deriving and disclosing it ("theater:<name>"),
// and `op plan --json` threading the same Mission's theater onto its Lane
// and routing projection, UNSCOPED (no --theater flag on the plan itself).
import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTheaterRoutingAcrossRolesAndOpPlan(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	repo := filepath.Join(c.home, "Code", "theater-routing-e2e")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(repo, "commandem.toml"),
		"name = \"theater-routing-e2e\"\n\n"+
			"[op]\nmissions = [\"m-0000000a\"]\n\n"+
			"[[campaign]]\ntitle = \"Web presence\"\ntheater = \"web-presence\"\n\n"+
			"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship the landing page\"\nstatus = \"now\"\ncampaign = \"Web presence\"\n")
	writeF(t, filepath.Join(repo, "README.md"), "scratch theater-routing e2e repo\n")
	for _, a := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", repo); code != 0 {
		t.Fatalf("add: exit %d: %s", code, stderr)
	}

	// Write the global theater role binding.
	if _, stderr, code := c.run("roles", "set", "worker", "codex/gpt-5", "--theater", "web-presence"); code != 0 {
		t.Fatalf("roles set --theater: exit %d: %s", code, stderr)
	}

	// `roles <project>` auto-derives the project's one declared theater
	// and discloses it as the winning source.
	out, stderr, code := c.run("roles", "theater-routing-e2e", "--json")
	if code != 0 {
		t.Fatalf("roles: exit %d: %s", code, stderr)
	}
	var rolesEnv struct {
		Theater string `json:"theater"`
		Roles   []struct {
			Role   string `json:"role"`
			Agent  string `json:"agent"`
			Model  string `json:"model"`
			Source string `json:"source"`
		} `json:"roles"`
	}
	if err := json.Unmarshal([]byte(out), &rolesEnv); err != nil {
		t.Fatalf("decode roles: %v\n%s", err, out)
	}
	if rolesEnv.Theater != "web-presence" {
		t.Fatalf("roles theater = %q, want web-presence", rolesEnv.Theater)
	}
	var workerSource string
	for _, row := range rolesEnv.Roles {
		if row.Role == "worker" {
			workerSource = row.Source
			if row.Agent != "codex" || row.Model != "gpt-5" {
				t.Fatalf("worker binding = %+v, want codex/gpt-5", row)
			}
		}
	}
	if workerSource != "theater:web-presence" {
		t.Fatalf("worker source = %q, want theater:web-presence", workerSource)
	}

	// `op plan --json`, UNSCOPED (no --theater flag), still threads the
	// Mission's own Campaign theater onto its Lane and the routing
	// projection -- the same binding `roles` just disclosed is what `op
	// start --execute` would route this lane through.
	out, stderr, code = c.run("op", "plan", "--json")
	if code != 0 {
		t.Fatalf("op plan: exit %d: %s", code, stderr)
	}
	var planEnv struct {
		Plan struct {
			Operation struct {
				Stages []struct {
					Lanes []struct {
						Project string `json:"project"`
						Theater string `json:"theater"`
					} `json:"lanes"`
				} `json:"stages"`
			} `json:"operation"`
			Routing []struct {
				MissionRef string `json:"mission_ref"`
				Theater    string `json:"theater"`
			} `json:"routing"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planEnv); err != nil {
		t.Fatalf("decode op plan: %v\n%s", err, out)
	}
	foundLane := false
	for _, s := range planEnv.Plan.Operation.Stages {
		for _, l := range s.Lanes {
			if l.Project == "theater-routing-e2e" {
				foundLane = true
				if l.Theater != "web-presence" {
					t.Fatalf("lane theater = %q, want web-presence", l.Theater)
				}
			}
		}
	}
	if !foundLane {
		t.Fatalf("op plan did not include the eligible Mission: %s", out)
	}
	foundRoute := false
	for _, r := range planEnv.Plan.Routing {
		if r.MissionRef == "theater-routing-e2e@m-0000000a" {
			foundRoute = true
			if r.Theater != "web-presence" {
				t.Fatalf("routing projection theater = %q, want web-presence", r.Theater)
			}
		}
	}
	if !foundRoute {
		t.Fatalf("op plan routing projection missing the Mission: %s", out)
	}
}
