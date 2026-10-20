// Package chatarchivehost composes an explicit host browse grant with a strict
// reader for one immutable session. It is neither transport auth nor an issuer.
package chatarchivehost

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/chatarchive"
	"github.com/CommandemAI/commandem/internal/chatarchiveauthority"
	"github.com/CommandemAI/commandem/internal/chatarchivepolicy"
	"github.com/CommandemAI/commandem/internal/privacy"
)

var errUnavailable = errors.New("chat archive host unavailable")

type Config struct {
	Policy      *chatarchivepolicy.Resolver // real host-created resolver, never a privacy substitute
	StateParent string                      // existing canonical host configuration, never a request
}
type Resolver struct {
	policy      *chatarchivepolicy.Resolver
	stateParent string
}
type Session struct {
	authorization *chatarchivepolicy.Authorization
	principal     chatarchivepolicy.Principal
	selection     chatarchivepolicy.Selection
	reader        *chatarchiveauthority.Reader
}

// New validates host configuration without creating directories or keys.
func New(config Config) (*Resolver, error) {
	if config.Policy == nil || !filepath.IsAbs(config.StateParent) || filepath.Clean(config.StateParent) != config.StateParent {
		return nil, errUnavailable
	}
	canonical, err := filepath.EvalSymlinks(config.StateParent)
	info, statErr := os.Lstat(config.StateParent)
	if err != nil || canonical != config.StateParent || statErr != nil || !info.IsDir() {
		return nil, errUnavailable
	}
	return &Resolver{policy: config.Policy, stateParent: config.StateParent}, nil
}

// Resolve binds the copied selection and principal through the real policy.
// It does not create the namespace; strict same-descriptor proof comes first.
func (r *Resolver) Resolve(ctx context.Context, principal chatarchivepolicy.Principal, selection chatarchivepolicy.Selection) (*Session, error) {
	if r == nil || r.policy == nil || ctx == nil || ctx.Err() != nil {
		return nil, errUnavailable
	}
	authorization, err := r.policy.Resolve(ctx, principal, selection)
	if err != nil || authorization == nil {
		return nil, errUnavailable
	}
	namespace := authorization.KeyNamespace()
	if filepath.Dir(namespace) != r.stateParent {
		return nil, errUnavailable
	}
	session := &Session{authorization: authorization, principal: principal, selection: selection}
	session.reader, err = chatarchiveauthority.NewScoped(chatarchiveauthority.Config{
		TrustedStateParent: r.stateParent,
		TrustedPrivacy: func(ctx context.Context) (privacy.Mode, error) {
			return authorization.Check(ctx, principal)
		},
	}, filepath.Base(namespace))
	if err != nil {
		return nil, errUnavailable
	}
	return session, nil
}

// ReadPage checks current host-authenticated principal and fresh entry policy.
// There is no separate target selector, implicit grant, final-return check or
// instantaneous-revocation promise. The host must authenticate every call.
func (s *Session) ReadPage(ctx context.Context, principal chatarchivepolicy.Principal, cursor string, limit int) (chatarchive.Page, error) {
	if s == nil || s.authorization == nil || s.reader == nil || ctx == nil || ctx.Err() != nil || principal != s.principal {
		return blocked(chatarchive.Work{}), errUnavailable
	}
	if _, err := s.authorization.Check(ctx, principal); err != nil {
		return blocked(chatarchive.Work{}), errUnavailable
	}
	request := chatarchiveauthority.Request{
		Project: s.selection.Project, Provider: s.selection.Provider,
		Profile: s.selection.Profile, SessionID: s.selection.SessionID,
		RequestedPrivacy: s.selection.RequestedPrivacy, Cursor: cursor, Limit: limit,
	}
	page, err := s.reader.ReadPage(ctx, request)
	if err != nil {
		return blocked(page.Work), errUnavailable
	}
	return page, nil
}
func blocked(work chatarchive.Work) chatarchive.Page {
	return chatarchive.Page{Mode: "archive", SchemaVersion: 1,
		Codec: chatarchive.Codec, Consistency: chatarchive.Consistency,
		State: "blocked", ReasonCode: "host_unavailable",
		Messages: []chatarchive.Message{}, Work: work}
}
