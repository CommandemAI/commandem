package journal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"sync"
)

const scanCacheEntries = 64
const scanCacheBytes = 64 << 20

type scanCacheKey struct{ Dir, Name, Scope string }
type scanCacheEntry struct {
	HeaderValid bool
	HeaderPrev  *previousSeal
	Info        os.FileInfo
	Limit       int64
	Digest      string
	Lines       int64
	Rows        []scannedEvent
	Stats       ScanStats
	Birth       BirthStamp
	Bytes       int
	Used        uint64
}
type birthValidation struct {
	Birth      BirthStamp
	Checkpoint string
	Info       os.FileInfo
	Used       uint64
}

var readerCache = struct {
	sync.Mutex
	Entries map[scanCacheKey]scanCacheEntry
	Births  map[string]birthValidation
	Bytes   int
	Tick    uint64
}{Entries: map[scanCacheKey]scanCacheEntry{}, Births: map[string]birthValidation{}}

func sameScanFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && a.Mode().IsRegular() && b.Mode().IsRegular() && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && a.Mode() == b.Mode()
}
func lookupScanCache(dir, name, scope string, b BirthStamp, fi os.FileInfo, limit int64, digest string, lines int64) (scanCacheEntry, bool) {
	readerCache.Lock()
	defer readerCache.Unlock()
	k := scanCacheKey{dir, name, scope}
	entry, ok := readerCache.Entries[k]
	if !ok || entry.Birth != b || entry.Limit != limit || entry.Digest != digest || entry.Lines != lines || !sameScanFile(entry.Info, fi) {
		return scanCacheEntry{}, false
	}
	readerCache.Tick++
	entry.Used = readerCache.Tick
	readerCache.Entries[k] = entry
	return entry, true
}
func rememberScanCache(dir, name, scope string, b BirthStamp, entry scanCacheEntry) {
	size := 512 + len(dir) + len(name) + len(scope)
	if p := entry.HeaderPrev; p != nil {
		size += 64 + len(p.Segment) + len(p.SHA256)
	}
	for _, row := range entry.Rows {
		size += scanRowBytes(row)
	}
	if size > scanCacheBytes {
		return
	}
	readerCache.Lock()
	defer readerCache.Unlock()
	k := scanCacheKey{dir, name, scope}
	if old, ok := readerCache.Entries[k]; ok {
		readerCache.Bytes -= old.Bytes
		delete(readerCache.Entries, k)
	}
	for len(readerCache.Entries) >= scanCacheEntries || readerCache.Bytes+size > scanCacheBytes {
		var oldest scanCacheKey
		var tick uint64
		found := false
		for key, value := range readerCache.Entries {
			if !found || value.Used < tick {
				oldest = key
				tick = value.Used
				found = true
			}
		}
		if !found {
			break
		}
		readerCache.Bytes -= readerCache.Entries[oldest].Bytes
		delete(readerCache.Entries, oldest)
	}
	readerCache.Tick++
	entry.Birth = b
	entry.Bytes = size
	entry.Used = readerCache.Tick
	// Entry rows are immutable after publication; public callbacks deep-copy.
	readerCache.Entries[k] = entry
	readerCache.Bytes += size
}
func birthValidationHit(dir string, b BirthStamp, cp CommitCheckpoint, fi os.FileInfo) bool {
	readerCache.Lock()
	defer readerCache.Unlock()
	entry, ok := readerCache.Births[dir]
	return ok && entry.Birth == b && entry.Checkpoint == checkpointFingerprint(cp) && sameScanFile(entry.Info, fi)
}
func rememberBirthValidation(dir string, b BirthStamp, cp CommitCheckpoint, fi os.FileInfo) {
	readerCache.Lock()
	defer readerCache.Unlock()
	if len(readerCache.Births) >= scanCacheEntries {
		var oldest string
		var tick uint64
		first := true
		for key, v := range readerCache.Births {
			if first || v.Used < tick {
				first = false
				oldest = key
				tick = v.Used
			}
		}
		delete(readerCache.Births, oldest)
	}
	readerCache.Tick++
	readerCache.Births[dir] = birthValidation{Birth: b, Checkpoint: checkpointFingerprint(cp), Info: fi, Used: readerCache.Tick}
}

func checkpointFingerprint(cp CommitCheckpoint) string {
	b, _ := json.Marshal(cp)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
