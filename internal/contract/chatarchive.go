package contract

// This file covers the wire shape of GET /api/session/archive
// (cmd/commandem/web_chat_archive.go), the host-owned chat-archive-read
// operation's HTTP adapter (Mission m-73663058, task t-3d318d58). It sits
// beside, not in place of, chat_rest.go's SessionMessagesResponse: that
// type serves /api/session's resident transcript tail, while this one
// serves a BOUNDED, stable-cursor page of the full on-disk archive for
// scrolling past that tail (see internal/chatarchive's doc comment).
//
// ChatArchivePage/ChatArchiveMessage/ChatArchiveDetail/ChatArchiveWork are
// MIRRORS of internal/chatarchive.Page/Message/Detail/Work, not type
// aliases: chatarchive lives behind a package internal/contract
// deliberately does not import (see contract.ChatEvent's doc comment in
// chat.go for the same call made once already -- a heavier,
// actively-evolving package with its own test/qualification discipline,
// where a parallel lane may be mid-change). Correctness here rests on
// TestContractChatArchiveMirrorsChatArchiveTypes
// (cmd/commandem/contract_chatarchive_test.go), which asserts field-for-
// field parity (JSON name, full tag, kind) in both directions via
// reflection -- the same pattern TestChatEventMirrorsAgentsType already
// uses for ChatEvent/agents.ChatEvent.
//
// This is a WIRE-SHAPE mirror only: the business rules (what a
// "blocked"/"host_unavailable" page means, what a stable cursor promises,
// why messages arrive oldest-first) live in internal/chatarchive's own
// doc comments, not duplicated here.

// ChatArchiveWork mirrors internal/chatarchive.Work: the host's own
// bounded-read accounting for one archive page request.
type ChatArchiveWork struct {
	BytesRead           int64 `json:"bytes_read"`
	Records             int   `json:"records"`
	ConsumedRecordBytes int64 `json:"consumed_record_bytes"`
	EncodedBytes        int   `json:"encoded_bytes"`
}

// ChatArchiveDetail mirrors internal/chatarchive.Detail: one collapsible
// thinking/tool detail attached to an archived message.
type ChatArchiveDetail struct {
	Kind          string `json:"kind"`
	CorrelationID string `json:"correlation_id,omitempty"`
	Name          string `json:"name,omitempty"`
	Text          string `json:"text,omitempty"`
}

// ChatArchiveMessage mirrors internal/chatarchive.Message: one archived
// record preview. IDs are opaque per-request tokens, not a stable rewind
// ordinal (see chatarchive.Message's doc comment).
type ChatArchiveMessage struct {
	ID               string              `json:"id"`
	Role             string              `json:"role"`
	Kind             string              `json:"kind"`
	Text             string              `json:"text"`
	Details          []ChatArchiveDetail `json:"details,omitempty"`
	PreviewTruncated bool                `json:"preview_truncated,omitempty"`
}

// ChatArchivePage mirrors internal/chatarchive.Page: the body of GET
// /api/session/archive. State/ReasonCode describe a categorical,
// content-free outcome (e.g. "blocked"/"host_unavailable") rather than a
// distinct HTTP status, by design -- see
// cmd/commandem/web_chat_archive.go's doc comment.
type ChatArchivePage struct {
	Mode            string               `json:"mode"`
	SchemaVersion   int                  `json:"schema_version"`
	Codec           string               `json:"codec"`
	Consistency     string               `json:"consistency"`
	SourceID        string               `json:"source_id,omitempty"`
	Messages        []ChatArchiveMessage `json:"messages"`
	State           string               `json:"state"`
	ReasonCode      string               `json:"reason_code,omitempty"`
	OldestReached   bool                 `json:"oldest_reached"`
	OlderCursor     string               `json:"older_cursor,omitempty"`
	TailPending     bool                 `json:"tail_pending"`
	RestartRequired bool                 `json:"restart_required,omitempty"`
	Work            ChatArchiveWork      `json:"work"`
}
