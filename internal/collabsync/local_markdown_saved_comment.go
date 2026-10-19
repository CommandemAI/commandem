package collabsync

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const SavedLocalMarkdownCommentSchemaVersion = 1

// SavedLocalMarkdownCommentRequest selects captured saved configuration, not
// an account, directory or mapping override. This first unit only previews a
// local top-level Comment create; it cannot approve or apply a write.
type SavedLocalMarkdownCommentRequest struct {
	SchemaVersion      int          `json:"schema_version"`
	BindingID          string       `json:"binding_id"`
	ContractDigest     string       `json:"contract_digest"`
	Source             Source       `json:"source"`
	PrivacyMode        privacy.Mode `json:"privacy_mode"`
	Acknowledged       bool         `json:"acknowledged"`
	PrivateSyncEnabled bool         `json:"private_sync_enabled"`
}

type SavedLocalMarkdownCommentPlan struct {
	SchemaVersion         int                              `json:"schema_version"`
	Request               SavedLocalMarkdownCommentRequest `json:"request"`
	Binding               CapabilityBinding                `json:"binding"`
	BindingSnapshotDigest string                           `json:"binding_snapshot_digest"`
	Preview               Preview                          `json:"preview"`
	Review                OutboundReview                   `json:"review"`
	Digest                string                           `json:"digest"`
	ApplyAvailable        bool                             `json:"apply_available"`
	Disclosures           []string                         `json:"disclosures"`
}

// PrepareSavedLocalMarkdownComment accepts captured evidence. It does not
// establish that the binding is still current, open a destination, construct an
// adapter, save configuration, queue content or provide an apply approval.
func PrepareSavedLocalMarkdownComment(binding CapabilityBinding, request SavedLocalMarkdownCommentRequest) (SavedLocalMarkdownCommentPlan, error) {
	mode, err := validateSavedLocalMarkdownCommentRequest(request)
	if err != nil {
		return SavedLocalMarkdownCommentPlan{}, err
	}
	contract, err := validateSavedLocalMarkdownCommentBinding(binding, request)
	if err != nil {
		return SavedLocalMarkdownCommentPlan{}, err
	}
	if request.Source.Target.ProjectID != binding.LocalProject {
		return SavedLocalMarkdownCommentPlan{}, errors.New("saved Local Markdown Comment preview requires the exact saved project identity")
	}

	// Validate before copying or JSON encoding: encoding/json would otherwise
	// replace invalid string bytes, changing the evidence into a valid-looking
	// but different source or binding. Raw contract spelling is separately
	// checked by the strict owned decoder above.
	request.Source = copySavedLocalMarkdownCommentSource(request.Source)
	request.PrivacyMode = mode
	ownedBinding := cloneCapabilityBinding(binding)
	caps, _, err := markdownFileCapabilities(binding.Provider)
	if err != nil {
		return SavedLocalMarkdownCommentPlan{}, err
	}
	preview, err := PreviewProjection(request.Source, contract, caps, OperationCreate)
	if err != nil {
		return SavedLocalMarkdownCommentPlan{}, errors.New("saved Local Markdown Comment preview cannot project the captured source")
	}
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, PrivacyReviewInput{
		SyncPosture: SyncPostureBound, PrivacyMode: mode,
		ProjectPolicy:   privacy.ProjectPolicy{Classification: privacy.ClassificationInternal},
		ProviderPosture: privacy.StatusLocal, DestinationVisibility: request.Source.Visibility,
		ProviderRetention: RetentionLocalFilesystem, PrivateResources: Capability{Support: SupportSupported},
		Acknowledged: request.Acknowledged, PrivateSyncEnabled: request.PrivateSyncEnabled,
	})
	if err != nil {
		return SavedLocalMarkdownCommentPlan{}, errors.New("saved Local Markdown Comment preview cannot review the captured source")
	}
	bindingRaw, err := json.Marshal(ownedBinding)
	if err != nil {
		return SavedLocalMarkdownCommentPlan{}, errors.New("saved Local Markdown Comment preview cannot encode its binding snapshot")
	}
	plan := SavedLocalMarkdownCommentPlan{
		SchemaVersion: SavedLocalMarkdownCommentSchemaVersion, Request: request,
		Binding: ownedBinding, BindingSnapshotDigest: rawDigest(bindingRaw),
		Preview: preview, Review: review, ApplyAvailable: false,
		Disclosures: []string{
			"Preview only: no Comment, configuration or destination file is written or queued; apply is unavailable.",
			"The captured saved binding and content review are separate proofs, not outbound approval or a current locked binding check.",
			"No destination is opened or provider contacted; filesystem access, account authorization and collaborator ACLs are not established.",
			"This preview contains Comment content and is for explicit review, not routine logs or receipts.",
		},
	}
	if !validProofDigest(plan.BindingSnapshotDigest) {
		return SavedLocalMarkdownCommentPlan{}, errors.New("saved Local Markdown Comment preview cannot digest its binding snapshot")
	}
	planRaw, err := json.Marshal(plan)
	if err != nil {
		return SavedLocalMarkdownCommentPlan{}, errors.New("saved Local Markdown Comment preview cannot encode its review")
	}
	// rawDigest canonicalizes JSON values. This complete semantic proof includes
	// contract, runtime flags, credential reference and stored timestamps, not
	// raw JSON whitespace/member order or a future apply authorization.
	plan.Digest = rawDigest(planRaw)
	if !validProofDigest(plan.Digest) {
		return SavedLocalMarkdownCommentPlan{}, errors.New("saved Local Markdown Comment preview cannot digest its review")
	}
	return plan, nil
}

// InspectSavedLocalMarkdownComment selects the exact saved identity through
// the strict read-only operations reader. In particular, it never calls Load:
// compatibility loading may migrate or quarantine. Retained operations state
// is read locally for validation, but no retained content enters this plan.
func InspectSavedLocalMarkdownComment(store *OperationsStore, request SavedLocalMarkdownCommentRequest) (SavedLocalMarkdownCommentPlan, error) {
	// Incognito and invalid input refuse before any persistent-state access.
	if _, err := validateSavedLocalMarkdownCommentRequest(request); err != nil {
		return SavedLocalMarkdownCommentPlan{}, err
	}
	if store == nil || strings.TrimSpace(store.path) == "" || !utf8.ValidString(store.path) {
		return SavedLocalMarkdownCommentPlan{}, errors.New("saved Local Markdown Comment preview requires an operations store path")
	}
	if err := store.checkBindingRemovalArtifacts(); err != nil {
		return SavedLocalMarkdownCommentPlan{}, errors.New("saved Local Markdown Comment preview cannot inspect operations artifacts")
	}
	state, _, err := store.readBindingRemovalState()
	if err != nil {
		return SavedLocalMarkdownCommentPlan{}, errors.New("saved Local Markdown Comment preview cannot inspect strict operations state")
	}
	binding, found := capabilityBinding(state, CollaborationCapability, request.BindingID)
	if !found {
		return SavedLocalMarkdownCommentPlan{}, errors.New("saved Local Markdown Comment preview binding was not found")
	}
	plan, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil {
		return SavedLocalMarkdownCommentPlan{}, err
	}
	if binding.Provider == ObsidianVaultFilesProvider {
		if _, err := NewConfiguredMarkdownAdapter(binding); err != nil {
			return SavedLocalMarkdownCommentPlan{}, err
		}
	}
	return plan, nil
}

// ValidateSavedLocalMarkdownCommentRequest checks only the captured request's
// pure admission prefix. It does not establish current binding eligibility or
// authorize outbound delivery.
func ValidateSavedLocalMarkdownCommentRequest(request SavedLocalMarkdownCommentRequest) error {
	_, err := validateSavedLocalMarkdownCommentRequest(request)
	return err
}

func validateSavedLocalMarkdownCommentRequest(request SavedLocalMarkdownCommentRequest) (privacy.Mode, error) {
	if !savedLocalMarkdownCommentUTF8(reflect.ValueOf(request), 0) {
		return "", errors.New("saved Local Markdown Comment preview request contains invalid UTF-8")
	}
	mode, err := privacy.ParseMode(string(request.PrivacyMode))
	if err != nil {
		return "", errors.New("saved Local Markdown Comment preview privacy mode is invalid")
	}
	if mode == privacy.ModeIncognito {
		return "", errors.New("Incognito refuses saved Local Markdown Comment preview before persistent state is read")
	}
	if request.SchemaVersion != SavedLocalMarkdownCommentSchemaVersion {
		return "", errors.New("unsupported saved Local Markdown Comment preview request schema")
	}
	if !validLocalMarkdownSetupIdentity(request.BindingID) || !validProofDigest(request.ContractDigest) {
		return "", errors.New("saved Local Markdown Comment preview requires exact binding identity and stored contract digest")
	}
	if validateSource(request.Source) != nil || request.Source.Kind != ArtifactComment || request.Source.ParentID != "" || request.Source.Tombstone || request.Source.Provenance.Origin != OriginLocal {
		return "", errors.New("saved Local Markdown Comment preview requires a valid local top-level non-tombstone Comment create")
	}
	return mode, nil
}

func validateSavedLocalMarkdownCommentBinding(binding CapabilityBinding, request SavedLocalMarkdownCommentRequest) (Binding, error) {
	if !savedLocalMarkdownCommentUTF8(reflect.ValueOf(binding), 0) {
		return Binding{}, errors.New("saved Local Markdown Comment preview binding contains invalid UTF-8")
	}
	if binding.Capability != CollaborationCapability || (binding.Provider != LocalMarkdownProvider && binding.Provider != ObsidianVaultFilesProvider) || binding.ID != request.BindingID || binding.ContractDigest != request.ContractDigest || !validProofDigest(binding.ContractDigest) {
		return Binding{}, errors.New("saved Local Markdown Comment preview requires the exact saved collaboration binding and contract digest")
	}
	for _, identity := range []string{binding.ID, binding.Account, binding.Profile, binding.LocalProject} {
		if !validLocalMarkdownSetupIdentity(identity) {
			return Binding{}, errors.New("saved Local Markdown Comment preview binding identity is invalid")
		}
	}
	if !binding.PushEnabled || binding.PullEnabled || binding.Direction != string(DirectionPush) || binding.Authority != string(AuthorityLocalPrimary) || binding.Credential.Reference != "" {
		return Binding{}, errors.New("saved Local Markdown Comment preview requires credential-free push-only local-primary configuration")
	}
	if !validLocalMarkdownSetupIdentity(binding.RemoteContainer) || !filepath.IsAbs(binding.RemoteContainer) || filepath.Clean(binding.RemoteContainer) != binding.RemoteContainer {
		return Binding{}, errors.New("saved Local Markdown Comment preview requires a clean absolute saved container")
	}
	if !validSavedLocalMarkdownCommentTimestamp(binding.CreatedAt) || !validSavedLocalMarkdownCommentTimestamp(binding.UpdatedAt) || binding.UpdatedAt.Before(binding.CreatedAt) {
		return Binding{}, errors.New("saved Local Markdown Comment preview requires valid nonzero stored timestamps")
	}
	var contract Binding
	if err := decodeBindingRemovalJSON(binding.Contract, &contract); err != nil {
		return Binding{}, errors.New("saved Local Markdown Comment preview contract is not strict configuration")
	}
	if !savedLocalMarkdownCommentUTF8(reflect.ValueOf(contract), 0) || contract.Connection.Endpoint != "" || ValidateBinding(contract) != nil || validateCapabilityBinding(binding) != nil {
		return Binding{}, errors.New("saved Local Markdown Comment preview contract metadata is invalid")
	}
	runtime, err := runtimeBindingFromCapability(binding)
	if err != nil || !reflect.DeepEqual(runtime.Binding, contract) {
		return Binding{}, errors.New("saved Local Markdown Comment preview contract disagrees with its saved envelope")
	}
	caps, mapping, err := markdownFileCapabilities(binding.Provider)
	if err != nil || binding.CapabilityRevision != caps.EvidenceRevision || !reflect.DeepEqual(contract.Mapping, mapping) {
		return Binding{}, errors.New("saved Local Markdown Comment preview requires current Local Markdown mapping and capability evidence")
	}
	if binding.Provider == ObsidianVaultFilesProvider {
		if _, _, err := configuredMarkdownContract(binding); err != nil {
			return Binding{}, err
		}
	}
	return contract, nil
}

func validSavedLocalMarkdownCommentTimestamp(value time.Time) bool {
	if value.IsZero() {
		return false
	}
	_, err := value.MarshalJSON()
	return err == nil
}

func copySavedLocalMarkdownCommentSource(source Source) Source {
	if source.Mentions != nil {
		source.Mentions = append([]MentionRef{}, source.Mentions...)
	}
	if source.Attachments != nil {
		source.Attachments = append([]AttachmentRef{}, source.Attachments...)
	}
	if source.Reactions != nil {
		source.Reactions = append([]ReactionRef{}, source.Reactions...)
	}
	return source
}

// Check every exported string and map key before JSON can substitute malformed
// input. Contract bytes additionally pass the strict decoder, which rejects
// invalid UTF-8 and unpaired UTF-16 escapes, including in object keys.
func savedLocalMarkdownCommentUTF8(value reflect.Value, depth int) bool {
	if depth > 64 {
		return false
	}
	if !value.IsValid() {
		return true
	}
	if value.Type() == reflect.TypeOf(json.RawMessage{}) {
		return utf8.Valid(value.Bytes())
	}
	switch value.Kind() {
	case reflect.String:
		return utf8.ValidString(value.String())
	case reflect.Pointer, reflect.Interface:
		return value.IsNil() || savedLocalMarkdownCommentUTF8(value.Elem(), depth+1)
	case reflect.Struct:
		for i := 0; i < value.NumField(); i++ {
			field := value.Type().Field(i)
			if field.PkgPath == "" && strings.Split(field.Tag.Get("json"), ",")[0] != "-" && !savedLocalMarkdownCommentUTF8(value.Field(i), depth+1) {
				return false
			}
		}
	case reflect.Array, reflect.Slice:
		for i := 0; i < value.Len(); i++ {
			if !savedLocalMarkdownCommentUTF8(value.Index(i), depth+1) {
				return false
			}
		}
	case reflect.Map:
		entries := value.MapRange()
		for entries.Next() {
			if !savedLocalMarkdownCommentUTF8(entries.Key(), depth+1) || !savedLocalMarkdownCommentUTF8(entries.Value(), depth+1) {
				return false
			}
		}
	}
	return true
}
