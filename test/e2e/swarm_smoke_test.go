package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// TestSwarmSmoke is the S17 acceptance harness for the Swarms workspace
// (Mission 772, the swarms workspace design note (internal) section 11). It runs the REAL
// binary: a 5-worker orchestrate swarm on a throwaway scratch repo under an
// isolated COMMANDEM_HOME, every worker driven by a fake agent that does the
// arithmetic honestly (no tokens). The per-worker gate asserts the
// DELIVERABLE (`grep -qx 391 answer.txt`), never "the repo builds".
//
// A harness that can only say PASS validates nothing, so three controls are
// built in and asserted:
//
//	(a) w4 is asked for 17*24; the fake answers 408 honestly, so the 391 gate
//	    must reject it and the worker must come out NOT passed (graded fail);
//	(b) w5 is slow; it is stopped mid-run with a per-worker kill and must
//	    come out killed while w1-w3 are unaffected;
//	(c) the swarm totals (outcome snapshots) must equal the sum of the
//	    worker receipts.
//
// Pre-registered expectations: status finished, verdict partial, 3 passed.
func TestSwarmSmoke(t *testing.T) {
	skipUnlessDarwin(t, "the seatbelt sandbox-exec confinement (the product refuses unconfined agent runs and unconfined capture without it)")
	t.Parallel()
	if testing.Short() {
		t.Skip("swarm smoke harness spawns a real fan-out")
	}
	c := newCLI(t)
	support := filepath.Join(c.home, "support")
	agentLog := filepath.Join(c.home, "fake-agent.log")
	fake := writeArithmeticAgent(t, c.home, agentLog)
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_CLAUDE_BIN=" + fake, "COMMANDEM_AGENT_MEM_MB=0"}

	repo := scratchSwarmRepo(t, c, env, "swarmsmoke")

	task := "Write the answer to 17*23 into answer.txt (just the number) and commit."
	args := []string{"orchestrate", "swarmsmoke",
		"--task", task, "--task", task, "--task", task,
		"--task", "Write the answer to 17*24 into answer.txt (just the number) and commit.",
		"--task", "SLOW " + task,
		"--verify", "grep -qx 391 answer.txt",
		"--name", "smoke 17x23",
		"--fanout", "5", "--max-turns", "6",
		"--execute", "--yes", "--json"}
	cmd := exec.Command(binPath, args...)
	cmd.Env = append([]string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH")}, env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	st := swarm.OpenAt(filepath.Join(support, "swarms"))
	agentsPath := filepath.Join(support, "agents.json")

	// Control (b): wait for the slow worker (w5) to be executing with a run,
	// then stop exactly it, mid-run.
	slowRun := ""
	deadline := time.Now().Add(60 * time.Second)
	for slowRun == "" && time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("swarm exited before the slow worker could be stopped: %v\nstderr: %s", err, stderr.String())
		case <-time.After(200 * time.Millisecond):
		}
		recs, _ := st.List()
		if len(recs) != 1 {
			continue
		}
		w := recs[0].Worker("w5")
		if w == nil || w.RunID == "" {
			continue
		}
		if s, err := agents.LoadStoreAt(agentsPath); err == nil {
			if r := s.GetRun(w.RunID); r != nil && r.Phase == agents.Executing {
				slowRun = w.RunID
			}
		}
	}
	if slowRun == "" {
		t.Fatalf("slow worker never reached executing\nstderr: %s", stderr.String())
	}
	// Executing is committed BEFORE the agent spawns (the crash-safe phase
	// discipline), so it does not prove the slow worker's agent has run. Under
	// the full pre-push suite a fixed 1.5s wait expired first and w5 was killed
	// before its fake agent ever logged (4 distinct worktrees, want 5;
	// 2026-10-21). Wait for the treatment to be delivered to every worker --
	// five distinct worktrees in the fake agent's log -- then stop w5.
	for distinctAgentDirs(agentLog) < 5 {
		if time.Now().After(deadline) {
			t.Fatalf("only %d of 5 workers' agents ran before the deadline\nstderr: %s", distinctAgentDirs(agentLog), stderr.String())
		}
		time.Sleep(200 * time.Millisecond)
	}
	if out, errOut, code := c.runEnv(env, "kill", "--run", slowRun); code != 0 {
		t.Fatalf("kill --run %s exited %d: %s %s", slowRun, code, out, errOut)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("orchestrate failed: %v\nstderr: %s", err, stderr.String())
		}
	case <-time.After(120 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("swarm did not finish\nstderr: %s", stderr.String())
	}

	// The --json envelope names the swarm it launched.
	var env1 struct {
		SwarmID string `json:"swarm_id"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &env1); err != nil || !swarm.IsID(env1.SwarmID) {
		t.Fatalf("orchestrate --json lacks a swarm_id: %v\n%s", err, stdout.String())
	}
	rec, err := st.Load(env1.SwarmID)
	if err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStoreAt(agentsPath)
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(id string) (string, bool) {
		if r := store.GetRun(id); r != nil {
			return string(r.Phase), true
		}
		return "", false
	}
	status := swarm.Derive(rec, lookup, false)
	verdict := swarm.ComputeVerdict(rec, status, lookup)

	// Treatment delivered: the fake agent really ran, once per worker at
	// least, each in its own isolated worktree (never the scratch repo).
	dirs := map[string]bool{}
	f, err := os.Open(agentLog)
	if err != nil {
		t.Fatalf("fake agent never ran: %v", err)
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		dir, _, _ := strings.Cut(sc.Text(), "\t")
		if dir == repo {
			t.Fatalf("a worker ran in the scratch repo itself, not a worktree")
		}
		dirs[dir] = true
	}
	f.Close()
	if len(dirs) != 5 {
		t.Fatalf("fake agent ran in %d distinct worktrees, want 5", len(dirs))
	}

	// The report the owner would read (until S3 ships `swarm report`, the
	// harness prints the same facts from the record).
	var report strings.Builder
	report.WriteString("swarm " + rec.ID + " \"" + rec.Name + "\" status=" + string(status) + " verdict=" + string(verdict) + "\n")
	for _, w := range rec.Workers {
		phase, _ := lookup(w.RunID)
		o := w.Outcome
		if o == nil {
			o = &swarm.Outcome{}
		}
		report.WriteString("  " + w.ID + " phase=" + phase + " reason=" + o.Reason + " graded=" + o.Graded +
			" turns=" + itoa(o.Turns) + " branch=" + w.Branch + "\n")
	}
	t.Log("\n" + report.String())

	if rec.Origin != swarm.OriginOrchestrate || rec.Name != "smoke 17x23" || len(rec.Workers) != 5 {
		t.Fatalf("record header wrong: origin=%s name=%q workers=%d", rec.Origin, rec.Name, len(rec.Workers))
	}
	if status != swarm.StatusFinished || verdict != swarm.VerdictPartial {
		t.Fatalf("status/verdict = %s/%s, want finished/partial\n%s", status, verdict, report.String())
	}

	for _, id := range []string{"w1", "w2", "w3"} {
		w := rec.Worker(id)
		phase, _ := lookup(w.RunID)
		if !swarm.WorkerPassed(*w, phase) || w.Outcome.Graded != "pass" {
			t.Fatalf("%s should pass (unaffected by the stop):\n%s", id, report.String())
		}
		// The gate accepted the completion claim on the first turn: a correct
		// worker must not burn its turn budget (a sentinel the loop cannot
		// see would hide here as a "pass" at max-turns).
		if w.Outcome.Reason != "verified" || w.Outcome.Turns != 1 {
			t.Fatalf("%s ended %q after %d turns, want verified after 1:\n%s", id, w.Outcome.Reason, w.Outcome.Turns, report.String())
		}
		if got := gitShow(t, repo, w.Branch+":answer.txt"); got != "391" {
			t.Fatalf("%s branch %s answer.txt = %q, want 391", id, w.Branch, got)
		}
	}
	// Control (a): an honest wrong deliverable is rejected by the gate.
	w4 := rec.Worker("w4")
	phase4, _ := lookup(w4.RunID)
	if swarm.WorkerPassed(*w4, phase4) || w4.Outcome == nil || w4.Outcome.Graded != "fail" {
		t.Fatalf("control (a) failed: the wrong-answer worker was not rejected:\n%s", report.String())
	}
	if w4.Outcome.Reason != "max-turns" || w4.Outcome.Turns != 6 {
		t.Fatalf("control (a): the gate should have rejected every completion claim until the turn cap; got %q after %d turns", w4.Outcome.Reason, w4.Outcome.Turns)
	}
	if got := gitShow(t, repo, w4.Branch+":answer.txt"); got != "408" {
		t.Fatalf("control (a) premise broken: w4 wrote %q, want the honest 408", got)
	}
	// Control (b): the stopped worker is killed, and only it.
	w5 := rec.Worker("w5")
	if w5.RunID != slowRun {
		t.Fatalf("w5 run %s != the run we stopped %s", w5.RunID, slowRun)
	}
	if phase5, _ := lookup(w5.RunID); phase5 != string(agents.Killed) {
		t.Fatalf("control (b) failed: stopped worker phase = %s, want killed\n%s", phase5, report.String())
	}
	if w5.Outcome == nil || w5.Outcome.Turns < 1 || w5.Outcome.Turns >= 6 {
		t.Fatalf("control (b) premise broken: the stop did not land mid-run (turns=%v)", w5.Outcome)
	}

	// Control (c): swarm totals equal the sum of the worker receipts.
	var outCost float64
	outTurns := 0
	for _, w := range rec.Workers {
		if w.Outcome != nil {
			outCost += w.Outcome.CostUSD
			outTurns += w.Outcome.Turns
		}
	}
	var rcCost float64
	rcTurns, rcCount := 0, 0
	raw, err := os.ReadFile(filepath.Join(support, "receipts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var r agents.Receipt
		if json.Unmarshal([]byte(line), &r) != nil || r.SwarmID != rec.ID {
			continue
		}
		rcCount++
		rcCost += r.CostUSD
		rcTurns += r.Turns
	}
	if rcCount != 5 {
		t.Fatalf("control (c): %d receipts carry the swarm id, want 5", rcCount)
	}
	if outTurns != rcTurns || !closeEnough(outCost, rcCost) || outTurns == 0 {
		t.Fatalf("control (c) failed: totals turns=%d cost=%.4f != receipts turns=%d cost=%.4f", outTurns, outCost, rcTurns, rcCost)
	}
}

// writeArithmeticAgent writes a fake `claude` that does the task honestly: it
// evaluates the first A*B in the prompt into answer.txt (once), claims done,
// and costs $0.01 a turn. A task containing SLOW never claims done and takes a
// second per turn, so it is still mid-run when the harness stops it. Every
// invocation is logged (cwd + task head) as delivery evidence.
func writeArithmeticAgent(t *testing.T, dir, logPath string) string {
	t.Helper()
	bin := filepath.Join(dir, "fake-agent")
	script := `#!/bin/sh
eval "task=\${$#}"
printf '%s\t%s\n' "$PWD" "$(printf '%s' "$task" | head -c 100 | tr '\n\t' '  ')" >> '` + logPath + `'
case "$task" in *SLOW*) : > .slow ;; esac
expr=$(printf '%s' "$task" | grep -oE '[0-9]+\*[0-9]+' | head -1)
if [ -n "$expr" ] && [ ! -f answer.txt ]; then
  a=${expr%%\**}; b=${expr##*\*}
  echo $((a * b)) > answer.txt
fi
if [ -f .slow ]; then
  sleep 1
  printf '%s\n' '{"type":"result","subtype":"success","result":"still working","session_id":"sess-slow","total_cost_usd":0.01}'
else
  printf '%s\n' '{"type":"result","subtype":"success","result":"wrote answer.txt\nAUTOPILOT_DONE","session_id":"sess-fast","total_cost_usd":0.01}'
fi
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin
}

// scratchSwarmRepo is a throwaway git repo whose check_command is the same
// deliverable gate, registered under the isolated COMMANDEM_HOME.
func scratchSwarmRepo(t *testing.T, c *cli, env []string, name string) string {
	t.Helper()
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \""+name+"\"\ncheck_command = \"grep -qx 391 answer.txt\"\n")
	writeF(t, filepath.Join(dir, "README.md"), "scratch swarm smoke repo\n")
	for _, a := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.runEnv(env, "add", dir); code != 0 {
		t.Fatalf("add %s exited %d: %s", name, code, stderr)
	}
	return dir
}

func gitShow(t *testing.T, repo, spec string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "show", spec).CombinedOutput()
	if err != nil {
		t.Fatalf("git show %s: %v\n%s", spec, err, out)
	}
	return strings.TrimSpace(string(out))
}

func closeEnough(a, b float64) bool {
	d := a - b
	return d < 1e-9 && d > -1e-9
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// distinctAgentDirs counts the distinct working directories the fake agent
// has logged a run from (the first tab-separated field of each line).
func distinctAgentDirs(logPath string) int {
	b, err := os.ReadFile(logPath)
	if err != nil {
		return 0
	}
	dirs := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		if dir, _, ok := strings.Cut(line, "\t"); ok && dir != "" {
			dirs[dir] = true
		}
	}
	return len(dirs)
}
