package collabsync

import (
	"errors"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const NativeSavedLocalMarkdownCommentDeliverySchemaVersion = 1

// NativeSavedLocalMarkdownCommentDeliveryRequest selects one current native
// Comment and one saved destination. NativeSource.PrivacyMode is the only
// privacy authority; there is no caller-supplied Source or binding override.
type NativeSavedLocalMarkdownCommentDeliveryRequest struct {
	SchemaVersion      int                        `json:"schema_version"`
	BindingID          string                     `json:"binding_id"`
	ContractDigest     string                     `json:"contract_digest"`
	NativeSource       NativeSourceCaptureRequest `json:"native_source"`
	Acknowledged       bool                       `json:"acknowledged"`
	PrivateSyncEnabled bool                       `json:"private_sync_enabled"`
}

// InspectNativeSavedLocalMarkdownCommentDelivery composes the strict native
// capture and saved-delivery readers without recovery, writes, destination
// access, or provider work. The returned capture and plan own separate Source
// slices. A denied outbound review remains visible in the returned plan.
//
// The capture records one native read, not an atomic cross-store snapshot or
// authenticated delivery proof. It is separate from the existing delivery
// approval. Applying that plan delivers its reviewed snapshot and does not
// recheck native currency; a later native edit requires a new preview to send
// the edited version. Any refusal returns neither a partial capture nor plan.
func InspectNativeSavedLocalMarkdownCommentDelivery(nativeStore *NativeStore, operationsStore *OperationsStore, request NativeSavedLocalMarkdownCommentDeliveryRequest) (NativeSourceCapture, SavedLocalMarkdownCommentDeliveryPlan, error) {
	if err := ValidateNativeSavedLocalMarkdownCommentDeliveryRequest(request); err != nil {
		return NativeSourceCapture{}, SavedLocalMarkdownCommentDeliveryPlan{}, err
	}
	// Validation has already accepted this exact privacy value. Normalize it
	// for both readers without adding another authority or locating stores.
	mode, _ := privacy.ParseMode(string(request.NativeSource.PrivacyMode))
	selector := request.NativeSource
	selector.PrivacyMode = mode
	capture, err := InspectNativeSource(nativeStore, selector)
	if err != nil {
		return NativeSourceCapture{}, SavedLocalMarkdownCommentDeliveryPlan{}, err
	}
	plan, err := InspectSavedLocalMarkdownCommentDelivery(operationsStore, SavedLocalMarkdownCommentRequest{
		SchemaVersion:      SavedLocalMarkdownCommentSchemaVersion,
		BindingID:          request.BindingID,
		ContractDigest:     request.ContractDigest,
		Source:             capture.Source,
		PrivacyMode:        mode,
		Acknowledged:       request.Acknowledged,
		PrivateSyncEnabled: request.PrivateSyncEnabled,
	})
	if err != nil {
		return NativeSourceCapture{}, SavedLocalMarkdownCommentDeliveryPlan{}, err
	}
	return capture, plan, nil
}

// ValidateNativeSavedLocalMarkdownCommentDeliveryRequest checks the complete
// selector without filesystem access. Callers must use it before locating
// default stores, because a support-directory locator can migrate legacy state.
// Incognito refuses before schema or identity validation; errors never echo
// imported values. Acceptance permits inspection, not outbound approval.
func ValidateNativeSavedLocalMarkdownCommentDeliveryRequest(request NativeSavedLocalMarkdownCommentDeliveryRequest) error {
	mode, err := privacy.ParseMode(string(request.NativeSource.PrivacyMode))
	if err != nil {
		return errors.New("native saved Local Markdown Comment delivery preview privacy mode is unsupported")
	}
	if mode == privacy.ModeIncognito {
		return errors.New("Incognito refuses native saved Local Markdown Comment delivery preview")
	}
	if request.SchemaVersion != NativeSavedLocalMarkdownCommentDeliverySchemaVersion {
		return errors.New("native saved Local Markdown Comment delivery preview request schema is unsupported")
	}
	if !validLocalMarkdownSetupIdentity(request.BindingID) || !validProofDigest(request.ContractDigest) {
		return errors.New("native saved Local Markdown Comment delivery preview requires exact binding identity and stored contract digest")
	}
	selector := request.NativeSource
	selector.PrivacyMode = mode
	if err := validateNativeSourceCaptureRequest(selector); err != nil {
		return err
	}
	if selector.ArtifactKind != ArtifactComment {
		return errors.New("native saved Local Markdown Comment delivery preview requires a Comment selector")
	}
	return nil
}
