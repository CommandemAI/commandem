package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/handoffnote"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

func TestRecordHandoffNoteWritesForStandardChatsOnly(t *testing.T) {
	work := freshSeedEnv(t)
	home := filepath.Join(filepath.Dir(work), "acct")
	body := acctBody(4, "7. Pending Tasks:\n   - finish the carry-over\n9. Optional Next Step:\n   Run the tests.\n")
	dir := filepath.Join(home, "projects", claude.EncodePath(work))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sess-1.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := ChatOpts{Project: "proj", WorkingDir: work, AgentHome: home}

	inc := opts
	inc.Incognito = true
	recordHandoffNote(inc, "sess-1", handoffnote.KindSessionEnd)
	strict := opts
	strict.PrivacyMode = PrivacyStrict
	recordHandoffNote(strict, "sess-1", handoffnote.KindSessionEnd)
	if _, err := os.Stat(handoffnote.Path("proj")); !os.IsNotExist(err) {
		t.Fatal("incognito and strict chats must never write the note")
	}

	recordHandoffNote(opts, "sess-1", handoffnote.KindSessionEnd)
	n, err := handoffnote.Load("proj")
	if err != nil || len(n.Threads) != 1 || !strings.Contains(n.Threads[0], "finish the carry-over") || n.Sources[0].Session != "sess-1" {
		t.Fatalf("note = %+v, %v", n, err)
	}
}
