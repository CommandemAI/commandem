// Mission m-fed79cd3: neither AgentRun nor Receipt carried a link to the
// roadmap Mission a run belonged to. These blackbox cases drive `enqueue
// --mission` against the real shipped binary: the happy path (a valid
// <project>@m-xxxxxxxx reference lands on the queued run's mission_ref) and
// the refusal of a dangling/unknown Mission id (never silently dropped).
package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// missionIDFromRoadmap reads back the durable id `roadmap --add` assigned,
// via the real `commandem roadmap <project> --json` -- the same surface a
// human would read it from.
func missionIDFromRoadmap(t *testing.T, c *cli, project string) string {
	t.Helper()
	out, stderr, code := c.run("roadmap", project, "--json")
	if code != 0 {
		t.Fatalf("roadmap --json exit %d: %s", code, stderr)
	}
	var decoded struct {
		Missions []struct {
			ID string `json:"id"`
		} `json:"missions"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode roadmap --json: %v\n%s", err, out)
	}
	if len(decoded.Missions) == 0 || decoded.Missions[0].ID == "" {
		t.Fatalf("roadmap --add did not assign a durable Mission id: %s", out)
	}
	return decoded.Missions[0].ID
}

// TestEnqueueMissionFlagHappyPath proves --mission attaches a validated,
// canonical Mission reference to the queued AgentRun (visible on `queue
// --json`'s mission_ref field) rather than being accepted and silently
// dropped.
func TestEnqueueMissionFlagHappyPath(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	if _, stderr, code := c.run("roadmap", "alpha", "--add", "Ship the thing", "--status", "now"); code != 0 {
		t.Fatalf("roadmap --add exit %d: %s", code, stderr)
	}
	missionID := missionIDFromRoadmap(t, c, "alpha")
	ref := "alpha@" + missionID

	out, stderr, code := c.run("enqueue", "alpha", "do the mission's work", "--mission", ref, "--force")
	if code != 0 || !strings.Contains(out, "queued") {
		t.Fatalf("enqueue --mission exit %d out=%q err=%q", code, out, stderr)
	}

	qOut, qErr, qCode := c.run("queue", "--json")
	if qCode != 0 {
		t.Fatalf("queue --json exit %d: %s", qCode, qErr)
	}
	var queue struct {
		Runs []struct {
			Project    string `json:"project"`
			MissionRef string `json:"mission_ref"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(qOut), &queue); err != nil {
		t.Fatalf("decode queue --json: %v\n%s", err, qOut)
	}
	found := false
	for _, r := range queue.Runs {
		if r.Project == "alpha" {
			found = true
			if r.MissionRef != ref {
				t.Errorf("queued run mission_ref = %q, want %q", r.MissionRef, ref)
			}
		}
	}
	if !found {
		t.Fatalf("queue --json did not list the staged alpha run:\n%s", qOut)
	}
}

// TestEnqueueMissionFlagRefusesDanglingMission proves an unknown/dangling
// Mission id is refused outright (non-zero exit, nothing queued) instead of
// being accepted and silently losing the link.
func TestEnqueueMissionFlagRefusesDanglingMission(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	if _, stderr, code := c.run("roadmap", "alpha", "--add", "Ship the thing", "--status", "now"); code != 0 {
		t.Fatalf("roadmap --add exit %d: %s", code, stderr)
	}

	out, stderr, code := c.run("enqueue", "alpha", "do the mission's work",
		"--mission", "alpha@m-ffffffff", "--force")
	if code == 0 {
		t.Fatalf("enqueue --mission with a dangling Mission id should be refused; got exit 0, out=%q", out)
	}
	if !strings.Contains(stderr, "does not resolve") {
		t.Errorf("stderr should name the dangling-Mission refusal, got: %s", stderr)
	}

	qOut, _, qCode := c.run("queue", "--json")
	if qCode != 0 {
		t.Fatalf("queue --json exit %d", qCode)
	}
	if strings.Contains(qOut, "do the mission's work") {
		t.Errorf("a refused --mission enqueue must not have queued anything:\n%s", qOut)
	}
}

func TestMissionTicketStampUsesAuthoredOrderInBothLayouts(t *testing.T) {
	for _, layout := range []string{"inline", "split"} {
		t.Run(layout, func(t *testing.T) {
			home := t.TempDir()
			work := newHookRepo(t, home, "stampproj", stampManifest)
			if layout == "split" {
				seedSplitHookRoadmap(t, home, work)
			}
			installTicketStamp(t, work)
			commitFile(t, home, work, "revision.go", "package main\n", "fix: authored binding")
			msg := lastMessage(t, home, work)
			if !strings.Contains(msg, "Ticket: ") || !strings.Contains(msg, "#12") || strings.Contains(msg, "#99") {
				t.Fatalf("wrong ticket stamp for %s: %s", layout, msg)
			}
		})
	}
}
