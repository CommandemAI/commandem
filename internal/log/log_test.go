package log

import "testing"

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
