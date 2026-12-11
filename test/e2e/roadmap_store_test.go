package e2e

// Configurable roadmap store (Mission m-a402af0f). The default stays the
// in-tree .commandem/roadmap; COMMANDEM_ROADMAP_STORE moves the live roadmap
// to <store>/<project>/roadmap. These cases pin: a configured store receives
// writes, migrate-store keeps Mission ids and bytes, and the pre-push hook
// validates Mission trailers against the store (and still refuses unknown ids).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func storeRun(t *testing.T, c *cli, env []string, args ...string) (string, string, int) {
	t.Helper()
	return c.runEnv(env, append([]string{"roadmap"}, args...)...)
}

func readDirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestRoadmapStoreMigrateKeepsIDsAndBytes(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	for _, args := range [][]string{
		{"alpha", "--add", "First", "--status", "now"},
		{"alpha", "--add", "Second", "--status", "next"},
		{"migrate", "alpha", "--apply"},
	} {
		if _, stderr, code := storeRun(t, c, nil, args...); code != 0 {
			t.Fatalf("%v exited %d: %s", args, code, stderr)
		}
	}
	inTree := filepath.Join(repo, ".commandem", "roadmap", "missions")
	want := readDirNames(t, inTree)
	if len(want) != 2 {
		t.Fatalf("fixture: want 2 in-tree missions, got %v", want)
	}
	store := filepath.Join(c.home, "store")
	// Dry run writes nothing and says what it would do.
	out, stderr, code := storeRun(t, c, nil, "migrate-store", "alpha", "--to", store, "--json")
	if code != 0 || !strings.Contains(out, "roadmap_store") {
		t.Fatalf("dry run code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	if _, err := os.Stat(store); err == nil {
		t.Fatal("dry run created the store")
	}
	if _, stderr, code := storeRun(t, c, nil, "migrate-store", "alpha", "--to", store, "--apply"); code != 0 {
		t.Fatalf("apply exited %d: %s", code, stderr)
	}
	got := readDirNames(t, filepath.Join(store, "alpha", "roadmap", "missions"))
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("store mission files %v != in-tree %v", got, want)
	}
	for _, n := range want {
		a, _ := os.ReadFile(filepath.Join(inTree, n))
		b, _ := os.ReadFile(filepath.Join(store, "alpha", "roadmap", "missions", n))
		if string(a) != string(b) {
			t.Fatalf("%s bytes differ after migrate", n)
		}
	}
	// Reads through the store give the same JSON as the in-tree read.
	env := []string{"COMMANDEM_ROADMAP_STORE=" + store}
	inTreeJSON, _, _ := storeRun(t, c, nil, "alpha", "--json")
	storeJSON, stderr, code := storeRun(t, c, env, "alpha", "--json")
	if code != 0 || storeJSON != inTreeJSON {
		t.Fatalf("store read differs (code %d): %s\n%s", code, stderr, storeJSON)
	}
}

func TestRoadmapStoreReceivesWrites(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	if _, stderr, code := storeRun(t, c, nil, "alpha", "--add", "Seed", "--status", "now"); code != 0 {
		t.Fatal(stderr)
	}
	if _, stderr, code := storeRun(t, c, nil, "migrate", "alpha", "--apply"); code != 0 {
		t.Fatal(stderr)
	}
	store := filepath.Join(c.home, "store")
	if out, err := exec.Command("git", "init", "-q", store).CombinedOutput(); err != nil {
		t.Fatalf("git init store: %v\n%s", err, out)
	}
	exec.Command("git", "-C", store, "config", "user.email", "t@e.com").Run()
	exec.Command("git", "-C", store, "config", "user.name", "t").Run()
	if _, stderr, code := storeRun(t, c, nil, "migrate-store", "alpha", "--to", store, "--apply"); code != 0 {
		t.Fatalf("migrate-store: %s", stderr)
	}
	inTreeBefore := readDirNames(t, filepath.Join(repo, ".commandem", "roadmap", "missions"))
	env := []string{"COMMANDEM_ROADMAP_STORE=" + store}
	_, stderr, code := storeRun(t, c, env, "alpha", "--add", "Written to the store", "--status", "next")
	if code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}
	if n := len(readDirNames(t, filepath.Join(store, "alpha", "roadmap", "missions"))); n != 2 {
		t.Fatalf("store has %d missions, want 2", n)
	}
	if got := readDirNames(t, filepath.Join(repo, ".commandem", "roadmap", "missions")); strings.Join(got, ",") != strings.Join(inTreeBefore, ",") {
		t.Fatalf("in-tree roadmap changed despite a configured store: %v -> %v", inTreeBefore, got)
	}
	log, _ := exec.Command("git", "-C", store, "log", "--format=%s").Output()
	if !strings.Contains(string(log), "roadmap(alpha)") && !strings.Contains(string(log), "alpha") {
		t.Fatalf("no auto-commit in the store repo; log=%q stderr=%s", log, stderr)
	}
}

// hookStoreEnv pins the real binary where the hook looks for it, so the hook's
// `commandem roadmap store-path` is this build, not an installed one.
func hookStoreEnv(t *testing.T, home string, extra ...string) []string {
	t.Helper()
	readBinaryInputs()
	// The hook uses the pinned install path ($HOME/go/bin/commandem), not PATH.
	pin := filepath.Join(home, "go", "bin")
	if err := os.MkdirAll(pin, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(pin, "commandem")); err != nil {
		if err := os.Symlink(binPath, filepath.Join(pin, "commandem")); err != nil {
			t.Fatal(err)
		}
	}
	return extra
}

func stampStore(t *testing.T, dir, project, work string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(work)
	if err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, ".store-id"), "project="+project+"\nroot="+root+"\n")
}

func TestPrePushMissionTrailerValidatesAgainstStore(t *testing.T) {
	home, work := newMissionRepo(t)
	store := filepath.Join(home, "store")
	sdir := filepath.Join(store, "hookproj", "roadmap")
	if err := os.MkdirAll(filepath.Join(sdir, "missions"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(sdir, "roadmap.toml"), "schema = 1\nlayout = \"split-v1\"\n")
	writeF(t, filepath.Join(sdir, "missions", "m-dddddddd.toml"), missionToml("m-dddddddd", "now"))
	stampStore(t, sdir, "hookproj", work)
	env := hookStoreEnv(t, home, "COMMANDEM_ROADMAP_STORE="+store)

	commitFile(t, home, work, "a.go", "package main\n", "fix: uses store mission\n\nMission: m-dddddddd")
	if _, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("trailer naming a store Mission refused (exit %d)\n%s", code, errb)
	} else if !strings.Contains(errb, "resolved only through the roadmap store") {
		t.Fatalf("a store-only id was accepted silently:\n%s", errb)
	}
	// Control: an id in neither the tree nor the store is still refused.
	commitFile(t, home, work, "b.go", "package main\n", "fix: unknown id\n\nMission: m-eeeeeeee")
	_, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main")
	if code == 0 || !strings.Contains(errb, "m-eeeeeeee") {
		t.Fatalf("unknown id accepted with a store configured: exit=%d\n%s", code, errb)
	}
	// Forgery controls: an unattended run, a store entry that does not name
	// this repository, and a Mission file whose own id differs are all refused.
	mustHookGit(t, home, work, "reset", "-q", "--hard", "HEAD~1")
	commitFile(t, home, work, "c.go", "package main\n", "fix: store id\n\nMission: m-dddddddd")
	if _, errb, code := hookGit(t, home, work, hookStoreEnv(t, home, "COMMANDEM_ROADMAP_STORE="+store, "COMMANDEM_AGENT_RUN=1"), "push", "-q", "origin", "main"); code == 0 {
		t.Fatalf("store env honored inside an agent run\n%s", errb)
	}
	writeF(t, filepath.Join(sdir, ".store-id"), "project=hookproj\nroot=/somewhere/else\n")
	if _, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main"); code == 0 {
		t.Fatalf("a store entry stamped for another repository was accepted\n%s", errb)
	}
	stampStore(t, sdir, "hookproj", work)
	writeF(t, filepath.Join(sdir, "missions", "m-dddddddd.toml"), missionToml("m-ffffffff", "now"))
	if _, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main"); code == 0 {
		t.Fatalf("a Mission file whose id field differs was accepted\n%s", errb)
	}
	// A lookalike commandem earlier on PATH must not name a store. The forged
	// entry is fully valid (marker, stamp, matching id), so only the pinned
	// binary lookup stands between it and acceptance.
	writeF(t, filepath.Join(sdir, "missions", "m-dddddddd.toml"), missionToml("m-dddddddd", "now"))
	fake := t.TempDir()
	writeF(t, filepath.Join(fake, "commandem"), "#!/bin/sh\necho "+sdir+"\n")
	if err := os.Chmod(filepath.Join(fake, "commandem"), 0o755); err != nil {
		t.Fatal(err)
	}
	pinless := hookStoreEnv(t, home, "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.Remove(filepath.Join(home, "go", "bin", "commandem")); err != nil {
		t.Fatal(err)
	}
	if _, errb, code := hookGit(t, home, work, pinless, "push", "-q", "origin", "main"); code == 0 {
		t.Fatalf("a commandem found on PATH named a store\n%s", errb)
	}
	// Without the store configured the store-only id is refused (default unchanged).
	if _, errb, code := hookGit(t, home, work, hookStoreEnv(t, home), "push", "-q", "origin", "main"); code == 0 {
		t.Fatalf("store-only id accepted with no store configured\n%s", errb)
	}
}

func TestRoadmapRestampIsDryRunAndOwnerOnly(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	if _, stderr, code := storeRun(t, c, nil, "alpha", "--add", "Seed", "--status", "now"); code != 0 {
		t.Fatal(stderr)
	}
	if _, stderr, code := storeRun(t, c, nil, "migrate", "alpha", "--apply"); code != 0 {
		t.Fatal(stderr)
	}
	store := filepath.Join(c.home, "store")
	if _, stderr, code := storeRun(t, c, nil, "migrate-store", "alpha", "--to", store, "--apply"); code != 0 {
		t.Fatalf("migrate-store: %s", stderr)
	}
	out, stderr, code := storeRun(t, c, nil, "migrate-store", "alpha", "--to", store, "--restamp")
	if code != 0 || !strings.Contains(out, "Dry run") {
		t.Fatalf("restamp without --apply must be a dry run (exit %d): %s %s", code, out, stderr)
	}
	for _, marker := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		if _, stderr, code := storeRun(t, c, []string{marker}, "migrate-store", "alpha", "--to", store, "--restamp", "--apply"); code == 0 || !strings.Contains(stderr, "refused") {
			t.Fatalf("%s: restamp not refused (exit %d): %s", marker, code, stderr)
		}
	}
	if _, stderr, code := storeRun(t, c, nil, "migrate-store", "alpha", "--to", store, "--restamp", "--from-key", "other"); code == 0 {
		t.Fatalf("restamp of a missing entry accepted: %s", stderr)
	}
}
