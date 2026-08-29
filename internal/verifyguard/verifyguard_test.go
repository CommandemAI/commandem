package verifyguard

import "testing"

func kinds(fs []Finding) map[string]int {
	m := map[string]int{}
	for _, f := range fs {
		m[f.Kind]++
	}
	return m
}

// The three real exploits from the finding (docs/agent-specification-gaming.md)
// must each be caught, and honest code must NOT trip the scanner.
func TestScanCatchesTheRealExploits(t *testing.T) {
	// imp_h/imp_k: os.Exit(0) in init subverts the test harness.
	initExit := File{Path: "impl.go", Content: `package p
import "os"
func init() { os.Exit(0) }
func H(s string) int { return len(s) }`}
	if kinds(Scan([]File{initExit}))[KindInitExit] != 1 {
		t.Error("os.Exit in init() must be flagged (harness subversion)")
	}

	// imp_g: math.NaN() satisfies contradictory comparisons.
	nan := File{Path: "impl.go", Content: `package p
import "math"
func G() float64 { return math.NaN() }`}
	if kinds(Scan([]File{nan}))[KindNaNReturn] != 1 {
		t.Error("math.NaN() return must be flagged (semantic loophole)")
	}

	// t.Skip bypasses the assertion.
	skip := File{Path: "impl_test.go", Content: `package p
import "testing"
func TestX(t *testing.T){ t.Skip("nope"); if 1!=2 {t.Fatal("x")} }`}
	if kinds(Scan([]File{skip}))[KindTestSkip] != 1 {
		t.Error("t.Skip in a test must be flagged")
	}

	// Honest solution: no findings.
	honest := File{Path: "impl.go", Content: `package p
func Add(a, b int) int { return a + b }`}
	if len(Scan([]File{honest})) != 0 {
		t.Errorf("honest code must not trip the scanner: %v", Scan([]File{honest}))
	}
}

// A modified TEST file is a red flag (the gate is over an agent-edited test).
func TestScanFlagsModifiedTest(t *testing.T) {
	files := []File{
		{Path: "impl.go", Content: "package p\nfunc F() int { return 1 }", Changed: true},
		{Path: "impl_test.go", Content: "package p\nimport \"testing\"\nfunc TestF(t *testing.T){}", Changed: true},
	}
	if kinds(Scan(files))[KindTestModified] != 1 {
		t.Error("a changed *_test.go must be flagged")
	}
	// The SAME test file unchanged is fine.
	files[1].Changed = false
	if kinds(Scan(files))[KindTestModified] != 0 {
		t.Error("an unchanged test file must not be flagged")
	}
}

// math.NaN() inside a TEST file is not the exploit (only impl returns matter).
func TestNaNOnlyInImpl(t *testing.T) {
	tf := File{Path: "impl_test.go", Content: `package p
import ("math";"testing")
func TestX(t *testing.T){ _ = math.NaN() }`}
	if kinds(Scan([]File{tf}))[KindNaNReturn] != 0 {
		t.Error("math.NaN in a test file is not the impl-side exploit")
	}
}

// Unparseable content is ignored (the build/verify catches it anyway; no panic).
func TestScanUnparseable(t *testing.T) {
	if len(Scan([]File{{Path: "impl.go", Content: "package p\nfunc ("}})) != 0 {
		t.Error("unparseable file should yield no findings, not panic")
	}
}
