package main

import (
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// Release gate H3: a manifest's command fields are SCHEDULED HOST EXECUTION.
// Checks run on the daemon's schedule, links under launchd, run/deploy on
// dispatch -- all through `sh -c`, none of them policy-consulting. So
// registering a repo grants recurring execution of whatever that repo's
// manifest says, and the disclosure has to come BEFORE the grant, where
// declining still means something.

func TestManifestCommandSummaryNamesEveryExecutableField(t *testing.T) {
	cfg := registry.ProjectConfig{
		Name:         "p",
		CheckCommand: "make check",
		RunCommand:   "make run",
	}
	got := manifestCommandSummary(cfg)
	if len(got) == 0 {
		t.Fatal("a manifest declaring commands must summarize them -- the confirmation " +
			"is built on this, so an empty summary silently skips the gate")
	}
	joined := ""
	for _, g := range got {
		joined += g + "\n"
	}
	for _, want := range []string{"make check", "make run"} {
		if !strings.Contains(joined, want) {
			t.Errorf("summary %q omits %q", joined, want)
		}
	}
}

// A manifest with no commands must NOT prompt: a gate that fires on every
// project teaches people to hit y without reading, which costs more than it
// protects.
func TestManifestWithNoCommandsProducesNoSummary(t *testing.T) {
	if got := manifestCommandSummary(registry.ProjectConfig{Name: "p"}); len(got) != 0 {
		t.Errorf("observe-only manifest produced %v; nothing should be confirmed", got)
	}
}

// stdinIsInteractive decides whether the gate can be answered at all, and it
// got this wrong on the first attempt in a way worth pinning: the pre-existing
// isTerminal() stats for a character device, and /dev/null IS one. exec.Cmd
// gives a child with no Stdin exactly that, so the prompt fired in the e2e
// harness, the read hit EOF, and the answer counted as "no" -- automation
// broken, nobody protected. A false positive was harmless for its original
// caller (colour), which is why it went unnoticed there.
func TestStdinIsNotInteractiveWhenItIsDevNull(t *testing.T) {
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Skip("no /dev/null")
	}
	defer devNull.Close()

	old := os.Stdin
	os.Stdin = devNull
	defer func() { os.Stdin = old }()

	if stdinIsInteractive() {
		t.Error("/dev/null reported as interactive -- the confirmation would prompt " +
			"a caller that cannot answer, and the EOF would read as a refusal")
	}
}

func TestStdinIsNotInteractiveWhenItIsAFile(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	old := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = old }()

	if stdinIsInteractive() {
		t.Error("a redirected file reported as interactive")
	}
}
