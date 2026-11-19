package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/bridgefeedback"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/matrixlearning"
	"github.com/CommandemAI/commandem/internal/support"
)

const matrixUsefulnessInspectionBudget = 100 * time.Millisecond

// Only these immutable metadata values cross the recorder goroutine. Neither
// manifest content nor provider/request text is copied into an evidence record.
type matrixUsefulnessEntry struct{ Identity, Project, Revision, State, Permission, Exclusion string }
type matrixUsefulnessInput struct {
	Feedback           bridgefeedback.Feedback
	DestinationProject string
	Entries            []matrixUsefulnessEntry
}

func matrixUsefulnessStore() matrixlearning.UsefulnessStore {
	return matrixlearning.UsefulnessStore{Root: support.InspectionPath("matrix_usefulness_v1")}
}

// Called only after the feedback result is final and written to stdout. Reuse
// the capture recorder's single in-flight slot and production20ms caller wait.
// Loss on CLI exit, contention or unavailable state is deliberate best effort.
func matrixUsefulnessAfterFeedback(m contextmanifest.Manifest, f bridgefeedback.Feedback) {
	if f.CandidateID != "" || f.SchemaVersion != bridgefeedback.SchemaVersion || m.Transition == nil ||
		f.Project != m.Project || f.Provider != m.Agent || f.Account != m.Account || f.SessionID != m.SessionID ||
		f.TransitionID != m.Transition.TransitionID || f.PlanRevision != m.Transition.PlanRevision ||
		f.PreviewRevision != m.Transition.PreviewRevision || f.PayloadRevision != m.Transition.PayloadRevision || f.MatrixRevision != m.Transition.MatrixRevision {
		return
	}
	revision, err := contextmanifest.Revision(m)
	if err != nil || revision != f.ManifestRevision {
		return
	}
	input := matrixUsefulnessInput{Feedback: f, DestinationProject: m.Project, Entries: []matrixUsefulnessEntry{}}
	for _, entry := range m.Entries {
		if entry.Precedence != "matrix" {
			continue
		}
		if len(input.Entries) >= matrixlearning.MaxCandidates {
			return
		}
		input.Entries = append(input.Entries, matrixUsefulnessEntry{entry.Identity, entry.Project, entry.Revision, entry.State, entry.Permission, entry.Exclusion})
	}
	if len(input.Entries) == 0 {
		return
	}
	matrixLearningAfterOutput(func(ctx context.Context) { matrixUsefulnessRecord(ctx, input) })
}

func matrixUsefulnessRecord(ctx context.Context, input matrixUsefulnessInput) {
	if ctx == nil || ctx.Err() != nil {
		return
	}
	f := input.Feedback
	if f.CandidateID != "" || !matrixlearning.ValidDigest(f.ManifestRevision) || !matrixLearningIdentity(input.DestinationProject) {
		return
	}
	opportunityID, err := matrixlearning.ComputeOpportunityID(matrixLearningHash(f.TransitionID), matrixLearningHash(f.PlanRevision), matrixLearningHash(f.PreviewRevision))
	if err != nil {
		return
	}
	snapshot := matrixLearningStore().InspectSnapshot(ctx)
	if ctx.Err() != nil || !snapshot.Inspection.Complete || snapshot.Inspection.State != "available" || snapshot.Inspection.SnapshotConsistency != "cooperating_lock" || snapshot.Inspection.LinkIntegrity.State != "evaluated" {
		return
	}
	manifestHash := matrixLearningHash("manifest:" + strings.TrimPrefix(f.ManifestRevision, "sha256:"))
	var prepared *matrixlearning.Opportunity
	var review, delivery *matrixlearning.Event
	for i := range snapshot.Events {
		event := &snapshot.Events[i]
		if event.OpportunityID != opportunityID {
			continue
		}
		if event.Kind == matrixlearning.EventPrepared && event.Prepared != nil {
			if prepared != nil {
				return
			}
			prepared = event.Prepared
		}
		if event.Kind == matrixlearning.EventDelivered && event.Delivery != nil && event.Delivery.ManifestHash == manifestHash {
			if delivery != nil {
				return
			}
			delivery = event
		}
	}
	if prepared == nil || delivery == nil || prepared.ID != opportunityID {
		return
	}
	for i := range snapshot.Events {
		event := &snapshot.Events[i]
		if event.ID == delivery.Delivery.ReviewID {
			if review != nil {
				return
			}
			review = event
		}
	}
	if review == nil {
		return
	}
	// The full offered set matters: a nonselected or excluded project's opt-in
	// can be revoked too. Do not revalidate only the delivered subset.
	required := map[string]bool{input.DestinationProject: true}
	entries := map[string]matrixUsefulnessEntry{}
	deliveredIDs := []string{}
	for _, entry := range input.Entries {
		if entry.Identity == "" || entry.Revision == "" || !matrixLearningIdentity(entry.Project) {
			return
		}
		id := matrixLearningHash(entry.Identity)
		if _, duplicate := entries[id]; duplicate {
			return
		}
		entries[id] = entry
		required[entry.Project] = true
		if entry.State == "delivered" {
			if entry.Permission != "allowed" || strings.TrimSpace(entry.Exclusion) != "" {
				return
			}
			deliveredIDs = append(deliveredIDs, id)
		}
	}
	if len(entries) != len(prepared.Candidates) || len(deliveredIDs) == 0 {
		return
	}
	for _, candidate := range prepared.Candidates {
		entry, ok := entries[candidate.CandidateHash]
		if !ok || candidate.SourceRevisionHash != matrixLearningHash(entry.Revision) {
			return
		}
	}
	sort.Strings(deliveredIDs)
	recordedDelivered := append([]string(nil), delivery.Delivery.DeliveredCandidateIDs...)
	sort.Strings(recordedDelivered)
	if len(deliveredIDs) != len(recordedDelivered) {
		return
	}
	for i := range deliveredIDs {
		if deliveredIDs[i] != recordedDelivered[i] {
			return
		}
	}
	projects := make([]string, 0, len(required))
	for project := range required {
		projects = append(projects, project)
	}
	sort.Strings(projects)
	if ctx.Err() != nil {
		return
	}
	configs, err := matrixCaptureInspectionInventory(support.InspectionPath("projects"))
	if err != nil || ctx.Err() != nil {
		return
	}
	currentHash, included, err := matrixLearningParticipation(configs, projects)
	if err != nil || ctx.Err() != nil {
		return
	}
	for _, project := range projects {
		if !included[project] {
			return
		}
	}
	// Historical participation remains in Prepared. Current consent is a new
	// observation; unrelated configuration changes need not equal its old hash.
	rating := matrixlearning.UsefulnessRating{
		ScopeHash:      matrixLearningHash(struct{ Transition, Payload, Manifest, Candidate string }{f.TransitionID, f.PayloadRevision, f.ManifestRevision, f.CandidateID}),
		TransitionHash: matrixLearningHash(f.TransitionID), PlanHash: matrixLearningHash(f.PlanRevision), PreviewHash: matrixLearningHash(f.PreviewRevision),
		MatrixRevisionHash: matrixLearningHash(f.MatrixRevision), ManifestHash: manifestHash, PayloadHash: matrixLearningHash(f.PayloadRevision),
		DestinationHash: matrixLearningHash(struct{ Provider, Account, Session string }{f.Provider, f.Account, f.SessionID}),
		Outcome:         matrixlearning.UsefulnessOutcome(f.Outcome), RatedAt: f.CreatedAt,
	}
	record, err := matrixlearning.NewUsefulnessRecord(matrixlearning.UsefulnessInput{Prepared: *prepared, Review: *review, Delivery: *delivery, Rating: rating, CurrentParticipationHash: currentHash})
	if err != nil || ctx.Err() != nil {
		return
	}
	_ = matrixUsefulnessStore().Put(ctx, record)
}

func inspectMatrixUsefulness() matrixlearning.UsefulnessInspection {
	ctx, cancel := context.WithTimeout(context.Background(), matrixUsefulnessInspectionBudget)
	defer cancel()
	return matrixUsefulnessStore().Inspect(ctx)
}

func printMatrixUsefulnessSummary(w io.Writer, report matrixlearning.UsefulnessInspection) {
	fmt.Fprintf(w, "Bundle usefulness evidence: state=%s complete=%v; retained observations only, history may be incomplete; not a training dataset.\n", report.State, report.Complete)
	if report.Counts != nil {
		c := report.Counts
		fmt.Fprintf(w, "observations=%d useful=%d distracting=%d stale=%d scopes=%d rerated_scopes=%d\n", c.RetainedObservations, c.Useful, c.Distracting, c.Stale, c.DistinctScopes, c.ReratedScopes)
	}
	// Surface the same diagnostic fields the JSON payload already carries
	// (matrixlearning.UsefulnessInspection) so a human reading `sessions
	// --learning-status` can see WHY a status is busy/incomplete, or that
	// quality-filtered entries were dropped, without re-running --json.
	// Zero/absent values are omitted rather than printed as noise.
	var diagnostics []string
	if report.Reason != "" {
		diagnostics = append(diagnostics, "reason="+report.Reason)
	}
	if report.InvalidRecords != 0 {
		diagnostics = append(diagnostics, fmt.Sprintf("invalid_records=%d", report.InvalidRecords))
	}
	if report.UnsafeEntries != 0 {
		diagnostics = append(diagnostics, fmt.Sprintf("unsafe_entries=%d", report.UnsafeEntries))
	}
	if report.PendingEntries != 0 {
		diagnostics = append(diagnostics, fmt.Sprintf("pending_entries=%d", report.PendingEntries))
	}
	if report.OtherEntries != 0 {
		diagnostics = append(diagnostics, fmt.Sprintf("other_entries=%d", report.OtherEntries))
	}
	if report.QuarantineEntries != 0 {
		diagnostics = append(diagnostics, fmt.Sprintf("quarantine_entries=%d", report.QuarantineEntries))
	}
	if len(diagnostics) > 0 {
		fmt.Fprintln(w, strings.Join(diagnostics, " "))
	}
}
