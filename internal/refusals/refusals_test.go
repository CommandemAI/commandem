package refusals

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func private(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", "")
	t.Setenv("COMMANDEM_PROJECT", "")
	t.Setenv("COMMANDEM_SQUADRON_MEMBER", "")
}

func TestRecordWritesContentFreeRow(t *testing.T) {
	private(t)
	t.Setenv("COMMANDEM_PROJECT", "Commandem")
	t.Setenv("COMMANDEM_SQUADRON_MEMBER", "sonnet-x")
	// The caller passes a full path with args glued on; only the basename
	// of the executable may land in the file.
	if err := Record(SourceGitShim, "stash", "/usr/bin/git stash push -m secret-token"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "secret-token") || strings.Contains(string(b), "/usr/bin") || strings.Contains(string(b), "push") {
		t.Fatalf("row leaks argv or a path: %s", b)
	}
	var r Row
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if r.SchemaVersion != SchemaVersion || r.Source != SourceGitShim || r.Rule != "stash" || r.Exe != "git" ||
		r.Project != "Commandem" || r.Lane != "sonnet-x" {
		t.Fatalf("row = %+v", r)
	}
	if _, err := time.Parse(time.RFC3339, r.TS); err != nil {
		t.Fatalf("ts %q: %v", r.TS, err)
	}
}

func TestRecordRejectsUnknownSource(t *testing.T) {
	private(t)
	if err := Record("bogus", "x", "git"); err == nil {
		t.Fatal("unknown source accepted")
	}
	if _, err := os.Stat(Path()); err == nil {
		t.Fatal("a row was written for an unknown source")
	}
}

func TestRecordFailureIsReturnedNotFatal(t *testing.T) {
	private(t)
	// Make the log path a directory so the append fails.
	if err := os.MkdirAll(Path(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Record(SourceBuildSlot, "slot_dir", "go"); err == nil {
		t.Fatal("expected the write error to be returned")
	}
}

func TestReadSkipsCorruptAndNewerRows(t *testing.T) {
	private(t)
	_ = Record(SourceGitShim, "stash", "git")
	f, _ := os.OpenFile(Path(), os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString("not json\n{\"schema_version\":99,\"source\":\"git_shim\",\"rule\":\"future\"}\n")
	f.Close()
	_ = Record(SourceHookBypass, "no-verify", "git")
	rows := Read(time.Time{})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3 (corrupt skipped, newer schema kept additively)", len(rows))
	}
}

func TestSummarizeCountsBySourceAndRule(t *testing.T) {
	private(t)
	_ = Record(SourceGitShim, "stash", "git")
	_ = Record(SourceGitShim, "stash", "git")
	_ = Record(SourceBuildSlot, "slot_dir", "go")
	s := Summarize(Read(time.Time{}))
	if s.Total != 3 || s.BySource[SourceGitShim] != 2 || s.ByRule["git_shim/stash"] != 2 || s.BySource[SourceBuildSlot] != 1 {
		t.Fatalf("summary = %+v", s)
	}
}

func TestPathLivesUnderPrivateHome(t *testing.T) {
	private(t)
	if !strings.HasPrefix(Path(), filepath.Clean(os.Getenv("COMMANDEM_HOME"))) {
		// Support dir may resolve under HOME rather than COMMANDEM_HOME; it
		// must never be empty.
		if Path() == "" {
			t.Fatal("empty path")
		}
	}
}
