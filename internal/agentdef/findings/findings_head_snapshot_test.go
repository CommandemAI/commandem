package findings_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentdef/findings"
)

// A and B cannot both support the mixed pair. The shim delegates every blob
// read to real Git and advances only this private fixture ref after a.go.
func TestValidateAtHEADUsesOneRevision(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX delegating Git fixture; Windows runtime unqualified")
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	realGit, err = filepath.Abs(realGit)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		a, b    int
		wantAll bool
	}{
		{"incompatible_revision_pair", 10, 10, false},
		{"healthy_on_both_revisions", 1, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			repo := filepath.Join(root, "repo")
			if err := os.Mkdir(repo, 0700); err != nil {
				t.Fatal(err)
			}
			git := func(args ...string) string {
				t.Helper()
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				argv := append([]string{"-c", "core.hooksPath=" + os.DevNull, "-C", repo}, args...)
				cmd := exec.CommandContext(ctx, realGit, argv...)
				cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
					"GIT_AUTHOR_NAME=Fixture", "GIT_COMMITTER_NAME=Fixture",
					"GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com")
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("fixture git %v: %v %s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			write := func(name string, n int) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(repo, name), []byte(strings.Repeat("line\n", n)), 0600); err != nil {
					t.Fatal(err)
				}
			}
			git("init", "-q", "-b", "main")
			write("a.go", 10)
			write("b.go", 1)
			git("add", "--", "a.go", "b.go")
			git("commit", "-q", "-m", "fixture A")
			a := git("rev-parse", "HEAD")
			write("a.go", 1)
			write("b.go", 10)
			git("add", "--", "a.go", "b.go")
			git("commit", "-q", "-m", "fixture B")
			b := git("rev-parse", "HEAD")
			// Keep the worktree at B while the ref starts at A: this API promises
			// committed reads, so neither the dirty worktree nor the later HEAD wins.
			git("update-ref", "refs/heads/main", a, b)
			if git("rev-parse", "HEAD") != a {
				t.Fatal("invalid fixture: initial HEAD not A")
			}
			bin := filepath.Join(root, "bin")
			if err := os.Mkdir(bin, 0700); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(root, "switch.marker")
			trace := filepath.Join(root, "reads.log")
			shim := `#!/bin/sh
if [ "$1" = "-C" ] && [ "$3" = "show" ]; then
 printf '%s\n' "$4" >> "$FINDINGS_READ_TRACE"
 "$FINDINGS_REAL_GIT" "$@"
 code=$?
 if [ "$code" = 0 ] && [ ! -e "$FINDINGS_SWITCH_MARKER" ]; then
  case "$4" in
   *:a.go)
    "$FINDINGS_REAL_GIT" -C "$2" update-ref refs/heads/main "$FINDINGS_NEXT_OID" "$FINDINGS_FIRST_OID" || exit 91
    printf 'advanced\n' > "$FINDINGS_SWITCH_MARKER"
    ;;
  esac
 fi
 exit "$code"
fi
exec "$FINDINGS_REAL_GIT" "$@"
`
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(shim), 0700); err != nil {
				t.Fatal(err)
			}
			for k, v := range map[string]string{"PATH": bin + string(os.PathListSeparator) + os.Getenv("PATH"), "FINDINGS_REAL_GIT": realGit, "FINDINGS_SWITCH_MARKER": marker, "FINDINGS_READ_TRACE": trace, "FINDINGS_NEXT_OID": b, "FINDINGS_FIRST_OID": a} {
				t.Setenv(k, v)
			}
			input := []findings.Finding{{File: "a.go", Line: tc.a, Grade: findings.GradeConfirmed, Detail: "fixture a"}, {File: "b.go", Line: tc.b, Grade: findings.GradeConfirmed, Detail: "fixture b"}}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			got, err := findings.ValidateAtHEAD(ctx, repo, input)
			if err != nil {
				t.Fatalf("instrument invalid: validation transport failed: %v", err)
			}
			mark, err := os.ReadFile(marker)
			if err != nil || string(mark) != "advanced\n" || git("rev-parse", "HEAD") != b {
				t.Fatalf("instrument invalid: ref advance not delivered: %v %q", err, mark)
			}
			reads, err := os.ReadFile(trace)
			if err != nil {
				t.Fatal(err)
			}
			expr := strings.Split(strings.TrimSuffix(string(reads), "\n"), "\n")
			if len(expr) != 2 || !strings.HasSuffix(expr[0], ":a.go") || !strings.HasSuffix(expr[1], ":b.go") {
				t.Fatalf("instrument invalid: real blob expressions %q", expr)
			}
			if expr[0] != a+":a.go" || expr[1] != a+":b.go" {
				t.Errorf("blob reads must use the same initial full commit: %q", expr)
			}
			t.Logf("initial=%s current=%s real_blob_reads=%q results=%+v", a, b, expr, got)
			if len(got) != 2 {
				t.Fatalf("got %d results, want2", len(got))
			}
			if findings.AllValid(got) != tc.wantAll {
				t.Errorf("mixed revision admission=%t, want%t: A supports a10/b1, B supports a1/b10; got%+v", findings.AllValid(got), tc.wantAll, got)
			}
			if !got[0].Valid || got[1].Valid != tc.wantAll {
				t.Errorf("results must describe the single initial revision A: %+v", got)
			}
		})
	}
}

func TestValidateAtHEADRefusesUnusableCommitAnchor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX Git response fixture; Windows runtime unqualified")
	}
	for _, tc := range []struct{ name, response string }{
		{"abbreviated", "1234567"},
		{"non_hex", strings.Repeat("z", 40)},
		{"multiple_objects", strings.Repeat("a", 40) + "\n" + strings.Repeat("b", 40)},
		{"unborn_or_missing", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			marker := filepath.Join(root, "unexpected-read")
			// Only the anchor transport is injected. A blob call is itself a
			// failure, so an invalid anchor cannot become a per-file verdict.
			script := `#!/bin/sh
if [ "$3" = "rev-parse" ] && [ "$4" = "--git-dir" ]; then
 printf '.git\n'; exit 0
fi
if [ "$3" = "rev-parse" ] && [ "$4" = "--verify" ] && [ "$5" = "HEAD^{commit}" ]; then
 if [ -z "$FINDINGS_ANCHOR" ]; then exit 1; fi
 printf '%s\n' "$FINDINGS_ANCHOR"; exit 0
fi
printf 'unexpected\n' > "$FINDINGS_UNEXPECTED"
exit 92
`
			if err := os.WriteFile(filepath.Join(root, "git"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("FINDINGS_ANCHOR", tc.response)
			t.Setenv("FINDINGS_UNEXPECTED", marker)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			got, err := findings.ValidateAtHEAD(ctx, root, []findings.Finding{{File: "a.go", Line: 1, Grade: findings.GradeConfirmed, Detail: "x"}})
			if err == nil || got != nil {
				t.Fatalf("unusable anchor must return infrastructure error, not findings: %+v, %v", got, err)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("unusable anchor reached a blob read: %v", err)
			}
		})
	}
}
