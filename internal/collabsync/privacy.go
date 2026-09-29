package collabsync

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const OutboundReviewSchemaVersion = 1

// SyncPosture is deliberately local-only by default. Authorizing a provider
// account never opts Notes or Comments into synchronization by side effect.
type SyncPosture string

const (
	SyncPostureLocalOnly SyncPosture = "local_only"
	SyncPostureBound     SyncPosture = "bound"
)

// ProviderRetention is the disclosed provider-side retention class. It is a
// bounded label rather than provider policy prose so reviews and receipts
// cannot become a path for content or credential persistence.
type ProviderRetention string

const (
	RetentionProviderManaged ProviderRetention = "provider_managed"
	RetentionLocalFilesystem ProviderRetention = "local_filesystem"
	RetentionUnknown         ProviderRetention = "unknown"
)

type PrivacyReviewInput struct {
	SyncPosture           SyncPosture           `json:"sync_posture,omitempty"`
	PrivacyMode           privacy.Mode          `json:"privacy_mode,omitempty"`
	ProjectPolicy         privacy.ProjectPolicy `json:"project_policy"`
	ProviderPosture       privacy.Status        `json:"provider_posture"`
	DestinationVisibility Visibility            `json:"destination_visibility"`
	ProviderRetention     ProviderRetention     `json:"provider_retention"`
	PrivateResources      Capability            `json:"private_resources"`
	Acknowledged          bool                  `json:"acknowledged"`
	PrivateSyncEnabled    bool                  `json:"private_sync_enabled"`
}

type OutboundAudience struct {
	Provider        string     `json:"provider"`
	Account         string     `json:"account"`
	Profile         string     `json:"profile"`
	RemoteContainer string     `json:"remote_container"`
	Visibility      Visibility `json:"visibility"`
}

type RetentionDisclosure struct {
	Provider     ProviderRetention `json:"provider"`
	LocalPayload string            `json:"local_payload"`
	AuditReceipt string            `json:"audit_receipt"`
}

// CapabilityAudit is the content-free subset copied into durable operations
// and receipts. Its digest detects state-file substitution independently of
// the content-bearing Preview payload.
type CapabilityAudit struct {
	SchemaVersion     int                    `json:"schema_version"`
	PrivacyMode       privacy.Mode           `json:"privacy_mode"`
	Decision          privacy.DecisionName   `json:"decision"`
	Classification    privacy.Classification `json:"classification"`
	FindingCount      int                    `json:"finding_count"`
	RestrictedContext bool                   `json:"restricted_context"`
	AudienceDigest    string                 `json:"audience_digest"`
	Retention         RetentionDisclosure    `json:"retention"`
	Digest            string                 `json:"digest"`
}

// OutboundReview binds the Data Use Gate to one exact projection and
// destination. Writes are present for the human review but are never copied
// into CapabilityAudit or a receipt.
type OutboundReview struct {
	SchemaVersion      int                 `json:"schema_version"`
	SyncPosture        SyncPosture         `json:"sync_posture"`
	PrivacyMode        privacy.Mode        `json:"privacy_mode"`
	BindingID          string              `json:"binding_id"`
	SourceKind         ArtifactKind        `json:"source_kind"`
	SourceID           string              `json:"source_id"`
	SourceRevision     string              `json:"source_revision"`
	Operation          Operation           `json:"operation"`
	PreviewDigest      string              `json:"preview_digest"`
	Audience           OutboundAudience    `json:"audience"`
	Direction          Direction           `json:"direction"`
	Authority          AuthorityMode       `json:"authority"`
	MappingVersion     string              `json:"mapping_version"`
	CapabilityEvidence string              `json:"capability_evidence"`
	PrivateResources   Capability          `json:"private_resources"`
	SourceVisibility   Visibility          `json:"source_visibility"`
	Writes             []FieldWrite        `json:"writes"`
	Decision           privacy.Decision    `json:"decision"`
	Acknowledged       bool                `json:"acknowledged"`
	PrivateSyncEnabled bool                `json:"private_sync_enabled"`
	Retention          RetentionDisclosure `json:"retention"`
	Audit              CapabilityAudit     `json:"audit"`
	Allowed            bool                `json:"allowed"`
	Denials            []string            `json:"denials"`
	Digest             string              `json:"digest"`
}

func EffectiveSyncPosture(posture SyncPosture) SyncPosture {
	if posture == "" {
		return SyncPostureLocalOnly
	}
	return posture
}

func ReviewOutbound(preview Preview, capabilityRevision string, input PrivacyReviewInput) (OutboundReview, error) {
	if err := ValidatePreviewForPush(preview); err != nil {
		return OutboundReview{}, err
	}
	mode, err := privacy.ParseMode(string(input.PrivacyMode))
	if err != nil {
		return OutboundReview{}, err
	}
	posture := EffectiveSyncPosture(input.SyncPosture)
	if posture != SyncPostureLocalOnly && posture != SyncPostureBound {
		return OutboundReview{}, fmt.Errorf("invalid collaboration sync posture %q", posture)
	}
	if !validVisibility(input.DestinationVisibility) {
		return OutboundReview{}, fmt.Errorf("invalid destination visibility %q", input.DestinationVisibility)
	}
	if !validProviderRetention(input.ProviderRetention) {
		return OutboundReview{}, fmt.Errorf("invalid provider retention disclosure %q", input.ProviderRetention)
	}
	if err := ValidateCapability(input.PrivateResources); err != nil {
		return OutboundReview{}, fmt.Errorf("private-resource capability: %w", err)
	}
	capabilityRevision = strings.TrimSpace(capabilityRevision)
	if capabilityRevision == "" {
		return OutboundReview{}, fmt.Errorf("capability evidence is required")
	}

	scan, err := privacy.ScanText(outboundScanText(preview), input.ProjectPolicy)
	if err != nil {
		return OutboundReview{}, fmt.Errorf("scan collaboration projection: %w", err)
	}
	decision := privacy.EvaluateProject(input.ProjectPolicy, input.ProviderPosture, scan)
	decision, err = privacy.ApplyMode(decision, mode)
	if err != nil {
		return OutboundReview{}, err
	}
	audience := OutboundAudience{Provider: preview.Connection.Provider, Account: preview.Connection.Account, Profile: preview.Connection.Profile, RemoteContainer: preview.RemoteContainer, Visibility: input.DestinationVisibility}
	retention := RetentionDisclosure{Provider: input.ProviderRetention, LocalPayload: "mode_0600_until_explicit_deletion", AuditReceipt: "content_free_durable"}
	review := OutboundReview{
		SchemaVersion: OutboundReviewSchemaVersion, SyncPosture: posture, PrivacyMode: mode,
		BindingID: preview.BindingID, SourceKind: preview.SourceKind, SourceID: preview.SourceID,
		SourceRevision: preview.SourceRevision, Operation: preview.Operation, PreviewDigest: preview.Digest,
		Audience: audience, Direction: preview.Direction, Authority: preview.Authority,
		MappingVersion: preview.MappingVersion, CapabilityEvidence: capabilityRevision, PrivateResources: input.PrivateResources,
		SourceVisibility: preview.Egress.Visibility, Writes: cloneFieldWrites(preview.Writes),
		Decision: decision, Acknowledged: input.Acknowledged, PrivateSyncEnabled: input.PrivateSyncEnabled,
		Retention: retention, Denials: []string{},
	}
	if posture == SyncPostureLocalOnly {
		review.Denials = append(review.Denials, "collaboration object is local-only; create an explicit binding before sync")
	}
	if mode == privacy.ModeIncognito {
		review.Denials = append(review.Denials, "Incognito refuses collaboration persistence and synchronization")
	}
	if decision.Decision == privacy.DecisionBlock {
		review.Denials = append(review.Denials, decision.Reason)
	}
	if decision.Decision == privacy.DecisionRequireAck && !input.Acknowledged {
		review.Denials = append(review.Denials, "privacy decision requires explicit acknowledgement")
	}
	if visibilityRank(input.DestinationVisibility) > visibilityRank(preview.Egress.Visibility) {
		review.Denials = append(review.Denials, "destination visibility is less restrictive than the source")
	}
	if preview.Egress.Visibility == VisibilityPrivate && !input.PrivateSyncEnabled {
		review.Denials = append(review.Denials, "private collaboration sync requires explicit enablement")
	}
	if preview.Egress.Visibility == VisibilityPrivate && input.PrivateResources.Support != SupportSupported {
		review.Denials = append(review.Denials, "provider capability does not prove private-resource preservation")
	}
	review.Denials = stableUniqueStrings(review.Denials)
	review.Allowed = len(review.Denials) == 0
	audienceDigest, err := digestJSON(audience)
	if err != nil {
		return OutboundReview{}, err
	}
	review.Audit = CapabilityAudit{SchemaVersion: 1, PrivacyMode: mode, Decision: decision.Decision, Classification: decision.Classification, FindingCount: decision.FindingCount, RestrictedContext: decision.RestrictedContext, AudienceDigest: audienceDigest, Retention: retention}
	review.Audit.Digest, err = capabilityAuditDigest(review.Audit)
	if err != nil {
		return OutboundReview{}, err
	}
	review.Digest, err = outboundReviewDigest(review)
	return review, err
}

func cloneFieldWrites(values []FieldWrite) []FieldWrite {
	if values == nil {
		return nil
	}
	out := make([]FieldWrite, len(values))
	copy(out, values)
	return out
}

func VerifyOutboundApproval(review OutboundReview, preview Preview, approvedDigest string) error {
	if review.SchemaVersion != OutboundReviewSchemaVersion {
		return fmt.Errorf("unsupported collaboration review schema version %d", review.SchemaVersion)
	}
	if !review.Allowed {
		return fmt.Errorf("collaboration outbound review is denied: %s", strings.Join(review.Denials, "; "))
	}
	if review.BindingID != preview.BindingID || review.SourceKind != preview.SourceKind || review.SourceID != preview.SourceID || review.SourceRevision != preview.SourceRevision || review.Operation != preview.Operation || review.PreviewDigest != preview.Digest || review.Audience.Provider != preview.Connection.Provider || review.Audience.Account != preview.Connection.Account || review.Audience.Profile != preview.Connection.Profile || review.Audience.RemoteContainer != preview.RemoteContainer || review.Direction != preview.Direction || review.Authority != preview.Authority || review.MappingVersion != preview.MappingVersion || review.SourceVisibility != preview.Egress.Visibility || canonicalJSON(review.Writes) != canonicalJSON(preview.Writes) {
		return fmt.Errorf("collaboration outbound review does not match the preview")
	}
	want, err := outboundReviewDigest(review)
	if err != nil {
		return err
	}
	auditWant, err := capabilityAuditDigest(review.Audit)
	if err != nil {
		return err
	}
	if !validProofDigest(want) || !validProofDigest(review.Digest) || !validProofDigest(approvedDigest) || subtle.ConstantTimeCompare([]byte(want), []byte(review.Digest)) != 1 || subtle.ConstantTimeCompare([]byte(want), []byte(approvedDigest)) != 1 || subtle.ConstantTimeCompare([]byte(auditWant), []byte(review.Audit.Digest)) != 1 {
		return fmt.Errorf("collaboration outbound approval does not match this review")
	}
	return nil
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
	return builder.String()
}

func validProviderRetention(value ProviderRetention) bool {
	return value == RetentionProviderManaged || value == RetentionLocalFilesystem || value == RetentionUnknown
}

func visibilityRank(value Visibility) int {
	switch value {
	case VisibilityPrivate:
		return 0
	case VisibilityProject:
		return 1
	case VisibilityShared:
		return 2
	default:
		return 3
	}
}

func stableUniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out
}

func outboundReviewDigest(review OutboundReview) (string, error) {
	review.Digest = ""
	return digestJSON(review)
}

func capabilityAuditDigest(audit CapabilityAudit) (string, error) {
	audit.Digest = ""
	return digestJSON(audit)
}

func digestJSON(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}
