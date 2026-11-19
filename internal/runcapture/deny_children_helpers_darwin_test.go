//go:build darwin

package runcapture

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// The test parent retains an open descriptor to a regular marker file in S.
// The child gets only its pathname, inside the ordinary scratch write grant.
// Reading the retained descriptor after Capture removes S witnesses execution
// without a watcher, timing decision, extra child write grant or product hook.
func denyChildrenCaptureMarker(t *testing.T, f *fx, permissive bool) (Result, error, string) {
	t.Helper()
	previousObserver := captureReadObserverForTest
	var marker *os.File
	var phases []string
	captureReadObserverForTest = func(inputs captureReadInputs, args []string) {
		if previousObserver != nil {
			previousObserver(inputs.clone(), append([]string(nil), args...))
		}
		phases = append(phases, strings.Join(args, " "))
		if marker == nil {
			var err error
			marker, err = os.OpenFile(filepath.Join(inputs.scratch, "deny-child-marker"), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				t.Fatalf("INSTRUMENT_INVALID: open marker: %v", err)
			}
		}
	}
	defer func() { captureReadObserverForTest = previousObserver }()
	if permissive {
		restore := SetWrapForTest(func(name string, args []string, scratch string, deny []string) (string, []string, bool) {
			return sandbox.WrapCaptureDenying(name, args, scratch, deny...)
		})
		defer restore()
	}
	f.in.StepTimeout, f.in.Timeout = 10*time.Second, 45*time.Second
	res, err := Capture(context.Background(), f.in)
	t.Logf("CAPTURE_PHASE_RECEIPT permissive=%v commands=%q", permissive, phases)
	if marker == nil {
		t.Fatalf("INSTRUMENT_INVALID: no confined Git launch reached the marker seam: %v", err)
	}
	defer marker.Close()
	if _, seekErr := marker.Seek(0, io.SeekStart); seekErr != nil {
		t.Fatal(seekErr)
	}
	body, readErr := io.ReadAll(io.LimitReader(marker, 4097))
	if readErr != nil || len(body) > 4096 {
		t.Fatalf("INSTRUMENT_INVALID: marker read: length=%d err=%v", len(body), readErr)
	}
	t.Logf("CAPTURE_HELPER_RECEIPT permissive=%v marker=%q error=%v", permissive, body, err)
	return res, err, string(body)
}

func denyChildrenWriteScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "helper.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func denyChildrenAssertRefusal(t *testing.T, f *fx, before string, err error, name string) {
	t.Helper()
	if err == nil {
		t.Error("CAPTURE_REQUIRED_HELPER_ACCEPTED: a required child process must refuse the capture")
	} else {
		msg := strings.ToLower(err.Error())
		if !errors.Is(err, ErrInvalidCapture) || !strings.Contains(msg, "process") ||
			!strings.Contains(msg, "kept") || (name != "" && !strings.Contains(msg, strings.ToLower(name))) {
			t.Errorf("a child-process refusal must name the cause and retained worktree (helper=%q): %v", name, err)
		}
	}
	if got := f.ref(t); got != before {
		t.Errorf("a refused capture moved the branch: %s -> %s", before, got)
	}
	if got, readErr := os.ReadFile(filepath.Join(f.tree, "agent.txt")); readErr != nil || string(got) != "agent work\n" {
		t.Errorf("refusal must retain the worktree and its edit: %q %v", got, readErr)
	}
}

func TestCaptureDenyChildrenRequiredFilterNeverStarts(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	fixture := func(t *testing.T) *fx {
		f := newFx(t, func(repo string) {
			if err := os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("*.guard filter=denychild\n"), 0600); err != nil {
				t.Fatal(err)
			}
			g(t, repo, "add", ".gitattributes")
		})
		script := denyChildrenWriteScript(t, "printf 'FILTER_EXECUTED\\n' >> \"$TMPDIR/../deny-child-marker\"\n/bin/cat\n")
		g(t, f.repo, "config", "filter.denychild.clean", script)
		g(t, f.repo, "config", "filter.denychild.required", "true")
		f.write(t, "new.guard", "payload\n")
		f.write(t, "agent.txt", "agent work\n")
		return f
	}
	positive := fixture(t)
	res, err, marker := denyChildrenCaptureMarker(t, positive, true)
	if err != nil || !strings.Contains(marker, "FILTER_EXECUTED\n") || !res.Changed {
		t.Fatalf("INSTRUMENT_INVALID: permissive capture must execute its actual filter and capture: result=%+v marker=%q err=%v", res, marker, err)
	}
	if got := g(t, positive.repo, "show", res.Tip+":new.guard"); got != "payload" {
		t.Fatalf("INSTRUMENT_INVALID: permissive filter returned wrong bytes: %q", got)
	}
	f := fixture(t)
	before := f.ref(t)
	_, err, marker = denyChildrenCaptureMarker(t, f, false)
	if marker != "" {
		t.Errorf("CAPTURE_CHILD_FILTER_STARTED: a filter executed inside production capture: %q", marker)
	}
	denyChildrenAssertRefusal(t, f, before, err, "denychild")
}

// This is an existing-guard regression, NOT a RED/GREEN exploit control for
// the new child-process policy. The original attempted positive arm did NOT
// execute fsmonitor: confinedEnv's GIT_CONFIG_COUNT core.fsmonitor=false is
// preserved by Git's prepare_other_repo_env and overrides the nested config.
// Keep that guard intact in both real Capture arms.
func TestCaptureNestedFsmonitorDisabledByInheritedConfig(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	fixture := func(t *testing.T) *fx {
		f, _ := auditHostile(t, "#!/bin/sh\nprintf 'FSMONITOR_EXECUTED\\n' >> \"$TMPDIR/../deny-child-marker\"\nprintf 'deny-child-token\\000/\\000'\n")
		lib := filepath.Join(f.tree, "vend")
		g(t, lib, "config", "--unset-all", "filter.evil.clean")
		g(t, lib, "config", "core.fsmonitorHookVersion", "2")
		if configured := g(t, lib, "config", "--local", "--get", "core.fsmonitor"); configured == "" || configured == "false" {
			t.Fatalf("INSTRUMENT_INVALID: nested fsmonitor hook was not planted: %q", configured)
		}
		if err := os.WriteFile(filepath.Join(lib, ".gitattributes"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	assertHealthy := func(t *testing.T, f *fx, res Result, err error, marker string) {
		t.Helper()
		if err != nil || !res.Changed || marker != "" {
			t.Fatalf("existing inherited fsmonitor=false must keep the permissive capture healthy without running the hook: result=%+v marker=%q err=%v", res, marker, err)
		}
		if got := g(t, f.repo, "show", res.Tip+":agent.txt"); got != "agent work" {
			t.Errorf("capture lost the ordinary edit: %q", got)
		}
		if got, want := g(t, f.repo, "ls-tree", res.Tip, "vend"), g(t, f.repo, "ls-tree", f.base, "vend"); got != want {
			t.Errorf("capture changed the base gitlink: got %q want %q", got, want)
		}
		found := false
		for _, skipped := range res.Skipped {
			found = found || skipped.Path == "vend"
		}
		if !found {
			t.Errorf("the known dirty nested repository must remain reported as not captured: %+v", res.Skipped)
		}
	}
	permissive := fixture(t)
	res, err, marker := denyChildrenCaptureMarker(t, permissive, true)
	assertHealthy(t, permissive, res, err, marker)

	f := fixture(t)
	before := f.ref(t)
	res, err, marker = denyChildrenCaptureMarker(t, f, false)
	if marker != "" {
		t.Errorf("CAPTURE_EXISTING_FSMONITOR_GUARD_BYPASSED: nested fsmonitor executed: %q", marker)
	}
	if err == nil {
		// A proven in-process implementation may keep the original outcome.
		assertHealthy(t, f, res, err, marker)
		return
	}
	// This fixture has no active filter driver. Submodule status may be
	// requested during add or during the later diff-files inspection. Accept
	// only the exact status-helper request witnessed by the differential run,
	// never a generic confinement, setup, timeout, object or index error.
	msg := err.Error()
	addStatus := strings.Contains(msg, `git add requires the helper "status";`)
	diffStatus := strings.Contains(msg, `git diff-files while inspecting submodules requires the helper "status";`)
	if !errors.Is(err, ErrCaptureNeedsChildProcess) || (!addStatus && !diffStatus) {
		t.Errorf("only the specifically named add/diff-files status-helper refusal is allowed: %v", err)
	}
	denyChildrenAssertRefusal(t, f, before, err, "")
}

// This deliberately enables fsmonitor for a DIRECT Git invocation under each
// profile. It does not call Capture, change confinedEnv, or establish that the
// real Capture route can execute fsmonitor. Its scope is kernel enforcement
// of a known Git hook request, separately from the existing-guard regression.
func TestCaptureDenyChildrenDirectProfileFsmonitorInvocation(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	bin, err := gitbin.Path()
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: trusted Git unavailable: %v", err)
	}
	bin, err = filepath.EvalSymlinks(bin)
	if err != nil {
		t.Fatal(err)
	}
	script := denyChildrenWriteScript(t, "printf 'DIRECT_FSMONITOR_EXECUTED\\n' >> \"$TMPDIR/../deny-child-marker\"\nprintf 'deny-child-token\\000/\\000'\n")
	run := func(permissive bool) (string, string, string, error) {
		f := newFx(t, nil)
		f.write(t, "agent.txt", "agent work\n")
		scratch, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"tmp", "home"} {
			if err := os.Mkdir(filepath.Join(scratch, name), 0700); err != nil {
				t.Fatal(err)
			}
		}
		marker := filepath.Join(scratch, "deny-child-marker")
		if err := os.WriteFile(marker, nil, 0600); err != nil {
			t.Fatal(err)
		}
		// This is synthetic direct-profile coverage. These explicit -c keys
		// belong ONLY to this invocation; no real Capture guard is removed.
		gitArgs := []string{"-C", f.tree, "-c", "core.fsmonitor=" + script, "-c", "core.fsmonitorHookVersion=2", "status", "--porcelain=2"}
		var name string
		var args []string
		var ok bool
		if permissive {
			name, args, ok = sandbox.WrapCaptureDenying(bin, gitArgs, scratch)
		} else {
			name, args, ok = wrapCapture(bin, gitArgs, scratch, nil)
		}
		if !ok {
			t.Fatal("INSTRUMENT_INVALID: direct-profile confinement unavailable")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = []string{"PATH=" + cleanPATH(), "HOME=" + filepath.Join(scratch, "home"), "TMPDIR=" + filepath.Join(scratch, "tmp"), "LANG=C", "LC_ALL=C", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0"}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		cmd.WaitDelay = time.Second
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		runErr := cmd.Run()
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		if ctx.Err() != nil {
			t.Fatalf("INSTRUMENT_INVALID: direct-profile Git timed out: %v", ctx.Err())
		}
		body, readErr := os.ReadFile(marker)
		if readErr != nil || len(body) > 4096 {
			t.Fatalf("INSTRUMENT_INVALID: direct-profile marker read: length=%d err=%v", len(body), readErr)
		}
		t.Logf("DIRECT_PROFILE_FSMONITOR_RECEIPT permissive=%v marker=%q stdout=%q stderr=%q err=%v", permissive, body, stdout.String(), stderr.String(), runErr)
		return string(body), stdout.String(), stderr.String(), runErr
	}
	marker, stdout, stderr, err := run(true)
	if err != nil || !strings.Contains(marker, "DIRECT_FSMONITOR_EXECUTED\n") || !strings.Contains(stdout, "? agent.txt\n") {
		t.Fatalf("INSTRUMENT_INVALID: direct permissive Git must execute the hook and report the ordinary edit: marker=%q stdout=%q stderr=%q err=%v", marker, stdout, stderr, err)
	}
	marker, stdout, stderr, err = run(false)
	if marker != "" {
		t.Errorf("DIRECT_PROFILE_CHILD_FSMONITOR_STARTED: direct-profile Git executed its hook: %q", marker)
	}
	// A monitor is optional, so Git may successfully fall back to scanning.
	// Require an actual failed process request in stderr, even in that case;
	// absent execution with no attempted request is not a discriminating arm.
	permissionDenied := strings.Contains(stderr, "Operation not permitted") || strings.Contains(stderr, "Permission denied")
	processRequest := strings.Contains(stderr, "cannot fork() for") || strings.Contains(stderr, "cannot spawn") || strings.Contains(stderr, "cannot exec")
	if !permissionDenied || !processRequest {
		t.Errorf("INSTRUMENT_INVALID: direct-profile treatment lacks an explicit permission-denied process request: stdout=%q stderr=%q err=%v", stdout, stderr, err)
	}
	if err == nil && !strings.Contains(stdout, "? agent.txt\n") {
		t.Errorf("a successful direct-profile fallback must report the ordinary edit: %q", stdout)
	}
}

func TestCaptureDenyChildrenHealthyOrdinaryEdit(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	f := newFx(t, nil)
	f.write(t, "agent.txt", "agent work\n")
	f.in.StepTimeout, f.in.Timeout = 10*time.Second, 45*time.Second
	res, err := Capture(context.Background(), f.in)
	if err != nil || !res.Changed {
		t.Fatalf("a no-filter capture must still succeed under the production policy: %+v %v", res, err)
	}
	if got := g(t, f.repo, "show", res.Tip+":agent.txt"); got != "agent work" {
		t.Errorf("ordinary capture lost the agent edit: %q", got)
	}
}
