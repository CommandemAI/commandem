import AppKit
import Foundation
import SwiftUI

/// Immutable local-source details. This never joins records into a live tool
/// lifecycle, changes chat state, or performs an external action.
enum SavedToolDetails {
    static let fragmentLimit = 400
    static let retainedByteLimit = 4 * 1024 * 1024
    static let recordsPerPage = 40
    static let summaryByteLimit = 64
    static let excerptByteLimit = 8_000
    static let visibleBodyByteLimit = 12_000
    static let title = "Saved activity details"
    static let errorNote = "Source reports an error."
    // Reserve the largest single local hover help in addition to painted text.
    static let helpReserveBytes = 256
    static let disclosure = "Saved source records, not complete tool runs. This bounded part may continue beyond this window. This local snapshot does not update with the chat. Only stored previews are available; missing or truncated source text cannot be recovered here."

    struct Record: Identifiable, Equatable {
        let id: UUID
        let sourceID: String
        let revision: String
        let summary: String
        let excerpt: String?
        let excerptLimited: Bool
        let sourceLimited: Bool
        let sourceReportsError: Bool
    }
    struct Fragment: Identifiable, Equatable {
        let id: UUID
        let records: [Record]
        let initialRecordID: UUID
        var allSourceIDs: [UUID] { records.map(\.id) }
        var sourceRecordIDs: [String] { records.map(\.sourceID) }

        @MainActor init?(messages: [CommandemChat.ChatMessage], initialRecordID: UUID? = nil) {
            guard !messages.isEmpty, messages.count <= fragmentLimit,
                  initialRecordID == nil || messages.contains(where: { $0.id == initialRecordID }) else { return nil }
            var ids = Set<UUID>(), sources = Set<String>(), bytes = 0, retained = 0
            var records: [Record] = []
            for message in messages {
                guard message.historical, message.role == "history_activity",
                      ["tool_call", "tool_output", "thinking"].contains(message.historyActivityKind),
                      !message.sourceID.isEmpty, !message.recordRevision.isEmpty,
                      message.sourceID.utf8.count <= 256, message.recordRevision.utf8.count <= 256,
                      message.toolImages.isEmpty,
                      ids.insert(message.id).inserted, sources.insert(message.sourceID).inserted else { return nil }
                // Reject the source snapshot before parsing a tool summary.
                for value in [message.text, message.toolInput, message.toolName, message.filePath,
                              message.toolResult ?? "", message.sourceID, message.recordRevision] {
                    guard value.utf8.count <= retainedByteLimit - bytes else { return nil }
                    bytes += value.utf8.count
                }
                let title = ChatHistoryRows.activityTitle(message)
                let body = ChatHistoryRows.activityText(message)
                let caption = title + (body.isEmpty ? "" : ": " + body)
                let summary = boundedUTF8(caption, limit: summaryByteLimit)
                // Existing source adapters redact encrypted tool payloads. Use
                // that same decision before constructing ANY optional excerpt.
                let raw = ChatHistoryRows.isEncryptedActivity(message) ? nil
                    : (ChatHistoryRows.activityDetail(message)
                        ?? (caption.utf8.count > summaryByteLimit && !body.isEmpty ? body : nil))
                let excerpt = raw.map { boundedUTF8($0, limit: excerptByteLimit) }
                let retainedSize = 36 + message.sourceID.utf8.count + message.recordRevision.utf8.count
                    + summary.utf8.count + (excerpt?.utf8.count ?? 0)
                guard retainedSize <= retainedByteLimit - retained else { return nil }
                retained += retainedSize
                records.append(Record(id: message.id, sourceID: message.sourceID,
                    revision: message.recordRevision, summary: summary,
                    excerpt: excerpt == summary || excerpt?.isEmpty == true ? nil : excerpt,
                    excerptLimited: (raw?.utf8.count ?? 0) > excerptByteLimit,
                    sourceLimited: message.messageBodyTruncated,
                    sourceReportsError: message.historyReportedError))
            }
            self.id = messages[0].id
            self.records = records
            self.initialRecordID = initialRecordID ?? messages[0].id
        }
    }
    struct State: Equatable {
        let fragment: Fragment
        private(set) var pageIndex: Int
        private(set) var expandedID: UUID?
        init(fragment: Fragment) {
            self.fragment = fragment
            pageIndex = (fragment.records.firstIndex { $0.id == fragment.initialRecordID } ?? 0) / recordsPerPage
        }
        var pageCount: Int { (fragment.records.count + recordsPerPage - 1) / recordsPerPage }
        var pageLabel: String { "Page \(pageIndex + 1) of \(pageCount)" }
        var sourceCountLabel: String { "\(fragment.records.count) source records · up to 40 per page" }
        var chromeStrings: [String] { [title, "Done", disclosure, sourceCountLabel, "Previous", pageLabel, "Next"] }
        var visibleRecords: [Record] {
            let start = pageIndex * recordsPerPage
            return Array(fragment.records[start..<min(start + recordsPerPage, fragment.records.count)])
        }
        func linkLabel(_ record: Record) -> String {
            record.excerpt == nil ? "" : (expandedID == record.id ? "Collapse" : "Excerpt")
        }
        func heading(_ record: Record) -> String {
            record.summary + (record.excerpt == nil ? "" : "  ")
        }
        private var summaryDocumentText: String {
            var text = ""
            for record in visibleRecords {
                text += heading(record); text += linkLabel(record); text += "\n"
                if record.sourceReportsError { text += errorNote + "\n" }
                text += "\n"
            }
            return text
        }
        var visibleExcerpt: String? {
            guard let raw = visibleRecords.first(where: { $0.id == expandedID })?.excerpt else { return nil }
            let chrome = chromeStrings.reduce(0) { $0 + $1.utf8.count }
            let available = max(0, visibleBodyByteLimit - chrome - summaryDocumentText.utf8.count - 1 - helpReserveBytes)
            return boundedUTF8(raw, limit: min(excerptByteLimit, available))
        }
        var documentText: String {
            var text = ""
            for record in visibleRecords {
                text += heading(record); text += linkLabel(record); text += "\n"
                if record.sourceReportsError { text += errorNote + "\n" }
                if record.id == expandedID, let excerpt = visibleExcerpt { text += excerpt + "\n" }
                text += "\n"
            }
            return text
        }
        /// All painted local document/chrome labels plus one hover-help reserve.
        var visibleBodyBytes: Int {
            chromeStrings.reduce(0) { $0 + $1.utf8.count } + documentText.utf8.count + helpReserveBytes
        }
        mutating func movePage(_ delta: Int) {
            guard delta == -1 || delta == 1 else { return }
            let next = pageIndex + delta
            guard (0..<pageCount).contains(next) else { return }
            pageIndex = next; expandedID = nil
        }
        mutating func toggleExcerpt(_ id: UUID) {
            guard visibleRecords.contains(where: { $0.id == id && $0.excerpt != nil }) else { return }
            expandedID = expandedID == id ? nil : id
        }
        mutating func handleLink(_ url: URL) {
            // Only a current-page snapshot member can change local expansion.
            guard let record = visibleRecords.first(where: { $0.excerpt != nil && excerptURL($0.id) == url }) else { return }
            toggleExcerpt(record.id)
        }
    }
    static func excerptURL(_ id: UUID) -> URL {
        URL(string: "saved-activity-details://excerpt/" + id.uuidString)!
    }
    @MainActor static func document(_ state: State) -> NSAttributedString {
        let text = NSMutableAttributedString()
        let paragraph = NSMutableParagraphStyle()
        paragraph.paragraphSpacing = 3
        let normal: [NSAttributedString.Key: Any] = [
            .font: NSFont.monospacedSystemFont(ofSize: 11, weight: .regular),
            .foregroundColor: NSColor.labelColor, .paragraphStyle: paragraph]
        for record in state.visibleRecords {
            let note = record.sourceLimited || record.excerptLimited
                ? "This stored preview or displayed excerpt is limited; it does not contain the complete original output."
                : "One saved source record; a complete tool lifecycle is not established."
            var attributes = normal; attributes[.toolTip] = note
            text.append(NSAttributedString(string: state.heading(record), attributes: attributes))
            if record.excerpt != nil {
                var link = normal
                link[.link] = excerptURL(record.id)
                text.append(NSAttributedString(string: state.linkLabel(record), attributes: link))
            }
            text.append(NSAttributedString(string: "\n", attributes: normal))
            if record.sourceReportsError {
                var error = normal; error[.foregroundColor] = NSColor.secondaryLabelColor
                text.append(NSAttributedString(string: errorNote + "\n", attributes: error))
            }
            if state.expandedID == record.id, let excerpt = state.visibleExcerpt {
                text.append(NSAttributedString(string: excerpt + "\n", attributes: normal))
            }
            text.append(NSAttributedString(string: "\n", attributes: normal))
        }
        return text
    }
    private static func boundedUTF8(_ value: String, limit: Int) -> String {
        if value.utf8.count <= limit { return value }
        var bytes = Array(value.utf8.prefix(limit))
        while let _ = bytes.last {
            if let text = String(bytes: bytes, encoding: .utf8) { return text }
            bytes.removeLast()
        }
        return ""
    }
}

@MainActor
struct SavedToolDetailsView: View {
    @State private var state: SavedToolDetails.State
    @Environment(\.dismiss) private var dismiss
    init(fragment: SavedToolDetails.Fragment) {
        _state = State(initialValue: SavedToolDetails.State(fragment: fragment))
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text(SavedToolDetails.title).font(.headline)
                Spacer()
                Button("Done") { dismiss() }
            }
            Text(SavedToolDetails.disclosure).font(.caption).foregroundStyle(.secondary)
                .help("Each source ID remains in this immutable snapshot. Page navigation changes only this local display.")
            Text(state.sourceCountLabel).font(.caption).foregroundStyle(.secondary)
            // One bounded TextKit document, with local link runs instead of
            // forty composed SwiftUI rows in the scrolling region.
            PaneTextDocument(text: SavedToolDetails.document(state), identifier: "saved-activity.details",
                             onLink: { state.handleLink($0) })
                .frame(minHeight: 160, maxHeight: .infinity)
            HStack {
                Button("Previous") { state.movePage(-1) }.disabled(state.pageIndex == 0)
                Spacer()
                Text(state.pageLabel).font(.caption).monospacedDigit()
                Spacer()
                Button("Next") { state.movePage(1) }.disabled(state.pageIndex + 1 == state.pageCount)
            }
        }
        .padding(16).frame(minWidth: 480, idealWidth: 640, minHeight: 320, idealHeight: 600)
    }
}
