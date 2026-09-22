package gatecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

type contractRevisionV1 struct {
	Format          string            `json:"format"`
	SchemaVersion   int               `json:"schema_version"`
	ID              string            `json:"id"`
	Title           string            `json:"title"`
	Project         string            `json:"project"`
	MissionRef      string            `json:"mission_ref,omitempty"`
	Goal            string            `json:"goal"`
	BaseRevision    string            `json:"base_revision,omitempty"`
	Claims          []CompletionClaim `json:"claims"`
	ProtectedInputs []ProtectedInput  `json:"protected_inputs,omitempty"`
	MutationPolicy  MutationPolicy    `json:"mutation_policy"`
	Aggregation     AggregationRule   `json:"aggregation"`
	FailurePolicy   FailureAction     `json:"failure_policy"`
	Limitations     []string          `json:"limitations"`
	Provenance      Provenance        `json:"provenance"`
}

func (c GateContract) revisionValue() contractRevisionV1 {
	return contractRevisionV1{
		Format:          c.Format,
		SchemaVersion:   c.SchemaVersion,
		ID:              c.ID,
		Title:           c.Title,
		Project:         c.Project,
		MissionRef:      c.MissionRef,
		Goal:            c.Goal,
		BaseRevision:    c.BaseRevision,
		Claims:          c.Claims,
		ProtectedInputs: c.ProtectedInputs,
		MutationPolicy:  c.MutationPolicy,
		Aggregation:     c.Aggregation,
		FailurePolicy:   c.FailurePolicy,
		Limitations:     c.Limitations,
		Provenance:      c.Provenance,
	}
}

// ComputeRevision returns a canonical SHA-256 revision for the authored
// contract. encoding/json sorts map keys; the revision projection itself uses
// only structs and ordered slices so the same semantic value hashes identically.
func (c GateContract) ComputeRevision() (string, error) {
	if c.SchemaVersion != SchemaVersion {
		return "", fmt.Errorf("cannot compute schema_version %d with canonicalizer %d", c.SchemaVersion, SchemaVersion)
	}
	b, err := json.Marshal(c.revisionValue())
	if err != nil {
		return "", err
	}
	return digest(b), nil
}

// WithRevision returns a copy carrying its current computed revision. It does
// not preserve stale preflight evidence after an authored edit.
func (c GateContract) WithRevision() (GateContract, error) {
	revision, err := c.ComputeRevision()
	if err != nil {
		return GateContract{}, err
	}
	if (c.Revision != "" && c.Revision != revision) || (c.Preflight != nil && c.Preflight.ContractRevision != revision) {
		c.Preflight = nil
	}
	c.Revision = revision
	return c, nil
}

func (c GateContract) CheckSetHash() (string, error) {
	if c.SchemaVersion != SchemaVersion {
		return "", fmt.Errorf("cannot hash schema_version %d checks with canonicalizer %d", c.SchemaVersion, SchemaVersion)
	}
	type checkRevision struct {
		ClaimID string    `json:"claim_id"`
		Check   GateCheck `json:"check"`
	}
	checks := make([]checkRevision, 0)
	for _, claim := range c.Claims {
		for _, check := range claim.Checks {
			checks = append(checks, checkRevision{ClaimID: claim.ID, Check: check})
		}
	}
	b, err := json.Marshal(checks)
	if err != nil {
		return "", err
	}
	return digest(b), nil
}

func (c GateCheck) Hash() (string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return digest(b), nil
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}
