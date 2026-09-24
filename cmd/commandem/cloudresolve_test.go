package main

import (
	"bytes"
	"os"
	"testing"
)

// TestResolveClaudeBinPrintsOnlyThePath: the app's Swift side treats stdout
// verbatim as the executable path (no trimming beyond whitespace, no parsing
// of surrounding text), so a stray extra line would break the caller.
func TestResolveClaudeBinPrintsOnlyThePath(t *testing.T) {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	code := cmdResolveClaudeBin(nil)
	w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	buf.ReadFrom(r)
	out := buf.String()

	if code == 0 {
		if bytes.Count(buf.Bytes(), []byte("\n")) != 1 {
			t.Fatalf("expected exactly one line on success, got %q", out)
		}
		if len(bytes.TrimSpace(buf.Bytes())) == 0 {
			t.Fatal("success but printed an empty path")
		}
	} else if code != 1 {
		t.Fatalf("exit code = %d, want 0 or 1", code)
	}
}
