// Package vscode is a status source that reports which registered
// projects are currently open in VS Code. It is one input to
// rules.Focus ("what am I working on now"), unioned with recent
// Claude activity.
//
// Signal: VS Code persists its window layout to
// ~/Library/Application Support/Code/User/globalStorage/storage.json
// under `windowsState` (lastActiveWindow + openedWindows, each with a
// `folder` file:// URI). That is the same data the "reopen windows"
// feature uses, so it tracks what is actually open.
//
// Best-effort by contract: VS Code absent, the file unreadable, or
// schema drift all yield an empty set and NEVER an error - this must
// never fail the snapshot fan-out (mirrors git/claude.Fetch, which
// also return just a map).
//
// Scope: stable "Code" only (not Insiders/Cursor/VSCodium - different
// support dirs), and single-folder windows (`folder`), not multi-root
// `.code-workspace` windows. Both are documented extension points,
// deliberately out of the first cut.
package vscode

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// storagePath is the stable-VS-Code window-state file. "" if the home
// dir can't be resolved.
func storagePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "Code",
		"User", "globalStorage", "storage.json")
}

type windowsState struct {
	LastActiveWindow *windowEntry  `json:"lastActiveWindow"`
	OpenedWindows    []windowEntry `json:"openedWindows"`
}

type windowEntry struct {
	Folder string `json:"folder"` // file:// URI; "" for workspace/remote windows
}

type storageFile struct {
	WindowsState windowsState `json:"windowsState"`
}

// Fetch returns, for each input working dir, whether it is currently
// open as a VS Code window. Keys are only the working dirs we were
// asked about (mirroring git/claude.Fetch); absent == not open.
func Fetch(ctx context.Context, workingDirs []string) map[string]bool {
	out := make(map[string]bool, len(workingDirs))
	open := openFolders()
	if len(open) == 0 {
		return out
	}
	for _, wd := range workingDirs {
		if open[filepath.Clean(wd)] {
			out[wd] = true
		}
	}
	return out
}

// openFolders parses storage.json into the set of absolute folder
// paths currently open. Any failure -> empty set (never panics).
func openFolders() map[string]bool {
	set := map[string]bool{}
	p := storagePath()
	if p == "" {
		return set
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return set
	}
	var sf storageFile
	if json.Unmarshal(raw, &sf) != nil {
		return set
	}
	add := func(w *windowEntry) {
		if w == nil || w.Folder == "" {
			return
		}
		if path := fileURIToPath(w.Folder); path != "" {
			set[path] = true
		}
	}
	add(sf.WindowsState.LastActiveWindow)
	for i := range sf.WindowsState.OpenedWindows {
		add(&sf.WindowsState.OpenedWindows[i])
	}
	return set
}

// fileURIToPath turns a "file:///abs/path%20x" URI into a cleaned
// absolute filesystem path ("/abs/path x"). Non-file or unparseable
// URIs yield "".
func fileURIToPath(uri string) string {
	if !strings.HasPrefix(uri, "file://") {
		return ""
	}
	u, err := url.Parse(uri)
	if err != nil || u.Path == "" {
		return ""
	}
	return filepath.Clean(u.Path)
}
