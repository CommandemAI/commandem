package sysmon

import "testing"

// The parser bug that shipped first: Fields()-ing the whole ps line fragmented
// executable paths containing spaces into "Go"/"Fi"/"Library". Pin the fix.
func TestParsePSLineHandlesSpacesInPath(t *testing.T) {
	cases := []struct {
		line string
		pid  int
		cpu  float64
		rss  float64
		comm string
	}{
		{"  1234  99.5  204800 /Users/x/cargo-targets/hearthsim/release/cfr-train-neural",
			1234, 99.5, 204800, "/Users/x/cargo-targets/hearthsim/release/cfr-train-neural"},
		{"567 78.0 640000 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			567, 78.0, 640000, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		{"42 0.3 16000 /System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer",
			42, 0.3, 16000, "/System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer"},
	}
	for _, c := range cases {
		pid, cpu, rss, comm, ok := parsePSLine(c.line)
		if !ok {
			t.Errorf("parse failed for %q", c.line)
			continue
		}
		if pid != c.pid || cpu != c.cpu || rss != c.rss || comm != c.comm {
			t.Errorf("parsePSLine(%q) = (%d,%.1f,%.0f,%q), want (%d,%.1f,%.0f,%q)",
				c.line, pid, cpu, rss, comm, c.pid, c.cpu, c.rss, c.comm)
		}
	}
}

func TestShortNameKeepsSpacedAppNames(t *testing.T) {
	if got := shortName("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"); got != "Google Chrome" {
		t.Errorf("shortName = %q, want %q", got, "Google Chrome")
	}
	if got := shortName("/x/cargo-targets/hearthsim/release/cfr-train-neural"); got != "cfr-train-neural" {
		t.Errorf("shortName = %q, want %q", got, "cfr-train-neural")
	}
}

// Attribution is a path-segment match, not a bare substring: "hearthsim" tags a
// binary under …/hearthsim/… but not an unrelated "hearthsimulator".
func TestContainsPathSegment(t *testing.T) {
	yes := "/Users/x/Library/Caches/cargo-targets/hearthsim/release/cfr-train-neural"
	if !containsPathSegment(yes, "hearthsim") {
		t.Error("should attribute a binary under …/hearthsim/…")
	}
	no := "/Users/x/code/hearthsimulator/main"
	if containsPathSegment(no, "hearthsim") {
		t.Error("must NOT attribute hearthsimulator to hearthsim (substring, not segment)")
	}
	if containsPathSegment("/Users/x/HEARTHSIM/bin", "hearthsim") != true {
		t.Error("segment match should be case-insensitive")
	}
}
