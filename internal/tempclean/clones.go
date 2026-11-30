// Package tempclean finds and removes the disk leftovers that build, test and
// browser runs leave on the owner's machine: Chrome code-sign clones, private
// test homes in $TMPDIR, and an oversized Go build cache.
//
// Trigger (2026-11-30): the data volume fell to 17 GB free. 3,123 Chrome
// code_sign_clone folders (one per launch, removed only on graceful exit),
// 136,785 entries in $TMPDIR and a 280 GB go-build cache were the largest
// regenerable items. Nothing here deletes without --apply.
package tempclean

import (
	"os"
	"path/filepath"
	"sort"
	"time"
)

// CloneName is the folder Chrome fills with one copy of itself per launch on
// macOS. Chrome removes its copy on a graceful exit; a SIGKILL leaves it.
const CloneName = "com.google.Chrome.code_sign_clone"

// CloneDirFor derives the clone folder from the user temp dir. macOS keeps
// per-user temp at /var/folders/xx/<id>/T and the cache sibling at .../X.
func CloneDirFor(tmpDir string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(tmpDir)), "X", CloneName)
}

// CloneDir is the clone folder for this process's temp dir.
func CloneDir() string { return CloneDirFor(os.TempDir()) }

// Snapshot lists the clone entries present now (a missing folder is empty).
func Snapshot(dir string) map[string]bool {
	out := map[string]bool{}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range ents {
		out[e.Name()] = true
	}
	return out
}

// RemoveNew removes the clone entries that appeared after before was taken
// and returns how many it removed. A browser run calls it after its own
// browser exited, so the entries belong to that launch.
func RemoveNew(dir string, before map[string]bool) int {
	n := 0
	for name := range Snapshot(dir) {
		if before[name] {
			continue
		}
		if removeTree(filepath.Join(dir, name)) == nil {
			n++
		}
	}
	return n
}

type entry struct {
	name string
	mod  time.Time
}

// staleClones lists clone entries older than the cutoff except the newest
// entry overall, which may belong to a running Chrome.
func staleClones(dir string, cutoff time.Time) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var all []entry
	for _, e := range ents {
		if info, err := e.Info(); err == nil {
			all = append(all, entry{e.Name(), info.ModTime()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].mod.After(all[j].mod) })
	var out []string
	for i, e := range all {
		if i == 0 {
			continue
		}
		if e.mod.Before(cutoff) {
			out = append(out, filepath.Join(dir, e.name))
		}
	}
	return out
}
