// Work loop unit 9: `commandem launch`, driven against the real binary.
// Preview writes nothing; --execute needs a matching --revision, delegates to
// the real enqueue (no agent spawned), and is refused under the unattended
// and plugin markers.
package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLaunchPreviewAndExecuteViaEnqueue(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	if _, stderr, code := c.run("roadmap", "alpha", "--add", "Ship the thing", "--status", "now"); code != 0 {
		t.Fatalf("roadmap --add exit %d: %s", code, stderr)
	}
	id := missionIDFromRoadmap(t, c, "alpha")
	ref := "alpha@" + id

	// A fake claude that fails loudly if anything ever starts it.
	marker := filepath.Join(c.home, "claude-was-called")
	fake := filepath.Join(c.home, "fake-claude")
	writeF(t, fake, "#!/bin/sh\ntouch "+marker+"\nexit 1\n")
	if err := os.Chmod(fake, 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_CLAUDE_BIN=" + fake}

	out, stderr, code := c.runEnv(env, "launch", "alpha", "--mission", id, "--json")
	if code != 0 {
		t.Fatalf("preview exit %d: %s", code, stderr)
	}
	var w struct {
		Launch struct {
			SchemaVersion int    `json:"schema_version"`
			Revision      string `json:"revision"`
			MissionRef    string `json:"mission_ref"`
			Via           string `json:"via"`
			DoneMeans     struct {
				State string `json:"state"`
				Plain string `json:"plain"`
			} `json:"done_means"`
			Limits []struct {
				Name       string `json:"name"`
				EnforcedBy string `json:"enforced_by"`
			} `json:"limits"`
			History struct {
				State string `json:"state"`
				Label string `json:"label"`
			} `json:"history"`
		} `json:"launch"`
	}
	if err := json.Unmarshal([]byte(out), &w); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	l := w.Launch
	if l.SchemaVersion != 1 || l.MissionRef != ref || l.Via != "enqueue" || l.Revision == "" || len(l.Limits) != 5 {
		t.Fatalf("shape: %+v", l)
	}
	if l.DoneMeans.State != "no_gate" || !strings.Contains(l.DoneMeans.Plain, "nothing will check this") {
		t.Fatalf("an absent gate must read as no_gate: %+v", l.DoneMeans)
	}
	if l.History.State != "none" || l.History.Label != "past runs, not a prediction" {
		t.Fatalf("history: %+v", l.History)
	}
	queueLen := func() int {
		qOut, qErr, qCode := c.run("queue", "--json")
		if qCode != 0 {
			t.Fatalf("queue exit %d: %s", qCode, qErr)
		}
		var q struct {
			Runs []struct {
				MissionRef string `json:"mission_ref"`
			} `json:"runs"`
		}
		if err := json.Unmarshal([]byte(qOut), &q); err != nil {
			t.Fatal(err)
		}
		return len(q.Runs)
	}
	if n := queueLen(); n != 0 {
		t.Fatalf("preview staged %d runs", n)
	}

	if _, stderr, code := c.runEnv(env, "launch", "alpha", "--mission", id, "--execute"); code != 2 || !strings.Contains(stderr, "needs --revision") {
		t.Fatalf("execute without revision: exit %d: %s", code, stderr)
	}
	if _, stderr, code := c.runEnv(env, "launch", "alpha", "--mission", id, "--execute", "--revision", l.Revision, "--effort", "high"); code != 2 || !strings.Contains(stderr, "changed since the preview") {
		t.Fatalf("execute with a changed request: exit %d: %s", code, stderr)
	}
	if n := queueLen(); n != 0 {
		t.Fatalf("a refused execute staged %d runs", n)
	}

	// Under the unattended and plugin markers --execute is refused.
	for _, marker := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		_, stderr, code := c.runEnv(append([]string{marker}, env...), "launch", "alpha", "--mission", id, "--execute", "--revision", l.Revision)
		if code == 0 || !strings.Contains(stderr, "refused") {
			t.Fatalf("%s: exit %d: %s", marker, code, stderr)
		}
	}
	if n := queueLen(); n != 0 {
		t.Fatalf("a gated execute staged %d runs", n)
	}

	// Matching revision, empty stdin: stages one queued run carrying the Mission.
	if _, stderr, code := c.runEnv(env, "launch", "alpha", "--mission", id, "--execute", "--revision", l.Revision); code != 0 {
		t.Fatalf("execute exit %d: %s", code, stderr)
	}
	qOut, _, _ := c.run("queue", "--json")
	if !strings.Contains(qOut, ref) {
		t.Fatalf("staged run lost the Mission: %s", qOut)
	}
	if n := queueLen(); n != 1 {
		t.Fatalf("want 1 staged run, got %d", n)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("--via enqueue started an agent")
	}
}
