package outbox

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

var t0 = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)

func TestAppendWritesOneVersionedLineWithPolicyLevel(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	n := New(KindSignIn, "claude sign-in expired", "fix it", "notifications", "", t0)
	if err := Append(p, n); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if strings.Count(string(b), "\n") != 1 {
		t.Fatalf("want one line, got %q", b)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["v"].(float64) != 1 || got["type"] != "note" || got["kind"] != KindSignIn ||
		got["level"] != LevelAlert || got["destination"] != "notifications" || got["id"] == "" {
		t.Fatalf("unexpected record %v", got)
	}
	if info, _ := os.Stat(p); info.Mode().Perm() != 0o600 {
		t.Fatalf("outbox must be 0600, got %v", info.Mode().Perm())
	}
}

func TestKindSplit(t *testing.T) {
	for _, k := range []string{KindSignIn, KindDeploymentCap} {
		if p := PolicyFor(k); !p.MustDeliver || p.Level != LevelAlert {
			t.Errorf("%s: want must-deliver alert, got %+v", k, p)
		}
	}
	for _, k := range []string{KindCLIHealth, KindClaudeVersion, KindDirectiveSync, KindScreenshot, "some_future_kind"} {
		if p := PolicyFor(k); p.MustDeliver || p.Level != LevelQuiet {
			t.Errorf("%s: want quiet and waiting, got %+v", k, p)
		}
	}
}

func TestCapDropsOldestLines(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	for i := 0; i < MaxLines+25; i++ {
		n := New(KindCLIHealth, fmt.Sprintf("t%d", i), "", "", "", t0)
		if err := Append(p, n); err != nil {
			t.Fatal(err)
		}
	}
	notes := Unclaimed(p)
	if len(notes) != MaxLines {
		t.Fatalf("want %d kept, got %d", MaxLines, len(notes))
	}
	if notes[0].Title != "t25" || notes[len(notes)-1].Title != fmt.Sprintf("t%d", MaxLines+24) {
		t.Fatalf("oldest must go first: %q .. %q", notes[0].Title, notes[len(notes)-1].Title)
	}
}

func TestTornTailIsSkippedAndNextAppendSurvives(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	good := New(KindCLIHealth, "first", "", "", "", t0)
	if err := Append(p, good); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"v":1,"type":"note","id":"ob-torn","title":"half`) // no newline: crash mid-write
	f.Close()
	if got := Unclaimed(p); len(got) != 1 || got[0].Title != "first" {
		t.Fatalf("torn tail must be skipped, got %+v", got)
	}
	next := New(KindCLIHealth, "second", "", "", "", t0)
	if err := Append(p, next); err != nil {
		t.Fatal(err)
	}
	got := Unclaimed(p)
	if len(got) != 2 || got[1].Title != "second" {
		t.Fatalf("next record must not be swallowed by the torn fragment, got %+v", got)
	}
}

func TestClaimIsExactlyOnceAcrossConcurrentClaimers(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	n := New(KindSignIn, "x", "", "", "", t0)
	_ = Append(p, n)
	var wins int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			won, err := Claim(p, n.ID, fmt.Sprintf("c%d", i), t0)
			if err != nil {
				t.Error(err)
			}
			if won {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("want exactly one winner, got %d", wins)
	}
	if len(Unclaimed(p)) != 0 {
		t.Fatal("a claimed note must not be listed as unclaimed")
	}
}

func TestAppRunningUsesALiveLockNotTheFile(t *testing.T) {
	dir := t.TempDir()
	if AppRunning(dir) {
		t.Fatal("no lock file means not running")
	}
	lock := filepath.Join(dir, PresenceFile)
	// A stale file left by a dead process: exists, nobody holds it.
	if err := os.WriteFile(lock, []byte("pid 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if AppRunning(dir) {
		t.Fatal("a stale lock file must not look like a running app")
	}
	holder, _ := os.OpenFile(lock, os.O_RDWR, 0o600)
	if err := filelock.Lock(holder); err != nil {
		t.Fatal(err)
	}
	if !AppRunning(dir) {
		t.Fatal("a held lock means running")
	}
	holder.Close() // process exit drops the lock
	if AppRunning(dir) {
		t.Fatal("after the holder is gone the app is not running")
	}
	// The probe must not leave the lock held (the app takes it blocking).
	again, _ := os.OpenFile(lock, os.O_RDWR, 0o600)
	defer again.Close()
	if ok, _ := filelock.TryLock(again); !ok {
		t.Fatal("probe leaked the lock")
	}
}
