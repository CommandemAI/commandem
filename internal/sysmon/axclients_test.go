package sysmon

import (
	"context"
	"runtime"
	"testing"
)

// The parse is the part worth pinning: it decides who gets NAMED to a user as
// possibly taxing their machine, so a wrong auth_value reading is an accusation
// against an innocent app.
func TestParseAXGrantsKeepsOnlyAllowed(t *testing.T) {
	raw := `com.hnc.Discord|2
com.microsoft.VSCode|0
com.logi.ghub|0
/Users/x/bin/axwalk|2
com.apple.Terminal|1
`
	got := parseAXGrants(raw)
	if len(got) != 2 {
		t.Fatalf("want 2 granted, got %d (%+v)", len(got), got)
	}
	if got[0].ID != "com.hnc.Discord" || got[0].Name != "Discord" {
		t.Errorf("bundle id short name wrong: %+v", got[0])
	}
	if got[1].ID != "/Users/x/bin/axwalk" || got[1].Name != "axwalk" {
		t.Errorf("path client short name wrong: %+v", got[1])
	}
}

// A client can appear MULTIPLE times with different auth values (VS Code has
// three rows on this machine: one allowed, two denied) -- separate TCC scopes /
// code requirements. Any allowed row means the grant exists, and it must be
// counted exactly once.
func TestParseAXGrantsHandlesDuplicateRows(t *testing.T) {
	raw := "com.microsoft.VSCode|0\ncom.microsoft.VSCode|2\ncom.microsoft.VSCode|0\n"
	got := parseAXGrants(raw)
	if len(got) != 1 {
		t.Fatalf("want exactly 1 entry for duplicate rows, got %d", len(got))
	}
	if got[0].ID != "com.microsoft.VSCode" {
		t.Errorf("unexpected entry %+v", got[0])
	}
}

func TestParseAXGrantsIgnoresJunk(t *testing.T) {
	for _, raw := range []string{"", "\n\n", "no-pipe-here", "trailing|", "x|notanumber"} {
		if got := parseAXGrants(raw); len(got) != 0 {
			t.Errorf("raw %q should parse to nothing, got %+v", raw, got)
		}
	}
}

func TestAXShortName(t *testing.T) {
	cases := map[string]string{
		"com.hnc.Discord":     "Discord",
		"com.example.pathem":  "pathem",
		"/usr/local/bin/tool": "tool",
		"bare":                "bare",
	}
	for in, want := range cases {
		if got := axShortName(in); got != want {
			t.Errorf("axShortName(%q) = %q, want %q", in, got, want)
		}
	}
}

// Matching must be CONSERVATIVE: this feature accuses nobody, so a false
// positive (naming a process that is not the grant holder) is worse than a miss.
func TestMatchRunningIsConservative(t *testing.T) {
	index := map[int]string{
		11: "/Applications/Discord.app/Contents/MacOS/Discord",
		12: "/Applications/Xcode.app/Contents/MacOS/Xcode",
		13: "/usr/local/bin/tool --serve",
	}
	if pids := matchRunning("com.hnc.Discord", index); len(pids) != 1 || pids[0] != 11 {
		t.Errorf("Discord should match its bundle path, got %v", pids)
	}
	if pids := matchRunning("/usr/local/bin/tool", index); len(pids) != 1 || pids[0] != 13 {
		t.Errorf("path client should prefix-match argv, got %v", pids)
	}
	if pids := matchRunning("com.example.zz", index); len(pids) != 0 {
		t.Errorf("a short/generic name must NOT match anything, got %v", pids)
	}
	if pids := matchRunning("com.nobody.Absent", index); len(pids) != 0 {
		t.Errorf("absent client should match nothing, got %v", pids)
	}
}

// A skip must always be DISCLOSED -- returning an empty list with no reason is
// the exact failure mode this diagnostic exists to correct.
func TestScanAlwaysExplainsItself(t *testing.T) {
	res := ScanAXClients(context.Background())
	if runtime.GOOS != "darwin" {
		if res.Supported {
			t.Fatal("must report unsupported off macOS")
		}
		if res.SkipReason == "" {
			t.Fatal("unsupported must still carry a reason")
		}
		return
	}
	if !res.Supported {
		t.Fatal("macOS must report supported")
	}
	if len(res.Granted) == 0 && res.SkipReason == "" {
		t.Fatal("an empty result MUST carry a skip reason (disclosed skip, never silent)")
	}
	if len(res.Granted) > 0 && res.Note == "" {
		t.Fatal("a populated result MUST carry the honesty note")
	}
	// RunningClients is a strict subset.
	for _, c := range res.RunningClients() {
		if !c.Running {
			t.Fatalf("RunningClients returned a non-running entry: %+v", c)
		}
	}
}
