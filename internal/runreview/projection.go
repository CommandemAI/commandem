// Package runreview is the replaceable owner-acknowledgment projection.
// Durable owner acknowledgments await the accepted minimal journal (stage 2b). Production
// treats retained failures as unseen but invents no journal birth; legacy
// recency rules stay in place until the journal adapter supplies a cut-over.
// It creates no per-feature state file.
package runreview

import (
	"sync"
	"time"
)

// Acknowledgment is the semantic boundary the future event projection supplies.
// Actor/source describe an admitted owner action, not permission to start work.
type Acknowledgment struct {
	Kind   string
	At     time.Time
	Actor  string
	Source string
}
type Snapshot struct {
	// Birth is the first journal header timestamp. Zero means the journal has
	// never been written; it must not make the existing backlog sticky.
	Birth   time.Time
	Records map[string]Acknowledgment
}

// AfterBirth applies the new owner-review lifetime only to a known failure
// timestamp at or after the journal cut-over. Unknown timestamps retain the
// caller's legacy unknown-age behavior; no time is guessed.
func (s Snapshot) AfterBirth(ended time.Time) bool {
	return !s.Birth.IsZero() && !ended.IsZero() && !ended.Before(s.Birth)
}

func (s Snapshot) Reviewed(id string) bool {
	a := s.Records[id]
	return (a.Kind == "seen" || a.Kind == "dismissed") && a.Actor == "owner" && !a.At.IsZero()
}

type Backend interface{ Read() (Snapshot, error) }
type Unseen struct{}

func (Unseen) Read() (Snapshot, error) { return Snapshot{Records: map[string]Acknowledgment{}}, nil }

var backendState = struct {
	sync.RWMutex
	value Backend
}{value: Unseen{}}

func Read() (Snapshot, error) {
	backendState.RLock()
	b := backendState.value
	backendState.RUnlock()
	return b.Read()
}

// UseBackend installs the eventual event projection at process composition.
// Restore is for serial controls, never a refresh-time backend swap.
func UseBackend(b Backend) func() {
	if b == nil {
		b = Unseen{}
	}
	backendState.Lock()
	old := backendState.value
	backendState.value = b
	backendState.Unlock()
	return func() { backendState.Lock(); backendState.value = old; backendState.Unlock() }
}

// Memory is a test/provisional adapter. No CLI action claims process persistence.
type Memory struct {
	sync.RWMutex
	birth   time.Time
	records map[string]Acknowledgment
}

func (m *Memory) Read() (Snapshot, error) {
	m.RLock()
	defer m.RUnlock()
	s := Snapshot{Birth: m.birth, Records: map[string]Acknowledgment{}}
	for k, v := range m.records {
		s.Records[k] = v
	}
	return s, nil
}

// SetBirth supplies a cut-over in a test/provisional adapter. It never writes a
// persistence file and is not a CLI capability.
func (m *Memory) SetBirth(at time.Time) {
	m.Lock()
	defer m.Unlock()
	m.birth = at
}

func (m *Memory) Record(id string, a Acknowledgment) {
	m.Lock()
	defer m.Unlock()
	if m.records == nil {
		m.records = map[string]Acknowledgment{}
	}
	m.records[id] = a
}

// Failure is a reported cause and a bounded navigation target. File is relative
// to its already registered project; it never grants execution or edit authority.
type Failure struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Action  string `json:"action,omitempty"`
}

// FailureKinds is the shared additive wire vocabulary.
const (
	RunFailed      = "run-failed"
	ManifestSyntax = "manifest-syntax"
	Quota          = "quota"
	AgentMissing   = "agent-missing"
	CheckFailed    = "check-failed"
)

func FailureKinds() []string {
	return []string{RunFailed, ManifestSyntax, Quota, AgentMissing, CheckFailed}
}
