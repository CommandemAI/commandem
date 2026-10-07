package collabsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	basestore "github.com/CommandemAI/commandem/internal/store"
)

// GenericGitProvider replaces Mission 610's prior spike skeleton
// (git_adapter_skeleton.go, which proved only that the interface shape fit
// and returned errGitAdapterSkeletonNotImplemented from every method). This
// file is the real adapter the spike deferred: see
// docs/design-collabsync-adapter-spike.md's "Generic Git" section for the
// capability/auth/conflict analysis this implementation follows.
const (
	GenericGitProvider         = "generic_git"
	GenericGitEvidenceRevision = "generic-git/v1"
	gitSyncSchemaVersion       = 1
	gitSyncIndexName           = ".commandem-collaboration-index.json"
	gitSyncDefaultRemote       = "origin"
	gitSyncMaxFileBytes        = 2 << 20
	gitSyncFetchTimeout        = 30 * time.Second
	gitSyncCommandTimeout      = 20 * time.Second
)

// GitAdapter is the real, non-stub generic Git synchronization adapter. It
// is structurally the Local Markdown shape with commits standing in for
// revisions (same per-document JSON-frontmatter Markdown format, reusing
// Local Markdown's render/parse/write-application helpers directly -- they
// are already provider-neutral), plus three things Local Markdown cannot
// offer because it has no remote: branch/path selection, commit provenance,
// and pull-before-push conflict detection via Git's own fast-forward-only
// push semantics (the force-with-lease analog named in the spike doc).
//
// GitAdapter exclusively owns the working tree at Repository: Push and Pull
// both realign it (fetch, then hard-reset to the fetched remote tip) before
// reading or writing anything, so the adapter never has to reconcile stray
// uncommitted edits the way Local Markdown's folder-is-the-truth model does.
// A caller must give it a dedicated clone, not a path shared with unrelated
// manual edits.
type GitAdapter struct {
	repository string // abs, cleaned local working-tree clone this adapter exclusively manages
	branch     string
	namespace  string // slash-separated subdirectory scoping notes/comments within the clone; "" is the clone root
	remote     string
}

// NewGitAdapter configures the adapter against the "origin" remote.
func NewGitAdapter(repository, branch, namespace string) (*GitAdapter, error) {
	return newGitAdapter(repository, branch, namespace, gitSyncDefaultRemote)
}

// NewGitAdapterWithRemote lets a caller name a non-default remote (e.g. a
// repository that already uses "origin" for something else).
func NewGitAdapterWithRemote(repository, branch, namespace, remote string) (*GitAdapter, error) {
	return newGitAdapter(repository, branch, namespace, remote)
}

func newGitAdapter(repository, branch, namespace, remote string) (*GitAdapter, error) {
	repository = strings.TrimSpace(repository)
	if repository == "" {
		return nil, errors.New("generic Git repository is required")
	}
	abs, err := filepath.Abs(repository)
	if err != nil {
		return nil, errors.New("generic Git repository path is invalid")
	}
	// Reuses the same branch/namespace validation git_workspace_inspect.go's
	// read-only prerequisite check already established for this exact shape.
	if branch == "" || branch == "HEAD" || branch == "@" || strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "refs/") || strings.TrimSpace(branch) != branch || hasGitInspectionControl(branch) {
		return nil, errors.New("generic Git branch is invalid")
	}
	if namespace != "" && !gitInspectionNamespaceValid(namespace) {
		return nil, errors.New("generic Git namespace is invalid")
	}
	remote = strings.TrimSpace(remote)
	if remote == "" || strings.HasPrefix(remote, "-") || hasGitInspectionControl(remote) {
		return nil, errors.New("generic Git remote name is invalid")
	}
	return &GitAdapter{repository: filepath.Clean(abs), branch: branch, namespace: namespace, remote: remote}, nil
}

func (a *GitAdapter) Repository() string {
	if a == nil {
		return ""
	}
	return a.repository
}

// GitAdapterCapabilities mirrors LocalMarkdownCapabilities' honest shape
// (same file-backed Markdown-plus-frontmatter format) with the two
// differences Git's own mechanics genuinely earn: FeaturePreconditions is
// SUPPORTED (a plain, non-force push is itself a compare-and-swap against
// the fetched remote tip -- see pushWithConflictDetection), and
// FeatureRevisionHistory stays UNSUPPORTED like Local Markdown: each commit
// is real history, but this adapter's Pull projects only the current
// document state, not a NoteRevision.ParentRevision chain -- closing that
// gap is the separate, not-yet-built ancestry pull path the spike doc names
// as future work, not something this adapter may silently claim.
func GitAdapterCapabilities() Capabilities {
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
		FeatureRevisionHistory:  unsupported("commits carry real history, but this adapter's Pull projects current state only; no ancestry pull path is wired into NoteRevision.ParentRevision yet"),
		FeaturePreconditions:    supported,
		FeatureReactions:        supported,
		FeatureMentions:         supported,
		FeatureAttachments:      supported,
		FeaturePermissions:      {Support: SupportPartial, Reason: "repository and filesystem permissions are preserved; collaborator ACLs are not modeled"},
		FeatureWatchers:         supported,
		FeatureWebhooks:         unsupported("a bare Git repository exposes no webhooks; a forge sitting on top of Git is a separate adapter"),
		FeatureCursors:          supported,
		FeatureOfflineWrites:    supported,
		FeaturePrivateResources: supported,
		FeatureIdempotency:      supported,
		FeatureTombstones:       supported,
		FeatureRichText:         {Support: SupportPartial, Reason: "portable Markdown is preserved; provider-native opaque blocks are unavailable"},
		FeatureDeepLinks:        unsupported("a bare Git repository exposes no provider deep-link contract"),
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
		SchemaVersion: SchemaVersion, Provider: GenericGitProvider,
		EvidenceRevision: GenericGitEvidenceRevision,
		Resources: map[ArtifactKind]ResourceCapability{
			ArtifactNote: {
				RemoteKinds: []string{"git_note"}, Operations: operations(OperationRead, OperationCreate, OperationEdit, OperationDelete),
				Fields:   cloneFields("title", "body", "visibility", "mentions", "attachments"),
				Features: cloneFeatures(),
			},
			ArtifactComment: {
				RemoteKinds: []string{"git_comment"}, Operations: operations(OperationRead, OperationCreate, OperationEdit, OperationDelete, OperationReply, OperationReact, OperationResolve),
				Fields:   cloneFields("body", "visibility", "parent", "mentions", "attachments", "reactions", "resolved"),
				Features: cloneFeatures(),
			},
		},
	}
}

func GitAdapterMapping() MappingProfile {
	return MappingProfile{Version: GenericGitEvidenceRevision, Kinds: map[ArtifactKind]KindMapping{
		ArtifactNote: {
			RemoteKind: "git_note",
			Fields:     map[Field]string{FieldTitle: "title", FieldBody: "body", FieldVisibility: "visibility", FieldMentions: "mentions", FieldAttachments: "attachments"},
		},
		ArtifactComment: {
			RemoteKind: "git_comment",
			Fields:     map[Field]string{FieldBody: "body", FieldVisibility: "visibility", FieldParent: "parent", FieldMentions: "mentions", FieldAttachments: "attachments", FieldReactions: "reactions", FieldResolved: "resolved"},
		},
	}}
}

func (a *GitAdapter) Describe(_ context.Context, connection ConnectionRef) (Capabilities, error) {
	if a == nil {
		return Capabilities{}, errors.New("generic Git adapter is required")
	}
	if connection.Provider != GenericGitProvider || strings.TrimSpace(connection.Account) == "" || strings.TrimSpace(connection.Profile) == "" {
		return Capabilities{}, errors.New("generic Git connection provider, account, and Profile are required")
	}
	return GitAdapterCapabilities(), nil
}

// gitSyncEntry is the per-document record in the committed sidecar index.
// Unlike Local Markdown's index (which lives OUTSIDE the synced folder and
// is only ever a local cache the folder-walk can rebuild), this index is
// committed INSIDE the synced namespace: after this adapter's mandatory
// pull-before-write realignment, the working tree always exactly matches
// whatever was last pushed, so the index IS the authoritative ledger of
// sequence numbers and tombstones, not a derived cache of them.
type gitSyncEntry struct {
	RemoteID     string                   `json:"remote_id"`
	BindingID    string                   `json:"binding_id"`
	RelativePath string                   `json:"relative_path,omitempty"`
	Sequence     uint64                   `json:"sequence"`
	Metadata     localMarkdownFrontmatter `json:"metadata"`
	// ContentDigest lets PushCapability detect an ordinary content edit to an
	// already-synced document. CommitSHA cannot serve this purpose: it names
	// the commit that LAST wrote this entry, which is only known AFTER that
	// commit exists -- not at the point the sequence-bump decision is made,
	// before this push's own commit has happened. digestBytes(raw) (or a
	// fixed sentinel for a tombstone, which carries no raw body) is computable
	// up front, mirroring local_markdown.go's prior.Digest != remoteRevision
	// check -- the condition this adapter was missing.
	ContentDigest string `json:"content_digest,omitempty"`
	// Commit provenance: the Preview/Source contract this adapter receives
	// carries no NoteDocument/CommentEntry AuthorRef (Field has no author
	// value; Provenance only tracks Origin/Provider/Account/RemoteID), so
	// this records exactly what IS genuinely available at this layer -- the
	// Git commit's own native identity and timestamp, linked durably to the
	// document it wrote. CommitAuthor reflects the ambient git identity that
	// performed the sync (the environment this adapter delegates auth to),
	// not the collaboration-layer human/agent author.
	CommitSHA     string    `json:"commit_sha"`
	CommitAuthor  string    `json:"commit_author"`
	CommitEmail   string    `json:"commit_email"`
	CommitAt      time.Time `json:"commit_at"`
	CommitMessage string    `json:"commit_message"`
}

type gitSyncPush struct {
	RequestDigest string               `json:"request_digest"`
	Result        CapabilityPushResult `json:"result"`
}

type gitSyncIndex struct {
	SchemaVersion int                     `json:"schema_version"`
	Sequence      uint64                  `json:"sequence"`
	Entries       map[string]gitSyncEntry `json:"entries"`
	Pushes        map[string]gitSyncPush  `json:"pushes"`
}

func emptyGitSyncIndex() gitSyncIndex {
	return gitSyncIndex{SchemaVersion: gitSyncSchemaVersion, Entries: map[string]gitSyncEntry{}, Pushes: map[string]gitSyncPush{}}
}

func (a *GitAdapter) validateRequestBinding(binding CapabilityBinding, push bool) error {
	if a == nil {
		return errors.New("generic Git adapter is required")
	}
	if binding.Capability != CollaborationCapability || binding.Provider != GenericGitProvider || binding.Account == "" || binding.Profile == "" || binding.Credential.Profile != binding.Profile {
		return errors.New("generic Git requires a collaboration binding and account/Profile identity")
	}
	if push && !binding.PushEnabled || !push && !binding.PullEnabled {
		return errors.New("generic Git binding direction refuses this operation")
	}
	root, err := filepath.Abs(binding.RemoteContainer)
	if err != nil || filepath.Clean(root) != a.repository {
		return errors.New("generic Git binding container does not match the configured repository")
	}
	return nil
}

func (a *GitAdapter) namespacePath(elems ...string) string {
	return filepath.Join(append([]string{a.repository, filepath.FromSlash(a.namespace)}, elems...)...)
}

// repoRelative turns a path relative to the adapter's namespace into a
// pathspec relative to the repository ROOT, which is what every git command
// below is invoked against (gitSyncRunner always runs with -C a.repository).
func (a *GitAdapter) repoRelative(relative string) string {
	if a.namespace == "" {
		return relative
	}
	return filepath.ToSlash(filepath.Join(a.namespace, relative))
}

// alignToRemote is the "pull-before-push" discipline shared by Push and
// Pull: fetch, then hard-reset the exclusively-owned working tree to
// exactly the fetched remote tip (or leave an unborn branch when the
// remote has no commits for it yet). Nothing in this adapter reads or
// writes a document before this has run, so every operation starts from
// verified-current remote state rather than a possibly-stale local view.
func (a *GitAdapter) alignToRemote(ctx context.Context, git gitSyncRunner) (remoteTip string, err error) {
	if _, err := git.run(ctx, gitSyncFetchTimeout, "fetch", "--prune", "--quiet", a.remote); err != nil {
		return "", gitSyncFailure(FailureTransient, "fetch_failed", errors.New("could not fetch the configured Git remote"))
	}
	tip, verifyErr := git.run(ctx, gitSyncCommandTimeout, "rev-parse", "--verify", "--quiet", "refs/remotes/"+a.remote+"/"+a.branch+"^{commit}")
	remoteTip = strings.TrimSpace(string(tip))
	if verifyErr != nil || remoteTip == "" {
		remoteTip = ""
		// Unborn-branch case, distinct from "reset to remoteTip" below: there
		// is no remote commit to check out INTO, so `checkout -B <branch>`
		// with no target is a no-op when already on that branch -- it does
		// NOT discard a local commit left by a push that committed here and
		// then crashed before its own `git push` ran (the orphaned-attempt
		// class this adapter's crash-safety doctrine already handles for the
		// remoteTip != "" case). Force the branch back to a genuinely unborn
		// state explicitly: delete the ref (a no-op if it doesn't exist --
		// verified safe on a real repo), re-point HEAD at it symbolically,
		// and empty the index, so an orphaned local commit is discarded the
		// same as a diverged one is, rather than being silently read back as
		// confirmed state by the loadIndex() call that follows this.
		if _, err := git.run(ctx, gitSyncCommandTimeout, "update-ref", "-d", "refs/heads/"+a.branch); err != nil {
			return "", gitSyncFailure(FailureTransient, "checkout_failed", errors.New("could not discard an orphaned local commit before the first push"))
		}
		if _, err := git.run(ctx, gitSyncCommandTimeout, "symbolic-ref", "HEAD", "refs/heads/"+a.branch); err != nil {
			return "", gitSyncFailure(FailureTransient, "checkout_failed", errors.New("could not align HEAD to the unborn branch"))
		}
		if _, err := git.run(ctx, gitSyncCommandTimeout, "read-tree", "--empty"); err != nil {
			return "", gitSyncFailure(FailureTransient, "checkout_failed", errors.New("could not clear the index before the first push"))
		}
	} else if _, err := git.run(ctx, gitSyncCommandTimeout, "checkout", "-B", a.branch, remoteTip); err != nil {
		return "", gitSyncFailure(FailureTransient, "checkout_failed", errors.New("could not align the local working tree to the Git remote"))
	}
	// Clean unconditionally now (was remoteTip-only): a crashed first push
	// can leave stray untracked artifact files on an unborn branch exactly
	// as it can on an established one, and clean -fdx is a safe no-op on an
	// already-clean tree.
	if _, err := git.run(ctx, gitSyncCommandTimeout, "clean", "-fdx", "--quiet"); err != nil {
		return "", gitSyncFailure(FailureTransient, "clean_failed", errors.New("could not clear stray files from a prior attempt"))
	}
	return remoteTip, nil
}

func (a *GitAdapter) loadIndex() (gitSyncIndex, error) {
	raw, err := os.ReadFile(a.namespacePath(gitSyncIndexName))
	if errors.Is(err, fs.ErrNotExist) {
		return emptyGitSyncIndex(), nil
	}
	if err != nil {
		return gitSyncIndex{}, fmt.Errorf("read generic Git sidecar index: %w", err)
	}
	var index gitSyncIndex
	if err := decodeOwnedMarkdownJSON(raw, &index); err != nil {
		return gitSyncIndex{}, errors.New("generic Git sidecar index is invalid or contains unsupported metadata; refusing to overwrite it")
	}
	if index.SchemaVersion != gitSyncSchemaVersion {
		return gitSyncIndex{}, fmt.Errorf("unsupported generic Git sidecar index schema %d", index.SchemaVersion)
	}
	if index.Entries == nil {
		index.Entries = map[string]gitSyncEntry{}
	}
	if index.Pushes == nil {
		index.Pushes = map[string]gitSyncPush{}
	}
	return index, nil
}

func (a *GitAdapter) reconcileDocuments(index gitSyncIndex, binding CapabilityBinding) (map[string]localMarkdownDocument, error) {
	documents := map[string]localMarkdownDocument{}
	for remoteID, entry := range index.Entries {
		if entry.BindingID != binding.ID {
			continue
		}
		if entry.Metadata.Tombstone {
			documents[remoteID] = localMarkdownDocument{metadata: entry.Metadata, remoteRevision: entry.CommitSHA, relativePath: entry.RelativePath}
			continue
		}
		path := a.namespacePath(filepath.FromSlash(entry.RelativePath))
		raw, err := readBoundedFile(path, gitSyncMaxFileBytes)
		if err != nil {
			return nil, fmt.Errorf("read generic Git artifact %q: %w", remoteID, err)
		}
		if err := refuseSymlink(path); err != nil {
			return nil, err
		}
		metadata, body, managed, err := parseLocalMarkdown(raw)
		if err != nil || !managed {
			return nil, fmt.Errorf("parse generic Git artifact %q: %w", remoteID, err)
		}
		if err := validateGitMetadata(metadata, binding); err != nil {
			return nil, err
		}
		documents[remoteID] = localMarkdownDocument{metadata: metadata, body: body, remoteRevision: entry.CommitSHA, relativePath: entry.RelativePath}
	}
	return documents, nil
}

func (a *GitAdapter) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	if err := a.validateRequestBinding(request.Binding, true); err != nil {
		return CapabilityPushResult{}, gitSyncFailure(FailurePermanent, "invalid_binding", err)
	}
	if strings.TrimSpace(request.IdempotencyKey) == "" {
		return CapabilityPushResult{}, gitSyncFailure(FailurePermanent, "invalid_envelope", errors.New("idempotency key is required"))
	}
	var preview Preview
	if err := json.Unmarshal(request.Payload, &preview); err != nil || ValidatePreviewForPush(preview) != nil {
		return CapabilityPushResult{}, gitSyncFailure(FailurePermanent, "invalid_payload", errors.New("reviewed collaboration preview is invalid"))
	}
	if request.PreviewDigest != preview.Digest || !validProofDigest(request.ReviewDigest) || preview.BindingID != request.Binding.ID || preview.Connection.Provider != request.Binding.Provider || preview.Connection.Account != request.Binding.Account || preview.Connection.Profile != request.Binding.Profile || preview.RemoteContainer != request.Binding.RemoteContainer {
		return CapabilityPushResult{}, gitSyncFailure(FailurePermanent, "identity_mismatch", errors.New("reviewed preview does not match the generic Git binding"))
	}
	release, err := basestore.Lock(filepath.Join(a.repository, ".git", "commandem-collabsync"))
	if err != nil {
		return CapabilityPushResult{}, gitSyncFailure(FailureTransient, "lock_failed", errors.New("could not acquire the generic Git adapter lock"))
	}
	defer release()

	git := gitSyncRunner{root: a.repository}
	preFetchTip, err := a.alignToRemote(ctx, git)
	if err != nil {
		return CapabilityPushResult{}, err
	}
	index, err := a.loadIndex()
	if err != nil {
		return CapabilityPushResult{}, err
	}
	requestDigest := digestBytes(mustJSON(request))
	if prior, ok := index.Pushes[request.IdempotencyKey]; ok {
		if prior.RequestDigest != requestDigest {
			return CapabilityPushResult{}, gitSyncFailure(FailurePermanent, "idempotency_collision", errors.New("idempotency key was reused for different reviewed bytes"))
		}
		return prior.Result, nil
	}
	documents, err := a.reconcileDocuments(index, request.Binding)
	if err != nil {
		return CapabilityPushResult{}, err
	}

	remoteID := gitRemoteID(request.Binding.ID, preview.SourceKind, preview.SourceID)
	document, exists := documents[remoteID]
	if !exists {
		document = localMarkdownDocument{metadata: localMarkdownFrontmatter{SchemaVersion: localMarkdownSchemaVersion, BindingID: request.Binding.ID, Provider: request.Binding.Provider, Account: request.Binding.Account, RemoteID: remoteID, Kind: preview.SourceKind, SourceID: preview.SourceID, Target: preview.Target, Visibility: preview.Egress.Visibility}}
	}
	if preview.Operation == OperationReact || preview.Operation == OperationResolve {
		if !exists || document.metadata.Tombstone {
			return CapabilityPushResult{}, gitSyncFailure(FailurePermanent, "missing_remote", errors.New("partial operation requires an existing Git artifact"))
		}
	}
	document.metadata.SchemaVersion = localMarkdownSchemaVersion
	document.metadata.BindingID, document.metadata.Provider, document.metadata.Account = request.Binding.ID, request.Binding.Provider, request.Binding.Account
	document.metadata.RemoteID, document.metadata.Kind, document.metadata.SourceID = remoteID, preview.SourceKind, preview.SourceID
	document.metadata.SourceRevision, document.metadata.Target = preview.SourceRevision, preview.Target
	deleted := preview.Operation == OperationDelete
	if deleted {
		document.metadata.Tombstone, document.body = true, ""
		document.metadata = localMarkdownTombstoneMetadata(document.metadata)
	} else {
		document.metadata.Tombstone = false
		if err := applyLocalMarkdownWrites(&document, preview.Writes); err != nil {
			return CapabilityPushResult{}, gitSyncFailure(FailurePermanent, "invalid_payload", err)
		}
	}
	if document.relativePath == "" {
		document.relativePath = filepath.Join(localMarkdownKindDir(preview.SourceKind), remoteID+".md")
	}
	path := a.namespacePath(filepath.FromSlash(document.relativePath))
	if err := refuseSymlink(path); err != nil {
		return CapabilityPushResult{}, gitSyncFailure(FailurePermanent, "invalid_artifact_path", err)
	}
	commitMessage := gitSyncCommitMessage(request.Binding.ID, remoteID, preview)
	var raw []byte
	if !deleted {
		raw, err = renderLocalMarkdown(document.metadata, document.body)
		if err != nil {
			return CapabilityPushResult{}, gitSyncFailure(FailurePermanent, "encode_failed", err)
		}
		if len(raw) > gitSyncMaxFileBytes {
			return CapabilityPushResult{}, gitSyncFailure(FailurePermanent, "artifact_too_large", errors.New("generic Git artifact exceeds the bounded file size"))
		}
		if err := basestore.WriteAtomic(path, raw, 0o600); err != nil {
			return CapabilityPushResult{}, gitSyncFailure(FailureTransient, "write_failed", err)
		}
		if _, err := git.run(ctx, gitSyncCommandTimeout, "add", "--", a.repoRelative(document.relativePath)); err != nil {
			return CapabilityPushResult{}, gitSyncFailure(FailureTransient, "git_add_failed", err)
		}
	} else if _, err := os.Stat(path); err == nil {
		if err := refuseSymlink(path); err != nil {
			return CapabilityPushResult{}, err
		}
		if _, err := git.run(ctx, gitSyncCommandTimeout, "rm", "--quiet", "--", a.repoRelative(document.relativePath)); err != nil {
			return CapabilityPushResult{}, gitSyncFailure(FailureTransient, "git_rm_failed", err)
		}
	}

	// A tombstone has no raw body (deleted above the `if !deleted` branch);
	// a fixed sentinel distinct from any real digestBytes output still lets
	// the comparison detect a create->tombstone or tombstone->create flip
	// via the existing Metadata.Tombstone check below, without needing a
	// digest of nothing.
	contentDigest := "tombstone"
	if !deleted {
		contentDigest = digestBytes(raw)
	}
	prior, hadPrior := index.Entries[remoteID]
	sequence := prior.Sequence
	if !hadPrior || prior.Metadata.Tombstone != document.metadata.Tombstone || prior.ContentDigest != contentDigest {
		index.Sequence++
		sequence = index.Sequence
	}
	entry := gitSyncEntry{RemoteID: remoteID, BindingID: request.Binding.ID, RelativePath: document.relativePath, Sequence: sequence, Metadata: localMarkdownIndexMetadata(document.metadata), ContentDigest: contentDigest, CommitMessage: commitMessage}
	indexPath := a.namespacePath(gitSyncIndexName)

	writeIndexCommit := func(withEntry gitSyncEntry, message string) (gitSyncIndex, error) {
		next := index
		next.Entries = cloneGitSyncEntries(index.Entries)
		next.Entries[remoteID] = withEntry
		raw, err := json.MarshalIndent(next, "", "  ")
		if err != nil {
			return gitSyncIndex{}, gitSyncFailure(FailurePermanent, "encode_failed", err)
		}
		if err := basestore.WriteAtomic(indexPath, append(raw, '\n'), 0o600); err != nil {
			return gitSyncIndex{}, gitSyncFailure(FailureTransient, "write_failed", err)
		}
		if _, err := git.run(ctx, gitSyncCommandTimeout, "add", "--", a.repoRelative(gitSyncIndexName)); err != nil {
			return gitSyncIndex{}, gitSyncFailure(FailureTransient, "git_add_failed", err)
		}
		if _, err := git.run(ctx, gitSyncCommandTimeout, "commit", "--quiet", "-m", message); err != nil {
			return gitSyncIndex{}, gitSyncFailure(FailureTransient, "commit_failed", errors.New("could not create the generic Git commit"))
		}
		return next, nil
	}

	// First commit: the artifact write (or delete) plus a sidecar entry
	// carrying no commit identity yet -- this commit's own SHA cannot be
	// known before it exists. gitSyncLastCommit reads that SHA immediately
	// after, which is the commit provenance the task asks for: the exact
	// commit, with its own native author/timestamp, that changed this
	// Note/Comment.
	index, err = writeIndexCommit(entry, commitMessage)
	if err != nil {
		return CapabilityPushResult{}, err
	}
	commitSHA, author, email, committedAt, err := gitSyncLastCommit(ctx, git)
	if err != nil {
		return CapabilityPushResult{}, err
	}
	entry.CommitSHA, entry.CommitAuthor, entry.CommitEmail, entry.CommitAt = commitSHA, author, email, committedAt
	result := CapabilityPushResult{RemoteID: remoteID, RemoteRevision: commitSHA, NextCursor: strconv.FormatUint(index.Sequence, 10)}
	index.Pushes[request.IdempotencyKey] = gitSyncPush{RequestDigest: requestDigest, Result: result}

	// Second commit: a separate, ordinary bookkeeping commit that records
	// the FIRST commit's identity into the sidecar so a pull anywhere can
	// read it back. This never rewrites or amends the content commit above;
	// it is a plain new commit on top of it, consistent with never
	// rewriting history that might already be visible to a concurrent
	// reader even before the push below.
	if _, err := writeIndexCommit(entry, "commandem: record provenance for "+remoteID); err != nil {
		return CapabilityPushResult{}, err
	}

	if pushErr := a.pushWithConflictDetection(ctx, git, preFetchTip); pushErr != nil {
		return CapabilityPushResult{}, pushErr
	}
	return result, nil
}

// pushWithConflictDetection is the task's required "pull-before-push
// conflict detection": a plain, non-force push of our new commit (built on
// top of preFetchTip) is itself an atomic compare-and-swap, because Git's
// receive side rejects it the instant the remote has moved past
// preFetchTip. On rejection this NEVER force-pushes and never retries the
// merge itself -- it surfaces a transient failure so the engine's existing
// retry/backoff (already proven by the throttled-partial-outage conformance
// check) re-runs the whole Push from a fresh alignToRemote, which discards
// the now-orphaned local commit rather than losing the concurrent edit that
// beat it to the remote.
func (a *GitAdapter) pushWithConflictDetection(ctx context.Context, git gitSyncRunner, preFetchTip string) error {
	refspec := "HEAD:refs/heads/" + a.branch
	if _, err := git.run(ctx, gitSyncFetchTimeout, "push", a.remote, refspec); err == nil {
		return nil
	}
	if _, fetchErr := git.run(ctx, gitSyncFetchTimeout, "fetch", "--prune", "--quiet", a.remote); fetchErr == nil {
		tip, _ := git.run(ctx, gitSyncCommandTimeout, "rev-parse", "--verify", "--quiet", "refs/remotes/"+a.remote+"/"+a.branch+"^{commit}")
		if strings.TrimSpace(string(tip)) != preFetchTip {
			return gitSyncFailure(FailureTransient, "push_diverged", errors.New("the Git remote advanced since the last pull; refusing to overwrite, will retry after a fresh pull"))
		}
	}
	return gitSyncFailure(FailureTransient, "push_rejected", errors.New("git push was rejected; will retry after a fresh pull"))
}

func (a *GitAdapter) PullCapability(ctx context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
	if err := a.validateRequestBinding(request.Binding, false); err != nil {
		return CapabilityPullPage{}, gitSyncFailure(FailurePermanent, "invalid_binding", err)
	}
	if request.Limit <= 0 || request.Limit > 500 {
		return CapabilityPullPage{}, gitSyncFailure(FailurePermanent, "invalid_limit", errors.New("pull limit must be between 1 and 500"))
	}
	cursor, err := parseGitSyncCursor(request.Cursor)
	if err != nil {
		return CapabilityPullPage{}, gitSyncFailure(FailurePermanent, "cursor_invalid", err)
	}
	release, err := basestore.Lock(filepath.Join(a.repository, ".git", "commandem-collabsync"))
	if err != nil {
		return CapabilityPullPage{}, gitSyncFailure(FailureTransient, "lock_failed", errors.New("could not acquire the generic Git adapter lock"))
	}
	defer release()

	git := gitSyncRunner{root: a.repository}
	if _, err := a.alignToRemote(ctx, git); err != nil {
		return CapabilityPullPage{}, err
	}
	index, err := a.loadIndex()
	if err != nil {
		return CapabilityPullPage{}, err
	}
	if cursor > index.Sequence {
		return CapabilityPullPage{}, gitSyncFailure(FailurePermanent, "cursor_invalid", errors.New("pull cursor is ahead of the generic Git journal"))
	}
	documents, err := a.reconcileDocuments(index, request.Binding)
	if err != nil {
		return CapabilityPullPage{}, err
	}
	entries := make([]gitSyncEntry, 0, len(index.Entries))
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
	page := CapabilityPullPage{Events: []CapabilityRemoteEvent{}}
	last := cursor
	for _, entry := range entries {
		document, ok := documents[entry.RemoteID]
		if !ok {
			document = localMarkdownDocument{metadata: entry.Metadata, remoteRevision: entry.CommitSHA, relativePath: entry.RelativePath}
		}
		event, err := gitSyncEvent(document, request.Binding)
		if err != nil {
			return CapabilityPullPage{}, err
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
	return page, nil
}

func gitSyncEvent(document localMarkdownDocument, binding CapabilityBinding) (CapabilityRemoteEvent, error) {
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
	eventID := "gitevt-" + localMarkdownShortDigest(metadata.RemoteID+"\x00"+document.remoteRevision+"\x00"+strconv.FormatBool(source.Tombstone))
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

func validateGitMetadata(metadata localMarkdownFrontmatter, binding CapabilityBinding) error {
	if metadata.SchemaVersion != localMarkdownSchemaVersion {
		return fmt.Errorf("unsupported generic Git artifact schema %d", metadata.SchemaVersion)
	}
	if metadata.Provider != binding.Provider || metadata.Account != binding.Account {
		return errors.New("generic Git artifact provenance does not match its binding")
	}
	if metadata.RemoteID != gitRemoteID(binding.ID, metadata.Kind, metadata.SourceID) {
		return errors.New("generic Git stable remote id is invalid")
	}
	if err := validateSource(Source{Kind: metadata.Kind, ID: metadata.SourceID, Revision: metadata.SourceRevision, Target: metadata.Target, Visibility: metadata.Visibility, Title: metadata.Title, ParentID: metadata.ParentID, Mentions: metadata.Mentions, Attachments: metadata.Attachments, Reactions: metadata.Reactions, Resolved: metadata.Resolved, Tombstone: metadata.Tombstone, Provenance: Provenance{Origin: OriginProvider, Provider: binding.Provider, Account: binding.Account, RemoteID: metadata.RemoteID}}); err != nil {
		return fmt.Errorf("invalid generic Git artifact: %w", err)
	}
	return nil
}

func gitRemoteID(bindingID string, kind ArtifactKind, sourceID string) string {
	return "gitdoc-" + localMarkdownShortDigest(bindingID+"\x00"+kind.String()+"\x00"+sourceID)
}

func gitSyncCommitMessage(bindingID, remoteID string, preview Preview) string {
	return fmt.Sprintf("commandem: sync %s %s\n\nBindingID: %s\nRemoteID: %s\nSourceID: %s\nOperation: %s", preview.SourceKind, preview.Operation, bindingID, remoteID, preview.SourceID, preview.Operation)
}

func gitSyncLastCommit(ctx context.Context, git gitSyncRunner) (sha, author, email string, committedAt time.Time, err error) {
	out, runErr := git.run(ctx, gitSyncCommandTimeout, "log", "-1", "--format=%H%x1f%an%x1f%ae%x1f%aI")
	if runErr != nil {
		return "", "", "", time.Time{}, gitSyncFailure(FailureTransient, "log_failed", errors.New("could not read the generic Git commit that was just created"))
	}
	fields := strings.SplitN(strings.TrimSpace(string(out)), "\x1f", 4)
	if len(fields) != 4 {
		return "", "", "", time.Time{}, gitSyncFailure(FailureTransient, "log_failed", errors.New("generic Git commit metadata was malformed"))
	}
	parsed, parseErr := time.Parse(time.RFC3339, fields[3])
	if parseErr != nil {
		return "", "", "", time.Time{}, gitSyncFailure(FailureTransient, "log_failed", errors.New("generic Git commit timestamp was malformed"))
	}
	return fields[0], fields[1], fields[2], parsed, nil
}

func parseGitSyncCursor(value string) (uint64, error) {
	if strings.TrimSpace(value) == "" {
		return 0, nil
	}
	cursor, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, errors.New("generic Git cursor must be an unsigned sequence")
	}
	return cursor, nil
}

func cloneGitSyncEntries(in map[string]gitSyncEntry) map[string]gitSyncEntry {
	out := make(map[string]gitSyncEntry, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func gitSyncFailure(kind FailureKind, code string, cause error) error {
	return &DeliveryError{Kind: kind, Code: code, Cause: cause}
}

// gitSyncRunner shells the local git CLI directly rather than reimplementing
// Git transport or credential resolution, per the spike doc's auth analysis:
// "delegate to the user's already-configured git/SSH/credential helper."
// Unlike git_workspace_inspect.go's deliberately paranoid read-only
// gitWorkspaceReader (which disables credential.helper and protocol.allow
// entirely, since it is never supposed to touch a remote), this runner must
// allow both -- fetch/push need them -- so it is a distinct type rather than
// a reuse of that one. It still disables hooks (so a non-interactive sync
// never runs a target repository's own pre-commit/post-commit scripts),
// GPG signing (so a configured signing key never blocks on a passphrase
// prompt), and the terminal credential prompt (so a missing non-interactive
// credential fails fast instead of hanging). Output is bounded and command
// errors are translated to fixed-content messages: raw git stderr is never
// returned to a caller, matching this package's established doctrine of
// never surfacing raw subprocess diagnostics.
type gitSyncRunner struct{ root string }

func (r gitSyncRunner) run(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error) {
	if ctx == nil {
		return nil, errors.New("generic Git command requires a context")
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	full := append([]string{
		"--no-optional-locks", "-c", "core.hooksPath=" + os.DevNull,
		"-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false", "-C", r.root,
	}, args...)
	cmd := exec.CommandContext(runCtx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	cmd.WaitDelay = time.Second
	var stdout gitInspectionOutput
	cmd.Stdout, cmd.Stderr = &stdout, io.Discard
	err := cmd.Run()
	if stdout.exceeded {
		return nil, errors.New("generic Git command output exceeds the bounded limit")
	}
	if runCtx.Err() != nil {
		return nil, errors.New("generic Git command was canceled or timed out")
	}
	if err == nil {
		return stdout.Bytes(), nil
	}
	return nil, errors.New("generic Git command failed")
}
