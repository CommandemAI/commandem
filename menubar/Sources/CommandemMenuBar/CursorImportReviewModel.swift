import Foundation
import SwiftUI

enum CursorImportReviewPrivacyContext: String, Equatable, Sendable {
    case standard, strict, incognito, unknown
}

/// An explicitly selected relative source. The identifier is byte identity,
/// not Swift String's canonically equivalent Unicode identity.
struct CursorImportReviewSource: Codable, Equatable, Identifiable, Sendable {
    let kind: String
    let path: String
    var id: Data { Data(path.utf8) }

    init(kind: String, path: String) {
        self.kind = kind
        self.path = path
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        cursorReviewBytesEqual(lhs.kind, rhs.kind) && cursorReviewBytesEqual(lhs.path, rhs.path)
    }
}

/// All values start empty. Privacy context is an invalidation input only; it is
/// neither encoded as a preview flag nor inferred from an account or directory.
struct CursorImportReviewSelection: Equatable, Sendable {
    let sourceRoot: String
    let archiveRoot: String
    let ownerID: String
    let workspaceID: String
    let projectID: String
    let reviewedAssociation: Bool
    let sources: [CursorImportReviewSource]
    let privacyContext: CursorImportReviewPrivacyContext

    static let empty = Self(sourceRoot: "", archiveRoot: "", ownerID: "", workspaceID: "",
                            projectID: "", reviewedAssociation: false, sources: [], privacyContext: .unknown)

    init(sourceRoot: String, archiveRoot: String, ownerID: String, workspaceID: String,
         projectID: String, reviewedAssociation: Bool, sources: [CursorImportReviewSource],
         privacyContext: CursorImportReviewPrivacyContext) {
        self.sourceRoot = sourceRoot
        self.archiveRoot = archiveRoot
        self.ownerID = ownerID
        self.workspaceID = workspaceID
        self.projectID = projectID
        self.reviewedAssociation = reviewedAssociation
        self.sources = sources
        self.privacyContext = privacyContext
    }

    func withAssociationReviewed(_ reviewed: Bool) -> Self {
        Self(sourceRoot: sourceRoot, archiveRoot: archiveRoot, ownerID: ownerID,
             workspaceID: workspaceID, projectID: projectID, reviewedAssociation: reviewed,
             sources: sources, privacyContext: privacyContext)
    }

    func sameDraft(as other: Self) -> Bool {
        cursorReviewBytesEqual(sourceRoot, other.sourceRoot) &&
        cursorReviewBytesEqual(archiveRoot, other.archiveRoot) &&
        cursorReviewBytesEqual(ownerID, other.ownerID) &&
        cursorReviewBytesEqual(workspaceID, other.workspaceID) &&
        cursorReviewBytesEqual(projectID, other.projectID) &&
        sources == other.sources && privacyContext == other.privacyContext
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.sameDraft(as: rhs) && lhs.reviewedAssociation == rhs.reviewedAssociation
    }
}

struct CursorImportReviewRequest: Codable, Equatable, Sendable {
    let format: String
    let schemaVersion: Int
    let sourceRoot: String
    let archiveRoot: String
    let ownerID: String
    let workspaceID: String
    let projectID: String
    let reviewed: Bool
    let sources: [CursorImportReviewSource]

    enum CodingKeys: String, CodingKey {
        case format, reviewed, sources
        case schemaVersion = "schema_version"
        case sourceRoot = "source_root", archiveRoot = "archive_root"
        case ownerID = "owner_id", workspaceID = "workspace_id", projectID = "project_id"
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        cursorReviewBytesEqual(lhs.format, rhs.format) && lhs.schemaVersion == rhs.schemaVersion &&
        cursorReviewBytesEqual(lhs.sourceRoot, rhs.sourceRoot) &&
        cursorReviewBytesEqual(lhs.archiveRoot, rhs.archiveRoot) &&
        cursorReviewBytesEqual(lhs.ownerID, rhs.ownerID) &&
        cursorReviewBytesEqual(lhs.workspaceID, rhs.workspaceID) &&
        cursorReviewBytesEqual(lhs.projectID, rhs.projectID) &&
        lhs.reviewed == rhs.reviewed && lhs.sources == rhs.sources
    }
}

struct CursorImportReviewQualification: Codable, Equatable, Sendable {
    let chatSchema: String
    let ruleActivation: String
    enum CodingKeys: String, CodingKey {
        case chatSchema = "chat_schema", ruleActivation = "rule_activation"
    }
}

struct CursorImportReviewLoss: Codable, Equatable, Sendable {
    let field: String
    let grade: String
    let code: String
    let count: Int
}

struct CursorImportReviewItem: Codable, Equatable, Sendable {
    let index: Int
    let kind: String
    let archiveID: String
    let destination: String
    let contentSHA256: String
    let disposition: String
    let conflict: String?
    let losses: [CursorImportReviewLoss]
    enum CodingKeys: String, CodingKey {
        case index, kind, destination, disposition, conflict, losses
        case archiveID = "archive_id", contentSHA256 = "content_sha256"
    }
}

struct CursorImportReviewSummary: Codable, Equatable, Sendable {
    let items: Int
    let creates: Int
    let alreadyPresent: Int
    let duplicates: Int
    let conflicts: Int
    let sources: Int
    let sourceBytes: Int
    let losses: [CursorImportReviewLoss]
    enum CodingKeys: String, CodingKey {
        case items, creates, duplicates, conflicts, sources, losses
        case alreadyPresent = "already_present", sourceBytes = "source_bytes"
    }
}

struct CursorImportReviewPreview: Codable, Equatable, Sendable {
    let items: [CursorImportReviewItem]
    let summary: CursorImportReviewSummary
}

struct CursorImportReviewEnvelope: Codable, Equatable, Sendable {
    let format: String
    let schemaVersion: Int
    let mode: String
    let reviewDigest: String
    let qualification: CursorImportReviewQualification
    let preview: CursorImportReviewPreview
    enum CodingKeys: String, CodingKey {
        case format, mode, qualification, preview
        case schemaVersion = "schema_version", reviewDigest = "review_digest"
    }

    static func decode(_ data: Data, selection: CursorImportReviewSelection) throws -> Self {
        try CursorImportReviewAdmission.decode(data, selection: selection)
    }
}

/// Original submitted bytes and the captured local epoch are retained together.
/// The CLI does not echo a request/context digest: this is local association,
/// not authentication of a malicious executable or permission to Apply.
struct CursorImportReviewedPreview: Equatable, Sendable {
    let capturedSelection: CursorImportReviewSelection
    let request: CursorImportReviewRequest
    let requestBytes: Data
    let envelope: CursorImportReviewEnvelope
    var conflictBlocked: Bool { envelope.preview.summary.conflicts > 0 }
}

enum CursorImportReviewAdmissionError: Error, Equatable, Sendable { case invalid }

typealias CursorImportReviewRunner = @Sendable ([String], Data) async -> CursorImportReviewTransport.Result

@MainActor
final class CursorImportReviewModel: ObservableObject {
    @Published private(set) var selection = CursorImportReviewSelection.empty
    @Published private(set) var reviewedPreview: CursorImportReviewedPreview?
    @Published private(set) var loading = false
    @Published private(set) var error: String?
    let commandemPath: String
    var associationReviewed: Bool { selection.reviewedAssociation }

    static let requestLimit = 512 * 1024
    static let responseLimit = 2 * 1024 * 1024
    private static let invalidSelection = "Enter bounded absolute roots, opaque association labels and exact supported source files, then explicitly review their association. No preview was loaded."
    private static let disconnected = "A connected CLI is required. No preview was loaded."
    private static let previewFailure = "The read-only Cursor preview failed. Check the selected files and existing archive, or update the CLI. No import or setup was applied."
    private static let contractFailure = "The CLI returned an unsupported or inconsistent Cursor preview. No import or setup was applied."

    private let runner: CursorImportReviewRunner
    private var generation: UInt64 = 0
    private var pending: Task<CursorImportReviewTransport.Result, Never>?

    init(commandemPath: String, runner: CursorImportReviewRunner? = nil) {
        self.commandemPath = commandemPath
        self.runner = runner ?? { arguments, input in
            await CursorImportReviewTransport.capture(commandemPath: commandemPath,
                                                       arguments: arguments, input: input)
        }
    }

    /// This setter never grants acknowledgment, including a caller-supplied
    /// reviewedAssociation=true. Only the separate explicit review action can.
    func setSelection(_ draft: CursorImportReviewSelection) {
        guard !selection.sameDraft(as: draft) else { return }
        invalidate()
        selection = draft.withAssociationReviewed(false)
    }

    func setAssociationReviewed(_ reviewed: Bool) {
        guard selection.reviewedAssociation != reviewed else { return }
        invalidate()
        selection = selection.withAssociationReviewed(reviewed)
    }

    func preview() async {
        invalidate()
        let captured = selection
        let token = generation
        guard !commandemPath.isEmpty else { fail(Self.disconnected); return }
        guard !Task.isCancelled else { fail(Self.previewFailure); return }
        let request: CursorImportReviewRequest
        let input: Data
        do {
            request = try Self.makeRequest(for: captured)
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
            input = try encoder.encode(request)
            guard input.count <= Self.requestLimit else { throw CursorImportReviewAdmissionError.invalid }
        } catch { fail(Self.invalidSelection); return }
        loading = true
        let response = await execute(["import", "--preview-cursor", "-", "--json"], input: input)
        // Guard the epoch first: a stale caller must never clear a newer
        // invocation's pending handle, spinner, error or cached review.
        guard generation == token, selection == captured else { return }
        pending = nil
        loading = false
        guard !Task.isCancelled, response.ok, response.exitCode == 0, response.failure == nil else {
            fail(Self.previewFailure)
            return
        }
        do {
            let envelope = try Self.decodePreview(response.output, selection: captured)
            reviewedPreview = CursorImportReviewedPreview(capturedSelection: captured, request: request,
                                                          requestBytes: input, envelope: envelope)
        } catch { fail(Self.contractFailure) }
    }

    func cancel() { invalidate() }

    nonisolated static func makeRequest(for selection: CursorImportReviewSelection) throws -> CursorImportReviewRequest {
        try CursorImportReviewAdmission.request(selection)
    }

    nonisolated static func decodePreview(_ data: Data, selection: CursorImportReviewSelection) throws -> CursorImportReviewEnvelope {
        try CursorImportReviewEnvelope.decode(data, selection: selection)
    }

    private func execute(_ arguments: [String], input: Data) async -> CursorImportReviewTransport.Result {
        let runner = self.runner
        let task = Task { await runner(arguments, input) }
        pending = task
        return await withTaskCancellationHandler { await task.value } onCancel: { task.cancel() }
    }

    private func invalidate() {
        generation &+= 1
        pending?.cancel()
        pending = nil
        reviewedPreview = nil
        error = nil
        loading = false
    }

    private func fail(_ message: String) {
        reviewedPreview = nil
        error = message
        loading = false
    }
}

private func cursorReviewBytesEqual(_ lhs: String, _ rhs: String) -> Bool {
    lhs.utf8.elementsEqual(rhs.utf8)
}

private enum CursorImportReviewAdmission {
    static let invalid = CursorImportReviewAdmissionError.invalid
    private static let maxEntries = 256
    private static let maxSourceBytes = 8 * 1024 * 1024
    private static let responseLimit = 2 * 1024 * 1024
    private static let conversationFields: Set<String> = ["role", "order", "text", "timestamps", "source_ids", "attachments", "tool_history"]
    private static let ruleFields: Set<String> = ["text", "scope", "activation"]
    private static let lossGrades: Set<String> = ["partial", "missing", "unknown"]
    private static let lossCodes: Set<String> = ["not_exported", "unsupported", "truncated", "unmapped", "unverified"]

    static func request(_ selection: CursorImportReviewSelection) throws -> CursorImportReviewRequest {
        guard root(selection.sourceRoot), root(selection.archiveRoot),
              label(selection.ownerID), label(selection.workspaceID), label(selection.projectID),
              selection.reviewedAssociation, !selection.sources.isEmpty,
              selection.sources.count <= maxEntries else { throw invalid }
        var paths = Set<Data>()
        for source in selection.sources {
            guard source.kind == "project_rule" || source.kind == "chat_markdown",
                  sourcePath(source.path), sourceType(source), paths.insert(source.id).inserted else { throw invalid }
        }
        return CursorImportReviewRequest(format: "commandem.cursor-import-preview-request", schemaVersion: 1,
                                         sourceRoot: selection.sourceRoot, archiveRoot: selection.archiveRoot,
                                         ownerID: selection.ownerID, workspaceID: selection.workspaceID,
                                         projectID: selection.projectID, reviewed: true, sources: selection.sources)
    }

    static func decode(_ data: Data, selection: CursorImportReviewSelection) throws -> CursorImportReviewEnvelope {
        _ = try request(selection)
        guard !data.isEmpty, data.count <= responseLimit, String(data: data, encoding: .utf8) != nil else { throw invalid }
        var scanner = JSONScanner(bytes: Array(data))
        try scanner.value(depth: 0)
        scanner.whitespace()
        guard scanner.index == data.count else { throw invalid }
        try shape(JSONSerialization.jsonObject(with: data))
        let envelope = try JSONDecoder().decode(CursorImportReviewEnvelope.self, from: data)
        guard envelope.format == "commandem.cursor-import-preview", envelope.schemaVersion == 1,
              envelope.mode == "read_only", hash(envelope.reviewDigest),
              envelope.qualification.chatSchema == "unqualified_opaque_markdown",
              envelope.qualification.ruleActivation == "inactive" else { throw invalid }
        let expectedKinds = selection.sources.filter { $0.kind == "chat_markdown" }.map { _ in "conversation" } +
            selection.sources.filter { $0.kind == "project_rule" }.map { _ in "rule" }
        let items = envelope.preview.items
        let summary = envelope.preview.summary
        guard items.count == expectedKinds.count,
              summary.items == items.count, summary.sources == selection.sources.count,
              summary.sourceBytes >= summary.sources, summary.sourceBytes <= maxSourceBytes else { throw invalid }
        var categories: [String: Int] = [:]
        var aggregate: [LossKey: Int] = [:]
        var projectHash: String?
        for (index, item) in items.enumerated() {
            guard item.index == index, item.kind == expectedKinds[index], hash(item.archiveID),
                  hash(item.contentSHA256), let project = destination(item.destination, archiveID: item.archiveID),
                  ["create", "already_present", "duplicate", "conflict"].contains(item.disposition) else { throw invalid }
            if let projectHash, projectHash != project { throw invalid }
            projectHash = project
            if item.disposition == "conflict" {
                guard let conflict = item.conflict, ["foreign_destination", "identity_content"].contains(conflict) else { throw invalid }
            } else if item.conflict != nil { throw invalid }
            categories[item.disposition, default: 0] += 1
            let fields = item.kind == "conversation" ? conversationFields : ruleFields
            let losses = try lossCounts(item.losses, fields: fields, maximumCount: 1, maximumRows: fields.count * lossCodes.count)
            var fieldGrades: [String: String] = [:]
            for loss in item.losses {
                if let prior = fieldGrades[loss.field], prior != loss.grade { throw invalid }
                fieldGrades[loss.field] = loss.grade
            }
            for (key, count) in losses { aggregate[key, default: 0] += count }
        }
        guard summary.creates == categories["create", default: 0],
              summary.alreadyPresent == categories["already_present", default: 0],
              summary.duplicates == categories["duplicate", default: 0],
              summary.conflicts == categories["conflict", default: 0] else { throw invalid }
        // BuildPreview groups identical generated identities. Later payload
        // disagreement rewrites every alias to the same conflict; otherwise
        // only later identical entries may be labelled duplicate.
        for group in Dictionary(grouping: items, by: \.archiveID).values {
            guard let first = group.first,
                  group.allSatisfy({ $0.kind == first.kind && $0.destination == first.destination }) else { throw invalid }
            if first.disposition == "conflict" {
                guard group.allSatisfy({ $0.disposition == "conflict" && $0.conflict == first.conflict }),
                      first.conflict != "foreign_destination" || group.allSatisfy({ $0.contentSHA256 == first.contentSHA256 }) else {
                    throw invalid
                }
            } else {
                guard ["create", "already_present"].contains(first.disposition),
                      group.dropFirst().allSatisfy({ $0.disposition == "duplicate" && $0.contentSHA256 == first.contentSHA256 }) else {
                    throw invalid
                }
            }
        }
        let summaryLosses = try lossCounts(summary.losses, fields: conversationFields.union(ruleFields),
                                          maximumCount: items.count, maximumRows: 135)
        guard summaryLosses == aggregate else { throw invalid }
        return envelope
    }

    private struct LossKey: Hashable { let field: String; let grade: String; let code: String }

    private static func lossCounts(_ losses: [CursorImportReviewLoss], fields: Set<String>,
                                   maximumCount: Int, maximumRows: Int) throws -> [LossKey: Int] {
        guard losses.count <= maximumRows else { throw invalid }
        var values: [LossKey: Int] = [:]
        for loss in losses {
            guard fields.contains(loss.field), lossGrades.contains(loss.grade), lossCodes.contains(loss.code),
                  loss.count > 0, loss.count <= maximumCount else { throw invalid }
            let key = LossKey(field: loss.field, grade: loss.grade, code: loss.code)
            guard values.updateValue(loss.count, forKey: key) == nil else { throw invalid }
        }
        return values
    }

    private static func hash(_ value: String) -> Bool {
        value.utf8.count == 64 && value.utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
    }

    private static func root(_ value: String) -> Bool {
        let bytes = Array(value.utf8)
        guard !bytes.isEmpty, bytes.count <= 4096, bytes.first == 47,
              !bytes.contains(where: { [0, 10, 13, 92].contains($0) }), !knownCredential(value) else { return false }
        if bytes == [47] { return true }
        let parts = bytes.split(separator: 47, omittingEmptySubsequences: false)
        return parts.dropFirst().allSatisfy { !$0.isEmpty && !component($0, is: ".") && !component($0, is: "..") }
    }

    private static func label(_ value: String) -> Bool {
        let bytes = Array(value.utf8)
        guard !bytes.isEmpty, bytes.count <= 256, let first = bytes.first, alphanumeric(first), !knownCredential(value) else { return false }
        return bytes.allSatisfy { alphanumeric($0) || [46, 95, 58, 45].contains($0) }
    }

    private static func alphanumeric(_ value: UInt8) -> Bool {
        (48...57).contains(value) || (65...90).contains(value) || (97...122).contains(value)
    }

    private static func sourcePath(_ value: String) -> Bool {
        let bytes = Array(value.utf8)
        guard !bytes.isEmpty, bytes.count <= 1024, bytes.first != 47,
              !bytes.contains(where: { [0, 10, 13, 92, 58, 42, 63, 91, 93, 123, 125].contains($0) }),
              !value.unicodeScalars.contains(where: { $0.properties.generalCategory == .control }),
              !knownCredential(value) else { return false }
        let parts = bytes.split(separator: 47, omittingEmptySubsequences: false)
        return parts.count <= 32 && parts.allSatisfy { !$0.isEmpty && !component($0, is: ".") && !component($0, is: "..") }
    }

    private static func sourceType(_ source: CursorImportReviewSource) -> Bool {
        let bytes = Array(source.path.utf8)
        if source.kind == "chat_markdown" { return bytes.suffix(3).elementsEqual(".md".utf8) }
        guard bytes.suffix(4).elementsEqual(".mdc".utf8) else { return false }
        let parts = bytes.split(separator: 47, omittingEmptySubsequences: false)
        var roots = 0
        for index in 0..<max(0, parts.count - 1) {
            if component(parts[index], is: ".cursor") && component(parts[index + 1], is: "rules") {
                guard index + 2 < parts.count else { return false }
                roots += 1
            }
        }
        return roots == 1
    }

    private static func component(_ value: ArraySlice<UInt8>, is expected: String) -> Bool {
        value.elementsEqual(expected.utf8)
    }

    private static func destination(_ value: String, archiveID: String) -> String? {
        let parts = value.utf8.split(separator: 47, omittingEmptySubsequences: false).map { String(decoding: $0, as: UTF8.self) }
        guard parts.count == 5, parts[0] == "imports", parts[1] == "external-archive", parts[2] == "v1",
              hash(parts[3]), cursorReviewBytesEqual(parts[4], archiveID + ".json") else { return nil }
        return parts[3]
    }

    /// Mirror the accepted Go known-shape credential guard without the display
    /// redactor's environment opt-out. This is not an exhaustive secret detector.
    private static func knownCredential(_ value: String) -> Bool {
        let patterns = [
            #"(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----"#,
            #"(?<![A-Za-z0-9_])(?:AKIA|ASIA|AGPA|AIDA|AROA|ANPA)[0-9A-Z]{16}(?![A-Za-z0-9_])"#,
            #"(?<![A-Za-z0-9_])(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36}(?![A-Za-z0-9_])"#,
            #"(?<![A-Za-z0-9_])github_pat_[A-Za-z0-9_]{60,}"#,
            #"(?<![A-Za-z0-9_])sk-ant-[A-Za-z0-9_-]{20,}"#,
            #"(?<![A-Za-z0-9_])sk-(?:proj-)?[A-Za-z0-9_-]{20,}"#,
            #"(?<![A-Za-z0-9_])AIza[0-9A-Za-z_-]{35}(?![A-Za-z0-9_])"#,
            #"(?<![A-Za-z0-9_])xox[baprs]-[A-Za-z0-9-]{10,}"#,
            #"(?<![A-Za-z0-9_])(?:sk|rk)_live_[A-Za-z0-9]{20,}(?![A-Za-z0-9_])"#,
            #"(?<![A-Za-z0-9_])eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}"#,
            #"(?i)(bearer\s+)[A-Za-z0-9._~+/=-]{16,}"#,
            #"(?i)((?:api[_-]?key|secret|token|password|passwd|pwd|access[_-]?key|auth[_-]?token|client[_-]?secret)["']?\s*[:=]\s*["']?)([^\s"'`]{8,})"#,
        ]
        return patterns.contains { value.range(of: $0, options: .regularExpression) != nil }
    }

    private static func object(_ value: Any?) throws -> [String: Any] {
        guard let object = value as? [String: Any] else { throw invalid }
        return object
    }

    private static func members(_ object: [String: Any], required: Set<String>, optional: Set<String> = []) throws {
        let keys = Set(object.keys)
        guard required.isSubset(of: keys), keys.isSubset(of: required.union(optional)) else { throw invalid }
    }

    private static func shape(_ value: Any) throws {
        let root = try object(value)
        try members(root, required: ["format", "schema_version", "mode", "review_digest", "qualification", "preview"])
        let qualification = try object(root["qualification"])
        try members(qualification, required: ["chat_schema", "rule_activation"])
        let preview = try object(root["preview"])
        try members(preview, required: ["items", "summary"])
        guard let items = preview["items"] as? [Any], !items.isEmpty, items.count <= maxEntries else { throw invalid }
        for value in items {
            let item = try object(value)
            try members(item, required: ["index", "kind", "archive_id", "destination", "content_sha256", "disposition", "losses"], optional: ["conflict"])
            if let conflict = item["conflict"], !(conflict is String) { throw invalid }
            try lossShape(item["losses"], maximumRows: 35)
        }
        let summary = try object(preview["summary"])
        try members(summary, required: ["items", "creates", "already_present", "duplicates", "conflicts", "sources", "source_bytes", "losses"])
        try lossShape(summary["losses"], maximumRows: 135)
    }

    private static func lossShape(_ value: Any?, maximumRows: Int) throws {
        guard let losses = value as? [Any], losses.count <= maximumRows else { throw invalid }
        for loss in losses { try members(object(loss), required: ["field", "grade", "code", "count"]) }
    }

    /// Foundation otherwise collapses duplicate keys. This bounded pre-scan
    /// refuses them before typed decoding and admits only integer number tokens.
    private struct JSONScanner {
        let bytes: [UInt8]
        var index = 0

        mutating func whitespace() {
            while index < bytes.count && [9, 10, 13, 32].contains(bytes[index]) { index += 1 }
        }

        mutating func value(depth: Int) throws {
            guard depth <= 64 else { throw CursorImportReviewAdmissionError.invalid }
            whitespace()
            guard index < bytes.count else { throw CursorImportReviewAdmissionError.invalid }
            switch bytes[index] {
            case 123, 91:
                let isObject = bytes[index] == 123
                let end: UInt8 = isObject ? 125 : 93
                index += 1
                whitespace()
                var keys = Set<Data>()
                if index < bytes.count && bytes[index] == end { index += 1; return }
                while true {
                    if isObject {
                        let key = try string()
                        guard keys.insert(Data(key.utf8)).inserted else { throw CursorImportReviewAdmissionError.invalid }
                        whitespace()
                        guard index < bytes.count && bytes[index] == 58 else { throw CursorImportReviewAdmissionError.invalid }
                        index += 1
                    }
                    try value(depth: depth + 1)
                    whitespace()
                    guard index < bytes.count else { throw CursorImportReviewAdmissionError.invalid }
                    if bytes[index] == end { index += 1; return }
                    guard bytes[index] == 44 else { throw CursorImportReviewAdmissionError.invalid }
                    index += 1
                    whitespace()
                }
            case 34: _ = try string()
            default:
                let start = index
                while index < bytes.count && ![9, 10, 13, 32, 44, 93, 125].contains(bytes[index]) { index += 1 }
                let token = bytes[start..<index]
                guard !token.isEmpty else { throw CursorImportReviewAdmissionError.invalid }
                if token.elementsEqual("true".utf8) || token.elementsEqual("false".utf8) || token.elementsEqual("null".utf8) { return }
                var digits = token
                if digits.first == 45 { digits = digits.dropFirst() }
                guard !digits.isEmpty, digits.allSatisfy({ (48...57).contains($0) }),
                      digits.count == 1 || digits.first != 48 else { throw CursorImportReviewAdmissionError.invalid }
            }
        }

        mutating func string() throws -> String {
            guard index < bytes.count && bytes[index] == 34 else { throw CursorImportReviewAdmissionError.invalid }
            let start = index
            index += 1
            while index < bytes.count {
                if bytes[index] == 34 {
                    index += 1
                    return try JSONDecoder().decode(String.self, from: Data(bytes[start..<index]))
                }
                if bytes[index] == 92 { index += 1 }
                index += 1
            }
            throw CursorImportReviewAdmissionError.invalid
        }
    }
}
