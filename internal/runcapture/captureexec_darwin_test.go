//go:build darwin

package runcapture

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/gitbin"
)

func TestCaptureExecutableAdmissionRejectsUntrustedForms(t *testing.T) {
	denyChildrenIsolate(t)
	bin, err := gitbin.Path()
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(bin)
	if err != nil {
		t.Fatal(err)
	}
	in := Input{TreeDir: t.TempDir(), ScratchRoot: t.TempDir()}
	t.Run("trusted_native", func(t *testing.T) {
		got, err := captureExecutable(bin, in)
		if err != nil || got != canonical {
			t.Fatalf("trusted native executable must remain admitted: got %q, error %v", got, err)
		}
	})
	data, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatal(err)
	}
	write := func(root, name string, body []byte, mode os.FileMode) string {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, body, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	runBinary := write(in.TreeDir, "native", data, 0700)
	link := filepath.Join(t.TempDir(), "outside-link")
	if err := os.Symlink(runBinary, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, path string }{
		{"relative", "git"},
		{"script", write(t.TempDir(), "script", []byte("#!/bin/sh\nexit 0\n"), 0700)},
		{"writable_native", write(t.TempDir(), "writable", data, 0777)},
		{"run_native", runBinary},
		{"scratch_native", write(in.ScratchRoot, "native", data, 0700)},
		{"symlink_into_run", link},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := captureExecutable(tc.path, in)
			if !errors.Is(err, ErrInvalidCapture) || got != "" {
				t.Fatalf("untrusted executable must refuse before launch: got %q, error %v", got, err)
			}
		})
	}
}
