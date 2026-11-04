package agents

import (
	"os"
	"strings"
	"testing"
)

func TestRecentReceiptsStrictReportsOversizedLine(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	good := `{"run_id":"r1","project":"p","reason":"done"}`
	huge := `{"run_id":"r2","task":"` + strings.Repeat("x", 1100*1024) + `"}`
	after := `{"run_id":"r3","project":"p"}`
	if err := os.WriteFile(receiptPath(), []byte(good+"\n"+huge+"\n"+after+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceiptsStrict(0)
	if err == nil {
		t.Fatal("an oversized line must be reported, not read as 'no receipt'")
	}
	if len(got) != 1 || got[0].RunID != "r1" {
		t.Fatalf("partial results lost: %+v", got)
	}
	// The legacy accessor keeps its old behavior for existing callers.
	if old, oerr := RecentReceipts(0); oerr != nil || len(old) != 1 {
		t.Fatalf("legacy changed: %v %v", old, oerr)
	}
}

func TestLoadStoreReadOnlyDoesNotQuarantine(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := os.WriteFile(StorePath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadStoreReadOnly(); err == nil {
		t.Fatal("corrupt store should be an error")
	}
	if _, err := os.Stat(StorePath()); err != nil {
		t.Fatalf("file was moved: %v", err)
	}
	if _, err := os.Stat(StorePath() + ".corrupt"); err == nil {
		t.Fatal("read-only load wrote a .corrupt file")
	}
}
