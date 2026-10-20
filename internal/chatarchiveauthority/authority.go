// Package chatarchiveauthority binds archive reads to fresh registered project,
// Profile and same-descriptor provider identity. It exposes no authoritative Scope.
package chatarchiveauthority

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/chatarchive"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

const policyVersion = "registered-claude-same-fd-v1"
const statePurpose = "chat-archive-authority-v1"

var errAuthority = errors.New("chat archive authority unavailable")
var errRegistryIdentity = errors.New("registry_identity_unresolved")

type Config struct {
	// TrustedStateParent is host configuration, never a request/query value.
	TrustedStateParent string
	// TrustedPrivacy is a host-owned operation policy, not a query assertion.
	TrustedPrivacy func(context.Context) (privacy.Mode, error)
}
type Request struct {
	Project          string
	Provider         string
	Profile          string
	SessionID        string
	RequestedPrivacy string
	Cursor           string
	Limit            int
}
type Reader struct {
	reader         *chatarchive.Reader
	trustedPrivacy func(context.Context) (privacy.Mode, error)
	policyVersion  string
}

func New(config Config) (*Reader, error) {
	return newReader(config, statePurpose, policyVersion)
}

// NewScoped binds an explicit host-owned namespace to both cursor state and
// scope identity. Empty/invalid namespaces never fall back to generic New.
// Construction performs no state creation or transcript read.
func NewScoped(config Config, namespace string) (*Reader, error) {
	const prefix = "chat-archive-host-policy-v2-"
	if !strings.HasPrefix(namespace, prefix) || len(namespace) != len(prefix)+64 {
		return nil, errAuthority
	}
	for _, c := range namespace[len(prefix):] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return nil, errAuthority
		}
	}
	return newReader(config, namespace, policyVersion+":"+namespace)
}

func newReader(config Config, namespace, version string) (*Reader, error) {
	if !filepath.IsAbs(config.TrustedStateParent) || config.TrustedPrivacy == nil {
		return nil, errAuthority
	}
	parent, err := filepath.EvalSymlinks(config.TrustedStateParent)
	if err != nil || parent != filepath.Clean(config.TrustedStateParent) {
		return nil, errAuthority
	}
	result := &Reader{trustedPrivacy: config.TrustedPrivacy, policyVersion: version}
	result.reader, err = chatarchive.NewReader(chatarchive.Config{StateDir: filepath.Join(parent, namespace), RequireClaudeIdentity: true, Authorize: result.authorize})
	if err != nil {
		return nil, errAuthority
	}
	return result, nil
}
func blocked(cause error) (chatarchive.Page, error) {
	reason := "authority_unavailable"
	if errors.Is(cause, errRegistryIdentity) {
		reason = "registry_identity_unresolved"
	}
	return chatarchive.Page{Mode: "archive", SchemaVersion: 1, Codec: chatarchive.Codec, Consistency: chatarchive.Consistency, State: "blocked", ReasonCode: reason, Messages: []chatarchive.Message{}}, errAuthority
}
func (r *Reader) ReadPage(ctx context.Context, request Request) (chatarchive.Page, error) {
	scope, err := r.resolve(ctx, request)
	if err != nil {
		return blocked(err)
	}
	return r.reader.ReadPage(ctx, scope, chatarchive.Request{Cursor: request.Cursor, Limit: request.Limit})
}
func (r *Reader) resolve(ctx context.Context, request Request) (chatarchive.Scope, error) {
	if ctx.Err() != nil || request.Provider != "claude" || request.Project == "" || strings.TrimSpace(request.Profile) == "" || request.SessionID == "" || request.RequestedPrivacy != "standard" {
		return chatarchive.Scope{}, errAuthority
	}
	mode, err := r.trustedPrivacy(ctx)
	if err != nil || mode != privacy.ModeStandard {
		return chatarchive.Scope{}, errAuthority
	}
	projects, invalid, err := registry.LoadFromCollect(support.InspectionPath("projects"))
	if err != nil {
		return chatarchive.Scope{}, errAuthority
	}
	// Ordinary registry readers intentionally skip invalid files. Authority
	// cannot know which identity an invalid file intended to claim, so even
	// an unrelated unresolved manifest blocks this bounded adapter.
	if len(invalid) != 0 {
		return chatarchive.Scope{}, errRegistryIdentity
	}
	var working string
	matches := 0
	for _, p := range projects {
		if p.Name == request.Project {
			working = p.WorkingDir
			matches++
		}
	}
	if matches != 1 || !filepath.IsAbs(working) {
		return chatarchive.Scope{}, errAuthority
	}
	working, err = filepath.EvalSymlinks(working)
	if err != nil {
		return chatarchive.Scope{}, errAuthority
	}
	profile, err := agentaccount.ResolveInspection("claude", request.Profile)
	if err != nil {
		return chatarchive.Scope{}, errAuthority
	}
	home, err := filepath.EvalSymlinks(profile.Home)
	if err != nil {
		return chatarchive.Scope{}, errAuthority
	}
	return chatarchive.Scope{Project: request.Project, WorkingDir: working, Provider: "claude", Profile: profile.Name, ProfileHome: home, SessionID: request.SessionID, TrustedPrivacy: "standard", RequestedPrivacy: "standard", PolicyVersion: r.policyVersion}, nil
}
func (r *Reader) authorize(ctx context.Context, scope chatarchive.Scope) error {
	current, err := r.resolve(ctx, Request{Project: scope.Project, Provider: scope.Provider, Profile: scope.Profile, SessionID: scope.SessionID, RequestedPrivacy: scope.RequestedPrivacy})
	if err != nil || current != scope {
		return errAuthority
	}
	return nil
}
