// Package termhistory stores bounded, sanitized one-shot terminal scrollback.
package termhistory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/termshare"
)

const (
	MaxLines    = 2000
	MaxBytes    = 256 << 10
	maxTabs     = 8
	maxProjects = 64
	lifetime    = 14 * 24 * time.Hour
)

type Store struct{ Root string }

type entry struct {
	File  string    `json:"file"`
	Saved time.Time `json:"saved_at"`
}
type index struct {
	Version int     `json:"schema_version"`
	Tabs    []entry `json:"tabs"`
}

var projectKey = regexp.MustCompile("^[0-9a-f]{16}$")
var tabFile = regexp.MustCompile("^tab-[0-9]+\\.txt$")

func Eligible(policy privacy.ProjectPolicy) bool {
	c := policy.EffectiveClassification()
	return c == privacy.ClassificationPublic || c == privacy.ClassificationInternal
}

func (s Store) dir(project, root string) string {
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return s.dirForPath(project, root)
}

func (s Store) dirForPath(project, root string) string {
	sum := sha256.Sum256([]byte(project + "|" + filepath.Clean(root)))
	return filepath.Join(s.Root, hex.EncodeToString(sum[:8]))
}

func privateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("terminal history directory must be private")
	}
	return nil
}

func readPrivate(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > limit {
		return nil, errors.New("terminal history file is not private or exceeds its size limit")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("terminal history file exceeds its size limit")
	}
	return data, err
}

func load(dir string) (index, error) {
	path := filepath.Join(dir, "index.json")
	b, err := readPrivate(path, 8192)
	if errors.Is(err, os.ErrNotExist) {
		return index{Version: 1}, nil
	}
	if err != nil {
		return index{}, err
	}
	var i index
	if json.Unmarshal(b, &i) != nil || i.Version != 1 || len(i.Tabs) > maxTabs {
		return index{}, errors.New("invalid or unsupported terminal history index")
	}
	for _, e := range i.Tabs {
		if !tabFile.MatchString(e.File) {
			return index{}, errors.New("invalid terminal history file name")
		}
	}
	return i, nil
}

func (s Store) Save(project, root, raw string, now time.Time) error {
	text, _, _ := termshare.Prepare(raw, MaxLines, MaxBytes)
	if text == "" {
		return nil
	}
	if err := privateDir(s.Root); err != nil {
		return err
	}
	release, err := store.Lock(filepath.Join(s.Root, "history"))
	if err != nil {
		return err
	}
	defer release()
	dir := s.dir(project, root)
	count, err := s.sweep(now, dir)
	if err != nil {
		return err
	}
	if _, err = os.Stat(dir); errors.Is(err, os.ErrNotExist) && count >= maxProjects {
		return errors.New("terminal history project limit reached")
	}
	if err := privateDir(dir); err != nil {
		return err
	}
	i, err := load(dir)
	if err != nil {
		return err
	}
	prior := prune(dir, i.Tabs, now)
	file, err := os.CreateTemp(dir, "tab-*.txt")
	if err != nil {
		return err
	}
	path := file.Name()
	if _, err = file.WriteString(text); err != nil {
		file.Close()
		os.Remove(path)
		return err
	}
	if err = file.Close(); err != nil {
		os.Remove(path)
		return err
	}
	i.Tabs = append([]entry{{filepath.Base(path), now.UTC()}}, prior...)
	if len(i.Tabs) > maxTabs {
		i.Tabs = i.Tabs[:maxTabs]
	}
	data, err := json.Marshal(i)
	if err == nil {
		err = store.WriteAtomic(filepath.Join(dir, "index.json"), data, 0600)
	}
	if err != nil {
		os.Remove(path)
		return err
	}
	if len(prior) == maxTabs {
		_ = os.Remove(filepath.Join(dir, prior[maxTabs-1].File))
	}
	return nil
}

// Sweep expires snapshots in every project even when no new history is saved.
func (s Store) Sweep(now time.Time) error {
	release, err := s.lockExisting()
	if err != nil || release == nil {
		return err
	}
	defer release()
	_, err = s.sweep(now, "")
	return err
}

func (s Store) lockExisting() (func(), error) {
	if s.Root == "" {
		return nil, nil
	}
	info, err := os.Lstat(s.Root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("terminal history directory is unavailable")
	}
	return store.Lock(filepath.Join(s.Root, "history"))
}

// HasArchive avoids loading unrelated project policies during a quit sweep.
func (s Store) HasArchive(project, root string) bool {
	if s.Root == "" {
		return false
	}
	for _, dir := range []string{s.dirForPath(project, root), s.dir(project, root)} {
		if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			return true
		}
	}
	return false
}

// Purge removes one project's archives, or all archives when project is
// empty. The store root and its lock stay in place for concurrent callers.
func (s Store) Purge(project, root string) error {
	release, err := s.lockExisting()
	if err != nil || release == nil {
		return err
	}
	defer release()
	if project != "" {
		resolved, old := s.dir(project, root), s.dirForPath(project, root)
		if resolved == old {
			return os.RemoveAll(resolved)
		}
		return errors.Join(os.RemoveAll(resolved), os.RemoveAll(old))
	}
	dirs, err := os.ReadDir(s.Root)
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if projectKey.MatchString(dir.Name()) {
			err = errors.Join(err, os.RemoveAll(filepath.Join(s.Root, dir.Name())))
		}
	}
	return err
}

func (s Store) sweep(now time.Time, dir string) (int, error) {
	dirs, err := os.ReadDir(s.Root)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, d := range dirs {
		if !d.IsDir() || !projectKey.MatchString(d.Name()) {
			continue
		}
		folder := filepath.Join(s.Root, d.Name())
		i, readErr := load(folder)
		if readErr != nil {
			count++
			continue
		}
		i.Tabs = prune(folder, i.Tabs, now)
		referenced := make(map[string]bool, len(i.Tabs))
		for _, tab := range i.Tabs {
			referenced[tab.File] = true
		}
		if files, readErr := os.ReadDir(folder); readErr == nil {
			for _, file := range files {
				name := file.Name()
				if file.IsDir() || referenced[name] {
					continue
				}
				// A snapshot without an index entry can only come from a
				// failed write. Staging copies may still await first attach.
				if tabFile.MatchString(name) {
					_ = os.Remove(filepath.Join(folder, name))
					continue
				}
				if strings.HasSuffix(name, ".claim") && strings.HasPrefix(name, "restore-") {
					// The launcher refreshes the staging copy just before it
					// claims the snapshot. An orphaned claim can never replay.
					stage, e := os.Stat(filepath.Join(folder, strings.TrimSuffix(name, ".claim")))
					if errors.Is(e, os.ErrNotExist) || e == nil && now.Sub(stage.ModTime()) >= time.Minute {
						_ = os.Remove(filepath.Join(folder, name))
					}
				}
				if info, e := file.Info(); e == nil && now.Sub(info.ModTime()) >= lifetime {
					_ = os.Remove(filepath.Join(folder, name))
				}
			}
		}
		if len(i.Tabs) == 0 && folder != dir {
			if files, e := os.ReadDir(folder); e == nil && len(files) <= 1 {
				_ = os.Remove(filepath.Join(folder, "index.json"))
				if os.Remove(folder) == nil {
					continue
				}
			}
		}
		count++
	}
	return count, nil
}

func prune(dir string, tabs []entry, now time.Time) []entry {
	kept := tabs[:0]
	for _, e := range tabs {
		path := filepath.Join(dir, e.File)
		if e.Saved.After(now) || now.Sub(e.Saved) >= lifetime {
			_ = os.Remove(path)
			continue
		}
		if _, err := os.Stat(path); err == nil {
			kept = append(kept, e)
		}
	}
	return kept
}

func (s Store) Peek(project, root string, now time.Time) (string, string, time.Time, error) {
	dir := s.dir(project, root)
	if info, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return "", "", time.Time{}, nil
	} else if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", "", time.Time{}, errors.New("terminal history directory is unavailable")
	}
	i, err := load(dir)
	if err != nil {
		return "", "", time.Time{}, err
	}
	for _, e := range i.Tabs {
		if e.Saved.After(now) || now.Sub(e.Saved) >= lifetime {
			_ = os.Remove(filepath.Join(dir, e.File))
			continue
		}
		path := filepath.Join(dir, e.File)
		raw, err := readPrivate(path, MaxBytes)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", "", time.Time{}, err
		}
		text, _, _ := termshare.Prepare(string(raw), MaxLines, MaxBytes)
		return path, text, e.Saved, nil
	}
	return "", "", time.Time{}, nil
}

// RestorePrefix prepares a private, sanitized copy. After first attach the
// launcher has one winner take the original, print the copy, and remove both.
func (s Store) RestorePrefix(project, root, holder string, now time.Time) ([]string, func(), error) {
	noop := func() {}
	if !holderID.MatchString(holder) {
		return nil, noop, errors.New("invalid terminal holder for scrollback restore")
	}
	release, err := s.lockExisting()
	if err != nil || release == nil {
		return nil, noop, err
	}
	defer release()
	path, text, at, err := s.Peek(project, root, now)
	if err != nil || path == "" {
		return nil, noop, err
	}
	f, err := os.OpenFile(filepath.Join(filepath.Dir(path), "restore-"+holder), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, noop, err
	}
	cleanup := func() { _ = os.Remove(f.Name()) }
	_, err = fmt.Fprintf(f, "Restored from your last session, %s. Known secret formats were masked.\n%s\n", at.Local().Format("Jan 2 at 3:04 PM"), text)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		cleanup()
		return nil, noop, err
	}
	return []string{"/bin/sh", "-c", `src=$1; copy=$2; shift 2
if [ -f "$copy" ] && /usr/bin/touch -c "$copy" && /bin/mv "$src" "$copy.claim" 2>/dev/null; then
  if /bin/cat "$copy"; then /bin/rm -f "$copy.claim"; else /bin/mv "$copy.claim" "$src"; fi
fi
/bin/rm -f "$copy"
exec "$@"`, "commandem-terminal-restore", path, f.Name()}, cleanup, nil
}

var holderID = regexp.MustCompile("^[0-9a-f]{24}$")

// RemoveRestore drops the staging files of a closed holder. The source
// snapshot stays available if the holder closed before its first attach.
func (s Store) RemoveRestore(project, root, holder string) error {
	if s.Root == "" || !holderID.MatchString(holder) {
		return nil
	}
	release, err := s.lockExisting()
	if err != nil || release == nil {
		return err
	}
	defer release()
	path := filepath.Join(s.dir(project, root), "restore-"+holder)
	var result error
	for _, name := range []string{path, path + ".claim"} {
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			result = errors.Join(result, err)
		}
	}
	return result
}
