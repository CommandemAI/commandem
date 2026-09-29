package collabsync

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReviewOutboundDisclosesExactAudienceRetentionAndFailsClosed(t *testing.T) {
	store, _, binding, caps := newOperationsFixture(t, DirectionPush)
	preview := previewFixture(t, store, binding, caps, OperationCreate)
	input := allowedPrivacyInput(preview.Egress.Visibility)
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, input)
	if err != nil {
		t.Fatal(err)
	}
	if !review.Allowed || review.Audience.Provider != binding.Connection.Provider || review.Audience.Account != binding.Connection.Account || review.Audience.Profile != binding.Connection.Profile || review.Audience.RemoteContainer != binding.RemoteContainer || review.Retention.Provider != RetentionProviderManaged || review.Retention.LocalPayload != "mode_0600_until_explicit_deletion" || review.Audit.AudienceDigest == "" {
		t.Fatalf("review disclosure = %+v", review)
	}
	if err := VerifyOutboundApproval(review, preview, review.Digest); err != nil {
		t.Fatal(err)
	}

	localOnly := input
	localOnly.SyncPosture = ""
	denied, err := ReviewOutbound(preview, caps.EvidenceRevision, localOnly)
	if err != nil || denied.Allowed || !strings.Contains(strings.Join(denied.Denials, " "), "local-only") {
		t.Fatalf("local-only review=%+v err=%v", denied, err)
	}
	if err := VerifyOutboundApproval(denied, preview, denied.Digest); err == nil {
		t.Fatal("denied review verified")
	}
}

func TestReviewOutboundBlocksCredentialMaterialWithoutLeakingItIntoAudit(t *testing.T) {
	store, _, binding, caps := newOperationsFixture(t, DirectionPush)
	source := testCommentSource()
	secret := "ghp_" + "1234567890" + "abcdefghijklmnopqrstuvwxyz"
	source.Body = "credential " + secret
	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, allowedPrivacyInput(source.Visibility))
	if err != nil {
		t.Fatal(err)
	}
	if review.Allowed || review.Decision.FindingCount == 0 || !strings.Contains(strings.Join(review.Denials, " "), "credential-like") {
		t.Fatalf("credential review=%+v", review)
	}
	audit, _ := json.Marshal(review.Audit)
	if strings.Contains(string(audit), secret) {
		t.Fatal("credential entered content-free audit")
	}
	if verifyErr := VerifyOutboundApproval(review, preview, review.Digest); verifyErr == nil || strings.Contains(verifyErr.Error(), secret) {
		t.Fatalf("credential verification error=%v", verifyErr)
	}
}

func TestPrivateSyncRequiresExplicitOptInAndCapabilityProof(t *testing.T) {
	store, _, binding, caps := newOperationsFixture(t, DirectionPush)
	source := testCommentSource()
	source.Visibility = VisibilityPrivate
	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	input := allowedPrivacyInput(VisibilityPrivate)
	input.PrivateSyncEnabled = false
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, input)
	if err != nil || review.Allowed || !strings.Contains(strings.Join(review.Denials, " "), "explicit enablement") {
		t.Fatalf("private default review=%+v err=%v", review, err)
	}
	input.PrivateSyncEnabled = true
	input.PrivateResources = Capability{Support: SupportUnsupported, Reason: "fixture has no private ACL"}
	review, err = ReviewOutbound(preview, caps.EvidenceRevision, input)
	if err != nil || review.Allowed || !strings.Contains(strings.Join(review.Denials, " "), "private-resource") {
		t.Fatalf("private capability review=%+v err=%v", review, err)
	}
}

func TestReviewedDeliveryReceiptIsContentAndCredentialFree(t *testing.T) {
	store, _, binding, caps := newOperationsFixture(t, DirectionPush)
	preview := previewFixture(t, store, binding, caps, OperationCreate)
	if _, _, err := store.Enqueue(preview, caps.EvidenceRevision); err == nil {
		t.Fatal("preview-only enqueue bypassed privacy review")
	}
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, allowedPrivacyInput(preview.Egress.Visibility))
	if err != nil {
		t.Fatal(err)
	}
	tampered := review
	tampered.Audit.FindingCount++
	if _, _, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, tampered, review.Digest); err == nil {
		t.Fatal("tampered content-free audit was accepted")
	}
	if _, _, err := enqueueApproved(t, store, preview, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	claimed, found, err := store.ClaimDue(RetryPolicy{})
	if err != nil || !found {
		t.Fatalf("claim found=%v err=%v", found, err)
	}
	if err := store.CompletePush(claimed.ID, claimed.LeaseID, PushResult{RemoteID: "remote-safe"}); err != nil {
		t.Fatal(err)
	}
	state, _, err := store.Load()
	if err != nil || len(state.CapabilityReceipts) != 1 || state.CapabilityReceipts[0].Audit == nil {
		t.Fatalf("receipts=%+v err=%v", state.CapabilityReceipts, err)
	}
	receipt, _ := json.Marshal(state.CapabilityReceipts[0])
	for _, forbidden := range []string{preview.Writes[0].Value, "COLLAB_TEST_KEY", "credential"} {
		if forbidden != "" && strings.Contains(string(receipt), forbidden) {
			t.Fatalf("receipt leaked %q: %s", forbidden, receipt)
		}
	}
	mode, err := store.StateFileMode()
	if err != nil || mode != 0o600 {
		t.Fatalf("operations mode=%o err=%v", mode, err)
	}
}

func TestConnectionEndpointRejectsCredentialMaterialWithoutEcho(t *testing.T) {
	binding := testBinding(ArtifactComment)
	secret := "top-secret"
	binding.ID = "credential-endpoint"
	binding.Connection.Endpoint = "https://owner:" + secret + "@example.com/api?token=" + secret
	err := ValidateBinding(binding)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("endpoint rejection=%v", err)
	}
}
