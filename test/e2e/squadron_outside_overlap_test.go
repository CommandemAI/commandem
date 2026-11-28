package e2e

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A workbench lane that is not on the squadron edits the same file as a member:
// show must flag it as an outside lane, with a reason a person can read. The
// disjoint third workbench is the control.
func TestSquadronShowFlagsOutsideLaneOverlap(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	var dirs [3]string
	for i := range dirs {
		out, e, code := c.run("workbench", "take", "claude", "alpha")
		if code != 0 {
			t.Fatalf("take %d: %d %s", i, code, e)
		}
		dirs[i] = strings.TrimSpace(out)
	}
	// The squadron is created after the takes: a workbench taken while a squadron
	// is open enrolls into it (enroll at dispatch), which would make the outside
	// lane a member.
	id := squadronNew(t, c, "alpha")
	touch := func(dir, file string) {
		writeF(t, filepath.Join(dir, file), "package main\n// "+file+"\n")
		for _, a := range [][]string{{"add", "-A"}, {"-c", "user.email=t@e.com", "-c", "user.name=t", "commit", "-qm", "work " + file}} {
			if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", a, err, out)
			}
		}
	}
	touch(dirs[0], "shared.go")
	touch(dirs[1], "shared.go") // never joins the squadron
	touch(dirs[2], "disjoint.go")
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "one", "--dir", dirs[0], "--task", "t"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	out, e, code := c.run("squadron", "show", id, "--json")
	if code != 0 {
		t.Fatalf("show: %d %s", code, e)
	}
	var r struct {
		Squadron struct {
			Overlaps []struct {
				Members   []string `json:"members"`
				Paths     []string `json:"paths"`
				OtherKind string   `json:"other_kind"`
				OtherLane string   `json:"other_lane"`
				Reason    string   `json:"reason"`
			} `json:"overlaps"`
			Summary struct {
				Overlaps int `json:"overlaps"`
			} `json:"summary"`
		} `json:"squadron"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	ov := r.Squadron.Overlaps
	if len(ov) != 1 || r.Squadron.Summary.Overlaps != 1 {
		t.Fatalf("one outside collision, the disjoint lane none: %+v", ov)
	}
	if ov[0].OtherKind != "outside_lane" || !strings.HasPrefix(ov[0].OtherLane, "claude-2") ||
		len(ov[0].Paths) != 1 || ov[0].Paths[0] != "shared.go" || !strings.Contains(ov[0].Reason, "outside lane") {
		t.Fatalf("overlap row: %+v", ov[0])
	}
}
