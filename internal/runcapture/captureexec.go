package runcapture

import (
	"debug/macho"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/CommandemAI/commandem/internal/support"
)

// captureExecutable narrows gitbin.Path for this capture only: the profile's
// sole exec allowance must name the actual native executable, not a symlink or
// script wrapper. It does not expand global Git discovery or approve helpers.
func captureExecutable(candidate string, in Input) (string, error) {
	refuse := func(reason string) (string, error) {
		return "", fmt.Errorf("%w: selected Git executable %q is unavailable for confined capture (%s); capture refused and worktree kept", ErrInvalidCapture, candidate, reason)
	}
	if !filepath.IsAbs(candidate) {
		return refuse("an absolute native executable is required")
	}
	executable, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return refuse("the executable path cannot be resolved")
	}
	roots := []string{in.TreeDir, in.ScratchRoot, support.Dir()}
	if index := indexPathFor(in); index != "" {
		roots = append(roots, filepath.Dir(index))
	}
	for _, root := range roots {
		if root != "" && underDir(executable, root) {
			return refuse("the executable is inside a run, capture scratch, or support directory")
		}
	}
	fd, err := syscall.Open(executable, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return refuse("the executable cannot be opened without following a final symlink")
	}
	f := os.NewFile(uintptr(fd), executable)
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode()&0o111 == 0 || st.Mode()&0o022 != 0 {
		return refuse("a regular executable without group or world write permission is required")
	}
	owner, ok := st.Sys().(*syscall.Stat_t)
	if !ok || (owner.Uid != 0 && int(owner.Uid) != os.Getuid()) {
		return refuse("the executable must be owned by root or the current user")
	}
	native := false
	if image, err := macho.NewFile(f); err == nil {
		native = image.Type == macho.TypeExec
	} else if universal, err := macho.NewFatFile(f); err == nil {
		native = len(universal.Arches) > 0
		for _, image := range universal.Arches {
			native = native && image.Type == macho.TypeExec
		}
	}
	if !native {
		return refuse("a native Mach-O executable is required; scripts and interpreter wrappers are not admitted")
	}
	return executable, nil
}
