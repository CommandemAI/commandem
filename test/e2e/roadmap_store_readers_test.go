package e2e

// Roadmap store readers (Mission m-a402af0f, repo switch step 2). The pre-push
// hook already resolves Mission files through the configured store; these cases
// pin the other readers (commit-msg, the ticket-stamp prepare-commit-msg hook,
// roadmap-guard.sh, land-small.sh and the split verbs). Each case configures a
// store, has NO in-tree roadmap, and must still find the Mission. Every reader
// shares the pre-push rules: a pinned install of the binary names the store
// (never PATH), the entry's .store-id stamp must name this repository, the
// Mission file's own id field must equal its name, and a symlink is not a file.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// newReaderStore builds <home>/store/<key>/roadmap for work: marker, stamp and
// the given Mission files (id -> body). The in-tree roadmap stays absent.
func newReaderStore(t *testing.T, home, work, key string, missions map[string]string) (store, sdir string) {
	t.Helper()
	store = filepath.Join(home, "store")
	sdir = filepath.Join(store, key, "roadmap")
	if err := os.MkdirAll(filepath.Join(sdir, "missions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sdir, "campaigns"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(sdir, "roadmap.toml"), "schema = 1\nlayout = \"split-v1\"\n")
	for id, body := range missions {
		writeF(t, filepath.Join(sdir, "missions", id+".toml"), body)
	}
	stampStore(t, sdir, key, work)
	return store, sdir
}

func readerCommit(t *testing.T, home, work string, env []string, msg string) (string, int) {
	t.Helper()
	_, errb, code := hookGit(t, home, work, env, "commit", "-q", "--allow-empty", "-m", msg)
	return errb, code
}

func TestCommitMsgResolvesMissionThroughStore(t *testing.T) {
	home, work := newCommitMsgRepo(t)
	store, sdir := newReaderStore(t, home, work, "msgproj", map[string]string{
		"m-dddddddd": missionToml("m-dddddddd", "now"),
	})
	env := hookStoreEnv(t, home, "COMMANDEM_ROADMAP_STORE="+store)

	if errb, code := readerCommit(t, home, work, env, "chore: store mission\n\nMission: m-dddddddd"); code != 0 {
		t.Fatalf("trailer naming a store Mission refused (exit %d)\n%s", code, errb)
	}
	// Control: an id found nowhere is refused once a store is configured.
	errb, code := readerCommit(t, home, work, env, "chore: unknown\n\nMission: m-eeeeeeee")
	if code == 0 || !strings.Contains(errb, "m-eeeeeeee") {
		t.Fatalf("unknown id accepted with a store configured: exit=%d\n%s", code, errb)
	}
	// Forgery controls, same as pre-push. An agent run ignores the env store and
	// a stamp naming another repository is not a store at all: either way no
	// store resolves, the hook is back to its default (it checks no ids) and
	// must NOT claim the id resolved through the store.
	if errb, code := readerCommit(t, home, work, hookStoreEnv(t, home, "COMMANDEM_ROADMAP_STORE="+store, "COMMANDEM_AGENT_RUN=1"), "chore: x\n\nMission: m-dddddddd"); code != 0 || strings.Contains(errb, "resolved only through") {
		t.Fatalf("store env honored inside an agent run (exit %d)\n%s", code, errb)
	}
	writeF(t, filepath.Join(sdir, ".store-id"), "project=msgproj\nroot=/somewhere/else\n")
	if errb, code := readerCommit(t, home, work, env, "chore: x\n\nMission: m-dddddddd"); code != 0 || strings.Contains(errb, "resolved only through") {
		t.Fatalf("a store entry stamped for another repository was trusted (exit %d)\n%s", code, errb)
	}
	stampStore(t, sdir, "msgproj", work)
	writeF(t, filepath.Join(sdir, "missions", "m-dddddddd.toml"), missionToml("m-ffffffff", "now"))
	if _, code := readerCommit(t, home, work, env, "chore: x\n\nMission: m-dddddddd"); code == 0 {
		t.Fatal("a Mission file whose id field differs was accepted")
	}
	writeF(t, filepath.Join(sdir, "missions", "m-dddddddd.toml"), missionToml("m-dddddddd", "now"))
	// A symlinked Mission file is not a Mission file.
	if err := os.Remove(filepath.Join(sdir, "missions", "m-dddddddd.toml")); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(home, "elsewhere.toml")
	writeF(t, real, missionToml("m-dddddddd", "now"))
	if err := os.Symlink(real, filepath.Join(sdir, "missions", "m-dddddddd.toml")); err != nil {
		t.Fatal(err)
	}
	if _, code := readerCommit(t, home, work, env, "chore: x\n\nMission: m-dddddddd"); code == 0 {
		t.Fatal("a symlinked Mission file was accepted")
	}
	// Default unchanged: with no store configured the commit-msg hook never
	// validated ids (pre-push does), so an unknown id still passes here.
	if errb, code := readerCommit(t, home, work, hookStoreEnv(t, home), "chore: no store\n\nMission: m-eeeeeeee"); code != 0 {
		t.Fatalf("no store configured must leave commit-msg unchanged (exit %d)\n%s", code, errb)
	}
}

func TestTicketStampReadsStoreMission(t *testing.T) {
	home := t.TempDir()
	work := newHookRepo(t, home, "stampproj", "name = \"stampproj\"\nmanifest_schema = 2\n")
	installTicketStamp(t, work)
	store, sdir := newReaderStore(t, home, work, "stampproj", map[string]string{
		"m-dddddddd": missionToml("m-dddddddd", "now") + "issue = 31\n",
		"m-cccccccc": "schema = 1\norder = 1\nid = \"m-cccccccc\"\ntitle = \"t\"\nstatus = \"next\"\nissue = 77\n",
	})
	env := hookStoreEnv(t, home, "COMMANDEM_ROADMAP_STORE="+store)

	commitFile(t, home, work, "a.go", "package main\n", "chore: seed")
	_, errb, code := hookGit(t, home, work, env, "commit", "-q", "--allow-empty", "-m", "feat: stamped from store")
	if code != 0 {
		t.Fatalf("commit: %s", errb)
	}
	msg := lastMessage(t, home, work)
	if !strings.Contains(msg, "#31") || strings.Contains(msg, "#77") {
		t.Fatalf("feat commit not stamped #31 from the store Mission:\n%s", msg)
	}
	// Controls: no store configured, an agent run, a foreign stamp and a
	// mismatched id field all stamp nothing.
	for name, e := range map[string][]string{
		"no store":  hookStoreEnv(t, home),
		"agent run": hookStoreEnv(t, home, "COMMANDEM_ROADMAP_STORE="+store, "COMMANDEM_AGENT_RUN=1"),
	} {
		hookGit(t, home, work, e, "commit", "-q", "--allow-empty", "-m", "feat: "+name)
		if strings.Contains(lastMessage(t, home, work), "Ticket:") {
			t.Fatalf("%s: stamped a store Mission", name)
		}
	}
	writeF(t, filepath.Join(sdir, ".store-id"), "project=stampproj\nroot=/somewhere/else\n")
	hookGit(t, home, work, env, "commit", "-q", "--allow-empty", "-m", "feat: foreign")
	if strings.Contains(lastMessage(t, home, work), "Ticket:") {
		t.Fatal("stamped from a store entry naming another repository")
	}
	stampStore(t, sdir, "stampproj", work)
	writeF(t, filepath.Join(sdir, "missions", "m-dddddddd.toml"), missionToml("m-ffffffff", "now")+"issue = 31\n")
	hookGit(t, home, work, env, "commit", "-q", "--allow-empty", "-m", "feat: mismatched")
	if strings.Contains(lastMessage(t, home, work), "Ticket:") {
		t.Fatal("stamped from a Mission file whose id field differs")
	}
}

func TestRoadmapGuardReadsStoreCampaignsAndMissions(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newGuardRepo(t, home, "guardproj", "name = \"guardproj\"\nmanifest_schema = 2\n")
	store, sdir := newReaderStore(t, home, work, "guardproj", map[string]string{
		"m-dddddddd": missionToml("m-dddddddd", "now") + "campaign = \"Real campaign\"\n",
	})
	writeF(t, filepath.Join(sdir, "campaigns", "c-11111111.toml"),
		"schema = 1\norder = 1\nid = \"c-11111111\"\ntitle = \"Real campaign\"\nstatus = \"now\"\n")
	env := hookStoreEnv(t, home, "COMMANDEM_ROADMAP_STORE="+store)
	stageFile(t, home, work, "commandem.toml", "name = \"guardproj\"\nmanifest_schema = 2\n# touched\n")

	out, errb, code := runGuard(t, home, work, t.TempDir(), env...)
	if code != 0 || !strings.Contains(out, "roadmap guard: ok") {
		t.Fatalf("a manifest whose roadmap lives in the store was refused (exit %d)\n%s\n%s", code, out, errb)
	}
	// Control: a store Mission naming a Campaign that does not exist is a
	// dangling reference, exactly as in-tree.
	writeF(t, filepath.Join(sdir, "missions", "m-dddddddd.toml"), missionToml("m-dddddddd", "now")+"campaign = \"Missing campaign\"\n")
	if out, errb, code := runGuard(t, home, work, t.TempDir(), env...); code == 0 || !strings.Contains(errb, "Missing campaign") {
		t.Fatalf("a dangling store Campaign reference passed (exit %d)\n%s\n%s", code, out, errb)
	}
	// Control: no store configured, the old refusal stands (schema 2 needs the
	// in-tree marker).
	if _, errb, code := runGuard(t, home, work, t.TempDir(), hookStoreEnv(t, home)...); code == 0 {
		t.Fatalf("schema 2 without a marker and without a store passed\n%s", errb)
	}
}

// landSmallRepo builds a repo with main and a branch holding one commit whose
// trailer names mission.
func landSmallRepo(t *testing.T, home, mission string) (work string) {
	t.Helper()
	work = filepath.Join(home, "Code", "landproj")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	writeF(t, filepath.Join(work, "a.txt"), "a\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-qm", "chore: init")
	mustHookGit(t, home, work, "checkout", "-q", "-b", "agent/x")
	writeF(t, filepath.Join(work, "b.txt"), "b\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-qm", "docs: change\n\nMission: "+mission)
	mustHookGit(t, home, work, "checkout", "-q", "main")
	return work
}

func runLandSmall(t *testing.T, home, work string, env []string) (string, int) {
	t.Helper()
	// A stub commandem on PATH keeps the run light: the script's own slot and
	// window calls fail fast and never start a build.
	stub := t.TempDir()
	writeF(t, filepath.Join(stub, "commandem"), "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(filepath.Join(stub, "commandem"), 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "land-small.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", script, "agent/x")
	cmd.Dir = work
	cmd.Env = append([]string{
		"HOME=" + home,
		"PATH=" + stub + string(os.PathListSeparator) + os.Getenv("PATH"),
		"GIT_CONFIG_NOSYSTEM=1",
		"TMPDIR=" + t.TempDir(),
	}, env...)
	out, _ := cmd.CombinedOutput()
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	return string(out), code
}

func TestLandSmallResolvesCarriedMissionThroughStore(t *testing.T) {
	if _, err := os.Stat(filepath.Join("..", "..", "scripts", "land-small.sh")); err != nil {
		t.Skip("scripts/land-small.sh is private tooling, withheld from the public export")
	}
	home := t.TempDir()
	work := landSmallRepo(t, home, "m-dddddddd")
	store, _ := newReaderStore(t, home, work, "landproj", map[string]string{
		"m-dddddddd": missionToml("m-dddddddd", "now"),
	})
	env := hookStoreEnv(t, home, "COMMANDEM_ROADMAP_STORE="+store)
	out, _ := runLandSmall(t, home, work, env)
	if !strings.Contains(out, "PASS 8") || !strings.Contains(out, "1 through the roadmap store") {
		t.Fatalf("a carried Mission held in the store did not pass the preflight:\n%s", out)
	}
	// Control: a carried id found in neither the branch, main nor the store.
	work2 := landSmallRepo(t, t.TempDir(), "m-eeeeeeee")
	home2 := filepath.Dir(filepath.Dir(work2))
	store2, _ := newReaderStore(t, home2, work2, "landproj", nil)
	out, code := runLandSmall(t, home2, work2, hookStoreEnv(t, home2, "COMMANDEM_ROADMAP_STORE="+store2))
	if code == 0 || !strings.Contains(out, "land-small: Mission m-eeeeeeee") {
		t.Fatalf("an unresolvable carried Mission was not refused (exit %d):\n%s", code, out)
	}
	// A trailer with trailing text, or several ids on one line, is checked id
	// by id the way commit-msg reads it.
	for _, trailer := range []string{"m-eeeeeeee (see notes)", "m-dddddddd, m-eeeeeeee"} {
		home3 := t.TempDir()
		work3 := landSmallRepo(t, home3, trailer)
		store3, _ := newReaderStore(t, home3, work3, "landproj", map[string]string{
			"m-dddddddd": missionToml("m-dddddddd", "now"),
		})
		out, code := runLandSmall(t, home3, work3, hookStoreEnv(t, home3, "COMMANDEM_ROADMAP_STORE="+store3))
		if code == 0 || !strings.Contains(out, "land-small: Mission m-eeeeeeee") {
			t.Fatalf("trailer %q hid an unresolvable id (exit %d):\n%s", trailer, code, out)
		}
	}
	// Default unchanged: no store configured, no preflight line at all.
	out, _ = runLandSmall(t, home, work, hookStoreEnv(t, home))
	if strings.Contains(out, "PASS 8") || strings.Contains(out, "FAIL 8") {
		t.Fatalf("the store preflight ran with no store configured:\n%s", out)
	}
}

func TestRoadmapPortAndResolveNameTheStore(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	for _, args := range [][]string{
		{"alpha", "--add", "Seed", "--status", "now"},
		{"migrate", "alpha", "--apply"},
	} {
		if _, stderr, code := storeRun(t, c, nil, args...); code != 0 {
			t.Fatalf("%v: %s", args, stderr)
		}
	}
	store := filepath.Join(c.home, "store")
	if _, stderr, code := storeRun(t, c, []string{"COMMANDEM_ROADMAP_STORE=" + store}, "migrate-store", "alpha", "--to", store, "--apply", "--remove-in-tree"); code != 0 {
		t.Fatalf("migrate-store: %s", stderr)
	}
	env := []string{"COMMANDEM_ROADMAP_STORE=" + store}
	_, stderr, code := storeRun(t, c, env, "port", "alpha", "--primary")
	if code == 0 || !strings.Contains(stderr, "roadmap store") {
		t.Fatalf("port with a store active must refuse and name the store (exit %d): %s", code, stderr)
	}
	out, stderr, code := storeRun(t, c, env, "resolve", "alpha", "--primary")
	if code != 0 || !strings.Contains(out, "roadmap store") {
		t.Fatalf("resolve with a store active must say where the roadmap lives (exit %d): %s %s", code, out, stderr)
	}
	// Default unchanged: no store, the plain message stands.
	c2 := newCLI(t)
	c2.gitRepo("beta")
	if out, _, code := storeRun(t, c2, nil, "resolve", "beta", "--primary"); code != 0 || strings.Contains(out, "roadmap store") {
		t.Fatalf("resolve with no store changed: exit %d %s", code, out)
	}
}

// A normal repo (in-tree roadmap present) must never start a commandem process
// from the ticket-stamp hook: the hook stays dependency-free there. The pinned
// binary is a fake that records any call.
func TestTicketStampSpawnsNoCommandemWithInTreeRoadmap(t *testing.T) {
	home := t.TempDir()
	work := newHookRepo(t, home, "stampproj", "name = \"stampproj\"\n")
	seedSplitHookRoadmap(t, home, work)
	installTicketStamp(t, work)
	calls := filepath.Join(home, "fake-commandem-calls")
	pin := filepath.Join(home, "go", "bin")
	if err := os.MkdirAll(pin, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(pin, "commandem"), "#!/bin/sh\necho \"$@\" >> "+calls+"\nexit 1\n")
	if err := os.Chmod(filepath.Join(pin, "commandem"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, errb, code := hookGit(t, home, work, nil, "commit", "-q", "--allow-empty", "-m", "feat: in-tree stamp")
	if code != 0 {
		t.Fatalf("commit: %s", errb)
	}
	if msg := lastMessage(t, home, work); !strings.Contains(msg, "#12") {
		t.Fatalf("in-tree Mission not stamped #12:\n%s", msg)
	}
	if data, err := os.ReadFile(calls); err == nil {
		t.Fatalf("the hook started commandem with an in-tree roadmap: %s", data)
	}
}
