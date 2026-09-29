package githublegacy

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
)

const (
	CapabilityRevision = "github-legacy-inventory-v1"
	ConflictPolicy     = "commandem_app_wins"
)

// ApplyOptions supplies references to the already-authorized GitHub account.
// It never contains a credential value.
type ApplyOptions struct {
	Connection planningsync.ConnectionRef     `json:"connection"`
	Credential collabsync.CredentialReference `json:"credential"`
}

// RemoteObjectState remains as a source-compatible name for callers of the
// migration package. The durable shape is now part of the common Planning
// binding so every review surface can display and digest the exact target.
type RemoteObjectState = planningsync.RemoteObjectRef

// LegacyState is the lossless migration payload. CurrentLocalRevision is the
// Mission fingerprint and therefore includes authored task markers as well as
// the Mission fields used by the shipped app-wins reconciler.
type LegacyState struct {
	SyncHash             string `json:"sync_hash,omitempty"`
	SyncedAt             string `json:"synced_at,omitempty"`
	CurrentLocalRevision string `json:"current_local_revision"`
	NeedsReconcile       bool   `json:"needs_reconcile"`
	ConflictPolicy       string `json:"conflict_policy"`
}

// StoredContract embeds the provider-neutral contract at top level so shared
// Planning readers can decode it while preserving GitHub's object identity and
// legacy reconciliation stamps as capability-owned extensions.
type StoredContract struct {
	planningsync.Binding
	Legacy LegacyState `json:"legacy"`
}

type ApplyReport struct {
	Created int `json:"created"`
	Reused  int `json:"reused"`
	Skipped int `json:"skipped"`
}

// ExistingBindings decodes the identity-bearing subset of GitHub Planning
// bindings already present in the shared Connections store. An opaque or
// inconsistent contract blocks migration: treating it as absent could create
// a second owner for the same Mission or Issue.
func ExistingBindings(bindings []collabsync.CapabilityBinding, project, repository string) ([]ExistingBinding, error) {
	var result []ExistingBinding
	for _, binding := range bindings {
		if binding.Capability != planningsync.RuntimeCapability || binding.Provider != Provider {
			continue
		}
		// A same-project binding in another repository is source drift; a
		// same-repository binding from another project can already own the Issue.
		// Unrelated GitHub bindings do not participate in this migration.
		if binding.LocalProject != project && binding.RemoteContainer != repository {
			continue
		}
		var contract StoredContract
		if err := json.Unmarshal(binding.Contract, &contract); err != nil {
			return nil, fmt.Errorf("existing GitHub planning binding %q has an unreadable contract", binding.ID)
		}
		if contract.ID != binding.ID || contract.Connection.Provider != binding.Provider || contract.Connection.Account != binding.Account || contract.Connection.Profile != binding.Profile || contract.LocalProject != binding.LocalProject || contract.RemoteContainer != binding.RemoteContainer {
			return nil, fmt.Errorf("existing GitHub planning binding %q has inconsistent envelope identity", binding.ID)
		}
		remote := contract.RemoteObject
		if remote == nil {
			return nil, fmt.Errorf("existing GitHub planning binding %q has no reviewable legacy object identity", binding.ID)
		}
		if remote.Source.Project != binding.LocalProject || remote.Source.Kind != planningsync.KindMission || strings.TrimSpace(remote.Source.ID) == "" || remote.RemoteKind != RemoteKindIssue || strings.TrimSpace(remote.RemoteID) == "" {
			return nil, fmt.Errorf("existing GitHub planning binding %q has no reviewable legacy object identity", binding.ID)
		}
		result = append(result, ExistingBinding{
			BindingID: binding.ID, Source: remote.Source, RemoteContainer: binding.RemoteContainer,
			RemoteKind: remote.RemoteKind, RemoteID: remote.RemoteID,
		})
	}
	return result, nil
}

// ApplyPlan atomically imports a reviewed legacy plan into the shared schema-v4
// operations store. It performs no GitHub calls. Exact replay is a no-op;
// binding drift and source/issue identity collisions fail the whole import.
func ApplyPlan(store *collabsync.OperationsStore, plan Plan, options ApplyOptions) (ApplyReport, error) {
	if store == nil {
		return ApplyReport{}, errors.New("shared Connections operations store is required")
	}
	if plan.Blocked {
		return ApplyReport{}, errors.New("blocked GitHub legacy migration plan cannot be applied")
	}
	if strings.TrimSpace(plan.Project) == "" || strings.TrimSpace(plan.RemoteContainer) == "" {
		return ApplyReport{}, errors.New("migration project and remote container are required")
	}
	options.Connection.Provider = strings.TrimSpace(options.Connection.Provider)
	if options.Connection.Provider != Provider {
		return ApplyReport{}, fmt.Errorf("GitHub legacy migration requires provider %q", Provider)
	}
	if strings.TrimSpace(options.Connection.Account) == "" || strings.TrimSpace(options.Connection.Profile) == "" {
		return ApplyReport{}, errors.New("GitHub account and Profile references are required")
	}
	if options.Credential.Profile != options.Connection.Profile {
		return ApplyReport{}, errors.New("credential Profile does not match GitHub connection Profile")
	}

	seeds := make([]Seed, 0, len(plan.Entries))
	skipped := 0
	for _, entry := range plan.Entries {
		switch entry.Disposition {
		case DispositionSkip:
			skipped++
			continue
		case DispositionCreate, DispositionReuse:
			if entry.Seed == nil {
				return ApplyReport{}, fmt.Errorf("migration entry %d has no seed", entry.MissionIndex)
			}
		case DispositionConflict:
			return ApplyReport{}, fmt.Errorf("migration entry %d remains conflicted", entry.MissionIndex)
		default:
			return ApplyReport{}, fmt.Errorf("migration entry %d has invalid disposition %q", entry.MissionIndex, entry.Disposition)
		}
		seed := *entry.Seed
		if err := validateSeed(plan, seed); err != nil {
			return ApplyReport{}, fmt.Errorf("migration entry %d: %w", entry.MissionIndex, err)
		}
		seeds = append(seeds, seed)
	}

	imported, err := store.ImportCapabilityBindingsExact(planningsync.RuntimeCapability, func(existing []collabsync.CapabilityBinding) ([]collabsync.CapabilityBinding, error) {
		bySource, byRemote, err := existingIdentities(existing, plan)
		if err != nil {
			return nil, err
		}
		proposed := make([]collabsync.CapabilityBinding, 0, len(seeds))
		for _, seed := range seeds {
			sourceKey := objectKey(seed.Source)
			remoteKey := remoteKey(seed.RemoteContainer, seed.RemoteKind, seed.RemoteID)
			if owner, ok := bySource[sourceKey]; ok && owner != seed.BindingID {
				return nil, fmt.Errorf("source %s is already owned by binding %q", seed.Source.ID, owner)
			}
			if owner, ok := byRemote[remoteKey]; ok && owner != seed.BindingID {
				return nil, fmt.Errorf("GitHub issue %s is already owned by binding %q", seed.RemoteID, owner)
			}
			binding, err := storedBinding(plan, seed, options)
			if err != nil {
				return nil, err
			}
			proposed = append(proposed, binding)
			bySource[sourceKey], byRemote[remoteKey] = seed.BindingID, seed.BindingID
		}
		return proposed, nil
	})
	if err != nil {
		return ApplyReport{}, err
	}
	return ApplyReport{Created: imported.Created, Reused: imported.Reused, Skipped: skipped}, nil
}

func validateSeed(plan Plan, seed Seed) error {
	if strings.TrimSpace(seed.BindingID) == "" || seed.Source.Project != plan.Project || seed.Source.Kind != planningsync.KindMission || strings.TrimSpace(seed.Source.ID) == "" {
		return errors.New("seed has invalid binding or Mission identity")
	}
	if seed.RemoteContainer != plan.RemoteContainer || seed.RemoteKind != RemoteKindIssue || strings.TrimSpace(seed.RemoteID) == "" {
		return errors.New("seed remote identity does not match the migration target")
	}
	if seed.MappingVersion != MappingVersion || strings.TrimSpace(seed.CurrentLocalRevision) == "" {
		return errors.New("seed mapping version and current local revision are required")
	}
	return nil
}

func storedBinding(plan Plan, seed Seed, options ApplyOptions) (collabsync.CapabilityBinding, error) {
	binding := planningsync.Binding{
		ID: seed.BindingID, Connection: options.Connection, LocalProject: plan.Project,
		RemoteContainer: plan.RemoteContainer, Direction: planningsync.DirectionBidirectional,
		Authority:    planningsync.AuthorityLocalPrimary,
		RemoteObject: &planningsync.RemoteObjectRef{Source: seed.Source, RemoteKind: seed.RemoteKind, RemoteID: seed.RemoteID},
		Mapping: planningsync.MappingProfile{Version: MappingVersion, Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindMission: {RemoteKind: RemoteKindIssue, ProjectionMode: planningsync.ProjectionObject},
		}},
	}
	if err := planningsync.ValidateBinding(binding); err != nil {
		return collabsync.CapabilityBinding{}, err
	}
	contract, err := json.Marshal(StoredContract{
		Binding: binding,
		Legacy:  LegacyState{SyncHash: seed.LegacySyncHash, SyncedAt: seed.LegacySyncedAt, CurrentLocalRevision: seed.CurrentLocalRevision, NeedsReconcile: seed.NeedsReconcile, ConflictPolicy: ConflictPolicy},
	})
	if err != nil {
		return collabsync.CapabilityBinding{}, err
	}
	return collabsync.CapabilityBinding{
		ID: binding.ID, Capability: planningsync.RuntimeCapability, Provider: Provider,
		Account: options.Connection.Account, Profile: options.Connection.Profile,
		LocalProject: plan.Project, RemoteContainer: plan.RemoteContainer,
		Direction: string(binding.Direction), Authority: string(binding.Authority),
		PushEnabled: true, PullEnabled: true, MappingVersion: MappingVersion,
		CapabilityRevision: CapabilityRevision, Credential: options.Credential, Contract: contract,
	}, nil
}

func existingIdentities(bindings []collabsync.CapabilityBinding, plan Plan) (map[string]string, map[string]string, error) {
	bySource := make(map[string]string)
	byRemote := make(map[string]string)
	for _, binding := range bindings {
		if binding.Provider != Provider || binding.LocalProject != plan.Project && binding.RemoteContainer != plan.RemoteContainer {
			continue
		}
		var contract StoredContract
		if err := json.Unmarshal(binding.Contract, &contract); err != nil || contract.RemoteObject == nil || strings.TrimSpace(contract.RemoteObject.RemoteID) == "" {
			return nil, nil, fmt.Errorf("existing GitHub planning binding %q has no reviewable legacy object identity", binding.ID)
		}
		if contract.ID != binding.ID || contract.LocalProject != binding.LocalProject || contract.RemoteContainer != binding.RemoteContainer || contract.Connection.Provider != binding.Provider || contract.Connection.Account != binding.Account || contract.Connection.Profile != binding.Profile {
			return nil, nil, fmt.Errorf("existing GitHub planning binding %q has inconsistent envelope identity", binding.ID)
		}
		sKey := objectKey(contract.RemoteObject.Source)
		rKey := remoteKey(binding.RemoteContainer, contract.RemoteObject.RemoteKind, contract.RemoteObject.RemoteID)
		if owner, ok := bySource[sKey]; ok && owner != binding.ID {
			return nil, nil, fmt.Errorf("source identity collision between bindings %q and %q", owner, binding.ID)
		}
		if owner, ok := byRemote[rKey]; ok && owner != binding.ID {
			return nil, nil, fmt.Errorf("remote identity collision between bindings %q and %q", owner, binding.ID)
		}
		bySource[sKey], byRemote[rKey] = binding.ID, binding.ID
	}
	return bySource, byRemote, nil
}
