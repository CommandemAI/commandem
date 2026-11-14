package runcapture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func captureSystemAttributesRefusal(reason string) error {
	return fmt.Errorf("%w: system-wide Git attributes %s; scoped capture cannot safely omit that attribute frame. Capture refused and worktree kept. Inspect or commit the worktree changes with your own Git, or bring reviewed changes in by hand", ErrInvalidCapture, reason)
}

// The selected trusted Git is queried under its minimal environment, before
// any confined attribute suppression. Raw, bounded output avoids TrimSpace
// turning malformed query bytes into a different apparently absent path.
type captureSystemAttributesOutput struct {
	data     []byte
	overflow bool
}

func (b *captureSystemAttributesOutput) Write(p []byte) (int, error) {
	const limit = 16 << 10
	n := len(p)
	if available := limit - len(b.data); len(p) > available {
		p = p[:available]
		b.overflow = true
	}
	b.data = append(b.data, p...)
	return n, nil
}

func captureCheckSystemAttributes(ctx context.Context, tg *trusted) error {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(queryCtx, tg.bin, "var", "GIT_ATTR_SYSTEM")
	cmd.Dir, cmd.Env = tg.common, tg.env()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var out, diagnostic captureSystemAttributesOutput
	cmd.Stdout, cmd.Stderr = &out, &diagnostic
	err := cmd.Run()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if err != nil || queryCtx.Err() != nil || out.overflow || diagnostic.overflow || len(diagnostic.data) != 0 {
		return captureSystemAttributesRefusal("could not be identified by a successful bounded query to the selected trusted Git")
	}
	raw := string(out.data)
	if !strings.HasSuffix(raw, "\n") {
		return captureSystemAttributesRefusal("returned an unsupported selected resource path")
	}
	return captureAdmitSystemAttributes(strings.TrimSuffix(raw, "\n"))
}

// Detect observed identity/size/mode/mtime drift around the empty-file read.
// This is an owner-input snapshot check, not exclusion of a concurrent
// independently authorized owner writer after the check returns.
func captureSystemAttributesSame(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Mode() == b.Mode() &&
		a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func captureAdmitSystemAttributes(path string) error {
	refuse := func(reason string) error { return captureSystemAttributesRefusal(reason) }
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return refuse("returned an unsupported selected resource path")
	}
	for _, char := range path {
		if char < 0x20 || char == 0x7f {
			return refuse("returned an unsupported control-byte or multiline resource path")
		}
	}
	// This is the selected trusted Git's fixed owner-input path, never a run
	// pointer/config/env grant. Normal package-parent aliases remain supported;
	// O_NOFOLLOW protects the final resource, not every ancestor.
	before, err := os.Lstat(path)
	if errors.Is(err, syscall.ENOENT) {
		if _, again := os.Lstat(path); !errors.Is(again, syscall.ENOENT) {
			return refuse("changed while checking the absent resource")
		}
		return nil // observed absence, not a lifetime absence claim
	}
	if err != nil || !before.Mode().IsRegular() || before.Size() < 0 || before.Size() > maxOwnerFile {
		return refuse("cannot be read as a bounded regular owner input")
	}
	if before.Size() != 0 {
		return refuse("are configured but their immutable scoped input is not implemented")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return refuse("cannot be opened as a non-symlink regular owner input")
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !captureSystemAttributesSame(before, opened) {
		return refuse("changed while opening the empty resource")
	}
	// Only empty files are supported. A one-byte read is a bounded EOF proof;
	// observed growth, replacement, read failure or metadata drift refuses.
	var probe [1]byte
	n, readErr := f.Read(probe[:])
	after, statErr := f.Stat()
	final, pathErr := os.Lstat(path)
	if n != 0 || readErr != io.EOF || statErr != nil || pathErr != nil ||
		!captureSystemAttributesSame(opened, after) || !captureSystemAttributesSame(after, final) {
		return refuse("changed or could not be proven empty during the bounded read")
	}
	if err := f.Close(); err != nil {
		return refuse("could not finish reading the empty resource")
	}
	return nil
}
