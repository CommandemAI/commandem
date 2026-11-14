//go:build darwin

package runcapture

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

func captureResourceAssertRefusal(t *testing.T, phase string, err error) {
	t.Helper()
	if err == nil {
		t.Error("CAPTURE_READ_RESOURCE_WARNING_ADMITTED: denied file resource was silently omitted")
		return
	}
	if !errors.Is(err, ErrInvalidCapture) || !errors.Is(err, ErrCaptureResourceDenied) || errors.Is(err, ErrCaptureNeedsChildProcess) {
		t.Errorf("require a named file-resource refusal distinct from child denial: %v", err)
	}
	for _, fragment := range []string{"git " + phase, "file resource", "Capture refused and worktree kept", "your own Git", "bring reviewed changes in by hand"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Errorf("file-resource refusal missing %q: %v", fragment, err)
		}
	}
}

func captureResourceRun(t *testing.T, scope captureReadScope, env, args []string) (string, string, error) {
	t.Helper()
	name, wrapped, err := scope.wrapCommand(args)
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: wrapper: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, wrapped...)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var out, diagnostic bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diagnostic
	err = cmd.Run()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	t.Logf("CAPTURE_RESOURCE_GIT_RECEIPT argv=%q exit=%v stdout=%q stderr=%q", args, err, out.String(), diagnostic.String())
	return out.String(), diagnostic.String(), err
}

func TestCaptureReadResourceSuccessfulGitWarning(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	for _, tc := range []struct{ name, kind, resourceName string }{
		{name: "attributes", kind: "attributes", resourceName: "owned-resource"},
		{name: "exclude", kind: "exclude", resourceName: "owned-resource"},
		{name: "attributes_newline_path", kind: "attributes", resourceName: "owned-resource\nline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFx(t, nil)
			f.write(t, "resource-target", "owned data\n")
			scratch, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			outside, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			output, gitdir := scratch+".out", filepath.Join(scratch, "git")
			for _, dir := range []string{output, filepath.Join(gitdir, "objects"), filepath.Join(gitdir, "refs"), filepath.Join(scratch, "tmp"), filepath.Join(scratch, "home")} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(gitdir, "HEAD"), []byte("ref: refs/heads/capture\n"), 0600); err != nil {
				t.Fatal(err)
			}
			bin, err := gitbin.Path()
			if err != nil {
				t.Fatal(err)
			}
			bin, err = captureExecutable(bin, f.in)
			if err != nil {
				t.Fatal(err)
			}
			scope, err := newCaptureReadScope(f.in, bin, scratch, output, nil, nil)
			if err != nil {
				t.Fatalf("INSTRUMENT_INVALID: scope: %v", err)
			}
			key, content, phase := "attributesfile", "resource-target owned=value\n", "check-attr"
			args := []string{"-C", f.tree, "check-attr", "owned", "--", "resource-target"}
			if tc.kind == "exclude" {
				key, content, phase = "excludesfile", "resource-target\n", "ls-files"
				args = []string{"-C", f.tree, "ls-files", "--others", "--exclude-standard"}
			}
			resource := filepath.Join(outside, tc.resourceName)
			if err := os.WriteFile(resource, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			config := func(path string) {
				t.Helper()
				body := "[core]\n repositoryformatversion = 0\n bare = false\n " + key + " = " + strconv.Quote(path) + "\n"
				if err := os.WriteFile(filepath.Join(gitdir, "config"), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			env := append(confinedEnv(scratch, f.tree, gitdir), "GIT_ATTR_NOSYSTEM=1")
			assertApplied := func(out, stderr string, err error) {
				t.Helper()
				if err != nil || stderr != "" || (tc.kind == "attributes" && out != "resource-target: owned: value\n") || (tc.kind == "exclude" && strings.Contains(out, "resource-target")) {
					t.Fatalf("INSTRUMENT_INVALID: actual resource was not applied: out=%q stderr=%q err=%v", out, stderr, err)
				}
				if err := captureReadResourceRefusal(phase, stderr); err != nil {
					t.Fatalf("healthy resource refused: %v", err)
				}
			}
			config(resource)
			broad := scope
			broad.override = func(name string, args []string, scratch string, deny []string) (string, []string, bool) {
				return sandbox.WrapCaptureNoChildrenDenying(name, args, scratch, deny...)
			}
			assertApplied(captureResourceRun(t, broad, env, args))
			out, diagnostic, runErr := captureResourceRun(t, scope, env, args)
			warning := "warning: unable to access '" + resource + "': Operation not permitted\n"
			warningAccess := "warning: unable to access '" + resource + "': Permission denied\n"
			if runErr != nil || (diagnostic != warning && diagnostic != warningAccess) || (tc.kind == "attributes" && out != "resource-target: owned: unspecified\n") || (tc.kind == "exclude" && !strings.Contains(out, "resource-target\n")) {
				t.Fatalf("INSTRUMENT_INVALID: require real exit-zero permission warning and omitted semantics: out=%q stderr=%q err=%v", out, diagnostic, runErr)
			}
			captureResourceAssertRefusal(t, phase, captureReadResourceRefusal(phase, diagnostic))
			inside := filepath.Join(scratch, "healthy-resource")
			if err := os.WriteFile(inside, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			config(inside)
			assertApplied(captureResourceRun(t, scope, env, args))
		})
	}
}

func TestCaptureReadResourceProductionDelivery(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	f := newFx(t, nil)
	f.write(t, "agent.txt", "owned retained work\n")
	f.write(t, "a.txt", "b\n") // same size as base a\n: force refresh to compare content
	if err := os.Chtimes(filepath.Join(f.tree, "a.txt"), time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	t.Log("CAPTURE_RESOURCE_PRODUCTION_TRACKED_SAME_SIZE_STAT_CHANGED")
	outside := filepath.Join(t.TempDir(), "owned-attributes")
	if err := os.WriteFile(outside, []byte("a.txt owned=value\nagent.txt owned=value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	before := f.ref(t)
	previous := captureReadObserverForTest
	defer func() { captureReadObserverForTest = previous }()
	planted := false
	captureReadObserverForTest = func(inputs captureReadInputs, args []string) {
		if planted {
			return
		}
		path := filepath.Join(inputs.scratch, "git", "info", "attributes")
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, path); err != nil {
			t.Fatal(err)
		}
		planted = true
		t.Log("CAPTURE_RESOURCE_PRODUCTION_PLANTED_OWNED_INFO_ATTRIBUTES_SYMLINK")
	}
	res, err := Capture(context.Background(), f.in)
	if !planted {
		t.Fatal("INSTRUMENT_INVALID: actual Capture did not deliver the typed observer")
	}
	// The tracked file is modified, so refresh must read its attributes before
	// add. Bind this control to that exact measured first-read phase.
	captureResourceAssertRefusal(t, "update-index", err)
	if res.Changed || f.ref(t) != before {
		t.Errorf("resource refusal must not advance the run branch: %+v", res)
	}
	if got, readErr := os.ReadFile(filepath.Join(f.tree, "agent.txt")); readErr != nil || string(got) != "owned retained work\n" {
		t.Errorf("refused worktree must remain intact: %q %v", got, readErr)
	}
	if got, readErr := os.ReadFile(filepath.Join(f.tree, "a.txt")); readErr != nil || string(got) != "b\n" {
		t.Errorf("refused tracked work must remain intact: %q %v", got, readErr)
	}
}
