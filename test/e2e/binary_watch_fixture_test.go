package e2e

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// copyExecutable copies the already-built e2e test binary (binPath) to dst
// and makes it executable. A fresh, dedicated copy per test means swapping
// it (simulating an install) can never disturb binPath itself, which every
// OTHER parallel e2e test launches from.
func copyExecutable(t *testing.T, dst string) {
	t.Helper()
	src, err := os.Open(binPath)
	if err != nil {
		t.Fatalf("open binPath: %v", err)
	}
	defer src.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatalf("create %s: %v", dst, err)
	}
	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		t.Fatalf("copy to %s: %v", dst, err)
	}
	if err := out.Close(); err != nil {
		t.Fatalf("close %s: %v", dst, err)
	}
	waitExecutable(t, dst)
}

// waitExecutable blocks until dst can be exec'd. On Linux, exec of a freshly
// written file fails with ETXTBSY while a PARALLEL test's fork still holds an
// inherited copy of the (now closed) write fd; that copy is dropped at the
// child's own exec (golang/go#22315). No new copy can appear after close, so
// once one probe exec gets past ETXTBSY every later Start is safe. macOS never
// reports ETXTBSY, so there the first probe already succeeds.
func waitExecutable(t *testing.T, dst string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		probe := exec.Command(dst, "--version")
		probe.Env = []string{"HOME=" + t.TempDir(), "PATH=/usr/bin:/bin"}
		err := probe.Run()
		if !errors.Is(err, syscall.ETXTBSY) {
			return // started (any exit status is fine; only exec-ability matters)
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s still ETXTBSY after 10s", dst)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// atomicReplaceExecutable simulates the install shape the binary-swap
// watchdog exists to detect (`make install-native` / `go build -o`): write
// a sibling temp file, then rename it over the live path. That unlinks the
// OLD inode and puts a NEW one at the same path while a process started
// from it keeps running -- the real-world trigger for roadmap Mission
// m-95821360 (see CLAUDE.md's "How commandem status works" and
// internal/binwatch's package doc).
func atomicReplaceExecutable(t *testing.T, path string) {
	t.Helper()
	tmp := path + ".new"
	copyExecutable(t, tmp)
	if err := os.Rename(tmp, path); err != nil {
		t.Fatalf("rename %s -> %s: %v", tmp, path, err)
	}
}

// waitForLine blocks until r produces a line containing want, or the
// deadline elapses (in which case ok is false). Safe to call from the main
// test goroutine; the scanner owns its own read loop.
func waitForLine(r *bufio.Scanner, want string, deadline time.Duration) (string, bool) {
	done := make(chan string, 1)
	go func() {
		for r.Scan() {
			line := r.Text()
			if strings.Contains(line, want) {
				done <- line
				return
			}
		}
		close(done)
	}()
	select {
	case line, ok := <-done:
		return line, ok
	case <-time.After(deadline):
		return "", false
	}
}

// removeHomeNamingLeftovers removes the test HOME once, before TempDir's own
// cleanup. If it cannot, the failure names what is still in it so the writer
// is convicted from the failure itself. It never retries.
func removeHomeNamingLeftovers(t *testing.T, home string) {
	t.Helper()
	t.Cleanup(func() {
		if err := os.RemoveAll(home); err != nil {
			var left []string
			_ = filepath.WalkDir(home, func(p string, d os.DirEntry, werr error) error {
				if werr == nil && p != home && len(left) < 40 {
					left = append(left, p)
				}
				return nil
			})
			t.Errorf("remove test HOME %s: %v; remaining entries: %v", home, err, left)
		}
	})
}
