package e2e

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAnnounceKindStagingRealBinary(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private named staging supports only macOS and Linux")
	}
	t.Parallel()
	c := newCLI(t)
	const project = "kind-fixture"
	const address = "codex@11111111-1111-4111-8111-111111111111"
	const ready = `{"schema":"ready.v1","branch":"agent/fixture","head":"abc","merge_base":"def","files":["changed.go"],"red_then_green":{"red_log":"red.log","green_log":"green.log"},"mission":"m-dba62cfd"}`
	const notReady = `{"schema":"ready.v1","branch":"agent/fixture"}`
	support := filepath.Join(c.home, "kind-support")
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1"}
	run := func(t *testing.T, args ...string) string {
		t.Helper()
		out, stderr, code := c.runEnv(env, args...)
		if code != 0 {
			t.Fatalf("%v: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		}
		return out
	}
	run(t, "add", c.gitRepo(project))
	announceLanesBinaryWrite(t, filepath.Join(support, "chat_processes.json"), `[
		{"pid":8101,"lstart":"Sun Oct 25 00:00:00 2026","project":"kind-fixture","agent":"codex","preferenceKey":"kind-fixture\u0001tab:two","address":"codex@11111111-1111-4111-8111-111111111111","state":"idle"}
	]`)
	run(t, "announce", "name", "set", "fixture", address, "--json")

	for _, tc := range []struct {
		name, dir, body, want string
		flags                 []string
	}{
		{"untagged named READY", "announce_named", ready, "ready", []string{"--to", "@fixture"}},
		{"explicit direct status", "announce", "Tests are running.", "status", []string{"--kind", "status", "--from", "codex"}},
		{"explicit named failure", "announce_named", "Push failed.", "failure", []string{"--kind", "failure", "--to", "@fixture", "--from", "claude"}},
		{"explicit deferred question", "announce_deferred", "What changed?", "question", []string{"--kind", "question", "--to", "@fixture", "--when", "codex-available", "--from", "antigravity"}},
		{"explicit decision", "announce", "Use the existing slot.", "decision", []string{"--kind", "decision"}},
		{"explicit READY category", "announce", "Evidence is available.", "ready", []string{"--kind", "ready"}},
		{"READY overrides status", "announce_named", ready, "ready", []string{"--kind", "status", "--to", "@fixture"}},
		{"incomplete READY stays untagged", "announce", notReady, "", nil},
		{"ordinary legacy note stays untagged", "announce", "Hello.", "", nil},
		{"ordinary named note stays untagged", "announce_named", "Hello.", "", []string{"--to", "@fixture"}},
		{"ordinary deferred note stays untagged", "announce_deferred", "Hello.", "", []string{"--to", "@fixture", "--when", "codex-available"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"announce", "--yes", "--json"}, tc.flags...)
			out := run(t, append(args, "--", project, tc.body)...)
			var staged struct {
				ID  string   `json:"id"`
				IDs []string `json:"ids"`
			}
			if err := json.Unmarshal([]byte(out), &staged); err != nil {
				t.Fatal(err)
			}
			id := staged.ID
			if len(staged.IDs) == 1 {
				id = staged.IDs[0]
			}
			if id == "" || filepath.Base(id) != id {
				t.Fatalf("missing or unsafe staged ID: %q", out)
			}
			raw, err := os.ReadFile(filepath.Join(support, tc.dir, id+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var record map[string]json.RawMessage
			if err := json.Unmarshal(raw, &record); err != nil {
				t.Fatal(err)
			}
			body, _ := json.Marshal(tc.body)
			if string(record["message"]) != string(body) {
				t.Fatalf("staged body changed: %s", record["message"])
			}
			if tc.want == "" {
				if _, exists := record["kind"]; exists {
					t.Fatalf("legacy record has unexpected kind %s", record["kind"])
				}
			} else if string(record["kind"]) != `"`+tc.want+`"` {
				t.Fatalf("staged kind = %q, want %q", record["kind"], tc.want)
			}
		})
	}
	countStaged := func() int {
		t.Helper()
		count := 0
		for _, dir := range []string{"announce", "announce_named", "announce_deferred"} {
			entries, err := os.ReadDir(filepath.Join(support, dir))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if !entry.IsDir() && filepath.Ext(entry.Name()) == ".json" {
					count++
				}
			}
		}
		return count
	}
	for _, kind := range []string{"unsupported", ""} {
		before := countStaged()
		out, errb, code := c.runEnv(env, "announce", "--kind", kind, "--json", "--", project, "Should be refused.")
		if code != 2 || out != "" || !strings.Contains(errb, "--kind must be one of") || countStaged() != before {
			t.Errorf("invalid kind %q: exit=%d stdout=%q stderr=%q staged=%d before=%d", kind, code, out, errb, countStaged(), before)
		}
	}
}
