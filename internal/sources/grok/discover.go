package grok

import (
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Discovered is a project found in Grok's saved sessions: the working
// directory decoded from the session folder name and how many sessions it has.
type Discovered struct {
	WorkingDir   string `json:"working_dir"`
	SessionCount int    `json:"session_count"`
}

// Root is the folder Grok keeps its state in (GROK_HOME, else ~/.grok). It is
// reported by `commandem import` so an empty result says where it looked.
func Root() string {
	r, _ := root("")
	return r
}

// DiscoverProjects lists every working directory Grok has saved sessions for,
// for `commandem import`. A session counts only when its folder holds a
// summary.json (the same format gate the history reader uses). Home, the
// filesystem root, throwaway /tmp directories, directories that no longer
// exist and Grok's own state folder are skipped. Most sessions first.
func DiscoverProjects() []Discovered {
	r, ok := root("")
	if !ok {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(r, "sessions"))
	if err != nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	counts := map[string]int{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		cwd, err := url.PathUnescape(e.Name())
		if err != nil || !filepath.IsAbs(cwd) {
			continue
		}
		cwd = filepath.Clean(cwd)
		if cwd == "/" || (home != "" && cwd == home) || underDir(cwd, r) ||
			underDir(cwd, "/tmp") || underDir(cwd, "/private/tmp") {
			continue
		}
		if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
			continue
		}
		sessions, err := os.ReadDir(filepath.Join(r, "sessions", e.Name()))
		if err != nil {
			continue
		}
		for _, s := range sessions {
			if !s.IsDir() {
				continue
			}
			if _, err := os.Stat(filepath.Join(r, "sessions", e.Name(), s.Name(), "summary.json")); err == nil {
				counts[cwd]++
			}
		}
	}
	var out []Discovered
	for cwd, n := range counts {
		out = append(out, Discovered{WorkingDir: cwd, SessionCount: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SessionCount != out[j].SessionCount {
			return out[i].SessionCount > out[j].SessionCount
		}
		return out[i].WorkingDir < out[j].WorkingDir
	})
	return out
}

func underDir(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}
