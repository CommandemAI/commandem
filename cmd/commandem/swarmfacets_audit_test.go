package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// TestFleetListSurvivesUnreadableRunStore: the Active squadrons section is
// display-only. An agent store that cannot be read must cost that section,
// never the node listing itself.
func TestFleetListSurvivesUnreadableRunStore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "agents.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "fleet", "--json"); code != 0 || !strings.Contains(out, `"nodes"`) {
		t.Fatalf("fleet --json exit %d, out %q", code, out)
	}
}

// TestTimelineLaneLabelsDistinguishSameNamedSwarms: two swarms may share a
// name; their lanes must not print identical headings.
func TestTimelineLaneLabelsDistinguishSameNamedSwarms(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"sw-1791900000-aaaaaaaaaaaa", "sw-1791900001-bbbbbbbbbbbb"} {
		s := swarm.New(swarm.OriginConduct, "g", time.Now())
		s.ID, s.Name = id, "nightly"
		if err := swarm.Open().Create(s); err != nil {
			t.Fatal(err)
		}
		if err := st.PutRun(&agents.AgentRun{RunID: "r" + string(rune('1'+i)), Project: "p", Phase: agents.Done, Kind: "conduct", SwarmID: id, EnqueuedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	_, out := execVerb(t, "queue", "--timeline")
	var heads []string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasSuffix(line, " lanes:") {
			heads = append(heads, line)
		}
	}
	if len(heads) != 2 || heads[0] == heads[1] {
		t.Fatalf("lane headings %q, want two distinct", heads)
	}
}
