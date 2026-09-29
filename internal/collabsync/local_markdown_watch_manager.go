package collabsync

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	basestore "github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	localMarkdownWatchHealthSchemaVersion = 1
	localMarkdownWatchManagerInterval     = 5 * time.Second
	localMarkdownWatchHeartbeatInterval   = 15 * time.Second
	localMarkdownWatchStaleAfter          = 45 * time.Second
)

type LocalMarkdownWatchState string

const (
	LocalMarkdownWatchRunning  LocalMarkdownWatchState = "running"
	LocalMarkdownWatchDegraded LocalMarkdownWatchState = "degraded"
	LocalMarkdownWatchStopped  LocalMarkdownWatchState = "stopped"
)

// LocalMarkdownWatchHealth is a deliberately content-free lifecycle record.
// BindingID is the already-public durable binding identity; paths, accounts,
// Profiles, artifact counts, and filesystem errors never enter this file.
type LocalMarkdownWatchHealth struct {
	BindingID            string                  `json:"binding_id"`
	State                LocalMarkdownWatchState `json:"state"`
	LastReconciliationAt string                  `json:"last_reconciliation_at,omitempty"`
	FailureCode          string                  `json:"failure_code,omitempty"`
	UpdatedAt            string                  `json:"updated_at"`
}

type localMarkdownWatchHealthFile struct {
	SchemaVersion int                        `json:"schema_version"`
	Records       []LocalMarkdownWatchHealth `json:"records"`
}

// LocalMarkdownWatchHealthStore is separate from OperationsStore so watcher
// heartbeats cannot contend with or rewrite content-bearing collaboration
// state. Writes remain atomic, mode 0600, and cross-process serialized.
type LocalMarkdownWatchHealthStore struct {
	path string
	mu   sync.Mutex
}

func DefaultLocalMarkdownWatchHealthStore() *LocalMarkdownWatchHealthStore {
	return NewLocalMarkdownWatchHealthStore(support.Path("collaboration-watch-health.json"))
}

func NewLocalMarkdownWatchHealthStore(path string) *LocalMarkdownWatchHealthStore {
	return &LocalMarkdownWatchHealthStore{path: strings.TrimSpace(path)}
}

func (s *LocalMarkdownWatchHealthStore) Load() (map[string]LocalMarkdownWatchHealth, error) {
	if s == nil || s.path == "" {
		return nil, errors.New("Local Markdown watcher health path is required")
	}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]LocalMarkdownWatchHealth{}, nil
	}
	if err != nil {
		return nil, errors.New("read Local Markdown watcher health")
	}
	var state localMarkdownWatchHealthFile
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, errors.New("decode Local Markdown watcher health")
	}
	if state.SchemaVersion != localMarkdownWatchHealthSchemaVersion {
		return nil, errors.New("unsupported Local Markdown watcher health schema")
	}
	result := make(map[string]LocalMarkdownWatchHealth, len(state.Records))
	for _, record := range state.Records {
		if err := validateLocalMarkdownWatchHealth(record); err != nil {
			return nil, err
		}
		if _, duplicate := result[record.BindingID]; duplicate {
			return nil, errors.New("duplicate Local Markdown watcher health binding")
		}
		result[record.BindingID] = record
	}
	return result, nil
}

func (s *LocalMarkdownWatchHealthStore) Put(record LocalMarkdownWatchHealth) error {
	if err := validateLocalMarkdownWatchHealth(record); err != nil {
		return err
	}
	return s.update(func(records map[string]LocalMarkdownWatchHealth) {
		records[record.BindingID] = record
	})
}

func (s *LocalMarkdownWatchHealthStore) Remove(bindingID string) error {
	bindingID = strings.TrimSpace(bindingID)
	if bindingID == "" {
		return errors.New("Local Markdown watcher binding id is required")
	}
	return s.update(func(records map[string]LocalMarkdownWatchHealth) {
		delete(records, bindingID)
	})
}

func (s *LocalMarkdownWatchHealthStore) mutate(bindingID string, change func(LocalMarkdownWatchHealth, bool) (LocalMarkdownWatchHealth, bool)) error {
	bindingID = strings.TrimSpace(bindingID)
	if bindingID == "" {
		return errors.New("Local Markdown watcher binding id is required")
	}
	return s.update(func(records map[string]LocalMarkdownWatchHealth) {
		current, found := records[bindingID]
		next, save := change(current, found)
		if save {
			records[bindingID] = next
		}
	})
}

func (s *LocalMarkdownWatchHealthStore) update(change func(map[string]LocalMarkdownWatchHealth)) error {
	if s == nil || s.path == "" {
		return errors.New("Local Markdown watcher health path is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := basestore.Lock(s.path)
	if err != nil {
		return err
	}
	defer release()
	records, err := s.Load()
	if err != nil {
		return err
	}
	change(records)
	ordered := make([]LocalMarkdownWatchHealth, 0, len(records))
	for _, record := range records {
		if err := validateLocalMarkdownWatchHealth(record); err != nil {
			return err
		}
		ordered = append(ordered, record)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].BindingID < ordered[j].BindingID })
	raw, err := json.Marshal(localMarkdownWatchHealthFile{SchemaVersion: localMarkdownWatchHealthSchemaVersion, Records: ordered})
	if err != nil {
		return errors.New("encode Local Markdown watcher health")
	}
	return basestore.WriteAtomic(s.path, append(raw, '\n'), 0o600)
}

func validateLocalMarkdownWatchHealth(record LocalMarkdownWatchHealth) error {
	if strings.TrimSpace(record.BindingID) == "" || strings.TrimSpace(record.UpdatedAt) == "" {
		return errors.New("Local Markdown watcher health identity and update time are required")
	}
	if _, err := time.Parse(time.RFC3339Nano, record.UpdatedAt); err != nil {
		return errors.New("Local Markdown watcher health update time is invalid")
	}
	if record.LastReconciliationAt != "" {
		if _, err := time.Parse(time.RFC3339Nano, record.LastReconciliationAt); err != nil {
			return errors.New("Local Markdown watcher reconciliation time is invalid")
		}
	}
	switch record.State {
	case LocalMarkdownWatchRunning, LocalMarkdownWatchDegraded, LocalMarkdownWatchStopped:
	default:
		return errors.New("Local Markdown watcher health state is invalid")
	}
	switch record.FailureCode {
	case "", "watch_start_failed", "watch_failed", "watch_rearm_failed", "pull_failed", "watcher_stale":
	default:
		return errors.New("Local Markdown watcher failure code is invalid")
	}
	if record.State == LocalMarkdownWatchDegraded && record.FailureCode == "" {
		return errors.New("degraded Local Markdown watcher health requires a failure code")
	}
	if record.State != LocalMarkdownWatchDegraded && record.FailureCode != "" {
		return errors.New("non-degraded Local Markdown watcher health cannot retain a failure code")
	}
	return nil
}

type localMarkdownWatchCloser interface{ Close() }

type managedLocalMarkdownWatch struct {
	fingerprint string
	watcher     localMarkdownWatchCloser
}

type localMarkdownWatchStarter func(context.Context, *OperationsStore, string, *LocalMarkdownAdapter, func(LocalMarkdownWatchEvidence)) (localMarkdownWatchCloser, error)

// LocalMarkdownWatchManager is the one durable owner used by commandem daemon.
// Reconciliation is idempotent: an unchanged binding retains its existing
// watcher, while path/account/Profile/contract changes close it before a new
// watcher starts. A removed or push-only binding stops immediately.
type LocalMarkdownWatchManager struct {
	store    *OperationsStore
	health   *LocalMarkdownWatchHealthStore
	active   map[string]managedLocalMarkdownWatch
	start    localMarkdownWatchStarter
	interval time.Duration
}

func NewLocalMarkdownWatchManager(store *OperationsStore, health *LocalMarkdownWatchHealthStore) *LocalMarkdownWatchManager {
	return &LocalMarkdownWatchManager{
		store: store, health: health, active: map[string]managedLocalMarkdownWatch{},
		interval: localMarkdownWatchManagerInterval,
		start: func(ctx context.Context, store *OperationsStore, bindingID string, adapter *LocalMarkdownAdapter, callback func(LocalMarkdownWatchEvidence)) (localMarkdownWatchCloser, error) {
			return StartLocalMarkdownWatcher(ctx, store, bindingID, adapter, callback)
		},
	}
}

func (m *LocalMarkdownWatchManager) Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	defer m.closeAll()
	_ = m.reconcile(ctx)
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			// A malformed or temporarily unavailable state store must not take
			// down the daemon's scheduler. Keep current watches and retry.
			_ = m.reconcile(ctx)
		}
	}
}

func (m *LocalMarkdownWatchManager) reconcile(ctx context.Context) error {
	if m == nil || m.store == nil || m.health == nil {
		return errors.New("Local Markdown watcher manager requires operations and health stores")
	}
	state, _, err := InspectOperationsState(m.store)
	if err != nil {
		return err
	}
	desired := map[string]CapabilityBinding{}
	for _, binding := range state.CapabilityBindings {
		if binding.Capability == CollaborationCapability && binding.Provider == LocalMarkdownProvider && binding.PullEnabled {
			desired[binding.ID] = binding
		}
	}
	for id, current := range m.active {
		binding, wanted := desired[id]
		if wanted && current.fingerprint == localMarkdownWatchBindingFingerprint(binding) {
			m.heartbeat(id)
			continue
		}
		current.watcher.Close()
		delete(m.active, id)
		if !wanted {
			if err := m.health.Remove(id); err != nil {
				return err
			}
		}
	}
	for id, binding := range desired {
		if _, running := m.active[id]; running {
			continue
		}
		adapter, err := NewLocalMarkdownAdapter(binding.RemoteContainer)
		if err != nil {
			if putErr := m.putFailure(id, "watch_start_failed"); putErr != nil {
				return putErr
			}
			continue
		}
		callback := func(evidence LocalMarkdownWatchEvidence) {
			_ = m.recordEvidence(id, evidence)
		}
		watcher, err := m.start(ctx, m.store, id, adapter, callback)
		if err != nil {
			if putErr := m.putFailure(id, "watch_start_failed"); putErr != nil {
				return putErr
			}
			continue
		}
		m.active[id] = managedLocalMarkdownWatch{fingerprint: localMarkdownWatchBindingFingerprint(binding), watcher: watcher}
	}
	return nil
}

func (m *LocalMarkdownWatchManager) heartbeat(bindingID string) {
	_ = m.health.mutate(bindingID, func(record LocalMarkdownWatchHealth, found bool) (LocalMarkdownWatchHealth, bool) {
		if !found || record.State != LocalMarkdownWatchRunning {
			return record, false
		}
		updated, err := time.Parse(time.RFC3339Nano, record.UpdatedAt)
		if err == nil && time.Since(updated) < localMarkdownWatchHeartbeatInterval {
			return record, false
		}
		record.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		return record, true
	})
}

func (m *LocalMarkdownWatchManager) putFailure(bindingID, code string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return m.health.mutate(bindingID, func(record LocalMarkdownWatchHealth, _ bool) (LocalMarkdownWatchHealth, bool) {
		record.BindingID, record.State, record.FailureCode, record.UpdatedAt = bindingID, LocalMarkdownWatchDegraded, code, now
		return record, true
	})
}

func (m *LocalMarkdownWatchManager) recordEvidence(bindingID string, evidence LocalMarkdownWatchEvidence) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return m.health.mutate(bindingID, func(record LocalMarkdownWatchHealth, _ bool) (LocalMarkdownWatchHealth, bool) {
		record.BindingID, record.State, record.FailureCode, record.UpdatedAt = bindingID, LocalMarkdownWatchRunning, "", now
		if evidence.Reconciliations > 0 {
			record.LastReconciliationAt = now
		}
		if evidence.FailureCode != "" {
			record.State, record.FailureCode = LocalMarkdownWatchDegraded, evidence.FailureCode
		}
		return record, true
	})
}

func (m *LocalMarkdownWatchManager) closeAll() {
	if m == nil {
		return
	}
	for id, current := range m.active {
		current.watcher.Close()
		now := time.Now().UTC().Format(time.RFC3339Nano)
		_ = m.health.mutate(id, func(record LocalMarkdownWatchHealth, _ bool) (LocalMarkdownWatchHealth, bool) {
			record.BindingID, record.State, record.FailureCode, record.UpdatedAt = id, LocalMarkdownWatchStopped, "", now
			return record, true
		})
		delete(m.active, id)
	}
}

func localMarkdownWatchBindingFingerprint(binding CapabilityBinding) string {
	return binding.ContractDigest + "\x00" + binding.CapabilityRevision + "\x00" + canonicalJSON(binding.Credential)
}
