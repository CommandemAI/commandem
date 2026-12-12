package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every documented command that files an owner step (--add-task with
// --task-state ask) must carry --task-note, or the owner-step guard refuses it.
// Docs must not call the note optional. Sources: the brief files, docs/, the
// handbook gallery and shell scripts.
func TestDocumentedOwnerStepExamplesPassGuard(t *testing.T) {
	var files []string
	for _, g := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md", "docs/*.md", "docs/*/*.md", "gallery/*.html", "scripts/*.sh"} {
		m, _ := filepath.Glob(filepath.Join("..", "..", g))
		files = append(files, m...)
	}
	optional := regexp.MustCompile(`(?i)optional\s+(<code>)?` + "`?" + `--task-note`)
	// Generated flag tables describe individual options, not runnable commands.
	flagRows := regexp.MustCompile("(?m)^\\| `--[a-z0-9-]+` \\| [^\\n]*$")
	checked := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if optional.MatchString(s) {
			t.Errorf("%s calls --task-note optional; the guard requires a note on an owner step", f)
		}
		if filepath.Base(f) == "cli-reference.md" {
			s = flagRows.ReplaceAllString(s, "")
		}
		for i := 0; ; {
			j := strings.Index(s[i:], "--task-state ask")
			if j < 0 {
				break
			}
			at := i + j
			i = at + len("--task-state ask")
			lo, hi := max(0, at-300), min(len(s), at+400)
			win := s[lo:hi]
			if !strings.Contains(win, "--add-task") {
				continue
			}
			checked++
			if !strings.Contains(win, "--task-note") {
				t.Errorf("%s: owner-step example near %q has no --task-note; the guard would refuse it", f, s[at:min(len(s), at+60)])
			}
		}
	}
	if _, err := os.Stat(filepath.Join("..", "..", ".commandem")); err != nil && checked < 4 {
		t.Skipf("only %d owner-step examples remain: the documents carrying the rest are withheld from the public export", checked)
	}
	if checked < 4 {
		t.Fatalf("scanned only %d examples; the scan is not finding them", checked)
	}
}
