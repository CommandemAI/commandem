package webshot

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestChromeArgs(t *testing.T) {
	args := chromeArgs("http://localhost:3000", "/tmp/out.png", "/tmp/udd", Options{Width: 800, Height: 600, Wait: 500 * time.Millisecond})
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--headless=new",
		"--window-size=800,600",
		"--screenshot=/tmp/out.png",
		"--user-data-dir=/tmp/udd",
		"--virtual-time-budget=500",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args missing %q in: %s", want, joined)
		}
	}
	// The URL must be the LAST arg (Chrome treats a trailing positional as the
	// page to load).
	if args[len(args)-1] != "http://localhost:3000" {
		t.Errorf("url must be the last arg, got %q", args[len(args)-1])
	}
}

func TestChromeArgsDefaults(t *testing.T) {
	args := chromeArgs("about:blank", "/tmp/o.png", "/tmp/u", Options{})
	j := strings.Join(args, " ")
	if !strings.Contains(j, "--window-size=1280,900") {
		t.Errorf("default window size not applied: %s", j)
	}
	if !strings.Contains(j, "--virtual-time-budget=800") {
		t.Errorf("default wait not applied: %s", j)
	}
}

// COMMANDEM_CHROME override is honored when it points at a real file.
func TestChromePathOverride(t *testing.T) {
	f := t.TempDir() + "/fake-chrome"
	if err := writeExec(t, f); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CHROME", f)
	got, ok := ChromePath()
	if !ok || got != f {
		t.Errorf("override not honored: got %q ok=%v", got, ok)
	}
}

func writeExec(t *testing.T, path string) error {
	t.Helper()
	return os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755)
}

// TestCaptureLive exercises the REAL headless-Chrome capture. Opt-in
// (COMMANDEM_WEBSHOT_LIVE=1) so the normal suite stays fast + doesn't launch a
// browser; skipped when no browser is present.
func TestCaptureLive(t *testing.T) {
	if os.Getenv("COMMANDEM_WEBSHOT_LIVE") == "" {
		t.Skip("set COMMANDEM_WEBSHOT_LIVE=1 to run the real headless-Chrome capture")
	}
	if _, ok := ChromePath(); !ok {
		t.Skip("no headless browser found")
	}
	out := t.TempDir() + "/shot.png"
	if err := Capture(context.Background(), "data:text/html,<h1 style='color:teal'>polaris</h1>", out, Options{Width: 480, Height: 180, Wait: 300 * time.Millisecond}); err != nil {
		t.Fatalf("Capture: %v", err)
	}
	fi, err := os.Stat(out)
	if err != nil || fi.Size() == 0 {
		t.Fatalf("no PNG produced: %v", err)
	}
	t.Logf("captured %d bytes", fi.Size())
}
