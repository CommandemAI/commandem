package agents

import (
	"os"
	"path/filepath"
	"testing"
)

func TestACPOutsideWritePathsIsSymlinkSafe(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "proj")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{root, outside} {
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	call := func(kind string, paths ...string) acpToolCall {
		c := acpToolCall{Kind: kind}
		for _, p := range paths {
			c.Locations = append(c.Locations, struct {
				Path string `json:"path"`
				Line *int   `json:"line"`
			}{Path: p})
		}
		return c
	}
	for name, tc := range map[string]struct {
		call acpToolCall
		want int
	}{
		"inside new file": {call("edit", filepath.Join(root, "new.txt")), 0},
		"relative inside": {call("edit", "sub/new.txt"), 0},
		"sibling":         {call("edit", filepath.Join(outside, "x")), 1},
		"dotdot escape":   {call("edit", filepath.Join(root, "..", "outside", "x")), 1},
		"symlink escape":  {call("edit", filepath.Join(root, "link", "x")), 1},
		"one of two out":  {call("move", filepath.Join(root, "a"), filepath.Join(outside, "b")), 1},
		"read is ignored": {call("read", filepath.Join(outside, "x")), 0},
		"execute ignored": {call("execute", filepath.Join(outside, "x")), 0},
	} {
		if got := len(acpOutsideWritePaths(root, tc.call)); got != tc.want {
			t.Errorf("%s: outside=%d want %d", name, got, tc.want)
		}
	}
}
