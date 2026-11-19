package sysmon

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// writeFakeBinIn drops an executable shell script named `name` into an
// existing dir, for tests that need several fakes (e.g. ps + vm_stat) on
// the same PATH entry.
func writeFakeBinIn(t *testing.T, dir, name, script string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
}

// writeFakeBin drops an executable shell script named `name` into a fresh
// temp dir and returns that dir, for prepending onto PATH so sysmon's
// exec.Command calls find our fake instead of the real system binary.
// Mirrors internal/snapshot's writeFakeBin helper.
func writeFakeBin(t *testing.T, name, script string) string {
	t.Helper()
	dir := t.TempDir()
	writeFakeBinIn(t, dir, name, script)
	return dir
}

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

func TestSafeDiv(t *testing.T) {
	if got := safeDiv(10, 2); got != 5 {
		t.Errorf("safeDiv(10, 2) = %v, want 5", got)
	}
	if got := safeDiv(10, 0); got != 0 {
		t.Errorf("safeDiv(10, 0) = %v, want 0 (divide-by-zero guard)", got)
	}
	if got := safeDiv(10, -1); got != 0 {
		t.Errorf("safeDiv(10, -1) = %v, want 0 (negative core count guard)", got)
	}
}

func TestNextFieldEdgeCases(t *testing.T) {
	if field, rest, ok := nextField(""); ok || field != "" || rest != "" {
		t.Errorf("nextField(\"\") = (%q,%q,%v), want (\"\",\"\",false)", field, rest, ok)
	}
	if field, rest, ok := nextField("   "); ok || field != "" || rest != "" {
		t.Errorf("nextField(all-whitespace) = (%q,%q,%v), want (\"\",\"\",false)", field, rest, ok)
	}
	if field, rest, ok := nextField("solo"); !ok || field != "solo" || rest != "" {
		t.Errorf("nextField(\"solo\") = (%q,%q,%v), want (\"solo\",\"\",true)", field, rest, ok)
	}
	if field, rest, ok := nextField("  lead\ttab rest"); !ok || field != "lead" || rest != "tab rest" {
		t.Errorf("nextField with leading whitespace/tab = (%q,%q,%v), want (\"lead\",\"tab rest\",true)", field, rest, ok)
	}
}

// parsePSLine's negative paths: too few fields, non-numeric fields, and an
// empty trailing command must all report ok=false rather than a garbage
// partial parse.
func TestParsePSLineRejectsMalformedInput(t *testing.T) {
	cases := []string{
		"",                  // nothing at all
		"123",               // pid only
		"123 45.6",          // pid + cpu, no rss/command
		"123 45.6 1000",     // three numeric fields, no command text
		"abc 45.6 1000 cmd", // non-numeric pid
		"123 abc 1000 cmd",  // non-numeric cpu
		"123 45.6 abc cmd",  // non-numeric rss
	}
	for _, c := range cases {
		if _, _, _, _, ok := parsePSLine(c); ok {
			t.Errorf("parsePSLine(%q) ok = true, want false", c)
		}
	}
}

func TestTopProcessesSortsFiltersAndTruncates(t *testing.T) {
	bin := writeFakeBin(t, "ps", `cat <<'EOF'
  111  90.5  102400 /tmp/attrtest-worker
  222   0.0   51200 /usr/bin/idle
  333  10.0       0 /usr/bin/zero-rss
    0  50.0   10240 /usr/bin/pid-zero
  444 bad.cpu  10240 /usr/bin/bad-cpu-field
  555  20.0  409600 /usr/bin/second
  666  80.0  204800 /usr/bin/top-one
EOF
`)
	t.Setenv("PATH", bin+":/bin")

	got := topProcesses(3)
	if len(got) != 3 {
		t.Fatalf("topProcesses(3) returned %d processes, want 3: %+v", len(got), got)
	}
	wantPIDs := []int{111, 666, 555}
	for i, p := range got {
		if p.PID != wantPIDs[i] {
			t.Errorf("topProcesses()[%d].PID = %d, want %d (descending CPU order)", i, p.PID, wantPIDs[i])
		}
	}
	if got[0].Command != "attrtest-worker" {
		t.Errorf("Command = %q, want the short (base) name", got[0].Command)
	}
	if got[0].RSSMB != 102400.0/1024 {
		t.Errorf("RSSMB = %v, want %v", got[0].RSSMB, 102400.0/1024)
	}
}

func TestTopProcessesPSFailureReturnsNil(t *testing.T) {
	bin := writeFakeBin(t, "ps", "exit 7")
	t.Setenv("PATH", bin+":/bin")

	if got := topProcesses(5); got != nil {
		t.Errorf("topProcesses() = %+v, want nil when ps fails", got)
	}
}

// attribute never shells out itself (it only reads the registry), so no
// PATH faking is needed here -- just an isolated registry.
func TestAttributeTagsOursAndProjects(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	if _, err := registry.Register(registry.ProjectConfig{Name: "Parent", WorkingDir: "/tmp/attrtest-parent"}); err != nil {
		t.Fatalf("Register(Parent): %v", err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Child", WorkingDir: "/tmp/attrtest-parent/child"}); err != nil {
		t.Fatalf("Register(Child): %v", err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "hearthsim", WorkingDir: "/tmp/attrtest-hearth"}); err != nil {
		t.Fatalf("Register(hearthsim): %v", err)
	}

	procs := []Process{
		{Command: "worker", Full: "/tmp/attrtest-parent/child/bin/worker"},
		{Command: "worker", Full: "/tmp/attrtest-parent/bin/worker"},
		{Command: "cfr-train-neural", Full: "/Users/x/cargo-targets/hearthsim/release/cfr-train-neural"},
		{Command: "commandem", Full: "/Users/x/go/bin/commandem chat SomeProj"},
		{Command: "true", Full: "/usr/bin/true"},
	}

	got := attribute(procs)

	if got[0].Project != "Child" {
		t.Errorf("a nested working_dir must win over its parent: got %+v", got[0])
	}
	if got[1].Project != "Parent" {
		t.Errorf("a process under the parent (not the child) dir must attribute to Parent: got %+v", got[1])
	}
	if got[2].Project != "hearthsim" {
		t.Errorf("a build-cache path segment must attribute by project name: got %+v", got[2])
	}
	if !got[3].Ours {
		t.Errorf("a go/bin/commandem process must be flagged Ours: got %+v", got[3])
	}
	if got[4].Ours || got[4].Project != "" {
		t.Errorf("an unrelated process must not be attributed: got %+v", got[4])
	}
}
