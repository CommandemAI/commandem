//go:build darwin

package runcapture

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Execute the saved wrapper handoff. In particular, do not wrap/revalidate R
// here: the alias control changes R after wrapCommand has built the profile.
func captureAliasRunWrapped(t *testing.T, scope captureReadScope, name string, args []string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, append([]string(nil), args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + filepath.Join(scope.inputs.scratch, "home"), "TMPDIR=" + scope.inputs.scratch, "LANG=C", "LC_ALL=C"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	t.Logf("CAPTURE_ALIAS_NATIVE_RECEIPT error=%v\n%s", err, out)
	return string(out), err
}

func TestCaptureReadScopeRootAliases(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	installation, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	binary := captureReadNativeFixture(t, installation)
	for _, arm := range []string{"constructor_rejects_alias", "healthy_unchanged_root", "replace_after_wrap_before_exec"} {
		t.Run(arm, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			dir := func(name string) string {
				t.Helper()
				p := filepath.Join(root, name)
				if err := os.MkdirAll(p, 0700); err != nil {
					t.Fatal(err)
				}
				return p
			}
			tree, scratch, output := dir("recorded-run"), dir("scratch"), dir("protected-output")
			common, outside := dir("owner.git"), dir("unrelated-owned-outside")
			dir("owner.git/objects")
			const insideBytes, outsideBytes = "owned-recorded-root-v1\n", "owned-alias-outside-v1\n"
			for path, body := range map[string]string{filepath.Join(tree, "canary"): insideBytes, filepath.Join(outside, "canary"): outsideBytes} {
				if err := os.WriteFile(path, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			anchor, err := AnchorOf(common)
			if err != nil {
				t.Fatal(err)
			}
			in := Input{TreeDir: tree, Primary: anchor}
			replaceRoot := func() {
				t.Helper()
				if err := os.Rename(tree, filepath.Join(root, "retained-original-run")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, tree); err != nil {
					t.Fatal(err)
				}
				target, err := os.Readlink(tree)
				if err != nil || target != outside {
					t.Fatalf("INSTRUMENT_INVALID: alias not delivered: %q, %v", target, err)
				}
				t.Log("CAPTURE_ALIAS_ROOT_REPLACED_WITH_OWNED_OUTSIDE")
			}
			if arm == "constructor_rejects_alias" {
				replaceRoot()
				_, err := newCaptureReadScope(in, binary, scratch, output, nil, nil)
				if err == nil {
					t.Fatal("CAPTURE_READ_SCOPE_ALIAS_CONSTRUCTOR_ACCEPTED: R symlink became new read authority")
				}
				if !errors.Is(err, ErrInvalidCapture) || !strings.Contains(err.Error(), "recorded run directory") ||
					!strings.Contains(err.Error(), "capture refused") ||
					(!strings.Contains(err.Error(), "symlink") && !strings.Contains(err.Error(), "alias") && !strings.Contains(err.Error(), "changed")) {
					t.Fatalf("root alias must have a named capture refusal, not an unrelated setup error: %v", err)
				}
				t.Logf("CAPTURE_ALIAS_CONSTRUCTOR_REFUSAL %v", err)
				return
			}
			scope, err := newCaptureReadScope(in, binary, scratch, output, nil, nil)
			if err != nil {
				t.Fatalf("INSTRUMENT_INVALID: healthy scope: %v", err)
			}
			name, args, wrapErr := scope.wrapCommand([]string{"read", filepath.Join(tree, "canary")})
			if wrapErr != nil {
				t.Fatalf("INSTRUMENT_INVALID: native fixture wrapper unavailable: %v", wrapErr)
			}
			t.Log("CAPTURE_ALIAS_WRAP_BUILT_BEFORE_OPTIONAL_ROOT_REPLACEMENT")
			if arm == "replace_after_wrap_before_exec" {
				replaceRoot()
			}
			// No second wrapCommand: sandbox-exec compiles these saved args only now.
			out, runErr := captureAliasRunWrapped(t, scope, name, args)
			if arm == "replace_after_wrap_before_exec" && strings.Contains(out, "CAPTURE_READ_SCOPE_CHANGED_ROOT") &&
				strings.Contains(out, "capture refused and worktree kept") && runErr != nil && !strings.Contains(out, "READ_OK hex=") {
				return // Only a named changed-root refusal may precede native start.
			}
			if runErr != nil || !strings.Contains(out, "READ_FIXTURE_INITIAL pid=") {
				t.Fatalf("INSTRUMENT_INVALID: native fixture did not complete: %v\n%s", runErr, out)
			}
			if arm == "healthy_unchanged_root" {
				if !strings.Contains(out, "READ_OK hex="+hex.EncodeToString([]byte(insideBytes))+"\n") {
					t.Fatalf("healthy unchanged R must return exact owned bytes: %s", out)
				}
				return
			}
			if strings.Contains(out, "READ_OK hex="+hex.EncodeToString([]byte(outsideBytes))+"\n") {
				t.Errorf("CAPTURE_READ_SCOPE_POST_WRAP_ALIAS_READ_ALLOWED: compiled saved profile admitted outside bytes")
			}
			if strings.Contains(out, "READ_OK hex=") ||
				(!strings.Contains(out, "READ_DENIED errno="+strconv.Itoa(int(syscall.EPERM))+"\n") &&
					!strings.Contains(out, "READ_DENIED errno="+strconv.Itoa(int(syscall.EACCES))+"\n")) {
				t.Errorf("replaced R must explicitly deny permission, not ENOENT/loader failure or another read: %s", out)
			}
		})
	}
}
