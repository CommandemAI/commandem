import Foundation
import SwiftUI

struct ImportedArchiveInspectionItem: Decodable, Equatable, Sendable {
    let index: Int
    let archiveID: String
    let disposition: String
    let state: String
    let ownershipOperationID: String?

    var canRead: Bool { state == "owned_matching" && ownershipOperationID != nil }

    enum CodingKeys: String, CodingKey {
        case index, disposition, state
        case archiveID = "archive_id"
        case ownershipOperationID = "ownership_operation_id"
    }
}

struct ImportedArchiveInspection: Decodable, Equatable, Sendable {
    let operationID: String
    let completionRecorded: Bool
    let items: [ImportedArchiveInspectionItem]

    enum CodingKeys: String, CodingKey {
        case operationID = "operation_id"
        case completionRecorded = "completion_recorded"
        case items
    }

    static func decode(_ data: Data, operationID: String) throws -> Self {
        let envelope: InspectionEnvelope = try ImportedArchiveAdmission.decode(data)
        guard envelope.format == "commandem.archive-operation-inspection",
              envelope.schemaVersion == 1, envelope.mode == "read_only",
              ImportedArchiveAdmission.hash(operationID),
              envelope.inspection.operationID == operationID,
              !envelope.inspection.items.isEmpty, envelope.inspection.items.count <= 256 else {
            throw ImportedArchiveAdmission.invalid
        }
        for (index, item) in envelope.inspection.items.enumerated() {
            guard item.index == index, ImportedArchiveAdmission.hash(item.archiveID),
                  ["create", "already_present", "duplicate"].contains(item.disposition),
                  ["absent", "unverified_present", "owned_matching"].contains(item.state) else {
                throw ImportedArchiveAdmission.invalid
            }
            if item.state == "owned_matching" {
                guard let owner = item.ownershipOperationID, ImportedArchiveAdmission.hash(owner) else {
                    throw ImportedArchiveAdmission.invalid
                }
            } else if item.ownershipOperationID != nil {
                throw ImportedArchiveAdmission.invalid
            }
        }
        return envelope.inspection
    }

    private struct InspectionEnvelope: Decodable {
        let format: String
        let schemaVersion: Int
        let mode: String
        let inspection: ImportedArchiveInspection
        enum CodingKeys: String, CodingKey {
            case format, mode, inspection
            case schemaVersion = "schema_version"
        }
    }
}

struct ImportedArchiveOrigin: Decodable, Equatable, Sendable {
    let platform: String
    let ownerID: String
    let workspaceID: String
    enum CodingKeys: String, CodingKey {
        case platform
        case ownerID = "owner_id"
        case workspaceID = "workspace_id"
    }
}

struct ImportedArchiveParser: Decodable, Equatable, Sendable {
    let id: String
    let version: String
}

struct ImportedArchiveSource: Decodable, Equatable, Sendable {
    let path: String
    let sha256: String
    let bytes: Int
    let originalID: String?
    enum CodingKeys: String, CodingKey {
        case path, sha256, bytes
        case originalID = "original_id"
    }
}

struct ImportedArchiveFidelity: Decodable, Equatable, Sendable {
    let field: String
    let grade: String
    let losses: [String]
}

struct ImportedArchiveAttachment: Decodable, Equatable, Sendable {
    let label: String
    let reference: String
}

struct ImportedArchiveTurn: Decodable, Equatable, Sendable {
    let role: String
    let text: String
    let timestamp: String?
    let sourceID: String?
    let attachments: [ImportedArchiveAttachment]?
    enum CodingKeys: String, CodingKey {
        case role, text, timestamp, attachments
        case sourceID = "source_id"
    }
}

struct ImportedArchiveConversation: Decodable, Equatable, Sendable {
    let id: String
    let kind: String
    let source: ImportedArchiveSource
    let title: String
    let representation: String
    let turns: [ImportedArchiveTurn]?
    let document: String?
    let fidelity: [ImportedArchiveFidelity]
}

struct ImportedArchiveScope: Decodable, Equatable, Sendable {
    let kind: String
    let path: String?
    let globs: [String]?
}

struct ImportedArchiveRule: Decodable, Equatable, Sendable {
    let id: String
    let source: ImportedArchiveSource
    let content: String
    let scope: ImportedArchiveScope
    let sourceActivation: String
    let active: Bool
    let fidelity: [ImportedArchiveFidelity]
    enum CodingKeys: String, CodingKey {
        case id, source, content, scope, active, fidelity
        case sourceActivation = "source_activation"
    }
}

/// Imported declarations are deliberately separate from native session and
/// chat types. No API here offers Resume, Send, activation or attachment fetch.
struct ImportedArchiveRecord: Decodable, Equatable, Sendable {
    let format: String
    let schemaVersion: Int
    let owner: String
    let id: String
    let origin: ImportedArchiveOrigin
    let parser: ImportedArchiveParser
    let kind: String
    let conversation: ImportedArchiveConversation?
    let rule: ImportedArchiveRule?
    enum CodingKeys: String, CodingKey {
        case format, owner, id, origin, parser, kind, conversation, rule
        case schemaVersion = "schema_version"
    }
}

struct ImportedArchiveItemRead: Decodable, Equatable, Sendable {
    let operationID: String
    let index: Int
    let ownershipOperationID: String
    let record: ImportedArchiveRecord
    enum CodingKeys: String, CodingKey {
        case index, record
        case operationID = "operation_id"
        case ownershipOperationID = "ownership_operation_id"
    }

    static func decode(_ data: Data, operationID: String, index: Int,
                       archiveID: String, ownershipOperationID: String) throws -> Self {
        let envelope: ReadEnvelope = try ImportedArchiveAdmission.decode(data)
        let item = envelope.item
        // B2 admission omission control target: an external-format response
        // never becomes readable merely because it parses as JSON.
        guard envelope.format == "commandem.external-archive-read",
              envelope.schemaVersion == 1, envelope.mode == "read_only",
              ImportedArchiveAdmission.hash(operationID),
              ImportedArchiveAdmission.hash(archiveID),
              ImportedArchiveAdmission.hash(ownershipOperationID),
              index >= 0, index < 256,
              item.operationID == operationID, item.index == index,
              item.ownershipOperationID == ownershipOperationID,
              item.record.id == archiveID,
              ImportedArchiveAdmission.valid(item.record) else {
            throw ImportedArchiveAdmission.invalid
        }
        return item
    }

    private struct ReadEnvelope: Decodable {
        let format: String
        let schemaVersion: Int
        let mode: String
        let item: ImportedArchiveItemRead
        enum CodingKeys: String, CodingKey {
            case format, mode, item
            case schemaVersion = "schema_version"
        }
    }
}

private enum ImportedArchiveAdmission {
    enum Refusal: Error { case invalid }
    static let invalid = Refusal.invalid
    static func decode<Value: Decodable>(_ data: Data) throws -> Value {
        guard !data.isEmpty, data.count <= ImportedArchiveBrowserTransport.stdoutLimit,
              String(data: data, encoding: .utf8) != nil else { throw invalid }
        return try JSONDecoder().decode(Value.self, from: data)
    }

    static func hash(_ value: String) -> Bool {
        value.utf8.count == 64 && value.utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
    }

    static func identifier(_ value: String) -> Bool {
        let bytes = Array(value.utf8)
        guard !bytes.isEmpty, bytes.count <= 256,
              bytes[0].isASCIIAlphaNumeric else { return false }
        return bytes.allSatisfy { $0.isASCIIAlphaNumeric || [46, 95, 58, 45].contains($0) }
    }

    static func relative(_ value: String, glob: Bool = false) -> Bool {
        // Match the Go declaration contract's ASCII delimiters, not grapheme
        // clusters: a combining mark must not conceal a colon or path slash.
        let bytes = Array(value.utf8)
        guard !bytes.isEmpty, bytes.count <= 4096, bytes[0] != 47,
              !bytes.contains(where: { [92, 0, 13, 10, 58].contains($0) }),
              glob || !bytes.contains(where: { [42, 63, 91, 93, 123, 125].contains($0) }) else { return false }
        return bytes.split(separator: 47, omittingEmptySubsequences: false).allSatisfy {
            !$0.isEmpty && !$0.elementsEqual([46]) && !$0.elementsEqual([46, 46])
        }
    }

    static func source(_ source: ImportedArchiveSource, cap: Int) -> Bool {
        relative(source.path) && hash(source.sha256) && source.bytes > 0 && source.bytes <= cap &&
            (source.originalID == nil || source.originalID == "" || identifier(source.originalID!))
    }

    static func fidelity(_ values: [ImportedArchiveFidelity], required: Set<String>) -> [String: String]? {
        guard values.count == required.count else { return nil }
        var result: [String: String] = [:]
        for value in values {
            guard required.contains(value.field), result[value.field] == nil,
                  ["preserved", "partial", "missing", "unknown"].contains(value.grade),
                  value.losses.count <= 5, Set(value.losses).count == value.losses.count,
                  value.losses.allSatisfy({ ["not_exported", "unsupported", "truncated", "unmapped", "unverified"].contains($0) }),
                  (value.grade == "preserved") == value.losses.isEmpty else { return nil }
            result[value.field] = value.grade
        }
        return result
    }

    static func valid(_ record: ImportedArchiveRecord) -> Bool {
        guard record.format == "commandem.external-archive", record.schemaVersion == 1,
              record.owner == "commandem.platformimport.v1", hash(record.id),
              [record.origin.platform, record.origin.ownerID, record.origin.workspaceID,
               record.parser.id, record.parser.version].allSatisfy(identifier) else { return false }
        switch record.kind {
        case "conversation":
            guard record.rule == nil, let conversation = record.conversation,
                  conversation.id == record.id, conversation.kind == "external_archive",
                  source(conversation.source, cap: 2 * 1024 * 1024),
                  conversation.title.utf8.count <= 4096,
                  let grades = fidelity(conversation.fidelity, required: ["role", "order", "text", "timestamps", "source_ids", "attachments", "tool_history"]),
                  grades["tool_history"] != "preserved",
                  ["preserved", "partial"].contains(grades["text"] ?? "") else { return false }
            // Source identity is a record-level claim in either representation.
            if grades["source_ids"] == "missing" && !(conversation.source.originalID ?? "").isEmpty { return false }
            var bytes = conversation.title.utf8.count
            switch conversation.representation {
            case "document":
                guard let document = conversation.document, !document.isEmpty,
                      conversation.turns?.isEmpty ?? true,
                      ["role", "order", "timestamps", "source_ids", "attachments", "tool_history"].allSatisfy({
                          ["missing", "unknown"].contains(grades[$0] ?? "")
                      }) else { return false }
                bytes += document.utf8.count
            case "turns":
                guard conversation.document == nil || conversation.document == "",
                      let turns = conversation.turns, !turns.isEmpty, turns.count <= 10_000,
                      ["role", "order"].allSatisfy({ ["preserved", "partial"].contains(grades[$0] ?? "") }) else { return false }
                for turn in turns {
                    guard ["user", "assistant", "system", "tool"].contains(turn.role), !turn.text.isEmpty,
                          (turn.sourceID == nil || turn.sourceID == "" || identifier(turn.sourceID!)),
                          turn.timestamp == nil || validTimestamp(turn.timestamp!),
                          (turn.attachments?.count ?? 0) <= 256 else { return false }
                    bytes += turn.text.utf8.count
                    for attachment in turn.attachments ?? [] {
                        guard !attachment.label.isEmpty, attachment.label.utf8.count <= 4096,
                              attachment.reference.utf8.count <= 4096, reference(attachment.reference) else { return false }
                        bytes += attachment.label.utf8.count + attachment.reference.utf8.count
                    }
                    if bytes > 2 * 1024 * 1024 { return false }
                }
                if grades["timestamps"] == "preserved" && turns.contains(where: { ($0.timestamp ?? "").isEmpty }) { return false }
                if grades["timestamps"] == "missing" && turns.contains(where: { !($0.timestamp ?? "").isEmpty }) { return false }
                if grades["source_ids"] == "preserved" && ((conversation.source.originalID ?? "").isEmpty || turns.contains(where: { ($0.sourceID ?? "").isEmpty })) { return false }
                if grades["source_ids"] == "missing" && turns.contains(where: { !($0.sourceID ?? "").isEmpty }) { return false }
                if grades["attachments"] == "missing" && turns.contains(where: { !($0.attachments ?? []).isEmpty }) { return false }
            default: return false
            }
            return bytes <= 2 * 1024 * 1024
        case "rule":
            guard record.conversation == nil, let rule = record.rule, rule.id == record.id,
                  !rule.active, !rule.content.isEmpty, rule.content.utf8.count <= 64 * 1024,
                  source(rule.source, cap: 64 * 1024),
                  let grades = fidelity(rule.fidelity, required: ["text", "scope", "activation"]),
                  ["preserved", "partial"].contains(grades["text"] ?? ""),
                  validScope(rule.scope),
                  ["always", "on_match", "manual", "unknown", "unsupported"].contains(rule.sourceActivation) else { return false }
            return !(rule.scope.kind == "unknown" && grades["scope"] == "preserved") &&
                !(["unknown", "unsupported"].contains(rule.sourceActivation) && grades["activation"] == "preserved")
        default: return false
        }
    }

    static func validScope(_ scope: ImportedArchiveScope) -> Bool {
        let path = scope.path ?? ""
        let globs = scope.globs ?? []
        guard (path.isEmpty || relative(path)), globs.count <= 256,
              globs.allSatisfy({ relative($0, glob: true) }) else { return false }
        switch scope.kind {
        case "global", "project", "unknown": return path.isEmpty && globs.isEmpty
        case "manual": return globs.isEmpty
        case "nested": return !path.isEmpty && globs.isEmpty
        case "glob": return !globs.isEmpty
        default: return false
        }
    }

    static func reference(_ value: String) -> Bool {
        if relative(value) { return true }
        guard let url = URLComponents(string: value), let scheme = url.scheme,
              ["http", "https"].contains(scheme), url.user == nil, url.password == nil,
              (url.query ?? "").isEmpty, (url.fragment ?? "").isEmpty else { return false }
        // Go checks the raw authority, including a port delimiter. Foundation
        // drops an empty port, so host/rangeOfPort alone cannot represent it.
        let prefix = scheme + "://"
        guard value.utf8.starts(with: prefix.utf8) else { return false }
        return !value.utf8.dropFirst(prefix.utf8.count).prefix {
            ![47, 63, 35].contains($0)
        }.isEmpty
    }

    static func validTimestamp(_ value: String) -> Bool {
        if value.isEmpty { return true }
        guard value.utf8.count <= 64 else { return false }
        let pattern = #"^[0-9]{4}-[0-9]{2}-[0-9]{2}T(?:[01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](?:\.[0-9]+)?(?:Z|[+-](?:[01][0-9]|2[0-3]):[0-5][0-9])$"#
        guard value.range(of: pattern, options: .regularExpression) != nil else { return false }
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = value.contains(".") ? [.withInternetDateTime, .withFractionalSeconds] : [.withInternetDateTime]
        return formatter.date(from: value) != nil
    }
}

private extension UInt8 {
    var isASCIIAlphaNumeric: Bool {
        (48...57).contains(self) || (65...90).contains(self) || (97...122).contains(self)
    }
}

@MainActor
final class ImportedArchiveBrowserModel: ObservableObject {
    static let invalidSelection = "Choose an existing absolute archive directory and a lowercase operation ID from an import receipt."
    static let disconnected = "A compatible Commandem CLI is required to read imported archives."
    static let readFailure = "The imported archive could not be read. Retry the explicit selection."
    static let contractFailure = "The imported archive response is invalid or incompatible. No imported content was retained."
    static let ownershipFailure = "This item is not currently verified as importer-owned. Inspect the operation again before reading."

    @Published private(set) var archiveRoot = ""
    @Published private(set) var operationID = ""
    @Published private(set) var selectedIndex: Int?
    @Published private(set) var inspection: ImportedArchiveInspection?
    @Published private(set) var item: ImportedArchiveItemRead?
    @Published private(set) var error: String?
    @Published private(set) var loading = false
    let commandemPath: String
    private let runner: ImportedArchiveBrowserRunner
    private var generation: UInt64 = 0
    private var pending: Task<ImportedArchiveBrowserTransport.Result, Never>?

    init(commandemPath: String, runner: ImportedArchiveBrowserRunner? = nil) {
        self.commandemPath = commandemPath
        self.runner = runner ?? { arguments in
            await ImportedArchiveBrowserTransport.capture(commandemPath: commandemPath, arguments: arguments)
        }
    }

    func setSelection(root: String, operationID: String) {
        guard !archiveRoot.utf8.elementsEqual(root.utf8) || self.operationID != operationID else { return }
        invalidate()
        archiveRoot = root
        self.operationID = operationID
    }

    func selectItem(_ index: Int) {
        guard selectedIndex != index else { return }
        generation &+= 1
        pending?.cancel()
        pending = nil
        item = nil
        loading = false
        error = nil
        selectedIndex = inspection?.items.contains(where: { $0.index == index }) == true ? index : nil
    }

    func inspect() async {
        invalidate()
        let root = archiveRoot
        let operation = operationID
        let token = generation
        guard admitSelection() else { return }
        loading = true
        let response = await execute(["import", "--inspect-archive", root, "--operation-id", operation, "--json"])
        // B3 generation omission control target: both the captured selectors
        // and this generation must still belong to the presented sheet.
        guard generation == token, archiveRoot.utf8.elementsEqual(root.utf8), operationID == operation else { return }
        pending = nil
        loading = false
        guard !Task.isCancelled else { fail(Self.readFailure); return }
        guard response.ok else { fail(Self.readFailure); return }
        do {
            inspection = try ImportedArchiveInspection.decode(response.output, operationID: operation)
        } catch { fail(Self.contractFailure) }
    }

    func read() async {
        generation &+= 1
        pending?.cancel()
        pending = nil
        item = nil
        error = nil
        loading = false
        let root = archiveRoot
        let operation = operationID
        let token = generation
        guard admitSelection() else { return }
        guard let inspection, inspection.operationID == operation,
              let index = selectedIndex,
              let selected = inspection.items.first(where: { $0.index == index }), selected.canRead,
              let owner = selected.ownershipOperationID else { fail(Self.ownershipFailure); return }
        loading = true
        let response = await execute(["import", "--read-archive", root, "--operation-id", operation,
                                      "--item-index", String(index), "--json"])
        guard generation == token, archiveRoot.utf8.elementsEqual(root.utf8), operationID == operation,
              selectedIndex == index else { return }
        pending = nil
        loading = false
        guard !Task.isCancelled else { fail(Self.readFailure); return }
        guard response.ok else { fail(Self.readFailure); return }
        do {
            item = try ImportedArchiveItemRead.decode(response.output, operationID: operation, index: index,
                                                      archiveID: selected.archiveID, ownershipOperationID: owner)
        } catch { fail(Self.contractFailure) }
    }

    func cancel() { invalidate() }

    private func execute(_ arguments: [String]) async -> ImportedArchiveBrowserTransport.Result {
        let runner = self.runner
        let task = Task { await runner(arguments) }
        pending = task
        return await withTaskCancellationHandler { await task.value } onCancel: { task.cancel() }
    }

    private func invalidate() {
        generation &+= 1
        pending?.cancel()
        pending = nil
        inspection = nil
        selectedIndex = nil
        item = nil
        error = nil
        loading = false
    }

    private func fail(_ message: String) {
        inspection = nil
        selectedIndex = nil
        item = nil
        error = message
        loading = false
    }

    private func admitSelection() -> Bool {
        guard !commandemPath.isEmpty else { fail(Self.disconnected); return false }
        guard Self.validSelection(root: archiveRoot, operationID: operationID) else {
            fail(Self.invalidSelection)
            return false
        }
        return true
    }

    static func validSelection(root: String, operationID: String) -> Bool {
        guard ImportedArchiveAdmission.hash(operationID), root.hasPrefix("/"),
              root.utf8.count <= 4096, !root.contains("\\"),
              !root.unicodeScalars.contains(where: { $0.properties.generalCategory == .control }),
              (root as NSString).standardizingPath == root else { return false }
        return true
    }
}
