package main

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
)

// A pipeline inside `slot run -- sh -c "... | tail"` reports the exit status of
// its LAST stage, so a failing build reads as success (Mission m-e0a9666c).
// Trigger: 86 of 89 `slot run -- sh -c "... 2>&1 | tail"` runs since 2026-12-02
// recorded exit 0 in slots/runs.jsonl. Mechanism: without pipefail the shell
// returns tail's status. Change: slot run refuses such a script and offers
// `--tail N`, which trims the output itself and keeps the child's exit code.

var slotShells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true}

// slotUnguardedPipe returns true when argv is `<shell> -c <script>` and the
// script has a pipe outside quotes and never mentions pipefail.
func slotUnguardedPipe(argv []string) bool {
	if len(argv) < 3 || !slotShells[filepath.Base(argv[0])] {
		return false
	}
	flag := argv[1]
	if !strings.HasPrefix(flag, "-") || strings.HasPrefix(flag, "--") || !strings.Contains(flag, "c") {
		return false
	}
	script := argv[2]
	if strings.Contains(script, "pipefail") {
		return false
	}
	return scriptHasPipe(script)
}

// scriptHasPipe finds `|` or `|&` outside single quotes, double quotes and
// backslash escapes; `||` is a list operator, not a pipe.
func scriptHasPipe(s string) bool {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case quote == '"':
			if c == '\\' {
				i++
			} else if c == '"' {
				quote = 0
			}
		case c == '\\':
			i++
		case c == '\'' || c == '"':
			quote = c
		case c == '|':
			if i+1 < len(s) && s[i+1] == '|' {
				i++
				continue
			}
			return true
		}
	}
	return false
}

func slotPipeRefusal() string {
	return "commandem: slot run: this shell script pipes a command (`... | tail`), and a pipe reports only its last stage's exit status, so a failing build would read as success.\n" +
		"commandem: slot run: use `slot run --tail N -- <command>` (trims the output itself and keeps the command's exit code), or put `set -o pipefail;` at the start of the script."
}

// tailWriter keeps the last n lines of everything written to it.
type tailWriter struct {
	mu    sync.Mutex
	n     int
	lines [][]byte
	part  []byte
	total int
}

func newTailWriter(n int) *tailWriter { return &tailWriter{n: n} }

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.part = append(t.part, p...)
	for {
		i := bytes.IndexByte(t.part, '\n')
		if i < 0 {
			break
		}
		t.lines = append(t.lines, append([]byte(nil), t.part[:i]...))
		t.total++
		t.part = t.part[i+1:]
		if len(t.lines) > t.n {
			t.lines = t.lines[len(t.lines)-t.n:]
		}
	}
	if len(t.part) > 1<<16 { // a runaway line without a newline
		t.part = t.part[len(t.part)-(1<<16):]
	}
	return len(p), nil
}

// flush writes the kept lines (and a trailing partial line) to w.
func (t *tailWriter) flush(w io.Writer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.part) > 0 {
		t.lines = append(t.lines, t.part)
		t.total++
		t.part = nil
		if len(t.lines) > t.n {
			t.lines = t.lines[len(t.lines)-t.n:]
		}
	}
	if t.total > len(t.lines) {
		fmt.Fprintf(w, "commandem: slot: --tail %d: %d earlier lines trimmed.\n", t.n, t.total-len(t.lines))
	}
	for _, l := range t.lines {
		_, _ = w.Write(append(l, '\n'))
	}
}
