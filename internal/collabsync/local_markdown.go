package collabsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	basestore "github.com/CommandemAI/commandem/internal/store"
)

const (
	LocalMarkdownProvider         = "local_markdown"
	LocalMarkdownEvidenceRevision = "local-markdown/v1"
	localMarkdownSchemaVersion    = 1
	localMarkdownIndexName        = ".commandem-collaboration-index.json"
	localMarkdownMaxFileBytes     = 2 << 20
	localMarkdownMaxFiles         = 10_000
)

// LocalMarkdownAdapter is the network-free reference adapter. Each artifact
// is ordinary Markdown with a leading JSON object inside YAML-compatible
// frontmatter. The private sidecar retains only delivery identities, digests,
// cursors, and tombstone metadata; it never duplicates a Markdown body.
type LocalMarkdownAdapter struct {
	root      string
	vaultRoot string // optional legacy compatibility or configured vault scope
	provider  string // empty retains the legacy directory/compatibility identity
}

func NewLocalMarkdownAdapter(root string) (*LocalMarkdownAdapter, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, errors.New("Local Markdown root is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, errors.New("Local Markdown root is invalid")
	}
	return &LocalMarkdownAdapter{root: filepath.Clean(abs)}, nil
}

func (a *LocalMarkdownAdapter) Root() string {
	if a == nil {
		return ""
	}
	return a.root
}

// LocalMarkdownCapabilities is deliberately narrower than the canonical
// contract. Plain files preserve portable fields, stable ids, cursors,
// tombstones, and offline writes, but they do not claim provider ACLs,
// webhooks, opaque rich text, or immutable revision history.
func LocalMarkdownCapabilities() Capabilities {
	supported := Capability{Support: SupportSupported}
	unsupported := func(reason string) Capability { return Capability{Support: SupportUnsupported, Reason: reason} }
	fields := map[string]FieldCapability{
		"title":       {Capability: supported},
		"body":        {Capability: supported},
		"visibility":  {Capability: supported},
		"parent":      {Capability: supported},
		"mentions":    {Capability: supported},
		"attachments": {Capability: supported},
		"reactions":   {Capability: supported},
		"resolved":    {Capability: supported},
	}
	features := map[Feature]Capability{
		FeatureRevisionHistory:  unsupported("the reference folder retains current Markdown plus tombstones, not immutable history"),
		FeaturePreconditions:    unsupported("the file protocol has no remote compare-and-swap primitive"),
		FeatureReactions:        supported,
		FeatureMentions:         supported,
		FeatureAttachments:      supported,
		FeaturePermissions:      {Support: SupportPartial, Reason: "owner filesystem permissions are preserved; collaborator ACLs are not modeled"},
		FeatureWatchers:         supported,
		FeatureWebhooks:         unsupported("local filesystem changes do not expose webhooks"),
		FeatureCursors:          supported,
		FeatureOfflineWrites:    supported,
		FeaturePrivateResources: supported,
		FeatureIdempotency:      supported,
		FeatureTombstones:       supported,
		FeatureRichText:         {Support: SupportPartial, Reason: "portable Markdown is preserved; provider-native opaque blocks are unavailable"},
		FeatureDeepLinks:        unsupported("local files do not expose a provider deep-link contract"),
	}
	operations := func(values ...Operation) map[Operation]Capability {
		out := make(map[Operation]Capability, len(values))
		for _, operation := range values {
			out[operation] = supported
		}
		return out
	}
	cloneFields := func(names ...string) map[string]FieldCapability {
		out := make(map[string]FieldCapability, len(names))
		for _, name := range names {
			out[name] = fields[name]
		}
		return out
	}
	cloneFeatures := func() map[Feature]Capability {
		out := make(map[Feature]Capability, len(features))
		for key, value := range features {
			out[key] = value
		}
		return out
	}
	return Capabilities{
		SchemaVersion: SchemaVersion, Provider: LocalMarkdownProvider,
		EvidenceRevision: LocalMarkdownEvidenceRevision,
		Resources: map[ArtifactKind]ResourceCapability{
			ArtifactNote: {
				RemoteKinds: []string{"markdown_note"}, Operations: operations(OperationRead, OperationCreate, OperationEdit, OperationDelete),
				Fields:   cloneFields("title", "body", "visibility", "mentions", "attachments"),
				Features: cloneFeatures(),
			},
			ArtifactComment: {
				RemoteKinds: []string{"markdown_comment"}, Operations: operations(OperationRead, OperationCreate, OperationEdit, OperationDelete, OperationReply, OperationReact, OperationResolve),
				Fields:   cloneFields("body", "visibility", "parent", "mentions", "attachments", "reactions", "resolved"),
				Features: cloneFeatures(),
			},
		},
	}
}

func LocalMarkdownMapping() MappingProfile {
	return MappingProfile{Version: LocalMarkdownEvidenceRevision, Kinds: map[ArtifactKind]KindMapping{
		ArtifactNote: {
			RemoteKind: "markdown_note",
			Fields:     map[Field]string{FieldTitle: "title", FieldBody: "body", FieldVisibility: "visibility", FieldMentions: "mentions", FieldAttachments: "attachments"},
		},
		ArtifactComment: {
			RemoteKind: "markdown_comment",
			Fields:     map[Field]string{FieldBody: "body", FieldVisibility: "visibility", FieldParent: "parent", FieldMentions: "mentions", FieldAttachments: "attachments", FieldReactions: "reactions", FieldResolved: "resolved"},
		},
	}}
}

func (a *LocalMarkdownAdapter) Describe(_ context.Context, connection ConnectionRef) (Capabilities, error) {
	if a == nil {
		return Capabilities{}, errors.New("Local Markdown adapter is required")
	}
	if connection.Provider != a.markdownProvider() || strings.TrimSpace(connection.Account) == "" || strings.TrimSpace(connection.Profile) == "" {
		return Capabilities{}, errors.New("Local Markdown connection provider, account, and Profile are required")
	}
	caps, _, err := markdownFileCapabilities(a.markdownProvider())
	return caps, err
}

type localMarkdownFrontmatter struct {
	SchemaVersion  int             `json:"schema_version"`
	BindingID      string          `json:"binding_id"`
	Provider       string          `json:"provider"`
	Account        string          `json:"account"`
	RemoteID       string          `json:"remote_id"`
	Kind           ArtifactKind    `json:"artifact_kind"`
	SourceID       string          `json:"source_id"`
	SourceRevision string          `json:"source_revision"`
	Target         TargetRef       `json:"target"`
	Visibility     Visibility      `json:"visibility"`
	Title          string          `json:"title,omitempty"`
	ParentID       string          `json:"parent_id,omitempty"`
	Mentions       []MentionRef    `json:"mentions,omitempty"`
	Attachments    []AttachmentRef `json:"attachments,omitempty"`
	Reactions      []ReactionRef   `json:"reactions,omitempty"`
	Resolved       bool            `json:"resolved,omitempty"`
	Tombstone      bool            `json:"tombstone,omitempty"`
}

type localMarkdownEntry struct {
	RemoteID     string                   `json:"remote_id"`
	BindingID    string                   `json:"binding_id"`
	RelativePath string                   `json:"relative_path,omitempty"`
	Digest       string                   `json:"digest"`
	Sequence     uint64                   `json:"sequence"`
	Metadata     localMarkdownFrontmatter `json:"metadata"`
}

type localMarkdownPush struct {
	RequestDigest string               `json:"request_digest"`
	Result        CapabilityPushResult `json:"result"`
}

type localMarkdownIndex struct {
	SchemaVersion int                           `json:"schema_version"`
	Sequence      uint64                        `json:"sequence"`
	Entries       map[string]localMarkdownEntry `json:"entries"`
	Pushes        map[string]localMarkdownPush  `json:"pushes"`
}

type localMarkdownDocument struct {
	metadata       localMarkdownFrontmatter
	body           string
	remoteRevision string
	relativePath   string
}

func emptyLocalMarkdownIndex() localMarkdownIndex {
	return localMarkdownIndex{SchemaVersion: localMarkdownSchemaVersion, Entries: map[string]localMarkdownEntry{}, Pushes: map[string]localMarkdownPush{}}
}

func (a *LocalMarkdownAdapter) PushCapability(_ context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	if err := a.validateRequestBinding(request.Binding, true); err != nil {
		return CapabilityPushResult{}, localMarkdownFailure("invalid_binding", err)
	}
	if strings.TrimSpace(request.IdempotencyKey) == "" {
		return CapabilityPushResult{}, localMarkdownFailure("invalid_envelope", errors.New("idempotency key is required"))
	}
	var preview Preview
	if err := json.Unmarshal(request.Payload, &preview); err != nil || ValidatePreviewForPush(preview) != nil {
		return CapabilityPushResult{}, localMarkdownFailure("invalid_payload", errors.New("reviewed collaboration preview is invalid"))
	}
	if request.PreviewDigest != preview.Digest || !validProofDigest(request.ReviewDigest) || preview.BindingID != request.Binding.ID || preview.Connection.Provider != request.Binding.Provider || preview.Connection.Account != request.Binding.Account || preview.Connection.Profile != request.Binding.Profile || preview.RemoteContainer != request.Binding.RemoteContainer {
		return CapabilityPushResult{}, localMarkdownFailure("identity_mismatch", errors.New("reviewed preview does not match the Local Markdown binding"))
	}
	requestDigest := digestBytes(mustJSON(request))
	result := CapabilityPushResult{}
	err := a.withIndex(func(index *localMarkdownIndex) error {
		documents, err := a.reconcile(index, request.Binding)
		if err != nil {
			return err
		}
		if prior, ok := index.Pushes[request.IdempotencyKey]; ok {
			if prior.RequestDigest != requestDigest {
				return localMarkdownFailure("idempotency_collision", errors.New("idempotency key was reused for different reviewed bytes"))
			}
			result = prior.Result
			return nil
		}
		remoteID := localMarkdownRemoteID(request.Binding.ID, preview.SourceKind, preview.SourceID)
		document, exists := documents[remoteID]
		if !exists {
			document = localMarkdownDocument{metadata: localMarkdownFrontmatter{SchemaVersion: localMarkdownSchemaVersion, BindingID: request.Binding.ID, Provider: request.Binding.Provider, Account: request.Binding.Account, RemoteID: remoteID, Kind: preview.SourceKind, SourceID: preview.SourceID, Target: preview.Target, Visibility: preview.Egress.Visibility}}
		}
		if preview.Operation == OperationReact || preview.Operation == OperationResolve {
			if !exists || document.metadata.Tombstone {
				return localMarkdownFailure("missing_remote", errors.New("partial operation requires an existing Markdown artifact"))
			}
		}
		document.metadata.SchemaVersion = localMarkdownSchemaVersion
		document.metadata.BindingID, document.metadata.Provider, document.metadata.Account = request.Binding.ID, request.Binding.Provider, request.Binding.Account
		document.metadata.RemoteID, document.metadata.Kind, document.metadata.SourceID = remoteID, preview.SourceKind, preview.SourceID
		document.metadata.SourceRevision, document.metadata.Target = preview.SourceRevision, preview.Target
		if preview.Operation == OperationDelete {
			document.metadata.Tombstone, document.body = true, ""
			document.metadata = localMarkdownTombstoneMetadata(document.metadata)
		} else {
			document.metadata.Tombstone = false
			if err := applyLocalMarkdownWrites(&document, preview.Writes); err != nil {
				return localMarkdownFailure("invalid_payload", err)
			}
		}
		document.remoteRevision = localMarkdownRevision(document.metadata, document.body)
		if document.relativePath == "" {
			document.relativePath = filepath.Join(localMarkdownKindDir(preview.SourceKind), remoteID+".md")
		}
		path, err := a.safePath(document.relativePath)
		if err != nil {
			return err
		}
		if err := refuseSymlink(path); err != nil {
			return err
		}
		raw, err := renderLocalMarkdown(document.metadata, document.body)
		if err != nil {
			return err
		}
		if len(raw) > localMarkdownMaxFileBytes {
			return localMarkdownFailure("artifact_too_large", errors.New("Local Markdown artifact exceeds the bounded file size"))
		}
		if err := basestore.WriteAtomic(path, raw, 0o600); err != nil {
			return err
		}
		prior, hadPrior := index.Entries[remoteID]
		sequence := prior.Sequence
		if !hadPrior || prior.Digest != document.remoteRevision || prior.Metadata.Tombstone != document.metadata.Tombstone {
			index.Sequence++
			sequence = index.Sequence
		}
		index.Entries[remoteID] = localMarkdownEntry{RemoteID: remoteID, BindingID: request.Binding.ID, RelativePath: document.relativePath, Digest: document.remoteRevision, Sequence: sequence, Metadata: localMarkdownIndexMetadata(document.metadata)}
		result = CapabilityPushResult{RemoteID: remoteID, RemoteRevision: document.remoteRevision, NextCursor: strconv.FormatUint(index.Sequence, 10)}
		index.Pushes[request.IdempotencyKey] = localMarkdownPush{RequestDigest: requestDigest, Result: result}
		return nil
	})
	if err != nil {
		return CapabilityPushResult{}, err
	}
	return result, nil
}

func (a *LocalMarkdownAdapter) PullCapability(_ context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
	if err := a.validateRequestBinding(request.Binding, false); err != nil {
		return CapabilityPullPage{}, localMarkdownFailure("invalid_binding", err)
	}
	if request.Limit <= 0 || request.Limit > 500 {
		return CapabilityPullPage{}, localMarkdownFailure("invalid_limit", errors.New("pull limit must be between 1 and 500"))
	}
	cursor, err := parseLocalMarkdownCursor(request.Cursor)
	if err != nil {
		return CapabilityPullPage{}, localMarkdownFailure("cursor_invalid", err)
	}
	page := CapabilityPullPage{Events: []CapabilityRemoteEvent{}}
	err = a.withIndex(func(index *localMarkdownIndex) error {
		documents, err := a.reconcile(index, request.Binding)
		if err != nil {
			return err
		}
		if cursor > index.Sequence {
			return localMarkdownFailure("cursor_invalid", errors.New("pull cursor is ahead of the Local Markdown journal"))
		}
		entries := make([]localMarkdownEntry, 0, len(index.Entries))
		for _, entry := range index.Entries {
			if entry.BindingID == request.Binding.ID && entry.Sequence > cursor {
				entries = append(entries, entry)
			}
		}
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].Sequence == entries[j].Sequence {
				return entries[i].RemoteID < entries[j].RemoteID
			}
			return entries[i].Sequence < entries[j].Sequence
		})
		if len(entries) > request.Limit {
			entries = entries[:request.Limit]
		}
		last := cursor
		for _, entry := range entries {
			document, ok := documents[entry.RemoteID]
			if !ok {
				document = localMarkdownDocument{metadata: entry.Metadata, remoteRevision: entry.Digest, relativePath: entry.RelativePath}
			}
			event, err := localMarkdownEvent(document, request.Binding)
			if err != nil {
				return err
			}
			page.Events = append(page.Events, event)
			last = entry.Sequence
		}
		page.Complete = len(entries) == 0 || last == index.Sequence
		if page.Complete {
			page.NextCursor = strconv.FormatUint(index.Sequence, 10)
		} else {
			page.NextCursor = strconv.FormatUint(last, 10)
		}
		return nil
	})
	if err != nil {
		return CapabilityPullPage{}, err
	}
	return page, nil
}

func (a *LocalMarkdownAdapter) validateRequestBinding(binding CapabilityBinding, push bool) error {
	if a == nil {
		return errors.New("Local Markdown adapter is required")
	}
	if binding.Capability != CollaborationCapability || binding.Provider != a.markdownProvider() || binding.Account == "" || binding.Profile == "" || binding.Credential.Profile != binding.Profile || binding.Credential.Reference != "" {
		return errors.New("Local Markdown requires a collaboration binding, account/Profile identity, and no credential")
	}
	if binding.Provider == ObsidianVaultFilesProvider {
		if a.vaultRoot == "" {
			return errors.New("configured Obsidian delivery requires explicit vault scope")
		}
		if _, _, err := configuredMarkdownContract(binding); err != nil {
			return err
		}
	}
	if push && !binding.PushEnabled || !push && !binding.PullEnabled {
		return errors.New("Local Markdown binding direction refuses this operation")
	}
	root, err := filepath.Abs(binding.RemoteContainer)
	if err != nil || filepath.Clean(root) != a.root {
		return errors.New("Local Markdown binding container does not match the configured root")
	}
	return a.ensureRoot()
}

func (a *LocalMarkdownAdapter) ensureRoot() error {
	if a.vaultRoot != "" {
		inspection, err := InspectObsidianVault(a.vaultRoot)
		if err != nil || inspection.ManagedDirectory != a.root {
			return errors.New("Obsidian vault scope is no longer valid")
		}
	}
	if err := os.MkdirAll(a.root, 0o700); err != nil {
		return fmt.Errorf("create Local Markdown root: %w", err)
	}
	info, err := os.Lstat(a.root)
	if err != nil {
		return fmt.Errorf("inspect Local Markdown root: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("Local Markdown root must be a real directory")
	}
	for _, name := range []string{"notes", "comments"} {
		path := filepath.Join(a.root, name)
		if err := os.MkdirAll(path, 0o700); err != nil {
			return fmt.Errorf("create Local Markdown directory: %w", err)
		}
		if err := refuseDirectorySymlink(path); err != nil {
			return err
		}
	}
	return nil
}

func (a *LocalMarkdownAdapter) withIndex(fn func(*localMarkdownIndex) error) error {
	if err := a.ensureRoot(); err != nil {
		return err
	}
	path := filepath.Join(a.root, localMarkdownIndexName)
	release, err := basestore.Lock(path)
	if err != nil {
		return err
	}
	defer release()
	index, err := loadLocalMarkdownIndex(path)
	if err != nil {
		return err
	}
	if err := fn(&index); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return fmt.Errorf("encode Local Markdown index: %w", err)
	}
	return basestore.WriteAtomic(path, append(raw, '\n'), 0o600)
}

func loadLocalMarkdownIndex(path string) (localMarkdownIndex, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return emptyLocalMarkdownIndex(), nil
	}
	if err != nil {
		return localMarkdownIndex{}, fmt.Errorf("read Local Markdown index: %w", err)
	}
	var index localMarkdownIndex
	if err := decodeOwnedMarkdownJSON(raw, &index); err != nil {
		return localMarkdownIndex{}, errors.New("Local Markdown index is invalid or contains unsupported metadata; refusing to overwrite it")
	}
	if index.SchemaVersion != localMarkdownSchemaVersion {
		return localMarkdownIndex{}, fmt.Errorf("unsupported Local Markdown index schema %d", index.SchemaVersion)
	}
	if index.Entries == nil {
		index.Entries = map[string]localMarkdownEntry{}
	}
	if index.Pushes == nil {
		index.Pushes = map[string]localMarkdownPush{}
	}
	return index, nil
}

func (a *LocalMarkdownAdapter) reconcile(index *localMarkdownIndex, binding CapabilityBinding) (map[string]localMarkdownDocument, error) {
	documents := map[string]localMarkdownDocument{}
	// A present indexed file is not evidence of deletion just because an
	// editor removed or rewrote the header. Validate filename displacements
	// against the complete scan: two intact known identities may exchange
	// paths, but replacing an identity that disappeared is still refused.
	indexedPaths := make(map[string]localMarkdownEntry)
	knownIdentities := make(map[string]struct{})
	displacedIdentities := make(map[string]struct{})
	for _, prior := range index.Entries {
		if prior.BindingID == binding.ID && prior.RelativePath != "" {
			indexedPaths[filepath.Clean(prior.RelativePath)] = prior
			if !prior.Metadata.Tombstone {
				knownIdentities[prior.RemoteID] = struct{}{}
			}
		}
	}
	identityChanged := func() error {
		return localMarkdownFailure("artifact_identity_changed", errors.New("existing Local Markdown artifact has unsupported or changed identity; restore its managed header or move it outside the managed folder before syncing"))
	}
	count := 0
	for _, directory := range []string{"notes", "comments"} {
		root := filepath.Join(a.root, directory)
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if path == root {
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return errors.New("Local Markdown managed directories cannot contain symbolic links")
			}
			relative, err := filepath.Rel(a.root, path)
			if err != nil {
				return err
			}
			prior, indexed := indexedPaths[filepath.Clean(relative)]
			if indexed && entry.IsDir() {
				return localMarkdownFailure("artifact_identity_changed", errors.New("existing Local Markdown artifact path is now a directory; restore its managed file before syncing"))
			}
			if entry.IsDir() || strings.ToLower(filepath.Ext(entry.Name())) != ".md" {
				return nil
			}
			count++
			if count > localMarkdownMaxFiles {
				return fmt.Errorf("Local Markdown folder exceeds %d files", localMarkdownMaxFiles)
			}
			raw, err := readBoundedFile(path, localMarkdownMaxFileBytes)
			if err != nil {
				return err
			}
			metadata, body, managed, err := parseLocalMarkdown(raw)
			if err != nil {
				return fmt.Errorf("parse Local Markdown artifact %s: %w", entry.Name(), err)
			}
			if indexed {
				if !managed || metadata.BindingID != binding.ID {
					return identityChanged()
				}
				if metadata.RemoteID != prior.RemoteID {
					if _, known := knownIdentities[metadata.RemoteID]; !known {
						return identityChanged()
					}
					displacedIdentities[prior.RemoteID] = struct{}{}
				}
			}
			if !managed || metadata.BindingID != binding.ID {
				return nil
			}
			if err := validateLocalMarkdownMetadata(metadata, binding); err != nil {
				return err
			}
			document := localMarkdownDocument{metadata: metadata, body: body, remoteRevision: localMarkdownRevision(metadata, body), relativePath: relative}
			if _, duplicate := documents[metadata.RemoteID]; duplicate {
				return fmt.Errorf("duplicate Local Markdown remote id %q", metadata.RemoteID)
			}
			documents[metadata.RemoteID] = document
			prior, exists := index.Entries[metadata.RemoteID]
			if !exists || prior.Digest != document.remoteRevision || prior.Metadata.Tombstone != metadata.Tombstone {
				index.Sequence++
				prior.Sequence = index.Sequence
			}
			prior.RemoteID, prior.BindingID, prior.RelativePath, prior.Digest, prior.Metadata = metadata.RemoteID, binding.ID, relative, document.remoteRevision, localMarkdownIndexMetadata(metadata)
			index.Entries[metadata.RemoteID] = prior
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for remoteID := range displacedIdentities {
		if _, present := documents[remoteID]; !present {
			return nil, identityChanged()
		}
	}
	for remoteID, prior := range index.Entries {
		if prior.BindingID != binding.ID {
			continue
		}
		if _, exists := documents[remoteID]; exists || prior.Metadata.Tombstone {
			continue
		}
		metadata := prior.Metadata
		metadata.Tombstone = true
		metadata.SourceRevision = "deleted:" + prior.Digest
		metadata = localMarkdownTombstoneMetadata(metadata)
		revision := localMarkdownRevision(metadata, "")
		index.Sequence++
		prior.Digest, prior.Sequence, prior.Metadata = revision, index.Sequence, metadata
		index.Entries[remoteID] = prior
		documents[remoteID] = localMarkdownDocument{metadata: metadata, remoteRevision: revision, relativePath: prior.RelativePath}
	}
	return documents, nil
}

func applyLocalMarkdownWrites(document *localMarkdownDocument, writes []FieldWrite) error {
	for _, write := range writes {
		switch write.LocalField {
		case FieldTitle:
			document.metadata.Title = write.Value
		case FieldBody:
			document.body = write.Value
		case FieldVisibility:
			document.metadata.Visibility = Visibility(write.Value)
			if !validVisibility(document.metadata.Visibility) {
				return errors.New("invalid Local Markdown visibility")
			}
		case FieldParent:
			document.metadata.ParentID = write.Value
		case FieldMentions:
			if err := json.Unmarshal([]byte(write.Value), &document.metadata.Mentions); err != nil {
				return errors.New("invalid Local Markdown mentions")
			}
		case FieldAttachments:
			if err := json.Unmarshal([]byte(write.Value), &document.metadata.Attachments); err != nil {
				return errors.New("invalid Local Markdown attachments")
			}
		case FieldReactions:
			if err := json.Unmarshal([]byte(write.Value), &document.metadata.Reactions); err != nil {
				return errors.New("invalid Local Markdown reactions")
			}
		case FieldResolved:
			value, err := strconv.ParseBool(write.Value)
			if err != nil {
				return errors.New("invalid Local Markdown resolution")
			}
			document.metadata.Resolved = value
		default:
			return fmt.Errorf("unsupported Local Markdown field %q", write.LocalField)
		}
	}
	return nil
}

func localMarkdownEvent(document localMarkdownDocument, binding CapabilityBinding) (CapabilityRemoteEvent, error) {
	metadata := document.metadata
	source := Source{
		Kind: metadata.Kind, ID: metadata.SourceID, Target: metadata.Target,
		Revision: document.remoteRevision, Title: metadata.Title, Body: document.body,
		Visibility: metadata.Visibility, ParentID: metadata.ParentID,
		Mentions: cloneMentions(metadata.Mentions), Attachments: cloneAttachments(metadata.Attachments),
		Reactions: cloneReactions(metadata.Reactions), Resolved: metadata.Resolved, Tombstone: metadata.Tombstone,
		Provenance: Provenance{Origin: OriginProvider, Provider: binding.Provider, Account: binding.Account, RemoteID: metadata.RemoteID},
	}
	if source.Tombstone {
		source.Body, source.Title, source.ParentID = "", "", ""
		source.Mentions, source.Attachments, source.Reactions = nil, nil, nil
		source.Resolved = false
	}
	eventID := "lmevt-" + localMarkdownShortDigest(metadata.RemoteID+"\x00"+document.remoteRevision+"\x00"+strconv.FormatBool(source.Tombstone))
	change := RemoteChange{EventID: eventID, RemoteID: metadata.RemoteID, RemoteRevision: document.remoteRevision, Source: source}
	payload, err := json.Marshal(change)
	if err != nil {
		return CapabilityRemoteEvent{}, err
	}
	var deletion *CapabilityDeletion
	if source.Tombstone {
		deletion = &CapabilityDeletion{ObjectKind: source.Kind.String(), ObjectID: source.ID, Revision: source.Revision}
	}
	return CapabilityRemoteEvent{EventID: eventID, RemoteID: metadata.RemoteID, RemoteRevision: document.remoteRevision, Payload: payload, Deletion: deletion}, nil
}

func renderLocalMarkdown(metadata localMarkdownFrontmatter, body string) ([]byte, error) {
	frontmatter, err := json.Marshal(metadata)
	if err != nil {
		return nil, fmt.Errorf("encode Local Markdown frontmatter: %w", err)
	}
	result := make([]byte, 0, len(frontmatter)+len(body)+10)
	result = append(result, "---\n"...)
	result = append(result, frontmatter...)
	result = append(result, "\n---\n"...)
	result = append(result, body...)
	return result, nil
}

func parseLocalMarkdown(raw []byte) (localMarkdownFrontmatter, string, bool, error) {
	var metadata localMarkdownFrontmatter
	opening, start, ok := localMarkdownLine(raw, 0)
	if !ok || !bytes.Equal(opening, []byte("---")) {
		return metadata, "", false, nil
	}
	end, bodyStart := -1, 0
	for offset := start; offset < len(raw); {
		line, next, complete := localMarkdownLine(raw, offset)
		if !complete {
			break
		}
		if bytes.Equal(line, []byte("---")) {
			end, bodyStart = offset, next
			break
		}
		offset = next
	}
	if end < 0 {
		return metadata, "", false, nil
	}
	frontmatter := bytes.TrimSpace(raw[start:end])
	if len(frontmatter) == 0 || frontmatter[0] != '{' {
		return metadata, "", false, nil
	}
	if err := decodeOwnedMarkdownJSON(frontmatter, &metadata); err != nil {
		return metadata, "", true, errors.New("invalid or unsupported Commandem JSON frontmatter; restore supported managed metadata before syncing")
	}
	return metadata, string(raw[bodyStart:]), true, nil
}

// Only framing lines accept CRLF. The Markdown body remains byte-for-byte
// unchanged, including mixed endings and delimiter-looking text.
func localMarkdownLine(raw []byte, offset int) ([]byte, int, bool) {
	end := bytes.IndexByte(raw[offset:], '\n')
	if end < 0 {
		return nil, offset, false
	}
	end += offset
	return bytes.TrimSuffix(raw[offset:end], []byte{'\r'}), end + 1, true
}

// These are owned persistence formats, not extensible provider responses.
// Ignoring unknown fields would erase them at the next typed reserialization.
// Callers intentionally replace decoder errors with content-free diagnostics.
func decodeOwnedMarkdownJSON(raw []byte, value any) error {
	// A typed decoder accepts duplicate keys and keeps the later value,
	// including escaped spellings of the same key. Refuse that ambiguity
	// before decoding so the next write cannot silently erase metadata.
	members := json.NewDecoder(bytes.NewReader(raw))
	if err := checkOwnedMarkdownJSONMembers(members); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("owned Markdown JSON must contain exactly one value")
	}
	return nil
}

func checkOwnedMarkdownJSONMembers(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		seen := make(map[string]struct{})
		for decoder.More() {
			member, err := decoder.Token()
			if err != nil {
				return err
			}
			name, ok := member.(string)
			if !ok {
				return errors.New("owned Markdown JSON object member is invalid")
			}
			if _, duplicate := seen[name]; duplicate {
				return errors.New("owned Markdown JSON contains duplicate object members")
			}
			seen[name] = struct{}{}
			if err := checkOwnedMarkdownJSONMembers(decoder); err != nil {
				return err
			}
		}
	case json.Delim('['):
		for decoder.More() {
			if err := checkOwnedMarkdownJSONMembers(decoder); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	_, err = decoder.Token() // consume the closing delimiter
	return err
}

func validateLocalMarkdownMetadata(metadata localMarkdownFrontmatter, binding CapabilityBinding) error {
	if metadata.SchemaVersion != localMarkdownSchemaVersion {
		return fmt.Errorf("unsupported Local Markdown artifact schema %d", metadata.SchemaVersion)
	}
	if metadata.Provider != binding.Provider || metadata.Account != binding.Account {
		return errors.New("Local Markdown artifact provenance does not match its binding")
	}
	if metadata.RemoteID != localMarkdownRemoteID(binding.ID, metadata.Kind, metadata.SourceID) {
		return errors.New("Local Markdown stable remote id is invalid")
	}
	if err := validateSource(Source{Kind: metadata.Kind, ID: metadata.SourceID, Revision: metadata.SourceRevision, Target: metadata.Target, Visibility: metadata.Visibility, Title: metadata.Title, ParentID: metadata.ParentID, Mentions: metadata.Mentions, Attachments: metadata.Attachments, Reactions: metadata.Reactions, Resolved: metadata.Resolved, Tombstone: metadata.Tombstone, Provenance: Provenance{Origin: OriginProvider, Provider: binding.Provider, Account: binding.Account, RemoteID: metadata.RemoteID}}); err != nil {
		return fmt.Errorf("invalid Local Markdown artifact: %w", err)
	}
	return nil
}

func localMarkdownRevision(metadata localMarkdownFrontmatter, body string) string {
	semantic := struct {
		Metadata localMarkdownFrontmatter `json:"metadata"`
		Body     string                   `json:"body"`
	}{Metadata: metadata, Body: body}
	return "lmrev-" + localMarkdownShortDigest(string(mustJSON(semantic)))
}

func localMarkdownIndexMetadata(metadata localMarkdownFrontmatter) localMarkdownFrontmatter {
	metadata.Title, metadata.ParentID, metadata.Target.DisplayPath = "", "", ""
	metadata.Mentions, metadata.Attachments, metadata.Reactions = nil, nil, nil
	metadata.Resolved = false
	return metadata
}

func localMarkdownTombstoneMetadata(metadata localMarkdownFrontmatter) localMarkdownFrontmatter {
	metadata = localMarkdownIndexMetadata(metadata)
	metadata.Tombstone = true
	return metadata
}

func localMarkdownRemoteID(bindingID string, kind ArtifactKind, sourceID string) string {
	return "lmdoc-" + localMarkdownShortDigest(bindingID+"\x00"+kind.String()+"\x00"+sourceID)
}

func localMarkdownKindDir(kind ArtifactKind) string {
	if kind == ArtifactNote {
		return "notes"
	}
	return "comments"
}

func parseLocalMarkdownCursor(value string) (uint64, error) {
	if strings.TrimSpace(value) == "" {
		return 0, nil
	}
	cursor, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, errors.New("Local Markdown cursor must be an unsigned sequence")
	}
	return cursor, nil
}

func (a *LocalMarkdownAdapter) safePath(relative string) (string, error) {
	if filepath.IsAbs(relative) || relative == "" {
		return "", errors.New("Local Markdown relative path is invalid")
	}
	path := filepath.Clean(filepath.Join(a.root, relative))
	prefix := a.root + string(os.PathSeparator)
	if !strings.HasPrefix(path, prefix) {
		return "", errors.New("Local Markdown path escapes its configured root")
	}
	return path, nil
}

func refuseDirectorySymlink(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("Local Markdown managed path must be a real directory")
	}
	return nil
}

func refuseSymlink(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return errors.New("Local Markdown artifact path must be a regular file")
	}
	return nil
}

func readBoundedFile(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("Local Markdown artifact exceeds %d bytes", limit)
	}
	return os.ReadFile(path)
}

func localMarkdownFailure(code string, cause error) error {
	return &DeliveryError{Kind: FailurePermanent, Code: code, Cause: cause}
}

func localMarkdownShortDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:16])
}

func digestBytes(value []byte) string {
	sum := sha256.Sum256(value)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func mustJSON(value any) []byte {
	raw, _ := json.Marshal(value)
	return raw
}
