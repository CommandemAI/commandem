package collabsync

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	basestore "github.com/CommandemAI/commandem/internal/store"
)

const (
	WebDAVManagedFilesProvider         = "webdav_managed_files"
	WebDAVManagedFilesEvidenceRevision = "webdav-managed-files/v1"
	webDAVMaxFileBytes                 = 2 << 20
	webDAVMaxResources                 = 256
	webDAVMaxDeliveries                = 128
	webDAVMaxAccepted                  = 4096
)

// Credentials are resolved per HTTP request. They are never retained in the
// adapter sidecar, binding, result, or error. The resolver is a trusted caller
// boundary; this adapter does not select an ambient account or log in.
type WebDAVCredential struct{ Username, Password string }
type WebDAVCredentialResolver func(context.Context, CredentialReference) (WebDAVCredential, error)

type WebDAVManagedFilesConfig struct {
	Connection        ConnectionRef
	Collection        string
	StateDirectory    string
	Credential        CredentialReference
	ResolveCredential WebDAVCredentialResolver
	Client            *http.Client
}

// WebDAVManagedFilesAdapter synchronizes managed Notes and Comments in one
// pre-existing HTTPS collection. It deliberately has no catalog/CLI factory.
// Its local state contains only revision and hashed delivery evidence; shared
// OperationsStore remains the sole durable queue and retry owner.
type WebDAVManagedFilesAdapter struct {
	connection ConnectionRef
	credential CredentialReference
	http       *webDAVHTTP
	statePath  string
	scope      string
}

var _ ConformanceAdapter = (*WebDAVManagedFilesAdapter)(nil)

func NewWebDAVManagedFilesAdapter(config WebDAVManagedFilesConfig) (*WebDAVManagedFilesAdapter, error) {
	if config.Connection.Provider != WebDAVManagedFilesProvider || strings.TrimSpace(config.Connection.Account) == "" || strings.TrimSpace(config.Connection.Profile) == "" || config.Connection.Endpoint != config.Collection || config.Credential.Profile != config.Connection.Profile || strings.TrimSpace(config.Credential.Reference) == "" || config.ResolveCredential == nil {
		return nil, webDAVFailure(FailurePermanent, "webdav_invalid_configuration")
	}
	if validateCredentialReference(Binding{Connection: config.Connection}, config.Credential) != nil {
		return nil, webDAVFailure(FailurePermanent, "webdav_invalid_configuration")
	}
	h, err := newWebDAVHTTP(config)
	if err != nil {
		return nil, err
	}
	dir, err := filepath.Abs(config.StateDirectory)
	if err != nil || config.StateDirectory == "" {
		return nil, webDAVFailure(FailurePermanent, "webdav_invalid_state")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 {
		return nil, webDAVFailure(FailurePermanent, "webdav_invalid_state")
	}
	return &WebDAVManagedFilesAdapter{connection: config.Connection, credential: config.Credential, http: h,
		statePath: filepath.Join(dir, "webdav-revisions.json"), scope: digestBytes(mustJSON(struct {
			Connection ConnectionRef
			Credential CredentialReference
		}{config.Connection, config.Credential}))}, nil
}

func WebDAVManagedFilesCapabilities() Capabilities {
	caps := LocalMarkdownCapabilities()
	caps.Provider, caps.EvidenceRevision = WebDAVManagedFilesProvider, WebDAVManagedFilesEvidenceRevision
	for kind, resource := range caps.Resources {
		resource.RemoteKinds = []string{"webdav_" + kind.String()}
		resource.Features[FeaturePreconditions] = Capability{Support: SupportPartial, Reason: "strong ETag writes protect acknowledged baselines; reviews do not bind an expected remote ETag"}
		resource.Features[FeatureRevisionHistory] = Capability{Support: SupportUnsupported, Reason: "current managed files and tombstones do not provide immutable history or Note ancestry"}
		resource.Features[FeatureCursors] = Capability{Support: SupportPartial, Reason: "bounded snapshot pagination and full rescans, not server synchronization tokens"}
		resource.Features[FeatureWatchers] = Capability{Support: SupportUnsupported, Reason: "only explicit bounded polling is implemented"}
		resource.Features[FeaturePermissions] = Capability{Support: SupportUnsupported, Reason: "server ACLs and sharing are not inspected or changed"}
		resource.Features[FeaturePrivateResources] = Capability{Support: SupportUnsupported, Reason: "configured Basic authentication does not certify the server's private-resource policy"}
		resource.Features[FeatureOfflineWrites] = Capability{Support: SupportPartial, Reason: "the shared outbox queues offline work; HTTP delivery requires an available server"}
		caps.Resources[kind] = resource
	}
	return caps
}

func WebDAVManagedFilesMapping() MappingProfile {
	mapping := LocalMarkdownMapping()
	mapping.Version = WebDAVManagedFilesEvidenceRevision
	for kind, value := range mapping.Kinds {
		value.RemoteKind = "webdav_" + kind.String()
		mapping.Kinds[kind] = value
	}
	return mapping
}

func (a *WebDAVManagedFilesAdapter) Describe(_ context.Context, connection ConnectionRef) (Capabilities, error) {
	if a == nil || connection != a.connection {
		return Capabilities{}, webDAVFailure(FailurePermanent, "webdav_identity_mismatch")
	}
	return WebDAVManagedFilesCapabilities(), nil
}

func (a *WebDAVManagedFilesAdapter) validateBinding(binding CapabilityBinding, push bool) error {
	if a == nil || validateCapabilityBinding(binding) != nil || binding.Capability != CollaborationCapability || binding.Provider != a.connection.Provider || binding.Account != a.connection.Account || binding.Profile != a.connection.Profile || binding.Credential != a.credential || binding.RemoteContainer != a.connection.Endpoint || binding.CapabilityRevision != WebDAVManagedFilesEvidenceRevision || binding.MappingVersion != WebDAVManagedFilesEvidenceRevision || binding.Authority != string(AuthorityLocalPrimary) {
		return webDAVFailure(FailurePermanent, "webdav_invalid_binding")
	}
	var contract Binding
	if decodeOwnedMarkdownJSON(binding.Contract, &contract) != nil || webDAVExactJSONKeys(binding.Contract, reflect.TypeOf(contract)) != nil || ValidateBinding(contract) != nil || contract.ID != binding.ID || contract.Connection != a.connection || contract.LocalProjectID != binding.LocalProject || contract.RemoteContainer != binding.RemoteContainer || string(contract.Direction) != binding.Direction || string(contract.Authority) != binding.Authority || !reflect.DeepEqual(contract.Mapping, WebDAVManagedFilesMapping()) || binding.PushEnabled != (contract.Direction != DirectionPull) || binding.PullEnabled != (contract.Direction != DirectionPush) || push && !binding.PushEnabled || !push && !binding.PullEnabled {
		return webDAVFailure(FailurePermanent, "webdav_invalid_binding")
	}
	return nil
}

type webDAVAcknowledgedRevision struct {
	ETag     string `json:"etag"`
	Revision string `json:"revision"`
}
type webDAVRevisionState struct {
	SchemaVersion int                                   `json:"schema_version"`
	Scope         string                                `json:"scope"`
	Acknowledged  map[string]webDAVAcknowledgedRevision `json:"acknowledged"`
	Accepted      map[string]webDAVDelivery             `json:"accepted"`
	Reserved      map[string]string                     `json:"reserved"`
}

func webDAVFailure(kind FailureKind, code string) error {
	return &DeliveryError{Kind: kind, Code: code, Cause: errors.New(code)}
}
func webDAVStateKey(bindingID, remoteID string) string {
	return digestBytes([]byte(bindingID + "\x00" + remoteID))
}

func (a *WebDAVManagedFilesAdapter) withState(ctx context.Context, fn func(*webDAVRevisionState) error) error {
	if ctx.Err() != nil {
		return webDAVFailure(FailureTransient, "webdav_cancelled")
	}
	info, err := os.Lstat(filepath.Dir(a.statePath))
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 {
		return webDAVFailure(FailurePermanent, "webdav_invalid_state")
	}
	for _, name := range []string{a.statePath, a.statePath + ".tmp", a.statePath + ".lck"} {
		info, err := os.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || name != a.statePath+".lck" && info.Mode().Perm()&0o077 != 0 {
			return webDAVFailure(FailurePermanent, "webdav_invalid_state")
		}
	}
	release, err := basestore.Lock(a.statePath)
	if err != nil {
		return webDAVFailure(FailureTransient, "webdav_state_unavailable")
	}
	defer release()
	state := webDAVRevisionState{SchemaVersion: 1, Scope: a.scope, Acknowledged: map[string]webDAVAcknowledgedRevision{}, Accepted: map[string]webDAVDelivery{}, Reserved: map[string]string{}}
	file, err := os.Open(a.statePath)
	var raw []byte
	if err == nil {
		info, statErr := file.Stat()
		if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > webDAVMaxFileBytes {
			_ = file.Close()
			return webDAVFailure(FailurePermanent, "webdav_invalid_state")
		}
		raw, err = io.ReadAll(io.LimitReader(file, webDAVMaxFileBytes+1))
		_ = file.Close()
	}
	if err == nil {
		// Existing persistence must supply every required field. Defaults are
		// valid only for an absent sidecar, never a truncated existing one.
		state = webDAVRevisionState{}
		if len(raw) > webDAVMaxFileBytes || decodeOwnedMarkdownJSON(raw, &state) != nil || webDAVExactJSONKeys(raw, reflect.TypeOf(state)) != nil || state.SchemaVersion != 1 || state.Scope != a.scope || state.Acknowledged == nil || state.Accepted == nil || state.Reserved == nil || len(state.Acknowledged) > webDAVMaxResources || len(state.Accepted)+len(state.Reserved) > webDAVMaxAccepted {
			return webDAVFailure(FailurePermanent, "webdav_invalid_state")
		}
		for key, value := range state.Acknowledged {
			if !validProofDigest(key) || !validWebDAVETag(value.ETag) || !webDAVValidSemanticRevision(value.Revision) {
				return webDAVFailure(FailurePermanent, "webdav_invalid_state")
			}
		}
		for key, value := range state.Accepted {
			if !validProofDigest(key) || !validProofDigest(value.RequestDigest) || !validWebDAVName(value.Result.RemoteID+".md") || !webDAVValidSemanticRevision(value.Result.RemoteRevision) || value.Result.NextCursor != "" {
				return webDAVFailure(FailurePermanent, "webdav_invalid_state")
			}
		}
		for key, value := range state.Reserved {
			if !validProofDigest(key) || !validProofDigest(value) {
				return webDAVFailure(FailurePermanent, "webdav_invalid_state")
			}
			if _, ok := state.Accepted[key]; ok {
				return webDAVFailure(FailurePermanent, "webdav_invalid_state")
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return webDAVFailure(FailureTransient, "webdav_state_unavailable")
	}
	if ctx.Err() != nil {
		return webDAVFailure(FailureTransient, "webdav_cancelled")
	}
	if err := fn(&state); err != nil {
		return err
	}
	if len(state.Acknowledged) > webDAVMaxResources || len(state.Accepted)+len(state.Reserved) > webDAVMaxAccepted {
		return webDAVFailure(FailurePermanent, "webdav_state_limit")
	}
	return a.persistState(state)
}

func (a *WebDAVManagedFilesAdapter) persistState(state webDAVRevisionState) error {
	raw := append(mustJSON(state), '\n')
	if len(raw) > webDAVMaxFileBytes {
		return webDAVFailure(FailurePermanent, "webdav_state_limit")
	}
	if err := basestore.WriteAtomic(a.statePath, raw, 0o600); err != nil {
		return webDAVFailure(FailureTransient, "webdav_state_unavailable")
	}
	return nil
}

func (a *WebDAVManagedFilesAdapter) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	if err := a.validateBinding(request.Binding, true); err != nil {
		return CapabilityPushResult{}, err
	}
	var preview Preview
	if strings.TrimSpace(request.IdempotencyKey) == "" || len(request.IdempotencyKey) > 512 || len(request.Payload) > webDAVMaxFileBytes || decodeOwnedMarkdownJSON(request.Payload, &preview) != nil || webDAVExactJSONKeys(request.Payload, reflect.TypeOf(preview)) != nil || ValidatePreviewForPush(preview) != nil || request.PreviewDigest != preview.Digest || !validProofDigest(request.ReviewDigest) {
		return CapabilityPushResult{}, webDAVFailure(FailurePermanent, "webdav_invalid_envelope")
	}
	if preview.BindingID != request.Binding.ID || preview.Connection != a.connection || preview.Target.ProjectID != request.Binding.LocalProject || preview.RemoteContainer != request.Binding.RemoteContainer || preview.MappingVersion != WebDAVManagedFilesEvidenceRevision || string(preview.Direction) != request.Binding.Direction || string(preview.Authority) != request.Binding.Authority || preview.RemoteKind != "webdav_"+preview.SourceKind.String() || preview.Egress.Visibility == VisibilityPrivate {
		return CapabilityPushResult{}, webDAVFailure(FailurePermanent, "webdav_identity_mismatch")
	}
	if err := validateWebDAVWrites(preview); err != nil {
		return CapabilityPushResult{}, err
	}
	remoteID := webDAVRemoteID(request.Binding.ID, preview.SourceKind, preview.SourceID)
	key := strings.TrimPrefix(digestBytes([]byte(request.IdempotencyKey)), "sha256:")
	requestDigest := digestBytes(mustJSON(request))
	var result CapabilityPushResult
	err := a.withState(ctx, func(state *webDAVRevisionState) error {
		stateKey := webDAVStateKey(request.Binding.ID, remoteID)
		acceptedKey := digestBytes([]byte(request.Binding.ID + "\x00" + key))
		if prior, ok := state.Accepted[acceptedKey]; ok {
			if prior.RequestDigest != requestDigest {
				return webDAVFailure(FailurePermanent, "webdav_idempotency_collision")
			}
			if prior.Result.RemoteID != remoteID {
				return webDAVFailure(FailurePermanent, "webdav_invalid_state")
			}
			result = prior.Result
			return nil
		}
		reserved, priorReservation := state.Reserved[acceptedKey]
		if priorReservation {
			if reserved != requestDigest {
				return webDAVFailure(FailurePermanent, "webdav_idempotency_collision")
			}
		} else if len(state.Accepted)+len(state.Reserved) >= webDAVMaxAccepted {
			return webDAVFailure(FailurePermanent, "webdav_state_limit")
		}
		// Reserve more than the maximum JSON expansion of one bounded ETag,
		// acknowledged revision, and accepted-delivery record before HTTP.
		if len(mustJSON(state))+8192 > webDAVMaxFileBytes {
			return webDAVFailure(FailurePermanent, "webdav_state_limit")
		}
		baseline, known := state.Acknowledged[stateKey]
		// Reserve local evidence capacity before creating a remote side effect.
		if !known && len(state.Acknowledged) >= webDAVMaxResources {
			return webDAVFailure(FailurePermanent, "webdav_state_limit")
		}
		raw, etag, exists, err := a.http.get(ctx, remoteID+".md")
		if err != nil {
			return err
		}
		document := webDAVDocument{Metadata: localMarkdownFrontmatter{SchemaVersion: 1, BindingID: request.Binding.ID, Provider: request.Binding.Provider, Account: request.Binding.Account, RemoteID: remoteID, Kind: preview.SourceKind, SourceID: preview.SourceID, SourceRevision: preview.SourceRevision, Target: preview.Target, Visibility: preview.Egress.Visibility}, Deliveries: map[string]webDAVDelivery{}}
		if exists {
			document, err = parseWebDAVDocument(raw, request.Binding)
			if err != nil {
				return err
			}
			if document.Metadata.RemoteID != remoteID {
				return webDAVFailure(FailurePermanent, "webdav_identity_mismatch")
			}
			if prior, ok := document.Deliveries[key]; ok {
				if prior.RequestDigest != requestDigest {
					return webDAVFailure(FailurePermanent, "webdav_idempotency_collision")
				}
				result = prior.Result
				state.Accepted[acceptedKey] = prior
				delete(state.Reserved, acceptedKey)
				// Only a prior eligible write attempt can recover a baseline.
				// Historical replay from fresh state grants no write authority,
				// and recovery cannot adopt a later externally edited version.
				if priorReservation && webDAVSemanticRevision(document) == result.RemoteRevision {
					state.Acknowledged[stateKey] = webDAVAcknowledgedRevision{ETag: etag, Revision: result.RemoteRevision}
				}
				return nil
			}
			if !known {
				return webDAVFailure(FailurePermanent, "webdav_unknown_baseline")
			}
			if etag != baseline.ETag || webDAVSemanticRevision(document) != baseline.Revision {
				return webDAVFailure(FailurePermanent, "webdav_precondition_failed")
			}
		} else if known {
			return webDAVFailure(FailurePermanent, "webdav_missing_remote")
		}
		if len(document.Deliveries) >= webDAVMaxDeliveries {
			return webDAVFailure(FailurePermanent, "webdav_delivery_limit")
		}
		if (preview.Operation == OperationReact || preview.Operation == OperationResolve) && (!exists || document.Metadata.Tombstone) {
			return webDAVFailure(FailurePermanent, "webdav_missing_remote")
		}
		document.Metadata.SourceRevision, document.Metadata.Target = preview.SourceRevision, preview.Target
		if preview.Operation == OperationDelete {
			document.Metadata = localMarkdownTombstoneMetadata(document.Metadata)
			document.Metadata.Tombstone, document.Body = true, ""
		} else {
			document.Metadata.Tombstone = false
			portable := localMarkdownDocument{metadata: document.Metadata, body: document.Body}
			if applyLocalMarkdownWrites(&portable, preview.Writes) != nil {
				return webDAVFailure(FailurePermanent, "webdav_invalid_payload")
			}
			document.Metadata, document.Body = portable.metadata, portable.body
		}
		result = CapabilityPushResult{RemoteID: remoteID, RemoteRevision: webDAVSemanticRevision(document)}
		document.Deliveries[key] = webDAVDelivery{RequestDigest: requestDigest, Result: result}
		raw, err = renderWebDAVDocument(document)
		if err != nil {
			return err
		}
		// Validate what will be persisted, including exact identity and limits.
		if _, err := parseWebDAVDocument(raw, request.Binding); err != nil {
			return err
		}
		if !exists {
			etag = ""
		}
		// Persist only key->digest evidence after GET proves this conditional
		// write is eligible, and before PUT can create a remote side effect.
		// A refused GET cannot confer recovery authority. No payload or retry
		// schedule is stored; the shared outbox owns retries after a lost response.
		state.Reserved[acceptedKey] = requestDigest
		if err := a.persistState(*state); err != nil {
			return err
		}
		acceptedETag, err := a.http.put(ctx, remoteID+".md", raw, etag)
		if err != nil {
			return err
		}
		state.Acknowledged[stateKey] = webDAVAcknowledgedRevision{ETag: acceptedETag, Revision: result.RemoteRevision}
		state.Accepted[acceptedKey] = document.Deliveries[key]
		delete(state.Reserved, acceptedKey)
		return nil
	})
	if err != nil {
		return CapabilityPushResult{}, err
	}
	return result, nil
}

type webDAVScanCursor struct {
	Scope    string `json:"scope"`
	Snapshot string `json:"snapshot"`
	Offset   int    `json:"offset"`
}

func (a *WebDAVManagedFilesAdapter) PullCapability(ctx context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
	if err := a.validateBinding(request.Binding, false); err != nil {
		return CapabilityPullPage{}, err
	}
	if request.Limit < 1 || request.Limit > 500 {
		return CapabilityPullPage{}, webDAVFailure(FailurePermanent, "webdav_invalid_limit")
	}
	scope := digestBytes(mustJSON(request.Binding))
	var cursor webDAVScanCursor
	if request.Cursor != "" {
		if len(request.Cursor) > 1024 {
			return CapabilityPullPage{}, webDAVFailure(FailurePermanent, "webdav_invalid_cursor")
		}
		raw, err := base64.RawURLEncoding.DecodeString(request.Cursor)
		if err != nil || decodeOwnedMarkdownJSON(raw, &cursor) != nil || cursor.Scope != scope || !validProofDigest(cursor.Snapshot) || cursor.Offset < 1 {
			return CapabilityPullPage{}, webDAVFailure(FailurePermanent, "webdav_invalid_cursor")
		}
	}
	resources, err := a.http.list(ctx)
	if err != nil {
		return CapabilityPullPage{}, err
	}
	sort.Slice(resources, func(i, j int) bool { return resources[i].Name < resources[j].Name })
	snapshot := digestBytes(mustJSON(resources))
	if request.Cursor != "" {
		if snapshot != cursor.Snapshot {
			cursor.Offset = 0
		} else if cursor.Offset >= len(resources) {
			return CapabilityPullPage{}, webDAVFailure(FailurePermanent, "webdav_invalid_cursor")
		}
	}
	end := cursor.Offset + request.Limit
	if end > len(resources) {
		end = len(resources)
	}
	page := CapabilityPullPage{Events: []CapabilityRemoteEvent{}, Complete: end == len(resources)}
	for _, resource := range resources[cursor.Offset:end] {
		raw, etag, exists, err := a.http.get(ctx, resource.Name)
		if err != nil {
			return CapabilityPullPage{}, err
		}
		if !exists || etag != resource.ETag {
			return CapabilityPullPage{}, webDAVFailure(FailurePermanent, "webdav_scan_changed")
		}
		document, err := parseWebDAVDocument(raw, request.Binding)
		if err != nil {
			return CapabilityPullPage{}, err
		}
		if resource.Name != document.Metadata.RemoteID+".md" {
			return CapabilityPullPage{}, webDAVFailure(FailurePermanent, "webdav_identity_mismatch")
		}
		event, err := webDAVEvent(document, request.Binding)
		if err != nil {
			return CapabilityPullPage{}, err
		}
		page.Events = append(page.Events, event)
	}
	if !page.Complete {
		page.NextCursor = base64.RawURLEncoding.EncodeToString(mustJSON(webDAVScanCursor{Scope: scope, Snapshot: snapshot, Offset: end}))
	}
	// Deliberately no withState: observing remote content cannot grant write
	// authority, and failed/partial scans cannot change acknowledged baselines.
	return page, nil
}

func validateWebDAVWrites(preview Preview) error {
	if !outboundOperation(preview.Operation) || !operationForKind(preview.Operation, preview.SourceKind) || validateTarget(preview.Target) != nil || preview.Egress.Provider != preview.Connection.Provider || preview.Egress.Account != preview.Connection.Account || preview.Egress.Profile != preview.Connection.Profile || preview.Egress.ProjectID != preview.Target.ProjectID || preview.Egress.ArtifactKind != preview.SourceKind || !validVisibility(preview.Egress.Visibility) {
		return webDAVFailure(FailurePermanent, "webdav_invalid_payload")
	}
	mapping, ok := WebDAVManagedFilesMapping().Kinds[preview.SourceKind]
	if !ok {
		return webDAVFailure(FailurePermanent, "webdav_invalid_payload")
	}
	seen := map[Field]bool{}
	for _, write := range preview.Writes {
		if err := validateWebDAVWriteJSON(write); err != nil {
			return err
		}
		if seen[write.LocalField] || mapping.Fields[write.LocalField] != write.RemoteField || write.RemoteField == "" {
			return webDAVFailure(FailurePermanent, "webdav_invalid_payload")
		}
		seen[write.LocalField] = true
		if write.LocalField == FieldVisibility && write.Value != string(preview.Egress.Visibility) {
			return webDAVFailure(FailurePermanent, "webdav_invalid_payload")
		}
		switch preview.Operation {
		case OperationDelete:
			return webDAVFailure(FailurePermanent, "webdav_invalid_payload")
		case OperationReact:
			if write.LocalField != FieldReactions {
				return webDAVFailure(FailurePermanent, "webdav_invalid_payload")
			}
		case OperationResolve:
			if write.LocalField != FieldResolved {
				return webDAVFailure(FailurePermanent, "webdav_invalid_payload")
			}
		default:
			if write.LocalField == FieldReactions || write.LocalField == FieldResolved || write.LocalField == FieldParent && preview.Operation != OperationReply {
				return webDAVFailure(FailurePermanent, "webdav_invalid_payload")
			}
		}
	}
	if preview.Operation == OperationResolve && !seen[FieldResolved] || (preview.Operation == OperationCreate || preview.Operation == OperationEdit || preview.Operation == OperationReply) && (!seen[FieldBody] || !seen[FieldVisibility]) {
		return webDAVFailure(FailurePermanent, "webdav_invalid_payload")
	}
	return nil
}
