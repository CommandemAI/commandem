package provider

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

const PortableSchema = "commandem.provider-profiles/v1"

// PortableCredential carries only the local lookup instruction. Secret values
// are never part of a profile bundle.
type PortableCredential struct {
	Kind      string `json:"kind"`
	Reference string `json:"reference"`
}

type PortableProfile struct {
	Name         string              `json:"name"`
	Family       string              `json:"family"`
	BaseURL      string              `json:"base_url"`
	Credential   *PortableCredential `json:"credential,omitempty"`
	Headers      map[string]string   `json:"headers,omitempty"`
	Models       []string            `json:"models,omitempty"`
	DefaultModel string              `json:"default_model,omitempty"`
	Capabilities Capabilities        `json:"capabilities"`
}

type PortableBundle struct {
	Schema   string            `json:"schema"`
	Profiles []PortableProfile `json:"profiles"`
}

type ImportDiagnostic struct {
	Profile    string `json:"profile"`
	Credential string `json:"credential"`
	Detail     string `json:"detail"`
}

type ImportResult struct {
	Imported    int                `json:"imported"`
	Diagnostics []ImportDiagnostic `json:"diagnostics"`
}

// AgentProfileName recognizes the first-class api:<profile> agent ID without
// lowercasing the case-sensitive stored profile name.
func AgentProfileName(agent string) (string, bool) {
	agent = strings.TrimSpace(agent)
	if len(agent) <= 4 || !strings.EqualFold(agent[:4], "api:") {
		return "", false
	}
	name := agent[4:]
	return name, profileName.MatchString(name)
}

func portableCredential(ref string) *PortableCredential {
	if ref == "" {
		return nil
	}
	if strings.HasPrefix(ref, "keychain:") {
		return &PortableCredential{Kind: "keychain", Reference: strings.TrimSpace(strings.TrimPrefix(ref, "keychain:"))}
	}
	return &PortableCredential{Kind: "environment", Reference: ref}
}

func portableProfile(p Profile) PortableProfile {
	return PortableProfile{Name: p.Name, Family: p.Family, BaseURL: p.BaseURL,
		Credential: portableCredential(p.CredentialRef), Headers: p.Headers,
		Models: p.Models, DefaultModel: p.DefaultModel, Capabilities: p.Capabilities}
}

// Export returns a deterministic, secret-free bundle. Credential lookup names
// are retained because they are the portable configuration; values are never
// read while exporting.
func Export(names []string) (PortableBundle, error) {
	profiles, err := List()
	if err != nil {
		return PortableBundle{}, err
	}
	wanted := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			return PortableBundle{}, errors.New("provider export profile name is empty")
		}
		wanted[name] = true
	}
	bundle := PortableBundle{Schema: PortableSchema, Profiles: []PortableProfile{}}
	for _, p := range profiles {
		if len(wanted) == 0 || wanted[p.Name] {
			bundle.Profiles = append(bundle.Profiles, portableProfile(p))
			delete(wanted, p.Name)
		}
	}
	if len(wanted) > 0 {
		missing := make([]string, 0, len(wanted))
		for name := range wanted {
			missing = append(missing, name)
		}
		sort.Strings(missing)
		return PortableBundle{}, fmt.Errorf("provider profile %q not found", strings.Join(missing, ", "))
	}
	return bundle, nil
}

func importedProfile(p PortableProfile) (Profile, error) {
	result := Profile{Name: p.Name, Family: p.Family, BaseURL: p.BaseURL,
		Headers: p.Headers, Models: p.Models, DefaultModel: p.DefaultModel, Capabilities: p.Capabilities}
	if p.Credential != nil {
		ref := strings.TrimSpace(p.Credential.Reference)
		switch p.Credential.Kind {
		case "environment":
			result.CredentialRef = ref
		case "keychain":
			result.CredentialRef = "keychain:" + ref
		default:
			return Profile{}, fmt.Errorf("profile %q has unsupported credential kind %q", p.Name, p.Credential.Kind)
		}
	}
	if err := result.Validate(); err != nil {
		return Profile{}, fmt.Errorf("profile %q: %w", p.Name, err)
	}
	return result, nil
}

func credentialDiagnostic(p Profile) ImportDiagnostic {
	d := ImportDiagnostic{Profile: p.Name}
	if p.CredentialRef == "" {
		d.Credential = "not-configured"
		d.Detail = "profile does not require a credential reference"
		return d
	}
	if _, err := Credential(p); err == nil {
		d.Credential = "available"
		d.Detail = "credential reference resolves on this machine"
		return d
	}
	d.Credential = "missing"
	if strings.HasPrefix(p.CredentialRef, "keychain:") {
		d.Detail = fmt.Sprintf("Keychain item %q is unavailable on this machine; existing items were not modified", strings.TrimPrefix(p.CredentialRef, "keychain:"))
	} else {
		d.Detail = fmt.Sprintf("environment variable %q is unset or empty on this machine", p.CredentialRef)
	}
	return d
}

// Import validates the complete bundle, then upserts it under one store lock.
// An omitted credential reference preserves an existing local reference so a
// redacted/unauthenticated bundle cannot erase working credentials.
func Import(bundle PortableBundle) (ImportResult, error) {
	if bundle.Schema != PortableSchema {
		return ImportResult{}, fmt.Errorf("unsupported provider bundle schema %q", bundle.Schema)
	}
	incoming := make([]Profile, 0, len(bundle.Profiles))
	hasCredential := make(map[string]bool, len(bundle.Profiles))
	seen := make(map[string]bool, len(bundle.Profiles))
	for _, portable := range bundle.Profiles {
		if seen[portable.Name] {
			return ImportResult{}, fmt.Errorf("duplicate profile %q in provider bundle", portable.Name)
		}
		seen[portable.Name] = true
		p, err := importedProfile(portable)
		if err != nil {
			return ImportResult{}, err
		}
		incoming = append(incoming, p)
		hasCredential[p.Name] = portable.Credential != nil
	}
	if err := mutate(func(existing []Profile) ([]Profile, error) {
		positions := make(map[string]int, len(existing))
		for i, p := range existing {
			positions[p.Name] = i
		}
		for _, p := range incoming {
			if i, ok := positions[p.Name]; ok {
				if !hasCredential[p.Name] {
					p.CredentialRef = existing[i].CredentialRef
				}
				existing[i] = p
				continue
			}
			positions[p.Name] = len(existing)
			existing = append(existing, p)
		}
		return existing, nil
	}); err != nil {
		return ImportResult{}, err
	}
	result := ImportResult{Imported: len(incoming), Diagnostics: make([]ImportDiagnostic, 0, len(incoming))}
	for _, p := range incoming {
		stored, err := Get(p.Name)
		if err != nil {
			return ImportResult{}, err
		}
		result.Diagnostics = append(result.Diagnostics, credentialDiagnostic(stored))
	}
	return result, nil
}
