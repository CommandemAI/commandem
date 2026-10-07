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

func TestNames(t *testing.T) {
	ax := AXClients{Granted: []AXClient{
		{ID: "com.a.A", Name: "A", Running: true},
		{ID: "com.b.B", Name: "B", Running: false},
		{ID: "com.c.C", Name: "C", Running: true},
	}}
	got := ax.Names()
	want := []string{"A", "C"}
	if len(got) != len(want) {
		t.Fatalf("Names() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Names()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestNamesEmptyWhenNoneRunning(t *testing.T) {
	ax := AXClients{Granted: []AXClient{{ID: "com.a.A", Name: "A", Running: false}}}
	if got := ax.Names(); len(got) != 0 {
		t.Errorf("Names() = %v, want empty", got)
	}
}

// axShortName's fallback branches: a trailing '.' or '/' (where the
// "component after the separator" would be empty) and a bare id with
// neither separator must all fall through to returning the id verbatim.
func TestAxShortNameFallbackPaths(t *testing.T) {
	cases := map[string]string{
		"/":          "/",
		"trailing.":  "trailing.",
		"":           "",
		"nouns.verb": "verb",
	}
	for in, want := range cases {
		if got := axShortName(in); got != want {
			t.Errorf("axShortName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRunningCommandIndexFailureReturnsEmpty(t *testing.T) {
	bin := writeFakeBin(t, "ps", "exit 3")
	t.Setenv("PATH", bin+":/bin")

	idx := runningCommandIndex(context.Background())
	if len(idx) != 0 {
		t.Errorf("runningCommandIndex() = %v, want empty on ps failure", idx)
	}
}

func TestRunningCommandIndexSkipsMalformedLines(t *testing.T) {
	bin := writeFakeBin(t, "ps", `cat <<'EOF'

notapid /Applications/Weird.app/Contents/MacOS/Weird
123 /Applications/Discord.app/Contents/MacOS/Discord
nospacehere
EOF
`)
	t.Setenv("PATH", bin+":/bin")

	idx := runningCommandIndex(context.Background())
	if len(idx) != 1 {
		t.Fatalf("runningCommandIndex() = %v, want exactly 1 well-formed entry", idx)
	}
	if idx[123] != "/Applications/Discord.app/Contents/MacOS/Discord" {
		t.Errorf("runningCommandIndex()[123] = %q, want the Discord path", idx[123])
	}
}

func TestScanAXClientsSqlite3Missing(t *testing.T) {
	t.Setenv("PATH", t.TempDir()+":/bin") // no sqlite3 anywhere on PATH

	res := ScanAXClients(context.Background())
	if runtime.GOOS != "darwin" {
		t.Skip("macOS-only path")
	}
	if res.SkipReason == "" {
		t.Fatal("missing sqlite3 must produce a disclosed skip reason")
	}
	if len(res.Granted) != 0 {
		t.Errorf("Granted = %+v, want empty", res.Granted)
	}
}

func TestScanAXClientsSqlite3CommandFails(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS-only path")
	}
	bin := writeFakeBin(t, "sqlite3", "exit 1")
	t.Setenv("PATH", bin+":/bin")

	res := ScanAXClients(context.Background())
	if res.SkipReason == "" {
		t.Fatal("a failing sqlite3 invocation must produce a disclosed skip reason")
	}
	if len(res.Granted) != 0 {
		t.Errorf("Granted = %+v, want empty", res.Granted)
	}
}

func TestScanAXClientsNoGrants(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS-only path")
	}
	dir := t.TempDir()
	writeFakeBinIn(t, dir, "sqlite3", "exit 0")
	writeFakeBinIn(t, dir, "ps", "exit 0")
	t.Setenv("PATH", dir+":/bin")

	res := ScanAXClients(context.Background())
	if res.SkipReason == "" {
		t.Fatal("an empty grant list must still carry a disclosed skip reason")
	}
	if len(res.Granted) != 0 {
		t.Errorf("Granted = %+v, want empty", res.Granted)
	}
}

// The full happy path: sqlite3 reports two allowed grants, ps reports one of
// them running -- ScanAXClients must cross-reference and sort running-first.
func TestScanAXClientsFullHappyPath(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS-only path")
	}
	dir := t.TempDir()
	writeFakeBinIn(t, dir, "sqlite3", `cat <<'EOF'
com.zzz.Zebra|2
com.hnc.Discord|2
EOF
`)
	writeFakeBinIn(t, dir, "ps", `cat <<'EOF'
  11 /Applications/Discord.app/Contents/MacOS/Discord
EOF
`)
	t.Setenv("PATH", dir+":/bin")

	res := ScanAXClients(context.Background())
	if !res.Supported {
		t.Fatal("Supported = false, want true on darwin")
	}
	if res.Note == "" {
		t.Error("a populated result must carry the honesty note")
	}
	if len(res.Granted) != 2 {
		t.Fatalf("Granted = %+v, want 2 entries", res.Granted)
	}
	// Running-first: Discord (running) must sort ahead of Zebra (not running)
	// even though "Zebra" < "Discord" is false alphabetically anyway -- the
	// real discriminator here is the Running flag, not the name.
	if res.Granted[0].Name != "Discord" || !res.Granted[0].Running {
		t.Errorf("Granted[0] = %+v, want running Discord first", res.Granted[0])
	}
	if res.Granted[0].PIDs == nil || res.Granted[0].PIDs[0] != 11 {
		t.Errorf("Discord.PIDs = %v, want [11]", res.Granted[0].PIDs)
	}
	if res.Granted[1].Name != "Zebra" || res.Granted[1].Running {
		t.Errorf("Granted[1] = %+v, want non-running Zebra second", res.Granted[1])
	}
	if names := res.Names(); len(names) != 1 || names[0] != "Discord" {
		t.Errorf("Names() = %v, want [Discord]", names)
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
