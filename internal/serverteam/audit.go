package serverteam

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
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
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		file.Close()
		return nil, errors.New("audit log must be a private regular file")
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

// tail returns up to limit most recent well-formed entries, oldest first,
// reading at most the last mebibyte.
func (a *auditLog) tail(limit int) ([]json.RawMessage, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	info, err := a.file.Stat()
	if err != nil {
		return nil, err
	}
	start := max(0, info.Size()-auditTail)
	data, err := io.ReadAll(io.NewSectionReader(a.file, start, info.Size()-start))
	if err != nil {
		return nil, err
	}
	lines := store.SplitLines(data)
	if start > 0 && len(lines) > 0 {
		lines = lines[1:] // the first line may be cut
	}
	out := []json.RawMessage{}
	for _, line := range lines {
		if json.Valid(line) {
			out = append(out, json.RawMessage(line))
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }
