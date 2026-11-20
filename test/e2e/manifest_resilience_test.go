package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Mission m-b84cffa0: a commandem.toml with git conflict markers must not
// stall a project. These cases run the real binary with a private HOME.

const resilienceBlockStart = "# >>> commandem roadmap (managed: edit missions in the Commandem app or `commandem roadmap`) >>>\n"
const resilienceBlockEnd = "# <<< commandem roadmap <<<\n"

func resilienceMission(id, title string) string {
	return "[[mission]]\nid = \"" + id + "\"\ntitle = \"" + title + "\"\nstatus = \"now\"\n"
}

func resilienceManifest(name, middle string) string {
	return "name = \"" + name + "\"\nworking_dir = \".\"\n\n[policy]\ndeny = [\"make deploy\"]\n\n" +
		resilienceBlockStart + resilienceMission("m-00000001", "base") + middle + resilienceBlockEnd
}

func resilienceConflict(ours, theirs string) string {
	return "\n<<<<<<< HEAD\n" + ours + "=======\n" + theirs + ">>>>>>> feature\n"
}

func resilienceProject(t *testing.T, c *cli, name, manifest string) string {
	t.Helper()
	root := filepath.Join(c.home, "projects", name)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "commandem.toml")
	if err := os.WriteFile(path, []byte(resilienceManifest(name, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, d, code := policySourceRun(c, "add", root); code != 0 {
		t.Fatalf("register: %d %s", code, d)
	}
	if manifest != "" {
		if err := os.WriteFile(path, []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func resilienceVerdict(t *testing.T, c *cli, project, command string) (verdict, stderr string, code int) {
	t.Helper()
	out, d, code := policySourceRun(c, "policy", "test", command, project, "--json")
	var p struct {
		Verdict string `json:"verdict"`
	}
	_ = json.Unmarshal([]byte(out), &p)
	return p.Verdict, d, code
}

func TestManifestConflictFallsBackToLastKnownGoodPolicy(t *testing.T) {
	c := newPolicySourceCLI(t)
	path := resilienceProject(t, c, "fallback-p", "")
	if v, _, code := resilienceVerdict(t, c, "fallback-p", "make deploy"); code != 0 || v != "deny" {
		t.Fatalf("healthy: verdict=%q code=%d", v, code)
	}
	bad := resilienceManifest("fallback-p", resilienceConflict(resilienceMission("m-aaaaaaaa", "a"), resilienceMission("m-bbbbbbbb", "b")))
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	v, diag, code := resilienceVerdict(t, c, "fallback-p", "make deploy")
	if code != 0 || v != "deny" {
		t.Fatalf("cached deny rule not enforced: verdict=%q code=%d diag=%q", v, code, diag)
	}
	if !strings.Contains(diag, "last-known-good") || !strings.Contains(diag, "git conflict markers from a merge at lines") {
		t.Errorf("fallback not announced on stderr: %q", diag)
	}
	if v, _, code := resilienceVerdict(t, c, "fallback-p", "printf harmless"); code != 0 || v != "allow" {
		t.Errorf("ordinary action under fallback: verdict=%q code=%d", v, code)
	}

	out, _, _ := policySourceRun(c, "health", "fallback-p", "--check", "policy_readable", "--json")
	if !strings.Contains(out, "last-known-good") || !strings.Contains(out, "lines") {
		t.Errorf("health does not carry the finding: %s", out)
	}
	dout, _, dcode := policySourceRun(c, "doctor", "--json")
	var doc struct {
		Problems []struct {
			Project, Kind, Message, Fix string
		} `json:"manifest_problems"`
	}
	if err := json.Unmarshal([]byte(dout), &doc); err != nil || len(doc.Problems) != 1 {
		t.Fatalf("doctor --json manifest_problems: %v %s", err, dout)
	}
	if dcode == 0 || doc.Problems[0].Kind != "conflict_markers" || !strings.Contains(doc.Problems[0].Message, "git conflict markers from a merge at lines") || !strings.Contains(doc.Problems[0].Fix, "roadmap repair") {
		t.Errorf("doctor finding: code=%d %+v", dcode, doc.Problems)
	}

	// Dry run writes nothing; --apply repairs; the policy loads cleanly again.
	if _, _, code := policySourceRun(c, "roadmap", "repair", "fallback-p", "--keep-both"); code != 0 {
		t.Fatalf("dry run exit %d", code)
	}
	if b, _ := os.ReadFile(path); string(b) != bad {
		t.Fatal("dry run modified the manifest")
	}
	if _, d, code := policySourceRun(c, "roadmap", "repair", "fallback-p", "--keep-both", "--apply"); code != 0 {
		t.Fatalf("apply exit %d: %s", code, d)
	}
	fixed, _ := os.ReadFile(path)
	if strings.Contains(string(fixed), "<<<<<<<") || !strings.Contains(string(fixed), "m-aaaaaaaa") || !strings.Contains(string(fixed), "m-bbbbbbbb") {
		t.Fatalf("repair lost a side or left markers:\n%s", fixed)
	}
	if v, diag, code := resilienceVerdict(t, c, "fallback-p", "make deploy"); code != 0 || v != "deny" || strings.Contains(diag, "last-known-good") {
		t.Errorf("after repair: verdict=%q code=%d diag=%q", v, code, diag)
	}
}

func TestManifestConflictWithoutCacheStillRefusesAndNamesLines(t *testing.T) {
	c := newPolicySourceCLI(t)
	path := resilienceProject(t, c, "nocache-p", "")
	if err := os.RemoveAll(supportPath(c.home, "policy_cache")); err != nil {
		t.Fatal(err)
	}
	bad := resilienceManifest("nocache-p", resilienceConflict(resilienceMission("m-aaaaaaaa", "a"), resilienceMission("m-bbbbbbbb", "b")))
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	out, diag, code := policySourceRun(c, "policy", "test", "printf harmless", "nocache-p", "--json")
	if code == 0 || strings.TrimSpace(out) != "" {
		t.Fatalf("no cache must refuse: code=%d out=%q", code, out)
	}
	if !strings.Contains(diag, "policy unavailable") || !strings.Contains(diag, "git conflict markers from a merge at lines 13-23") {
		t.Errorf("refusal does not name the cause and lines: %q", diag)
	}
}

func TestRoadmapRepairRefusesAConflictInsideAField(t *testing.T) {
	c := newPolicySourceCLI(t)
	inField := resilienceManifest("field-p", "")
	inField = strings.Replace(inField, "status = \"now\"\n", "<<<<<<< HEAD\nstatus = \"now\"\n=======\nstatus = \"done\"\n>>>>>>> feature\n", 1)
	path := resilienceProject(t, c, "field-p", inField)
	_, diag, code := policySourceRun(c, "roadmap", "repair", "field-p", "--keep-both", "--apply")
	if code == 0 || !strings.Contains(diag, "refusing to repair") {
		t.Fatalf("code=%d diag=%q", code, diag)
	}
	if b, _ := os.ReadFile(path); string(b) != inField {
		t.Error("a refused repair changed the file")
	}
}

func TestMergeDriverKeepsBothAppendedMissionsAndStillConflictsOnEdits(t *testing.T) {
	c := newCLI(t)
	repo := filepath.Join(c.home, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(baseEnv(c.home), "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e.com")
		out, err := cmd.CombinedOutput()
		if err != nil && args[0] != "merge" {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(repo, "commandem.toml"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	if out, _, code := c.run("merge-driver", "install", repo); code != 0 {
		t.Fatalf("install: %s", out)
	}
	// The driver must be the binary under test, not whatever is on PATH.
	git("config", "--local", "merge.commandem-roadmap.driver", binPath+" merge-driver roadmap %O %A %B %P")
	write(resilienceManifest("drv", ""))
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "feature")
	write(resilienceManifest("drv", resilienceMission("m-bbbbbbbb", "from feature")))
	git("commit", "-q", "-am", "feature mission")
	git("checkout", "-q", "main")
	write(resilienceManifest("drv", resilienceMission("m-aaaaaaaa", "from main")))
	git("commit", "-q", "-am", "main mission")
	git("merge", "feature", "-m", "merge")
	got, _ := os.ReadFile(filepath.Join(repo, "commandem.toml"))
	for _, want := range []string{"m-00000001", "m-aaaaaaaa", "m-bbbbbbbb"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("merged manifest lost %s:\n%s", want, got)
		}
	}
	if strings.Contains(string(got), "<<<<<<<") {
		t.Fatalf("clean append case left markers:\n%s", got)
	}

	// A real field edit on both sides still conflicts.
	git("checkout", "-q", "-b", "edit-a")
	write(strings.Replace(string(got), "title = \"base\"", "title = \"edited a\"", 1))
	git("commit", "-q", "-am", "edit a")
	git("checkout", "-q", "main")
	git("checkout", "-q", "-b", "edit-b")
	write(strings.Replace(string(got), "title = \"base\"", "title = \"edited b\"", 1))
	git("commit", "-q", "-am", "edit b")
	if out := git("merge", "edit-a", "-m", "merge"); !strings.Contains(out, "CONFLICT") {
		t.Fatalf("a field edit on both sides must conflict, got: %s", out)
	}
	got, _ = os.ReadFile(filepath.Join(repo, "commandem.toml"))
	if !strings.Contains(string(got), "<<<<<<<") {
		t.Errorf("real conflict lost its markers:\n%s", got)
	}
}

func TestConflictMarkersPreCommitGate(t *testing.T) {
	c := newCLI(t)
	repo := filepath.Join(c.home, "gate")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("../../scripts/git-hooks/conflict-markers.sh")
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) (string, int) {
		cmd := exec.Command(name, args...)
		cmd.Dir = repo
		cmd.Env = append(baseEnv(c.home), "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return string(out), code
	}
	run("git", "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "clean.toml"), []byte("a = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "quotes.md"), []byte("the marker <<<<<<< is quoted\n=======\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "commandem.toml"), []byte(resilienceManifest("g", resilienceConflict(resilienceMission("m-aaaaaaaa", "a"), resilienceMission("m-bbbbbbbb", "b")))), 0o644); err != nil {
		t.Fatal(err)
	}
	run("git", "add", "-A")
	if out, code := run(script, "clean.toml", "quotes.md"); code != 0 {
		t.Fatalf("clean and quoting files must pass: %d %s", code, out)
	}
	out, code := run(script, "clean.toml", "commandem.toml")
	if code == 0 || !strings.Contains(out, "commandem.toml") || !strings.Contains(out, "marker lines:") {
		t.Fatalf("marker file must be blocked: code=%d %s", code, out)
	}
	cmd := exec.Command(script, "commandem.toml")
	cmd.Dir = repo
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_SKIP_CONFLICT_CHECK=1")
	if err := cmd.Run(); err != nil {
		t.Errorf("escape hatch refused: %v", err)
	}
}

// The writers must refuse an unparseable commandem.toml and leave it byte for
// byte as it was, even while a cached policy is carrying the project.
func TestWritersRefuseAConflictedManifest(t *testing.T) {
	c := newPolicySourceCLI(t)
	path := resilienceProject(t, c, "writers-p", "")
	if v, _, code := resilienceVerdict(t, c, "writers-p", "make deploy"); code != 0 || v != "deny" {
		t.Fatalf("healthy: %q %d", v, code)
	}
	bad := resilienceManifest("writers-p", resilienceConflict(resilienceMission("m-aaaaaaaa", "a"), resilienceMission("m-bbbbbbbb", "b")))
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"roadmap", "writers-p", "--add", "new mission"},
		{"policy", "add", "deny", "make nuke", "writers-p"},
		{"policy", "add", "ask", "make ship", "writers-p"},
	} {
		if _, d, code := policySourceRun(c, args...); code == 0 {
			t.Errorf("%v succeeded on a conflicted manifest (stderr %q)", args, d)
		}
		if b, _ := os.ReadFile(path); string(b) != bad {
			t.Fatalf("%v modified the conflicted manifest", args)
		}
	}
	cmd := exec.Command(binPath, "manifest", "writers-p", "--write")
	cmd.Env = append(baseEnv(c.home), "PATH="+filepath.Join(c.home, "empty-provider-path"), "COMMANDEM_NO_DOTENV=1")
	cmd.Stdin = strings.NewReader(`{"agent":"claude"}`)
	if err := cmd.Run(); err == nil {
		t.Error("manifest --write succeeded on a conflicted manifest")
	}
	if b, _ := os.ReadFile(path); string(b) != bad {
		t.Fatal("manifest --write modified the conflicted manifest")
	}
}
