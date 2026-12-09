// Package missionevidence stores local proof artifacts for durable Mission IDs.
// Receipts and commit trailers can carry support-relative links to the artifacts.
package missionevidence

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	indexName     = "index.json"
	schemaVersion = 1
)

var (
	missionIDPattern = regexp.MustCompile(`^m-[0-9a-f]{8}$`)
	artifactPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

	// ErrNewerSchema indicates that this build cannot safely update the index.
	ErrNewerSchema = errors.New("Mission evidence index uses a newer schema")
	// ErrConflict indicates that an artifact name already identifies different bytes.
	ErrConflict = errors.New("Mission evidence link already identifies different bytes")
)

// Store uses one support directory for all Mission evidence. Its methods are
// safe for concurrent use by cooperating processes.
type Store struct {
	root string
}

// New returns a store rooted at the supplied absolute support directory.
func New(supportDir string) Store { return Store{root: supportDir} }

// Default returns a store rooted at the configured Commandem support directory.
func Default() Store { return New(support.Path()) }

type index struct {
	SchemaVersion int      `json:"schema_version"`
	Files         []string `json:"files"`
}

// Link builds a support-relative reference suitable for a receipt or commit
// message. Artifact names are portable lowercase basenames such as review-ab12.json.
// To require that the artifact exists, use Resolve.
func Link(missionID, name string) (string, error) {
	if !missionIDPattern.MatchString(missionID) {
		return "", fmt.Errorf("invalid Mission evidence ID %q, want m- followed by eight lowercase hex digits", missionID)
	}
	if !validArtifact(name) {
		return "", fmt.Errorf("invalid Mission evidence artifact name %q", name)
	}
	return path.Join("missions", missionID, "evidence", name), nil
}

func validArtifact(name string) bool {
	return artifactPattern.MatchString(name) && filepath.IsLocal(name) &&
		!strings.HasSuffix(name, ".") &&
		name != indexName && !strings.HasPrefix(name, indexName+".")
}

// Resolve returns the absolute path to an existing regular artifact under the
// store. A link can still resolve after the discovery index is quarantined.
func (s Store) Resolve(link string) (string, error) {
	parts := strings.Split(link, "/")
	if len(parts) != 4 {
		return "", fmt.Errorf("invalid Mission evidence link %q", link)
	}
	canonical, err := Link(parts[1], parts[3])
	if err != nil || link != canonical {
		return "", fmt.Errorf("invalid Mission evidence link %q", link)
	}
	dir, err := s.directory(parts[1], false)
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, parts[3])
	if err := privateFile(file); err != nil {
		return "", err
	}
	return file, nil
}

// Read returns the bytes identified by a link.
func (s Store) Read(link string) ([]byte, error) {
	file, err := s.Resolve(link)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(file)
}

// Write publishes an artifact and returns its link. A retry with the same name
// and bytes is idempotent. Use a distinct name to publish a different artifact.
func (s Store) Write(missionID, name string, data []byte) (string, error) {
	link, err := Link(missionID, name)
	if err != nil {
		return "", err
	}
	dir, err := s.directory(missionID, true)
	if err != nil {
		return "", err
	}
	indexPath := filepath.Join(dir, indexName)
	unlock, err := lockIndex(indexPath)
	if err != nil {
		return "", err
	}
	defer unlock()
	doc, err := readIndex(indexPath, true)
	if err != nil {
		return "", err
	}

	artifact := filepath.Join(dir, name)
	if err := putArtifact(artifact, data); err != nil {
		return "", err
	}
	if err := publishIndex(indexPath, doc, name); err != nil {
		return "", err
	}
	return link, nil
}

func publishIndex(indexPath string, doc index, name string) error {
	if !slices.Contains(doc.Files, name) {
		doc.Files = append(doc.Files, name)
		slices.Sort(doc.Files)
		payload, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		// Publish discovery after the artifact is durable. A failed index
		// write leaves the same bytes available for an idempotent retry.
		if err := store.WriteAtomic(indexPath, payload, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func putArtifact(artifact string, data []byte) error {
	prior, err := readPrivate(artifact)
	if errors.Is(err, os.ErrNotExist) {
		return store.WriteAtomic(artifact, data, 0o600)
	}
	if err != nil {
		return err
	}
	if !bytes.Equal(prior, data) {
		return fmt.Errorf("%w: %s", ErrConflict, filepath.Base(artifact))
	}
	return nil
}

// List returns the sorted links in a Mission's discovery index. A missing or
// successfully quarantined index has no entries.
func (s Store) List(missionID string) ([]string, error) {
	if !missionIDPattern.MatchString(missionID) {
		return nil, fmt.Errorf("invalid Mission evidence ID %q", missionID)
	}
	dir, err := s.directory(missionID, false)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	indexPath := filepath.Join(dir, indexName)
	unlock, err := lockIndex(indexPath)
	if err != nil {
		return nil, err
	}
	defer unlock()
	doc, err := readIndex(indexPath, false)
	if err != nil {
		return nil, err
	}
	links := make([]string, 0, len(doc.Files))
	for _, name := range doc.Files {
		link, _ := Link(missionID, name) // The index reader validated every name.
		links = append(links, link)
	}
	slices.Sort(links)
	return links, nil
}

func readIndex(file string, writing bool) (index, error) {
	empty := index{SchemaVersion: schemaVersion}
	data, err := readPrivate(file)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return index{}, err
	}
	var header struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return quarantineIndex(file, empty, err)
	}
	newer := header.SchemaVersion > schemaVersion
	if newer && writing {
		return index{}, fmt.Errorf("%w: version %d exceeds %d", ErrNewerSchema, header.SchemaVersion, schemaVersion)
	}
	var doc index
	err = json.Unmarshal(data, &doc)
	if err == nil {
		err = validateIndex(doc)
	}
	if err == nil {
		return doc, nil
	}
	if newer {
		return index{}, fmt.Errorf("%w: version %d: %v", ErrNewerSchema, header.SchemaVersion, err)
	}
	return quarantineIndex(file, empty, err)
}

func validateIndex(doc index) error {
	if doc.SchemaVersion < 1 {
		return errors.New("missing or invalid schema_version")
	}
	seen := make(map[string]bool, len(doc.Files))
	for _, name := range doc.Files {
		if !validArtifact(name) || seen[name] {
			return errors.New("invalid or duplicate artifact name")
		}
		seen[name] = true
	}
	return nil
}

func quarantineIndex(file string, empty index, cause error) (index, error) {
	saved, err := store.QuarantineCorrupt(file)
	if err != nil {
		return index{}, fmt.Errorf("corrupt Mission evidence index (%v): %w", cause, err)
	}
	log.Warnf("missionevidence: corrupt index %s quarantined to %s: %v", file, saved, cause)
	return empty, nil
}

// LstatMission checks the Mission directory before an outside-sandbox verb
// writes into it. A missing directory is allowed, because Write creates it.
// A symlink, a non-directory, or a directory writable by group or other is refused.
func (s Store) LstatMission(missionID string) error {
	if !missionIDPattern.MatchString(missionID) {
		return fmt.Errorf("invalid Mission evidence ID %q, want m- followed by eight lowercase hex digits", missionID)
	}
	if !filepath.IsAbs(s.root) {
		return errors.New("Mission evidence needs an absolute support directory")
	}
	dir := filepath.Join(filepath.Clean(s.root), "missions", missionID)
	fi, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() || excessivePermissions(fi.Mode(), 0o022) {
		return fmt.Errorf("unsafe Mission evidence directory %s: expected a real directory writable only by its owner", dir)
	}
	return nil
}

func (s Store) directory(missionID string, create bool) (string, error) {
	if !filepath.IsAbs(s.root) {
		return "", errors.New("Mission evidence needs an absolute support directory")
	}
	dir := filepath.Clean(s.root)
	if create {
		evidence := filepath.Join(dir, "missions", missionID, "evidence")
		if err := support.GuardTestWrite(evidence); err != nil {
			return "", err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	if err := requireDirectory(dir); err != nil {
		return "", err
	}
	for _, part := range []string{"missions", missionID, "evidence"} {
		dir = filepath.Join(dir, part)
		if create {
			if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
		}
		if err := requireDirectory(dir); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func requireDirectory(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.IsDir() || excessivePermissions(fi.Mode(), 0o022) {
		return fmt.Errorf("unsafe Mission evidence directory %s: expected a real directory writable only by its owner", path)
	}
	return nil
}

func privateFile(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() || excessivePermissions(fi.Mode(), 0o077) {
		return fmt.Errorf("unsafe Mission evidence file %s: expected a private regular file", path)
	}
	return nil
}

// On Windows, Go reports synthetic mode bits. Privacy there follows the
// ACL inherited from the support directory.
func excessivePermissions(mode os.FileMode, mask os.FileMode) bool {
	return runtime.GOOS != "windows" && mode.Perm()&mask != 0
}

func readPrivate(path string) ([]byte, error) {
	if err := privateFile(path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func lockIndex(file string) (func(), error) {
	lockPath := file + ".lck"
	if err := support.GuardTestWrite(lockPath); err != nil {
		return nil, err
	}
	if err := privateFile(lockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := filelock.Lock(lock); err != nil {
		lock.Close()
		return nil, fmt.Errorf("lock Mission evidence index %s: %w", file, err)
	}
	return func() {
		_ = filelock.Unlock(lock)
		_ = lock.Close()
	}, nil
}
