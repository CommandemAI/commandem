package planningsync

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func TestOutboundReviewDefaultsLocalOnlyAndRefusesIncognito(t *testing.T) {
	preview := privacyTestPreview(t)
	base := PrivacyReviewInput{
		ProjectPolicy:         privacy.ProjectPolicy{Classification: privacy.ClassificationInternal},
		ProviderPosture:       privacy.StatusLocal,
		SourceVisibility:      collabsync.VisibilityProject,
		DestinationVisibility: collabsync.VisibilityProject,
	}

	localOnly, err := ReviewOutbound(preview, base)
	if err != nil {
		t.Fatal(err)
	}
	if localOnly.SyncPosture != SyncPostureLocalOnly || localOnly.Allowed || !containsText(localOnly.Denials, "local-only") {
		t.Fatalf("zero-value sync posture did not fail closed: %+v", localOnly)
	}
	if err := VerifyOutboundApproval(localOnly, localOnly.Digest); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("denied local-only review was approved: %v", err)
	}

	base.SyncPosture = SyncPostureBound
	base.PrivacyMode = privacy.ModeIncognito
	incognito, err := ReviewOutbound(preview, base)
	if err != nil {
		t.Fatal(err)
	}
	if incognito.Allowed || !containsText(incognito.Denials, "Incognito") {
		t.Fatalf("Incognito sync was not refused: %+v", incognito)
	}
}

func TestOutboundReviewShowsAndBindsExactAudienceAndFields(t *testing.T) {
	preview := privacyTestPreview(t)
	review, err := ReviewOutbound(preview, PrivacyReviewInput{
		SyncPosture:           SyncPostureBound,
		PrivacyMode:           privacy.ModeStandard,
		ProjectPolicy:         privacy.ProjectPolicy{Classification: privacy.ClassificationInternal},
		ProviderPosture:       privacy.StatusLocal,
		SourceVisibility:      collabsync.VisibilityProject,
		DestinationVisibility: collabsync.VisibilityProject,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !review.Allowed || len(review.Denials) != 0 {
		t.Fatalf("safe review denied: %+v", review)
	}
	wantAudience := OutboundAudience{
		Provider: "example", Account: "work", Profile: "default",
		RemoteContainer: "TEAM", Visibility: collabsync.VisibilityProject,
	}
	if review.Audience != wantAudience {
		t.Fatalf("audience = %+v, want %+v", review.Audience, wantAudience)
	}
	if !reflect.DeepEqual(review.Writes, preview.Writes) || !reflect.DeepEqual(review.Relations, preview.Relations) {
		t.Fatalf("review changed exact writes: review=%+v preview=%+v", review, preview)
	}
	if err := VerifyOutboundApproval(review, review.Digest); err != nil {
		t.Fatalf("exact review approval refused: %v", err)
	}

	tampered := review
	tampered.Audience.RemoteContainer = "OTHER"
	if err := VerifyOutboundApproval(tampered, review.Digest); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("audience tampering accepted: %v", err)
	}
	tampered = review
	tampered.Writes = append([]FieldWrite(nil), review.Writes...)
	tampered.Writes[0].Value = "different"
	if err := VerifyOutboundApproval(tampered, review.Digest); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("field tampering accepted: %v", err)
	}

	raw, err := json.Marshal(review)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "provider.invalid") {
		t.Fatalf("outbound review retained endpoint: %s", raw)
	}
}

func TestOutboundReviewPreservesPrivateResources(t *testing.T) {
	preview := privacyTestPreview(t)
	input := PrivacyReviewInput{
		SyncPosture:           SyncPostureBound,
		ProjectPolicy:         privacy.ProjectPolicy{Classification: privacy.ClassificationConfidential},
		ProviderPosture:       privacy.StatusLocal,
		SourceVisibility:      collabsync.VisibilityPrivate,
		DestinationVisibility: collabsync.VisibilityPrivate,
	}
	review, err := ReviewOutbound(preview, input)
	if err != nil || !review.Allowed {
		t.Fatalf("proven private destination refused: review=%+v err=%v", review, err)
	}

	shared := input
	shared.DestinationVisibility = collabsync.VisibilityShared
	review, err = ReviewOutbound(preview, shared)
	if err != nil {
		t.Fatal(err)
	}
	if review.Allowed || !containsText(review.Denials, "less restrictive") || !containsText(review.Denials, "private destination") {
		t.Fatalf("private-to-shared downgrade accepted: %+v", review)
	}

	unproven := preview
	unproven.PrivateResources = collabsync.Capability{Support: collabsync.SupportPartial, Reason: "provider cannot prove inherited access controls"}
	digest, err := previewDigest(unproven)
	if err != nil {
		t.Fatal(err)
	}
	unproven.Digest = digest
	review, err = ReviewOutbound(unproven, input)
	if err != nil {
		t.Fatal(err)
	}
	if review.Allowed || !containsText(review.Denials, "does not prove private-resource") {
		t.Fatalf("unproven private-resource support accepted: %+v", review)
	}
}

func TestOutboundReviewUsesPrivacyScanAndRequiresAcknowledgement(t *testing.T) {
	preview := privacyTestPreview(t)
	preview.Writes = append([]FieldWrite(nil), preview.Writes...)
	preview.Writes[0].Value = "synthetic sensitive identifier 123-45-6789"
	digest, err := previewDigest(preview)
	if err != nil {
		t.Fatal(err)
	}
	preview.Digest = digest
	input := PrivacyReviewInput{
		SyncPosture:           SyncPostureBound,
		ProjectPolicy:         privacy.ProjectPolicy{Classification: privacy.ClassificationInternal},
		ProviderPosture:       privacy.StatusLocal,
		SourceVisibility:      collabsync.VisibilityProject,
		DestinationVisibility: collabsync.VisibilityProject,
	}
	review, err := ReviewOutbound(preview, input)
	if err != nil {
		t.Fatal(err)
	}
	if review.Decision.Decision != privacy.DecisionRequireAck || review.Allowed || !containsText(review.Denials, "acknowledgement") {
		t.Fatalf("sensitive send did not require review: %+v", review)
	}
	input.Acknowledged = true
	review, err = ReviewOutbound(preview, input)
	if err != nil || !review.Allowed {
		t.Fatalf("acknowledged internal send remained denied: review=%+v err=%v", review, err)
	}
}

func TestOutboundReviewRefusesFabricatedIdentityAuthorityAndEndpoint(t *testing.T) {
	base := privacyTestPreview(t)
	input := PrivacyReviewInput{
		SyncPosture:           SyncPostureBound,
		ProjectPolicy:         privacy.ProjectPolicy{Classification: privacy.ClassificationInternal},
		ProviderPosture:       privacy.StatusLocal,
		SourceVisibility:      collabsync.VisibilityProject,
		DestinationVisibility: collabsync.VisibilityProject,
	}

	profileless := base
	profileless.Connection.Profile = ""
	profileless.Digest, _ = previewDigest(profileless)
	if _, err := ReviewOutbound(profileless, input); err == nil || !strings.Contains(err.Error(), "Profile") {
		t.Fatalf("self-digested profile-less preview accepted: %v", err)
	}

	external := base
	external.Authority = AuthorityExternalPrimary
	external.Digest, _ = previewDigest(external)
	review, err := ReviewOutbound(external, input)
	if err != nil {
		t.Fatal(err)
	}
	if review.Allowed || !containsText(review.Denials, "external-primary") {
		t.Fatalf("fabricated external-primary preview gained direct authority: %+v", review)
	}

	secretEndpoint := base
	secretEndpoint.Connection.Endpoint = "https://provider.invalid/api?token=do-not-echo"
	secretEndpoint.Digest, _ = previewDigest(secretEndpoint)
	_, err = ReviewOutbound(secretEndpoint, input)
	if err == nil || !strings.Contains(err.Error(), "must not contain") || strings.Contains(err.Error(), "do-not-echo") {
		t.Fatalf("unsafe endpoint error = %v", err)
	}
}

func privacyTestPreview(t *testing.T) Preview {
	t.Helper()
	binding := testBinding()
	binding.Connection.Endpoint = "https://provider.invalid/api"
	source := PlanningObject{
		Ref:       ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-private"},
		Revision:  "local:privacy:1",
		Fields:    map[Field]string{FieldTitle: "Privacy boundary", FieldStatus: "now"},
		Relations: []Relation{{Kind: RelationRelated, Target: ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-related"}}},
	}
	preview, err := PreviewProjection(source, binding, testCapabilities(), OperationUpdate)
	if err != nil {
		t.Fatal(err)
	}
	return preview
}

func containsText(values []string, want string) bool {
	for _, value := range values {
		if strings.Contains(value, want) {
			return true
		}
	}
	return false
}
