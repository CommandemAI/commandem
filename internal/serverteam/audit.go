package serverteam

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"
)

const auditTail = 1 << 20

// AuditEntry is one line of the audit log. It is content-free: it names who
// did what to which object, never message or note text.
type AuditEntry struct {
	Time    string `json:"time"`
	Actor   string `json:"actor"`
	Role    string `json:"role,omitempty"`
	Action  string `json:"action"`
	Object  string `json:"object,omitempty"`
	Outcome string `json:"outcome"`
	// Suppressed is additive: on a "denied" line, how many more denied lines
	// for this actor were left out since the last one written.
	Suppressed int `json:"suppressed,omitempty"`
}

const (
	deniedWindow    = 10 * time.Minute
	deniedPerWindow = 5
	maxDeniedActors = 10_000
)

// deniedLimiter bounds how many "denied" lines one actor can add: a few per
// window, then a count on that actor's next line. Without it a signed-in
// person with no role could write lines as fast as the rate limit allows and
// push everyone else's out of a reader's first page.
type deniedLimiter struct {
	mu     sync.Mutex
	actors map[string]*deniedCount
}

type deniedCount struct {
	until            time.Time
	written, dropped int
}

// note reports whether to write a denied line for actor now and, when it
// starts a new window, how many lines the last window left out.
func (d *deniedLimiter) note(actor string, now time.Time) (write bool, suppressed int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.actors == nil {
		d.actors = map[string]*deniedCount{}
	}
	count := d.actors[actor]
	if count != nil && now.Before(count.until) {
		if count.written < deniedPerWindow {
			count.written++
			return true, 0
		}
		count.dropped++
		return false, 0
	}
	if count != nil {
		suppressed = count.dropped
	} else if len(d.actors) >= maxDeniedActors {
		for name, old := range d.actors {
			if !now.Before(old.until) {
				delete(d.actors, name)
			}
		}
		if len(d.actors) >= maxDeniedActors {
			return true, 0 // too many actors to track: write rather than lose a line
		}
	}
	d.actors[actor] = &deniedCount{until: now.Add(deniedWindow), written: 1}
	return true, suppressed
}

// auditLog appends JSON lines to one 0600 file opened O_APPEND. Each line is
// one write followed by fsync. Nothing here truncates, renames or rewrites
// the file.
type auditLog struct {
	mu   sync.Mutex
	file *os.File
	path string
}

func openAudit(dir string) (*auditLog, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "audit.jsonl")
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		file.Close()
		return nil, fmt.Errorf("%s has mode %04o and must be a regular file with mode 0600; fix it with: chmod 600 %s", path, info.Mode().Perm(), path)
	}
	// A torn last line (crash mid-write) is kept as evidence and closed off
	// so the next entry starts on its own line.
	if info.Size() > 0 {
		var last [1]byte
		if _, err := file.ReadAt(last[:], info.Size()-1); err != nil {
			file.Close()
			return nil, err
		}
		if last[0] != '\n' {
			if _, err := file.Write([]byte{'\n'}); err != nil {
				file.Close()
				return nil, err
			}
		}
	}
	return &auditLog{file: file, path: path}, nil
}

func (a *auditLog) append(e AuditEntry) error {
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, err := a.file.Write(append(line, '\n')); err != nil {
		return err
	}
	return a.file.Sync()
}

// page returns up to limit well-formed entries that end before byte offset
// before (negative means the end of the log), oldest first, reading at most
// one mebibyte. next is the offset to pass as before for the entries older
// than these, or 0 when there are none. errAuditCursor reports an offset
// beyond the log.
func (a *auditLog) page(limit int, before int64) (entries []json.RawMessage, next int64, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	info, err := a.file.Stat()
	if err != nil {
		return nil, 0, err
	}
	end := info.Size()
	if before >= 0 {
		if before > end {
			return nil, 0, errAuditCursor
		}
		end = before
	}
	// Start one byte early so a window that begins exactly on a line
	// boundary is seen as one (an empty cut piece), not as a cut line.
	start := max(0, end-auditTail-1)
	data, err := io.ReadAll(io.NewSectionReader(a.file, start, end-start))
	if err != nil {
		return nil, 0, err
	}
	type located struct {
		line []byte
		at   int64
	}
	var lines []located
	for offset := 0; offset < len(data); {
		length := bytes.IndexByte(data[offset:], '\n')
		if length < 0 {
			length = len(data) - offset // cut by the cursor; not a whole line
		}
		if offset > 0 || start == 0 { // the first line of a window may be cut
			lines = append(lines, located{data[offset : offset+length], start + int64(offset)})
		}
		offset += length + 1
	}
	next = start
	if len(lines) > 0 {
		next = lines[0].at
	}
	entries = []json.RawMessage{}
	for i := len(lines) - 1; i >= 0 && len(entries) < limit; i-- {
		if json.Valid(lines[i].line) {
			entries = append(entries, json.RawMessage(lines[i].line))
			next = lines[i].at
		}
	}
	slices.Reverse(entries)
	return entries, next, nil
}

var errAuditCursor = errors.New("audit cursor is beyond the end of the log")

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }
