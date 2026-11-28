// Package imagecache is the durable home for chat image attachments.
//
// Trigger (2026-11-27): chat images were written under $TMPDIR, which the OS
// purges, so an image a chat referenced earlier later failed with "file does
// not exist". Images now live in the support directory:
//
//	<support>/chat-images/<scope>/<sha256>.<ext>
//
// Names are content hashes, so pasting the same screenshot twice stores one
// file. Files are 0600 and written atomically. The cache is bounded: Prune
// evicts files older than MaxAge, then the oldest files until the total is
// under MaxBytes. A reused image has its modification time refreshed, so an
// image a live chat keeps referencing is not the oldest.
//
// Defaults: 2 GiB and 30 days. A screenshot is typically 0.3 to 3 MB, so the
// size cap holds on the order of a thousand images; 30 days covers resuming
// a chat after a long break while still bounding disk. Incognito chats do not
// use this cache (their attachments live under the incognito session root and
// are purged with it).
package imagecache

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	MaxBytes int64         = 2 << 30
	MaxAge   time.Duration = 30 * 24 * time.Hour

	// pruneEvery bounds how often Store walks the tree.
	pruneEvery = 10 * time.Minute
)

var (
	scopeUnsafe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	pruneMu     sync.Mutex
	lastPrune   time.Time
)

// Root is the cache root, or "" when the support directory is unavailable.
func Root() string { return support.Path("chat-images") }

// ScopeDir is the cache directory for one project or chat. The scope is
// reduced to a safe single path element; an empty scope is "shared".
func ScopeDir(scope string) string {
	root := Root()
	if root == "" {
		return ""
	}
	s := strings.Trim(scopeUnsafe.ReplaceAllString(strings.TrimSpace(scope), "_"), "._")
	if s == "" {
		s = "shared"
	}
	return filepath.Join(root, s)
}

// Ext picks the file extension from the image bytes (png when unknown, the
// historical default).
func Ext(data []byte) string {
	switch http.DetectContentType(data) {
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	}
	return ".png"
}

// Store writes data into dir under its content hash and returns the path. An
// identical image already present is reused (and its mtime refreshed). Writes
// are atomic and 0600.
func Store(dir string, data []byte) (string, error) {
	if dir == "" {
		return "", errors.New("imagecache: no directory")
	}
	if len(data) == 0 {
		return "", errors.New("imagecache: empty image")
	}
	sum := sha256.Sum256(data)
	path := filepath.Join(dir, hex.EncodeToString(sum[:])+Ext(data))
	if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() && st.Size() == int64(len(data)) {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := store.WriteAtomic(path, data, 0o600); err != nil {
		return "", err
	}
	maybePrune(dir)
	return path, nil
}

// StoreFile copies an existing image file into dir.
func StoreFile(dir, src string) (string, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	return Store(dir, data)
}

func maybePrune(dir string) {
	root := Root()
	if root == "" || !within(root, dir) {
		return
	}
	pruneMu.Lock()
	if time.Since(lastPrune) < pruneEvery {
		pruneMu.Unlock()
		return
	}
	lastPrune = time.Now()
	pruneMu.Unlock()
	_, _ = Prune(root, MaxBytes, MaxAge, time.Now())
}

func within(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

type entry struct {
	path string
	size int64
	mod  time.Time
}

// Prune removes cached images older than maxAge, then the oldest remaining
// until the total is at most maxBytes. It returns the number removed. Only
// regular files under root are considered.
func Prune(root string, maxBytes int64, maxAge time.Duration, now time.Time) (int, error) {
	var files []entry
	var total int64
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		files = append(files, entry{p, info.Size(), info.ModTime()})
		total += info.Size()
		return nil
	})
	if err != nil {
		return 0, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	removed := 0
	for _, f := range files {
		tooOld := maxAge > 0 && now.Sub(f.mod) > maxAge
		tooBig := maxBytes > 0 && total > maxBytes
		if !tooOld && !tooBig {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
			removed++
		}
	}
	return removed, nil
}

// Size is the total bytes and file count in the cache (0, 0 when absent).
func Size() (int64, int) {
	var total int64
	var n int
	root := Root()
	if root == "" {
		return 0, 0
	}
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, e := d.Info(); e == nil {
				total += info.Size()
				n++
			}
		}
		return nil
	})
	return total, n
}

// PurgeScope removes one scope's cached images.
func PurgeScope(scope string) error {
	dir := ScopeDir(scope)
	if dir == "" {
		return nil
	}
	return os.RemoveAll(dir)
}
