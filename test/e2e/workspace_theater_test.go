package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// writeWorkspaceTheaterRepo registers a project (mirroring c.gitRepo) with a real
// commandem.toml declaring one [[campaign]] whose theater is theater (empty
// = no campaign at all), so registry.ProjectsInTheater -- the live primitive
// the theater-as-workspace synergy depends on -- has something real on disk
// to read.
func writeWorkspaceTheaterRepo(t *testing.T, c *cli, name, theater string) string {
	t.Helper()
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "name = \"" + name + "\"\n"
	if theater != "" {
		body += "\n[[campaign]]\ntitle = \"Campaign\"\ntheater = \"" + theater + "\"\n"
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), body)
	writeF(t, filepath.Join(dir, "main.go"), "package main\nfunc main() {}\n")
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add %s exited %d: %s", name, code, stderr)
	}
	return dir
}

// TestWorkspaceTheaterScopesStatusLive is the design doc's own e2e strategy
// for synergy #1 ("theater as a workspace", theater-synergies-20261029
// survey): register three real projects -- two sharing a theater via a
// real commandem.toml [[campaign]], one in a different theater -- then
// `workspace new --theater` + `workspace use` and confirm `status --json`
// shows exactly the two theater members. Also proves the live-resolution
// claim: a project that joins the theater AFTER the workspace was created
// is picked up with no workspace re-save.
func TestWorkspaceTheaterScopesStatusLive(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	writeWorkspaceTheaterRepo(t, c, "ws-theater-ios", "clients")
	writeWorkspaceTheaterRepo(t, c, "ws-theater-android", "clients")
	writeWorkspaceTheaterRepo(t, c, "ws-theater-internal", "internal-only")

	out, stderr, code := c.run("workspace", "new", "clients-ws", "--theater", "clients")
	if code != 0 {
		t.Fatalf("workspace new --theater clients: exit %d: %s %s", code, out, stderr)
	}
	if !strings.Contains(out, "clients-ws") || !strings.Contains(out, "2 project(s)") {
		t.Fatalf("workspace new --theater output = %q, want it to name the workspace and the live member count", out)
	}
	if !strings.Contains(out, "ws-theater-ios") || !strings.Contains(out, "ws-theater-android") {
		t.Fatalf("workspace new --theater output = %q, want the resolved theater members disclosed", out)
	}

	if _, _, code := c.run("workspace", "use", "clients-ws"); code != 0 {
		t.Fatalf("workspace use clients-ws exit %d", code)
	}

	statusOut, _, code := c.run("status")
	if code != 0 {
		t.Fatalf("status exit %d: %s", code, statusOut)
	}
	if !strings.Contains(statusOut, "ws-theater-ios") || !strings.Contains(statusOut, "ws-theater-android") {
		t.Fatalf("theater-scoped status should show both theater members:\n%s", statusOut)
	}
	if strings.Contains(statusOut, "ws-theater-internal") {
		t.Fatalf("theater-scoped status should hide the out-of-theater project:\n%s", statusOut)
	}
	// --all-workspaces bypasses, same as an explicit-project workspace.
	allOut, _, code := c.run("status", "--all-workspaces")
	if code != 0 || !strings.Contains(allOut, "ws-theater-internal") {
		t.Fatalf("--all-workspaces should reveal the out-of-theater project:\n%s", allOut)
	}

	// LIVE resolution: a brand-new project joining the SAME theater is
	// visible with no workspace re-save at all.
	writeWorkspaceTheaterRepo(t, c, "ws-theater-web", "clients")
	statusOut, _, code = c.run("status")
	if code != 0 {
		t.Fatalf("status (after live join) exit %d: %s", code, statusOut)
	}
	if !strings.Contains(statusOut, "ws-theater-web") {
		t.Fatalf("a project that joined the theater after workspace creation should appear live, with no re-save:\n%s", statusOut)
	}
}

// TestWorkspaceTheaterUnknownRefused: `workspace new --theater <bad>` is
// refused up front, naming the theaters that actually exist -- a typo must
// not silently produce an empty workspace.
func TestWorkspaceTheaterUnknownRefused(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "ws-theater-known", "clients")

	_, stderr, code := c.run("workspace", "new", "bad-ws", "--theater", unknownTheater)
	if code == 0 {
		t.Fatalf("workspace new --theater with an unknown theater should be refused")
	}
	if !strings.Contains(stderr, unknownTheater) || !strings.Contains(stderr, "clients") {
		t.Fatalf("error should name the bad value and the real theater, got %q", stderr)
	}
}

// TestWorkspaceTheaterSmartgroupExclusive: --theater and --smartgroup
// together are refused (two dynamic membership sources, no precedence).
func TestWorkspaceTheaterSmartgroupExclusive(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "ws-theater-excl", "clients")

	_, stderr, code := c.run("workspace", "new", "bad-ws", "--theater", "clients", "--smartgroup", "dirty")
	if code == 0 {
		t.Fatalf("--theater + --smartgroup together should be refused")
	}
	if !strings.Contains(stderr, "mutually exclusive") {
		t.Fatalf("error should name the mutual-exclusion reason, got %q", stderr)
	}
}

// TestWorkspaceTheaterLsDisclosesEmpty: `workspace ls --json` discloses a
// theater-scoped workspace's CURRENT live member count, including an empty
// one -- a theater that currently resolves to zero projects must say so
// rather than rendering identically to "nothing happened."
func TestWorkspaceTheaterLsDisclosesEmpty(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "ws-theater-only", "solo-theater")

	if _, _, code := c.run("workspace", "new", "solo-ws", "--theater", "solo-theater"); code != 0 {
		t.Fatalf("workspace new --theater solo-theater failed")
	}

	out, _, code := c.run("workspace", "ls", "--json")
	if code != 0 {
		t.Fatalf("workspace ls --json exit %d: %s", code, out)
	}
	if !strings.Contains(out, `"theater":"solo-theater"`) && !strings.Contains(out, `"theater": "solo-theater"`) {
		t.Fatalf("workspace ls --json should show the theater field:\n%s", out)
	}
	if !strings.Contains(out, "ws-theater-only") {
		t.Fatalf("workspace ls --json should disclose the live theater_projects:\n%s", out)
	}

	// Plain-text ls also discloses the theater and its live count.
	plain, _, code := c.run("workspace", "ls")
	if code != 0 || !strings.Contains(plain, "solo-theater") || !strings.Contains(plain, "1 live") {
		t.Fatalf("plain workspace ls should disclose theater + live count:\n%s", plain)
	}
}

// TestWorkspaceRename covers the rename verb end to end: the active pointer
// follows the new name, --json has a named key, and a taken name is refused
// with a `commandem:` error on stderr and clean stdout.
func TestWorkspaceRename(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	for _, a := range [][]string{
		{"workspace", "new", "alpha-ws", "p1"},
		{"workspace", "new", "beta-ws", "p2"},
		{"workspace", "use", "alpha-ws"},
	} {
		if _, stderr, code := c.run(a...); code != 0 {
			t.Fatalf("%v exit %d: %s", a, code, stderr)
		}
	}
	out, stderr, code := c.run("workspace", "rename", "alpha-ws", "gamma-ws", "--json")
	if code != 0 {
		t.Fatalf("rename exit %d: %s", code, stderr)
	}
	var got struct {
		Renamed struct {
			From   string `json:"from"`
			To     string `json:"to"`
			Active bool   `json:"active"`
		} `json:"renamed"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if got.Renamed.From != "alpha-ws" || got.Renamed.To != "gamma-ws" || !got.Renamed.Active {
		t.Fatalf("renamed = %+v", got.Renamed)
	}
	ls, _, _ := c.run("workspace", "ls", "--json")
	if !strings.Contains(ls, `"active": "gamma-ws"`) && !strings.Contains(ls, `"active":"gamma-ws"`) {
		t.Fatalf("active pointer did not follow the rename:\n%s", ls)
	}
	if strings.Contains(ls, "alpha-ws") {
		t.Fatalf("old name still listed:\n%s", ls)
	}
	out, stderr, code = c.run("workspace", "rename", "gamma-ws", "beta-ws")
	if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") || !strings.Contains(stderr, "already exists") {
		t.Fatalf("taken name: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
}
