package writewindow

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxObservedLeases     = 4096
	maxObservedLeaseBytes = 64 << 10
)

// ActiveLeases observes current holds without acquiring locks or changing
// damaged records. A partial read returns the valid holds and an error.
func (s Store) ActiveLeases(now time.Time) ([]Lease, error) {
	if !filepath.IsAbs(s.dir) {
		return nil, errors.New("write window state directory is unavailable")
	}
	root, err := os.OpenRoot(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("write window state directory cannot be opened")
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return nil, errors.New("write window state directory cannot be read")
	}
	defer dir.Close()
	entries, err := dir.ReadDir(maxObservedLeases + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, errors.New("write window state directory cannot be read")
	}
	partial := len(entries) > maxObservedLeases
	if partial {
		entries = entries[:maxObservedLeases]
	}
	var active []Lease
	unreadable := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		lease, err := s.observeLease(root, name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			unreadable++
			continue
		}
		if lease.State == Held && (lease.ExpiresAt.IsZero() || now.Before(lease.ExpiresAt)) {
			active = append(active, lease)
		}
	}
	if partial || unreadable > 0 {
		return active, fmt.Errorf("write windows partially read: %d unreadable, scan limit reached=%t", unreadable, partial)
	}
	return active, nil
}

func (s Store) observeLease(root *os.Root, name string) (Lease, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return Lease{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxObservedLeaseBytes {
		return Lease{}, errors.New("invalid write window file")
	}
	file, err := root.Open(name)
	if err != nil {
		return Lease{}, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return Lease{}, errors.New("write window file changed during inspection")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxObservedLeaseBytes+1))
	if err != nil || len(data) > maxObservedLeaseBytes {
		return Lease{}, errors.New("write window file cannot be read within its limit")
	}
	var doc document
	if err := json.Unmarshal(data, &doc); err != nil {
		return Lease{}, err
	}
	path, err := s.path(doc.Project)
	if err != nil || filepath.Base(path) != name || doc.SchemaVersion > schemaVersion {
		return Lease{}, errors.New("invalid write window project key or schema")
	}
	if err := doc.validate(doc.Project); err != nil {
		return Lease{}, err
	}
	return doc.Lease, nil
}
