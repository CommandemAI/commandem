package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"testing"
)

type takeOutcome struct {
	code   int
	stdout string
	stderr string
	agent  string
}

// raceTakes launches n real `workbench take` processes at the same moment.
func raceTakes(t *testing.T, c *cli, n int, provider, project string) []takeOutcome {
	t.Helper()
	outs := make([]takeOutcome, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cmd := exec.Command(binPath, "workbench", "take", provider, project, "--json")
			cmd.Env = baseEnv(c.home)
			var o, e bytes.Buffer
			cmd.Stdout, cmd.Stderr = &o, &e
			<-start
			err := cmd.Run()
			code := 0
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else if err != nil {
				code = -1
			}
			res := takeOutcome{code: code, stdout: o.String(), stderr: e.String()}
			if code == 0 {
				var r struct {
					Take struct {
						Agent string `json:"agent"`
					} `json:"take"`
				}
				if json.Unmarshal(o.Bytes(), &r) == nil {
					res.agent = r.Take.Agent
				}
			}
			outs[i] = res
		}(i)
	}
	close(start)
	wg.Wait()
	return outs
}

// TestWorkbenchTakeNeverHandsOneSlotToTwoLanes is the 2026-11-12 regression:
// callers racing take each judged the same slot free before either had
// started working in it, so two lanes got one slot. Eight racers against a
// pool of four must produce four distinct slots and four refusals.
func TestWorkbenchTakeNeverHandsOneSlotToTwoLanes(t *testing.T) {
	for round := 0; round < 3; round++ {
		round := round
		t.Run(fmt.Sprintf("round%d", round), func(t *testing.T) {
			c := newCLI(t)
			c.gitRepo("racy")
			if _, e, code := c.run("prefs", "--set", "workbench_pool_size", "4"); code != 0 {
				t.Fatalf("prefs: %d %s", code, e)
			}
			outs := raceTakes(t, c, 8, "claude", "racy")
			seen := map[string]int{}
			ok, dups := 0, 0
			for _, o := range outs {
				if o.code == 0 {
					ok++
					seen[o.agent]++
					if seen[o.agent] > 1 {
						dups++
					}
				} else if !strings.Contains(o.stderr, "reserved") && !strings.Contains(o.stderr, "in use") {
					t.Errorf("refusal must say why, got exit %d: %s", o.code, o.stderr)
				}
			}
			var keys []string
			for k, n := range seen {
				keys = append(keys, fmt.Sprintf("%s x%d", k, n))
			}
			sort.Strings(keys)
			t.Logf("successes=%d duplicate hand-outs=%d slots=%v", ok, dups, keys)
			if dups > 0 {
				t.Fatalf("%d duplicate hand-out(s): %v", dups, keys)
			}
			if ok != 4 {
				t.Fatalf("want exactly 4 successful takers, got %d (%v)", ok, keys)
			}
		})
	}
}

// TestWorkbenchTakeReservationLifecycle drives the verb surface: path alone on
// stdout, reserved_until in --json, the reason in `ls`, and --release.
func TestWorkbenchTakeReservationLifecycle(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("resv")
	out, stderr, code := c.run("workbench", "take", "claude", "resv")
	if code != 0 || strings.Count(strings.TrimSpace(out), "\n") != 0 || !strings.Contains(out, "resv-claude-1") {
		t.Fatalf("take must print the path alone on stdout: %d %q / %s", code, out, stderr)
	}
	js, _, code := c.run("workbench", "take", "claude", "resv", "--json")
	var r struct {
		Take struct {
			Agent         string `json:"agent"`
			ReservedUntil string `json:"reserved_until"`
		} `json:"take"`
	}
	if code != 0 || json.Unmarshal([]byte(js), &r) != nil || r.Take.Agent != "claude-2" || r.Take.ReservedUntil == "" {
		t.Fatalf("second take must get claude-2 with reserved_until: %d %s", code, js)
	}
	ls, _, _ := c.run("workbench", "ls", "resv")
	if !strings.Contains(ls, "reserved by pid") {
		t.Fatalf("ls must show the reservation: %s", ls)
	}
	if _, e, code := c.run("workbench", "take", "--release", "claude-1", "resv"); code != 0 {
		t.Fatalf("release: %d %s", code, e)
	}
	js, _, _ = c.run("workbench", "take", "claude", "resv", "--json")
	if json.Unmarshal([]byte(js), &r) != nil || r.Take.Agent != "claude-1" {
		t.Fatalf("released slot must be handed out again: %s", js)
	}
}
