package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

func privateDemoCLI(t *testing.T) (*cli, string, []string, string) {
	t.Helper()
	c := newCLI(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, child := range []string{"commandem", "swift-support", "codex", "claude", "workspaces", "sentinel-bin"} {
		if err := os.Mkdir(filepath.Join(root, child), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeF(t, filepath.Join(root, ".commandem-private-demo.json"), `{"schema_version":1,"purpose":"p2-private-demo"}`)
	os.Chmod(filepath.Join(root, ".commandem-private-demo.json"), 0o600)
	writeF(t, filepath.Join(root, "commandem", "agents.runner.stop"), "stop\n")
	sentinel := filepath.Join(root, "collector-was-invoked")
	for _, name := range []string{"gh", "claude", "codex", "ollama", "commandem-generate", "pgrep", "git"} {
		path := filepath.Join(root, "sentinel-bin", name)
		raw := "#!/bin/sh\nprintf invoked >> \"$PRIVATE_TEST_SENTINEL\"\nexit 97\n"
		writeF(t, path, raw)
		os.Chmod(path, 0o700)
	}
	// The local sentinel must discriminate: explicitly executing the fake
	// collector marks the file, then the actual private lifecycle must not.
	control := exec.Command(filepath.Join(root, "sentinel-bin", "gh"))
	control.Env = []string{"PRIVATE_TEST_SENTINEL=" + sentinel}
	if err := control.Run(); err == nil {
		t.Fatal("sentinel control should exit nonzero")
	}
	if raw, err := os.ReadFile(sentinel); err != nil || string(raw) != "invoked" {
		t.Fatal("collector sentinel did not discriminate")
	}
	if err := os.Remove(sentinel); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_PRIVATE_DEMO=1", "COMMANDEM_PRIVATE_DEMO_ROOT=" + root, "COMMANDEM_HOME=" + filepath.Join(root, "commandem"), "COMMANDEM_SUPPORT_DIR=" + filepath.Join(root, "swift-support"), "CODEX_HOME=" + filepath.Join(root, "codex"), "CLAUDE_CONFIG_DIR=" + filepath.Join(root, "claude"), "COMMANDEM_NO_DOTENV=1", "PRIVATE_TEST_SENTINEL=" + sentinel, "PATH=" + filepath.Join(root, "sentinel-bin") + ":/usr/bin:/bin"}
	return c, root, env, sentinel
}

func TestPrivateDemoActualLocalLifecycle(t *testing.T) {
	t.Parallel()
	c, root, env, sentinel := privateDemoCLI(t)
	for _, template := range []string{"documents", "simple", "blank"} {
		name := "demo-" + template
		dir := filepath.Join(root, "workspaces", name)
		out, stderr, code := c.runEnv(env, "new", "--name", name, "--dir", dir, "--template", template)
		if code != 0 || !strings.Contains(out, "nothing has started") {
			t.Fatalf("new %s: %d %s", template, code, stderr)
		}
		if _, err := os.Stat(filepath.Join(dir, ".git", "HEAD")); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, ".git", "logs", "HEAD")); !os.IsNotExist(err) {
			t.Fatal("new made commit/history")
		}
	}
	out, stderr, code := c.runEnv(env, "enqueue", "--all", "Review the launch checklist")
	if code != 0 || strings.Count(out, "Queued plan-only task") != 3 {
		t.Fatalf("enqueue: %d %s %s", code, stderr, out)
	}
	out, stderr, code = c.runEnv(env, "queue", "--json")
	if code != 0 {
		t.Fatalf("queue: %d %s", code, stderr)
	}
	type queuedRun struct {
		Project, Task, Mode, Phase string
		RunID                      string `json:"run_id"`
		PID                        int
	}
	var q struct {
		Stopped bool        `json:"runner_stopped"`
		Runs    []queuedRun `json:"runs"`
	}
	if err := json.Unmarshal([]byte(out), &q); err != nil || len(q.Runs) != 3 || !q.Stopped {
		t.Fatalf("actual queue %v", err)
	}
	expected := map[string]bool{"demo-documents": true, "demo-simple": true, "demo-blank": true}
	queued := map[string]queuedRun{}
	for _, run := range q.Runs {
		if !expected[run.Project] || run.RunID == "" || run.Task != "Review the launch checklist" || run.Mode != "plan" || run.Phase != "queued" || run.PID != 0 {
			t.Fatalf("wrong run %+v", run)
		}
		delete(expected, run.Project)
		queued[run.Project] = run
	}
	if len(expected) != 0 {
		t.Fatal("from-scratch batch omitted a created project")
	}
	if _, err := os.Stat(filepath.Join(root, "commandem", "groups")); !os.IsNotExist(err) {
		t.Fatal("from-scratch batch depended on a seeded group")
	}
	queuePath := filepath.Join(root, "commandem", "agents.json")
	before, err := os.ReadFile(queuePath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted struct {
		Runs []queuedRun `json:"runs"`
	}
	if err := json.Unmarshal(before, &persisted); err != nil || len(persisted.Runs) != 3 {
		t.Fatalf("persisted queued batch: %v", err)
	}
	saved := map[string]queuedRun{}
	for _, run := range persisted.Runs {
		saved[run.Project] = run
	}
	if !reflect.DeepEqual(queued, saved) {
		t.Fatal("queue readback differed from actual persisted runs")
	}
	for _, args := range [][]string{{"enqueue", "--all", "demo-documents", "task"},
		{"enqueue", "--all", "--group", "demo-launch", "task"},
		{"enqueue", "--all", "--tag", "demo", "task"},
		{"enqueue", "--all", "--group=", "task"},
		{"enqueue", "--all", "--tag=", "task"},
		{"enqueue", "--all=false", "demo-documents", "task"}} {
		out, stderr, code := c.runEnv(env, args...)
		after, err := os.ReadFile(queuePath)
		if code == 0 || out != "" || !strings.Contains(stderr, "private_demo_") || err != nil || !bytes.Equal(before, after) {
			t.Fatalf("conflicting selector changed queue: %v", args)
		}
	}
	out, stderr, code = c.runEnv(env, "status", "--json")
	if code != 0 || strings.Count(out, `"bucket"`) != 3 || !strings.Contains(out, `"scope":"private_registry_and_queued_plans"`) {
		t.Fatalf("status: %d %s", code, stderr)
	}
	out, stderr, code = c.runEnv(env, "recipe", "ls", "--json")
	if code != 0 || strings.Count(out, `"builtin":true`) != 3 || strings.Contains(out, `"site-`) {
		t.Fatalf("private recipe listing: %d %s", code, stderr)
	}
	// Read the genuine continuous transport and terminate only the owned child.
	cmd := exec.Command(binPath, "stream", "--interval", "250ms", "--monitor")
	cmd.Env = append([]string{"HOME=" + c.home}, env...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil && cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	lines := make(chan []string, 1)
	go func() {
		var got []string
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			got = append(got, scanner.Text())
			if len(got) == 4 {
				break
			}
		}
		lines <- got
	}()
	var got []string
	select {
	case got = <-lines:
	case <-time.After(5 * time.Second):
		cmd.Process.Kill()
		cmd.Wait()
		t.Fatal("private stream timed out")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("owned stream exit: %v %s", err, stderrBuf.String())
	}
	if len(got) != 4 || !strings.Contains(got[0], `"event":"hello"`) || !strings.Contains(got[1], `"monitor_collectors_enabled":false`) || !strings.Contains(got[2], `"phase":"queued"`) || strings.Count(got[2], `"bucket"`) != 3 || !strings.Contains(got[3], `"event":"approvals"`) {
		t.Fatalf("private stream protocol mismatch")
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatal("provider/augmentation/shell sentinel was invoked")
	}
	brake, _ := os.ReadFile(filepath.Join(root, "commandem", "agents.runner.stop"))
	if string(brake) != "stop\n" {
		t.Fatal("runner brake changed")
	}
}

func TestPrivateDemoActualRefusalsNoWrites(t *testing.T) {
	t.Parallel()
	c, root, env, sentinel := privateDemoCLI(t)
	for _, args := range [][]string{{"runner"}, {"approve", "--all"}, {"chat", "demo"}, {"usage", "--fleet", "--json"}, {"tokens", "--json"}, {"route", "task"}, {"enqueue", "--all", "task"}, {"enqueue", "--all"}, {"enqueue", "--all", "   "}, {"enqueue", "--group", "missing", "task"}, {"enqueue", "demo", "task", "--mode", "default"}, {"new", filepath.Join(c.home, "owner-project"), "--template", "documents"}, {"new", filepath.Join(root, "workspaces", "unsafe"), "--template", "owner/repo"}} {
		out, stderr, code := c.runEnv(env, args...)
		if code == 0 || out != "" || !strings.Contains(stderr, "private_demo_") {
			t.Fatalf("wrong refusal %v: %d %q %q", args, code, out, stderr)
		}
	}
	for _, p := range []string{filepath.Join(root, "commandem", "agents.json"), filepath.Join(root, "workspaces", "unsafe"), filepath.Join(c.home, "owner-project"), sentinel} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("refusal made side effect at fixture path")
		}
	}
	bad := append([]string{}, env...)
	for i, value := range bad {
		if strings.HasPrefix(value, "COMMANDEM_PRIVATE_DEMO=") {
			bad[i] = "COMMANDEM_PRIVATE_DEMO=0"
		}
	}
	out, stderr, code := c.runEnv(bad, "version")
	if code == 0 || out != "" || !strings.Contains(stderr, "private_demo_invalid_mode") {
		t.Fatal("malformed mode fell back to ordinary version")
	}
	// Mode omitted but CLI opt-in present is still fail closed.
	out, stderr, code = c.runEnv([]string{"COMMANDEM_PRIVATE_DEMO_CLI=/fictional/private/binary"}, "version")
	if code == 0 || out != "" || !strings.Contains(stderr, "private_demo_invalid_mode") {
		t.Fatal("CLI-only opt-in fell through")
	}
	// Normal absent-mode path remains real and successful.
	out, stderr, code = c.run("version")
	if code != 0 || out == "" || strings.Contains(stderr, "private_demo_") {
		t.Fatalf("ordinary mode changed: %d %s", code, stderr)
	}
}

func TestPrivateDemoStreamReflectsRealEnqueue(t *testing.T) {
	t.Parallel()
	c, root, env, sentinel := privateDemoCLI(t)
	dir := filepath.Join(root, "workspaces", "demo-live")
	if _, stderr, code := c.runEnv(env, "new", dir, "--template", "blank"); code != 0 {
		t.Fatalf("create: %s", stderr)
	}
	cmd := exec.Command(binPath, "stream", "--interval", "250ms")
	cmd.Env = append([]string{"HOME=" + c.home}, env...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	lines := make(chan string, 32)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()
	nextSnapshot := func(wantQueued bool) string {
		t.Helper()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		for {
			select {
			case line, open := <-lines:
				if !open {
					t.Fatal("stream closed before actual state")
				}
				if strings.Contains(line, `"event":"snapshot"`) && strings.Contains(line, `"phase":"queued"`) == wantQueued {
					return line
				}
			case <-deadline.C:
				t.Fatal("stream did not reflect actual staged queue")
				return ""
			}
		}
	}
	before := nextSnapshot(false)
	if strings.Contains(before, `"agent"`) {
		t.Fatal("initial empty queue invented agent")
	}
	if _, stderr, code := c.runEnv(env, "enqueue", "demo-live", "Review this actual task"); code != 0 {
		t.Fatalf("enqueue: %s", stderr)
	}
	after := nextSnapshot(true)
	if !strings.Contains(after, "Review this actual task") {
		t.Fatal("stream changed to wrong task")
	}
	cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("stream shutdown: %v %s", err, stderr.String())
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatal("live private stream invoked external collector sentinel")
	}
}
