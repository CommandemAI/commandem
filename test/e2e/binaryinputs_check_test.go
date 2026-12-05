package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// The cache-key control: the files TestMain reads must include the binary's own
// sources (cmd/commandem and the internal packages it builds from) and go.mod,
// or a cached e2e pass could hide a change that breaks the binary.
func TestBinaryInputsCoverTheBuiltBinarySources(t *testing.T) {
	readBinaryInputs()
	if len(binaryInputs) == 0 {
		t.Fatal("TestMain recorded no binary inputs; a cached e2e pass could hide a cmd/commandem change")
	}
	want := []string{
		filepath.Join("cmd", "commandem", "slot.go"),
		filepath.Join("internal", "buildslot", "buildslot.go"),
		"go.mod",
	}
	for _, suffix := range want {
		found := false
		for _, f := range binaryInputs {
			if strings.HasSuffix(f, string(filepath.Separator)+suffix) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("binary inputs must include %s (%d files tracked)", suffix, len(binaryInputs))
		}
	}
	for _, f := range binaryInputs {
		if strings.HasSuffix(f, "_test.go") {
			t.Errorf("test files are not binary inputs: %s", f)
		}
	}
}
