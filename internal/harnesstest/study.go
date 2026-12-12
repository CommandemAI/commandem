package harnesstest

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The frozen study files are withheld from the public export, so the whole
// testdata directory is embedded (it always holds README.md) and a missing
// study file is a runtime "not available" error, not a build failure.
//
//go:embed testdata
var frozen embed.FS

// FrozenPreregistration returns the frozen preregistration text and its
// recorded sha256, after verifying they agree. A mismatch means the file was
// edited after approval, which the preregistration forbids.
func FrozenPreregistration() (text, sum string, err error) {
	b, err := frozen.ReadFile("testdata/PREREGISTRATION.md")
	if err != nil {
		return "", "", err
	}
	rec, err := frozen.ReadFile("testdata/PREREGISTRATION.sha256")
	if err != nil {
		return "", "", err
	}
	want := strings.Fields(string(rec))
	got := sha256Hex(b)
	if len(want) == 0 || want[0] != got {
		return "", "", fmt.Errorf("PREREGISTRATION.md sha256 %s does not match the recorded %v: the frozen file was edited", got, want)
	}
	return string(b), got, nil
}

// FreezeStudy creates the study root at run time and copies the frozen
// preregistration and spec into it, unchanged. It refuses when the
// preregistration no longer matches its recorded hash.
func FreezeStudy(root string) (string, error) {
	text, sum, err := FrozenPreregistration()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(root, "PREREGISTRATION.md"), []byte(text), 0o644); err != nil {
		return "", err
	}
	spec, _ := frozen.ReadFile("testdata/SPEC.md")
	if err := os.WriteFile(filepath.Join(root, "SPEC.md"), spec, 0o644); err != nil {
		return "", err
	}
	return sum, nil
}
