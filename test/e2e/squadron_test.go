package e2e

// e2e for `commandem squadron`: the real binary, a private HOME, no
// COMMANDEM_* environment unless a case sets it. Lanes in the field are
// subagents with only Bash and an arbitrary cwd, so every case runs from a cwd
// that is not a registered project.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func squadronFile(c *cli, id string) string {
	return supportPath(c.home, "squadrons", id+".json")
}

func squadronNew(t *testing.T, c *cli, project string, extra ...string) string {
	t.Helper()
	args := append([]string{"squadron", "new", project, "--title", "Beta signing", "--as", "coordinator"}, extra...)
	out, stderr, code := c.run(args...)
	if code != 0 {
		t.Fatalf("squadron new: %d %s", code, stderr)
	}
	id := strings.TrimSpace(out)
	if !strings.HasPrefix(id, "sq-") {
		t.Fatalf("new must print only the id on stdout, got %q", out)
	}
	return id
}

func squadronShowJSON(t *testing.T, c *cli, id string) map[string]any {
	t.Helper()
	out, stderr, code := c.run("squadron", "show", id, "--json")
	if code != 0 {
		t.Fatalf("show: %d %s", code, stderr)
	}
	var r struct {
		Squadron map[string]any `json:"squadron"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Squadron == nil {
		t.Fatalf("show --json must carry the named key squadron: %v\n%s", err, out)
	}
	return r.Squadron
}

func squadronMember(t *testing.T, sq map[string]any, name string) map[string]any {
	t.Helper()
	ms, _ := sq["members"].([]any)
	for _, m := range ms {
		if mm, _ := m.(map[string]any); mm["id"] == name {
			return mm
		}
	}
	t.Fatalf("member %q not listed in %v", name, sq["members"])
	return nil
}

// ageHeartbeats rewrites every member heartbeat in the squadron file into the
// past: the clock cannot be injected into a real binary, so time passing is the
// one thing the test edits on disk.
func ageHeartbeats(t *testing.T, path string, by time.Duration) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for _, m := range doc["members"].([]any) {
		mm := m.(map[string]any)
		ts, _ := time.Parse(time.RFC3339Nano, mm["heartbeat_at"].(string))
		mm["heartbeat_at"] = ts.Add(-by).UTC().Format(time.RFC3339Nano)
	}
	out, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSquadronJoinBeatLeaveFromAnyCwdAndStaleLaneStaysListed(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	elsewhere := t.TempDir() // not a project, not a workbench

	if out, e, code := c.runInDir(elsewhere, "squadron", "join", "--squadron", id, "--as", "sub-sign", "--role", "builder", "--task", "Sign helper binaries", "--agent", "claude", "--model", "sonnet", "--in-process"); code != 0 {
		t.Fatalf("join: %d %s %s", code, out, e)
	}
	if _, e, code := c.runInDir(elsewhere, "squadron", "join", "--squadron", id, "--as", "sub-docs", "--role", "research", "--task", "reading Sparkle docs", "--in-process"); code != 0 {
		t.Fatalf("join 2: %d %s", code, e)
	}
	if _, e, code := c.runInDir(elsewhere, "squadron", "beat", "--squadron", id, "--as", "sub-sign", "--task", "Sign the app bundle"); code != 0 {
		t.Fatalf("beat: %d %s", code, e)
	}
	if _, e, code := c.runInDir(elsewhere, "squadron", "beat", "--squadron", id, "--as", "nobody"); code == 0 || !strings.Contains(e, "commandem: ") || !strings.Contains(e, "join") {
		t.Fatalf("beat of an unknown member must fail naming join, got %d %q", code, e)
	}

	// Time passes. sub-sign beats again, sub-docs never does.
	ageHeartbeats(t, squadronFile(c, id), 25*time.Minute)
	if _, e, code := c.runInDir(elsewhere, "squadron", "beat", "--squadron", id, "--as", "sub-sign", "--task", "Notarize the pkg"); code != 0 {
		t.Fatalf("beat after age: %d %s", code, e)
	}

	sq := squadronShowJSON(t, c, id)
	docs := squadronMember(t, sq, "sub-docs")
	if docs["staleness"] != "stale" || docs["task"] != "reading Sparkle docs" || docs["status"] != "running" {
		t.Fatalf("a silent lane must stay listed, stale, with its last task: %v", docs)
	}
	if !strings.Contains(docs["why"].(string), "silent 25m") {
		t.Fatalf("stale row must explain itself: %v", docs["why"])
	}
	if s := squadronMember(t, sq, "sub-sign"); s["staleness"] != "fresh" || s["task"] != "Notarize the pkg" {
		t.Fatalf("beating lane: %v", s)
	}

	// ls --json carries the named key and the stale count.
	out, _, code := c.run("squadron", "ls", "--json")
	var ls struct {
		Squadrons []struct {
			ID      string `json:"id"`
			Summary struct {
				Stale int `json:"stale"`
			} `json:"summary"`
		} `json:"squadrons"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &ls) != nil || len(ls.Squadrons) != 1 || ls.Squadrons[0].Summary.Stale != 2 { // sub-docs and the coordinator, who never beat
		t.Fatalf("ls: %d %s", code, out)
	}

	if _, e, code := c.runInDir(elsewhere, "squadron", "leave", "--squadron", id, "--as", "sub-sign", "--done"); code != 0 {
		t.Fatalf("leave: %d %s", code, e)
	}
	sq = squadronShowJSON(t, c, id)
	done := squadronMember(t, sq, "sub-sign")
	if done["status"] != "done" {
		t.Fatalf("leave --done: %v", done)
	}
	if g, _ := done["grade"].(map[string]any); g == nil || g["label"] != "done (claimed)" {
		t.Fatalf("done with no check must read claimed, never plain done: %v", done["grade"])
	}

	if _, e, code := c.run("squadron", "close", id); code != 0 {
		t.Fatalf("close: %d %s", code, e)
	}
	out, _, _ = c.run("squadron", "ls")
	if !strings.Contains(out, "No squadron is running.") {
		t.Fatalf("a closed squadron leaves ls: %q", out)
	}
	if out, _, _ = c.run("squadron", "ls", "--all"); !strings.Contains(out, id) || !strings.Contains(out, "closed") {
		t.Fatalf("ls --all lists closed: %q", out)
	}
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "late"); code == 0 || !strings.Contains(e, "closed") {
		t.Fatalf("a closed squadron refuses joins: %d %s", code, e)
	}
}

func TestSquadronStalePreferenceChangesThreshold(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "w", "--task", "x"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	ageHeartbeats(t, squadronFile(c, id), 7*time.Minute)
	if m := squadronMember(t, squadronShowJSON(t, c, id), "w"); m["staleness"] != "fresh" {
		t.Fatalf("7m is fresh under the 10 minute default: %v", m["staleness"])
	}
	if _, e, code := c.run("prefs", "--set", "squadron_stale_minutes", "2"); code != 0 {
		t.Fatalf("prefs: %d %s", code, e)
	}
	if m := squadronMember(t, squadronShowJSON(t, c, id), "w"); m["staleness"] != "stale" {
		t.Fatalf("7m must be stale at a 2 minute threshold: %v", m["staleness"])
	}
}

func TestSquadronDuplicateClaimWarnsAndProceeds(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "claude-1", "--claim", "signing"); code != 0 || strings.Contains(e, "warning") {
		t.Fatalf("first claim: %d %s", code, e)
	}
	out, e, code := c.run("squadron", "join", "--squadron", id, "--as", "sub-sign", "--claim", "signing")
	if code != 0 {
		t.Fatalf("a duplicate claim must exit 0, got %d %s", code, e)
	}
	if !strings.Contains(e, `commandem: warning: unit "signing" is already claimed by claude-1`) {
		t.Fatalf("warning must reach stderr: %q", e)
	}
	if strings.Contains(out, "warning") {
		t.Fatalf("warning leaked to stdout: %q", out)
	}
	sq := squadronShowJSON(t, c, id)
	if len(squadronMember(t, sq, "sub-sign")["claims"].([]any)) != 1 {
		t.Fatal("claim was not recorded")
	}
	events := sq["events"].([]any)
	found := false
	for _, ev := range events {
		if ev.(map[string]any)["kind"] == "claim_overlap" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no claim_overlap event: %v", events)
	}
	if ov := sq["overlaps"].([]any); len(ov) != 1 {
		t.Fatalf("overlap not derived: %v", ov)
	}
	// The answer can be remembered: --always saves it and the warning stops.
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "third", "--claim", "signing", "--always"); code != 0 || !strings.Contains(e, "remembered") {
		t.Fatalf("always: %d %s", code, e)
	}
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "fourth", "--claim", "signing"); code != 0 || strings.Contains(e, "warning") {
		t.Fatalf("a remembered answer must not warn again: %d %s", code, e)
	}
}

func TestSquadronStopRefusedInUnattendedRunButBeatAllowed(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "a", "--in-process"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		if _, e, code := c.runEnv([]string{env}, "squadron", "beat", "--squadron", id, "--as", "a", "--task", "still working"); code != 0 {
			t.Fatalf("beat must work under %s: %d %s", env, code, e)
		}
		out, e, code := c.runEnv([]string{env}, "squadron", "stop", id, "--member", "a")
		if code == 0 || out != "" || !strings.HasPrefix(e, "commandem: ") || !strings.Contains(e, "unattended") {
			t.Fatalf("stop must be refused under %s with clean stdout: %d %q %q", env, code, out, e)
		}
	}
	if m := squadronMember(t, squadronShowJSON(t, c, id), "a"); m["stop_requested_at"] != nil {
		t.Fatalf("a refused stop must write nothing: %v", m)
	}
}

func TestSquadronNewerSchemaRefusedAndCorruptQuarantined(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	dir := filepath.Dir(squadronFile(c, "sq-00000000"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	newer := filepath.Join(dir, "sq-0000beef.json")
	body := `{"schema_version": 99, "id": "sq-0000beef", "title": "future", "project": "alpha", "created_at": "2026-11-18T00:00:00Z", "members": [], "future_field": 1}`
	if err := os.WriteFile(newer, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	_, e, code := c.run("squadron", "join", "--squadron", "sq-0000beef", "--as", "a")
	if code == 0 || !strings.Contains(e, "newer") || !strings.HasPrefix(e, "commandem: ") {
		t.Fatalf("a newer-schema file must refuse the write: %d %q", code, e)
	}
	if b, _ := os.ReadFile(newer); string(b) != body {
		t.Fatalf("a refused write changed the file:\n%s", b)
	}

	bad := filepath.Join(dir, "sq-0000dead.json")
	if err := os.WriteFile(bad, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, e, code := c.run("squadron", "show", "sq-0000dead", "--json")
	if code == 0 || out != "" || !strings.HasPrefix(e, "commandem: ") {
		t.Fatalf("a corrupt file reads as empty with a clean stdout: %d %q %q", code, out, e)
	}
	if _, err := os.Stat(bad + ".corrupt"); err != nil {
		t.Fatalf("corrupt file was not quarantined: %v", err)
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("corrupt file was left in place to be overwritten")
	}
}

func spawnSleeper(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("sleep", "300")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	return cmd
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// reaped waits for the child so a killed sleeper is not a zombie that still
// answers kill(0).
func reaped(cmd *exec.Cmd) bool {
	done := make(chan struct{})
	go func() { _, _ = cmd.Process.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(5 * time.Second):
		return false
	}
}

func TestSquadronStopMemberKillsOnlyItsRecordedPid(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	victim, bystander := spawnSleeper(t), spawnSleeper(t)
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "claude-4", "--pid", strconv.Itoa(victim.Process.Pid)); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "claude-5", "--pid", strconv.Itoa(bystander.Process.Pid)); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "sub-docs", "--in-process"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}

	out, _, code := c.run("squadron", "stop", id, "--member", "claude-4", "--dry-run", "--json")
	if code != 0 || !alive(victim.Process.Pid) || !strings.Contains(out, `"killed"`) {
		t.Fatalf("dry run must plan a kill and do nothing: %d %s", code, out)
	}

	if _, e, code := c.run("squadron", "stop", id, "--member", "claude-4"); code != 0 {
		t.Fatalf("stop: %d %s", code, e)
	}
	if !reaped(victim) {
		t.Fatal("the recorded pid is still running")
	}
	if !alive(bystander.Process.Pid) {
		t.Fatal("stop killed a process that was not the recorded pid")
	}
	sq := squadronShowJSON(t, c, id)
	if m := squadronMember(t, sq, "claude-4"); m["status"] != "stopped" || m["left_at"] == nil {
		t.Fatalf("killed member: %v", m)
	}

	// An in-process lane gets a stop note, and nothing else is stopped.
	out, e, code := c.run("squadron", "stop", id, "--member", "sub-docs", "--json")
	if code != 0 || !strings.Contains(out, `"note"`) {
		t.Fatalf("in-process stop must write a note: %d %s %s", code, out, e)
	}
	sq = squadronShowJSON(t, c, id)
	if m := squadronMember(t, sq, "sub-docs"); m["stop_requested_at"] == nil || m["left_at"] != nil {
		t.Fatalf("a note records the request but does not end the lane: %v", m)
	}
	if !alive(bystander.Process.Pid) {
		t.Fatal("note stop killed an unrelated process")
	}

	// A reused pid is never killed: record a start time that cannot match.
	b, _ := os.ReadFile(squadronFile(c, id))
	var doc map[string]any
	_ = json.Unmarshal(b, &doc)
	for _, m := range doc["members"].([]any) {
		if mm := m.(map[string]any); mm["id"] == "claude-5" {
			mm["pid_started"] = "Mon Jan  1 00:00:00 2001"
		}
	}
	nb, _ := json.Marshal(doc)
	_ = os.WriteFile(squadronFile(c, id), nb, 0o600)
	out, _, _ = c.run("squadron", "stop", id, "--member", "claude-5", "--json")
	if !strings.Contains(out, `"refused"`) || !alive(bystander.Process.Pid) {
		t.Fatalf("a pid whose start time changed must be refused: %s", out)
	}
}

func TestSquadronStopAllConfirmsOnceAndCloses(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	a, b := spawnSleeper(t), spawnSleeper(t)
	for name, p := range map[string]*exec.Cmd{"a": a, "b": b} {
		if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", name, "--pid", strconv.Itoa(p.Process.Pid)); code != 0 {
			t.Fatalf("join: %d %s", code, e)
		}
	}
	// No confirmation on stdin: nothing is stopped.
	if _, e, code := c.run("squadron", "stop", id, "--all"); code == 0 || !strings.Contains(e, "not confirmed") {
		t.Fatalf("stop --all must ask: %d %s", code, e)
	}
	if !alive(a.Process.Pid) || !alive(b.Process.Pid) {
		t.Fatal("an unconfirmed stop --all killed something")
	}
	// One confirmation that can be remembered.
	if _, e, code := c.runStdin("y\n", "squadron", "stop", id, "--all", "--always"); code != 0 || !strings.Contains(e, "remembered") {
		t.Fatalf("confirmed stop --all: %d %s", code, e)
	}
	if !reaped(a) || !reaped(b) {
		t.Fatal("members still running after stop --all")
	}
	if sq := squadronShowJSON(t, c, id); sq["open"] != false {
		t.Fatalf("stop --all closes the squadron: %v", sq["open"])
	}
	// The saved answer means the next squadron stops without a prompt.
	id2 := squadronNew(t, c, "alpha")
	d := spawnSleeper(t)
	if _, e, code := c.run("squadron", "join", "--squadron", id2, "--as", "d", "--pid", strconv.Itoa(d.Process.Pid)); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	if _, e, code := c.run("squadron", "stop", id2, "--all"); code != 0 {
		t.Fatalf("a remembered answer must not ask again: %d %s", code, e)
	}
	if !reaped(d) {
		t.Fatal("remembered stop --all did not stop")
	}
}

func TestSquadronNewFromMissionFillsOpenTasks(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("alpha")
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \"alpha\"\n[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Ship signing\"\nstatus = \"now\"\n"+
		"[[mission.task]]\ntitle = \"Sign helpers\"\n[[mission.task]]\ntitle = \"Already done\"\ndone = true\n[[mission.task]]\ntitle = \"Notarize pkg\"\n")
	id := squadronNew(t, c, "alpha", "--mission", "m-1234abcd")
	sq := squadronShowJSON(t, c, id)
	if sq["mission_ref"] != "alpha@m-1234abcd" {
		t.Fatalf("mission_ref: %v", sq["mission_ref"])
	}
	planned, _ := sq["planned_tasks"].([]any)
	if len(planned) != 2 || planned[0].(map[string]any)["title"] != "Sign helpers" || planned[1].(map[string]any)["title"] != "Notarize pkg" {
		t.Fatalf("only the open tasks fill the launch: %v", planned)
	}
	ref := planned[1].(map[string]any)["ref"].(string)
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "w", "--task-ref", ref); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	if m := squadronMember(t, squadronShowJSON(t, c, id), "w"); m["task"] != "Notarize pkg" || m["task_ref"] != ref {
		t.Fatalf("join --task-ref must fill the task from the Mission: %v", m)
	}
	if _, e, code := c.run("squadron", "new", "alpha", "--title", "x", "--mission", "m-ffffffff"); code == 0 || !strings.Contains(e, "not found") {
		t.Fatalf("unknown Mission: %d %s", code, e)
	}
}

func TestSquadronWorkbenchTakeAutoJoinsOnlyWithEnv(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	path := squadronFile(c, id)

	before, _ := os.ReadFile(path)
	if _, e, code := c.run("workbench", "take", "claude", "alpha"); code != 0 {
		t.Fatalf("take: %d %s", code, e)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("without COMMANDEM_SQUADRON the squadron file must be untouched")
	}

	_, e, code := c.runEnv([]string{"COMMANDEM_SQUADRON=" + id, "COMMANDEM_TAKE_OWNER_PID=1"}, "workbench", "take", "codex", "alpha")
	if code != 0 {
		t.Fatalf("take: %d %s", code, e)
	}
	m := squadronMember(t, squadronShowJSON(t, c, id), "codex-1")
	if m["agent"] != "codex" || m["workbench_dir"] == nil || m["git_branch"] != "agent/codex-1" {
		t.Fatalf("take must join the slot's lane with its workbench and git state: %v", m)
	}
}

func TestSquadronDerivesGitOverlapAndSlotWait(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	var dirs [3]string
	for i, agent := range []string{"claude-1", "claude-2", "claude-3"} {
		out, e, code := c.run("workbench", "take", "claude", "alpha")
		if code != 0 {
			t.Fatalf("take %d: %d %s", i, code, e)
		}
		dirs[i] = strings.TrimSpace(out)
		_ = agent
	}
	touch := func(dir, file string) {
		writeF(t, filepath.Join(dir, file), "package main\n// "+file+"\n")
		for _, a := range [][]string{{"add", "-A"}, {"-c", "user.email=t@e.com", "-c", "user.name=t", "commit", "-qm", "work " + file}} {
			if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", a, err, out)
			}
		}
	}
	touch(dirs[0], "shared.go")
	touch(dirs[1], "shared.go")
	touch(dirs[2], "disjoint.go") // the control: no overlap with either
	for i, name := range []string{"one", "two", "three"} {
		args := []string{"squadron", "join", "--squadron", id, "--as", name, "--dir", dirs[i], "--task", "t"}
		if i == 1 {
			args = append(args, "--status", "waiting_build_slot", "--build-label", "swift-test-two")
		}
		if _, e, code := c.run(args...); code != 0 {
			t.Fatalf("join %s: %d %s", name, code, e)
		}
	}

	waiters := filepath.Join(c.home, "waiters")
	if err := os.MkdirAll(waiters, 0o755); err != nil {
		t.Fatal(err)
	}
	first, second := spawnSleeper(t), spawnSleeper(t)
	writeF(t, filepath.Join(waiters, "a"), "pid="+strconv.Itoa(first.Process.Pid)+"\nlabel=swift-test-one\ncwd=/elsewhere\n")
	time.Sleep(1100 * time.Millisecond) // ticket order is file age
	writeF(t, filepath.Join(waiters, "b"), "pid="+strconv.Itoa(second.Process.Pid)+"\nlabel=swift-test-two\ncwd="+dirs[1]+"\n")
	env := []string{"COMMANDEM_HEAVY_WAITERS_DIR=" + waiters}

	show := func() map[string]any {
		out, e, code := c.runEnv(env, "squadron", "show", id, "--json")
		if code != 0 {
			t.Fatalf("show: %d %s", code, e)
		}
		var r struct {
			Squadron map[string]any `json:"squadron"`
		}
		_ = json.Unmarshal([]byte(out), &r)
		return r.Squadron
	}
	sq := show()
	one := squadronMember(t, sq, "one")
	if one["git_branch"] != "agent/claude-1" || one["last_commit"] == nil || one["ahead"].(float64) != 1 {
		t.Fatalf("git state: %v", one)
	}
	ov := sq["overlaps"].([]any)
	if len(ov) != 1 {
		t.Fatalf("two worktrees on one file are one overlap and the disjoint control none: %v", ov)
	}
	members := ov[0].(map[string]any)["members"].([]any)
	if members[0] != "one" || members[1] != "two" || ov[0].(map[string]any)["paths"].([]any)[0] != "shared.go" {
		t.Fatalf("overlap: %v", ov[0])
	}
	two := squadronMember(t, sq, "two")
	if two["wait_position"].(float64) != 2 || two["wait_of"].(float64) != 2 {
		t.Fatalf("second ticket waits at 2 of 2: %v", two)
	}

	// Kill the first waiter: the second is promoted.
	_ = first.Process.Kill()
	_, _ = first.Process.Wait()
	two = squadronMember(t, show(), "two")
	if two["wait_position"].(float64) != 1 || two["wait_of"].(float64) != 1 {
		t.Fatalf("killing the first waiter must promote the second: %v", two)
	}
}

// A relaunch gives a chat lane a new process. The member recorded the old pid
// and a stable --session; while the same session has a live chat process in the
// lane ledger it reads restarted and running, never stopped.
func TestSquadronRestartedLaneReadsRestartedNotStopped(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	elsewhere := t.TempDir()

	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	live := exec.Command("sleep", "60")
	if err := live.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = live.Process.Kill(); _ = live.Wait() })

	if _, e, code := c.runInDir(elsewhere, "squadron", "join", "--squadron", id, "--as", "side", "--task", "chat lane",
		"--pid", strconv.Itoa(dead.Process.Pid), "--session", "sess-relaunch"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	ledger := supportPath(c.home, "chat_processes.json")
	announceLanesBinaryWrite(t, ledger, `[{"pid":`+strconv.Itoa(live.Process.Pid)+`,"project":"alpha","agent":"claude","address":"a1","session_id":"sess-relaunch","state":"idle"}]`)

	m := squadronMember(t, squadronShowJSON(t, c, id), "side")
	if m["status"] != "running" || m["restarted"] != true || !strings.Contains(m["why"].(string), "restarted") {
		t.Fatalf("a restarted lane must read restarted and running: %v", m)
	}

	// The session has no live process now: stopped, as before.
	announceLanesBinaryWrite(t, ledger, `[]`)
	m = squadronMember(t, squadronShowJSON(t, c, id), "side")
	if m["status"] != "stopped" || m["restarted"] == true {
		t.Fatalf("a lane with no live process for its session must read stopped: %v", m)
	}

	// A beat from the new process re-records the pid.
	if _, e, code := c.runInDir(elsewhere, "squadron", "beat", "--squadron", id, "--as", "side", "--pid", strconv.Itoa(live.Process.Pid)); code != 0 {
		t.Fatalf("beat --pid: %d %s", code, e)
	}
	if m = squadronMember(t, squadronShowJSON(t, c, id), "side"); m["status"] != "running" {
		t.Fatalf("a beat from the new pid must read running: %v", m)
	}
}
