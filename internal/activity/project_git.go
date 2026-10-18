package activity

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/ghurl"
	"github.com/CommandemAI/commandem/internal/registry"
)

type projectGit struct {
	binary                 string
	stdout, stderr, shared int
	timeout, waitDelay     time.Duration
}

func newProjectGit() *projectGit {
	binary, _ := exec.LookPath("git")
	return &projectGit{binary: binary, stdout: 64 << 10, stderr: 8 << 10,
		shared: 128 << 10, timeout: 2 * time.Second, waitDelay: time.Second}
}

type projectCapture struct {
	mu       sync.Mutex
	data     []byte
	ceiling  int
	shared   *int
	overflow bool
}

func (w *projectCapture) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := min(len(p), w.ceiling-len(w.data))
	if w.shared != nil {
		n = min(n, *w.shared)
	}
	w.data = append(w.data, p[:n]...)
	if w.shared != nil {
		*w.shared -= n
	}
	if n != len(p) {
		w.overflow = true
		return n, projectFailure("git", "capture_limit")
	}
	return n, nil
}

func (g *projectGit) capture(ctx context.Context, dir string, arguments ...string) (string, string, error) {
	if ctx == nil || ctx.Err() != nil || g.binary == "" || g.timeout <= 0 || g.stdout < 0 || g.stderr < 0 || g.shared < 0 {
		return "", "", projectFailure("git", "unavailable")
	}
	call, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	args := []string{"--no-pager", "--no-optional-locks", "-c", "color.ui=false",
		"-c", "log.showSignature=false", "-c", "core.fsmonitor=false", "-C", dir}
	args = append(args, arguments...)
	cmd := exec.CommandContext(call, g.binary, args...)
	cmd.WaitDelay = g.waitDelay
	// Locale fixes the narrow healthy refusal classifiers. Pager, signature,
	// notes and decoration output are disabled; these are two local read argv.
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		if !strings.HasPrefix(key, "GIT_") && key != "LC_ALL" && key != "LANG" && key != "PAGER" {
			cmd.Env = append(cmd.Env, value)
		}
	}
	cmd.Env = append(cmd.Env, "LC_ALL=C", "LANG=C", "GIT_PAGER=cat", "PAGER=cat", "GIT_OPTIONAL_LOCKS=0")
	out := &projectCapture{ceiling: g.stdout, shared: &g.shared}
	stderr := &projectCapture{ceiling: g.stderr}
	cmd.Stdout, cmd.Stderr = out, stderr
	err := cmd.Run()
	if out.overflow || stderr.overflow {
		return "", "", projectFailure("git", "capture_limit")
	}
	if call.Err() != nil {
		return "", "", projectFailure("git", "deadline")
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		return "", "", projectFailure("git", "stdio_wait_limit")
	}
	return string(out.data), string(stderr.data), err
}

func (g *projectGit) commits(ctx context.Context, config registry.ProjectConfig) ([]Event, error) {
	remote, diagnostic, err := g.capture(ctx, config.WorkingDir, "remote", "get-url", "origin")
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return nil, projectFailure("git", "read_refused")
		}
		note := strings.TrimSpace(diagnostic)
		if exit.ExitCode() == 128 && strings.HasPrefix(note, "fatal: not a git repository") {
			return nil, nil
		}
		if exit.ExitCode() != 2 || !strings.HasPrefix(note, "error: No such remote ") {
			return nil, projectFailure("git", "remote_read_failed")
		}
		remote = "" // A local repository does not require an origin remote.
	}
	raw, diagnostic, err := g.capture(ctx, config.WorkingDir, "log", "--max-count=10", "--no-merges",
		"--no-show-signature", "--no-notes", "--no-decorate", "--pretty=format:%H%x1f%cI%x1f%s")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 128 && strings.Contains(diagnostic, "does not have any commits yet") {
			return nil, nil
		}
		return nil, projectFailure("git", "log_read_refused")
	}
	events := []Event{}
	slug := ghurl.Slug(strings.TrimSpace(remote))
	for _, line := range strings.Split(strings.TrimRight(raw, "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 3)
		if len(parts) != 3 {
			return nil, projectFailure("git", "invalid_record")
		}
		ts, valid := parseTS(parts[1])
		if !valid {
			return nil, projectFailure("git", "invalid_timestamp")
		}
		full, short := parts[0], parts[0]
		if len(short) > 8 {
			short = short[:8]
		}
		url := ""
		if slug != "" {
			url = "https://github.com/" + slug + "/commit/" + full
		}
		events = append(events, Event{ID: "commit:" + config.Name + ":" + short,
			Kind: KindCommit, Project: config.Name, TS: ts, Title: parts[2], Detail: short, URL: url})
	}
	return events, nil
}
