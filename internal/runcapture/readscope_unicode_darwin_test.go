//go:build darwin

package runcapture

import (
	"bytes"
	"context"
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

// Start/Wait are deliberately separate so root can bind owned kernel denials
// to the exact native Git PID, even when iconv exits before test completion.
func captureUnicodeRun(t *testing.T, arm string, scope captureReadScope, env, args []string) (string, string, error) {
	t.Helper()
	name, wrapped, err := scope.wrapCommand(args)
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: Unicode wrapper: %v", err)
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
	if err = cmd.Start(); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: Unicode Git start: %v", err)
	}
	t.Logf("CAPTURE_UNICODE_NATIVE_PID_BEFORE_WAIT arm=%s pid=%d utc=%s command=%q", arm, cmd.Process.Pid, time.Now().UTC().Format(time.RFC3339Nano), args)
	err = cmd.Wait()
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	t.Logf("CAPTURE_UNICODE_NATIVE_RECEIPT arm=%s pid=%d exit=%v stdout=%q stderr=%q", arm, cmd.Process.Pid, err, out.String(), diagnostic.String())
	return out.String(), diagnostic.String(), err
}

func TestCaptureReadScopeUnicodeDiagnostic(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	f := newFx(t, nil)
	// Decomposed filenames exercise the same precomposition route as the two
	// failing differential Unicode rows; ASCII-only enumeration is insufficient.
	f.write(t, "cafe\u0301.txt", "owned cafe data\n")
	f.write(t, "nai\u0308ve.txt", "owned naive data\n")
	bin, err := gitbin.Path()
	if err != nil {
		t.Fatal(err)
	}
	bin, err = captureExecutable(bin, f.in)
	if err != nil {
		t.Fatal(err)
	}
	const wantPaths = "a.txt\x00caf\u00e9.txt\x00na\u00efve.txt\x00"
	for _, arm := range []string{"old_broad_positive", "production_narrow"} {
		t.Run(arm, func(t *testing.T) {
			scratch, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			output, gitdir := scratch+".out", filepath.Join(scratch, "git")
			for _, dir := range []string{output, filepath.Join(gitdir, "objects"), filepath.Join(gitdir, "refs"), filepath.Join(scratch, "tmp"), filepath.Join(scratch, "home")} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			for path, body := range map[string]string{
				filepath.Join(gitdir, "HEAD"):   "ref: refs/heads/capture\n",
				filepath.Join(gitdir, "config"): "[core]\n repositoryformatversion = 0\n bare = false\n precomposeunicode = true\n",
			} {
				if err := os.WriteFile(path, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			scope, err := newCaptureReadScope(f.in, bin, scratch, output, nil, nil)
			if err != nil {
				t.Fatalf("INSTRUMENT_INVALID: Unicode scope: %v", err)
			}
			if arm == "old_broad_positive" {
				scope.override = func(name string, args []string, scratch string, deny []string) (string, []string, bool) {
					return sandbox.WrapCaptureNoChildrenDenying(name, args, scratch, deny...)
				}
			}
			env := append(confinedEnv(scratch, f.tree, gitdir), "GIT_ATTR_NOSYSTEM=1")
			_, diagnostic, err := captureUnicodeRun(t, arm, scope, env, []string{"-C", f.tree, "add", "-A"})
			if err != nil || diagnostic != "" {
				if arm == "old_broad_positive" {
					t.Fatalf("INSTRUMENT_INVALID: broad/no-child Unicode add must succeed: %v %q", err, diagnostic)
				}
				if !strings.Contains(diagnostic, "fatal: iconv_open(UTF-8,UTF-8-MAC) failed, but needed:") {
					t.Fatalf("INSTRUMENT_INVALID: narrow failure differs from observed Unicode trigger: %v %q", err, diagnostic)
				}
				t.Fatalf("CAPTURE_UNICODE_SCOPED_ICONV_FAILURE: exact PID logged before Wait; required Unicode conversion unavailable: %v %q", err, diagnostic)
			}
			out, diagnostic, err := captureUnicodeRun(t, arm, scope, env, []string{"-C", f.tree, "ls-files", "-z"})
			if err != nil || diagnostic != "" || out != wantPaths {
				t.Fatalf("Unicode precomposition must yield exact NFC paths: err=%v stdout=%q stderr=%q want=%q", err, out, diagnostic, wantPaths)
			}
			t.Logf("CAPTURE_UNICODE_PRECOMPOSITION_SEMANTIC_WITNESS arm=%s NFC_paths=%q", arm, out)
		})
	}
}
