package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// guideCommands returns the `commandem ...` lines from the guide's fenced bash
// blocks, with backslash continuations joined and trailing comments removed.
func guideCommands(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "first-run-guide.md"))
	if err != nil {
		t.Fatal(err)
	}
	var cmds []string
	in := false
	cur := ""
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case strings.HasPrefix(line, "```bash"):
			in = true
		case strings.HasPrefix(line, "```"):
			in = false
		case in:
			trimmed := strings.TrimSpace(line)
			if cur == "" && !strings.HasPrefix(trimmed, "commandem ") {
				continue
			}
			if i := strings.Index(trimmed, "   #"); i >= 0 {
				trimmed = strings.TrimSpace(trimmed[:i])
			}
			if strings.HasSuffix(trimmed, "\\") {
				cur += strings.TrimSuffix(trimmed, "\\") + " "
				continue
			}
			cmds = append(cmds, strings.TrimSpace(cur+trimmed))
			cur = ""
		}
	}
	return cmds
}

// TestFirstRunGuideNonProviderSteps replays the guide's commands that need no
// agent or paid provider, in the guide's order, in a private home with a sample
// repo. It reads the commands FROM the guide, so a step that is edited into
// something that no longer works fails here.
func TestFirstRunGuideNonProviderSteps(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	// Fixtures: a repo under ~/Code for `scan`, and one elsewhere for init+add.
	scanned := filepath.Join(c.home, "Code", "my-project")
	other := filepath.Join(c.home, "elsewhere", "second")
	for _, dir := range []string{scanned, other} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeF(t, filepath.Join(dir, "main.go"), "package main\n")
		for _, a := range [][]string{
			{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
			{"add", "-A"}, {"commit", "-q", "-m", "init"},
		} {
			releaseGit(t, dir, a...)
		}
	}

	// Verbs that need a signed-in agent, the app, or a long-lived process.
	skip := regexp.MustCompile(`^commandem (runner|approve|autopilot|chat|account)\b|--help`)
	// The guide's placeholders map to the fixtures above.
	replace := strings.NewReplacer("<path>", other, "my-project", "my-project")

	ran := map[string]bool{}
	runID := ""
	for _, line := range guideCommands(t) {
		if skip.MatchString(line) {
			continue
		}
		line = replace.Replace(line)
		if strings.Contains(line, "<run-id>") {
			if runID == "" {
				t.Fatalf("guide uses <run-id> before any enqueue produced one: %s", line)
			}
			line = strings.ReplaceAll(line, "<run-id>", runID)
		}
		args := strings.Fields(strings.ReplaceAll(line, `"`, ""))[1:]
		// Quoted task text is one argument; rebuild it.
		if args[0] == "enqueue" {
			args = enqueueArgs(line)
		}
		stdout, stderr, code := c.run(args...)
		if code != 0 {
			t.Errorf("guide step %q exited %d\nstdout: %s\nstderr: %s", line, code, stdout, stderr)
			continue
		}
		ran[args[0]] = true
		if args[0] == "queue" && len(args) == 1 {
			m := regexp.MustCompile(`(?m)^\s+(\d+-[0-9a-f]+)\s`).FindStringSubmatch(stdout)
			if m == nil {
				t.Errorf("queue did not list the enqueued run:\n%s", stdout)
			} else {
				runID = m[1]
			}
		}
	}
	for _, verb := range []string{"scan", "init", "add", "status", "roadmap", "enqueue", "queue", "debrief", "evidence"} {
		if !ran[verb] {
			t.Errorf("the guide no longer exercises `commandem %s` (or it was skipped)", verb)
		}
	}
	if out, _, _ := c.run("debrief", runID); !strings.Contains(out, "Unverified") {
		t.Errorf("a queued run with no check result must read unverified:\n%s", out)
	}
}

// enqueueArgs splits an enqueue line, keeping the quoted task as one argument.
func enqueueArgs(line string) []string {
	re := regexp.MustCompile(`"([^"]*)"|(\S+)`)
	var args []string
	for _, m := range re.FindAllStringSubmatch(line, -1) {
		if m[1] != "" || strings.HasPrefix(m[0], `"`) {
			args = append(args, m[1])
		} else {
			args = append(args, m[2])
		}
	}
	return args[1:]
}
