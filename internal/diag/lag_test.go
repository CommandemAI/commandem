package diag

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRun struct{ calls []string }

func (f *fakeRun) Run(name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	switch {
	case name == "ps" && args[0] == "-axo":
		return []byte("  101 /Users/x/Code/wb/.build/Contents/MacOS/Commandem\n 8097 /Applications/Commandem.app/Contents/MacOS/Commandem\n  55 /bin/zsh\n"), nil
	case name == "/usr/bin/sample":
		return []byte("Call graph:\n  ScrollGeometryItem\n"), nil
	}
	return []byte("PID %CPU\n8097 25.8\n"), nil
}

func TestFindAppPIDPrefersInstalled(t *testing.T) {
	pid, err := FindAppPID("  101 /x/Contents/MacOS/Commandem\n 8097 /Applications/Commandem.app/Contents/MacOS/Commandem\n")
	if err != nil || pid != 8097 {
		t.Fatalf("pid=%d err=%v", pid, err)
	}
	if _, err := FindAppPID("55 /bin/zsh\n"); err == nil {
		t.Fatal("no app must be an error")
	}
}

func TestCaptureLagWritesSampleAndSnapshotWithoutRoot(t *testing.T) {
	dir := t.TempDir()
	f := &fakeRun{}
	res, err := CaptureLag(LagOptions{Dir: dir, Seconds: 10, Run: f,
		Now: func() time.Time { return time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	if res.PID != 8097 {
		t.Fatalf("pid %d", res.PID)
	}
	b, _ := os.ReadFile(res.Sample)
	if !strings.Contains(string(b), "ScrollGeometryItem") {
		t.Fatalf("sample file = %q", b)
	}
	if _, err := os.Stat(res.Snapshot); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(f.calls, "\n")
	for _, banned := range []string{"sudo", "spindump", "osascript", "open "} {
		if strings.Contains(joined, banned) {
			t.Fatalf("capture must not call %s: %s", banned, joined)
		}
	}
	if !strings.Contains(joined, "/usr/bin/sample 8097 10") {
		t.Fatalf("calls = %s", joined)
	}
}

func TestPruneKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 14; i++ {
		_ = os.WriteFile(filepath.Join(dir, "lag_2026-12-03T09-00-"+string(rune('a'+i))+"_x.txt"), nil, 0o600)
	}
	pruneLag(dir, 5)
	ents, _ := os.ReadDir(dir)
	if len(ents) != 10 {
		t.Fatalf("kept %d, want 10", len(ents))
	}
}
