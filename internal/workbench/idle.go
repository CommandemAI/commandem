package workbench

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// IdleSince returns the most recent of two activity signals for a
// workbench's directory: its own mtime, and its HEAD commit's timestamp.
// `workbench prune` measures idleness against whichever is newer.
//
// A directory's mtime alone can't see activity nested deeper in its tree
// (editing a file two levels down never bumps the root's mtime), but by the
// time this is called the workbench has already passed DecidePrune's Dirty
// check, so there is no UNCOMMITTED nested activity for it to miss -- only
// a commit (which bumps HEAD, caught here) or something touching an entry
// directly in the root (caught by mtime).
func IdleSince(dir string) (time.Time, error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return time.Time{}, err
	}
	newest := fi.ModTime()
	if ct, err := commitTime(dir); err == nil && ct.After(newest) {
		newest = ct
	}
	return newest, nil
}

// commitTime is HEAD's committer timestamp. Deliberately the COMMITTER date
// (not the author date): a rebase or amend updates it, so a landed
// workbench's idle clock reflects when the commit actually reached this
// position in history, not when it was first authored.
func commitTime(dir string) (time.Time, error) {
	out, err := git(dir, "log", "-1", "--format=%ct", "HEAD")
	if err != nil {
		return time.Time{}, err
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(sec, 0), nil
}
