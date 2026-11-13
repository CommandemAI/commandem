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

var candidates = []string{"/usr/bin/git", "/opt/homebrew/bin/git", "/usr/local/bin/git"}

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
		return e == nil && !st.IsDir() && st.Mode()&0o111 != 0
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
