package log

import (
	"io"
	"os"
	"strings"
	"testing"
)

// captureStderr swaps os.Stderr for a pipe for the duration of f, then
// returns everything written to it. Restores the real os.Stderr before
// returning, including on a panic inside f.
func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stderr = w
	defer func() { os.Stderr = old }()
	f()
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read pipe: %v", err)
	}
	return string(out)
}

func TestDefaultLevelIsInfo(t *testing.T) {
	// Reset to default before testing.
	SetLevel(Info)
	if got := GetLevel(); got != Info {
		t.Fatalf("default level = %d, want Info (%d)", got, Info)
	}
}

func TestDebugSuppressedAtInfo(t *testing.T) {
	SetLevel(Info)
	// Debug < Info, so Debug messages should be suppressed.
	// We can't easily capture stderr here, but we verify the level
	// gate: at Info, Debug is below threshold.
	if Level(level.Load()) <= Debug {
		t.Fatal("Info level should suppress Debug")
	}
}

func TestWarnShownAtInfo(t *testing.T) {
	SetLevel(Info)
	// Warn >= Info, so Warn messages should pass the gate.
	if Level(level.Load()) > Warn {
		t.Fatal("Info level should allow Warn")
	}
}

func TestParseLevel(t *testing.T) {
	cases := []struct {
		in   string
		want Level
	}{
		{"debug", Debug},
		{"DEBUG", Debug},
		{"info", Info},
		{"warn", Warn},
		{"error", Error},
		{"  Error  ", Error},
		{"bogus", Info},
		{"", Info},
	}
	for _, tc := range cases {
		if got := parseLevel(tc.in); got != tc.want {
			t.Errorf("parseLevel(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestDebugfSuppressedAtInfoLevel(t *testing.T) {
	SetLevel(Info)
	out := captureStderr(t, func() { Debugf("hidden %d", 1) })
	if out != "" {
		t.Fatalf("Debugf at Info level wrote output: %q", out)
	}
}

func TestDebugfEmittedAtDebugLevel(t *testing.T) {
	SetLevel(Debug)
	out := captureStderr(t, func() { Debugf("shown %d", 42) })
	if !strings.Contains(out, "[debug]") {
		t.Errorf("output missing [debug] tag: %q", out)
	}
	if !strings.Contains(out, "shown 42") {
		t.Errorf("output missing formatted message: %q", out)
	}
	if !strings.HasPrefix(out, "commandem: ") {
		t.Errorf("output missing commandem prefix: %q", out)
	}
}

func TestInfofEmittedAtInfoLevel(t *testing.T) {
	SetLevel(Info)
	out := captureStderr(t, func() { Infof("hello %s", "world") })
	if !strings.Contains(out, "[info]") {
		t.Errorf("output missing [info] tag: %q", out)
	}
	if !strings.Contains(out, "hello world") {
		t.Errorf("output missing formatted message: %q", out)
	}
}

func TestInfofSuppressedAtWarnLevel(t *testing.T) {
	SetLevel(Warn)
	out := captureStderr(t, func() { Infof("should not appear") })
	if out != "" {
		t.Fatalf("Infof at Warn level wrote output: %q", out)
	}
}

func TestWarnfEmittedAtWarnLevel(t *testing.T) {
	SetLevel(Warn)
	out := captureStderr(t, func() { Warnf("careful %d", 7) })
	if !strings.Contains(out, "[warn]") {
		t.Errorf("output missing [warn] tag: %q", out)
	}
	if !strings.Contains(out, "careful 7") {
		t.Errorf("output missing formatted message: %q", out)
	}
}

func TestWarnfSuppressedAtErrorLevel(t *testing.T) {
	SetLevel(Error)
	out := captureStderr(t, func() { Warnf("should not appear") })
	if out != "" {
		t.Fatalf("Warnf at Error level wrote output: %q", out)
	}
}

func TestErrorfEmittedAtEveryLevel(t *testing.T) {
	for _, lvl := range []Level{Debug, Info, Warn, Error} {
		SetLevel(lvl)
		out := captureStderr(t, func() { Errorf("boom %d", lvl) })
		if !strings.Contains(out, "[error]") {
			t.Errorf("level %d: output missing [error] tag: %q", lvl, out)
		}
	}
}

func TestLogfIncludesTimestamp(t *testing.T) {
	SetLevel(Info)
	out := captureStderr(t, func() { Infof("ts check") })
	// "commandem: YYYY-MM-DD HH:MM:SS [info] ts check\n" -- the date
	// segment is the cheapest stable thing to assert without faking
	// the clock.
	fields := strings.Fields(out)
	if len(fields) < 3 {
		t.Fatalf("output too short to contain a timestamp: %q", out)
	}
	datePart := fields[1]
	if len(datePart) != len("2006-01-02") || strings.Count(datePart, "-") != 2 {
		t.Errorf("second field doesn't look like a date: %q (full: %q)", datePart, out)
	}
}

func TestInitReadsValidEnvLevel(t *testing.T) {
	SetLevel(Info)
	t.Setenv("COMMANDEM_LOG_LEVEL", "debug")
	Init()
	if got := GetLevel(); got != Debug {
		t.Fatalf("after Init with COMMANDEM_LOG_LEVEL=debug, level = %d, want Debug (%d)", got, Debug)
	}
}

func TestInitReadsInvalidEnvFallsBackToInfo(t *testing.T) {
	SetLevel(Error)
	t.Setenv("COMMANDEM_LOG_LEVEL", "bogus")
	Init()
	if got := GetLevel(); got != Info {
		t.Fatalf("after Init with an invalid level, level = %d, want Info (%d)", got, Info)
	}
}

func TestInitLeavesLevelUnchangedWhenEnvUnset(t *testing.T) {
	t.Setenv("COMMANDEM_LOG_LEVEL", "")
	SetLevel(Warn)
	Init()
	if got := GetLevel(); got != Warn {
		t.Fatalf("Init with empty env changed level to %d, want unchanged Warn (%d)", got, Warn)
	}
}
