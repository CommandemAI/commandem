package claude

import (
	"crypto/sha1"
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Disk-backed transcript-parse cache. The expensive work behind `sessions`
// (summarize: title + message count per file) and `stats`/`usage`
// (fileRecords: per-message ts/tokens) is a line-by-line JSON parse of every
// transcript in a project -- measured at 0.9-1.3s per verb on a real corpus.
// The in-memory caches can't help those verbs: each CLI invocation is a fresh
// one-shot process. Transcripts are append-only, so a parse result keyed by
// (mtime, size) is durable: this layer persists each file's parsed form as a
// small gob sidecar under the support dir. First invocation parses everything
// once; every later one re-parses ONLY the transcript that changed (normally
// just the live session), turning the app's per-project-switch verbs from
// ~1s each into ~ms.
//
// Safety: a stale/corrupt/unreadable sidecar is a cache MISS (re-parse and
// overwrite), never an error -- the cache can only ever trade work, not
// correctness. Writes go through store.WriteAtomic (tmp+rename), so
// concurrent commandem processes can't tear each other's entries. Orphaned
// sidecars (deleted transcripts) are tiny and harmless; they are overwritten
// or ignored, never read without an (mtime,size) match against a live file.

// transcriptCacheDir returns the sidecar directory, or "" when the support
// dir can't resolve (cache disabled, everything still works uncached).
func transcriptCacheDir() string {
	d := support.Path("cache", "transcripts")
	if d == "" {
		return ""
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		return ""
	}
	return d
}

// sidecarPath maps a transcript path + kind ("sum" | "rec") to its cache file.
func sidecarPath(dir, transcript, kind string) string {
	h := sha1.Sum([]byte(transcript))
	return filepath.Join(dir, fmt.Sprintf("%x.%s", h[:10], kind))
}

// cachedSummary is the gob form of one summarize() result.
type cachedSummary struct {
	ModNano int64
	Size    int64
	Session Session
}

// cachedRecords is the gob form of one fileRecords() result. sessionMsg has
// unexported fields (gob needs exported), so records are mirrored.
type cachedRecords struct {
	ModNano int64
	Size    int64
	Msgs    []CachedMsg
}

// CachedMsg mirrors sessionMsg for gob encoding.
type CachedMsg struct {
	TS        time.Time
	Assistant bool
	In, Out   int64
}

func loadSidecar(path string, out any) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	return gob.NewDecoder(f).Decode(out) == nil
}

func saveSidecar(path string, v any) {
	// Best-effort: a failed write just means a re-parse next time.
	var buf bytesBuffer
	if err := gob.NewEncoder(&buf).Encode(v); err != nil {
		return
	}
	_ = store.WriteAtomic(path, buf.b, 0o644)
}

// bytesBuffer is a minimal io.Writer over a byte slice (avoids importing
// bytes just for one buffer).
type bytesBuffer struct{ b []byte }

func (w *bytesBuffer) Write(p []byte) (int, error) {
	w.b = append(w.b, p...)
	return len(p), nil
}

// summarizeCached is summarize() behind the sidecar cache.
func summarizeCached(path string, mod time.Time, size int64) Session {
	dir := transcriptCacheDir()
	if dir == "" {
		return summarize(path)
	}
	sp := sidecarPath(dir, path, "sum")
	var c cachedSummary
	if loadSidecar(sp, &c) {
		if c.ModNano == mod.UnixNano() && c.Size == size {
			return c.Session // exact hit
		}
		// The active session appends every turn, so its size grows and the exact
		// key misses. Fold ONLY the new bytes into the cached summary instead of
		// re-scanning the whole (up to 245MB) file -- the "sessions load slowly"
		// fix. Guarded to a genuine append (size strictly grew from a non-empty
		// cached prefix); summarizeFrom itself falls back to a full scan if the
		// offset isn't a clean line boundary.
		if size > c.Size && c.Size > 0 {
			s := summarizeFrom(path, c.Size, c.Session)
			saveSidecar(sp, cachedSummary{ModNano: mod.UnixNano(), Size: size, Session: s})
			return s
		}
	}
	s := summarize(path)
	saveSidecar(sp, cachedSummary{ModNano: mod.UnixNano(), Size: size, Session: s})
	return s
}

// loadRecordsDisk / saveRecordsDisk are the disk layer under fileRecords'
// in-memory cache.
// rec3 invalidates rec2's maximum-of-combined-input accounting. Old records
// cannot reconstruct bucket maxima, so they remain untouched and are re-read.
const recordsDiskKind = "rec3"

func loadRecordsDisk(path string, mod time.Time, size int64) ([]sessionMsg, bool) {
	dir := transcriptCacheDir()
	if dir == "" {
		return nil, false
	}
	var c cachedRecords
	if !loadSidecar(sidecarPath(dir, path, recordsDiskKind), &c) ||
		c.ModNano != mod.UnixNano() || c.Size != size {
		return nil, false
	}
	msgs := make([]sessionMsg, len(c.Msgs))
	for i, m := range c.Msgs {
		msgs[i] = sessionMsg{ts: m.TS, assistant: m.Assistant, in: m.In, out: m.Out}
	}
	return msgs, true
}

func saveRecordsDisk(path string, mod time.Time, size int64, msgs []sessionMsg) {
	dir := transcriptCacheDir()
	if dir == "" {
		return
	}
	out := make([]CachedMsg, len(msgs))
	for i, m := range msgs {
		out[i] = CachedMsg{TS: m.ts, Assistant: m.assistant, In: m.in, Out: m.out}
	}
	saveSidecar(sidecarPath(dir, path, recordsDiskKind),
		cachedRecords{ModNano: mod.UnixNano(), Size: size, Msgs: out})
}
