// Package privacy owns evidence-backed provider data-use posture.
package privacy

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// RegistryRevision is recorded with every posture derived from the bundled
// provider-policy facts. Updating a fact requires a new revision.
const RegistryRevision = "2026-09-23.2"

const AnthropicModelImprovementURL = "https://claude.ai/settings/data-privacy-controls"

type Status string

const (
	StatusLocal              Status = "local"
	StatusVerifiedNoTraining Status = "verified_no_training"
	StatusAttestedNoTraining Status = "attested_no_training"
	StatusTrainingEligible   Status = "training_eligible"
	StatusUnknown            Status = "unknown"
)

type Evidence struct {
	SourceURL      string `json:"source_url"`
	SourceRevision string `json:"source_revision"`
	ObservedFact   string `json:"observed_fact"`
	CheckedAt      string `json:"checked_at"`
}

type PolicyFact struct {
	Provider         string     `json:"provider"`
	ProductFamily    string     `json:"product_family"`
	AuthFamily       string     `json:"auth_family"`
	Status           Status     `json:"status"`
	Evidence         []Evidence `json:"evidence"`
	RetentionCaveats []string   `json:"retention_caveats,omitempty"`
	SettingsURL      string     `json:"settings_url,omitempty"`
	ExpiresAt        string     `json:"expires_at"`
}

type Posture struct {
	PolicyFact
	RegistryRevision string `json:"registry_revision"`
	Reason           string `json:"reason"`
	AttestedAt       string `json:"attested_at,omitempty"`
	ValidUntil       string `json:"valid_until,omitempty"`
}

type registryFile struct {
	Revision string       `json:"revision"`
	Facts    []PolicyFact `json:"facts"`
}

//go:embed provider_postures.json
var bundledRegistryJSON []byte

var (
	registryOnce sync.Once
	registryData registryFile
	registryErr  error
)

func loadRegistry() (registryFile, error) {
	registryOnce.Do(func() {
		registryErr = json.Unmarshal(bundledRegistryJSON, &registryData)
		if registryErr == nil && registryData.Revision != RegistryRevision {
			registryErr = fmt.Errorf("provider posture registry revision %q does not match code revision %q", registryData.Revision, RegistryRevision)
		}
		if registryErr == nil {
			registryErr = validateRegistry(registryData)
		}
	})
	return registryData, registryErr
}

func validateRegistry(registry registryFile) error {
	if len(registry.Facts) == 0 {
		return fmt.Errorf("provider posture registry has no facts")
	}
	seen := make(map[string]struct{}, len(registry.Facts))
	for _, fact := range registry.Facts {
		key := fact.Provider + "/" + fact.ProductFamily + "/" + fact.AuthFamily
		if fact.Provider == "" || fact.ProductFamily == "" || fact.AuthFamily == "" {
			return fmt.Errorf("provider posture fact has incomplete identity %q", key)
		}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("provider posture registry has duplicate fact %q", key)
		}
		seen[key] = struct{}{}
		switch fact.Status {
		case StatusLocal, StatusVerifiedNoTraining, StatusAttestedNoTraining, StatusTrainingEligible, StatusUnknown:
		default:
			return fmt.Errorf("provider posture fact %q has invalid status %q", key, fact.Status)
		}
		expiresAt, err := time.Parse(time.RFC3339, fact.ExpiresAt)
		if err != nil {
			return fmt.Errorf("provider posture fact %q has invalid expiry: %w", key, err)
		}
		if len(fact.Evidence) == 0 {
			return fmt.Errorf("provider posture fact %q has no evidence", key)
		}
		for _, evidence := range fact.Evidence {
			if !strings.HasPrefix(evidence.SourceURL, "https://") || evidence.SourceRevision == "" || evidence.ObservedFact == "" {
				return fmt.Errorf("provider posture fact %q has incomplete evidence", key)
			}
			checkedAt, err := time.Parse(time.RFC3339, evidence.CheckedAt)
			if err != nil {
				return fmt.Errorf("provider posture fact %q has invalid checked_at: %w", key, err)
			}
			if !checkedAt.Before(expiresAt) {
				return fmt.Errorf("provider posture fact %q expires before its evidence was checked", key)
			}
		}
	}
	return nil
}

// Registry returns a defensive copy of the bundled facts for inspection.
func Registry() ([]PolicyFact, error) {
	registry, err := loadRegistry()
	if err != nil {
		return nil, err
	}
	out := make([]PolicyFact, len(registry.Facts))
	for i, fact := range registry.Facts {
		out[i] = fact
		out[i].Evidence = append([]Evidence(nil), fact.Evidence...)
		out[i].RetentionCaveats = append([]string(nil), fact.RetentionCaveats...)
	}
	return out, nil
}

// Evaluate returns unknown for unrecognized or expired evidence. It never
// upgrades a consumer setting that Commandem cannot observe.
func Evaluate(provider, productFamily, authFamily string, now time.Time) Posture {
	provider = strings.ToLower(strings.TrimSpace(provider))
	productFamily = strings.ToLower(strings.TrimSpace(productFamily))
	authFamily = strings.ToLower(strings.TrimSpace(authFamily))
	registry, err := loadRegistry()
	if err != nil {
		return Posture{
			PolicyFact:       PolicyFact{Provider: provider, ProductFamily: productFamily, AuthFamily: authFamily, Status: StatusUnknown},
			RegistryRevision: RegistryRevision,
			Reason:           "provider_registry_invalid",
		}
	}
	for _, fact := range registry.Facts {
		if fact.Provider != provider || fact.ProductFamily != productFamily || fact.AuthFamily != authFamily {
			continue
		}
		posture := Posture{PolicyFact: fact, RegistryRevision: RegistryRevision, Reason: "current_policy_evidence"}
		expiresAt, err := time.Parse(time.RFC3339, fact.ExpiresAt)
		if err != nil || !now.UTC().Before(expiresAt) {
			posture.Status = StatusUnknown
			posture.Reason = "policy_evidence_expired"
		}
		return posture
	}
	return Posture{
		PolicyFact: PolicyFact{
			Provider:      provider,
			ProductFamily: productFamily,
			AuthFamily:    authFamily,
			Status:        StatusUnknown,
		},
		RegistryRevision: RegistryRevision,
		Reason:           "unrecognized_provider_posture",
	}
}
