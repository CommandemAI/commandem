// Package gitbin resolves the git binary Commandem's trusted and confined steps
// exec: an absolute path to a real executable, never a script in a directory an
// agent can write. `git` on PATH can resolve to a wrapper script in the support
// dir (the stash guard); the capture boundary must not exec that.
package gitbin

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/support"
)

var (
	once sync.Once
	path string
	err  error
)

// candidates prefer real binaries over /usr/bin/git, which on macOS is an xcrun
// shim costing 700 ms or more on a first spawn under a fresh TMPDIR. The shim
// is the last resort.
var candidates = []string{
	"/opt/homebrew/bin/git",
	"/usr/local/bin/git",
	"/Library/Developer/CommandLineTools/usr/bin/git",
	"/Applications/Xcode.app/Contents/Developer/usr/bin/git",
	"/usr/bin/git",
}

// Path returns the resolved absolute git binary.
func Path() (string, error) {
	once.Do(func() { path, err = resolve() })
	return path, err
}

func resolve() (string, error) {
	sup := support.Dir()
	ok := func(p string) bool {
		rp, e := filepath.EvalSymlinks(p)
		if e != nil {
			return false
		}
		if sup != "" && strings.HasPrefix(rp, filepath.Clean(sup)+string(os.PathSeparator)) {
			return false
		}
		st, e := os.Stat(rp)
		if e != nil || st.IsDir() || st.Mode()&0o111 == 0 || st.Mode()&0o022 != 0 {
			return false
		}
		// Owned by root or by us: a binary another user can swap is not trusted.
		if untrustedOwner(st) {
			return false
		}
		return true
	}
	for _, c := range candidates {
		if ok(c) {
			return c, nil
		}
	}
	if p, e := exec.LookPath("git"); e == nil && filepath.IsAbs(p) && ok(p) {
		return p, nil
	}
	return "", errors.New("no trusted git binary found (checked /usr/bin, /opt/homebrew/bin, /usr/local/bin)")
}

// MissingDiagnostic reports whether a git failure text means git itself is not
// usable (no Command Line Tools behind the /usr/bin/git shim, or no trusted
// binary at all) rather than an ordinary git error.
func MissingDiagnostic(diagnostic string) bool {
	d := strings.ToLower(diagnostic)
	return strings.Contains(d, "no trusted git binary found") ||
		strings.Contains(d, "no developer tools were found") ||
		strings.Contains(d, "invalid active developer path")
}
