package childenv

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// WithCommandemPath makes the running CLI available by name to child shells.
func WithCommandemPath(env []string) []string {
	exe, err := os.Executable()
	if err != nil {
		return env
	}
	dir := filepath.Dir(exe)
	for i := len(env) - 1; i >= 0; i-- {
		path, ok := strings.CutPrefix(env[i], "PATH=")
		if !ok {
			continue
		}
		if slices.Contains(filepath.SplitList(path), dir) {
			return env
		}
		out := slices.Clone(env)
		out[i] = "PATH=" + dir
		if path != "" {
			out[i] += string(os.PathListSeparator) + path
		}
		return out
	}
	return append(slices.Clone(env), "PATH="+dir)
}
