package collabsync

import (
	"errors"
	"path/filepath"
	"reflect"
)

// A distinct provider is an authorization boundary: older directory delivery
// and watcher consumers reject/omit it instead of dropping a vault precondition
// encoded in a new JSON field that those consumers would ignore.
const (
	ObsidianVaultFilesProvider         = "obsidian_vault_files"
	ObsidianVaultFilesEvidenceRevision = "obsidian-vault-files/v1"
)

func ObsidianVaultFilesCapabilities() Capabilities {
	caps := LocalMarkdownCapabilities()
	caps.Provider, caps.EvidenceRevision = ObsidianVaultFilesProvider, ObsidianVaultFilesEvidenceRevision
	for kind, resource := range caps.Resources {
		resource.Features[FeatureWatchers] = Capability{Support: SupportUnsupported, Reason: "configured vault bindings require explicit reconciliation; event watching is not enabled"}
		caps.Resources[kind] = resource
	}
	return caps
}

func ObsidianVaultFilesMapping() MappingProfile {
	mapping := LocalMarkdownMapping()
	mapping.Version = ObsidianVaultFilesEvidenceRevision
	return mapping
}

func markdownFileCapabilities(provider string) (Capabilities, MappingProfile, error) {
	switch provider {
	case LocalMarkdownProvider:
		return LocalMarkdownCapabilities(), LocalMarkdownMapping(), nil
	case ObsidianVaultFilesProvider:
		return ObsidianVaultFilesCapabilities(), ObsidianVaultFilesMapping(), nil
	default:
		return Capabilities{}, MappingProfile{}, errors.New("configured Markdown provider is unsupported")
	}
}

// configuredMarkdownContract validates the complete durable envelope without
// opening its destination. Provider, mapping and evidence are checked together;
// there is no inferred vault mode or fallback for unknown provider identities.
func configuredMarkdownContract(binding CapabilityBinding) (Binding, Capabilities, error) {
	caps, mapping, err := markdownFileCapabilities(binding.Provider)
	if err != nil {
		return Binding{}, Capabilities{}, err
	}
	if binding.Capability != CollaborationCapability || binding.Credential.Reference != "" || binding.Credential.Profile != binding.Profile || validateCapabilityBinding(binding) != nil || !validProofDigest(binding.ContractDigest) {
		return Binding{}, Capabilities{}, errors.New("configured Markdown binding identity or credential is invalid")
	}
	for _, identity := range []string{binding.ID, binding.Account, binding.Profile, binding.LocalProject} {
		if !validLocalMarkdownSetupIdentity(identity) {
			return Binding{}, Capabilities{}, errors.New("configured Markdown binding identity is invalid")
		}
	}
	var contract Binding
	if decodeBindingRemovalJSON(binding.Contract, &contract) != nil || ValidateBinding(contract) != nil || contract.Connection.Endpoint != "" {
		return Binding{}, Capabilities{}, errors.New("configured Markdown contract is not supported strict configuration")
	}
	runtime, err := runtimeBindingFromCapability(binding)
	if err != nil || !reflect.DeepEqual(contract, runtime.Binding) || binding.PushEnabled != (contract.Direction != DirectionPull) || binding.PullEnabled != (contract.Direction != DirectionPush) || binding.CapabilityRevision != caps.EvidenceRevision || !reflect.DeepEqual(contract.Mapping, mapping) {
		return Binding{}, Capabilities{}, errors.New("configured Markdown binding, mapping or capability evidence disagrees")
	}
	if !validLocalMarkdownSetupIdentity(contract.RemoteContainer) || !filepath.IsAbs(contract.RemoteContainer) || filepath.Clean(contract.RemoteContainer) != contract.RemoteContainer {
		return Binding{}, Capabilities{}, errors.New("configured Markdown container must be a clean absolute identity")
	}
	if binding.Provider == ObsidianVaultFilesProvider && filepath.Base(contract.RemoteContainer) != ObsidianManagedFolder {
		return Binding{}, Capabilities{}, errors.New("configured Obsidian container must be its dedicated vault namespace")
	}
	return contract, caps, nil
}

// NewConfiguredMarkdownAdapter reconstructs the explicit durable mode. Vault
// construction is read-only and checks the canonical vault/config/namespace;
// Push/Pull recheck those prerequisites immediately before filesystem writes.
func NewConfiguredMarkdownAdapter(binding CapabilityBinding) (*LocalMarkdownAdapter, error) {
	contract, _, err := configuredMarkdownContract(binding)
	if err != nil {
		return nil, err
	}
	if binding.Provider == LocalMarkdownProvider {
		return NewLocalMarkdownAdapter(contract.RemoteContainer)
	}
	adapter, err := NewObsidianVaultAdapter(filepath.Dir(contract.RemoteContainer))
	if err != nil {
		return nil, errors.New("configured Obsidian vault scope is no longer valid")
	}
	if adapter.Root() != contract.RemoteContainer {
		return nil, errors.New("configured Obsidian container does not match its exact canonical vault namespace")
	}
	adapter.provider = ObsidianVaultFilesProvider
	return adapter, nil
}

func (a *LocalMarkdownAdapter) markdownProvider() string {
	if a != nil && a.provider != "" {
		return a.provider
	}
	return LocalMarkdownProvider
}
