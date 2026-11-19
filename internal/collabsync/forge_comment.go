package collabsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	basestore "github.com/CommandemAI/commandem/internal/store"
)

// ForgeGitHubProvider is the provider identity of the optional GitHub forge
// comment adapter. It is distinct from the Local Markdown reference adapter and
// the test-only adversarial fake so a binding, review, and receipt can name it
// unambiguously.
const (
	ForgeGitHubProvider         = "forge_github"
	ForgeGitHubEvidenceRevision = "forge-github/gh-cli/v1"
	forgeCommentSchemaVersion   = 1
	forgeCommentIndexName       = ".commandem-forge-comment-index.json"
)

// ForgePosture mirrors the manifest/settings.toml `forge` field
// (registry.ForgeGitHub / registry.ForgeNone), consumed rather than reinvented.
// The GitHub comment adapter is APPLICABLE only when the resolved posture is
// github; any other value (none, or a not-yet-supported forge such as gitlab)
// discloses cleanly as unavailable instead of erroring confusingly. collabsync
// stays pure and does not import internal/registry or internal/health, so the
// caller resolves the posture (health.LoadPosture(dir).Forge, normalized by
// registry.ForgeOrDefault) and passes the raw string in.
type ForgePosture string

const (
	ForgePostureGitHub ForgePosture = "github"
	ForgePostureNone   ForgePosture = "none"
)

// forgeIsGitHub matches registry.ForgeOrDefault(raw) == registry.ForgeGitHub
// exactly (empty -> github default; case-insensitive), without importing the
// registry package. Any other non-empty value (e.g. "none", "gitlab") means
// the GitHub adapter does not apply.
func forgeIsGitHub(raw string) bool {
	v := strings.ToLower(strings.TrimSpace(raw))
	return v == "" || v == "github"
}

// ForgeUnavailableError is the CLEAN disclosure returned when the GitHub forge
// adapter is asked to describe or write for a project whose forge posture is
// not github. It is deliberately self-describing (it names the forge value and
// states that the local comment thread is unaffected) so `forge = "none"` never
// surfaces as a confusing failure. It is NOT a DeliveryError: Describe is a
// discovery call, not a delivery.
type ForgeUnavailableError struct {
	Forge string
}

func (e *ForgeUnavailableError) Error() string {
	forge := strings.ToLower(strings.TrimSpace(e.Forge))
	switch forge {
	case "", "none":
		return "no forge is configured for this project (forge = \"none\"); comments stay in the local thread and are not mirrored"
	default:
		return fmt.Sprintf("forge %q has no external-comment adapter yet; comments stay in the local thread and are not mirrored", e.Forge)
	}
}

// ForgeDisclosure is the content-free availability projection a product surface
// renders to explain why an external destination is or is not offered. It
// carries no credential, repository, or comment content.
type ForgeDisclosure struct {
	Provider  string `json:"provider"`
	Forge     string `json:"forge"`
	Available bool   `json:"available"`
	Reason    string `json:"reason"`
}

// GHCommand is one argv/stdin invocation of the `gh` CLI. Commands are argv
// vectors, never shell strings, matching the planning-sync GitHub executor.
type GHCommand struct {
	Args  []string
	Stdin []byte
}

// GHResult captures a completed `gh` invocation. A non-zero ExitCode is a
// captured RESULT (with a nil error from Run), not a Go error; only a failure
// to START the process returns a non-nil error from GHRunner.Run.
type GHResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// GHRunner is the deterministic seam over the `gh` CLI. Production uses
// ExecGHRunner; tests inject a fake so the adapter's push/pull, dedup, and
// error-classification paths run hermetically with no network and no real gh.
type GHRunner interface {
	Run(context.Context, GHCommand) (GHResult, error)
}

// ExecGHRunner shells the real `gh` CLI. Authentication is `gh`'s own concern
// (gh auth / GH_TOKEN), which is exactly why a PRIVATE repository works without
// a public URL: gh carries the authenticated identity to the GitHub API.
type ExecGHRunner struct {
	environment []string
}

func NewExecGHRunner() ExecGHRunner { return ExecGHRunner{} }

func (r ExecGHRunner) Run(ctx context.Context, command GHCommand) (GHResult, error) {
	cmd := exec.CommandContext(ctx, "gh", command.Args...)
	cmd.Env = r.environment
	if len(command.Stdin) > 0 {
		cmd.Stdin = bytes.NewReader(command.Stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := GHResult{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if err == nil {
		return result, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.ExitCode = exitErr.ExitCode()
		return result, nil
	}
	// The process could not start (gh absent, permission, etc).
	return GHResult{}, err
}

// ForgeCommentAdapter mirrors a reviewed native Comment to a GitHub issue
// comment through the authenticated `gh` CLI. It is an optional, forge-gated
// capability: it advertises capability only when the project's forge posture is
// github, discloses cleanly otherwise, and never assumes GitHub is present.
type ForgeCommentAdapter struct {
	forge    string
	runner   GHRunner
	stateDir string
}

// NewGitHubForgeCommentAdapter builds the adapter for a project whose resolved
// forge posture is `forge` (the manifest/settings.toml value; empty or "github"
// enables it). stateDir owns the mode-0600 idempotency sidecar; runner is the
// gh seam (nil defaults to the real ExecGHRunner).
func NewGitHubForgeCommentAdapter(forge string, runner GHRunner, stateDir string) (*ForgeCommentAdapter, error) {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return nil, errors.New("forge comment adapter state directory is required")
	}
	abs, err := filepath.Abs(stateDir)
	if err != nil {
		return nil, errors.New("forge comment adapter state directory is invalid")
	}
	if runner == nil {
		runner = ExecGHRunner{}
	}
	return &ForgeCommentAdapter{forge: forge, runner: runner, stateDir: filepath.Clean(abs)}, nil
}

func (a *ForgeCommentAdapter) available() bool {
	return a != nil && forgeIsGitHub(a.forge)
}

// Disclosure states whether the adapter is available for this project's forge
// posture and why, for a product surface that must explain the absence of an
// external destination rather than hide it.
func (a *ForgeCommentAdapter) Disclosure() ForgeDisclosure {
	forge := ""
	if a != nil {
		forge = a.forge
	}
	if a.available() {
		return ForgeDisclosure{Provider: ForgeGitHubProvider, Forge: "github", Available: true, Reason: "authenticated GitHub issue-comment mirroring through the gh CLI"}
	}
	return ForgeDisclosure{Provider: ForgeGitHubProvider, Forge: strings.ToLower(strings.TrimSpace(forge)), Available: false, Reason: (&ForgeUnavailableError{Forge: forge}).Error()}
}

// ForgeGitHubCapabilities is deliberately narrower than the canonical contract.
// A GitHub issue comment preserves a Markdown body, is reachable in a PRIVATE
// repository through authenticated gh, deletes to a tombstone, and dedupes
// through the adapter's idempotency sidecar. It does NOT model per-comment
// audience (repo visibility governs), threaded replies, reactions/resolution,
// uploaded attachments, or webhooks, and inbound reconciliation is a later
// slice, so read is not advertised.
func ForgeGitHubCapabilities() Capabilities {
	supported := Capability{Support: SupportSupported}
	partial := func(reason string) Capability { return Capability{Support: SupportPartial, Reason: reason} }
	unsupported := func(reason string) Capability { return Capability{Support: SupportUnsupported, Reason: reason} }
	fields := map[string]FieldCapability{
		"body":       {Capability: supported},
		"visibility": {Capability: partial("GitHub issue comments have no per-comment audience; the repository's visibility governs and is disclosed in the review")},
	}
	features := map[Feature]Capability{
		FeatureRevisionHistory:  unsupported("gh comment edits replace the body; GitHub's edit history is not modeled here"),
		FeaturePreconditions:    unsupported("the gh comment API exposes no optimistic compare-and-swap primitive"),
		FeatureReactions:        unsupported("comment reactions use a separate GitHub API not modeled here"),
		FeatureMentions:         partial("@-mentions render inside the Markdown body; structured mention refs are not mapped"),
		FeatureAttachments:      unsupported("the gh comment API does not upload attachment files"),
		FeaturePermissions:      partial("repository-level gh authorization governs; per-comment ACLs are not modeled"),
		FeatureWatchers:         unsupported("issue watchers are a repository setting, not a per-comment control"),
		FeatureWebhooks:         unsupported("this slice mirrors outbound; no webhook receiver is configured"),
		FeatureCursors:          partial("cursor plumbing is present; inbound comment reconciliation is a later slice"),
		FeatureOfflineWrites:    supported,
		FeaturePrivateResources: supported,
		FeatureIdempotency:      supported,
		FeatureTombstones:       supported,
		FeatureRichText:         partial("GitHub-flavored Markdown is preserved; GFM-specific extensions may differ from portable Markdown"),
		FeatureDeepLinks:        supported,
	}
	cloneFeatures := func() map[Feature]Capability {
		out := make(map[Feature]Capability, len(features))
		for key, value := range features {
			out[key] = value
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
	operations := func(values ...Operation) map[Operation]Capability {
		out := make(map[Operation]Capability, len(values))
		for _, operation := range values {
			out[operation] = supported
		}
		return out
	}
	return Capabilities{
		SchemaVersion: SchemaVersion, Provider: ForgeGitHubProvider,
		EvidenceRevision: ForgeGitHubEvidenceRevision,
		Resources: map[ArtifactKind]ResourceCapability{
			ArtifactComment: {
				RemoteKinds: []string{"github_issue_comment"},
				Operations:  operations(OperationCreate, OperationEdit, OperationDelete),
				Fields:      cloneFields("body", "visibility"),
				Features:    cloneFeatures(),
			},
		},
	}
}

// ForgeGitHubMapping maps the portable Comment fields onto the GitHub issue
// comment shape. Only the body reaches the API; visibility is retained for the
// reviewed audience disclosure (see the partial visibility capability).
func ForgeGitHubMapping() MappingProfile {
	return MappingProfile{Version: ForgeGitHubEvidenceRevision, Kinds: map[ArtifactKind]KindMapping{
		ArtifactComment: {
			RemoteKind: "github_issue_comment",
			Fields:     map[Field]string{FieldBody: "body", FieldVisibility: "visibility"},
		},
	}}
}

func (a *ForgeCommentAdapter) Describe(_ context.Context, connection ConnectionRef) (Capabilities, error) {
	if a == nil {
		return Capabilities{}, errors.New("forge comment adapter is required")
	}
	if !a.available() {
		// Clean, self-describing disclosure; NOT a confusing error.
		return Capabilities{}, &ForgeUnavailableError{Forge: a.forge}
	}
	if connection.Provider != ForgeGitHubProvider || strings.TrimSpace(connection.Account) == "" || strings.TrimSpace(connection.Profile) == "" {
		return Capabilities{}, errors.New("forge comment connection provider, account, and Profile are required")
	}
	return ForgeGitHubCapabilities(), nil
}

// forgeCommentPush records one delivered idempotency key so a retry after an
// accepted-but-uncompleted write reuses the same provider identity instead of
// posting a second GitHub comment. It stores no comment body and no credential.
type forgeCommentPush struct {
	RequestDigest string               `json:"request_digest"`
	Result        CapabilityPushResult `json:"result"`
}

type forgeCommentIndex struct {
	SchemaVersion int                         `json:"schema_version"`
	Pushes        map[string]forgeCommentPush `json:"pushes"`
	// Remotes maps bindingID+"\x00"+sourceID -> remote comment id, so an edit or
	// delete of a previously-mirrored comment reaches the right GitHub object.
	Remotes map[string]string `json:"remotes"`
}

func emptyForgeCommentIndex() forgeCommentIndex {
	return forgeCommentIndex{SchemaVersion: forgeCommentSchemaVersion, Pushes: map[string]forgeCommentPush{}, Remotes: map[string]string{}}
}

func (a *ForgeCommentAdapter) indexPath() string {
	return filepath.Join(a.stateDir, forgeCommentIndexName)
}

func (a *ForgeCommentAdapter) withIndex(fn func(*forgeCommentIndex) error) error {
	if err := os.MkdirAll(a.stateDir, 0o700); err != nil {
		return fmt.Errorf("create forge comment state dir: %w", err)
	}
	path := a.indexPath()
	release, err := basestore.Lock(path)
	if err != nil {
		return err
	}
	defer release()
	index, err := loadForgeCommentIndex(path)
	if err != nil {
		return err
	}
	if err := fn(&index); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return fmt.Errorf("encode forge comment index: %w", err)
	}
	return basestore.WriteAtomic(path, append(raw, '\n'), 0o600)
}

func loadForgeCommentIndex(path string) (forgeCommentIndex, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return emptyForgeCommentIndex(), nil
	}
	if err != nil {
		return forgeCommentIndex{}, fmt.Errorf("read forge comment index: %w", err)
	}
	var index forgeCommentIndex
	if err := json.Unmarshal(raw, &index); err != nil {
		return forgeCommentIndex{}, errors.New("forge comment index is invalid; refusing to overwrite it")
	}
	if index.SchemaVersion != forgeCommentSchemaVersion {
		return forgeCommentIndex{}, fmt.Errorf("unsupported forge comment index schema %d", index.SchemaVersion)
	}
	if index.Pushes == nil {
		index.Pushes = map[string]forgeCommentPush{}
	}
	if index.Remotes == nil {
		index.Remotes = map[string]string{}
	}
	return index, nil
}

var forgeRepoPart = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// parseForgeContainer decodes the binding's RemoteContainer as
// "owner/repo#issue" -- the one GitHub issue a native thread mirrors to. This
// is the remote-object identity of the binding; it is never inferred from a git
// remote, matching the design's "an external mirror is never inferred".
func parseForgeContainer(container string) (owner, repo string, issue int, err error) {
	container = strings.TrimSpace(container)
	hash := strings.LastIndex(container, "#")
	if hash < 0 {
		return "", "", 0, errors.New("forge container must be owner/repo#issue")
	}
	repoPart, issuePart := container[:hash], container[hash+1:]
	slash := strings.Index(repoPart, "/")
	if slash < 0 {
		return "", "", 0, errors.New("forge container must be owner/repo#issue")
	}
	owner, repo = repoPart[:slash], repoPart[slash+1:]
	if !forgeRepoPart.MatchString(owner) || !forgeRepoPart.MatchString(repo) {
		return "", "", 0, errors.New("forge container owner and repo are invalid")
	}
	issue, convErr := strconv.Atoi(strings.TrimSpace(issuePart))
	if convErr != nil || issue <= 0 {
		return "", "", 0, errors.New("forge container issue number is invalid")
	}
	return owner, repo, issue, nil
}

func (a *ForgeCommentAdapter) validateRequestBinding(binding CapabilityBinding, push bool) error {
	if a == nil {
		return errors.New("forge comment adapter is required")
	}
	if binding.Capability != CollaborationCapability || binding.Provider != ForgeGitHubProvider || binding.Account == "" || binding.Profile == "" || binding.Credential.Profile != binding.Profile {
		return errors.New("forge comment requires a collaboration binding and account/Profile identity")
	}
	if push && !binding.PushEnabled || !push && !binding.PullEnabled {
		return errors.New("forge comment binding direction refuses this operation")
	}
	if _, _, _, err := parseForgeContainer(binding.RemoteContainer); err != nil {
		return err
	}
	return nil
}

func (a *ForgeCommentAdapter) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	if !a.available() {
		// A push staged before the posture changed to none fails cleanly and
		// PERMANENTLY (it will never succeed at this posture); it is never
		// confused with a lost or missing comment.
		return CapabilityPushResult{}, &DeliveryError{Kind: FailurePermanent, Code: "forge_not_configured", Cause: &ForgeUnavailableError{Forge: a.forge}}
	}
	if err := a.validateRequestBinding(request.Binding, true); err != nil {
		return CapabilityPushResult{}, forgeCommentFailure("invalid_binding", err)
	}
	if strings.TrimSpace(request.IdempotencyKey) == "" {
		return CapabilityPushResult{}, forgeCommentFailure("invalid_envelope", errors.New("idempotency key is required"))
	}
	var preview Preview
	if err := json.Unmarshal(request.Payload, &preview); err != nil || ValidatePreviewForPush(preview) != nil {
		return CapabilityPushResult{}, forgeCommentFailure("invalid_payload", errors.New("reviewed collaboration preview is invalid"))
	}
	if request.PreviewDigest != preview.Digest || !validProofDigest(request.ReviewDigest) || preview.BindingID != request.Binding.ID || preview.Connection.Provider != request.Binding.Provider || preview.Connection.Account != request.Binding.Account || preview.Connection.Profile != request.Binding.Profile || preview.RemoteContainer != request.Binding.RemoteContainer {
		return CapabilityPushResult{}, forgeCommentFailure("identity_mismatch", errors.New("reviewed preview does not match the forge comment binding"))
	}
	if preview.SourceKind != ArtifactComment {
		return CapabilityPushResult{}, forgeCommentFailure("unsupported_artifact", errors.New("the forge comment adapter mirrors Comments only"))
	}
	owner, repo, issue, err := parseForgeContainer(request.Binding.RemoteContainer)
	if err != nil {
		return CapabilityPushResult{}, forgeCommentFailure("invalid_binding", err)
	}
	requestDigest := digestBytes(mustJSON(request))
	remoteKey := request.Binding.ID + "\x00" + preview.SourceID

	// Fast path: a durable dedup hit returns the prior provider identity WITHOUT
	// another gh call. This is what makes an accepted-write crash replay
	// exactly-once, and a retry never double-post a GitHub comment.
	var cached *CapabilityPushResult
	if err := a.withIndex(func(index *forgeCommentIndex) error {
		if prior, ok := index.Pushes[request.IdempotencyKey]; ok {
			if prior.RequestDigest != requestDigest {
				return forgeCommentFailure("idempotency_collision", errors.New("idempotency key was reused for different reviewed bytes"))
			}
			result := prior.Result
			cached = &result
		}
		return nil
	}); err != nil {
		return CapabilityPushResult{}, err
	}
	if cached != nil {
		return *cached, nil
	}

	// Not yet delivered: call gh, classify the outcome, then record the result
	// durably so a replay dedups. A gh failure records nothing (no comment was
	// created), so a later retry is a clean first attempt.
	result, err := a.deliver(ctx, owner, repo, issue, preview, remoteKey)
	if err != nil {
		return CapabilityPushResult{}, err
	}
	if strings.TrimSpace(result.RemoteID) == "" {
		return CapabilityPushResult{}, forgeCommentFailure("invalid_push_result", errors.New("gh returned no comment identity"))
	}
	if err := a.withIndex(func(index *forgeCommentIndex) error {
		if prior, ok := index.Pushes[request.IdempotencyKey]; ok {
			if prior.RequestDigest != requestDigest {
				return forgeCommentFailure("idempotency_collision", errors.New("idempotency key was reused for different reviewed bytes"))
			}
			result = prior.Result
			return nil
		}
		index.Pushes[request.IdempotencyKey] = forgeCommentPush{RequestDigest: requestDigest, Result: result}
		if preview.Operation == OperationDelete {
			delete(index.Remotes, remoteKey)
		} else {
			index.Remotes[remoteKey] = result.RemoteID
		}
		return nil
	}); err != nil {
		return CapabilityPushResult{}, err
	}
	return result, nil
}

func (a *ForgeCommentAdapter) deliver(ctx context.Context, owner, repo string, issue int, preview Preview, remoteKey string) (CapabilityPushResult, error) {
	knownRemote := ""
	if err := a.withIndex(func(index *forgeCommentIndex) error {
		knownRemote = index.Remotes[remoteKey]
		return nil
	}); err != nil {
		return CapabilityPushResult{}, err
	}

	if preview.Operation == OperationDelete {
		if knownRemote == "" {
			// Nothing was ever mirrored for this comment, so there is nothing to
			// delete remotely. Acknowledge the tombstone without a gh call rather
			// than 404 against a comment that never existed.
			return CapabilityPushResult{RemoteID: "forge-comment-absent-" + localMarkdownShortDigest(remoteKey), RemoteRevision: "deleted:" + preview.SourceRevision}, nil
		}
		command := GHCommand{Args: []string{"api", "--method", "DELETE", fmt.Sprintf("repos/%s/%s/issues/comments/%s", owner, repo, knownRemote)}}
		if err := a.runGHVoid(ctx, command); err != nil {
			return CapabilityPushResult{}, err
		}
		return CapabilityPushResult{RemoteID: knownRemote, RemoteRevision: "deleted:" + preview.SourceRevision}, nil
	}

	body, ok := forgeCommentBody(preview)
	if !ok {
		return CapabilityPushResult{}, forgeCommentFailure("invalid_payload", errors.New("reviewed preview has no comment body to mirror"))
	}
	payload := mustJSON(struct {
		Body string `json:"body"`
	}{Body: body})

	var command GHCommand
	switch preview.Operation {
	case OperationEdit:
		if knownRemote == "" {
			return CapabilityPushResult{}, forgeCommentFailure("missing_remote", errors.New("cannot edit a comment that was never mirrored to the forge"))
		}
		command = GHCommand{Args: []string{"api", "--method", "PATCH", fmt.Sprintf("repos/%s/%s/issues/comments/%s", owner, repo, knownRemote), "--input", "-"}, Stdin: payload}
	case OperationCreate, OperationReply:
		command = GHCommand{Args: []string{"api", "--method", "POST", fmt.Sprintf("repos/%s/%s/issues/%d/comments", owner, repo, issue), "--input", "-"}, Stdin: payload}
	default:
		return CapabilityPushResult{}, forgeCommentFailure("unsupported_operation", fmt.Errorf("forge comment mirror does not support operation %q", preview.Operation))
	}
	return a.runGHComment(ctx, command)
}

func forgeCommentBody(preview Preview) (string, bool) {
	for _, write := range preview.Writes {
		if write.LocalField == FieldBody {
			return write.Value, true
		}
	}
	return "", false
}

type ghCommentResponse struct {
	ID        json.Number `json:"id"`
	NodeID    string      `json:"node_id"`
	HTMLURL   string      `json:"html_url"`
	UpdatedAt string      `json:"updated_at"`
}

func (a *ForgeCommentAdapter) runGHComment(ctx context.Context, command GHCommand) (CapabilityPushResult, error) {
	result, err := a.runner.Run(ctx, command)
	if err != nil {
		return CapabilityPushResult{}, forgeCliUnavailable(err)
	}
	if result.ExitCode != 0 {
		return CapabilityPushResult{}, classifyGHResult(result)
	}
	var decoded ghCommentResponse
	if json.Unmarshal(result.Stdout, &decoded) != nil {
		return CapabilityPushResult{}, forgeCommentFailure("invalid_push_result", errors.New("gh returned an unparseable comment response"))
	}
	remoteID := strings.TrimSpace(decoded.ID.String())
	if remoteID == "" || remoteID == "0" {
		remoteID = strings.TrimSpace(decoded.NodeID)
	}
	if remoteID == "" {
		return CapabilityPushResult{}, forgeCommentFailure("invalid_push_result", errors.New("gh comment response carried no id"))
	}
	revision := strings.TrimSpace(decoded.UpdatedAt)
	if revision == "" {
		revision = strings.TrimSpace(decoded.NodeID)
	}
	if revision == "" {
		revision = "posted"
	}
	return CapabilityPushResult{RemoteID: remoteID, RemoteRevision: revision}, nil
}

func (a *ForgeCommentAdapter) runGHVoid(ctx context.Context, command GHCommand) error {
	result, err := a.runner.Run(ctx, command)
	if err != nil {
		return forgeCliUnavailable(err)
	}
	if result.ExitCode != 0 {
		return classifyGHResult(result)
	}
	return nil
}

// PullCapability is a deliberate no-op in this slice: the GitHub forge adapter
// mirrors comments OUTBOUND. Inbound reconciliation must resolve each remote
// comment to a local target thread, and the binding does not yet carry that
// local target identity, so fabricating inbound events would be dishonest. It
// returns an empty, complete page and never advances the cursor. Bidirectional
// pull is a later slice (Mission 611).
func (a *ForgeCommentAdapter) PullCapability(_ context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
	if !a.available() {
		return CapabilityPullPage{}, &DeliveryError{Kind: FailurePermanent, Code: "forge_not_configured", Cause: &ForgeUnavailableError{Forge: a.forge}}
	}
	if err := a.validateRequestBinding(request.Binding, false); err != nil {
		return CapabilityPullPage{}, forgeCommentFailure("invalid_binding", err)
	}
	return CapabilityPullPage{Events: []CapabilityRemoteEvent{}, Complete: true, NextCursor: request.Cursor}, nil
}

func forgeCommentFailure(code string, cause error) error {
	return &DeliveryError{Kind: FailurePermanent, Code: code, Cause: cause}
}

func forgeCliUnavailable(cause error) error {
	// gh could not start (absent, not on PATH, blocked). Transient so the outbox
	// mirrors once gh is available; the local comment is already durable. A
	// distinct code, never a "missing comment".
	return &DeliveryError{Kind: FailureTransient, Code: "forge_cli_unavailable", Cause: errors.New("the gh CLI could not be started; the local comment is saved and will mirror once gh is available")}
}

// classifyGHResult maps a non-zero gh exit into a typed DeliveryError by the
// lowercased stderr, matching the planning-sync GitHub classifier. The
// load-bearing correctness rule (design 608 Task 8): a PRIVATE-repository
// authorization failure is returned by GitHub as HTTP 404 (it masks a repo the
// token cannot see rather than confirming its existence with 403). Both 403 and
// 404 therefore map to `forge_authorization_denied` -- a repository ACCESS
// failure whose message explicitly preserves the local comment. It is NEVER
// reported as a missing or lost comment.
func classifyGHResult(result GHResult) error {
	message := strings.ToLower(string(result.Stderr))
	switch {
	case containsAny(message, "rate limit", "http 429", "secondary rate"):
		return &DeliveryError{Kind: FailureRateLimit, Code: "forge_rate_limited", Cause: errors.New("gh reported a GitHub rate limit; the local comment is saved and will mirror after the limit resets")}
	case containsAny(message, "http 401", "authentication", "not logged", "gh auth login"):
		return &DeliveryError{Kind: FailurePermanent, Code: "forge_not_authenticated", Cause: errors.New("gh is not authenticated (run gh auth login); the local comment is saved and was not lost")}
	case containsAny(message, "http 403", "forbidden", "http 404", "not found", "could not resolve to a repository"):
		return &DeliveryError{Kind: FailurePermanent, Code: "forge_authorization_denied", Cause: errors.New("gh cannot access the repository or issue (a private repository requires gh authorization); the local comment is saved and was not lost")}
	case containsAny(message, "http 409", "http 422", "validation failed", "unprocessable"):
		return &DeliveryError{Kind: FailurePermanent, Code: "forge_validation_failed", Cause: errors.New("GitHub rejected the comment as invalid; the local comment is saved and was not lost")}
	case containsAny(message, "http 500", "http 502", "http 503", "http 504", "server error"):
		return &DeliveryError{Kind: FailureTransient, Code: "forge_server_error", Cause: errors.New("GitHub returned a server error; the local comment is saved and will mirror on retry")}
	default:
		return &DeliveryError{Kind: FailureTransient, Code: "forge_cli_failed", Cause: errors.New("the gh comment command failed; the local comment is saved and will mirror on retry")}
	}
}

func containsAny(haystack string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(haystack, needle) {
			return true
		}
	}
	return false
}
