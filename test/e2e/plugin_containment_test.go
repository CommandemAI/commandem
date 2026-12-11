//go:build darwin || linux

// Plugin containment: a hung plugin must not hang its caller, a timeout kills
// the whole process group, and repeated failures disable the plugin visibly.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func dropPlugin(t *testing.T, c *cli, name, body string) {
	t.Helper()
	dir := filepath.Join(c.home, ".config", "commandem", "plugins")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "commandem-"+name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// runBounded runs the CLI with a hard test-side deadline so an unfixed (hung)
// binary fails the test instead of hanging it.
func runBounded(t *testing.T, c *cli, limit time.Duration, extra []string, args ...string) (string, string, int, time.Duration, bool) {
	t.Helper()
	readBinaryInputs()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env = append(baseEnv(c.home), extra...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	start := time.Now()
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	return out.String(), errb.String(), code, time.Since(start), ctx.Err() != nil
}

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestPluginHangIsKilledWithItsGroup(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	pidFile := filepath.Join(c.home, "pids")
	dropPlugin(t, c, "hang", "sleep 300 &\necho $! >> '"+pidFile+"'\necho $$ >> '"+pidFile+"'\nsleep 300\n")
	t.Cleanup(func() { // never leak the fixture's sleepers, even when red
		data, _ := os.ReadFile(pidFile)
		for _, f := range strings.Fields(string(data)) {
			if p, err := strconv.Atoi(f); err == nil {
				_ = syscall.Kill(p, syscall.SIGKILL)
			}
		}
	})
	_, stderr, code, took, hung := runBounded(t, c, 25*time.Second, []string{"COMMANDEM_PLUGIN_TIMEOUT=2s"}, "hang")
	if hung {
		t.Fatalf("caller hung past the plugin timeout (did not return in 25s)")
	}
	if took > 12*time.Second {
		t.Fatalf("caller took %s with a 2s timeout", took)
	}
	if code == 0 || !strings.Contains(stderr, "timed out") {
		t.Fatalf("want non-zero exit and a timeout message, got %d %q", code, stderr)
	}
	data, _ := os.ReadFile(pidFile)
	pids := strings.Fields(string(data))
	if len(pids) != 2 {
		t.Fatalf("fixture pids = %q", data)
	}
	deadline := time.Now().Add(5 * time.Second)
	for _, f := range pids {
		p, _ := strconv.Atoi(f)
		for pidAlive(p) && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if pidAlive(p) {
			t.Fatalf("process %d from the plugin's group survived the timeout", p)
		}
	}
}

func TestPluginRunTimeoutFlagAndSavedSetting(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dropPlugin(t, c, "slow", "sleep 300\n")
	_, stderr, code, _, hung := runBounded(t, c, 25*time.Second, nil, "plugins", "run", "slow", "--timeout", "1s")
	if hung || code == 0 || !strings.Contains(stderr, "timed out") {
		t.Fatalf("--timeout flag: hung=%v code=%d stderr=%q", hung, code, stderr)
	}
	if out, errs, code := c.run("plugins", "timeout", "1s"); code != 0 {
		t.Fatalf("plugins timeout 1s: %d %s %s", code, out, errs)
	}
	_, stderr, code, _, hung = runBounded(t, c, 25*time.Second, nil, "slow")
	if hung || code == 0 || !strings.Contains(stderr, "timed out") {
		t.Fatalf("saved timeout: hung=%v code=%d stderr=%q", hung, code, stderr)
	}
}

func TestPluginCrashCounterDisablesAndReEnables(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	runs := filepath.Join(c.home, "runs")
	dropPlugin(t, c, "crashy", "echo x >> '"+runs+"'\nkill -SEGV $$\n")
	env := []string{"COMMANDEM_PLUGIN_MAX_FAILURES=3"}
	type row struct {
		Name                string `json:"name"`
		Disabled            bool   `json:"disabled"`
		DisabledReason      string `json:"disabled_reason"`
		ConsecutiveFailures int    `json:"consecutive_failures"`
	}
	list := func() row {
		out, errs, code := c.run("plugins", "ls", "--json")
		if code != 0 {
			t.Fatalf("plugins ls: %d %s", code, errs)
		}
		var v struct {
			Plugins []row `json:"plugins"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil || len(v.Plugins) != 1 {
			t.Fatalf("ls json: %v %s", err, out)
		}
		return v.Plugins[0]
	}
	for i := 1; i <= 3; i++ {
		if _, _, code := c.runEnv(env, "crashy"); code == 0 {
			t.Fatalf("run %d: crashing plugin exited 0", i)
		}
		if got := list().ConsecutiveFailures; i < 3 && got != i {
			t.Fatalf("after run %d counter = %d", i, got)
		}
	}
	r := list()
	if !r.Disabled || !strings.Contains(r.DisabledReason, "3 consecutive failures") {
		t.Fatalf("not disabled with a reason after 3 failures: %+v", r)
	}
	if out, _, _ := c.run("plugins", "ls"); !strings.Contains(out, "DISABLED") {
		t.Fatalf("text ls hides the disabled state:\n%s", out)
	}
	_, stderr, code := c.runEnv(env, "crashy")
	if code == 0 || !strings.Contains(stderr, "disabled") {
		t.Fatalf("disabled plugin ran or was silent: %d %q", code, stderr)
	}
	if data, _ := os.ReadFile(runs); strings.Count(string(data), "x") != 3 {
		t.Fatalf("plugin executed %d times, want 3 (the disabled call must not run it)", strings.Count(string(data), "x"))
	}
	if _, errs, code := c.run("plugins", "enable", "crashy"); code != 0 {
		t.Fatalf("enable: %d %s", code, errs)
	}
	if r := list(); r.Disabled || r.ConsecutiveFailures != 0 {
		t.Fatalf("still disabled after enable: %+v", r)
	}
	c.runEnv(env, "crashy")
	if data, _ := os.ReadFile(runs); strings.Count(string(data), "x") != 4 {
		t.Fatalf("re-enabled plugin did not run")
	}
}

func TestPluginSuccessResetsFailureStreak(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	flag := filepath.Join(c.home, "ok")
	dropPlugin(t, c, "flaky", "[ -e '"+flag+"' ] && exit 0\nexit 1\n")
	env := []string{"COMMANDEM_PLUGIN_MAX_FAILURES=2"}
	c.runEnv(env, "flaky")
	if err := os.WriteFile(flag, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	c.runEnv(env, "flaky")
	os.Remove(flag)
	c.runEnv(env, "flaky")
	out, _, _ := c.run("plugins", "ls", "--json")
	if strings.Contains(out, `"disabled":true`) || strings.Contains(out, `"disabled": true`) {
		t.Fatalf("non-consecutive failures disabled the plugin: %s", out)
	}
}

func TestPluginAPIEnvMarker(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dropPlugin(t, c, "envdump", "echo api=$COMMANDEM_PLUGIN_API plugin=$COMMANDEM_PLUGIN\n")
	out, errs, code := c.run("envdump")
	if code != 0 || !strings.Contains(out, "api=1 plugin=1") {
		t.Fatalf("env contract: %d %q %q", code, out, errs)
	}
}

// An interactive CLI invocation must leave terminal reads available to the
// foreground plugin while still giving it a separate process group.
func TestPluginTTYRetainsForeground(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("uses macOS script's command form")
	}
	c := newCLI(t)
	dropPlugin(t, c, "ttycheck", `
set -- $(/bin/ps -o pgid=,tpgid= -p $$)
if [ "$1" != "$2" ]; then
	echo PLUGIN_NOT_FOREGROUND
	exit 1
fi
echo PLUGIN_HAS_FOREGROUND
`)
	readBinaryInputs()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/script", "-q", "/dev/null", "/bin/sh", "-c", `
"$1" ttycheck || exit $?
set -- $(/bin/ps -o pgid=,tpgid= -p $$)
[ "$1" = "$2" ] || exit 2
echo TERMINAL_RESTORED
`, "plugin-tty", binPath)
	cmd.Env = baseEnv(c.home)
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "PLUGIN_HAS_FOREGROUND") || !strings.Contains(string(out), "TERMINAL_RESTORED") {
		t.Fatalf("plugin lost foreground terminal: %v, %q", err, out)
	}
}
