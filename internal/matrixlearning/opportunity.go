// Package matrixlearning records pre-outcome product retrieval opportunities.
// It does not interpret selection/delivery as usefulness or relatedness labels,
// fit a model, or change a serving scorer.
package matrixlearning

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	SchemaVersion                      = 1
	MaxCandidates                      = 32
	TargetOpportunitySelectedDelivered = "opportunity_selected_delivered_v1"
	ProductFeatureRevision             = "matrix-opportunity-features-v1"
)

type EventKind string

const (
	EventPrepared  EventKind = "prepared"
	EventReviewed  EventKind = "reviewed"
	EventDelivered EventKind = "delivered"
)

type CandidateState string

const (
	CandidateEligible CandidateState = "eligible"
	CandidateExcluded CandidateState = "excluded"
)

type ExclusionReason string

const (
	ExclusionNone              ExclusionReason = ""
	ExclusionIdentityUnknown   ExclusionReason = "source_identity_ambiguous"
	ExclusionPrivacyBlocked    ExclusionReason = "source_privacy_blocked"
	ExclusionParticipation     ExclusionReason = "participation_excluded"
	ExclusionHeldOut           ExclusionReason = "held_out"
	ExclusionSourceUnavailable ExclusionReason = "source_unavailable"
)

type RelationKind string

const (
	RelationSource     RelationKind = "source"
	RelationSimilar    RelationKind = "similar"
	RelationBranch     RelationKind = "branch"
	RelationHandoff    RelationKind = "handoff"
	RelationSharedFile RelationKind = "shared-file"
)

type SimilarityBasis string

const (
	SimilarityUnavailable     SimilarityBasis = "unavailable"
	SimilarityDeterministic   SimilarityBasis = "deterministic-similarity"
	SimilarityLearnedBaseline SimilarityBasis = "learned-baseline"
)

type ScoreProvenance string

const (
	ScoreUnavailable     ScoreProvenance = "unavailable"
	ScoreDeterministic   ScoreProvenance = "deterministic"
	ScoreRecordedLearned ScoreProvenance = "recorded-learned"
)

// PairFeatures describes the recorded pre-outcome projection, not unknowable
// real-world facts. Nil is unknown; it must not become a known false or zero.
// A generic relation/ranking weight is never a semantic Similarity.
type PairFeatures struct {
	Similarity      *float64        `json:"similarity,omitempty"`
	SimilarityBasis SimilarityBasis `json:"similarity_basis"`
	SharedFile      *bool           `json:"shared_file,omitempty"`
	SharedMission   *bool           `json:"shared_mission,omitempty"`
	SameModel       *bool           `json:"same_model,omitempty"`
	CrossProvider   *bool           `json:"cross_provider,omitempty"`
	TimeProximity   *float64        `json:"time_proximity,omitempty"`
}

type CandidateSnapshot struct {
	CandidateHash      string          `json:"candidate_hash"`
	IdentityHash       string          `json:"identity_hash"`
	SourceRevisionHash string          `json:"source_revision_hash,omitempty"`
	Rank               int             `json:"rank"`
	CurrentSource      bool            `json:"current_source,omitempty"`
	State              CandidateState  `json:"state"`
	Exclusion          ExclusionReason `json:"exclusion,omitempty"`
	Relation           RelationKind    `json:"relation"`
	Features           PairFeatures    `json:"features"`
	RecordedScore      *float64        `json:"recorded_score,omitempty"`
	ScoreProvenance    ScoreProvenance `json:"score_provenance"`
	ScoreRevisionHash  string          `json:"score_revision_hash,omitempty"`
}

// Opportunity is an immutable prepared anchor once persisted. Its ID binds the
// transition/plan/preview only; Digest additionally binds its frozen features.
// PreparedAt is a declared opportunity cutoff, not proof of UI exposure.
type Opportunity struct {
	SchemaVersion        int                 `json:"schema_version"`
	ID                   string              `json:"opportunity_id"`
	Target               string              `json:"target"`
	FeatureRevision      string              `json:"feature_revision"`
	TransitionHash       string              `json:"transition_hash"`
	PlanHash             string              `json:"plan_hash"`
	PreviewHash          string              `json:"preview_hash"`
	SourceAnchorHash     string              `json:"source_anchor_hash"`
	SourceRevisionHash   string              `json:"source_revision_hash"`
	DestinationRouteHash string              `json:"destination_route_hash"`
	MatrixRevisionHash   string              `json:"matrix_revision_hash"`
	GraphRevisionHash    string              `json:"graph_revision_hash"`
	ParticipationHash    string              `json:"participation_hash"`
	PreparedAt           time.Time           `json:"prepared_at"`
	PrivacyMode          string              `json:"privacy_mode"`
	Retention            string              `json:"retention"`
	Candidates           []CandidateSnapshot `json:"candidates"`
}

// Review selections are the effective selected entries in the rendered
// ManifestDraft, not raw checkbox requests that a payload budget may prune.
type Review struct {
	OpportunityID        string   `json:"opportunity_id"`
	PreparedDigest       string   `json:"prepared_digest"`
	ReviewHash           string   `json:"review_hash"`
	PayloadHash          string   `json:"payload_hash,omitempty"`
	SelectedCandidateIDs []string `json:"selected_candidate_ids"`
	StartClean           bool     `json:"start_clean,omitempty"`
}

// Delivery links a sealed manifest and actual fresh destination to the frozen
// anchor. The destination hash must never replace SourceAnchorHash.
type Delivery struct {
	OpportunityID         string    `json:"opportunity_id"`
	PreparedDigest        string    `json:"prepared_digest"`
	ReviewID              string    `json:"review_id"`
	ManifestHash          string    `json:"manifest_hash"`
	DestinationRouteHash  string    `json:"destination_route_hash"`
	DestinationHash       string    `json:"destination_hash"`
	PayloadHash           string    `json:"payload_hash"`
	DeliveredCandidateIDs []string  `json:"delivered_candidate_ids"`
	WrittenAt             time.Time `json:"written_at"`
}

// Event is a closed envelope with exactly one typed payload. Its ID hashes the
// entire canonical body without ID; no mutable recording time is introduced.
type Event struct {
	SchemaVersion int          `json:"schema_version"`
	ID            string       `json:"event_id"`
	Kind          EventKind    `json:"kind"`
	OpportunityID string       `json:"opportunity_id"`
	Prepared      *Opportunity `json:"prepared,omitempty"`
	Review        *Review      `json:"review,omitempty"`
	Delivery      *Delivery    `json:"delivery,omitempty"`
}

func HashBytes(value []byte) string {
	sum := sha256.Sum256(value)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// HashValue retains only a digest. Callers define the typed value being bound;
// arbitrary metadata is deliberately not a field in any persisted envelope.
func HashValue(value any) (string, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return "", errors.New("matrix learning: value cannot be hashed")
	}
	return HashBytes(b), nil
}

func ValidDigest(value string) bool {
	if len(value) != len("sha256:")+64 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	for _, c := range value[len("sha256:"):] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func ComputeOpportunityID(transitionHash, planHash, previewHash string) (string, error) {
	if !ValidDigest(transitionHash) || !ValidDigest(planHash) || !ValidDigest(previewHash) {
		return "", errors.New("matrix learning: invalid opportunity anchor digest")
	}
	return HashValue(struct {
		SchemaVersion int    `json:"schema_version"`
		Transition    string `json:"transition_hash"`
		Plan          string `json:"plan_hash"`
		Preview       string `json:"preview_hash"`
	}{SchemaVersion, transitionHash, planHash, previewHash})
}

func (o Opportunity) Validate() error {
	if o.SchemaVersion != SchemaVersion || o.Target != TargetOpportunitySelectedDelivered || o.FeatureRevision != ProductFeatureRevision {
		return errors.New("matrix learning: unsupported opportunity contract")
	}
	if o.PrivacyMode != "standard" || o.Retention != "durable" {
		return errors.New("matrix learning: observation requires standard durable retention")
	}
	for _, digest := range []string{o.ID, o.TransitionHash, o.PlanHash, o.PreviewHash, o.SourceAnchorHash, o.SourceRevisionHash, o.DestinationRouteHash, o.MatrixRevisionHash, o.GraphRevisionHash, o.ParticipationHash} {
		if !ValidDigest(digest) {
			return errors.New("matrix learning: invalid opportunity identity or revision digest")
		}
	}
	id, err := ComputeOpportunityID(o.TransitionHash, o.PlanHash, o.PreviewHash)
	if err != nil || o.ID != id {
		return errors.New("matrix learning: opportunity identity does not match its anchor")
	}
	if o.PreparedAt.IsZero() || len(o.Candidates) == 0 || len(o.Candidates) > MaxCandidates {
		return errors.New("matrix learning: missing cutoff or invalid candidate count")
	}
	seen, current, previousRank := map[string]bool{}, 0, 0
	for _, candidate := range o.Candidates {
		if err := candidate.validate(); err != nil {
			return err
		}
		if seen[candidate.CandidateHash] || candidate.Rank <= previousRank {
			return errors.New("matrix learning: duplicate candidate or noncanonical rank order")
		}
		seen[candidate.CandidateHash], previousRank = true, candidate.Rank
		if candidate.CurrentSource {
			current++
			if candidate.IdentityHash != o.SourceAnchorHash || candidate.SourceRevisionHash != o.SourceRevisionHash {
				return errors.New("matrix learning: current source does not match prepared anchor")
			}
		}
	}
	if current != 1 {
		return errors.New("matrix learning: opportunity needs exactly one current source")
	}
	return nil
}

func (o Opportunity) Digest() (string, error) {
	if err := o.Validate(); err != nil {
		return "", err
	}
	o.PreparedAt = o.PreparedAt.UTC()
	return HashValue(o)
}

func (o Opportunity) HasEligibleCandidate(id string) bool {
	for _, candidate := range o.Candidates {
		if candidate.CandidateHash == id {
			return candidate.State == CandidateEligible && candidate.Exclusion == ExclusionNone
		}
	}
	return false
}

func (c CandidateSnapshot) validate() error {
	if !ValidDigest(c.CandidateHash) || !ValidDigest(c.IdentityHash) || c.Rank < 1 || c.Rank > MaxCandidates {
		return errors.New("matrix learning: invalid candidate identity or rank")
	}
	if c.SourceRevisionHash != "" && !ValidDigest(c.SourceRevisionHash) {
		return errors.New("matrix learning: invalid candidate revision digest")
	}
	switch c.State {
	case CandidateEligible:
		if c.Exclusion != ExclusionNone || !ValidDigest(c.SourceRevisionHash) {
			return errors.New("matrix learning: eligible candidate lacks unexcluded source revision")
		}
	case CandidateExcluded:
		switch c.Exclusion {
		case ExclusionIdentityUnknown, ExclusionPrivacyBlocked, ExclusionParticipation, ExclusionHeldOut, ExclusionSourceUnavailable:
		default:
			return errors.New("matrix learning: excluded candidate lacks a known exclusion")
		}
	default:
		return errors.New("matrix learning: unknown candidate state")
	}
	switch c.Relation {
	case RelationSource, RelationSimilar, RelationBranch, RelationHandoff, RelationSharedFile:
	default:
		return errors.New("matrix learning: unknown relation kind")
	}
	if c.Features.Similarity == nil {
		if c.Features.SimilarityBasis != SimilarityUnavailable {
			return errors.New("matrix learning: similarity basis claims an unavailable value")
		}
	} else {
		v := *c.Features.Similarity
		if !finite(v) || v < -1 || v > 1 ||
			(c.Features.SimilarityBasis != SimilarityDeterministic && c.Features.SimilarityBasis != SimilarityLearnedBaseline) {
			return errors.New("matrix learning: unproven or invalid semantic similarity")
		}
	}
	if v := c.Features.TimeProximity; v != nil && (!finite(*v) || *v < 0 || *v > 1) {
		return errors.New("matrix learning: invalid observed time proximity")
	}
	if c.RecordedScore != nil && !finite(*c.RecordedScore) {
		return errors.New("matrix learning: nonfinite recorded score")
	}
	if c.ScoreRevisionHash != "" && !ValidDigest(c.ScoreRevisionHash) {
		return errors.New("matrix learning: invalid recorded scorer revision")
	}
	switch c.ScoreProvenance {
	case ScoreUnavailable:
		if c.RecordedScore != nil || c.ScoreRevisionHash != "" {
			return errors.New("matrix learning: unavailable scorer claims a score or revision")
		}
	case ScoreDeterministic:
		if c.RecordedScore == nil {
			return errors.New("matrix learning: recorded deterministic score is missing")
		}
	case ScoreRecordedLearned:
		if c.RecordedScore == nil || !ValidDigest(c.ScoreRevisionHash) {
			return errors.New("matrix learning: recorded learned score lacks revision")
		}
	default:
		return errors.New("matrix learning: unknown recorded score provenance")
	}
	return nil
}

func (r Review) Validate() error {
	if !ValidDigest(r.OpportunityID) || !ValidDigest(r.PreparedDigest) || !ValidDigest(r.ReviewHash) {
		return errors.New("matrix learning: invalid review anchor digest")
	}
	if r.StartClean {
		if len(r.SelectedCandidateIDs) != 0 || r.PayloadHash != "" {
			return errors.New("matrix learning: Start clean cannot claim selected payload")
		}
		return nil
	}
	if !ValidDigest(r.PayloadHash) || !canonicalIDs(r.SelectedCandidateIDs) {
		return errors.New("matrix learning: invalid review payload or selected candidates")
	}
	return nil
}

func (d Delivery) Validate() error {
	for _, digest := range []string{d.OpportunityID, d.PreparedDigest, d.ReviewID, d.ManifestHash, d.DestinationRouteHash, d.DestinationHash, d.PayloadHash} {
		if !ValidDigest(digest) {
			return errors.New("matrix learning: invalid delivery binding digest")
		}
	}
	if d.WrittenAt.IsZero() || !canonicalIDs(d.DeliveredCandidateIDs) {
		return errors.New("matrix learning: delivery needs sealed write time and candidate set")
	}
	return nil
}

func NewPreparedEvent(opportunity Opportunity) (Event, error) {
	o := cloneOpportunity(opportunity)
	sort.Slice(o.Candidates, func(i, j int) bool { return o.Candidates[i].Rank < o.Candidates[j].Rank })
	o.PreparedAt = o.PreparedAt.UTC()
	if o.ID == "" {
		var err error
		o.ID, err = ComputeOpportunityID(o.TransitionHash, o.PlanHash, o.PreviewHash)
		if err != nil {
			return Event{}, err
		}
	}
	return newEvent(Event{SchemaVersion: SchemaVersion, Kind: EventPrepared, OpportunityID: o.ID, Prepared: &o})
}

func NewReviewEvent(review Review) (Event, error) {
	r := review
	r.SelectedCandidateIDs = append([]string{}, review.SelectedCandidateIDs...)
	sort.Strings(r.SelectedCandidateIDs)
	return newEvent(Event{SchemaVersion: SchemaVersion, Kind: EventReviewed, OpportunityID: r.OpportunityID, Review: &r})
}

func NewDeliveryEvent(delivery Delivery) (Event, error) {
	d := delivery
	d.DeliveredCandidateIDs = append([]string{}, delivery.DeliveredCandidateIDs...)
	sort.Strings(d.DeliveredCandidateIDs)
	d.WrittenAt = d.WrittenAt.UTC()
	return newEvent(Event{SchemaVersion: SchemaVersion, Kind: EventDelivered, OpportunityID: d.OpportunityID, Delivery: &d})
}

func newEvent(e Event) (Event, error) {
	id, err := e.Digest()
	if err != nil {
		return Event{}, err
	}
	e.ID = id
	return e, nil
}

func (e Event) Validate() error {
	id, err := e.Digest()
	if err != nil {
		return err
	}
	if !ValidDigest(e.ID) || e.ID != id {
		return errors.New("matrix learning: event digest does not match its payload")
	}
	return nil
}

func (e Event) Digest() (string, error) {
	if e.SchemaVersion != SchemaVersion || !ValidDigest(e.OpportunityID) {
		return "", errors.New("matrix learning: invalid event schema or opportunity identity")
	}
	count := 0
	for _, present := range []bool{e.Prepared != nil, e.Review != nil, e.Delivery != nil} {
		if present {
			count++
		}
	}
	if count != 1 {
		return "", errors.New("matrix learning: event needs exactly one typed payload")
	}
	switch e.Kind {
	case EventPrepared:
		if e.Prepared == nil || e.Prepared.ID != e.OpportunityID {
			return "", errors.New("matrix learning: prepared envelope does not match its payload")
		}
		if err := e.Prepared.Validate(); err != nil {
			return "", err
		}
	case EventReviewed:
		if e.Review == nil || e.Review.OpportunityID != e.OpportunityID {
			return "", errors.New("matrix learning: review envelope does not match its payload")
		}
		if err := e.Review.Validate(); err != nil {
			return "", err
		}
	case EventDelivered:
		if e.Delivery == nil || e.Delivery.OpportunityID != e.OpportunityID {
			return "", errors.New("matrix learning: delivery envelope does not match its payload")
		}
		if err := e.Delivery.Validate(); err != nil {
			return "", err
		}
	default:
		return "", errors.New("matrix learning: unknown event kind")
	}
	return HashValue(struct {
		SchemaVersion int          `json:"schema_version"`
		Kind          EventKind    `json:"kind"`
		OpportunityID string       `json:"opportunity_id"`
		Prepared      *Opportunity `json:"prepared,omitempty"`
		Review        *Review      `json:"review,omitempty"`
		Delivery      *Delivery    `json:"delivery,omitempty"`
	}{e.SchemaVersion, e.Kind, e.OpportunityID, e.Prepared, e.Review, e.Delivery})
}

func canonicalIDs(ids []string) bool {
	if len(ids) == 0 || len(ids) > MaxCandidates {
		return false
	}
	for i, id := range ids {
		if !ValidDigest(id) || i > 0 && ids[i-1] >= id {
			return false
		}
	}
	return true
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func clonePointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneOpportunity(o Opportunity) Opportunity {
	o.Candidates = append([]CandidateSnapshot{}, o.Candidates...)
	for i := range o.Candidates {
		c := &o.Candidates[i]
		c.RecordedScore = clonePointer(c.RecordedScore)
		c.Features.Similarity = clonePointer(c.Features.Similarity)
		c.Features.SharedFile = clonePointer(c.Features.SharedFile)
		c.Features.SharedMission = clonePointer(c.Features.SharedMission)
		c.Features.SameModel = clonePointer(c.Features.SameModel)
		c.Features.CrossProvider = clonePointer(c.Features.CrossProvider)
		c.Features.TimeProximity = clonePointer(c.Features.TimeProximity)
	}
	return o
}
