package policy

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// ResolveLiteralPath resolves each component before processing the next '..'.
// Joining/cleaning the original spelling first changes link/../x semantics.
// A missing tail uses its nearest existing parent; unresolved traversal asks.
// This returns outside paths too: containment is LocalResource's responsibility.
func ResolveLiteralPath(root, path string) (string, error) {
	if strings.IndexByte(path, 0) >= 0 {
		return "", os.ErrInvalid
	}
	if !filepath.IsAbs(path) {
		var err error
		if root == "" {
			root, err = os.Getwd()
		} else {
			root, err = ResolveLiteralPath("", root)
		}
		if err != nil {
			return "", err
		}
		path = root + string(filepath.Separator) + path
	}
	volume := filepath.VolumeName(path)
	current := volume + string(filepath.Separator)
	missing := false
	for _, part := range strings.Split(strings.TrimPrefix(path, volume), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		if !missing {
			info, err := os.Stat(current)
			if err != nil {
				return "", err
			}
			if !info.IsDir() {
				return "", &os.PathError{Op: "resolve", Path: path, Err: syscall.ENOTDIR}
			}
		}
		if part == "." || part == ".." {
			if missing {
				return "", &os.PathError{Op: "resolve", Path: path, Err: os.ErrNotExist}
			}
			if part == ".." {
				current = filepath.Dir(current)
			}
			continue
		}
		candidate := current + string(filepath.Separator) + part
		resolved, err := filepath.EvalSymlinks(candidate)
		if err == nil {
			current, missing = resolved, false
			continue
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		// A dangling link is an unresolved object, not a new literal directory.
		if info, e := os.Lstat(candidate); e == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", err
		} else if e != nil && !os.IsNotExist(e) {
			return "", e
		}
		current, missing = candidate, true
	}
	return current, nil
}
