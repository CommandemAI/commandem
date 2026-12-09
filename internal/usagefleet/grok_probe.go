package usagefleet

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/grokbin"
)

// probeGrokPanel drives `grok --no-alt-screen` in a pty: wait for the prompt,
// type /usage, wait for the Weekly limit section to settle, parse, then close
// the panel and exit. No prompt is ever sent, so no model call is made. The
// session the CLI creates is a fresh id this function chose, and it removes
// that one session directory when it is done.
func probeGrokPanel(ctx context.Context, home string) (GrokPanelReading, error) {
	bin := grokbin.Path()
	if bin == "" {
		return GrokPanelReading{}, errors.New("the grok CLI was not found")
	}
	env, err := grokbin.EnvAt(bin, home)
	if err != nil {
		return GrokPanelReading{}, err
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return GrokPanelReading{}, err
	}
	raw[6], raw[8] = raw[6]&0x0f|0x40, raw[8]&0x3f|0x80
	id := fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:])

	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	cmd := exec.Command(bin, "--no-alt-screen", "-s", id)
	cmd.Dir = filepath.Join(home, "commandem", "tmp")
	cmd.Env = append(env, "TERM=xterm-256color", "COLORTERM=")
	master, err := startGrokPty(cmd, 40, 120)
	if err != nil {
		return GrokPanelReading{}, err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	defer func() {
		select {
		case <-exited:
		default:
			_ = cmd.Process.Kill()
			<-exited
		}
		master.Close()
		removeGrokProbeSession(home, id)
	}()

	var mu sync.Mutex
	screen := newGrokScreen(40, 120)
	go func() {
		buf := make([]byte, 32768)
		for {
			n, err := master.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				mu.Lock()
				screen.Feed(chunk)
				mu.Unlock()
				// Answer the terminal queries the TUI waits on at start-up.
				if bytes.Contains(chunk, []byte("\x1b[>0q")) {
					_, _ = master.WriteString("\x1bP>|xterm(388)\x1b\\")
				}
				if bytes.Contains(chunk, []byte("\x1b[c")) {
					_, _ = master.WriteString("\x1b[?62;c")
				}
				if bytes.Contains(chunk, []byte("\x1b[6n")) {
					_, _ = master.WriteString("\x1b[1;1R")
				}
			}
			if err != nil {
				return
			}
		}
	}()
	snapshot := func() string { mu.Lock(); defer mu.Unlock(); return screen.Text() }
	waitFor := func(d time.Duration, ok func(string) bool) bool {
		end := time.Now().Add(d)
		for time.Now().Before(end) && ctx.Err() == nil {
			select {
			case <-exited:
				return ok(snapshot())
			case <-time.After(100 * time.Millisecond):
			}
			if ok(snapshot()) {
				return true
			}
		}
		return false
	}
	has := func(parts ...string) func(string) bool {
		return func(s string) bool {
			for _, p := range parts {
				if !strings.Contains(s, p) {
					return false
				}
			}
			return true
		}
	}
	if !waitFor(20*time.Second, has("❯")) {
		return GrokPanelReading{}, errors.New("the grok prompt did not appear")
	}
	_, _ = master.WriteString("/usage")
	if !waitFor(5*time.Second, has("View usage")) {
		return GrokPanelReading{}, errors.New("the /usage command was not offered")
	}
	_, _ = master.WriteString("\r")
	if !waitFor(8*time.Second, has("Context usage", "Session info")) {
		return GrokPanelReading{}, errors.New("the usage panel did not open")
	}
	var last error
	var reading GrokPanelReading
	for attempt := 0; attempt < 3; attempt++ {
		// The section paints before its session line finishes loading; wait for
		// the reset line, then parse the settled frame.
		if waitFor(5*time.Second, has("Weekly limit", "Resets:")) {
			time.Sleep(300 * time.Millisecond)
			if reading, last = parseGrokPanel(snapshot(), time.Now()); last == nil {
				break
			}
			break // the section is there but unreadable: a Tab will not fix it
		}
		last = errors.New("the Usage limit tab showed no Weekly limit")
		_, _ = master.WriteString("\t") // the panel may open on another tab
	}
	_, _ = master.WriteString("\x1b")
	time.Sleep(300 * time.Millisecond)
	_, _ = master.WriteString("/exit\r")
	select {
	case <-exited:
	case <-time.After(3 * time.Second):
	}
	if last != nil {
		return GrokPanelReading{}, last
	}
	return reading, nil
}

// removeGrokProbeSession deletes the one session directory the probe's own id
// names, below <home>/sessions/<encoded cwd>/<id>. The id is validated, so no
// other session can match.
func removeGrokProbeSession(home, id string) {
	if len(id) != 36 || strings.Trim(id, "0123456789abcdef-") != "" {
		return
	}
	matches, _ := filepath.Glob(filepath.Join(home, "sessions", "*", id))
	for _, m := range matches {
		_ = os.RemoveAll(m)
	}
}
