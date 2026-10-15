package extract

import (
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	core "github.com/CommandemAI/commandem/internal/matrixtraining"
)

func extractW1(result *Result, evidence ManifestEvidence, inventory []core.Session) {
	m := evidence.Manifest
	if evidence.ID == "" {
		result.drop(evidence.ID, "W1", "missing_evidence_id")
		return
	}
	// This is the canonical shared delivered-bridge gate, not a substitute
	// inference from reviewed/selected/preview metadata. The returned revision
	// binds event identity; fields hashed for integrity are not label inputs.
	_, revision, err := contextmanifest.RequireDeliveredBridge(m, "")
	if err != nil {
		result.drop(evidence.ID, "W1", "unsealed_or_canceled_bridge")
		return
	}
	if m.SessionID == "" || !matchesProject(targetRef(m), m.Project, inventory) {
		result.drop(evidence.ID, "W1", "unknown_destination_session")
		return
	}
	counts := map[string]int{}
	for _, entry := range m.Entries {
		counts[entry.Identity]++
	}
	for _, entry := range m.Entries {
		id := evidence.ID + ":" + entry.Identity
		if entry.Precedence != "matrix" {
			continue
		}
		if entry.Identity == "" || counts[entry.Identity] != 1 {
			result.drop(id, "W1", "ambiguous_candidate_identity")
			continue
		}
		if entry.Permission != "allowed" {
			result.drop(id, "W1", "privacy_or_permission_exclusion")
			continue
		}
		positive := entry.State == "delivered" && entry.Exclusion == ""
		negative := entry.State == "considered" && entry.Exclusion == "removed_by_review"
		if !positive && !negative {
			result.drop(id, "W1", "no_sealed_per_candidate_decision")
			continue
		}
		if positive {
			if _, _, err := contextmanifest.RequireDeliveredBridge(m, entry.Identity); err != nil {
				result.drop(id, "W1", "candidate_not_delivered")
				continue
			}
		}
		if !matchesProject(entryRef(entry), entry.Project, inventory) {
			result.drop(id, "W1", "unknown_candidate_session")
			continue
		}
		snapshot, found := evidence.Candidates[entry.Identity]
		if !found {
			result.drop(id, "W1", "missing_feature_snapshot")
			continue
		}
		confidence := 0.6
		if negative {
			confidence = 0.25
		}
		row := core.WeakRow{ID: id, JudgmentEventID: sealedJudgmentEventID(revision), Signal: "W1", Left: targetRef(m), Right: entryRef(entry), Related: positive,
			Confidence: confidence, JudgmentAt: m.CapturedAt, Reads: manifestReads()}
		row, reason := attachSnapshot(row, snapshot, inventory)
		if reason != "" {
			result.drop(id, "W1", reason)
			continue
		}
		result.Weak = append(result.Weak, row)
	}
}
