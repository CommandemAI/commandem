package agents

import (
	"github.com/CommandemAI/commandem/internal/chathistorywire"
	"github.com/CommandemAI/commandem/internal/sources/codex"
)

// ChatHistoryPage is a local display page, never model context or a turn.
// The replay metadata event carries an empty Rows array, without repeating
// rows already emitted. Both surfaces share source identities and projection.
type ChatHistoryPage = chathistorywire.HistoryPage

func historyPageNeedsLimitDisclosure(page ChatHistoryPage) bool {
	if page.HasMore || page.BodyPreviewLimited {
		return true
	}
	for _, limit := range page.Limits {
		switch limit.Code {
		case "bounded_legacy_representation", "event_representation_excluded":
			// Representation provenance alone does not mean content was clipped.
		default:
			return true
		}
	}
	return false
}

// CodexHistoryPageForDisplay preserves source-record identities independently
// of text. Activity records remain individually identified and explicitly
// partial; clients must not infer a successful result from an absent half.
func CodexHistoryPageForDisplay(page codex.HistoryPage, account, session string) ChatHistoryPage {
	if account == "" {
		account = "default"
	}
	out := ChatHistoryPage{SchemaVersion: 1, Provider: "codex", Account: account, Session: session,
		Representation: page.Representation, SourceCurrent: page.SourceCurrent,
		NextCursor: page.NextCursor, HasMore: page.HasMore, Rows: []chathistorywire.HistoryRow{}, Accounting: chathistorywire.HistoryAccounting(page.Accounting)}
	for _, limit := range page.Limits {
		out.Limits = append(out.Limits, chathistorywire.HistoryLimit(limit))
	}
	for _, row := range page.Rows {
		out.BodyPreviewLimited = out.BodyPreviewLimited || row.BodyTruncated
		// Ts is the record's own event time; empty stays empty so the client
		// shows no time instead of the load time.
		event := ChatEvent{Event: "message", Ts: row.Timestamp, Role: row.Role, Text: row.Text, Historical: true,
			SourceID: row.SourceID, RecordRevision: row.RecordRevision,
			MessageBodyTruncated: row.BodyTruncated, HistoryPartial: row.Partial}
		switch row.Kind {
		case "message":
			if row.BodyTruncated {
				event.Text += "\n[Message truncated for display]"
			}
		case "thinking":
			event.Event = "history_activity"
			event.HistoryActivityKind = row.Kind
			if row.Detail != nil {
				event.Text = row.Detail.Text
			}
		case "tool_call":
			event.Event = "history_activity"
			event.HistoryActivityKind = row.Kind
			if row.Detail != nil {
				event.Tool = row.Detail.Title
				event.ToolID = row.Detail.CorrelationID
				event.ToolInput = row.Detail.Text
				event.FilePath = row.Detail.FilePath
			}
		case "tool_output":
			event.Event = "history_activity"
			event.HistoryActivityKind = row.Kind
			if row.Detail != nil {
				event.ToolID = row.Detail.CorrelationID
				event.Text = row.Detail.Output
				event.ToolError = row.Detail.Failed
			}
		default:
			continue
		}
		if projected, visible := historicalDisplayEvent(event); visible {
			out.Rows = append(out.Rows, historyDisplayRow(projected))
		}
	}
	return out
}

// The local display-row subset is intentionally acyclic and contains no live
// approval or authority payload. Keep these two boundary maps covered by the
// shared-row parity test rather than flattening pages to untyped JSON.
func historyDisplayRow(e ChatEvent) chathistorywire.HistoryRow {
	return chathistorywire.HistoryRow{Event: e.Event, Ts: e.Ts, Role: e.Role, Text: e.Text,
		Tool: e.Tool, ToolID: e.ToolID, ToolInput: e.ToolInput, FilePath: e.FilePath, ToolError: e.ToolError,
		Historical: e.Historical, SourceID: e.SourceID, RecordRevision: e.RecordRevision,
		MessageBodyTruncated: e.MessageBodyTruncated, HistoryPartial: e.HistoryPartial, HistoryActivityKind: e.HistoryActivityKind,
		StepCount: e.StepCount, EarlierSteps: e.EarlierSteps}
}
func historyReplayEvent(r chathistorywire.HistoryRow) ChatEvent {
	return ChatEvent{Event: r.Event, Ts: r.Ts, Role: r.Role, Text: r.Text,
		Tool: r.Tool, ToolID: r.ToolID, ToolInput: r.ToolInput, FilePath: r.FilePath, ToolError: r.ToolError,
		Historical: r.Historical, SourceID: r.SourceID, RecordRevision: r.RecordRevision,
		MessageBodyTruncated: r.MessageBodyTruncated, HistoryPartial: r.HistoryPartial, HistoryActivityKind: r.HistoryActivityKind,
		StepCount: r.StepCount, EarlierSteps: r.EarlierSteps}
}
