package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// sentinel base profile: isolates these tests from WriteConfinedProfile's own
// content, so the "extends, doesn't replace" assertion below is unambiguous.
const testBaseProfile = "BASEPROFILE"

func TestAugmentProfileWithProtectedFiles(t *testing.T) {
	t.Run("empty globs returns base unchanged", func(t *testing.T) {
		got := AugmentProfileWithProtectedFiles(testBaseProfile, nil, t.TempDir())
		if got != testBaseProfile {
			t.Errorf("got %q, want unchanged base profile %q", got, testBaseProfile)
		}
	})

	t.Run("one literal glob produces the expected deny clause", func(t *testing.T) {
		wt := t.TempDir()
		target := filepath.Join(wt, "secret_test.go")
		if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		resolved, err := filepath.EvalSymlinks(target)
		if err != nil {
			t.Fatal(err)
		}

		got := AugmentProfileWithProtectedFiles(testBaseProfile, []string{"secret_test.go"}, wt)

		if !strings.HasPrefix(got, testBaseProfile) {
			t.Errorf("augmented profile does not extend the base profile: %q", got)
		}
		want := fmt.Sprintf(`(deny file-write* (literal %q))`, resolved)
		if !strings.Contains(got, want) {
			t.Errorf("missing expected deny clause %q in %q", want, got)
		}
	})

	t.Run("multiple globs including a wildcard are all present", func(t *testing.T) {
		wt := t.TempDir()
		names := []string{"prefix-one.txt", "prefix-two.txt", "explicit.go"}
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(wt, n), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		// A file that must NOT match the wildcard, proving the wildcard
		// actually filters rather than the test accidentally passing because
		// every file in the dir got swept up.
		if err := os.WriteFile(filepath.Join(wt, "unrelated.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}

		got := AugmentProfileWithProtectedFiles(testBaseProfile, []string{"prefix-*.txt", "explicit.go"}, wt)

		for _, n := range names {
			resolved, err := filepath.EvalSymlinks(filepath.Join(wt, n))
			if err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf(`(deny file-write* (literal %q))`, resolved)
			if !strings.Contains(got, want) {
				t.Errorf("missing expected deny clause for %s: want %q in %q", n, want, got)
			}
		}
		unrelatedResolved, err := filepath.EvalSymlinks(filepath.Join(wt, "unrelated.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, fmt.Sprintf(`(literal %q)`, unrelatedResolved)) {
			t.Errorf("wildcard matched a file it should not have: %q", got)
		}
	})

	t.Run("glob matching zero files leaves profile unchanged", func(t *testing.T) {
		wt := t.TempDir()
		got := AugmentProfileWithProtectedFiles(testBaseProfile, []string{"no-such-file-*.go"}, wt)
		if got != testBaseProfile {
			t.Errorf("got %q, want unchanged base profile %q", got, testBaseProfile)
		}
	})

	t.Run("directory match produces a subpath deny clause", func(t *testing.T) {
		wt := t.TempDir()
		dir := filepath.Join(wt, "protected-dir")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}

		got := AugmentProfileWithProtectedFiles(testBaseProfile, []string{"protected-dir"}, wt)

		want := fmt.Sprintf(`(deny file-write* (subpath %q))`, resolved)
		if !strings.Contains(got, want) {
			t.Errorf("missing expected subpath deny clause %q in %q", want, got)
		}
		if strings.Contains(got, fmt.Sprintf(`(literal %q)`, resolved)) {
			t.Errorf("directory match produced a literal clause instead of subpath: %q", got)
		}
	})
}

func TestResolveProtectedFilesFailsClosedAndCanonicalizes(t *testing.T) {
	wt := t.TempDir()
	for _, name := range []string{"a_test.go", "b_test.go"} {
		if err := os.WriteFile(filepath.Join(wt, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := ResolveProtectedFiles([]string{"*_test.go", "a_test.go"}, wt)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || !filepath.IsAbs(paths[0]) || paths[0] >= paths[1] {
		t.Fatalf("resolved paths are not canonical, deduplicated, and sorted: %v", paths)
	}
	for _, tc := range []struct {
		name    string
		pattern string
		want    string
	}{
		{name: "empty", pattern: " ", want: "is empty"},
		{name: "invalid", pattern: "[", want: "syntax error"},
		{name: "unmatched", pattern: "missing-*.go", want: "matched no existing paths"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ResolveProtectedFiles([]string{tc.pattern}, wt)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

// TestAugmentedProfileDeniesProtectedFileWrite proves, against REAL
// sandbox-exec, that a deny clause appended after WriteConfinedProfile's
// allow-workDir clause actually wins (deny-over-allow by later order and
// higher specificity) -- not assumed, measured. It also proves a write
// elsewhere in the same workDir still succeeds, so this is confinement of
// ONE file, not the whole tree.
func TestAugmentedProfileDeniesProtectedFileWrite(t *testing.T) {
	requireSandbox(t)

	wt := t.TempDir()
	protected := filepath.Join(wt, "protected_test.go")
	const originalContent = "original"
	if err := os.WriteFile(protected, []byte(originalContent), 0o644); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(wt, "other.go")

	base := WriteConfinedProfile([]string{wt})
	augmented := AugmentProfileWithProtectedFiles(base, []string{"protected_test.go"}, wt)

	runUnderProfile := func(script string) (string, bool) {
		t.Helper()
		out, err := exec.Command(sandboxExecPath, "-p", augmented, "/bin/sh", "-c", script).CombinedOutput()
		return string(out), err == nil
	}

	// A write to the protected file must be denied and the content unchanged
	// -- proving deny-over-allow ordering for real, not by assumption.
	if out, ok := runUnderProfile("echo tampered > " + protected); ok {
		t.Errorf("write to the protected file was allowed under the augmented profile; output: %s", out)
	}
	if b, err := os.ReadFile(protected); err != nil || string(b) != originalContent {
		t.Fatalf("protected file content changed: err=%v content=%q", err, b)
	}

	// A write elsewhere in the same workDir still succeeds.
	if out, ok := runUnderProfile("echo ok > " + other); !ok {
		t.Fatalf("write elsewhere in workDir was denied under the augmented profile; output: %s", out)
	}
	if b, err := os.ReadFile(other); err != nil || strings.TrimSpace(string(b)) != "ok" {
		t.Fatalf("unprotected file not written: err=%v content=%q", err, b)
	}
}
