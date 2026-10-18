// Package chatarchive is a library-only PROPOSAL, not admitted repository code.
// It browses a bounded, append-only-anchored Claude source without replaying it.
package chatarchive

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"
)

const Codec = "claude-jsonl-record-v1"
const Consistency = "append-only-anchors-v1"
const cursorPurpose = "commandem.chat-archive.cursor.v1"

// Scope is resolved by a trusted adapter, never decoded directly as authority.
// Reader independently calls its mandatory authorizer for EVERY page. The
// adapter must verify exact ownership despite Claude's lossy directory encoding.
type Scope struct {
	Project          string
	WorkingDir       string
	Provider         string
	Profile          string
	ProfileHome      string
	SessionID        string
	TrustedPrivacy   string
	RequestedPrivacy string
	PolicyVersion    string
}

type Request struct {
	Cursor string
	Limit  int
}
type Detail struct {
	Kind          string `json:"kind"`
	CorrelationID string `json:"correlation_id,omitempty"`
	Name          string `json:"name,omitempty"`
	Text          string `json:"text,omitempty"`
}
type Message struct {
	ID               string   `json:"id"`
	Role             string   `json:"role"`
	Kind             string   `json:"kind"`
	Text             string   `json:"text"`
	Details          []Detail `json:"details,omitempty"`
	PreviewTruncated bool     `json:"preview_truncated,omitempty"`
}

// ConsumedRecordBytes counts only raw complete records retired by this page;
// BytesRead counts all actual source I/O, including repeated reverse probes and
// witness passes. A candidate withheld by an output bound is not consumed.
type Work struct {
	BytesRead           int64 `json:"bytes_read"`
	Records             int   `json:"records"`
	ConsumedRecordBytes int64 `json:"consumed_record_bytes"`
	EncodedBytes        int   `json:"encoded_bytes"`
}
type Page struct {
	Mode            string    `json:"mode"`
	SchemaVersion   int       `json:"schema_version"`
	Codec           string    `json:"codec"`
	Consistency     string    `json:"consistency"`
	SourceID        string    `json:"source_id,omitempty"`
	Messages        []Message `json:"messages"`
	State           string    `json:"state"`
	ReasonCode      string    `json:"reason_code,omitempty"`
	OldestReached   bool      `json:"oldest_reached"`
	OlderCursor     string    `json:"older_cursor,omitempty"`
	TailPending     bool      `json:"tail_pending"`
	RestartRequired bool      `json:"restart_required,omitempty"`
	Work            Work      `json:"work"`
}

// Failure contains no path, token, content or wrapped OS error. Partial Page
// rows remain available when an incomplete source is encountered; callers must
// not discard its blocked state or advertise those previews as full bodies.
type Failure struct{ Code string }

func (e *Failure) Error() string { return "chat archive: " + e.Code }
func fail(code string) error     { return &Failure{Code: code} }
func reason(err error) string {
	var f *Failure
	if errors.As(err, &f) {
		return f.Code
	}
	return "source_unavailable"
}

type Config struct {
	// Explicit trusted state directory; no implicit owner-home default.
	StateDir  string
	Authorize func(context.Context, Scope) error
	// RequireClaudeIdentity proves provider-recorded ownership on the SAME source descriptor.
	RequireClaudeIdentity bool
}
type limits struct {
	rows        int
	block       int64
	record      int64
	header      int64
	scan        int64
	records     int
	physical    int64
	preview     int
	text        int
	detailText  int
	rowDetails  int
	pageDetails int
	encoded     int
	cursor      int
}

func defaultLimits() limits {
	return limits{100, 64 << 10, 1 << 20, 64 << 10, 2 << 20, 4096, 8 << 20, 4 << 10, 128 << 10, 64 << 10, 16, 100, 512 << 10, 4 << 10}
}

type Reader struct {
	stateDir  string
	authorize func(context.Context, Scope) error
	limits    limits
	now       func() time.Time
	// Test-only observation of actual source ReadAt results, never message bytes.
	observedRead          func(int)
	requireClaudeIdentity bool
}

var admissions = make(chan struct{}, 2)

func NewReader(config Config) (*Reader, error) {
	if config.Authorize == nil || !filepath.IsAbs(config.StateDir) {
		return nil, fail("invalid_configuration")
	}
	return &Reader{stateDir: filepath.Clean(config.StateDir), authorize: config.Authorize, limits: defaultLimits(), now: time.Now, requireClaudeIdentity: config.RequireClaudeIdentity}, nil
}

func canonicalScope(s Scope) (Scope, error) {
	if s.Project == "" || s.Profile == "" || s.PolicyVersion == "" || !filepath.IsAbs(s.WorkingDir) || !filepath.IsAbs(s.ProfileHome) || !validSession(s.SessionID) {
		return Scope{}, fail("invalid_scope")
	}
	var err error
	s.WorkingDir, err = filepath.EvalSymlinks(s.WorkingDir)
	if err != nil {
		return Scope{}, fail("scope_unavailable")
	}
	s.ProfileHome, err = filepath.EvalSymlinks(s.ProfileHome)
	if err != nil {
		return Scope{}, fail("scope_unavailable")
	}
	return s, nil
}
func validSession(s string) bool {
	if s == "" || strings.Contains(s, "..") || len(s) > 256 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}
func pageBase() Page {
	return Page{Mode: "archive", SchemaVersion: 1, Codec: Codec, Consistency: Consistency, Messages: []Message{}, State: "blocked"}
}

// ReadPage never grants authority from cursor possession. The authorizer must
// re-resolve registry/Profile/session policy; neither privacy field is an
// attestation. Source reads are counted physically, including both witness
// passes, before an oldest-reached or continuation result can be returned.
func (r *Reader) ReadPage(ctx context.Context, scope Scope, request Request) (page Page, err error) {
	page = pageBase()
	var budget *readBudget
	defer func() {
		if err != nil {
			if r.requireClaudeIdentity {
				page.Messages = []Message{}
				page.SourceID = ""
			}
			page.State = "blocked"
			page.ReasonCode = reason(err)
			page.OldestReached = false
			page.OlderCursor = ""
		}
		for i, j := 0, len(page.Messages)-1; i < j; i, j = i+1, j-1 {
			page.Messages[i], page.Messages[j] = page.Messages[j], page.Messages[i]
		}
		if budget != nil {
			page.Work = budget.work
		}
		for attempt := 0; attempt < 4; attempt++ {
			encoded, _ := json.Marshal(page)
			if len(encoded) == page.Work.EncodedBytes {
				break
			}
			page.Work.EncodedBytes = len(encoded)
		}
	}()
	if ctx.Err() != nil {
		return page, fail("cancelled")
	}
	if scope.TrustedPrivacy != "standard" || scope.RequestedPrivacy != "standard" {
		return page, fail("privacy_denied")
	}
	if r.authorize == nil || r.authorize(ctx, scope) != nil {
		return page, fail("access_denied")
	}
	if ctx.Err() != nil {
		return page, fail("cancelled")
	}
	if scope.Provider != "claude" {
		return page, fail("unsupported_codec")
	}
	if !platformSupported {
		return page, fail("unsupported_identity")
	}
	if request.Limit == 0 {
		request.Limit = 50
	}
	if request.Limit < 1 || request.Limit > r.limits.rows || len(request.Cursor) > r.limits.cursor {
		return page, fail("invalid_request")
	}
	scope, err = canonicalScope(scope)
	if err != nil {
		return page, err
	}
	select {
	case admissions <- struct{}{}:
		defer func() { <-admissions }()
	default:
		return page, fail("read_busy")
	}
	var key [32]byte
	var digest string
	// A first strict page proves source identity before creating cursor state.
	// Continuations may authenticate an existing key before source reads.
	if !r.requireClaudeIdentity || request.Cursor != "" {
		key, err = r.installationKey(request.Cursor == "")
		if err != nil {
			return page, err
		}
		digest = scopeDigest(key, scope)
	}
	var state cursorState
	if request.Cursor != "" {
		state, err = r.decodeCursor(key, request.Cursor, digest)
		if err != nil {
			return page, err
		}
	}
	source, err := openSource(scope)
	if err != nil {
		return page, err
	}
	defer source.close()
	budget = newBudget(ctx, source.file, r.limits, r.observedRead)
	var proof *witness
	if r.requireClaudeIdentity {
		proof, err = proveClaudeIdentity(source, budget, scope)
		if err != nil {
			return page, err
		}
		if request.Cursor == "" {
			key, err = r.installationKey(true)
			if err != nil {
				return page, err
			}
			digest = scopeDigest(key, scope)
		}
	}
	if request.Cursor == "" {
		state, err = r.initialState(source, budget, digest)
		if err != nil {
			return page, err
		}
		if proof != nil {
			for i := range state.Witnesses {
				if state.Witnesses[i].Kind == "header" {
					state.Witnesses[i] = *proof
				}
			}
		}
	} else {
		if err = state.validateSource(source); err != nil {
			return page, err
		}
		if err = budget.reserve(witnessCost(state.Witnesses)); err != nil {
			return page, err
		}
		if err = verifyWitnesses(budget, state.Witnesses); err != nil {
			return page, err
		}
	}
	page.SourceID = opaqueID(key, "source", Codec, digest, state.Identity)
	page.TailPending = state.TailPending
	baseWitnesses := withoutAnchor(state.Witnesses)
	// Reserve a maximum-size next boundary plus all fixed source witnesses.
	// Duplicate exact ranges are collapsed before physical validation.
	if err = budget.reserve(witnessCost(baseWitnesses) + r.limits.record); err != nil {
		return page, err
	}
	var anchor *witness
	for _, w := range state.Witnesses {
		if w.Kind == "anchor" {
			copy := w
			anchor = &copy
		}
	}
	next := state.Next
	textBytes, detailBytes, detailCount := 0, 0, 0
	arena := make([]byte, r.limits.record)
	for next > 0 && len(page.Messages) < request.Limit && budget.work.Records < r.limits.records {
		if budget.work.ConsumedRecordBytes >= r.limits.scan {
			break
		}
		var raw []byte
		var start int64
		raw, start, err = previousRecord(budget, next, arena)
		if err != nil {
			if reason(err) == "read_budget" && next < state.Next {
				err = nil
				break
			}
			return page, err
		}
		if budget.work.ConsumedRecordBytes+int64(len(raw)) > r.limits.scan {
			break
		}
		var row *Message
		row, err = decodeClaude(raw, scope, r.limits)
		if err != nil {
			return page, err
		}
		if row != nil {
			row.ID = opaqueID(key, "row", Codec, digest, state.Identity, start, next, hashBytes(raw))
			if textBytes+len(row.Text) > r.limits.text {
				break
			}
			kept := make([]Detail, 0, len(row.Details))
			for _, detail := range row.Details {
				if detailCount >= r.limits.pageDetails || detailBytes+len(detail.Text) > r.limits.detailText {
					row.PreviewTruncated = true
					continue
				}
				kept = append(kept, detail)
				detailBytes += len(detail.Text)
				detailCount++
			}
			row.Details = kept
			candidate := append(page.Messages, *row)
			encoded, _ := json.Marshal(candidate)
			if len(encoded) > r.limits.encoded-r.limits.cursor-2048 {
				break
			}
			page.Messages = candidate
			textBytes += len(row.Text)
		}
		current := witness{Kind: "anchor", Start: start, End: next, Digest: hashBytes(raw)}
		anchor = &current
		next = start
		budget.work.Records++
		budget.work.ConsumedRecordBytes += int64(len(raw))
	}
	witnesses := append([]witness(nil), baseWitnesses...)
	if anchor != nil {
		witnesses = append(witnesses, *anchor)
	}
	witnesses = dedupeWitnesses(witnesses)
	budget.reserved = 0
	if err = verifyWitnesses(budget, witnesses); err != nil {
		return page, err
	}
	if err = source.recheck(); err != nil {
		return page, err
	}
	currentInfo, statErr := source.file.Stat()
	if statErr != nil {
		return page, fail("source_unavailable")
	}
	if currentInfo.Size() == source.initial.Size() && currentInfo.ModTime().UnixNano() != source.initial.ModTime().UnixNano() {
		return page, fail("stale_source")
	}
	if currentInfo.Size() < state.InitialSize || currentInfo.Size() < state.LastSize {
		return page, fail("stale_source")
	}
	if ctx.Err() != nil {
		return page, fail("cancelled")
	}
	if next == 0 {
		if state.TailPending {
			page.RestartRequired = true
			return page, fail("incomplete_tail")
		}
		page.State = "oldest_reached"
		page.OldestReached = true
	} else {
		if next >= state.Next {
			return page, fail("budget_exhausted")
		}
		state.Next = next
		state.Witnesses = witnesses
		state.LastSize = currentInfo.Size()
		state.LastMtime = currentInfo.ModTime().UnixNano()
		page.OlderCursor, err = r.encodeCursor(key, state)
		if err != nil {
			return page, err
		}
		page.State = "page"
		if len(page.Messages) == 0 {
			page.State = "scan_progress"
		}
	}
	encoded, _ := json.Marshal(page)
	budget.work.EncodedBytes = len(encoded)
	if len(encoded) > r.limits.encoded {
		return page, fail("response_budget")
	}
	return page, nil
}
