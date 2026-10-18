package findings

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type locationFixture struct {
	dir, binary string
	t           *testing.T
}

func newLocationFixture(t *testing.T) *locationFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("private POSIX symlink fixture; Windows runtime unqualified")
	}
	binary, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	f := &locationFixture{dir: dir, binary: binary, t: t}
	f.git("init", "-q", "-b", "main")
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"regular.go": "first\nsecond\n", "folder/child.go": "child\n", ":(glob)literal.go": "literal\n", "line\nbreak.go": "newline\n", "tab\tname.go": "tab\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("regular.go", filepath.Join(dir, "link.go")); err != nil {
		t.Fatal(err)
	}
	f.git("add", "--", ".")
	f.git("commit", "-q", "-m", "private location fixture")
	return f
}
func (f *locationFixture) command(args ...string) *exec.Cmd {
	f.t.Helper()
	argv := append([]string{"-c", "core.hooksPath=" + os.DevNull, "-C", f.dir, "--literal-pathspecs"}, args...)
	c := exec.Command(f.binary, argv...)
	c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_AUTHOR_NAME=Fixture", "GIT_COMMITTER_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com")
	return c
}
func (f *locationFixture) git(args ...string) string {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := f.command(args...)
	cmd = exec.CommandContext(ctx, cmd.Path, cmd.Args[1:]...)
	cmd.Env = f.command().Env
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("private Git setup %q failed: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
func checkLocation(t *testing.T, dir, file string) ([]Result, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return ValidateAtHEAD(ctx, dir, []Finding{{File: file, Line: 1, Grade: GradeConfirmed, Detail: "private fixture"}})
}

func TestValidateAtHEADClassifiesGitLocations(t *testing.T) {
	t.Run("regular_and_literal_names", func(t *testing.T) {
		f := newLocationFixture(t)
		for _, name := range []string{"regular.go", ":(glob)literal.go", "line\nbreak.go", "tab\tname.go"} {
			got, err := checkLocation(t, f.dir, name)
			if err != nil || len(got) != 1 || !got[0].Valid {
				t.Fatalf("real literal path %q: %+v %v", name, got, err)
			}
		}
	})
	t.Run("genuine_absence", func(t *testing.T) {
		f := newLocationFixture(t)
		got, err := checkLocation(t, f.dir, "absent.go")
		if err != nil || len(got) != 1 || got[0].Valid || !strings.Contains(got[0].Reason, "does not exist") {
			t.Fatalf("real missing path: %+v %v", got, err)
		}
	})
	for _, name := range []string{"folder", "link.go"} {
		t.Run("nonregular_"+name, func(t *testing.T) {
			f := newLocationFixture(t)
			got, err := checkLocation(t, f.dir, name)
			if err != nil || len(got) != 1 || got[0].Valid || !strings.Contains(got[0].Reason, "not a regular file") {
				t.Errorf("known nonregular entry must not become source lines or absence: %+v %v", got, err)
			}
		})
	}
	t.Run("unavailable_blob_is_infrastructure", func(t *testing.T) {
		f := newLocationFixture(t)
		oid := f.git("rev-parse", "HEAD:regular.go")
		admin := f.git("rev-parse", "--absolute-git-dir")
		if len(oid) != 40 || admin != filepath.Join(f.dir, ".git") {
			t.Fatal("invalid private loose-object fixture identity")
		}
		object := filepath.Join(admin, "objects", oid[:2], oid[2:])
		if err := os.Remove(object); err != nil {
			t.Fatal(err)
		}
		// These observations are independent of the validator verdict: committed
		// tree entry remains, but reading the referenced actual blob fails.
		entry := f.git("ls-tree", "-z", "HEAD", "--", "regular.go")
		if !strings.Contains(entry, " blob "+oid+"\tregular.go") {
			t.Fatal("invalid fixture: committed entry missing")
		}
		if err := f.command("cat-file", "-e", oid).Run(); err == nil {
			t.Fatal("invalid fixture: blob is still readable")
		}
		got, err := checkLocation(t, f.dir, "regular.go")
		t.Logf("tree_entry=%q unavailable_blob=%s results=%+v error=%v", entry, oid, got, err)
		if err == nil || got != nil {
			t.Errorf("unavailable evidence must be infrastructure error, never fabricated missing location: %+v %v", got, err)
		}
		absent, err := checkLocation(t, f.dir, "absent.go")
		if err != nil || len(absent) != 1 || absent[0].Valid || !strings.Contains(absent[0].Reason, "does not exist") {
			t.Errorf("unrelated unavailable blob must not hide genuine absence: %+v %v", absent, err)
		}
	})
}

func TestValidateAtHEADRejectsUnusableGitLocationEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		exit          string
	}{
		{"truncated_record", "100644 blob " + strings.Repeat("a", 40) + "\tregular.go", "0"},
		{"extra_record", "100644 blob " + strings.Repeat("a", 40) + "\tregular.go\x00other\x00", "0"},
		{"wrong_path", "100644 blob " + strings.Repeat("a", 40) + "\tother.go\x00", "0"},
		{"invalid_oid", "100644 blob nope\tregular.go\x00", "0"},
		{"invalid_mode_type", "100644 tree " + strings.Repeat("a", 40) + "\tregular.go\x00", "0"},
		{"transport_failure", "", "7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLocationFixture(t)
			bin := t.TempDir()
			payload := filepath.Join(bin, "payload")
			marker := filepath.Join(bin, "delivered")
			read := filepath.Join(bin, "unexpected-blob")
			if err := os.WriteFile(payload, []byte(tc.payload), 0600); err != nil {
				t.Fatal(err)
			}
			shim := `#!/bin/sh
if [ "$3" = "--literal-pathspecs" ] && [ "$4" = "ls-tree" ]; then
 printf 'delivered\n' > "$LOCATION_MARKER"
 cat "$LOCATION_PAYLOAD"
 printf 'fixture-private-diagnostic\n' >&2
 exit "$LOCATION_EXIT"
fi
if [ "$3" = "show" ]; then printf 'unexpected\n' > "$LOCATION_READ"; exit 93; fi
exec "$LOCATION_REAL_GIT" "$@"
`
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(shim), 0700); err != nil {
				t.Fatal(err)
			}
			for k, v := range map[string]string{"PATH": bin + string(os.PathListSeparator) + os.Getenv("PATH"), "LOCATION_REAL_GIT": f.binary, "LOCATION_MARKER": marker, "LOCATION_READ": read, "LOCATION_PAYLOAD": payload, "LOCATION_EXIT": tc.exit} {
				t.Setenv(k, v)
			}
			got, err := checkLocation(t, f.dir, "regular.go")
			if err == nil || got != nil {
				t.Fatalf("incomplete/failed observation must not become missing/valid verdict: %+v %v", got, err)
			}
			if strings.Contains(err.Error(), "fixture-private-diagnostic") {
				t.Fatal("raw Git diagnostic echoed")
			}
			if mark, e := os.ReadFile(marker); e != nil || string(mark) != "delivered\n" {
				t.Fatalf("invalid fixture: tree fault undelivered: %q %v", mark, e)
			}
			if _, e := os.Stat(read); !os.IsNotExist(e) {
				t.Fatalf("unusable tree observation reached a blob read: %v", e)
			}
		})
	}
}

func TestValidateAtHEADRefusesNoncanonicalLocationsAndCancellation(t *testing.T) {
	f := newLocationFixture(t)
	for _, name := range []string{"./regular.go", "folder/../regular.go", "../regular.go", "/regular.go", "regular.go\x00other"} {
		got, err := checkLocation(t, f.dir, name)
		if err != nil || len(got) != 1 || got[0].Valid || !strings.Contains(got[0].Reason, "not a canonical") {
			t.Fatalf("noncanonical citation %q: %+v %v", name, got, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := ValidateAtHEAD(ctx, f.dir, []Finding{{File: "regular.go", Line: 1, Grade: GradeConfirmed, Detail: "x"}})
	if err == nil || got != nil {
		t.Fatalf("pre-cancelled validation must not make file verdicts: %+v %v", got, err)
	}
}

func TestHEADLocationWireKinds(t *testing.T) {
	for _, tc := range []struct {
		name, mode, kind, oid string
		regular               bool
	}{
		{"regular", "100644", "blob", strings.Repeat("a", 40), true},
		{"executable", "100755", "blob", strings.Repeat("b", 40), true},
		{"sha256_syntax_only", "100644", "blob", strings.Repeat("c", 64), true},
		{"tree", "040000", "tree", strings.Repeat("d", 40), false},
		{"symlink", "120000", "blob", strings.Repeat("e", 40), false},
		{"gitlink", "160000", "commit", strings.Repeat("f", 40), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			why, err := parseHEADLocation([]byte(tc.mode+" "+tc.kind+" "+tc.oid+"\tliteral\tline\nname\x00"), "literal\tline\nname")
			if err != nil || (why == "") != tc.regular {
				t.Fatalf("injected valid tree wire: reason=%q error=%v", why, err)
			}
		})
	}
}
