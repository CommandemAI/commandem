package privacygate

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
	"github.com/CommandemAI/commandem/internal/support"
)

const OverrideClientV1 = "chat-v1"

// OverrideDisclosure is closed, content-free per-use metadata. It describes an
// exception to the original decision, never a replacement ordinary allow.
type OverrideDisclosure struct {
	OccurrenceID   string                 `json:"occurrence_id"`
	Route          privacy.OverrideRoute  `json:"route"`
	Classification privacy.Classification `json:"classification"`
}

// OverrideAuthorization is process-local and cannot be reconstructed on an
// automatic reconnect. The constructor is for explicit cooperating owner entry
// points only; it does not authenticate hostile processes sharing the same UID.
type OverrideAuthorization struct {
	mu       sync.Mutex
	frozen   privacy.FrozenOverrideSelection
	invalid  bool
	settings string
	salt     [32]byte
	append   func(privacyreceipt.OverrideAuthorization) error
}

type OverrideCapture struct {
	ExplicitOwnerStart bool
	Client             string
	Transport          string
}

func (a *OverrideAuthorization) invalidate() {
	a.mu.Lock()
	a.invalid = true
	a.mu.Unlock()
}

func (a *OverrideAuthorization) observe(req Request, result Result) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.selectionLocked(req, result)
}

func (a *OverrideAuthorization) selectionLocked(req Request, result Result) (privacy.OverrideContext, privacy.OverrideSelection) {
	context, err := overrideContext(req, result.policy, result.Project, result.root, result.Posture)
	if err != nil || support.InspectionPath("settings.toml") != a.settings {
		a.invalid = true
	}
	selection, issue := a.frozen.SelectionAt(context)
	if issue != privacy.BindingMatched {
		a.invalid = true
	}
	return context, selection
}

var errOverrideBinding = errors.New("privacy override unavailable: this authorization no longer matches the project, Profile, mode or policy. Review owner settings.toml [privacy] and explicitly start a new session")

// CaptureProjectOverride reads admitted owner settings once. False/missing
// selections return nil. Neither an environment setting nor later file edits
// can enable an existing session. Unix hosts/attached clients have no enabling
// path; remote HTTP callers never construct this object.
func CaptureProjectOverride(req Request, capture OverrideCapture) (*OverrideAuthorization, error) {
	if !capture.ExplicitOwnerStart || capture.Client != OverrideClientV1 || capture.Transport != "" || excludedOverrideInvocation(req) {
		return nil, errOverrideBinding
	}
	policy, name, root, err := projectPolicy(req.WorkingDir, req.Project)
	if err != nil || root == "" {
		return nil, errOverrideBinding
	}
	profile, err := agentaccount.ResolveInspection(canonicalProvider(req.Provider), req.Account)
	if err != nil {
		return nil, errOverrideBinding
	}
	posture := agentaccount.EffectiveDataUse(canonicalProvider(req.Provider), profile, time.Now())
	context, err := overrideContext(req, policy, name, root, posture)
	if err != nil {
		return nil, err
	}
	selection, settings, err := support.InspectProjectPrivacyOverride(context.ProjectName, context.CanonicalRoot)
	if err != nil {
		return nil, err
	}
	if selection.Binding == support.PrivacyOverrideStale {
		return nil, &OverrideCaptureFailure{kind: "stale_identity"}
	}
	if !selection.SensitiveReview && !selection.ClassifiedPosture {
		return nil, nil
	}
	frozen, issue := privacy.FreezeOverrideSelection(context, privacy.OverrideSelection{SensitiveReview: selection.SensitiveReview, ClassifiedPosture: selection.ClassifiedPosture})
	if issue != privacy.BindingMatched {
		return nil, errOverrideBinding
	}
	a := &OverrideAuthorization{frozen: frozen, settings: settings, append: privacyreceipt.AppendOverrideAuthorization}
	if _, err := rand.Read(a.salt[:]); err != nil {
		return nil, errOverrideBinding
	}
	return a, nil
}

func excludedOverrideInvocation(req Request) bool {
	return req.Unattended || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != ""
}

func canonicalOverridePath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errOverrideBinding
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", errOverrideBinding
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", errOverrideBinding
	}
	return filepath.Clean(path), nil
}

func overrideContext(req Request, policy privacy.ProjectPolicy, name, root string, posture privacy.Posture) (privacy.OverrideContext, error) {
	if root == "" || name != req.Project || policy.Validate() != nil || excludedOverrideInvocation(req) {
		return privacy.OverrideContext{}, errOverrideBinding
	}
	canonicalRoot, err := canonicalOverridePath(root)
	if err != nil {
		return privacy.OverrideContext{}, err
	}
	actualRoot, err := canonicalOverridePath(req.WorkingDir)
	if err != nil || canonicalRoot != actualRoot {
		return privacy.OverrideContext{}, errOverrideBinding
	}
	provider := canonicalProvider(req.Provider)
	expires, expiryErr := time.Parse(time.RFC3339, posture.ExpiresAt)
	if posture.RegistryRevision != privacy.RegistryRevision || len(posture.Evidence) == 0 || expiryErr != nil || !time.Now().Before(expires) {
		return privacy.OverrideContext{}, errOverrideBinding
	}
	profile, err := agentaccount.ResolveInspection(provider, req.Account)
	if err != nil {
		return privacy.OverrideContext{}, errOverrideBinding
	}
	home, err := canonicalOverridePath(profile.Home)
	if err != nil {
		return privacy.OverrideContext{}, err
	}
	if req.ProfileHome != "" {
		actualHome, err := canonicalOverridePath(req.ProfileHome)
		if err != nil || actualHome != home {
			return privacy.OverrideContext{}, errOverrideBinding
		}
	}
	mode, err := privacy.ParseMode(req.PrivacyMode)
	if err != nil {
		return privacy.OverrideContext{}, errOverrideBinding
	}
	if mode == privacy.ModeStandard && req.RuntimeHome != "" {
		actualHome, err := canonicalOverridePath(req.RuntimeHome)
		if err != nil || actualHome != home {
			return privacy.OverrideContext{}, errOverrideBinding
		}
	}
	// Full structured policy/Profile data, not Reason text or a UI display
	// label. Time-dependent expiry is reflected in the effective posture.
	revision, err := json.Marshal(struct {
		Policy                           privacy.ProjectPolicy
		DataUse                          agentaccount.DataUseBinding
		Fact                             privacy.PolicyFact
		Registry, AttestedAt, ValidUntil string
		Opaque                           bool
	}{policy, profile.DataUse, posture.PolicyFact, posture.RegistryRevision, posture.AttestedAt, posture.ValidUntil, req.OpaqueWorkspace})
	if err != nil {
		return privacy.OverrideContext{}, errOverrideBinding
	}
	hash := sha256.Sum256(revision)
	return privacy.OverrideContext{ProjectName: name, CanonicalRoot: canonicalRoot, Provider: provider, ProfileHome: home, Mode: mode, PolicyRevision: hex.EncodeToString(hash[:])}, nil
}

type overrideRefusal struct {
	refusal  error
	guidance string
}

func (e *overrideRefusal) Error() string { return e.guidance }
func (e *overrideRefusal) Unwrap() error { return e.refusal }

// Only fixed categorical guidance is returned; never an underlying raw error.
func (e *overrideRefusal) PrivacyOverrideGuidance() string { return e.guidance }

func checkProjectOverride(req Request, result Result, refusal error) (Result, error) {
	a := req.OverrideAuthorization
	if a == nil {
		return result, refusal
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	context, selection := a.selectionLocked(req, result)
	if a.invalid {
		return result, &overrideRefusal{refusal, errOverrideBinding.Error()}
	}
	if refusal == nil {
		return result, nil
	}
	assessment, err := privacy.AssessOverride(result.policy, result.Posture.Status, result.Scan, context.Mode)
	if err != nil {
		return result, refusal
	}
	if !assessment.Selected(selection) {
		guidance := assessment.RefusalGuidance()
		if guidance == "" && assessment.Route == privacy.OverrideClassified {
			guidance = "Classification posture: the ordinary review override cannot lift Confidential or Restricted. Review the separate allow_classified_posture value for this exact project in owner settings.toml [[privacy.project_overrides]]."
		}
		if guidance == "" && assessment.Route == privacy.OverrideSensitive {
			guidance = "Sensitive-content review: review allow_sensitive_review for this exact project in owner settings.toml [[privacy.project_overrides]], then explicitly start a new session."
		}
		if guidance != "" {
			return result, &overrideRefusal{refusal, guidance}
		}
		return result, refusal
	}
	// Per-message origin is independent of the session capability. A remote,
	// automatic, missing or old-client marker cannot borrow owner authority.
	if req.OverrideOrigin != "owner" && req.OverrideOrigin != "owner_start" {
		return result, refusal
	}
	if req.OverrideDisclose == nil {
		return result, refusal
	}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return result, &overrideRefusal{refusal, "Privacy override audit unavailable; this request was not authorized."}
	}
	digest := func(parts ...string) string {
		h := sha256.New()
		h.Write(a.salt[:])
		for _, part := range parts {
			h.Write([]byte{0})
			h.Write([]byte(part))
		}
		return hex.EncodeToString(h.Sum(nil))
	}
	use := OverrideDisclosure{hex.EncodeToString(nonce[:]), assessment.Route, result.Decision.Classification}
	record := privacyreceipt.OverrideAuthorization{
		OccurrenceID: use.OccurrenceID, BindingDigest: digest("project", context.ProjectName, context.CanonicalRoot), ProfileDigest: digest("profile", context.Provider, context.ProfileHome), PolicyDigest: digest("policy", context.PolicyRevision),
		Provider: context.Provider, Mode: context.Mode, OriginalDecision: result.Decision.Decision, OriginalCause: result.Decision.Cause, Route: use.Route, Classification: use.Classification,
	}
	if err := a.append(record); err != nil {
		return result, &auditFailure{refusal: refusal, stage: auditReceipt, cause: err}
	}
	if err := req.OverrideDisclose(use); err != nil {
		return result, &overrideRefusal{refusal, "Privacy override disclosure failed; this request was not authorized. Review the chat client before trying again."}
	}
	result.Override = &use
	return result, nil
}

// OverrideCaptureFailure exposes a closed categorical remedy, never settings
// bytes or filesystem diagnostics. It is not an authorization or a Refusal.
type OverrideCaptureFailure struct{ kind string }

func (e *OverrideCaptureFailure) Error() string {
	return "privacy override is off: saved settings no longer bind this exact project name and canonical root. Review owner settings.toml [privacy].project_overrides"
}
func (e *OverrideCaptureFailure) PrivacyOverrideCaptureKind() string { return e.kind }
