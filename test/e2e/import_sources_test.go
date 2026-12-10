package e2e

// `commandem import` message and discovery contract: an empty search names
// the folders it read, "all registered" is a different sentence, a failing
// source is reported without stopping the others, and Grok history is
// discovered. Fixtures use the real on-disk layout (folder and file names,
// minimal JSON keys) with no transcript content, and every working directory
// lives under the private HOME, outside /tmp (newImportCLI skips otherwise).

import (
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// seedGrokSession writes <HOME>/.grok/sessions/<percent-encoded cwd>/<id>/summary.json.
func (c *importCLI) seedGrokSession(cwd, id string) {
	c.t.Helper()
	dir := filepath.Join(c.home, ".grok", "sessions", url.PathEscape(cwd), id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		c.t.Fatal(err)
	}
	writeF(c.t, filepath.Join(dir, "summary.json"), `{"chat_format_version":1}`+"\n")
}

func TestImportEmptyHistoryNamesSearchedDirs(t *testing.T) {
	t.Parallel()
	c := newImportCLI(t)
	out, stderr, code := c.runImport()
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q out=%q", code, stderr, out)
	}
	if !strings.Contains(out, "found 0 projects (searched: ") ||
		!strings.Contains(out, filepath.Join(c.home, ".claude", "projects")) ||
		!strings.Contains(out, filepath.Join(c.home, ".grok", "sessions")) {
		t.Fatalf("empty search must say it found 0 and where it looked: %q", out)
	}
	if strings.Contains(out, "already registered") {
		t.Fatalf("empty search must not claim everything is registered: %q", out)
	}
}

func TestImportAllRegisteredIsADifferentMessage(t *testing.T) {
	t.Parallel()
	c := newImportCLI(t)
	c.project("registered-demo", 1)
	if out, stderr, code := c.runImport("--apply"); code != 0 {
		t.Fatalf("apply exit=%d stderr=%q out=%q", code, stderr, out)
	}
	out, stderr, code := c.runImport()
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q out=%q", code, stderr, out)
	}
	if !strings.Contains(out, "1 found, all already registered") || strings.Contains(out, "found 0 projects") {
		t.Fatalf("want the all-registered message, got %q", out)
	}
}

func TestImportDiscoversGrokHistoryAndMergesAgents(t *testing.T) {
	t.Parallel()
	c := newImportCLI(t)
	grokOnly := filepath.Join(c.home, "Code", "grok only")
	if err := os.MkdirAll(grokOnly, 0o700); err != nil {
		t.Fatal(err)
	}
	c.seedGrokSession(grokOnly, "019e0000-aaaa-bbbb-cccc-000000000001")
	c.seedGrokSession(grokOnly, "019e0000-aaaa-bbbb-cccc-000000000002")
	both := c.project("both-agents", 1)
	c.seedGrokSession(both, "019e0000-aaaa-bbbb-cccc-000000000003")
	gone := filepath.Join(c.home, "Code", "deleted")
	c.seedGrokSession(gone, "019e0000-aaaa-bbbb-cccc-000000000004") // directory never created

	out, stderr, code := c.runImport("--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q out=%q", code, stderr, out)
	}
	result := decodeImportJSON(t, out)
	got := map[string][]string{}
	counts := map[string]int{}
	for _, cand := range result.Candidates {
		got[cand.WorkingDir] = cand.Agents
		counts[cand.WorkingDir] = cand.SessionCount
	}
	if len(got) != 2 || !reflect.DeepEqual(got[grokOnly], []string{"grok"}) || counts[grokOnly] != 2 ||
		!reflect.DeepEqual(got[both], []string{"claude", "grok"}) || counts[both] != 2 {
		t.Fatalf("grok history not discovered/merged as expected: %s", out)
	}
	c.assertNoLaunch()
}

func TestImportReportsFailingSourceAndKeepsOthers(t *testing.T) {
	t.Parallel()
	c := newImportCLI(t)
	repo := filepath.Join(c.home, "Code", "survivor")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	c.seedGrokSession(repo, "019e0000-aaaa-bbbb-cccc-000000000005")
	c.env = append(c.env, "CLAUDE_CONFIG_DIR=relative/not-absolute") // claude discovery errors
	out, stderr, code := c.runImport("--json")
	if code != 0 {
		t.Fatalf("a failing source must not abort import: exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stderr, "commandem: claude history: ") {
		t.Fatalf("discovery error must reach stderr as `commandem: ...`: %q", stderr)
	}
	result := decodeImportJSON(t, out)
	if len(result.Candidates) != 1 || result.Candidates[0].WorkingDir != repo {
		t.Fatalf("other sources must still be discovered: %s", out)
	}
}

func TestScanAcceptsPositionalDirectoryAndPath(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	root := filepath.Join(c.home, "ScanRoot")
	mustMkGitRepo(t, filepath.Join(root, "repo-one"))
	for _, args := range [][]string{
		{"scan", root, "--dry-run"},
		{"scan", "--path", root, "--dry-run"},
		{"scan", root, "--path", root, "--dry-run"},
	} {
		out, stderr, code := c.run(args...)
		if code != 0 || !strings.Contains(stderr, "repo-one") || !strings.Contains(out, "would register 1 project") {
			t.Fatalf("%v: exit=%d stderr=%q out=%q", args, code, stderr, out)
		}
	}
	for _, args := range [][]string{
		{"scan", root, "--path", c.home, "--dry-run"},
		{"scan", root, root, "--dry-run"},
	} {
		if _, stderr, code := c.run(args...); code != 2 || !strings.HasPrefix(stderr, "commandem: ") {
			t.Fatalf("%v must be refused with exit 2: exit=%d stderr=%q", args, code, stderr)
		}
	}
}
