package agentattribution

import (
	"bytes"
	"context"
	"crypto/rand"
	"path/filepath"
	"sync"
)

// FileStore is a request-local collection of fixed, explicitly selected settings
// leaves. It never discovers settings, creates directories, or probes providers.
// Close expires its private location and preimage capabilities.
type FileStore struct {
	mu        sync.Mutex
	locations map[LocationID]*fileLocation
	snapshots map[SnapshotToken]fileSnapshot
	closed    bool
	// Package-private deterministic fault/barrier seam; nil in production.
	testHook func(string) error
}
type fileLocation struct {
	agent    Agent
	scope    Scope
	name     string
	platform *platformLocation
}
type fileIdentity struct {
	dev, ino uint64
	mode     uint32
	uid      uint32
	links    uint64
	size     int64
	modified int64
}
type fileImage struct {
	present  bool
	identity fileIdentity
	document []byte
}
type fileSnapshot struct {
	location LocationID
	image    fileImage
}

func fixedSettingsName(a Agent, scope Scope) (string, bool) {
	switch {
	case a == Claude && (scope == User || scope == Project):
		return "settings.json", true
	case a == Claude && scope == ProjectLocal:
		return "settings.local.json", true
	case a == Copilot && scope == User:
		return "settings.json", true
	default:
		return "", false
	}
}
func NewFileStore(targets []SettingsTarget) (*FileStore, error) {
	if len(targets) > 6 {
		return nil, SafeError{LimitExceeded}
	}
	// Validate every selection before opening anything: unsupported selections
	// must not accidentally inspect an earlier supported provider.
	seen := make(map[[2]string]bool)
	for _, t := range targets {
		_, ok := fixedSettingsName(t.Agent, t.Scope)
		k := [2]string{string(t.Agent), string(t.Scope)}
		if !ok {
			return nil, SafeError{ScopeUnsupported}
		}
		if seen[k] || !filepath.IsAbs(t.Directory) || filepath.Clean(t.Directory) != t.Directory {
			return nil, SafeError{UnsafePath}
		}
		seen[k] = true
	}
	s := &FileStore{locations: make(map[LocationID]*fileLocation), snapshots: make(map[SnapshotToken]fileSnapshot)}
	for _, t := range targets {
		p, e := openPlatformLocation(t.Directory)
		if e != nil {
			s.Close()
			return nil, e
		}
		var id LocationID
		if _, e = rand.Read(id.nonce[:]); e != nil {
			p.close()
			s.Close()
			return nil, SafeError{IORefused}
		}
		name, _ := fixedSettingsName(t.Agent, t.Scope)
		s.locations[id] = &fileLocation{agent: t.Agent, scope: t.Scope, name: name, platform: p}
	}
	return s, nil
}
func (s *FileStore) Location(a Agent, scope Scope) (LocationID, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return LocationID{}, false
	}
	for id, l := range s.locations {
		if l.agent == a && l.scope == scope {
			return id, true
		}
	}
	return LocationID{}, false
}
func (s *FileStore) Read(ctx context.Context, id LocationID, limits ReadLimits) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return Snapshot{}, SafeError{Cancelled}
	}
	if s.closed {
		return Snapshot{}, SafeError{IORefused}
	}
	l, ok := s.locations[id]
	if !ok {
		return Snapshot{}, SafeError{UnsafePath}
	}
	if limits.MaxBytes <= 0 || limits.MaxBytes > MaxSettingsBytes || limits.MaxDepth <= 0 || limits.MaxDepth > MaxSettingsDepth {
		return Snapshot{}, SafeError{LimitExceeded}
	}
	if len(s.snapshots) >= 64 {
		return Snapshot{}, SafeError{LimitExceeded}
	}
	image, e := l.platform.read(ctx, l.name, limits.MaxBytes)
	if e != nil {
		return Snapshot{}, e
	}
	var token SnapshotToken
	if _, e = rand.Read(token.nonce[:]); e != nil {
		return Snapshot{}, SafeError{IORefused}
	}
	state := FileMissing
	if image.present {
		state = FilePresent
	}
	// The caller's document and the immutable preimage never share backing bytes.
	s.snapshots[token] = fileSnapshot{location: id, image: cloneImage(image)}
	return Snapshot{location: id, token: token, state: state, document: bytes.Clone(image.document)}, nil
}
func cloneImage(i fileImage) fileImage { i.document = bytes.Clone(i.document); return i }
func sameImage(a, b fileImage) bool {
	return a.present == b.present && a.identity == b.identity && bytes.Equal(a.document, b.document)
}
func (s *FileStore) Commit(ctx context.Context, p EditPlan) (ApplyOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	refuse := func(r Reason) (ApplyOutcome, error) {
		return ApplyOutcome{State: Refused, ChangedKeys: []string{}, Reason: r}, SafeError{r}
	}
	if ctx.Err() != nil {
		return refuse(Cancelled)
	}
	if s.closed {
		return refuse(IORefused)
	}
	l, ok := s.locations[p.location]
	if !ok {
		return refuse(UnsafePath)
	}
	pre, ok := s.snapshots[p.preimage]
	if !ok || pre.location != p.location || p.agent != l.agent || p.scope != l.scope || p.agent != Claude || p.contractID != ClaudeContract || p.reason != NoReason {
		return refuse(ApplyNotSupported)
	}
	if p.disposition != WouldChange && p.disposition != AlreadyDisabled {
		return refuse(ApplyNotSupported)
	}
	if len(p.replacement) > int(MaxSettingsBytes) {
		return refuse(LimitExceeded)
	}
	seen := map[LeafEdit]bool{}
	for _, edit := range p.edits {
		if (edit != ClaudeCommitEmpty && edit != ClaudePREmpty) || seen[edit] {
			return refuse(ApplyNotSupported)
		}
		seen[edit] = true
	}
	if p.disposition == WouldChange && len(p.edits) == 0 {
		return refuse(ApplyNotSupported)
	}
	if e := validatePlanReplacement(pre.image.document, p); e != nil {
		return refuse(reasonOfPlan(e))
	}
	// The private plan is produced only by the pure domain service. The store
	// binds it to this exact request's immutable preimage and fixed target.
	return l.platform.commit(ctx, s, l, p, pre.image)
}
func (s *FileStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var failed bool
	for _, l := range s.locations {
		if l.platform.close() != nil {
			failed = true
		}
	}
	clear(s.locations)
	clear(s.snapshots)
	if failed {
		return SafeError{IORefused}
	}
	return nil
}

func reasonOfPlan(e error) Reason {
	if safe, ok := e.(SafeError); ok {
		return safe.Reason
	}
	return ApplyNotSupported
}
