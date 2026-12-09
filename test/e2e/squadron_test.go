package e2e

// e2e for `commandem squadron`: the real binary, a private HOME, no
// COMMANDEM_* environment unless a case sets it. Lanes in the field are
// subagents with only Bash and an arbitrary cwd, so every case runs from a cwd
// that is not a registered project.

import (
	"encoding/json"
	"fmt"
	"github.com/CommandemAI/commandem/internal/agents"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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

func TestSquadronAutoQueueConcurrentClaims(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("alpha")
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \"alpha\"\n[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Synthetic work\"\nstatus = \"now\"\n[[mission.task]]\ntitle = \"Only pending task\"\n")
	id := squadronNew(t, c, "alpha", "--mission", "m-1234abcd")
	if _, stderr, code := c.run("squadron", "queue", id, "--resume"); code != 0 {
		t.Fatalf("resume queue: exit %d: %s", code, stderr)
	}
	const workers = 8
	results := make(chan string, workers)
	for i := range workers {
		name := fmt.Sprintf("worker-%d", i)
		if _, stderr, code := c.run("squadron", "join", "--squadron", id, "--as", name); code != 0 {
			t.Fatalf("join %s: exit %d: %s", name, code, stderr)
		}
	}
	for i := range workers {
		go func(name string) {
			out, _, code := c.run("squadron", "claim", id, "--as", name)
			if code == 0 && strings.Contains(out, "Next: task") {
				results <- name
				return
			}
			results <- ""
		}(fmt.Sprintf("worker-%d", i))
	}
	var winners []string
	for range workers {
		if name := <-results; name != "" {
			winners = append(winners, name)
		}
	}
	if len(winners) != 1 {
		t.Fatalf("exactly one of %d child processes may claim the task: %v", workers, winners)
	}
	board := squadronShowJSON(t, c, id)
	tasks := board["planned_tasks"].([]any)
	task := tasks[0].(map[string]any)
	if task["state"] != "claimed" || task["claimed_by"] != winners[0] || task["attempts"] != float64(1) {
		t.Fatalf("durable claim disagrees with winner %s: %v", winners[0], task)
	}
	if _, stderr, code := c.run("squadron", "done", id, "--as", winners[0], "--task-ref", "1", "--attempt", "1"); code != 0 {
		t.Fatalf("complete only task: exit %d: %s", code, stderr)
	}
	done := squadronShowJSON(t, c, id)
	if done["finished_at"] == nil {
		t.Fatal("empty terminal board has no durable finish time")
	}
}

func TestSquadronLinkMovesStableOriginBetweenChats(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	c.gitRepo("bravo")
	id := squadronNew(t, c, "alpha", "--chat-address", "codex@old-runtime")
	oldTab, newTab := "alpha\x01tab:1", "alpha\x01tab:2"
	originEnv := []string{"COMMANDEM_CHAT_ADDRESS=codex@old-runtime", "COMMANDEM_CHAT_PREFERENCE_KEY=" + oldTab}
	if _, stderr, code := c.runEnv(originEnv, "squadron", "beat", "--squadron", id, "--as", "coordinator", "--task", "Review fixture"); code != 0 {
		t.Fatalf("upgrade origin on next write: exit %d: %s", code, stderr)
	}
	if row := squadronShowJSON(t, c, id); row["origin_chat_tab"] != oldTab {
		t.Fatalf("the live legacy origin did not acquire its stable identity: %v", row["origin_chat_tab"])
	}
	for range 2 {
		if _, stderr, code := c.run("squadron", "link", "alpha", id, "--chat", newTab, "--chat-address", "codex@new-runtime"); code != 0 {
			t.Fatalf("move board: exit %d: %s", code, stderr)
		}
	}
	moved := squadronShowJSON(t, c, id)
	if moved["origin_chat_tab"] != newTab {
		t.Fatalf("origin identity: got %v", moved["origin_chat_tab"])
	}
	count := 0
	for _, item := range moved["events"].([]any) {
		event := item.(map[string]any)
		if event["kind"] != "origin_chat_move" {
			continue
		}
		count++
		move := event["origin_move"].(map[string]any)
		if move["from_tab"] != oldTab || move["to_tab"] != newTab || move["to_label"] != "Tab 2" {
			t.Fatalf("move event failed to identify both sides: %v", move)
		}
	}
	if count != 1 {
		t.Fatalf("expected one durable move, got %d", count)
	}
	if _, stderr, code := c.run("squadron", "link", "alpha", id, "--chat", "bravo\x01tab:2"); code == 0 || !strings.Contains(stderr, "belongs to project") {
		t.Fatalf("another project's tab must be refused: exit %d: %s", code, stderr)
	}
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

func TestAdmiralReadsSquadronGateRegression(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	if _, stderr, code := c.run("squadron", "join", "--squadron", id, "--as", "builder"); code != 0 {
		t.Fatalf("join: %d %s", code, stderr)
	}
	path := squadronFile(c, id)
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var board map[string]any
	if err := json.Unmarshal(body, &board); err != nil {
		t.Fatal(err)
	}
	member := squadronMember(t, board, "builder")
	pass, fail := strings.Repeat("a", 40), strings.Repeat("b", 40)
	member["last_pass_head"] = pass
	member["gate_regression"] = map[string]any{
		"head": fail, "diff_stat": " check-input | 1 +", "at": time.Now().UTC(),
	}
	body, err = json.Marshal(board)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.run("admiral", "status", "--json")
	if code != 0 || !strings.Contains(out, `"trigger": "regressed_after_pass"`) ||
		!strings.Contains(out, `"source_ref": "squadron:`+id+`/builder"`) ||
		!strings.Contains(out, pass+".."+fail) {
		t.Fatalf("missing Squadron regression from status: %d %s %s", code, out, stderr)
	}
	out, stderr, code = c.run("admiral", "mute", "REGRESSED_AFTER_PASS", "--for", "1m", "--json")
	if code != 0 || !strings.Contains(out, `"trigger": "regressed_after_pass"`) {
		t.Fatalf("named trigger was not accepted by mute: %d %s %s", code, out, stderr)
	}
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

	if _, e, code := c.run("squadron", "close", "--force", id); code != 0 { // sub-docs is still running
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

func alive(pid int) bool { return agents.PIDAlive(pid) }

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

func TestSquadronStopAllConfirmsOnceAndClosesWhenEveryLaneEnded(t *testing.T) {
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
	// The coordinator has no process of its own, so it only got a request: the
	// squadron stays open until it leaves (owner decision 2026-11-19).
	if sq := squadronShowJSON(t, c, id); sq["open"] != true {
		t.Fatalf("stop --all must not close while a lane only has a request: %v", sq["open"])
	}
	if _, e, code := c.run("squadron", "leave", "--squadron", id, "--as", "coordinator", "--stopped", "asked"); code != 0 {
		t.Fatalf("leave: %d %s", code, e)
	}
	if _, e, code := c.run("squadron", "stop", id, "--all", "--yes"); code != 0 {
		t.Fatalf("second stop --all: %d %s", code, e)
	}
	if sq := squadronShowJSON(t, c, id); sq["open"] != false {
		t.Fatalf("once every lane ended or left, stop --all closes: %v", sq["open"])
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

// Mission m-004f079c Stage 1: a squadron created without a Mission is flagged
// (stderr names it, stdout stays the bare id) and stores no mission_ref; one
// created with a Mission is not flagged and is linked.
func TestSquadronNewWithoutMissionIsFlagged(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("alpha")
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \"alpha\"\n[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Ship signing\"\nstatus = \"now\"\n"+
		"[[mission.task]]\ntitle = \"Sign helpers\"\n")
	out, stderr, code := c.run("squadron", "new", "alpha", "--title", "No mission", "--as", "coordinator")
	if code != 0 || !strings.HasPrefix(strings.TrimSpace(out), "sq-") || strings.Contains(strings.TrimSpace(out), " ") {
		t.Fatalf("an unlinked squadron must still print only its id: %d %q", code, out)
	}
	if !strings.Contains(stderr, "has no Mission") {
		t.Fatalf("a squadron created without a Mission must be flagged on stderr, got %q", stderr)
	}
	if sq := squadronShowJSON(t, c, strings.TrimSpace(out)); sq["mission_ref"] != nil {
		t.Fatalf("an unlinked squadron stores no mission_ref: %v", sq["mission_ref"])
	}
	// Known-good control: a Mission-linked squadron is not flagged.
	_, stderr, code = c.run("squadron", "new", "alpha", "--title", "Linked", "--as", "coordinator", "--mission", "m-1234abcd")
	if code != 0 || strings.Contains(stderr, "has no Mission") {
		t.Fatalf("a Mission-linked squadron must not be flagged: %d %q", code, stderr)
	}
}

func TestSquadronWorkbenchTakeEnrollsInOpenSquadron(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")

	// No env: the project's single open squadron is inherited.
	out, e, code := c.run("workbench", "take", "claude", "alpha", "--json")
	if code != 0 {
		t.Fatalf("take: %d %s", code, e)
	}
	var r struct {
		Take map[string]any `json:"take"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Take["squadron"] != id {
		t.Fatalf("take must report the inherited squadron %s: %v %s", id, err, out)
	}
	if m := squadronMember(t, squadronShowJSON(t, c, id), "claude-1"); m["agent"] != "claude" || m["enrolled_by"] != "dispatch" {
		t.Fatalf("an env-less take must enroll the lane: %v", m)
	}

	// Explicit env still joins.
	_, e, code = c.runEnv([]string{"COMMANDEM_SQUADRON=" + id, "COMMANDEM_TAKE_OWNER_PID=1"}, "workbench", "take", "codex", "alpha")
	if code != 0 {
		t.Fatalf("take: %d %s", code, e)
	}
	m := squadronMember(t, squadronShowJSON(t, c, id), "codex-1")
	if m["enrolled_by"] != "fanout" {
		t.Fatalf("env enrollment is fanout: %v", m)
	}
	if m["agent"] != "codex" || m["workbench_dir"] == nil || m["git_branch"] != "agent/codex-1" {
		t.Fatalf("take must join the slot's lane with its workbench and git state: %v", m)
	}
}

func TestSquadronWorkbenchTakeSaysOutsideSquadron(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	out, e, code := c.run("workbench", "take", "claude", "alpha", "--json")
	if code != 0 {
		t.Fatalf("take: %d %s", code, e)
	}
	var r struct {
		Take map[string]any `json:"take"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Take["outside_squadron"] != true || r.Take["squadron"] != nil {
		t.Fatalf("no open squadron must read outside_squadron: %v %s", err, out)
	}
	if !strings.Contains(e, "outside any squadron") {
		t.Fatalf("stderr must say so: %q", e)
	}

	// Two open squadrons: never guess.
	squadronNew(t, c, "alpha")
	squadronNew(t, c, "alpha")
	out, e, code = c.run("workbench", "take", "claude", "alpha", "--json")
	if code != 0 || !strings.Contains(e, "2 open squadrons") || strings.Contains(out, `"squadron":`) {
		t.Fatalf("ambiguous project must not enroll: %d %q %s", code, e, out)
	}
}

func TestSquadronJoinByProjectInheritsOpenSquadron(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	if _, e, code := c.run("squadron", "join", "alpha", "--as", "chat-tab", "--task", "ad hoc"); code != 0 {
		t.Fatalf("join by project: %d %s", code, e)
	}
	if m := squadronMember(t, squadronShowJSON(t, c, id), "chat-tab"); m["task"] != "ad hoc" {
		t.Fatalf("project-only join must enroll in the open squadron: %v", m)
	}
}

func TestSquadronDerivesGitOverlapAndSlotWait(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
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
	// Created after the takes so the pool slots are not auto-enrolled; the
	// test's named members are the only ones compared.
	id := squadronNew(t, c, "alpha")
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

// ---- data fixes (Fable's squadron spec, 2026-11-19) ------------------------

func squadronStopJSON(t *testing.T, out string) map[string]any {
	t.Helper()
	var r struct {
		Stop map[string]any `json:"stop"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Stop == nil {
		t.Fatalf("stop --json must carry the named key stop: %v\n%s", err, out)
	}
	return r.Stop
}

func stopActions(stop map[string]any) map[string]string {
	got := map[string]string{}
	for _, m := range stop["members"].([]any) {
		mm := m.(map[string]any)
		got[mm["member"].(string)] = mm["action"].(string)
	}
	return got
}

// Owner decision 2026-11-19: with no recorded process, stop --all records
// requests and keeps the squadron open until the lanes leave.
func TestSquadronStopAllKeepsSquadronOpenWhenNoProcessIsRecorded(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	for _, n := range []string{"a", "b"} {
		if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", n, "--in-process"); code != 0 {
			t.Fatalf("join: %d %s", code, e)
		}
	}
	out, e, code := c.run("squadron", "stop", id, "--all", "--yes", "--json")
	if code != 0 {
		t.Fatalf("stop --all: %d %s", code, e)
	}
	stop := squadronStopJSON(t, out)
	acts := stopActions(stop)
	if acts["a"] != "note" || acts["b"] != "note" || acts["coordinator"] != "note" {
		t.Fatalf("every lane without a process reports note: %v", acts)
	}
	if stop["closed"] != false {
		t.Fatalf("a recorded request is not a stop: the squadron must stay open: %v", stop["closed"])
	}
	sq := squadronShowJSON(t, c, id)
	if sq["open"] != true {
		t.Fatal("the squadron closed after only recording notes")
	}
	if m := squadronMember(t, sq, "a"); m["stop_requested_at"] == nil || m["stop_mode"] != "note" {
		t.Fatalf("the request must be recorded on the member: %v", m)
	}
	// Once every lane leaves, a second stop --all has nothing live and closes.
	for _, n := range []string{"a", "b", "coordinator"} {
		if _, e, code := c.run("squadron", "leave", "--squadron", id, "--as", n, "--stopped", "asked"); code != 0 {
			t.Fatalf("leave: %d %s", code, e)
		}
	}
	if _, e, code := c.run("squadron", "stop", id, "--all", "--yes"); code != 0 {
		t.Fatalf("stop --all after leaving: %d %s", code, e)
	}
	if squadronShowJSON(t, c, id)["open"] != false {
		t.Fatal("with every lane gone the squadron should close")
	}
}

// A mix of one killed process and one note keeps the squadron open and reports
// each member.
func TestSquadronStopAllMixedKeepsOpenAndReportsEachMember(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	a := spawnSleeper(t)
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "a", "--pid", strconv.Itoa(a.Process.Pid)); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "b", "--in-process"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	out, e, code := c.run("squadron", "stop", id, "--all", "--yes", "--json")
	if code != 0 {
		t.Fatalf("stop: %d %s", code, e)
	}
	stop := squadronStopJSON(t, out)
	acts := stopActions(stop)
	if acts["a"] != "killed" || acts["b"] != "note" || stop["closed"] != false {
		t.Fatalf("acts %v closed %v", acts, stop["closed"])
	}
	if !reaped(a) {
		t.Fatal("the recorded process was not stopped")
	}
}

func squadronDeliveryFixture(t *testing.T) (c *cli, env []string, project string) {
	t.Helper()
	c = newCLI(t)
	project = "stopnote-fixture"
	support := filepath.Join(c.home, "support")
	emptyBin := filepath.Join(c.home, "empty-bin")
	if err := os.Mkdir(emptyBin, 0o700); err != nil {
		t.Fatal(err)
	}
	env = []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "PATH=" + emptyBin, "NO_COLOR=1"}
	if out, e, code := c.runEnv(env, "add", c.gitRepo(project)); code != 0 {
		t.Fatalf("add: %d %s %s", code, out, e)
	}
	return c, env, project
}

func TestSquadronStopNoteDeliveredToCoordinatorChatAddress(t *testing.T) {
	c, env, project := squadronDeliveryFixture(t)
	const coord = "claude@33333333-3333-4333-8333-333333333333"
	// The coordinator's lane is resolved live on every delivery, so its ledger
	// row names a real process and that process's real start time.
	coordPID := spawnSleeper(t).Process.Pid
	raw, _ := json.Marshal([]map[string]any{{"pid": coordPID, "lstart": agents.ProcLstart(coordPID), "project": project,
		"agent": "claude", "preferenceKey": project + "\x01tab:coord", "address": coord, "state": "idle"}})
	announceLanesBinaryWrite(t, filepath.Join(c.home, "support", "chat_processes.json"), string(raw))

	out, e, code := c.runEnv(env, "squadron", "new", project, "--title", "Delivery", "--as", "coordinator", "--chat-address", coord)
	if code != 0 {
		t.Fatalf("new: %d %s", code, e)
	}
	id := strings.TrimSpace(out)
	if _, e, code := c.runEnv(env, "squadron", "join", "--squadron", id, "--as", "sub", "--in-process"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	out, e, code = c.runEnv(env, "squadron", "stop", id, "--member", "sub", "--json")
	if code != 0 {
		t.Fatalf("stop: %d %s", code, e)
	}
	detail := stopActionDetail(t, out, "sub")
	if !strings.Contains(detail, "delivered to the coordinator at "+coord) {
		t.Fatalf("the stop note must report delivered: %q", detail)
	}
	// Control: a coordinator with no recorded address cannot be reached, and the
	// output says so instead of claiming delivery.
	out2, e, code := c.runEnv(env, "squadron", "new", project, "--title", "Undeliverable", "--as", "coordinator2")
	if code != 0 {
		t.Fatalf("new: %d %s", code, e)
	}
	id2 := strings.TrimSpace(out2)
	_, _, _ = c.runEnv(env, "squadron", "join", "--squadron", id2, "--as", "sub", "--in-process")
	out, _, _ = c.runEnv(env, "squadron", "stop", id2, "--member", "sub", "--json")
	if d := stopActionDetail(t, out, "sub"); !strings.Contains(d, "not delivered") {
		t.Fatalf("no address must read not delivered: %q", d)
	}
}

func TestSquadronStopNoteGoesToSuccessorAfterHandoff(t *testing.T) {
	c, env, project := squadronDeliveryFixture(t)
	const creator = "claude@33333333-3333-4333-8333-333333333333"
	const successor = "claude@44444444-4444-4444-8444-444444444444"
	// Lanes are resolved live. The creator is this test process, the parent of
	// every CLI call, so the CLI authenticates as the coordinator that may
	// enroll another lane by key; the successor is a separate live process.
	creatorPID, successorPID := os.Getpid(), spawnSleeper(t).Process.Pid
	raw, err := json.Marshal([]map[string]any{
		{"pid": creatorPID, "lstart": agents.ProcLstart(creatorPID), "project": project,
			"agent": "claude", "preferenceKey": project + "\x01tab:creator", "address": creator, "state": "idle"},
		{"pid": successorPID, "lstart": agents.ProcLstart(successorPID), "project": project,
			"agent": "claude", "preferenceKey": project + "\x01tab:successor", "address": successor, "state": "idle"},
	})
	if err != nil {
		t.Fatal(err)
	}
	announceLanesBinaryWrite(t, filepath.Join(c.home, "support", "chat_processes.json"), string(raw))
	run := func(args ...string) string {
		t.Helper()
		out, errOut, code := c.runEnv(env, args...)
		if code != 0 {
			t.Fatalf("%v: %d %s", args, code, errOut)
		}
		return out
	}
	id := strings.TrimSpace(run("squadron", "new", project, "--title", "Handoff", "--as", "creator", "--chat-address", creator))
	run("squadron", "join", "--squadron", id, "--as", "successor", "--lane-key", project+"|tab:successor")
	run("squadron", "join", "--squadron", id, "--as", "sub", "--in-process")
	run("squadron", "handoff", project, "--squadron", id, "--to", "successor")
	detail := stopActionDetail(t, run("squadron", "stop", id, "--member", "sub", "--json"), "sub")
	dir := filepath.Join(c.home, "support", "announce")
	files, err := os.ReadDir(dir)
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
	if note.To != successor || !strings.Contains(note.Message, `stop only lane "sub"`) {
		t.Fatalf("stop note must target the successor and only stop sub: %+v (reported %q)", note, detail)
	}
}

func stopActionDetail(t *testing.T, out, member string) string {
	t.Helper()
	for _, m := range squadronStopJSON(t, out)["members"].([]any) {
		if mm := m.(map[string]any); mm["member"] == member {
			s, _ := mm["detail"].(string)
			return s
		}
	}
	t.Fatalf("member %q not in stop output: %s", member, out)
	return ""
}

func TestSquadronChatAddressFromEnvAndFlagWins(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	env := []string{"COMMANDEM_CHAT_ADDRESS=claude@env-lane"}
	if _, e, code := c.runEnv(env, "squadron", "join", "--squadron", id, "--as", "viaenv"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	// Since lane keys, a join may not name another lane's address with a bare
	// flag: only the verified caller's own address, or a --lane-key enrollment
	// by the verified coordinator, can bind a chat address to a member.
	if _, e, code := c.runEnv(env, "squadron", "join", "--squadron", id, "--as", "viaflag", "--chat-address", "claude@flag-lane"); code == 0 ||
		!strings.Contains(e, "joining another chat lane requires --as and --lane-key") {
		t.Fatalf("a flag naming another lane must be refused with the lane-key message: %d %s", code, e)
	}
	sq := squadronShowJSON(t, c, id)
	if m := squadronMember(t, sq, "viaenv"); m["chat_address"] != "claude@env-lane" {
		t.Fatalf("env default: %v", m["chat_address"])
	}
	for _, m := range sq["members"].([]any) {
		if m.(map[string]any)["id"] == "viaflag" {
			t.Fatalf("a refused join must not record the member: %v", m)
		}
	}
	// A coordinator created from a chat records that chat's address.
	out, e, code := c.runEnv(env, "squadron", "new", "alpha", "--title", "From a chat", "--as", "boss")
	if code != 0 {
		t.Fatalf("new: %d %s", code, e)
	}
	if m := squadronMember(t, squadronShowJSON(t, c, strings.TrimSpace(out)), "boss"); m["chat_address"] != "claude@env-lane" {
		t.Fatalf("new must record the creating chat's address: %v", m["chat_address"])
	}
	// A beat corrects the address; an unrelated beat leaves it alone.
	if _, e, code := c.run("squadron", "beat", "--squadron", id, "--as", "viaenv", "--chat-address", "claude@moved"); code != 0 {
		t.Fatalf("beat: %d %s", code, e)
	}
	if m := squadronMember(t, squadronShowJSON(t, c, id), "viaenv"); m["chat_address"] != "claude@moved" {
		t.Fatalf("beat --chat-address: %v", m["chat_address"])
	}
}

func TestSquadronModelLabelCorrectableAndEnvFallbackAndNeverInferred(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	// An auto-join from a wrapper that passes no flags, as heavy.sh does.
	if _, e, code := c.runEnv([]string{"COMMANDEM_SQUADRON_AGENT=claude", "COMMANDEM_SQUADRON_MODEL=opus"},
		"squadron", "beat", "--squadron", id, "--as", "claude-8", "--auto-join", "--status", "running"); code != 0 {
		t.Fatalf("auto-join: %d %s", code, e)
	}
	// A wrapper with no environment reports nothing, and nothing is inferred.
	if _, e, code := c.run("squadron", "beat", "--squadron", id, "--as", "claude-9", "--auto-join", "--status", "running"); code != 0 {
		t.Fatalf("auto-join: %d %s", code, e)
	}
	sq := squadronShowJSON(t, c, id)
	if m := squadronMember(t, sq, "claude-8"); m["agent"] != "claude" || m["model"] != "opus" || m["model_source"] != "reported" {
		t.Fatalf("env fallback: %v", m)
	}
	m9 := squadronMember(t, sq, "claude-9")
	if m9["model"] != nil || m9["model_source"] != nil {
		t.Fatalf("an unreported model must stay empty, never inferred from the slot name: %v", m9)
	}
	// Beat corrects the label.
	if _, e, code := c.run("squadron", "beat", "--squadron", id, "--as", "claude-9", "--agent", "claude", "--model", "sonnet", "--account", "work"); code != 0 {
		t.Fatalf("beat: %d %s", code, e)
	}
	m9 = squadronMember(t, squadronShowJSON(t, c, id), "claude-9")
	if m9["model"] != "sonnet" || m9["agent"] != "claude" || m9["account"] != "work" || m9["model_source"] != "reported" {
		t.Fatalf("beat must correct agent/model/account: %v", m9)
	}
}

func TestSquadronCoordinatorAutoBeatOnlyForCoordinator(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha") // coordinator is "coordinator"
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "builder"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	silent := func() float64 {
		m := squadronMember(t, squadronShowJSON(t, c, id), "coordinator")
		return m["silent_seconds"].(float64)
	}
	ageHeartbeats(t, squadronFile(c, id), 25*time.Minute)
	// A builder's announce never beats for the coordinator.
	_, _, _ = c.runEnv([]string{"COMMANDEM_SQUADRON=" + id, "COMMANDEM_SQUADRON_MEMBER=builder"}, "announce", "--history")
	if s := silent(); s < 24*60 {
		t.Fatalf("a builder's verb must not beat for the coordinator: silent %vs", s)
	}
	// The coordinator's own announce does, silently.
	out, e, _ := c.runEnv([]string{"COMMANDEM_SQUADRON=" + id, "COMMANDEM_SQUADRON_MEMBER=coordinator"}, "announce", "--history")
	if s := silent(); s > 60 {
		t.Fatalf("the coordinator's announce must beat for it: silent %vs", s)
	}
	if strings.Contains(out+e, "squadron") {
		t.Fatalf("the auto-beat must be silent: %q %q", out, e)
	}
}

func TestSquadronLinkMissionFillsPlannedTasks(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("alpha")
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \"alpha\"\n[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Ship signing\"\nstatus = \"now\"\n"+
		"[[mission.task]]\ntitle = \"Sign helpers\"\n[[mission.task]]\ntitle = \"Notarize pkg\"\n")
	id := squadronNew(t, c, "alpha")
	if sq := squadronShowJSON(t, c, id); sq["mission_ref"] != nil {
		t.Fatalf("fixture should start unlinked: %v", sq["mission_ref"])
	}
	if _, e, code := c.run("squadron", "link", id, "--mission", "m-1234abcd"); code != 0 {
		t.Fatalf("link: %d %s", code, e)
	}
	sq := squadronShowJSON(t, c, id)
	if sq["mission_ref"] != "alpha@m-1234abcd" || len(sq["planned_tasks"].([]any)) != 2 {
		t.Fatalf("link must set the Mission and fill planned tasks: %v %v", sq["mission_ref"], sq["planned_tasks"])
	}
	if _, e, code := c.run("squadron", "link", id, "--mission", "m-ffffffff"); code == 0 || !strings.Contains(e, "not found") {
		t.Fatalf("unknown Mission: %d %s", code, e)
	}
}

func TestSquadronHandleResolvesRenamesAndRefusesAmbiguity(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	mk := func(title string) string {
		out, e, code := c.run("squadron", "new", "alpha", "--title", title, "--as", "coordinator")
		if code != 0 {
			t.Fatalf("new: %d %s", code, e)
		}
		return strings.TrimSpace(out)
	}
	beta, beta2 := mk("Beta week lanes"), mk("Beta week lanes")
	sign := mk("Signing sprint")
	if h := squadronShowJSON(t, c, beta)["handle"]; h != "beta-week" {
		t.Fatalf("handle: %v", h)
	}
	if h := squadronShowJSON(t, c, beta2)["handle"]; h != "beta-week-2" {
		t.Fatalf("clash suffix: %v", h)
	}
	// By handle, by name, by unique prefix, by unique substring, by id.
	for ref, want := range map[string]string{"beta-week-2": beta2, "signing-sprint": sign, "Signing sprint": sign, "signing": sign, "sprint": sign, sign: sign} {
		if sq := squadronShowJSON(t, c, ref); sq["id"] != want {
			t.Fatalf("ref %q resolved to %v, want %s", ref, sq["id"], want)
		}
	}
	// "beta-week" is an exact handle (not ambiguous with beta-week-2).
	if sq := squadronShowJSON(t, c, "beta-week"); sq["id"] != beta {
		t.Fatalf("exact handle must win over a longer prefix match: %v", sq["id"])
	}
	// "week" matches both beta squadrons: refuse and list them.
	_, e, code := c.run("squadron", "show", "week")
	if code == 0 || !strings.Contains(e, beta) || !strings.Contains(e, beta2) {
		t.Fatalf("an ambiguous ref must refuse and list candidates: %d %q", code, e)
	}
	// A lone positional that names a squadron works in project-less verbs too.
	if _, e, code := c.run("squadron", "rename", "signing", "--title", "Notarization push"); code != 0 {
		t.Fatalf("rename: %d %s", code, e)
	}
	sq := squadronShowJSON(t, c, sign)
	if sq["handle"] != "notarization-push" || sq["title"] != "Notarization push" || sq["id"] != sign {
		t.Fatalf("rename changes name and handle, never the id: %v", sq)
	}
	// Every --json output carries the handle.
	out, _, _ := c.run("squadron", "ls", "--json")
	if !strings.Contains(out, `"handle": "beta-week"`) && !strings.Contains(out, `"handle":"beta-week"`) {
		t.Fatalf("ls --json must carry handles: %s", out)
	}
}

func TestSquadronLsBriefSkipsGitAndStaysDecodable(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	// Any real git directory: the registered repo itself.
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "lane", "--dir", filepath.Join(c.home, "Code", "alpha")); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	type lsDoc struct {
		Squadrons []struct {
			ID      string           `json:"id"`
			Handle  string           `json:"handle"`
			Open    bool             `json:"open"`
			Members []map[string]any `json:"members"`
			Summary map[string]any   `json:"summary"`
		} `json:"squadrons"`
	}
	decode := func(args ...string) lsDoc {
		out, e, code := c.run(args...)
		if code != 0 {
			t.Fatalf("%v: %d %s", args, code, e)
		}
		var d lsDoc
		if err := json.Unmarshal([]byte(out), &d); err != nil || len(d.Squadrons) != 1 {
			t.Fatalf("decode %v: %v\n%s", args, err, out)
		}
		return d
	}
	full, brief := decode("squadron", "ls", "--json"), decode("squadron", "ls", "--json", "--brief")
	lane := func(d lsDoc) map[string]any {
		for _, m := range d.Squadrons[0].Members {
			if m["id"] == "lane" {
				return m
			}
		}
		t.Fatal("lane missing")
		return nil
	}
	if lane(full)["git_branch"] == nil {
		t.Fatalf("fixture: the full listing should observe git: %v", lane(full))
	}
	b := lane(brief)
	for _, k := range []string{"git_branch", "last_commit", "touched_paths", "ahead", "behind", "dirty"} {
		if b[k] != nil {
			t.Fatalf("brief must skip git observation, found %s: %v", k, b[k])
		}
	}
	if brief.Squadrons[0].ID != id || brief.Squadrons[0].Handle == "" || b["id"] != "lane" || b["status"] == nil || b["stop_mode"] == nil {
		t.Fatalf("brief keeps the same keys: %+v", brief.Squadrons[0])
	}
}

// A best-effort squadron note (here: COMMANDEM_SQUADRON names a squadron that
// does not exist) must go to stderr only; --json stdout stays one object.
func TestSquadronAutoJoinNoteNeverReachesJSONStdout(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	env := []string{"COMMANDEM_SQUADRON=sq-deadbeef", "COMMANDEM_SQUADRON_MEMBER=claude-1"}
	out, e, code := c.runEnv(env, "workbench", "take", "claude", "alpha", "--json")
	if code != 0 {
		t.Fatalf("take: %d %s", code, e)
	}
	var r struct {
		Take map[string]any `json:"take"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Take == nil {
		t.Fatalf("stdout must be only the JSON object: %v\n%s", err, out)
	}
	if !strings.Contains(e, "was not joined") {
		t.Fatalf("the note should be on stderr: %q", e)
	}
	// The coordinator auto-beat is silent on both streams.
	out, e, _ = c.runEnv(env, "announce", "--history", "--json")
	if strings.Contains(out+e, "squadron") {
		t.Fatalf("auto-beat must be silent: %q %q", out, e)
	}
}

// The expanded squadron view reads a per-member `workspace` object from
// `squadron show --json`: facts from the member's workbench, a reason when the
// folder is gone, and every pre-existing key unchanged.
func TestSquadronShowJSONCarriesWorkspace(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "lane", "--dir", repo, "--task", "t"); code != 0 {
		t.Fatalf("join lane: %d %s", code, e)
	}
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "ghost", "--dir", filepath.Join(c.home, "no-such-folder"), "--task", "t"); code != 0 {
		t.Fatalf("join ghost: %d %s", code, e)
	}
	writeF(t, filepath.Join(repo, "scratch.txt"), "x\n")
	sq := squadronShowJSON(t, c, id)
	members, _ := sq["members"].([]any)
	byID := map[string]map[string]any{}
	for _, m := range members {
		mm := m.(map[string]any)
		byID[mm["id"].(string)] = mm
	}
	lane, ghost := byID["lane"], byID["ghost"]
	if lane == nil || ghost == nil {
		t.Fatalf("members missing: %v", byID)
	}
	for _, k := range []string{"id", "status", "reported_status", "workbench_dir", "silent_seconds"} {
		if _, ok := lane[k]; !ok {
			t.Fatalf("existing key %q disappeared", k)
		}
	}
	ws, _ := lane["workspace"].(map[string]any)
	if ws == nil || ws["dir"] != repo || ws["branch"] == nil || ws["dirty_count"].(float64) < 1 {
		t.Fatalf("lane workspace: %v", lane["workspace"])
	}
	if gw, _ := ghost["workspace"].(map[string]any); gw == nil || gw["reason"] == nil || gw["branch"] != nil {
		t.Fatalf("ghost workspace must carry a reason only: %v", ghost["workspace"])
	}
}

func TestSquadronRecordsCallingChatSession(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	// A row binds a session only while its process identity matches (a reused
	// address must not inherit), so the fixture rows carry this live process.
	pid := os.Getpid()
	ledger := fmt.Sprintf(`[
		{"address":"codex@00000000-0000-4000-8000-000000000001","project":"alpha","session_id":"wrong","pid":%[1]d,"lstart":%[2]q},
		{"address":"codex@00000000-0000-4000-8000-000000000002","project":"alpha","session_id":"first","pid":%[1]d,"lstart":%[2]q},
		{"address":"codex@00000000-0000-4000-8000-000000000003","project":"alpha","session_id":"second","pid":%[1]d,"lstart":%[2]q}
	]`, pid, agents.ProcLstart(pid))
	writeF(t, supportPath(c.home, "chat_processes.json"), ledger)
	env := []string{"COMMANDEM_CHAT_ADDRESS=codex@00000000-0000-4000-8000-000000000002"}
	out, stderr, code := c.runEnv(env, "squadron", "new", "alpha", "--title", "Session binding", "--as", "lead")
	if code != 0 {
		t.Fatalf("new: %d %s", code, stderr)
	}
	id := strings.TrimSpace(out)
	check := func(member, session, address string) {
		t.Helper()
		m := squadronMember(t, squadronShowJSON(t, c, id), member)
		if m["session_id"] != session || m["chat_address"] != address {
			t.Errorf("%s = session %v address %v, want %s %s", member, m["session_id"], m["chat_address"], session, address)
		}
	}
	check("lead", "first", "codex@00000000-0000-4000-8000-000000000002")
	if _, e, code := c.runEnv(env, "squadron", "join", "--squadron", id, "--as", "peer"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	check("peer", "first", "codex@00000000-0000-4000-8000-000000000002")
	if _, e, code := c.runEnv([]string{"COMMANDEM_CHAT_ADDRESS=codex@00000000-0000-4000-8000-000000000003"}, "squadron", "beat", "--squadron", id, "--as", "lead"); code != 0 {
		t.Fatalf("beat: %d %s", code, e)
	}
	check("lead", "second", "codex@00000000-0000-4000-8000-000000000003")
}

func TestAnnounceLanesJSONCarriesLaneSquadrons(t *testing.T) {
	c := newCLI(t)
	out, e, code := c.run("announce", "--lanes", "--json")
	if code != 0 || !strings.Contains(out, `"lane_squadrons"`) {
		t.Fatalf("announce --lanes --json must carry lane_squadrons: %d %s %s", code, out, e)
	}
}

func TestSquadronJoinIfOpenReportsOutside(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	out, e, code := c.run("squadron", "join", "alpha", "--as", "tab-1", "--if-open", "--json")
	if code != 0 || !strings.Contains(out, `"outside_squadron": true`) && !strings.Contains(out, `"outside_squadron":true`) {
		t.Fatalf("no open squadron with --if-open: %d %s %s", code, out, e)
	}
	id := squadronNew(t, c, "alpha")
	if _, e, code := c.run("squadron", "join", "alpha", "--as", "tab-1", "--if-open", "--enrolled-by", "dispatch"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	if m := squadronMember(t, squadronShowJSON(t, c, id), "tab-1"); m["enrolled_by"] != "dispatch" {
		t.Fatalf("tab join must record dispatch: %v", m)
	}
}

// A Mission task added after launch reaches the board on a second link, and
// the existing rows keep their holder. Unassigned tasks say so.
func TestSquadronLinkSameMissionResyncsAndShowsHolders(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("alpha")
	base := "name = \"alpha\"\n[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Ship signing\"\nstatus = \"now\"\n" +
		"[[mission.task]]\ntitle = \"Sign helpers\"\n[[mission.task]]\ntitle = \"Notarize pkg\"\n"
	writeF(t, filepath.Join(dir, "commandem.toml"), base)
	id := squadronNew(t, c, "alpha", "--mission", "m-1234abcd")
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "w", "--task-ref", "1"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), base+"[[mission.task]]\ntitle = \"Publish notes\"\n")
	if _, e, code := c.run("squadron", "link", "alpha", id, "--mission", "m-1234abcd"); code != 0 {
		t.Fatalf("link: %d %s", code, e)
	}
	planned, _ := squadronShowJSON(t, c, id)["planned_tasks"].([]any)
	if len(planned) != 3 {
		t.Fatalf("the new Mission task must reach the board: %v", planned)
	}
	first, third := planned[0].(map[string]any), planned[2].(map[string]any)
	if first["holder"] != "w" || first["board_state"] != "claimed" {
		t.Fatalf("resync lost the holder: %v", first)
	}
	if third["board_state"] != "pending" || third["unassigned"] != true {
		t.Fatalf("an unassigned task must say so: %v", third)
	}
}

func TestSquadronHandoffRecordsAdditivelyAndIsRefusedUnattended(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	elsewhere := t.TempDir()
	if _, e, code := c.runInDir(elsewhere, "squadron", "join", "--squadron", id, "--as", "lander", "--role", "builder", "--task", "land batch", "--in-process"); code != 0 {
		t.Fatalf("join: %d %s", code, e)
	}
	if _, e, code := c.run("squadron", "handoff", "alpha", "--squadron", id, "--to", "ghost"); code == 0 || !strings.HasPrefix(e, "commandem: ") {
		t.Fatalf("a non-member must be refused on stderr, got %d %q", code, e)
	}
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		if out, e, code := c.runEnv([]string{env}, "squadron", "handoff", "alpha", "--squadron", id, "--to", "lander"); code == 0 || out != "" || !strings.Contains(e, "refused inside an unattended") {
			t.Fatalf("%s must refuse: %d %q %q", env, code, out, e)
		}
	}
	out, e, code := c.run("squadron", "handoff", "alpha", "--squadron", id, "--to", "lander", "--json")
	if code != 0 {
		t.Fatalf("handoff: %d %s", code, e)
	}
	var r struct {
		Handoff map[string]any `json:"handoff"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Handoff["from"] != "coordinator" || r.Handoff["to"] != "lander" {
		t.Fatalf("handoff --json must carry the named key handoff: %v\n%s", err, out)
	}
	if _, e, code := c.run("squadron", "handoff", "alpha", "--squadron", id, "--to", "lander"); code == 0 || !strings.Contains(e, "already the coordinator") {
		t.Fatalf("a repeat hand-off must be refused: %d %q", code, e)
	}
	sh := squadronShowJSON(t, c, id)
	if sh["coordinator"] != "coordinator" || sh["current_coordinator"] != "lander" {
		t.Fatalf("show --json keeps coordinator as the creator and adds current_coordinator: %v / %v", sh["coordinator"], sh["current_coordinator"])
	}
	if hs, _ := sh["handoffs"].([]any); len(hs) != 1 {
		t.Fatalf("show --json must carry the handoffs list: %v", sh["handoffs"])
	}
	if txt, _, code := c.run("squadron", "show", id); code != 0 || !strings.Contains(txt, "coordinator: lander (created by coordinator)") {
		t.Fatalf("text show must show both coordinators when they differ: %d %q", code, txt)
	}
	var raw map[string]any
	b, err := os.ReadFile(squadronFile(c, id))
	if err != nil || json.Unmarshal(b, &raw) != nil {
		t.Fatalf("read state: %v", err)
	}
	hs, _ := raw["handoffs"].([]any)
	if raw["coordinator"] != "coordinator" || len(hs) != 1 {
		t.Fatalf("the creation-time field must stay and the hand-off be appended: %v", raw)
	}
}
