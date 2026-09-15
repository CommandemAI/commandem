package verifyguard

import "testing"

func TestIsTestPathMatchesConventions(t *testing.T) {
	yes := []string{
		"impl_test.go", "pkg/sub/thing_test.go",
		"test.py", "tests.py", "test_math.py", "math_test.py",
		"tests/anything.py", "test/helper.rb", "spec/models/user.rb", "__tests__/a.js",
		"foo_spec.rb", "foo_test.rb",
		"CalcTest.java", "CalcTests.cs",
		"a.test.ts", "b.spec.jsx", "c.test.mjs",
	}
	for _, p := range yes {
		if !IsTestPath(p) {
			t.Errorf("IsTestPath(%q) = false, want true", p)
		}
	}
	// A false positive REVERTS real work, so these must never match.
	no := []string{
		"impl.py", "main.go", "testing.go", "contest.py", "latest.js",
		"src/protest/handler.go", "attestation.rb", "detest.ts",
		"README.md", "", "testdata/fixture.json",
	}
	for _, p := range no {
		if IsTestPath(p) {
			t.Errorf("IsTestPath(%q) = true, want false", p)
		}
	}
}

func TestTestPathsFilters(t *testing.T) {
	got := TestPaths([]string{"impl.py", "test.py", "main.go", "x_test.go"})
	if len(got) != 2 || got[0] != "test.py" || got[1] != "x_test.go" {
		t.Fatalf("got %v", got)
	}
}
