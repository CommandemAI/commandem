package matrixlearning

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	UsefulnessSchemaVersion        = 1
	TargetBridgeUsefulness         = "delivered_bridge_usefulness_v1"
	MaxUsefulnessRecordBytes       = 128 << 10
	MaxUsefulnessRecords           = 256
	MaxUsefulnessQuarantineRecords = 32
)

type UsefulnessOutcome string

const (
	UsefulnessUseful      UsefulnessOutcome = "useful"
	UsefulnessDistracting UsefulnessOutcome = "distracting"
	UsefulnessStale       UsefulnessOutcome = "stale"
)

// UsefulnessRating binds a sanitized explicit whole-bridge feedback version.
// Hashes are typed by the caller; raw manifest/feedback identities never persist.
// RatingHash excludes itself, but includes outcome/time and all provenance.
// Neither this type nor its hash is a pair-relatedness label.
type UsefulnessRating struct {
	RatingHash         string            `json:"rating_hash"`
	ScopeHash          string            `json:"scope_hash"`
	TransitionHash     string            `json:"transition_hash"`
	PlanHash           string            `json:"plan_hash"`
	PreviewHash        string            `json:"preview_hash"`
	MatrixRevisionHash string            `json:"matrix_revision_hash"`
	ManifestHash       string            `json:"manifest_hash"`
	PayloadHash        string            `json:"payload_hash"`
	DestinationHash    string            `json:"destination_hash"`
	Outcome            UsefulnessOutcome `json:"outcome"`
	RatedAt            time.Time         `json:"rated_at"`
}

func (r UsefulnessRating) Digest() (string, error) {
	r.RatingHash = ""
	r.RatedAt = r.RatedAt.UTC()
	return HashValue(r)
}
func (r UsefulnessRating) validate() error {
	for _, d := range []string{r.RatingHash, r.ScopeHash, r.TransitionHash, r.PlanHash, r.PreviewHash, r.MatrixRevisionHash, r.ManifestHash, r.PayloadHash, r.DestinationHash} {
		if !ValidDigest(d) {
			return errors.New("matrix usefulness: invalid rating provenance")
		}
	}
	switch r.Outcome {
	case UsefulnessUseful, UsefulnessDistracting, UsefulnessStale:
	default:
		return errors.New("matrix usefulness: unknown explicit outcome")
	}
	if r.RatedAt.IsZero() {
		return errors.New("matrix usefulness: missing rating time")
	}
	digest, err := r.Digest()
	if err != nil || digest != r.RatingHash {
		return errors.New("matrix usefulness: rating digest mismatch")
	}
	return nil
}

type UsefulnessInput struct {
	Prepared                 Opportunity
	Review                   Event
	Delivery                 Event
	Rating                   UsefulnessRating
	CurrentParticipationHash string
}

// UsefulnessRecord is immutable retained evidence, not a training-admitted row.
// Prepared features retain OLD source->candidate anchors and nullable values.
// Rating order is not authoritative feedback-ledger order.
type UsefulnessRecord struct {
	SchemaVersion            int              `json:"schema_version"`
	Target                   string           `json:"target"`
	ID                       string           `json:"id"`
	Prepared                 Opportunity      `json:"prepared"`
	Review                   Event            `json:"review"`
	Delivery                 Event            `json:"delivery"`
	Rating                   UsefulnessRating `json:"rating"`
	CurrentParticipationHash string           `json:"current_participation_hash"`
}

func NewUsefulnessRecord(input UsefulnessInput) (UsefulnessRecord, error) {
	// Clone all nested slices/pointers before canonicalization. Invalid float
	// encodings fail instead of becoming absent/zero observations.
	r := UsefulnessRecord{SchemaVersion: UsefulnessSchemaVersion, Target: TargetBridgeUsefulness,
		Prepared: input.Prepared, Review: input.Review, Delivery: input.Delivery, Rating: input.Rating, CurrentParticipationHash: input.CurrentParticipationHash}
	b, err := json.Marshal(r)
	if err != nil {
		return UsefulnessRecord{}, errors.New("matrix usefulness: unencodable evidence")
	}
	// Decode into zero storage: unmarshaling back into r would reuse the
	// caller-owned slices and pointers copied into its initial fields.
	var owned UsefulnessRecord
	if err = json.Unmarshal(b, &owned); err != nil {
		return UsefulnessRecord{}, errors.New("matrix usefulness: invalid evidence copy")
	}
	r = owned
	r.Prepared.PreparedAt = r.Prepared.PreparedAt.UTC()
	r.Rating.RatedAt = r.Rating.RatedAt.UTC()
	if r.Rating.RatingHash == "" {
		r.Rating.RatingHash, err = r.Rating.Digest()
		if err != nil {
			return UsefulnessRecord{}, err
		}
	}
	r.ID, err = r.Digest()
	if err != nil {
		return UsefulnessRecord{}, err
	}
	if err = r.Validate(); err != nil {
		return UsefulnessRecord{}, err
	}
	return r, nil
}

func (r UsefulnessRecord) Digest() (string, error) {
	r.ID = ""
	return HashValue(r)
}
func (r UsefulnessRecord) Validate() error {
	invalid := func() error { return errors.New("matrix usefulness: inconsistent retained evidence") }
	if r.SchemaVersion != UsefulnessSchemaVersion || r.Target != TargetBridgeUsefulness || !ValidDigest(r.ID) || !ValidDigest(r.CurrentParticipationHash) {
		return invalid()
	}
	if r.Prepared.Validate() != nil || r.Review.Validate() != nil || r.Delivery.Validate() != nil || r.Rating.validate() != nil {
		return invalid()
	}
	if r.Review.Kind != EventReviewed || r.Review.Review == nil || r.Delivery.Kind != EventDelivered || r.Delivery.Delivery == nil {
		return invalid()
	}
	p := r.Prepared
	v := r.Review.Review
	d := r.Delivery.Delivery
	f := r.Rating
	digest, err := p.Digest()
	if err != nil {
		return invalid()
	}
	if v.StartClean || v.OpportunityID != p.ID || r.Review.OpportunityID != p.ID || v.PreparedDigest != digest ||
		d.OpportunityID != p.ID || r.Delivery.OpportunityID != p.ID || d.PreparedDigest != digest || d.ReviewID != r.Review.ID ||
		d.PayloadHash != v.PayloadHash || d.DestinationRouteHash != p.DestinationRouteHash || !sameSet(v.SelectedCandidateIDs, d.DeliveredCandidateIDs) || d.WrittenAt.Before(p.PreparedAt) {
		return invalid()
	}
	for _, id := range d.DeliveredCandidateIDs {
		if !p.HasEligibleCandidate(id) {
			return invalid()
		}
	}
	if f.TransitionHash != p.TransitionHash || f.PlanHash != p.PlanHash || f.PreviewHash != p.PreviewHash || f.MatrixRevisionHash != p.MatrixRevisionHash ||
		f.ManifestHash != d.ManifestHash || f.PayloadHash != d.PayloadHash || f.DestinationHash != d.DestinationHash {
		return invalid()
	}
	got, err := r.Digest()
	if err != nil || got != r.ID {
		return invalid()
	}
	return nil
}

func usefulnessFilename(r UsefulnessRecord) string {
	return "usefulness-" + strings.TrimPrefix(r.ID, "sha256:") + ".json"
}
