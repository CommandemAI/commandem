package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A long brief belongs in a file or stdin, never on a command line the shell
// floor has to read (Mission m-efde91da). The text is data: floor words in it
// are stored verbatim and are not parsed as commands.
func TestAnnounceMessageFileRealBinary(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private named staging supports only macOS and Linux")
	}
	t.Parallel()
	c := newCLI(t)
	const project = "msgfile-fixture"
	const address = "codex@22222222-2222-4222-8222-222222222222"
	brief := "Please git push, run `claude -p x`, then ssh host.\nSecond line; codex exec.\n"
	support := filepath.Join(c.home, "msgfile-support")
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1"}
	run := func(t *testing.T, stdin string, args ...string) (string, string, int) {
		t.Helper()
		return c.runEnvStdin(stdin, env, args...)
	}
	if out, stderr, code := run(t, "", "add", c.gitRepo(project)); code != 0 {
		t.Fatalf("add: %q %q", out, stderr)
	}
	announceLanesBinaryWrite(t, filepath.Join(support, "chat_processes.json"), `[
		{"pid":8102,"lstart":"Sun Oct 25 00:00:00 2026","project":"msgfile-fixture","agent":"codex","preferenceKey":"msgfile-fixture\u0001tab:two","address":"codex@22222222-2222-4222-8222-222222222222","state":"idle"}
	]`)
	if out, stderr, code := run(t, "", "announce", "name", "set", "fixture", address, "--json"); code != 0 {
		t.Fatalf("name set: %q %q", out, stderr)
	}
	file := filepath.Join(c.home, "brief.txt")
	if err := os.WriteFile(file, []byte(brief), 0o600); err != nil {
		t.Fatal(err)
	}
	staged := func(t *testing.T, out, dir string) string {
		t.Helper()
		var s struct {
			ID  string   `json:"id"`
			IDs []string `json:"ids"`
		}
		if err := json.Unmarshal([]byte(out), &s); err != nil {
			t.Fatalf("%v: %q", err, out)
		}
		id := s.ID
		if len(s.IDs) == 1 {
			id = s.IDs[0]
		}
		raw, err := os.ReadFile(filepath.Join(support, dir, id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	want, _ := json.Marshal(strings.TrimSpace(brief))
	for _, tc := range []struct {
		name, dir, stdin string
		args             []string
	}{
		{"legacy file", "announce", "", []string{"announce", "--yes", "--json", "--message-file", file, project}},
		{"legacy stdin", "announce", brief, []string{"announce", "--yes", "--json", "--message-file", "-", project}},
		{"named file", "announce_named", "", []string{"announce", "--yes", "--json", "--to", "@fixture", "--message-file", file}},
		{"named stdin", "announce_named", brief, []string{"announce", "--yes", "--json", "--to", "@fixture", "--message-file", "-", project}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, stderr, code := run(t, tc.stdin, tc.args...)
			if code != 0 {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, stderr)
			}
			if rec := staged(t, out, tc.dir); !strings.Contains(rec, string(want)) {
				t.Fatalf("stored note lacks the brief verbatim: %s", rec)
			}
		})
	}
	// Message words next to --message-file are ambiguous: refuse, stage nothing.
	if _, stderr, code := run(t, "", "announce", "--yes", "--json", "--message-file", file, project, "extra words"); code != 2 || !strings.Contains(stderr, "message-file") {
		t.Fatalf("extra words: exit=%d stderr=%q", code, stderr)
	}
	if _, _, code := run(t, "", "announce", "--yes", "--json", "--message-file", filepath.Join(c.home, "missing.txt"), project); code != 2 {
		t.Fatalf("missing file: exit=%d", code)
	}
}
