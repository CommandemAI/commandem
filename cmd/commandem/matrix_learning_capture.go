package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/matrixlearning"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

const matrixLearningDeliveryBudget = 20 * time.Millisecond

// Unexported seams separate deterministic contract tests from the production
// caller budget. No CLI, preference, environment or provider can alter these.
var matrixLearningWaitBudget = matrixLearningDeliveryBudget
var matrixLearningRunRecord = func(ctx context.Context, record func(context.Context)) { record(ctx) }

// A stalled regular-file syscall cannot be interrupted by a Go context. Bound
// the caller instead, and admit at most one recorder in this process. The
// recorder owns only copied arguments and may lose an observation on CLI exit.
// No retry, provider work, fitting or serving happens here.
var matrixLearningRecorderSlot = make(chan struct{}, 1)

func matrixLearningFinishDelivery(result transitionDeliveryResult, jsonOut bool, record func(context.Context)) int {
	if jsonOut {
		if code := emitJSON(result); code != 0 {
			return code
		}
	} else {
		fmt.Printf("Transition %s delivered · session %s · turn %d\n", result.TransitionID, result.SessionID, result.TurnSequence)
	}
	// The result is final and has crossed stdout before the best-effort
	// recorder is admitted. A busy/stalled recorder cannot change that result.
	matrixLearningAfterOutput(record)
	return 0
}

func matrixLearningAfterOutput(record func(context.Context)) <-chan struct{} {
	select {
	case matrixLearningRecorderSlot <- struct{}{}:
	default:
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), matrixLearningWaitBudget)
	defer cancel()
	done := make(chan struct{})
	run := matrixLearningRunRecord
	go func() {
		defer func() { <-matrixLearningRecorderSlot; close(done) }()
		run(ctx, record)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
	return done
}

// This gate precedes even participation reads. It is the existing delivery
// retention floor, not certification of historical source-session retention.
func matrixLearningDurable(plan transitionplan.Plan) bool {
	return plan.Source != nil && plan.Privacy.Mode == transitionplan.PrivacyStandard &&
		plan.Bridge.Delivery.Retention == "durable" && plan.Policy == transitionplan.PolicyMatrixBridge
}

func matrixLearningStore() matrixlearning.Store {
	return matrixlearning.Store{Root: support.Path("matrix_learning_v1")}
}

func matrixLearningHash(v any) string {
	h, _ := matrixlearning.HashValue(v)
	return h
}

func matrixLearningOpportunityID(plan transitionplan.Plan, preview transitionplan.BridgePreview) string {
	id, _ := matrixlearning.ComputeOpportunityID(matrixLearningHash(plan.TransitionID),
		matrixLearningHash(plan.PlanRevision), matrixLearningHash(preview.PreviewRevision))
	return id
}

func matrixLearningProjects(plan transitionplan.Plan) []string {
	projects := map[string]bool{plan.Destination.ProjectID: true}
	if plan.Source != nil {
		projects[plan.Source.ProjectID] = true
	}
	for _, c := range plan.Bridge.Candidates {
		projects[c.Source.ProjectID] = true
	}
	result := make([]string, 0, len(projects))
	for p := range projects {
		result = append(result, p)
	}
	sort.Strings(result)
	return result
}

func matrixLearningAdmit(plan transitionplan.Plan, supplied ...[]registry.ProjectConfig) (string, error) {
	if !matrixLearningDurable(plan) {
		return "", errors.New("capture retention unavailable")
	}
	var configs []registry.ProjectConfig
	if len(supplied) > 0 {
		configs = supplied[0]
	} else {
		var err error
		configs, err = registry.Load()
		if err != nil {
			return "", errors.New("capture participation unavailable")
		}
	}
	hash, included, err := matrixLearningParticipation(configs, matrixLearningProjects(plan))
	if err != nil {
		return "", err
	}
	for _, allowed := range included {
		if !allowed {
			return "", errors.New("capture project not opted in")
		}
	}
	return hash, nil
}

// Features are observations in the frozen projection, not conclusions about
// work performed or usefulness. Absent models/time evidence remain unknown.
// In particular, a branch/shared-file score is never semantic similarity.
func matrixLearningPair(graph sessiongraph.Graph, source, candidate string) (matrixlearning.PairFeatures, string) {
	var a, b *sessiongraph.Node
	for i := range graph.Nodes {
		if graph.Nodes[i].ID == source {
			a = &graph.Nodes[i]
		}
		if graph.Nodes[i].ID == candidate {
			b = &graph.Nodes[i]
		}
	}
	if a == nil || b == nil || source == candidate {
		return matrixlearning.PairFeatures{SimilarityBasis: matrixlearning.SimilarityUnavailable}, "unavailable"
	}
	observed := sessiongraph.FeaturesForPair(graph, source, candidate, 0)
	features := matrixlearning.PairFeatures{SharedFile: &observed.SharedFile, SharedMission: &observed.SharedMission}
	if a.Model != "" && b.Model != "" {
		features.SameModel = &observed.SameModel
	}
	if a.Source != "" && b.Source != "" {
		features.CrossProvider = &observed.CrossProvider
	}
	var similar *sessiongraph.Edge
	for i := range graph.Edges {
		e := &graph.Edges[i]
		if e.Kind == "similar" && ((e.Parent == source && e.Child == candidate) || (e.Child == source && e.Parent == candidate)) &&
			(similar == nil || bridgeEdgeBetter(*e, *similar)) {
			similar = e
		}
	}
	basis := "unavailable"
	if similar != nil {
		value := similar.Weight
		switch {
		case similar.ScoreSource == "deterministic" || similar.ScoreSource == "":
			basis = "deterministic-similarity"
		case strings.HasPrefix(similar.ScoreSource, "learned:") && similar.BaselineWeight != 0:
			value, basis = similar.BaselineWeight, "learned-baseline"
		}
		// A missing omitempty baseline and a genuine zero are ambiguous in
		// historical learned projections. Do not invent its availability.
		if basis != "unavailable" && !math.IsNaN(value) && !math.IsInf(value, 0) {
			features.Similarity = &value
		} else {
			basis = "unavailable"
		}
	}
	features.SimilarityBasis = matrixlearning.SimilarityBasis(basis)
	return features, basis
}

func matrixLearningPrepare(ctx context.Context, plan transitionplan.Plan, preview transitionplan.BridgePreview, idx MatrixIndex, configs []registry.ProjectConfig) {
	if ctx.Err() != nil {
		return
	}
	participationHash, err := matrixLearningAdmit(plan, configs)
	if err != nil || ctx.Err() != nil || idx.Projection == nil || idx.UpdatedAt.After(plan.CreatedAt) {
		return
	}
	// AttachBridgeCandidates records every source revision, not only the
	// requesting source. Locate its exact current-source tuple explicitly.
	currentRevision := ""
	for _, c := range plan.Bridge.Candidates {
		if c.CurrentSource {
			if currentRevision != "" || matrixLearningHash(c.Source) != matrixLearningHash(*plan.Source) {
				return
			}
			currentRevision = c.Revision
		}
	}
	if currentRevision == "" {
		return
	}
	op := matrixlearning.Opportunity{SchemaVersion: matrixlearning.SchemaVersion,
		ID: matrixLearningOpportunityID(plan, preview), Target: matrixlearning.TargetOpportunitySelectedDelivered,
		FeatureRevision: matrixlearning.ProductFeatureRevision,
		TransitionHash:  matrixLearningHash(plan.TransitionID), PlanHash: matrixLearningHash(plan.PlanRevision),
		PreviewHash: matrixLearningHash(preview.PreviewRevision), SourceAnchorHash: matrixLearningHash(*plan.Source),
		SourceRevisionHash:   matrixLearningHash(currentRevision),
		DestinationRouteHash: matrixLearningHash(plan.Destination), MatrixRevisionHash: matrixLearningHash(plan.Matrix.Revision),
		GraphRevisionHash: matrixLearningHash(idx.Projection), ParticipationHash: participationHash,
		PreparedAt: plan.CreatedAt.UTC(), PrivacyMode: "standard", Retention: "durable"}
	byID := map[string]transitionplan.BridgePreviewItem{}
	for _, item := range preview.Items {
		byID[item.CandidateID] = item
	}
	for _, candidate := range plan.Bridge.Candidates {
		if ctx.Err() != nil {
			return
		}
		item, found := byID[candidate.ID]
		if !found {
			return
		}
		c := matrixlearning.CandidateSnapshot{CandidateHash: matrixLearningHash(candidate.ID), IdentityHash: matrixLearningHash(candidate.Source),
			SourceRevisionHash: matrixLearningHash(candidate.Revision), Rank: candidate.Rank,
			CurrentSource: candidate.CurrentSource, State: matrixlearning.CandidateState(item.State), Relation: matrixlearning.RelationKind(candidate.Kind),
			RecordedScore: candidate.Score, ScoreProvenance: matrixlearning.ScoreUnavailable}
		if c.CurrentSource {
			c.Relation = "source"
		}
		if c.State == "excluded" {
			switch item.Exclusion {
			case "source_privacy_blocked":
				c.Exclusion = matrixlearning.ExclusionPrivacyBlocked
			case "source_identity_ambiguous":
				c.Exclusion = matrixlearning.ExclusionIdentityUnknown
			default:
				c.Exclusion = matrixlearning.ExclusionSourceUnavailable
			}
		}
		if candidate.Score != nil {
			if candidate.ScoreSource == "deterministic" {
				c.ScoreProvenance = "deterministic"
			}
			if strings.HasPrefix(candidate.ScoreSource, "learned:") {
				c.ScoreProvenance, c.ScoreRevisionHash = "recorded-learned", matrixLearningHash(candidate.ScoreSource)
			}
		}
		c.Features, _ = matrixLearningPair(idx.Projection.Graph, plan.Source.Session.MatrixNodeID, candidate.Source.Session.MatrixNodeID)
		op.Candidates = append(op.Candidates, c)
	}
	event, err := matrixlearning.NewPreparedEvent(op)
	if err == nil {
		_ = matrixLearningStore().Put(ctx, event)
	}
}

func matrixLearningEffectiveSelection(manifest *contextmanifest.Manifest, state string) []string {
	ids := []string{}
	if manifest != nil {
		for _, e := range manifest.Entries {
			if e.State == state && e.Precedence == "matrix" && e.Permission == "allowed" && strings.TrimSpace(e.Exclusion) == "" {
				ids = append(ids, matrixLearningHash(e.Identity))
			}
		}
	}
	sort.Strings(ids)
	return ids
}

func matrixLearningReviewEvent(ctx context.Context, result transitionReviewResult) (matrixlearning.Event, error) {
	e := result.Evidence
	participationHash, err := matrixLearningAdmit(e.Plan)
	if err != nil || result.Reviewed.Status != "ready" {
		return matrixlearning.Event{}, errors.New("capture review unavailable")
	}
	op, err := matrixLearningStore().ReadPrepared(ctx, matrixLearningOpportunityID(e.Plan, e.Preview))
	if err != nil || op.ParticipationHash != participationHash {
		return matrixlearning.Event{}, errors.New("capture anchor unavailable")
	}
	digest, err := op.Digest()
	if err != nil {
		return matrixlearning.Event{}, err
	}
	payloadHash := ""
	if !e.Review.StartClean {
		payloadHash = matrixLearningHash(result.Reviewed.PayloadRevision)
	}
	return matrixlearning.NewReviewEvent(matrixlearning.Review{OpportunityID: op.ID, PreparedDigest: digest,
		ReviewHash: matrixLearningHash(struct {
			Review  transitionplan.BridgeReview
			Payload string
		}{e.Review, result.Reviewed.PayloadRevision}),
		PayloadHash:          payloadHash,
		SelectedCandidateIDs: matrixLearningEffectiveSelection(result.Reviewed.ManifestDraft, "selected"), StartClean: e.Review.StartClean})
}

func matrixLearningReview(ctx context.Context, result transitionReviewResult) {
	if !matrixLearningDurable(result.Evidence.Plan) {
		return
	}
	event, err := matrixLearningReviewEvent(ctx, result)
	if err == nil {
		_ = matrixLearningStore().Put(ctx, event)
	}
}

func matrixLearningDelivery(ctx context.Context, result transitionReviewResult, manifest contextmanifest.Manifest, manifestID string) {
	if !matrixLearningDurable(result.Evidence.Plan) || ctx.Err() != nil {
		return
	}
	review, err := matrixLearningReviewEvent(ctx, result)
	if err != nil || review.Review == nil || review.Review.StartClean || ctx.Err() != nil {
		return
	}
	// Do not backfill a missing review or prepared snapshot after outcome.
	event, err := matrixlearning.NewDeliveryEvent(matrixlearning.Delivery{OpportunityID: review.OpportunityID,
		PreparedDigest: review.Review.PreparedDigest, ReviewID: review.ID,
		ManifestHash: matrixLearningHash(manifestID), DestinationRouteHash: matrixLearningHash(result.Evidence.Plan.Destination),
		DestinationHash: matrixLearningHash(struct{ Provider, Account, Session string }{manifest.Agent, manifest.Account, manifest.SessionID}),
		PayloadHash:     review.Review.PayloadHash, DeliveredCandidateIDs: matrixLearningEffectiveSelection(&manifest, "delivered"), WrittenAt: manifest.CapturedAt})
	if err == nil && ctx.Err() == nil {
		_ = matrixLearningStore().Put(ctx, event)
	}
}
