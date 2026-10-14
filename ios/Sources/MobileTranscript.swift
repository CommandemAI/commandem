import Foundation

enum MobileChatDisplay {
    static let showActivityKey = "commandem.mobile.showThinkingAndTools"
}

// Pure transcript models shared by the iOS renderer and its fast SwiftPM
// tests. The Mac proxy has already redacted provider-native events into the
// stable ChatEvent vocabulary; this layer only groups those events into one
// decision-useful turn for the phone.

struct MobileTranscriptBlock: Equatable {
    enum Kind: Equatable { case markdown, code(language: String?) }
    let kind: Kind
    let text: String
}

enum MobileTranscriptParser {
    // Split fenced code from prose so code keeps whitespace and horizontal
    // scrolling while prose can use Swift's native Markdown renderer.
    static func blocks(_ text: String) -> [MobileTranscriptBlock] {
        var blocks: [MobileTranscriptBlock] = []
        var prose: [String] = []
        var code: [String] = []
        var language: String?
        var inFence = false

        func flushProse() {
            let value = prose.joined(separator: "\n")
            if !value.isEmpty { blocks.append(.init(kind: .markdown, text: value)) }
            prose.removeAll(keepingCapacity: true)
        }
        func flushCode() {
            blocks.append(.init(kind: .code(language: language), text: code.joined(separator: "\n")))
            code.removeAll(keepingCapacity: true)
            language = nil
        }

        for line in text.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
            if line.hasPrefix("```") {
                if inFence {
                    flushCode()
                } else {
                    flushProse()
                    let tag = String(line.dropFirst(3)).trimmingCharacters(in: .whitespaces)
                    language = tag.isEmpty ? nil : tag
                }
                inFence.toggle()
            } else if inFence {
                code.append(line)
            } else {
                prose.append(line)
            }
        }
        // An interrupted stream can end before the closing fence. Preserve it
        // as code instead of losing the partial response or restyling it.
        if inFence { flushCode() } else { flushProse() }
        return blocks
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

    var id: String {
        "\(kind.rawValue)-\(correlationID ?? "")-\(title)-\(text.hashValue)"
    }

    // Same neutral-vs-alarm judgment as the Mac menubar (CLAUDE.md's
    // 2026-10-13 evidence note): an ordinary non-zero exit or a missing
    // PATH binary is not an alarming failure. Fail-safe: an unclassified
    // failureKind (nil) stays alarming.
    static let neutralFailureKinds: Set<String> = ["exit", "not_found"]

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

// A multi-tool-call turn otherwise stacks one DisclosureGroup per tool
// (owner feedback: "too much bash and specific updates" on mobile). Bundles
// 2+ CONSECUTIVE .tool details into one summary group; a lone tool call or
// any .thinking detail stays ungrouped, preserving today's rendering for
// the common single-call case.
enum MobileDetailGroup: Equatable, Identifiable {
    case single(MobileChatDetail)
    case toolRun([MobileChatDetail])

    var id: String {
        switch self {
        case .single(let d): return "single-\(d.id)"
        case .toolRun(let ds): return "run-\(ds.map(\.id).joined(separator: "|"))"
        }
    }
}

enum MobileDetailGrouping {
    static func group(_ details: [MobileChatDetail]) -> [MobileDetailGroup] {
        var result: [MobileDetailGroup] = []
        var run: [MobileChatDetail] = []
        func flush() {
            if run.count >= 2 { result.append(.toolRun(run)) }
            else { result.append(contentsOf: run.map { .single($0) }) }
            run.removeAll()
        }
        for detail in details {
            if detail.kind == .tool {
                run.append(detail)
            } else {
                flush()
                result.append(.single(detail))
            }
        }
        flush()
        return result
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

    mutating func consume(_ event: ChatEvent) {
        if let value = event.provider, !value.isEmpty { provider = value }
        switch event.event {
        case "delta":
            text += event.text ?? ""
        case "assistant", "message":
            guard event.role == nil || event.role == "assistant" else { return }
            let final = event.text ?? ""
            if !final.isEmpty, text.isEmpty || text != final { text = final }
        case "thinking":
            let value = event.text ?? ""
            guard !value.isEmpty else { return }
            if details.last?.kind == .thinking {
                details[details.count - 1].text += value
            } else {
                details.append(.init(kind: .thinking, correlationID: nil,
                                     title: "Thinking", text: value,
                                     output: nil, filePath: nil, failed: false))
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
