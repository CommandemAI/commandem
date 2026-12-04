package opencodepreflight

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// mkDB builds a throwaway store with the real v2.4.4 column names. Values are
// placeholders, never a real credential.
func mkDB(t *testing.T, rows string) string {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	db := filepath.Join(t.TempDir(), "opencode.db")
	sql := "CREATE TABLE credential (id TEXT, integration_id TEXT, label TEXT, value TEXT, active INTEGER);" + rows
	if out, err := exec.Command("sqlite3", db, sql).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return db
}

func TestReadIntegrationsAgainstRealSchema(t *testing.T) {
	db := mkDB(t, "INSERT INTO credential VALUES ('c1','github-copilot','l','PLACEHOLDER',1);")
	got, err := ReadIntegrations(db)
	if err != nil || len(got) != 1 || got[0] != "github-copilot" {
		t.Fatalf("got %v err %v", got, err)
	}
}

func TestReadIntegrationsRefusesInactiveCopilot(t *testing.T) {
	db := mkDB(t, "INSERT INTO credential VALUES ('c1','github-copilot','l','PLACEHOLDER',0);")
	if _, err := ReadIntegrations(db); err == nil || !strings.Contains(err.Error(), "active") {
		t.Fatalf("inactive copilot row must be refused, err=%v", err)
	}
}

func TestReadIntegrationsKeepsOtherRowsVisible(t *testing.T) {
	db := mkDB(t, "INSERT INTO credential VALUES ('c1','github-copilot','l','P',1),('c2','openai','l','P',0);")
	got, err := ReadIntegrations(db)
	if err != nil || Check(Input{Integrations: got}).OK {
		t.Fatalf("an extra openai row must be refused: %v %v", got, err)
	}
}
