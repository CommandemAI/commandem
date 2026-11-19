package tokens

import (
	"bytes"
	"crypto/sha1"
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Incremental parse cache for the all-agents analysis. One gob sidecar per
// transcript under <support>/cache/tokenarchive, keyed by sha1(path) and valid
// only while (size, mtime, inode, parser version) all still match -- the same
// per-file pattern as internal/sources/claude's transcript sidecars. A missing,
// stale, truncated or corrupt sidecar is a cache MISS (re-parse and overwrite),
// never an error: the cache can only trade work, not correctness. Writes go
// through store.WriteAtomic, so concurrent commandem processes cannot tear each
// other's entries.

func archiveCacheDir(override string) string {
	dir := override
	if dir == "" {
		dir = support.Path("cache", "tokenarchive")
	}
	if dir == "" {
		return ""
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	_ = os.Chmod(dir, 0o700)
	return dir
}

func archiveSidecar(dir, transcript string) string {
	h := sha1.Sum([]byte(transcript))
	return filepath.Join(dir, fmt.Sprintf("%x.gob", h[:12]))
}

// loadArchiveSidecar returns the cached parse for path. fresh reports whether
// it still matches the file identity; a stale entry is returned too (fresh
// false) so a cache-only read can show a lower bound instead of nothing.
func loadArchiveSidecar(dir, path string, size, modNS int64, ino uint64) (f archFile, fresh, found bool) {
	if dir == "" {
		return archFile{}, false, false
	}
	b, err := os.ReadFile(archiveSidecar(dir, path))
	if err != nil {
		return archFile{}, false, false
	}
	if err := gob.NewDecoder(bytes.NewReader(b)).Decode(&f); err != nil || f.Parser != archParserVersion || f.Path != path {
		return archFile{}, false, false
	}
	return f, f.Size == size && f.ModNS == modNS && f.Ino == ino, true
}

func saveArchiveSidecar(dir string, f archFile) {
	if dir == "" {
		return
	}
	var buf bytes.Buffer
	if gob.NewEncoder(&buf).Encode(f) != nil {
		return
	}
	_ = store.WriteAtomic(archiveSidecar(dir, f.Path), buf.Bytes(), 0o600)
}
