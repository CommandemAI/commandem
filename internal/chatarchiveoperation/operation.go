// Package chatarchiveoperation is the host-owned ARCHIVE-READ OPERATION:
// the one per-request call an authenticated adapter (HTTP, CLI, ...) makes
// after it has already authenticated the current caller. It composes the
// existing chatarchivepolicy + chatarchivehost + chatarchiveauthority chain
// (Mission m-73663058) into a single function and adds no new authority of
// its own -- it authenticates nothing, creates no directories, keys or
// cursors, and migrates no state. See the chat archive host policy design note (internal)
// and the chat archive policy composition design note (internal) for the library chain
// this type is the last composition step over.
package chatarchiveoperation

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/chatarchive"
	"github.com/CommandemAI/commandem/internal/chatarchivehost"
	"github.com/CommandemAI/commandem/internal/chatarchivepolicy"
)

// errUnavailable is the one categorical error this package ever returns.
// Like chatarchivehost.errUnavailable, a caller must read Page.ReasonCode
// for the (also categorical, path/content-free) specific reason -- the Go
// error itself never distinguishes "not configured" from "not authorized"
// from "stale cursor", by design: an adapter must not expose that via a
// different HTTP status/branch per cause (see cmd/commandem's handler).
var errUnavailable = errors.New("chat archive operation unavailable")

// Config names the two existing, canonical, owner-private host directories
// chatarchivepolicy.Resolver and chatarchivehost.Resolver each already
// require to exist before they resolve anything (0700, owner-owned, no
// symlink anywhere in the path -- see chatarchivepolicy.inspectParent and
// chatarchivehost.New). This package creates neither directory, nor the
// policy grant file under PolicyParent: "No route-side MkdirAll, generic
// namespace fallback or grant issuer is added" (design-chat-archive-policy-
// composition.md) applies to this operation exactly as it does to the HTTP
// adapter above it. Until a separate provisioning step creates them and
// writes an explicit grant, every call below resolves to the same
// categorical "host_unavailable" refusal an unconfigured host already
// returns.
type Config struct {
	PolicyParent string
	StateParent  string
	// Now is the trusted host clock chatarchivepolicy.Config.Now documents
	// (grant not_before/expires comparisons); nil means the real
	// time.Now, exactly like the package it is threaded into. Tests pin it
	// so a fixture's grant window doesn't drift against the real wall
	// clock as time passes.
	Now func() time.Time
}

// Operation is the host-owned archive-read capability for one configured
// host. It holds no mutable session state across calls: every ReadPage
// freshly builds the policy/host resolvers and re-resolves authorization,
// matching the "fresh trusted authorization every page" contract the
// libraries it composes already require of a direct caller.
type Operation struct {
	cfg Config
}

// New never touches the filesystem and never fails: an Operation over an
// unconfigured/absent host is a value, not an error: see Config's doc
// comment for why that's expected ahead of a separate provisioning step.
func New(cfg Config) *Operation { return &Operation{cfg: cfg} }

// PageRequest is restrictive input, never authority -- exactly like the
// chatarchivepolicy.Selection it is translated into, and for the same
// reason: a scope string and cursor possession are not authorization
// (chatarchive.Scope's own doc comment). PrincipalToken is the caller's
// ALREADY-authenticated credential (e.g. the HTTP bearer token that passed
// the host adapter's own auth gate before this call); this package only
// hashes it to SELECT a configured grant by its recorded principal digest,
// exactly as chatarchivepolicy.Principal's doc comment requires -- hashing
// it here never authenticates a transport, and an adapter must not call
// ReadPage before its own authentication has already succeeded.
type PageRequest struct {
	PrincipalToken string
	GrantID        string
	Project        string
	Profile        string
	SessionID      string
	Cursor         string
	Limit          int
}

const reasonInvalidRequest = "invalid_request"
const reasonHostUnavailable = "host_unavailable"

// blockedPage mirrors chatarchivehost's own categorical zero-result shape:
// no path, token, content, or distinguishing detail beyond one named reason
// code, and never a nil Messages slice.
func blockedPage(reason string) chatarchive.Page {
	return chatarchive.Page{
		Mode: "archive", SchemaVersion: 1,
		Codec: chatarchive.Codec, Consistency: chatarchive.Consistency,
		State: "blocked", ReasonCode: reason,
		Messages: []chatarchive.Message{},
	}
}

// ReadPage resolves one host-configured grant for the caller's hashed
// principal and, only if every freshness/identity check in the chain below
// still holds, returns one bounded page of the exact session the grant
// names. Every call is independent -- no Operation field, and no value this
// method returns, is reused across calls -- so a revoked/expired/changed
// grant, a repointed project/Profile, or a stale cursor is denied on the
// very next call, never only the one that happened to observe the change.
//
// request.Limit == 0 defers to chatarchive's own default (currently 50);
// an out-of-range limit, an oversized cursor, or any other malformed
// request.Cursor is refused by the lower chain with reason_code
// "invalid_cursor" or "invalid_request" -- this method does not duplicate
// those bounds, only the presence checks a malformed PageRequest itself
// would otherwise turn into a confusing deeper failure.
func (o *Operation) ReadPage(ctx context.Context, req PageRequest) (chatarchive.Page, error) {
	if o == nil || ctx == nil || ctx.Err() != nil {
		return blockedPage(reasonHostUnavailable), errUnavailable
	}
	if strings.TrimSpace(req.PrincipalToken) == "" || strings.TrimSpace(req.GrantID) == "" ||
		strings.TrimSpace(req.Project) == "" || strings.TrimSpace(req.Profile) == "" ||
		strings.TrimSpace(req.SessionID) == "" {
		return blockedPage(reasonInvalidRequest), errUnavailable
	}
	policy, err := chatarchivepolicy.New(chatarchivepolicy.Config{
		PolicyParent: o.cfg.PolicyParent,
		StateParent:  o.cfg.StateParent,
		Now:          o.cfg.Now,
	})
	if err != nil {
		return blockedPage(reasonHostUnavailable), errUnavailable
	}
	host, err := chatarchivehost.New(chatarchivehost.Config{
		Policy:      policy,
		StateParent: o.cfg.StateParent,
	})
	if err != nil {
		return blockedPage(reasonHostUnavailable), errUnavailable
	}
	// Hashing selects a configured grant's recorded principal digest; it is
	// not a transport authenticator (chatarchivepolicy.Principal's doc
	// comment, and PageRequest's above).
	principal := chatarchivepolicy.Principal(sha256.Sum256([]byte(req.PrincipalToken)))
	selection := chatarchivepolicy.Selection{
		GrantID:          req.GrantID,
		Project:          req.Project,
		Provider:         "claude", // the only codec chatarchive currently supports
		Profile:          req.Profile,
		SessionID:        req.SessionID,
		RequestedPrivacy: "standard",
	}
	session, err := host.Resolve(ctx, principal, selection)
	if err != nil {
		return blockedPage(reasonHostUnavailable), errUnavailable
	}
	page, err := session.ReadPage(ctx, principal, req.Cursor, req.Limit)
	if err != nil {
		return page, errUnavailable
	}
	return page, nil
}
