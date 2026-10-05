package collabsync

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"

	basestore "github.com/CommandemAI/commandem/internal/store"
)

// CreateCapabilityBinding creates only a binding and its empty checkpoint.
// The caller owns the capability-specific contract and approval checks; this
// seam never sends content or grants an outbound approval. Caller timestamps
// are refused, and a supplied contract digest must agree with the derived
// proof. Invalid UTF-8 is refused rather than changed by JSON encoding.
//
// An exact existing tuple (ignoring its store-owned timestamps) is reused
// without a write. A differing occupied capability/ID is never replaced. Only
// missing state or the current on-disk schema is accepted: this path neither
// migrates nor quarantines. After preflight the normal lock can create its
// support-state parent and .lck file, including on a later refusal.
func (s *OperationsStore) CreateCapabilityBinding(binding CapabilityBinding) (bool, error) {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return false, errors.New("collaboration operations store path is required")
	}
	if !binding.CreatedAt.IsZero() || !binding.UpdatedAt.IsZero() {
		return false, errors.New("capability binding timestamps must be assigned by the operations store")
	}
	binding = cloneCapabilityBinding(binding)
	for _, field := range []struct{ name, value string }{
		{"binding id", binding.ID}, {"capability", binding.Capability},
		{"provider", binding.Provider}, {"account", binding.Account},
		{"Profile", binding.Profile}, {"local project", binding.LocalProject},
		{"remote container", binding.RemoteContainer}, {"direction", binding.Direction},
		{"authority", binding.Authority}, {"mapping version", binding.MappingVersion},
		{"capability revision", binding.CapabilityRevision},
		{"credential Profile", binding.Credential.Profile}, {"credential reference", binding.Credential.Reference},
		{"contract digest", binding.ContractDigest},
	} {
		if !utf8.ValidString(field.value) {
			return false, fmt.Errorf("capability binding %s must contain valid UTF-8", field.name)
		}
	}
	if !utf8.Valid(binding.Contract) {
		return false, errors.New("capability binding contract must contain valid UTF-8")
	}
	if err := validateCapabilityBinding(binding); err != nil {
		return false, err
	}
	binding.ContractDigest = rawDigest(binding.Contract)
	if !validProofDigest(binding.ContractDigest) {
		return false, errors.New("capability binding contract digest could not be derived")
	}
	if err := s.checkCapabilityBindingCreateArtifacts(false); err != nil {
		return false, err
	}
	// Refuse invalid or incompatible state before creating even a lock file.
	// Atomic replacements mean this preflight observes one complete snapshot;
	// the second read below is the authoritative serialized check.
	if _, err := s.readCapabilityBindingCreateState(); err != nil {
		return false, err
	}
	release, err := basestore.Lock(s.path)
	if err != nil {
		return false, err
	}
	defer release()
	if err := s.checkCapabilityBindingCreateArtifacts(true); err != nil {
		return false, err
	}
	state, err := s.readCapabilityBindingCreateState()
	if err != nil {
		return false, err
	}
	if current, ok := capabilityBinding(state, binding.Capability, binding.ID); ok {
		if !sameImportedCapabilityBinding(current, binding) {
			return false, fmt.Errorf("capability binding %q already exists with different state", binding.ID)
		}
		return false, nil
	}
	if s.clock == nil {
		return false, errors.New("operations clock is required")
	}
	now := s.clock.Now().UTC()
	if now.IsZero() {
		return false, errors.New("operations clock returned zero time")
	}
	binding.CreatedAt, binding.UpdatedAt = now, now
	state.CapabilityBindings = append(state.CapabilityBindings, binding)
	state.Checkpoints = append(state.Checkpoints, BindingCheckpoint{
		BindingID: capabilityCheckpointID(binding.Capability, binding.ID), UpdatedAt: now,
	})
	canonicalizeOperationsState(&state)
	if err := ValidateOperationsState(state); err != nil {
		return false, err
	}
	if err := s.checkCapabilityBindingCreateArtifacts(true); err != nil {
		return false, err
	}
	if err := s.writeUnlocked(state); err != nil {
		return false, err
	}
	return true, nil
}

// The shared lock and atomic writer follow existing paths. Refuse nonregular
// artifacts before opening them. A regular .tmp can be a cooperating writer's
// transient file, so preflight allows it; once the exclusive lock is held, any
// leftover .tmp is stale or foreign and must not be truncated. These checks are
// not protection against hostile inode replacement between a check and open.
func (s *OperationsStore) checkCapabilityBindingCreateArtifacts(locked bool) error {
	for _, suffix := range []string{".lck", ".tmp"} {
		info, err := os.Lstat(s.path + suffix)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect collaboration operations %s artifact: %w", suffix, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("collaboration operations %s artifact must be a regular file or an absent file", suffix)
		}
		if locked && suffix == ".tmp" {
			return errors.New("collaboration operations temporary file already exists under the store lock; binding creation is refused")
		}
	}
	return nil
}

// readCapabilityBindingCreateState is intentionally independent of Load and
// update, whose compatibility paths may quarantine or migrate. Do not replace
// it with InspectOperationsState either: that inspector upgrades older schemas
// in memory, hiding whether a create would also persist a migration.
func (s *OperationsStore) readCapabilityBindingCreateState() (OperationsState, error) {
	info, err := os.Lstat(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return emptyOperationsState(), nil
	}
	if err != nil {
		return OperationsState{}, fmt.Errorf("inspect collaboration operations store: %w", err)
	}
	if !info.Mode().IsRegular() {
		return OperationsState{}, errors.New("collaboration operations store must be a regular file or an absent file")
	}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return emptyOperationsState(), nil
	}
	if err != nil {
		return OperationsState{}, fmt.Errorf("read collaboration operations store: %w", err)
	}
	if !utf8.Valid(raw) {
		return OperationsState{}, errors.New("collaboration operations store must contain valid UTF-8")
	}
	var state OperationsState
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&state); err != nil {
		return OperationsState{}, fmt.Errorf("invalid collaboration operations store JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return OperationsState{}, errors.New("collaboration operations store must contain exactly one JSON document")
	}
	if state.SchemaVersion != OperationsStoreSchemaVersion {
		return OperationsState{}, fmt.Errorf("capability binding creation requires operations schema v%d; found v%d; migration or replacement is refused", OperationsStoreSchemaVersion, state.SchemaVersion)
	}
	if err := ValidateOperationsState(state); err != nil {
		return OperationsState{}, fmt.Errorf("invalid collaboration operations store: %w", err)
	}
	return state, nil
}
