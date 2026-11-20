import Foundation
import SwiftUI

struct ChatTurnMeta: Equatable {
    var agent: String?
    var model: String?
    var account: String?
    var durationSeconds: TimeInterval?
    var promptTokens: Int?
    var outputTokens: Int?
    var contextPercent: Int?
    var modelWasRequested = false
}

enum MessageInfo {
    static let action = "info"
    static let title = "Message details"
    static let lookback = 500

    struct Row: Equatable {
        let label: String
        let value: String

        var line: String { "\(label): \(value)" }
    }

    static func supports(_ message: CommandemChat.ChatMessage) -> Bool {
        message.role == "assistant" || message.role == "user"
    }

    @MainActor
    static func resolve(_ id: UUID, in messages: [CommandemChat.ChatMessage],
                        recorded: ((UUID) -> ChatTurnMeta?)?) -> [Row] {
        guard let index = messages.lastIndex(where: { $0.id == id }), supports(messages[index]) else { return [] }
        let message = messages[index]
        let preceding = messages[max(0, index - lookback)..<index]
        return rows(for: message, meta: message.historical ? nil : recorded?(id),
                    preceding: preceding, noteSender: OperatorNoteSender.resolve(for: message))
    }

    static func rows(for message: CommandemChat.ChatMessage, meta: ChatTurnMeta?,
                     preceding: ArraySlice<CommandemChat.ChatMessage> = [], noteSender: OperatorNoteSender? = nil) -> [Row] {
        var rows: [Row] = []
        func add(_ label: String, _ value: String?) {
            if let value, !value.isEmpty { rows.append(.init(label: label, value: value)) }
        }
        add("Role", message.role.capitalized)
        if message.timestamp != CommandemChat.ChatMessage.noTimestamp {
            add("Time", message.timestamp.formatted(date: .abbreviated, time: .standard))
        }
        let automatic = ChatAutomaticReason.presentation(role: message.role, known: message.automaticReason,
                                                         historical: message.historical, text: message.text)
        add("Automatic", automatic.caption ?? (message.historical ? nil : "No"))
        if message.queued { add("Delivery", "Queued") }
        if message.steering { add("Delivery", "Steering") }
        if message.stepCount > 1 { add("Steps", String(message.stepCount)) }
        if message.historyPartial { add("History", "Partial") }
        if message.messageBodyTruncated { add("Message text", "Truncated") }
        if let noteSender {
            add("Sender", noteSender.handle ?? noteSender.title)
            if let tab = noteSender.tab { add("Sender tab", tab.caption ?? tab.project) }
        }
        if message.historical {
            add("Turn details", "Not recorded for restored messages")
        } else if let meta {
            add("Agent", meta.agent)
            add(meta.modelWasRequested ? "Requested model" : "Model", meta.model)
            add("Account", meta.account)
            if let duration = meta.durationSeconds, duration.isFinite, duration >= 0 {
                add("Duration", String(format: "%.1f s", duration))
            }
            add("Prompt tokens", meta.promptTokens.map(String.init))
            add("Output tokens", meta.outputTokens.map(String.init))
            add("Context", meta.contextPercent.map { "\($0)%" })
        }
        if message.role == "assistant" {
            let activity = toolActivity(in: preceding)
            if activity.tools > 0 { add("Tools", String(activity.tools)) }
            if activity.files > 0 { add("Files changed", String(activity.files)) }
        }
        return rows
    }

    private static func toolActivity(in preceding: ArraySlice<CommandemChat.ChatMessage>) -> (tools: Int, files: Int) {
        let writers: Set<String> = ["edit", "write", "multiedit", "apply_patch", "replace", "writefile",
                                    "write_file", "create_file", "delete_file"]
        var tools = 0
        var files: Set<String> = []
        for row in preceding.suffix(lookback).reversed() {
            if row.role == "user", !row.queued { break }
            guard row.role == "tool", !row.isOrphanResult, !row.toolName.isEmpty else { continue }
            tools += 1
            if !row.toolError, row.toolResult != nil, !row.filePath.isEmpty,
               writers.contains(row.toolName.lowercased()) {
                files.insert(row.filePath)
            }
        }
        return (tools, files.count)
    }
}

/// The same rows used by the link's tooltip and the keyboard command.
struct MessageInfoPopover: View {
    let rows: [MessageInfo.Row]

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(MessageInfo.title).font(.headline).accessibilityAddTraits(.isHeader)
            Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 5) {
                ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                    GridRow {
                        Text(row.label).foregroundStyle(.secondary).gridColumnAlignment(.trailing)
                        Text(row.value).textSelection(.enabled)
                    }
                    .accessibilityElement(children: .combine)
                }
            }
            .font(.callout)
        }
        .padding(14)
        .frame(minWidth: 250, maxWidth: 380, alignment: .leading)
        .accessibilityIdentifier("chat.message.info")
    }
}
