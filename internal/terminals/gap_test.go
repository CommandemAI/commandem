package terminals

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// firstPromptRow starts a tab whose program prints PROMPT as soon as it runs,
// attaches at 40 rows and returns the window row PROMPT lands on.
func firstPromptRow(t *testing.T, noLauncher bool) int {
	t.Helper()
	m, _ := screenFixture(t)
	m.noLauncher = noLauncher
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := m.Create(ctx, "P", work, "/bin/sh", []string{"-c", "echo PROMPT; sleep 20"})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close(ctx, "P", work, s.ID)
	dump := filepath.Join(t.TempDir(), "hc")
	_ = attachCapture(t, m, "P", work, s.ID, 40, 100, 3*time.Second, "PROMPT", func() {
		cmd := exec.Command(m.Screen, "-c", "/dev/null", "-S", s.Socket, "-p", "0", "-X", "hardcopy", dump)
		cmd.Env = m.env()
		_ = cmd.Run()
		time.Sleep(500 * time.Millisecond)
	})
	b, err := os.ReadFile(dump)
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, "PROMPT") {
			return i
		}
	}
	t.Fatalf("PROMPT not in window:\n%s", b)
	return -1
}

// TestBlankGapWithoutLauncher is the control: starting the shell at once
// leaves screen's 24-row initial window, and attaching at 40 rows pushes the
// first prompt down by the extra rows. It shows the instrument can see a gap.
func TestBlankGapWithoutLauncher(t *testing.T) {
	if row := firstPromptRow(t, true); row < 10 {
		t.Fatalf("expected a blank gap above the first prompt, prompt on row %d", row)
	}
}

// TestFirstPromptHasNoBlankGap: the shell starts only after the first attach
// reports its size, so the first prompt is at the top of a 40-row window.
func TestFirstPromptHasNoBlankGap(t *testing.T) {
	if row := firstPromptRow(t, false); row > 1 {
		t.Fatalf("first prompt on row %d of a 40-row attach; want row 0 or 1", row)
	}
}
