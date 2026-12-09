package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestSquadronBoundStopNoteUsesVerifiedCurrentLane(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("verified live lane resolution is unavailable on this platform")
	}
	const cached = "codex@11111111-1111-4111-8111-111111111111"
	const current = "codex@22222222-2222-4222-8222-222222222222"
	const other = "codex@33333333-3333-4333-8333-333333333333"
	const workbench = "alpha-codex-2"
	const key = workbench + "\x01tab:coordinator"
	pid := os.Getpid()
	birth := agents.ProcLstart(pid)
	if birth == "" {
		t.Skip("process birth unavailable")
	}
	row := func(laneKey, address, start string) map[string]any {
		return map[string]any{"pid": pid, "lstart": start, "project": workbench, "agent": "codex", "preferenceKey": laneKey, "address": address}
	}
	for _, tc := range []struct {
		name     string
		rows     []map[string]any
		wrongKey bool
		want     string
	}{
		{name: "relaunch", rows: []map[string]any{row(key, cached, "stale"), row(key, current, birth)}, want: current},
		{name: "stale", rows: []map[string]any{row(key, cached, "stale")}},
		{name: "duplicate key", rows: []map[string]any{row(key, current, birth), row(key, other, birth)}},
		{name: "wrong carrier", rows: []map[string]any{row(key, current, birth), row(workbench+"|tab:builder", other, birth)}},
		{name: "binding disagrees with trusted membership", rows: []map[string]any{row(key, current, birth)}, wrongKey: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			c.gitRepo("alpha")
			// The lane's project is a registered workbench of alpha; the
			// project check resolves it through the registry tag.
			wbDir := filepath.Join(c.home, "Code", "worktrees", workbench)
			if err := os.MkdirAll(wbDir, 0o755); err != nil {
				t.Fatal(err)
			}
			announceLanesBinaryWrite(t, supportPath(c.home, "projects", workbench+".toml"),
				"name = \""+workbench+"\"\nworking_dir = \""+wbDir+"\"\nforge = \"none\"\ntags = [\"agent-worktree\"]\n")
			id := squadronNew(t, c, "alpha", "--chat-address", cached)
			if _, stderr, code := c.run("squadron", "join", "--squadron", id, "--as", "sub", "--in-process"); code != 0 {
				t.Fatalf("join: %d %s", code, stderr)
			}
			path := squadronFile(c, id)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var board map[string]any
			if err := json.Unmarshal(raw, &board); err != nil {
				t.Fatal(err)
			}
			normalized := workbench + "|tab:coordinator"
			board["coordinator_binding"] = map[string]string{"member_id": "coordinator", "lane_key": normalized}
			trusted := normalized
			if tc.wrongKey {
				trusted = workbench + "|tab:other"
			}
			board["trusted_member_lanes"] = map[string]string{"coordinator": trusted}
			b, err := json.Marshal(board)
			if err != nil {
				t.Fatal(err)
			}
			announceLanesBinaryWrite(t, path, string(b))
			b, err = json.Marshal(tc.rows)
			if err != nil {
				t.Fatal(err)
			}
			announceLanesBinaryWrite(t, supportPath(c.home, "chat_processes.json"), string(b))
			out, stderr, code := c.run("squadron", "stop", id, "--member", "sub", "--json")
			if code != 0 {
				t.Fatalf("stop: %d %s", code, stderr)
			}
			dir := supportPath(c.home, "announce")
			files, err := os.ReadDir(dir)
			if tc.want == "" {
				if err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				if len(files) > 0 || !strings.Contains(stopActionDetail(t, out, "sub"), "not delivered") {
					t.Fatalf("unresolved bound lane must not use the cached address: %v, %s", files, out)
				}
				return
			}
			if err != nil || len(files) != 1 {
				t.Fatalf("expected one staged stop note: %v, %v", files, err)
			}
			raw, err = os.ReadFile(filepath.Join(dir, files[0].Name()))
			if err != nil {
				t.Fatal(err)
			}
			var note struct{ To, Message string }
			if err := json.Unmarshal(raw, &note); err != nil {
				t.Fatal(err)
			}
			if note.To != tc.want || !strings.Contains(note.Message, `stop only lane "sub"`) {
				t.Fatalf("wanted stop note to %q, got %+v", tc.want, note)
			}
			if detail := stopActionDetail(t, out, "sub"); !strings.Contains(detail, "staged for the coordinator") {
				t.Fatalf("staged note did not report its staging state: %s", detail)
			}
		})
	}
}
