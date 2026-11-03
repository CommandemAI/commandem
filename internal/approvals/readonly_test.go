package approvals

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestListReadOnlyFiltersStaleButNeverUnlinks(t *testing.T) {
	d := t.TempDir()
	live := `{"id":"live","project":"p","tool":"Bash","owner_pid":` + strconv.Itoa(os.Getpid()) + `}`
	dead := `{"id":"dead","project":"p","tool":"Bash","owner_pid":2147483646}`
	expired := `{"id":"old","project":"p","tool":"Bash","owner_pid":` + strconv.Itoa(os.Getpid()) + `,"expires_at":"2020-01-01T00:00:00Z"}`
	for n, b := range map[string]string{"live.json": live, "dead.json": dead, "old.json": expired} {
		if err := os.WriteFile(filepath.Join(d, n), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ListReadOnly(d)
	if err != nil || len(got) != 1 || got[0].ID != "live" {
		t.Fatalf("got %+v err %v", got, err)
	}
	for _, n := range []string{"live.json", "dead.json", "old.json"} {
		if _, err := os.Stat(filepath.Join(d, n)); err != nil {
			t.Fatalf("read-only list removed %s", n)
		}
	}
	if got, err := ListReadOnly(filepath.Join(d, "missing")); err != nil || len(got) != 0 {
		t.Fatalf("missing dir must be healthy-empty: %v %v", got, err)
	}
}
