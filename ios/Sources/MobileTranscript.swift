import Foundation

enum MobileChatDisplay {
    static let showActivityKey = "commandem.mobile.showThinkingAndTools"
}

// Pure transcript models shared by the iOS renderer and its fast SwiftPM
// tests. The Mac proxy has already redacted provider-native events into the
// stable ChatEvent vocabulary; this layer only groups those events into one
// decision-useful turn for the phone.

// MobileTranscriptBlock is a BLOCK-level markdown unit: a paragraph,
// heading, bullet/numbered list, fenced code block, or degraded table.
//
// TestFlight report: a chat message rendered as one run-on block -- the
// prior renderer split only fenced CODE out of the message and ran the
// remaining prose through AttributedString(markdown:) with
// `interpretedSyntax: .full`, then handed the WHOLE result to one SwiftUI
// `Text`. `.full` parses block structure into presentationIntent
// attributes, but `Text` only honors character-level attributes (bold,
// links, color) -- it has no notion of a paragraph break, a list item, or
// a heading, so block boundaries (including the blank line BETWEEN
// paragraphs) silently collapsed with no separator at all. This parser
// does the block splitting ourselves, so each block becomes its own
// SwiftUI view with real spacing/indentation (MobileRichText below);
// per-block TEXT still goes through AttributedString for inline emphasis/
// links.
struct MobileTranscriptBlock: Equatable {
    enum Kind: Equatable {
        case paragraph
        case heading(level: Int)
        case bulletList([String])
        case numberedList(start: Int, items: [String])
        case code(language: String?)
        case table(header: [String], rows: [[String]])
    }
    let kind: Kind
    let text: String   // paragraph/heading source text; empty for list/table/code (see associated values)

    // Approximate rendered character weight, used by MobileRichText's fold
    // threshold (a read cap is not a render cap -- see contentFoldThreshold).
    var approximateLength: Int {
        switch kind {
        case .paragraph, .heading, .code:
            return text.count
        case .bulletList(let items):
            return items.reduce(0) { $0 + $1.count }
        case .numberedList(_, let items):
            return items.reduce(0) { $0 + $1.count }
        case .table(let header, let rows):
            return header.reduce(0) { $0 + $1.count }
                + rows.reduce(0) { $0 + $1.reduce(0) { $0 + $1.count } }
        }
    }

    // Cuts THIS block's own text to `budget` characters, for the case
    // fold(_:budget:) cannot shrink by dropping whole blocks alone: a
    // single long, blank-line-free paragraph -- the literal "giant block
    // of text" TestFlight report -- parses to exactly ONE block, so
    // cutting only at block BOUNDARIES is a no-op for it. Lands on a whole
    // word when there is room to, and marks the cut with an ellipsis so a
    // mid-sentence fold never looks like a parsing glitch.
    //
    // Exempt by design: `.code` (scope: "code blocks keep their existing
    // horizontal-scroll treatment unchanged" -- a snippet's value is
    // seeing it whole, scrolled, not cut off vertically) and
    // `.bulletList`/`.numberedList`/`.table` (fold(_:budget:) already
    // keeps these whole-or-absent, never mid-item/mid-row, per its own
    // doc comment -- cutting inside one would look broken in a way a
    // folded paragraph does not).
    func truncated(to budget: Int) -> MobileTranscriptBlock {
        switch kind {
        case .paragraph, .heading:
            guard text.count > budget else { return self }
            let cut = String(text.prefix(budget))
            let trimmed = cut.range(of: " ", options: .backwards)
                .map { String(cut[..<$0.lowerBound]) } ?? cut
            return MobileTranscriptBlock(kind: kind, text: trimmed + "\u{2026}")
        case .bulletList, .numberedList, .code, .table:
            return self
        }
    }
}

enum MobileTranscriptParser {
    static func isOptionsFence(_ language: String?) -> Bool {
        language == "options" || language == "options-multi"
    }

    /// One option per non-empty line of an options fence.
    static func optionLines(_ text: String) -> [String] {
        text.split(separator: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
    }

    // Splits a message into block-level units: fenced code (unchanged
    // whitespace, for horizontal-scroll rendering), ATX headings (`#`..`######`),
    // bullet lists (`-`/`*`/`+`), numbered lists (`1.`, `2.`, ...), simple
    // pipe tables (header + a `---`/`:--:` separator row), and paragraphs
    // (consecutive plain lines joined by a blank line or a change of block
    // kind -- CommonMark's soft line break collapses to a single space, so a
    // hard-wrapped source paragraph still reads as one flowing paragraph
    // instead of fragmenting mid-sentence).
    static func blocks(_ text: String) -> [MobileTranscriptBlock] {
        let lines = text.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
        var blocks: [MobileTranscriptBlock] = []
        var paragraphLines: [String] = []
        var bulletItems: [String] = []
        var numberedItems: [String] = []
        var numberedStart = 1
        var code: [String] = []
        var language: String?
        var inFence = false

        func flushParagraph() {
            guard !paragraphLines.isEmpty else { return }
            let value = paragraphLines.joined(separator: " ")
            if !value.trimmingCharacters(in: .whitespaces).isEmpty {
                blocks.append(.init(kind: .paragraph, text: value))
            }
            paragraphLines.removeAll(keepingCapacity: true)
        }
        func flushBullets() {
            guard !bulletItems.isEmpty else { return }
            blocks.append(.init(kind: .bulletList(bulletItems), text: ""))
            bulletItems.removeAll(keepingCapacity: true)
        }
        func flushNumbered() {
            guard !numberedItems.isEmpty else { return }
            blocks.append(.init(kind: .numberedList(start: numberedStart, items: numberedItems), text: ""))
            numberedItems.removeAll(keepingCapacity: true)
            numberedStart = 1
        }
        func flushCode() {
            blocks.append(.init(kind: .code(language: language), text: code.joined(separator: "\n")))
            code.removeAll(keepingCapacity: true)
            language = nil
        }
        func flushProse() { flushParagraph(); flushBullets(); flushNumbered() }

        var i = 0
        while i < lines.count {
            let line = lines[i]
            if line.hasPrefix("```") {
                if inFence {
                    flushCode()
                } else {
                    flushProse()
                    let tag = String(line.dropFirst(3)).trimmingCharacters(in: .whitespaces)
                    language = tag.isEmpty ? nil : tag
                }
                inFence.toggle()
                i += 1
                continue
            }
            if inFence {
                code.append(line)
                i += 1
                continue
            }

            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.isEmpty {
                flushProse()
                i += 1
                continue
            }
            if let level = headingLevel(trimmed) {
                flushProse()
                let content = String(trimmed.dropFirst(level)).trimmingCharacters(in: .whitespaces)
                blocks.append(.init(kind: .heading(level: level), text: content))
                i += 1
                continue
            }
            if i + 1 < lines.count, isTableRow(trimmed),
               isTableSeparatorRow(lines[i + 1].trimmingCharacters(in: .whitespaces)) {
                flushProse()
                var rows: [[String]] = [tableCells(trimmed)]
                var j = i + 2
                while j < lines.count {
                    let next = lines[j].trimmingCharacters(in: .whitespaces)
                    guard isTableRow(next) else { break }
                    rows.append(tableCells(next))
                    j += 1
                }
                let header = rows.removeFirst()
                blocks.append(.init(kind: .table(header: header, rows: rows), text: ""))
                i = j
                continue
            }
            if let item = bulletItem(trimmed) {
                flushParagraph(); flushNumbered()
                bulletItems.append(item)
                i += 1
                continue
            }
            if let (number, item) = numberedItem(trimmed) {
                flushParagraph(); flushBullets()
                if numberedItems.isEmpty { numberedStart = number }
                numberedItems.append(item)
                i += 1
                continue
            }
            flushBullets(); flushNumbered()
            paragraphLines.append(trimmed)
            i += 1
        }
        // An interrupted stream can end before the closing fence. Preserve it
        // as code instead of losing the partial response or restyling it.
        if inFence { flushCode() } else { flushProse() }
        return blocks
    }

    private static func headingLevel(_ line: String) -> Int? {
        guard line.hasPrefix("#") else { return nil }
        var level = 0
        for ch in line {
            guard ch == "#" else { break }
            level += 1
        }
        guard (1...6).contains(level) else { return nil }
        let rest = line.dropFirst(level)
        // "#" alone (bare, no trailing text) is still a valid empty heading;
        // require a following space for "# text" to avoid treating a
        // hashtag-like "#design" word as a heading.
        guard rest.isEmpty || rest.hasPrefix(" ") else { return nil }
        return level
    }

    private static func bulletItem(_ line: String) -> String? {
        for prefix in ["- ", "* ", "+ "] where line.hasPrefix(prefix) {
            return String(line.dropFirst(prefix.count))
        }
        return nil
    }

    private static func numberedItem(_ line: String) -> (Int, String)? {
        guard let dotRange = line.range(of: ". ") else { return nil }
        let prefix = line[line.startIndex..<dotRange.lowerBound]
        guard !prefix.isEmpty, prefix.allSatisfy(\.isNumber), let n = Int(prefix) else { return nil }
        return (n, String(line[dotRange.upperBound...]))
    }

    private static func isTableRow(_ line: String) -> Bool {
        line.hasPrefix("|") && line.hasSuffix("|") && line.count > 1
    }

    private static func isTableSeparatorRow(_ line: String) -> Bool {
        guard isTableRow(line) else { return false }
        let cells = tableCells(line)
        guard !cells.isEmpty else { return false }
        return cells.allSatisfy { cell in
            !cell.isEmpty && cell.allSatisfy { $0 == "-" || $0 == ":" }
        }
    }

    private static func tableCells(_ line: String) -> [String] {
        var inner = Substring(line)
        if inner.hasPrefix("|") { inner = inner.dropFirst() }
        if inner.hasSuffix("|") { inner = inner.dropLast() }
        return inner.split(separator: "|", omittingEmptySubsequences: false)
            .map { $0.trimmingCharacters(in: .whitespaces) }
    }

    // Phone-appropriate fold budget -- tuned smaller than the macOS
    // menubar's 6000-char contentFoldThreshold (CLAUDE.md "BOUNDING BIG
    // SESSIONS") because a phone's narrow bubble column fits far fewer
    // characters per line than the Mac's 560pt-wide chat column, so the
    // SAME absolute character budget lays out proportionally MORE lines
    // (more scroll, more layout cost) on a phone screen. ~1/3 of the Mac's
    // budget keeps a folded phone message to roughly a comparable number
    // of visible lines.
    static let defaultFoldBudget = 2000

    // fold bounds a block list to approximately `budget` rendered
    // characters. It prefers splitting at block boundaries -- never
    // mid-list, mid-table, or mid-code, so a folded message never cuts in
    // a way that looks broken -- but a single prose block (paragraph or
    // heading) that ALONE exceeds the remaining budget is cut WITHIN
    // itself (MobileTranscriptBlock.truncated(to:)), because a boundary-
    // only cut is a no-op for the literal "giant block of text" TestFlight
    // report: one long, blank-line-free paragraph parses to exactly one
    // block, so there is no boundary to cut at without this. Mirrors the
    // macOS menubar's content-fold doctrine ("a read cap is not a render
    // cap"): the full message is always fetched/held; only what SwiftUI
    // lays out by default is bounded. Always returns at least one block,
    // even when that block alone exceeds budget.
    static func fold(_ blocks: [MobileTranscriptBlock], budget: Int) -> [MobileTranscriptBlock] {
        var shown: [MobileTranscriptBlock] = []
        var total = 0
        for block in blocks {
            let remaining = budget - total
            if remaining <= 0 { break }
            if block.approximateLength > remaining {
                shown.append(block.truncated(to: remaining))
                break
            }
            shown.append(block)
            total += block.approximateLength
            if total >= budget { break }
        }
        return shown.isEmpty ? Array(blocks.prefix(1)) : shown
    }
}

struct MobileChatDetail: Codable, Hashable, Identifiable {
    enum Kind: String, Codable { case thinking, tool }
    let kind: Kind
    var correlationID: String?
    var title: String
    var text: String
    var output: String?
    var filePath: String?
    var failed: Bool
    // Mirrors the Mac menubar's ChatMessage.failureKind (Go's
    // agents.FailureKind / contract/vocab.json's tool_failure_kinds): the
    // closed classification of WHY `failed` is true. nil when not failed,
    // or for a failed detail this transport hasn't classified.
    //
    // OPTIONAL, not a defaulted String: MobileChatDetail is cached to disk
    // (the session-snapshot ETag cache), and Swift's synthesized Decodable
    // does NOT honor a stored property's default value for a missing JSON
    // key -- only an Optional type decodes a missing key as nil for free.
    // A plain `= ""` default here would throw keyNotFound on every
    // pre-existing cache entry written before this field existed
    // (caught by testSessionSnapshotUsesETagAndHandlesNotModified).
    var failureKind: String? = nil
    // One resident summary may account for multiple logical reasoning records.
    // nil remains omitted on encode; legacy payloads still mean one step.
    var stepCount: Int? = nil

    var logicalReasoningSteps: Int {
        kind == .thinking ? max(1, stepCount ?? 1) : 1
    }

    var id: String {
        "\(kind.rawValue)-\(correlationID ?? "")-\(title)-\(text.hashValue)"
    }

    // Same neutral-vs-alarm judgment as the Mac menubar (CLAUDE.md's
    // 2026-10-13 evidence note, extended 2026-10-14): an ordinary non-zero
    // exit, a missing PATH binary / Read target, or a harness/tool-
    // precondition rejection the agent self-corrects (`usage` -- the
    // sleep-chain guard, an unread-before-Edit file, a stale replace
    // string) is not an alarming failure. Fail-safe: an unclassified
    // failureKind (nil) stays alarming.
    static let neutralFailureKinds: Set<String> = ["exit", "not_found", "usage"]

    var isNeutralFailure: Bool {
        failed && Self.neutralFailureKinds.contains(failureKind ?? "")
    }
}

struct MobileChatUsage: Codable, Hashable {
    let inputTokens: Int
    let outputTokens: Int
    let contextWindow: Int
    let costUSD: Double
    let reported: Bool

    var hasValues: Bool {
        reported || inputTokens > 0 || outputTokens > 0 || contextWindow > 0 || costUSD > 0
    }
}

// A turn's activity has two independent projections. Interleaved thinking
// must not split a tool run, and tools must not split a reasoning run. The
// owning MessageBubble supplies the message boundary, so no answer, narration
// or adjacent turn is absorbed into an activity group.
enum MobileDetailGroup: Equatable, Identifiable {
    case single(MobileChatDetail)
    case toolRun([MobileChatDetail])
    case thinkingRun([MobileChatDetail])

    var id: String {
        switch self {
        case .single(let d): return "single-\(d.id)"
        case .toolRun(let ds): return "run-\(ds.map(\.id).joined(separator: "|"))"
        case .thinkingRun(let ds): return "thinking-run-\(ds.map(\.id).joined(separator: "|"))"
        }
    }

    var members: [MobileChatDetail] {
        switch self {
        case .single(let detail): return [detail]
        case .toolRun(let details), .thinkingRun(let details): return details
        }
    }

    var isExpandable: Bool {
        switch self {
        case .single, .toolRun: return true
        case .thinkingRun(let details):
            return details.contains { !$0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
        }
    }
}

enum MobileDetailGrouping {
    static func group(_ details: [MobileChatDetail]) -> [MobileDetailGroup] {
        let tools = details.filter { $0.kind == .tool }
        let thinking = details.filter { $0.kind == .thinking }
        let foldThinking = thinkingStepCount(for: thinking) >= 2 || thinking.contains {
            $0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        }
        var result: [MobileDetailGroup] = []
        var emittedTools = false
        var emittedThinking = false
        for detail in details {
            switch detail.kind {
            case .tool:
                guard !emittedTools else { continue }
                emittedTools = true
                result.append(tools.count >= 2 ? .toolRun(tools) : .single(detail))
            case .thinking:
                guard !emittedThinking else { continue }
                emittedThinking = true
                result.append(foldThinking ? .thinkingRun(thinking) : .single(detail))
            }
        }
        return result
    }

    static func stepSummary(for run: [MobileChatDetail]) -> String {
        "\(run.count) step\(run.count == 1 ? "" : "s")"
    }

    static func thinkingStepCount(for run: [MobileChatDetail]) -> Int {
        run.reduce(0) { total, detail in
            guard detail.kind == .thinking else { return total }
            let (next, overflow) = total.addingReportingOverflow(detail.logicalReasoningSteps)
            return overflow ? Int.max : next
        }
    }

    static func thinkingSummary(for run: [MobileChatDetail]) -> String {
        let count = thinkingStepCount(for: run)
        return "\(count) reasoning step\(count == 1 ? "" : "s")"
    }

    // "Ran 8 tools: 5 Edit, 3 Bash" -- counts by title, most-frequent first,
    // first-seen order breaks ties.
    static func summary(for run: [MobileChatDetail]) -> String {
        var order: [String] = []
        var counts: [String: Int] = [:]
        for d in run {
            if counts[d.title] == nil { order.append(d.title) }
            counts[d.title, default: 0] += 1
        }
        let parts = order.sorted { (counts[$0] ?? 0) > (counts[$1] ?? 0) }
            .map { "\(counts[$0] ?? 0) \($0)" }
        return "Ran \(run.count) tools: \(parts.joined(separator: ", "))"
    }
}

struct MobileTurnAccumulator: Equatable {
    var provider: String
    var text = ""
    var details: [MobileChatDetail] = []
    var usage: MobileChatUsage?
    var earlierSteps: Int?
    // A completed assistant message is a boundary; its text must survive the
    // next message. Deltas and their authoritative final still share one tail.
    private var completedPrefix = ""
    private var lastCompletedText: String?

    init(provider: String) {
        self.provider = provider
    }

    mutating func consume(_ event: ChatEvent) {
        if let value = event.provider, !value.isEmpty { provider = value }
        // Supplied omission counts are totals, not increments on replay.
        if let count = event.earlierSteps, count > 0 { earlierSteps = count }
        switch event.event {
        case "delta":
            let chunk = event.text ?? ""
            guard !chunk.isEmpty else { return }
            if lastCompletedText != nil {
                completedPrefix = text
                lastCompletedText = nil
                text += "\n\n"
            }
            text += chunk
        case "assistant", "message":
            guard event.role == nil || event.role == "assistant" else { return }
            let final = event.text ?? ""
            guard !final.isEmpty, lastCompletedText != final else { return }
            if lastCompletedText != nil { completedPrefix = text }
            // Replace only this message's streamed tail. Local and ACP-style
            // delta-only turns retain their existing single-message behavior.
            text = completedPrefix.isEmpty ? final : completedPrefix + "\n\n" + final
            lastCompletedText = final
        case "thinking":
            let value = event.text ?? ""
            let count = event.stepCount.flatMap { $0 > 0 ? $0 : nil }
            guard !value.isEmpty || count != nil else { return }
            if details.last?.kind == .thinking && count == nil {
                details[details.count - 1].text += value
            } else {
                details.append(.init(kind: .thinking, correlationID: nil,
                                     title: "Thinking", text: value,
                                     output: nil, filePath: nil, failed: false,
                                     stepCount: count))
            }
        case "tool":
            details.append(.init(kind: .tool, correlationID: event.toolId,
                                 title: event.tool ?? "Tool", text: event.toolInput ?? "",
                                 output: nil, filePath: event.filePath, failed: false))
        case "tool_result":
            if let index = details.lastIndex(where: {
                $0.kind == .tool && event.toolId != nil && $0.correlationID == event.toolId
            }) {
                details[index].output = event.text
                details[index].failed = event.toolError ?? false
                details[index].failureKind = event.failureKind
            } else {
                details.append(.init(kind: .tool, correlationID: event.toolId,
                                     title: event.tool ?? "Tool result", text: "",
                                     output: event.text, filePath: event.filePath,
                                     failed: event.toolError ?? false,
                                     failureKind: event.failureKind))
            }
        case "result":
            let value = MobileChatUsage(inputTokens: event.promptTokens ?? 0,
                                        outputTokens: event.outputTokens ?? 0,
                                        contextWindow: event.contextWindow ?? 0,
                                        costUSD: event.costUSD ?? 0,
                                        reported: event.usageReported ?? false)
            if value.hasValues { usage = value }
        default:
            break
        }
    }
}


// MobilePreviewText turns agent-written markdown into one clean plain line for
// a preview surface (session-list titles, Needs you reasons, Bridge rows).
// Those views draw a verbatim `Text(String)`, which shows `**` and backticks
// as typed; a one-line preview wants the words, not the markup, so the markup
// is stripped here rather than rendered.
enum MobilePreviewText {
    static func plain(_ source: String) -> String {
        var parts: [String] = []
        var inFence = false
        for raw in source.split(separator: "\n", omittingEmptySubsequences: false) {
            let line = raw.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("```") { inFence.toggle(); continue }
            if line.isEmpty { continue }
            if inFence { parts.append(line); continue }
            var text = line
            if text.hasPrefix("|"), text.hasSuffix("|"), text.count > 1 {
                let cells = text.dropFirst().dropLast().split(separator: "|", omittingEmptySubsequences: false)
                    .map { $0.trimmingCharacters(in: .whitespaces) }
                // A header separator row (`|---|:--:|`) carries no words.
                if cells.allSatisfy({ !$0.isEmpty && $0.allSatisfy { $0 == "-" || $0 == ":" } }) { continue }
                text = cells.filter { !$0.isEmpty }.joined(separator: " \u{00B7} ")
            } else {
                text = stripBlockMarker(text)
            }
            parts.append(inline(text))
        }
        return parts.joined(separator: " ").trimmingCharacters(in: .whitespaces)
    }

    private static func stripBlockMarker(_ line: String) -> String {
        var text = Substring(line)
        while text.hasPrefix(">") { text = text.dropFirst().drop { $0 == " " } }
        var hashes = 0
        for ch in text { if ch == "#" { hashes += 1 } else { break } }
        if (1...6).contains(hashes), text.dropFirst(hashes).first == " " {
            return String(text.dropFirst(hashes + 1)).trimmingCharacters(in: .whitespaces)
        }
        for marker in ["- ", "* ", "+ "] where text.hasPrefix(marker) {
            return String(text.dropFirst(marker.count))
        }
        // "12. " numbered items keep their number: it is part of the words.
        return String(text)
    }

    // Inline emphasis, code and links through the same parser the bubble
    // uses; on a parse failure the source stays as typed.
    private static func inline(_ source: String) -> String {
        guard let attributed = try? AttributedString(
            markdown: source,
            options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace,
                           failurePolicy: .returnPartiallyParsedIfPossible)) else { return source }
        return String(attributed.characters)
    }
}
