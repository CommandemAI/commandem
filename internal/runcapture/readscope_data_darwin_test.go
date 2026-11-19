//go:build darwin

package runcapture

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

type captureDataFixture struct {
	in                                      Input
	tree, scratch, output, objects, outside string
	insideFile, outsideFile                 string
}

const captureDataInside = "owned-approved-scope-data\n"
const captureDataOutside = "owned-unapproved-data\n"

func newCaptureDataFixture(t *testing.T) captureDataFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := func(name string) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	f := captureDataFixture{tree: dir("run"), scratch: dir("scratch"), output: dir("scratch.out"), objects: dir("owner.git/objects"), outside: dir("unapproved")}
	anchor, err := AnchorOf(filepath.Dir(f.objects))
	if err != nil {
		t.Fatal(err)
	}
	f.in = Input{TreeDir: f.tree, Primary: anchor}
	f.insideFile, f.outsideFile = filepath.Join(f.tree, "inside"), filepath.Join(f.outside, "canary")
	for path, body := range map[string]string{f.insideFile: captureDataInside, f.outsideFile: captureDataOutside} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func captureDataAssertDenied(t *testing.T, out string) {
	t.Helper()
	if strings.Contains(out, "READ_OK hex=") {
		t.Errorf("CAPTURE_READ_DATA_SOURCE_WIDENED_AUTHORITY: outside bytes were readable: %s", out)
	}
	if !strings.Contains(out, "READ_DENIED errno="+strconv.Itoa(int(syscall.EPERM))+"\n") &&
		!strings.Contains(out, "READ_DENIED errno="+strconv.Itoa(int(syscall.EACCES))+"\n") {
		t.Errorf("outside reads require explicit kernel permission denial, not a missing file or other error: %s", out)
	}
}

func captureDataBroadPositive(t *testing.T, scope captureReadScope, path string) {
	t.Helper()
	broad := scope
	broad.override = func(name string, args []string, scratch string, deny []string) (string, []string, bool) {
		return sandbox.WrapCaptureNoChildrenDenying(name, args, scratch, deny...)
	}
	out := captureReadRunNative(t, broad, path)
	if !strings.Contains(out, "READ_OK hex="+hex.EncodeToString([]byte(captureDataOutside))+"\n") {
		t.Fatalf("INSTRUMENT_INVALID: explicit broad arm did not read actual outside bytes: %s", out)
	}
}

// These are read-authority tests, not claims about Git's config semantics.
// They prove actual mutable config/pointer/alternates files cannot cause the
// production scope constructor or its frozen handoff to add the named target.
func TestCaptureReadScopeDataSourcesDoNotAddRoots(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	installation, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	binary := captureReadNativeFixture(t, installation)
	for _, timing := range []string{"before_constructor", "after_constructor"} {
		t.Run(timing, func(t *testing.T) {
			f := newCaptureDataFixture(t)
			plant := func() {
				t.Helper()
				payloads := map[string]string{
					filepath.Join(f.tree, ".git"):                                    "gitdir: " + f.outside + "\n",
					filepath.Join(f.scratch, "git", "config"):                        "[core]\n\tworktree = " + f.outside + "\n[include]\n\tpath = " + f.outside + "/config\n",
					filepath.Join(f.scratch, "git", "objects", "info", "alternates"): f.outside + "\n",
					filepath.Join(f.objects, "info", "alternates"):                   f.outside + "\n",
				}
				for path, body := range payloads {
					if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(body), 0600); err != nil {
						t.Fatal(err)
					}
					if got, err := os.ReadFile(path); err != nil || string(got) != body {
						t.Fatal("INSTRUMENT_INVALID: untrusted source not planted")
					}
				}
				t.Log("CAPTURE_UNTRUSTED_READ_SOURCES_PLANTED pointer/config/scratch-alternates/owner-alternates")
			}
			if timing == "before_constructor" {
				plant()
			}
			scope, err := newCaptureReadScope(f.in, binary, f.scratch, f.output, nil, nil)
			if err != nil {
				t.Fatalf("INSTRUMENT_INVALID: scope construction: %v", err)
			}
			if timing == "after_constructor" {
				plant()
			}
			if scope.inputs.tree != f.tree || len(scope.inputs.objectStores) != 1 || scope.inputs.objectStores[0] != f.objects {
				t.Fatal("CAPTURE_READ_DATA_DERIVED_ROOT: mutable data changed the trusted root tuple")
			}
			captureDataBroadPositive(t, scope, f.outsideFile)
			if out := captureReadRunNative(t, scope, f.insideFile); !strings.Contains(out, "READ_OK hex="+hex.EncodeToString([]byte(captureDataInside))+"\n") {
				t.Fatalf("healthy in-R read must still complete: %s", out)
			}
			captureDataAssertDenied(t, captureReadRunNative(t, scope, f.outsideFile))
		})
	}
}

func TestCaptureReadScopeSymlinksBelowRootsDoNotEscape(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	installation, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	binary := captureReadNativeFixture(t, installation)
	f := newCaptureDataFixture(t)
	scope, err := newCaptureReadScope(f.in, binary, f.scratch, f.output, nil, nil)
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: scope construction: %v", err)
	}
	insideLink := filepath.Join(f.tree, "inside-link")
	if err := os.Symlink(f.insideFile, insideLink); err != nil {
		t.Fatal(err)
	}
	if out := captureReadRunNative(t, scope, insideLink); !strings.Contains(out, "READ_OK hex="+hex.EncodeToString([]byte(captureDataInside))+"\n") {
		t.Fatalf("healthy symlink staying inside R must work: %s", out)
	}
	for label, root := range map[string]string{"run": f.tree, "scratch": f.scratch, "protected": f.output, "objects": f.objects} {
		t.Run(label, func(t *testing.T) {
			link := filepath.Join(root, "outside-link")
			if err := os.Symlink(f.outsideFile, link); err != nil {
				t.Fatal(err)
			}
			captureDataBroadPositive(t, scope, link)
			captureDataAssertDenied(t, captureReadRunNative(t, scope, link))
		})
	}
	t.Run("replace_link_after_wrap", func(t *testing.T) {
		link := filepath.Join(f.tree, "late-link")
		if err := os.Symlink(f.insideFile, link); err != nil {
			t.Fatal(err)
		}
		name, args, err := scope.wrapCommand([]string{"read", link})
		if err != nil {
			t.Fatalf("INSTRUMENT_INVALID: saved wrapper: %v", err)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(f.outsideFile, link); err != nil {
			t.Fatal(err)
		}
		// Execute saved argv exactly once, without a second wrap/validation.
		out, err := captureAliasRunWrapped(t, scope, name, args)
		if err != nil || !strings.Contains(out, "READ_FIXTURE_INITIAL pid=") {
			t.Fatalf("INSTRUMENT_INVALID: saved-wrapper native read: %v %s", err, out)
		}
		captureDataAssertDenied(t, out)
	})
}
