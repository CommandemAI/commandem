package planningsync

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

const OutboundReviewSchemaVersion = 1

// SyncPosture separates an ordinary local planning object from one explicitly
// bound to an external destination. Its zero value is intentionally local-only:
// authorizing a Connection never enables Planning Sync by side effect.
type SyncPosture string

const (
	SyncPostureLocalOnly SyncPosture = "local_only"
	SyncPostureBound     SyncPosture = "bound"
)

// EffectiveSyncPosture is the inspectable default used by planning surfaces
// before a durable binding exists.
func EffectiveSyncPosture(posture SyncPosture) SyncPosture {
	if posture == "" {
		return SyncPostureLocalOnly
	}
	return posture
}

// PrivacyReviewInput supplies local policy facts that do not belong in a
// provider adapter. ProviderPosture must be the posture already resolved for
// Preview.Connection.Account; account/Profile identity remains digest-bound
// in Preview itself.
type PrivacyReviewInput struct {
	SyncPosture           SyncPosture           `json:"sync_posture,omitempty"`
	PrivacyMode           privacy.Mode          `json:"privacy_mode,omitempty"`
	ProjectPolicy         privacy.ProjectPolicy `json:"project_policy"`
	ProviderPosture       privacy.Status        `json:"provider_posture"`
	SourceVisibility      collabsync.Visibility `json:"source_visibility"`
	DestinationVisibility collabsync.Visibility `json:"destination_visibility"`
	Acknowledged          bool                  `json:"acknowledged"`
}

// OutboundAudience is the exact non-secret destination shown before a durable
// sync operation. Endpoint and credentials are deliberately absent.
type OutboundAudience struct {
	Provider        string                `json:"provider"`
	Account         string                `json:"account"`
	Profile         string                `json:"profile"`
	RemoteContainer string                `json:"remote_container"`
	Visibility      collabsync.Visibility `json:"visibility"`
}

// OutboundReview is a pure, deterministic privacy/authority proof. It copies
// the exact field and relation writes from the projection rather than asking a
// provider adapter to reconstruct them. Denials are stable and content-safe;
// the writes remain visible because this is the human send preview, not a
// durable receipt.
type OutboundReview struct {
	SchemaVersion      int                   `json:"schema_version"`
	SyncPosture        SyncPosture           `json:"sync_posture"`
	PrivacyMode        privacy.Mode          `json:"privacy_mode"`
	BindingID          string                `json:"binding_id"`
	Source             ObjectRef             `json:"source"`
	SourceRevision     string                `json:"source_revision"`
	Operation          Operation             `json:"operation"`
	RemoteObject       *RemoteObjectRef      `json:"remote_object,omitempty"`
	PreviewDigest      string                `json:"preview_digest"`
	Audience           OutboundAudience      `json:"audience"`
	Direction          Direction             `json:"direction"`
	Authority          AuthorityMode         `json:"authority"`
	MappingVersion     string                `json:"mapping_version"`
	CapabilityEvidence string                `json:"capability_evidence"`
	PrivateResources   collabsync.Capability `json:"private_resources"`
	SourceVisibility   collabsync.Visibility `json:"source_visibility"`
	Writes             []FieldWrite          `json:"writes"`
	Relations          []RelationWrite       `json:"relations"`
	Decision           privacy.Decision      `json:"decision"`
	Acknowledged       bool                  `json:"acknowledged"`
	Allowed            bool                  `json:"allowed"`
	Denials            []string              `json:"denials"`
	Digest             string                `json:"digest"`
}

// ReviewOutbound evaluates a complete projection without provider I/O or
// persistence. Mission 609's shared runtime must persist and consume the
// approved review; this pure seam does not claim that integration exists.
func ReviewOutbound(preview Preview, input PrivacyReviewInput) (OutboundReview, error) {
	if err := validateOutboundPreview(preview); err != nil {
		return OutboundReview{}, err
	}
	if err := ValidatePreviewIntegrity(preview); err != nil {
		return OutboundReview{}, fmt.Errorf("review planning projection: %w", err)
	}
	mode, err := privacy.ParseMode(string(input.PrivacyMode))
	if err != nil {
		return OutboundReview{}, err
	}
	posture := EffectiveSyncPosture(input.SyncPosture)
	if posture != SyncPostureLocalOnly && posture != SyncPostureBound {
		return OutboundReview{}, fmt.Errorf("invalid planning sync posture %q", posture)
	}
	if !validVisibility(input.SourceVisibility) {
		return OutboundReview{}, fmt.Errorf("invalid source visibility %q", input.SourceVisibility)
	}
	if !validVisibility(input.DestinationVisibility) {
		return OutboundReview{}, fmt.Errorf("invalid destination visibility %q", input.DestinationVisibility)
	}

	scan, err := privacy.ScanText(outboundScanText(preview), input.ProjectPolicy)
	if err != nil {
		return OutboundReview{}, fmt.Errorf("scan planning projection: %w", err)
	}
	decision := privacy.EvaluateProject(input.ProjectPolicy, input.ProviderPosture, scan)
	decision, err = privacy.ApplyMode(decision, mode)
	if err != nil {
		return OutboundReview{}, err
	}

	review := OutboundReview{
		SchemaVersion: OutboundReviewSchemaVersion,
		SyncPosture:   posture, PrivacyMode: mode,
		BindingID: preview.BindingID, Source: preview.Source,
		SourceRevision: preview.SourceRevision, Operation: preview.Operation,
		RemoteObject:  cloneRemoteObject(preview.RemoteObject),
		PreviewDigest: preview.Digest,
		Audience: OutboundAudience{
			Provider: preview.Connection.Provider, Account: preview.Connection.Account,
			Profile: preview.Connection.Profile, RemoteContainer: preview.RemoteContainer,
			Visibility: input.DestinationVisibility,
		},
		Direction: preview.Direction, Authority: preview.Authority,
		MappingVersion:     preview.MappingVersion,
		CapabilityEvidence: preview.CapabilityEvidence,
		PrivateResources:   preview.PrivateResources,
		SourceVisibility:   input.SourceVisibility,
		Writes:             append([]FieldWrite(nil), preview.Writes...),
		Relations:          append([]RelationWrite(nil), preview.Relations...),
		Decision:           decision, Acknowledged: input.Acknowledged,
		Denials: []string{},
	}

	if posture == SyncPostureLocalOnly {
		review.Denials = append(review.Denials, "planning object is local-only; create an explicit binding before sync")
	}
	if mode == privacy.ModeIncognito {
		review.Denials = append(review.Denials, "Incognito refuses durable synchronization")
	}
	if preview.Authority == AuthorityExternalPrimary {
		review.Denials = append(review.Denials, "external-primary authority cannot be inferred as direct outbound authority")
	}
	if decision.Decision == privacy.DecisionBlock {
		review.Denials = append(review.Denials, decision.Reason)
	}
	if decision.Decision == privacy.DecisionRequireAck && !input.Acknowledged {
		review.Denials = append(review.Denials, "privacy decision requires explicit acknowledgement")
	}
	if visibilityRank(input.DestinationVisibility) > visibilityRank(input.SourceVisibility) {
		review.Denials = append(review.Denials, "destination visibility is less restrictive than the source")
	}
	needsPrivate := input.SourceVisibility == collabsync.VisibilityPrivate ||
		decision.Classification == privacy.ClassificationConfidential ||
		decision.Classification == privacy.ClassificationRestricted
	if needsPrivate {
		if input.DestinationVisibility != collabsync.VisibilityPrivate {
			review.Denials = append(review.Denials, "private or sensitive planning data requires a private destination")
		}
		if preview.PrivateResources.Support != collabsync.SupportSupported {
			review.Denials = append(review.Denials, "provider capability does not prove private-resource preservation")
		}
	}

	review.Denials = stableUnique(review.Denials)
	review.Allowed = len(review.Denials) == 0
	digest, err := outboundReviewDigest(review)
	if err != nil {
		return OutboundReview{}, err
	}
	review.Digest = digest
	return review, nil
}

func validateOutboundPreview(preview Preview) error {
	if strings.TrimSpace(preview.BindingID) == "" || strings.TrimSpace(preview.SourceRevision) == "" {
		return fmt.Errorf("outbound preview binding and source revision are required")
	}
	if strings.TrimSpace(preview.Connection.Provider) == "" ||
		strings.TrimSpace(preview.Connection.Account) == "" ||
		strings.TrimSpace(preview.Connection.Profile) == "" {
		return fmt.Errorf("outbound preview provider, account, and Profile are required")
	}
	if err := validateEndpoint(preview.Connection.Endpoint); err != nil {
		return err
	}
	if strings.TrimSpace(preview.RemoteContainer) == "" || strings.TrimSpace(preview.MappingVersion) == "" || strings.TrimSpace(preview.CapabilityEvidence) == "" {
		return fmt.Errorf("outbound preview container, mapping version, and capability evidence are required")
	}
	if !validDirection(preview.Direction) {
		return fmt.Errorf("invalid outbound preview direction %q", preview.Direction)
	}
	if preview.Direction == DirectionImport {
		return fmt.Errorf("import-only preview cannot authorize outbound sync")
	}
	if !validAuthority(preview.Authority) {
		return fmt.Errorf("invalid outbound preview authority %q", preview.Authority)
	}
	if !validOperation(preview.Operation) {
		return fmt.Errorf("invalid outbound preview operation %q", preview.Operation)
	}
	if err := collabsync.ValidateCapability(preview.PrivateResources); err != nil {
		return fmt.Errorf("outbound preview private resources: %w", err)
	}
	return nil
}

// VerifyOutboundApproval proves an approval covers the exact audience,
// visibility, fields, authority, privacy decision, and capability evidence.
// It does not enqueue anything.
func VerifyOutboundApproval(review OutboundReview, approvedDigest string) error {
	if review.SchemaVersion != OutboundReviewSchemaVersion {
		return fmt.Errorf("unsupported outbound review schema version %d", review.SchemaVersion)
	}
	if !review.Allowed {
		return fmt.Errorf("planning outbound review is denied: %s", strings.Join(review.Denials, "; "))
	}
	want, err := outboundReviewDigest(review)
	if err != nil {
		return err
	}
	if !validDigest(want) || !validDigest(review.Digest) || !validDigest(approvedDigest) {
		return fmt.Errorf("planning outbound approval digest is malformed")
	}
	if subtle.ConstantTimeCompare([]byte(want), []byte(review.Digest)) != 1 {
		return fmt.Errorf("planning outbound review changed after its digest was computed")
	}
	if subtle.ConstantTimeCompare([]byte(want), []byte(approvedDigest)) != 1 {
		return fmt.Errorf("planning outbound approval does not match this review")
	}
	return nil
}

func outboundReviewDigest(review OutboundReview) (string, error) {
	review.Digest = ""
	raw, err := json.Marshal(review)
	if err != nil {
		return "", fmt.Errorf("marshal planning outbound review: %w", err)
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func outboundScanText(preview Preview) string {
	var builder strings.Builder
	for _, write := range preview.Writes {
		builder.WriteString(string(write.LocalField))
		builder.WriteByte('\t')
		builder.WriteString(write.RemoteField)
		builder.WriteByte('\t')
		builder.WriteString(write.Value)
		builder.WriteByte('\n')
	}
	for _, relation := range preview.Relations {
		builder.WriteString(string(relation.LocalRelation))
		builder.WriteByte('\t')
		builder.WriteString(relation.RemoteType)
		builder.WriteByte('\t')
		builder.WriteString(relation.Target.Project)
		builder.WriteByte('/')
		builder.WriteString(string(relation.Target.Kind))
		builder.WriteByte('/')
		builder.WriteString(relation.Target.ID)
		builder.WriteByte('\n')
	}
	return builder.String()
}

func validVisibility(visibility collabsync.Visibility) bool {
	return visibility == collabsync.VisibilityPrivate ||
		visibility == collabsync.VisibilityProject ||
		visibility == collabsync.VisibilityShared
}

func visibilityRank(visibility collabsync.Visibility) int {
	switch visibility {
	case collabsync.VisibilityPrivate:
		return 0
	case collabsync.VisibilityProject:
		return 1
	case collabsync.VisibilityShared:
		return 2
	default:
		return 3
	}
}

func stableUnique(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
