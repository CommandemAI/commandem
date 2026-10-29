// Pre-demo audit fix (2026-10-29): `op plan --theater <name>` and
// `recall --scope theater:<name>` counted an agent-workbench lane (a
// registered project tagged "agent-worktree", a COPY of its base
// project's manifest -- Campaigns included) as a SECOND member of the
// theater its base belongs to, while `roadmap --json`'s theater_progress
// (which already hides workbench lanes via a different, pre-existing
// path) correctly excluded it -- three surfaces disagreeing on the exact
// same registry state. This drives the REAL compiled binary over one base
// project plus its workbench-tagged lane copy and asserts all three
// surfaces now agree: the lane is a theater member nowhere.
package e2e

import (
	"encoding/json"
	"regexp"
	"testing"
)

func TestTheaterMembershipAgreesAcrossOpRecallAndRoadmap(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	campaignAndMission := "[[campaign]]\ntitle = \"Web Presence\"\ntheater = \"web-presence\"\n\n" +
		"[[mission]]\nid = \"m-00000001\"\ntitle = \"Ship the site\"\nstatus = \"now\"\ncampaign = \"Web Presence\"\n\n" +
		"[op]\nmissions = [\"m-00000001\"]\n"
	writeTheaterRepo(t, c, "tester-project", campaignAndMission)
	// The workbench lane: SAME Campaign/Mission content (exactly what
	// `commandem workbench new` produces -- a copy of the base manifest),
	// tagged "agent-worktree" like a real workbench registration.
	writeTheaterRepo(t, c, "tester-project-codex-card-baselines", "tags = [\"agent-worktree\"]\n\n"+campaignAndMission)

	// 1. op plan --theater web-presence --json: exactly one lane, for the
	// base project.
	out, stderr, code := c.run("op", "plan", "--theater", "web-presence", "--json")
	if code != 0 {
		t.Fatalf("op plan --theater web-presence: exit %d: %s", code, stderr)
	}
	var opEnv struct {
		Plan struct {
			Operation struct {
				Stages []struct {
					Lanes []struct {
						Project string `json:"project"`
					} `json:"lanes"`
				} `json:"stages"`
			} `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &opEnv); err != nil {
		t.Fatalf("decode op plan --json: %v\n%s", err, out)
	}
	var opProjects []string
	for _, s := range opEnv.Plan.Operation.Stages {
		for _, l := range s.Lanes {
			opProjects = append(opProjects, l.Project)
		}
	}
	if len(opProjects) != 1 || opProjects[0] != "tester-project" {
		t.Errorf("op plan --theater web-presence lanes = %v, want exactly [tester-project]", opProjects)
	}

	// 2. recall --scope theater:web-presence --json: the disclosed project
	// count in scope.reason must also say 1, never 2.
	out, stderr, code = c.run("recall", "web presence", "--scope", "theater:web-presence", "--json")
	if code != 0 {
		t.Fatalf("recall --scope theater:web-presence: exit %d: %s", code, stderr)
	}
	var recallEnv struct {
		Scope struct {
			Reason string `json:"reason"`
		} `json:"scope"`
	}
	if err := json.Unmarshal([]byte(out), &recallEnv); err != nil {
		t.Fatalf("decode recall --json: %v\n%s", err, out)
	}
	if !regexp.MustCompile(`\b1 project\(s\)`).MatchString(recallEnv.Scope.Reason) {
		t.Errorf("recall --scope theater:web-presence reason = %q, want it to disclose exactly 1 project (the workbench lane must be excluded)", recallEnv.Scope.Reason)
	}

	// 3. roadmap --json theater_progress: the existing, already-correct
	// surface -- pinned here so a future regression that widened IT
	// instead of narrowing the other two would also be caught.
	out, stderr, code = c.run("roadmap", "--json")
	if code != 0 {
		t.Fatalf("roadmap --json: exit %d: %s", code, stderr)
	}
	var roadmapEnv struct {
		TheaterProgress []theaterProgressRow `json:"theater_progress"`
	}
	if err := json.Unmarshal([]byte(out), &roadmapEnv); err != nil {
		t.Fatalf("decode roadmap --json: %v\n%s", err, out)
	}
	var web *theaterProgressRow
	for i := range roadmapEnv.TheaterProgress {
		if roadmapEnv.TheaterProgress[i].Theater == "web-presence" {
			web = &roadmapEnv.TheaterProgress[i]
		}
	}
	if web == nil {
		t.Fatalf("roadmap --json theater_progress missing a web-presence row: %+v", roadmapEnv.TheaterProgress)
	}
	if len(web.Projects) != 1 || web.Projects[0] != "tester-project" {
		t.Errorf("roadmap --json theater_progress web-presence.projects = %v, want exactly [tester-project]", web.Projects)
	}

	// All three surfaces must agree: exactly one member, the base project.
	if len(opProjects) != len(web.Projects) {
		t.Errorf("op plan (%d) and roadmap (%d) disagree on web-presence's member count", len(opProjects), len(web.Projects))
	}
}
