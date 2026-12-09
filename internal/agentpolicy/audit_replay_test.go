package agentpolicy

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// TestReplayAuditCards replays a policy_audit.jsonl tail through the named
// classifier with NO owner lifts and reports what would still card outside
// Ask mode. Opt-in (it reads a real audit file): set COMMANDEM_REPLAY_AUDIT
// to the file and COMMANDEM_REPLAY_PROJECT to the project root the lanes ran
// under. Previews in the audit are cut and newline-flattened, so a body that
// was a heredoc is judged as one line: counts are an upper bound on cards.
func TestReplayAuditCards(t *testing.T) {
	path, root := os.Getenv("COMMANDEM_REPLAY_AUDIT"), os.Getenv("COMMANDEM_REPLAY_PROJECT")
	if path == "" || root == "" {
		t.Skip("set COMMANDEM_REPLAY_AUDIT and COMMANDEM_REPLAY_PROJECT to replay a real audit log")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if len(lines) > 1000 {
		lines = lines[len(lines)-1000:]
	}
	home, _ := os.UserHomeDir()
	support := filepath.Join(home, "Library", "Application Support", "commandem")
	type row struct {
		n       int
		example string
	}
	before, after := map[string]*row{}, map[string]*row{}
	total := 0
	for _, l := range lines {
		var e struct{ Tool, Preview, Decision, Reason string }
		if json.Unmarshal([]byte(l), &e) != nil || e.Tool != "Bash" {
			continue
		}
		if !strings.Contains(e.Reason, "protected entry") {
			continue
		}
		total++
		hits := UnliftedHits(policy.Effective{}, ClassifyProtected(ProtectedQuery{
			PostureQuery: PostureQuery{SupportDir: support, Home: home, Cwd: root, Tool: "Bash", Command: e.Preview},
			ProjectRoot:  root,
		}))
		bump := func(m map[string]*row, hs []Hit) {
			if len(hs) == 0 {
				return
			}
			k := hs[0].Entry + ": " + hs[0].Why
			if m[k] == nil {
				m[k] = &row{example: e.Preview}
			}
			m[k].n++
		}
		bump(before, hits)
		card, _ := CardHits(hits, false)
		bump(after, card)
	}
	dump := func(label string, m map[string]*row) {
		var ks []string
		n := 0
		for k, r := range m {
			ks = append(ks, k)
			n += r.n
		}
		sort.Strings(ks)
		t.Logf("%s: %d card(s)", label, n)
		for _, k := range ks {
			ex := m[k].example
			if len(ex) > 140 {
				ex = ex[:140] + "..."
			}
			t.Logf("  %3d  %s\n        e.g. %s", m[k].n, k, ex)
		}
	}
	t.Logf("replayed %d protected-entry cards from the last %d audit lines", total, len(lines))
	dump("cards in Ask mode (old behavior everywhere)", before)
	dump("cards outside Ask mode (new)", after)
}
