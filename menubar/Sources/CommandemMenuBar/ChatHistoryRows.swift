import Foundation

/// Display-only adapter. Source identities never become approval/turn identities.
/// Partial history activity is independent of live tool state: it cannot imply
/// that a call was observed, approved, completed, or successful.
@MainActor
enum ChatHistoryRows {
    enum Invalid: Error { case identity, event, role, activity }

    static func message(_ row: HistoryPageWire.Row, preserving id: UUID? = nil) throws
        -> CommandemChat.ChatMessage {
        guard row.historical, !row.sourceID.isEmpty, !row.recordRevision.isEmpty,
              row.sourceID.utf8.count <= 256, row.recordRevision.utf8.count <= 256 else {
            throw Invalid.identity
        }
        let role: String
        switch row.event {
        case "message":
            guard ["user", "assistant"].contains(row.role ?? ""), row.historyActivityKind == nil else {
                throw Invalid.role
            }
            role = row.role!
        case "history_activity":
            guard row.role == "assistant", row.historyPartial == true,
                  ["thinking", "tool_call", "tool_output"].contains(row.historyActivityKind ?? "") else {
                throw Invalid.activity
            }
            role = "history_activity"
        default: throw Invalid.event
        }
        var message = CommandemChat.ChatMessage(role: role, text: row.text ?? "",
            timestamp: parseHistoricalTS(row.ts), historical: true)
        if let id { message.id = id }
        message.sourceID = row.sourceID
        message.recordRevision = row.recordRevision
        message.messageBodyTruncated = row.messageBodyTruncated ?? false
        message.historyPartial = row.historyPartial ?? false
        message.historyActivityKind = row.historyActivityKind ?? ""
        message.stepCount = message.historyActivityKind == "thinking" ? max(1, row.stepCount ?? 1) : 1
        message.earlierSteps = row.event == "message" ? max(0, row.earlierSteps ?? 0) : 0
        message.toolID = row.toolID ?? ""
        message.toolName = row.tool ?? ""
        message.toolInput = row.toolInput ?? ""
        message.filePath = row.filePath ?? ""
        message.historyReportedError = row.toolError ?? false
        // Never populate live toolResult/toolError from a partial historic activity.
        // Its typed kind and independent correlation are preserved for display.
        return row.event == "message" ? HistorySourceDisplayClipping.applying(to: message) : message
    }

    /// Initial replay and fetched pages use the same source identity. Revisions
    /// update the existing UUID; equal text from another source remains distinct.
    static func messages(_ rows: [HistoryPageWire.Row], preserving existing: [CommandemChat.ChatMessage]) throws
        -> [CommandemChat.ChatMessage] {
        var identities: [String: UUID] = [:]
        for message in existing where !message.sourceID.isEmpty {
            guard identities[message.sourceID] == nil else { throw Invalid.identity }
            identities[message.sourceID] = message.id
        }
        var seen = Set<String>()
        return try rows.map { row in
            guard seen.insert(row.sourceID).inserted else { throw Invalid.identity }
            return try message(row, preserving: identities[row.sourceID])
        }
    }

    // MARK: - Activity classification (display-only summarization)
    //
    // Owner report 2026-10-29: a resumed Codex chat rebuilt from the saved
    // rollout file rendered as a wall of noise -- an empty "Thinking (partial
    // history) / This source record contains no display text." once per
    // reasoning step (Codex stores reasoning as `encrypted_content` only, so
    // there is no summary text to show), a full raw tool-call argument dump
    // (a multi-KB exec heredoc, or a sub-agent `send_message`/`followup_task`
    // call whose "message" field is itself a Fernet-encrypted token), and the
    // raw JSON of every tool output. The two real assistant messages were
    // buried among dozens of these. Nothing here deletes a source record or
    // its byte-identical sourceID/recordRevision identity -- it only changes
    // what is SHOWN by default; the full record stays one expand away except
    // where "never print the token" forbids it outright.

    /// Codex's reasoning items carry a visible summary for only a small
    /// fraction of turns; the rest store `encrypted_content` only, which
    /// arrives here as an empty text body. See `ChatTranscriptDoc.
    /// thinkingPreviewCap`'s doc comment for the measured ~5% figure.
    nonisolated static func isEmptyThinking(_ message: CommandemChat.ChatMessage) -> Bool {
        message.historyActivityKind == "thinking"
            && message.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    /// A paged-history reasoning record, empty or readable -- the full set
    /// `ChatTranscriptDoc.thinkingRunHeads` folds. Double-checks `role` (not
    /// just `historyActivityKind`, which `isEmptyThinking` alone reads) the
    /// same way `isToolRunMember` does for tool_call/tool_output, since the
    /// two fields are coupled 1:1 only by `ChatHistoryRows.message()`'s own
    /// construction, not by the type system.
    nonisolated static func isHistoricalThinking(_ message: CommandemChat.ChatMessage) -> Bool {
        message.role == "history_activity" && message.historyActivityKind == "thinking"
    }

    /// A Fernet token (the symmetric-encryption format Codex's sub-agent
    /// `send_message`/`followup_task` tools use for inter-agent payloads)
    /// always starts with "gAAAAA" -- the base64url encoding of its fixed
    /// 0x80 version byte followed by a timestamp whose high bytes are
    /// typically zero for any real-world time. Recognizing the prefix plus a
    /// run of base64url characters is enough to flag a token without
    /// decoding it; Commandem never has, and never wants, the key.
    static let fernetPrefix = "gAAAAA"
    /// Below this length a "gAAAAA"-prefixed run is more likely a coincidental
    /// match than a real token (a real Fernet token is well over 100 chars).
    static let fernetMinLength = 40

    nonisolated private static func isBase64URLChar(_ c: Character) -> Bool {
        c.isASCII && (c.isLetter || c.isNumber || c == "-" || c == "_" || c == "=")
    }

    /// The range of the first Fernet-shaped token in `text`, if any. Never
    /// returns the token's own characters to a caller that would display
    /// them -- callers use this only to decide WHETHER to redact, not what
    /// to print.
    nonisolated static func fernetTokenRange(in text: String) -> Range<String.Index>? {
        var searchStart = text.startIndex
        while let prefixRange = text.range(of: fernetPrefix, range: searchStart..<text.endIndex) {
            var end = prefixRange.upperBound
            while end < text.endIndex, isBase64URLChar(text[end]) {
                end = text.index(after: end)
            }
            let full = prefixRange.lowerBound..<end
            if text.distance(from: full.lowerBound, to: full.upperBound) >= fernetMinLength {
                return full
            }
            searchStart = prefixRange.upperBound
        }
        return nil
    }

    nonisolated static func containsEncryptedPayload(_ text: String) -> Bool {
        fernetTokenRange(in: text) != nil
    }

    /// `{"target":"...","message":"gAAAAA..."}`-shaped payloads (Codex's
    /// send_message / followup_task sub-agent tool calls). `target` is nil
    /// when the text isn't that exact JSON shape, or carries no recognizable
    /// addressee field -- the caller still knows content is encrypted either
    /// way. The token itself never appears in the returned value.
    struct EncryptedPayload: Equatable { let target: String? }

    nonisolated static func encryptedPayload(in text: String) -> EncryptedPayload? {
        guard fernetTokenRange(in: text) != nil else { return nil }
        guard let data = text.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            return EncryptedPayload(target: nil)
        }
        for key in ["target", "to", "recipient", "agent"] {
            if let s = obj[key] as? String, !s.isEmpty, !containsEncryptedPayload(s) {
                return EncryptedPayload(target: s)
            }
        }
        return EncryptedPayload(target: nil)
    }

    /// The character budget for a one-line activity summary -- long enough to
    /// name a command and its first meaningful argument, short enough that a
    /// huge heredoc or JSON blob can never dominate the transcript the way the
    /// raw dump did.
    static let activitySummaryCap = 120

    /// Trims to the first non-empty line, then to `cap` characters. A
    /// multi-line heredoc or JSON-escaped body collapses to just its opening
    /// line -- the part a reader actually needs to recognize what ran.
    nonisolated static func firstLineSummary(_ s: String, cap: Int = activitySummaryCap) -> String {
        let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        let line: Substring
        if let nl = trimmed.firstIndex(of: "\n") {
            line = trimmed[trimmed.startIndex..<nl]
        } else {
            line = trimmed[...]
        }
        if line.count > cap {
            let idx = line.index(line.startIndex, offsetBy: cap)
            return String(line[..<idx]) + "\u{2026}"
        }
        return String(line)
    }

    /// Reads the first unescaped quoted string value starting after `start`.
    /// A deliberately loose scanner -- Codex's custom tool-call arguments are
    /// sometimes JS-object-literal-shaped rather than strict JSON (an unquoted
    /// key like `{cmd:"..."}`), so this looks for a quote character rather
    /// than requiring valid JSON around it. Bounded by `text`'s own length
    /// (Go already caps a history record's text at a few thousand runes).
    nonisolated private static func quotedValueAfter(_ text: String, _ start: String.Index) -> String? {
        guard let openQuote = text[start...].firstIndex(where: { $0 == "\"" || $0 == "'" }) else { return nil }
        let quoteChar = text[openQuote]
        var j = text.index(after: openQuote)
        var result = ""
        while j < text.endIndex {
            let c = text[j]
            if c == "\\" {
                let next = text.index(after: j)
                if next < text.endIndex { result.append(text[next]); j = text.index(after: next); continue }
                return result
            }
            if c == quoteChar { return result }
            result.append(c)
            j = text.index(after: j)
        }
        return nil
    }

    /// Extracts a shell-command-shaped argument from a tool call's raw input,
    /// whether it is strict JSON (`{"cmd": "..."}`, `{"command": "..."}`) or
    /// the looser call-shaped text Codex's custom tool calls sometimes carry
    /// (`exec_command({cmd:"..."})`). Nil when nothing cmd-like is found.
    nonisolated static func extractedCommand(from text: String) -> String? {
        if let data = text.data(using: .utf8),
           let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
            for key in ["cmd", "command"] {
                if let s = obj[key] as? String, !s.isEmpty { return s }
                if let arr = obj[key] as? [String], !arr.isEmpty { return arr.joined(separator: " ") }
            }
        }
        for pattern in ["\"cmd\"", "\"command\"", "cmd:", "command:"] {
            if let range = text.range(of: pattern), let value = quotedValueAfter(text, range.upperBound),
               !value.isEmpty {
                return value
            }
        }
        return nil
    }

    /// The one-line summary for a `tool_call` activity: an encrypted sub-agent
    /// message, a recognized shell command ("Ran: ..."), or the first line of
    /// whatever argument text the call carries.
    nonisolated static func toolCallSummary(_ message: CommandemChat.ChatMessage) -> String {
        let raw = message.toolInput
        if let payload = encryptedPayload(in: raw) {
            return "Encrypted agent message" + (payload.target.map { " to \($0)" } ?? "")
        }
        if let cmd = extractedCommand(from: raw) {
            return "Ran: " + firstLineSummary(cmd)
        }
        let arg = firstLineSummary(raw)
        return arg.isEmpty ? "(no arguments)" : arg
    }

    /// The one-line summary for a `tool_output` activity: an encrypted
    /// sub-agent message, an exit code plus the first output line when the
    /// output is the `{"exit_code":...,"output":"..."}` shape some tools use,
    /// or the first line of the raw text.
    nonisolated static func toolOutputSummary(_ message: CommandemChat.ChatMessage) -> String {
        let raw = message.text
        if let payload = encryptedPayload(in: raw) {
            return "Encrypted agent message" + (payload.target.map { " to \($0)" } ?? "")
        }
        if let data = raw.data(using: .utf8),
           let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
            var parts: [String] = []
            if let code = (obj["exit_code"] ?? obj["exitCode"]) {
                parts.append("exit \(code)")
            }
            if let output = obj["output"] as? String {
                let line = firstLineSummary(output)
                if !line.isEmpty { parts.append(line) }
            }
            if !parts.isEmpty { return parts.joined(separator: " \u{00B7} ") }
        }
        let line = firstLineSummary(raw)
        return line.isEmpty ? "Tool output" : line
    }

    nonisolated static func activityTitle(_ message: CommandemChat.ChatMessage) -> String {
        switch message.historyActivityKind {
        case "thinking":
            let count = max(1, message.stepCount)
            let title = count == 1 ? "Reasoning step" : "\(count) reasoning steps"
            return isEmptyThinking(message) ? title : "Saved reasoning"
        case "tool_call":
            return message.toolName.isEmpty ? "Saved tool call"
                : "Saved tool call: \(message.toolName)"
        case "tool_output": return "Saved tool output"
        default: return "Saved activity"
        }
    }

    /// The one-line, quiet form of an EMPTY reasoning record ("1 reasoning
    /// step"). It is NOT a heading: as a standalone "Reasoning step" title it
    /// sat directly above the next message's sender header and read as that
    /// answer's caption (review 11 section 4.1). The settled document already
    /// folds these to this same dim line; the live row now matches it.
    nonisolated static func quietReasoningLine(_ message: CommandemChat.ChatMessage) -> String {
        let n = max(1, message.stepCount)
        return "\u{1F4AD} \(n) reasoning step\(n == 1 ? "" : "s")"
    }

    nonisolated static let reasoningUnavailableNote = "Reasoning text unavailable in this saved source."
    nonisolated static let savedToolRecordNote = "This is a saved call or output record, not a complete tool run. A group can be a bounded part of a longer saved sequence."
    nonisolated static func activityHelp(_ message: CommandemChat.ChatMessage) -> String? {
        if isEmptyThinking(message) { return reasoningUnavailableNote }
        return activitySourceNote(message)
    }

    nonisolated static let previewLimitNote = "The saved source preview is truncated. Display limits keep restored history responsive."
    nonisolated static func activitySourceNote(_ message: CommandemChat.ChatMessage) -> String? {
        guard message.historyPartial, ["tool_call", "tool_output"].contains(message.historyActivityKind) else { return nil }
        return savedToolRecordNote
    }

    /// The body shown WITHOUT expanding. For `thinking` with real text, the
    /// existing length-based fold still applies, and -- owner report
    /// 2026-10-30/31, "expanded, each title renders as plain text or real
    /// bold, never literal asterisks" -- the text now runs through the SAME
    /// `ThinkingPresentation.text` markdown-strip/bulleting live thinking
    /// already uses, instead of the raw stored string: Codex's reasoning
    /// summaries arrive as `**bold**`-wrapped paragraphs, and showing those
    /// markers literally (unlike every other reading surface in the app) was
    /// the second half of the reported bug. For an empty `thinking` it is
    /// empty (the title already says everything there is to say -- no "no
    /// display text" filler). For `tool_call`/`tool_output` this is the
    /// one-line summary, never the raw dump.
    nonisolated static func activityText(_ message: CommandemChat.ChatMessage) -> String {
        switch message.historyActivityKind {
        case "thinking":
            return isEmptyThinking(message) ? "" : ThinkingPresentation.text(message.text)
        case "tool_call":
            return toolCallSummary(message)
        case "tool_output":
            return toolOutputSummary(message)
        default:
            return message.text.isEmpty ? "This source record contains no display text." : message.text
        }
    }

    /// Whether this activity is encrypted (never safe to reveal via expand).
    nonisolated static func isEncryptedActivity(_ message: CommandemChat.ChatMessage) -> Bool {
        switch message.historyActivityKind {
        case "tool_call": return containsEncryptedPayload(message.toolInput)
        case "tool_output": return containsEncryptedPayload(message.text)
        default: return false
        }
    }

    /// The raw record behind the one-line `tool_call`/`tool_output` summary,
    /// shown only when the row is expanded. Nil means there is nothing more
    /// to reveal: either the record is encrypted (the token must never be
    /// printed, expanded or not), or the raw text already equals the summary.
    /// `thinking` and the default case have no separate detail -- their
    /// `activityText` already IS the full record, folded by length like any
    /// other long chat body.
    nonisolated static func activityDetail(_ message: CommandemChat.ChatMessage) -> String? {
        switch message.historyActivityKind {
        case "tool_call":
            guard !isEncryptedActivity(message) else { return nil }
            let raw = message.toolInput
            return (raw.isEmpty || raw == toolCallSummary(message)) ? nil : raw
        case "tool_output":
            guard !isEncryptedActivity(message) else { return nil }
            let raw = message.text
            return (raw.isEmpty || raw == toolOutputSummary(message)) ? nil : raw
        default:
            return nil
        }
    }

    /// Whether this record offers an expand affordance at all, folding both
    /// the existing length-based fold (thinking-with-text, the default case)
    /// and the new detail-reveal (tool_call/tool_output) into one check so
    /// both leaf renderers (the SwiftUI row and the NSAttributedString
    /// document fragment) make the identical decision.
    nonisolated static func activityExpandable(_ message: CommandemChat.ChatMessage) -> Bool {
        if activityDetail(message) != nil { return true }
        switch message.historyActivityKind {
        case "tool_call", "tool_output": return false
        default: return ChatMessageRow.shouldFold(activityText(message))
        }
    }

    /// The body text to actually paint, given the row's expand state. Centralizes
    /// the two independent expand mechanisms (length-fold vs. detail-reveal) so
    /// a leaf renderer never has to choose between them itself.
    nonisolated static func activityBody(_ message: CommandemChat.ChatMessage, expanded: Bool) -> String {
        if let detail = activityDetail(message) {
            guard expanded else { return activityText(message) }
            let slice = DisplaySlice.head(detail, cap: DisplaySlice.rowCap)
            return slice.hidden > 0 ? String(slice.shown) + "\n\u{2026} (\(slice.hidden) more characters not shown)"
                : String(slice.shown)
        }
        let text = activityText(message)
        let folded = ChatMessageRow.shouldFold(text)
        return folded && !expanded ? ChatMessageRow.foldedPreview(text) : text
    }
}
