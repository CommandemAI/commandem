package rules

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// repoRoot walks up from the test's working dir until it finds go.mod.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found walking up from test dir")
		}
		dir = parent
	}
}

// TestNoRawBucketLiteralCompares enforces the elevation that makes the typed
// vocabulary load-bearing: every PRODUCTION comparison against an
// attention-bucket value must use the typed constant (rules.BucketAttention/
// Active/Quiet), never a raw "attention"/"active"/"quiet" literal. The
// contract/vocab.json test proves the const DEFINITIONS match the wire, but
// it cannot catch a typo at a site that never references the const -- the
// exact bug class the fixture was built to kill (the awaiting_approval vs
// awaiting-approval drift that actually shipped). This lint closes that gap
// so a raw-literal compare can't be reintroduced.
func TestNoRawBucketLiteralCompares(t *testing.T) {
	root := repoRoot(t)
	pat := regexp.MustCompile(`[!=]=\s*"(attention|active|quiet)"`)
	for _, sub := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, sub), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			// rules.go OWNS the vocabulary (the const definitions live there).
			if filepath.Base(path) == "rules.go" {
				return nil
			}
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return nil
			}
			if loc := pat.FindIndex(data); loc != nil {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s contains a raw bucket-literal compare %q; use rules.Bucket{Attention,Active,Quiet} so the typed vocabulary stays load-bearing",
					rel, string(data[loc[0]:loc[1]]))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
