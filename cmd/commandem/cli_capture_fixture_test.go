package main

import (
	"io"
	"os"
	"testing"
)

func attributionCLICapture(t *testing.T, call func() int) (int, string, string) {
	t.Helper()
	out, e := os.CreateTemp(t.TempDir(), "out")
	if e != nil {
		t.Fatal(e)
	}
	defer out.Close()
	errout, e := os.CreateTemp(t.TempDir(), "err")
	if e != nil {
		t.Fatal(e)
	}
	defer errout.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, errout
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	code := call()
	read := func(f *os.File) string {
		if _, e = f.Seek(0, 0); e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(f)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	return code, read(out), read(errout)
}
func attributionCLIExec(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	return attributionCLICapture(t, func() int { return execute(args) })
}
