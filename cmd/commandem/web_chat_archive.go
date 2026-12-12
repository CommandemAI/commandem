package main

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/chatarchive"
	"github.com/CommandemAI/commandem/internal/chatarchiveoperation"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/support"
)

// --- GET /api/session/archive: a bounded page of a session's ARCHIVED
// (older-than-resident) messages by stable, opaque cursor ------------------
//
// This sits BESIDE, not in place of, GET /api/session: that route serves
// the tail transcript Commandem already keeps resident (readTranscriptMessages
// / handleSessionMessages above); this one is the HTTP adapter over the
// host-owned chatarchive* library chain (internal/chatarchive +
// chatarchiveauthority + chatarchivepolicy + chatarchivehost, composed by
// internal/chatarchiveoperation) for scrolling PAST that tail into the full
// on-disk archive, one bounded page at a time, oldest-first. Mission
// m-73663058, task t-3d318d58. The lazy CLIENT paging that consumes this
// (task t-d860e66d) is explicitly NOT built here.
//
// Read-only and additive: it never changes /api/session's own behavior,
// and it writes nothing -- no session files, and no cursor/key state the
// library itself doesn't already own under its host-configured state
// directory (chatarchivehost/chatarchivepolicy create no directories
// either; see their doc comments).
//
// This route is deliberately a NO-OP today: chatArchivePolicyParent/
// chatArchiveStateParent name the two host-owned parent directories
// chatarchivepolicy.Resolver and chatarchivehost.Resolver each require to
// ALREADY exist (0700, owner-owned, no symlink in the path) before they
// resolve anything, and PolicyParent's archive-browse-policy.json grant
// file is written by a separate, not-yet-built provisioning step (an
// "issuer" -- explicitly out of scope for this task; see
// the chat archive policy composition design note (internal): "No route-side MkdirAll,
// generic namespace fallback or grant issuer is added," which applies to
// this adapter exactly as it does to the operation beneath it). Until that
// provisioning exists, every call below resolves to the same categorical
// "host_unavailable" refusal an unconfigured host already returns -- this
// adapter adds no MkdirAll, no default grant, and no issuer of its own.
//
// Every outcome below the HTTP-parameter level (unknown/expired/revoked
// grant, wrong project/profile/session, a stale or tampered cursor, an
// out-of-range limit) comes back as HTTP 200 with the library's own
// structured ChatArchivePage (state/reason_code), never a distinct HTTP
// status -- the library's "categorical zero-result refusal" contract
// (chatarchivehost.blocked, chatarchive.Failure's doc comment) is
// deliberately preserved end to end: the wire must not leak WHICH check
// failed via status code. Only a missing required query parameter or an
// unparseable ?limit= is this adapter's OWN mistake, and that alone is a
// 400.
func (s *webServer) handleSessionArchive(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	project := strings.TrimSpace(q.Get("project"))
	profile := strings.TrimSpace(q.Get("profile"))
	sessionID := strings.TrimSpace(q.Get("session_id"))
	grantID := strings.TrimSpace(q.Get("grant_id"))
	if project == "" || profile == "" || sessionID == "" || grantID == "" {
		http.Error(w, `{"error":"project, profile, session_id and grant_id are all required"}`, http.StatusBadRequest)
		return
	}
	limit := 0
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			http.Error(w, `{"error":"invalid limit"}`, http.StatusBadRequest)
			return
		}
		limit = n
	}
	// The ServeHTTP auth gate above already required either the static
	// --token-file token or a valid device token to reach this handler at
	// all, so bearerToken(r) is never "" here in practice; the explicit
	// check is defensive-only (never hash an empty principal).
	token := bearerToken(r)
	if token == "" {
		http.Error(w, `{"error":"missing bearer token"}`, http.StatusUnauthorized)
		return
	}
	op := chatarchiveoperation.New(chatarchiveoperation.Config{
		PolicyParent: chatArchivePolicyParent(),
		StateParent:  chatArchiveStateParent(),
	})
	page, _ := op.ReadPage(r.Context(), chatarchiveoperation.PageRequest{
		PrincipalToken: token,
		GrantID:        grantID,
		Project:        project,
		Profile:        profile,
		SessionID:      sessionID,
		Cursor:         q.Get("cursor"),
		Limit:          limit,
	})
	writeJSON(w, toContractArchivePage(page))
}

// chatArchivePolicyParent/chatArchiveStateParent are the two host-owned,
// owner-private canonical parents chatarchiveoperation.Config names (see
// its doc comment for why neither is created here or anywhere in this
// adapter). Computed fresh on every call -- never cached at package scope
// -- so a test's isolated COMMANDEM_HOME/HOME is always honored, matching
// the discipline support.Dir() itself documents (its own migration/XDG
// resolution is per-call, not frozen at process start).
func chatArchivePolicyParent() string {
	base := support.Dir()
	if base == "" {
		return ""
	}
	return filepath.Join(base, "chat-archive-policy")
}
func chatArchiveStateParent() string {
	base := support.Dir()
	if base == "" {
		return ""
	}
	return filepath.Join(base, "chat-archive-state")
}

// toContractArchivePage copies chatarchive.Page's fields onto its wire
// mirror contract.ChatArchivePage (see internal/contract/chatarchive.go's
// doc comment for why this is a copy, not a shared type). A nil Messages
// never reaches the wire as `null`: chatarchiveoperation/chatarchivehost
// already guarantee an empty (non-nil) slice on every refusal, and this
// function preserves that rather than reintroducing a nil case.
func toContractArchivePage(p chatarchive.Page) contract.ChatArchivePage {
	messages := make([]contract.ChatArchiveMessage, 0, len(p.Messages))
	for _, m := range p.Messages {
		details := make([]contract.ChatArchiveDetail, 0, len(m.Details))
		for _, d := range m.Details {
			details = append(details, contract.ChatArchiveDetail{
				Kind: d.Kind, CorrelationID: d.CorrelationID, Name: d.Name, Text: d.Text,
			})
		}
		messages = append(messages, contract.ChatArchiveMessage{
			ID: m.ID, Role: m.Role, Kind: m.Kind, Text: m.Text,
			Details: details, PreviewTruncated: m.PreviewTruncated,
		})
	}
	return contract.ChatArchivePage{
		Mode: p.Mode, SchemaVersion: p.SchemaVersion, Codec: p.Codec, Consistency: p.Consistency,
		SourceID: p.SourceID, Messages: messages, State: p.State, ReasonCode: p.ReasonCode,
		OldestReached: p.OldestReached, OlderCursor: p.OlderCursor, TailPending: p.TailPending,
		RestartRequired: p.RestartRequired,
		Work: contract.ChatArchiveWork{
			BytesRead: p.Work.BytesRead, Records: p.Work.Records,
			ConsumedRecordBytes: p.Work.ConsumedRecordBytes, EncodedBytes: p.Work.EncodedBytes,
		},
	}
}
