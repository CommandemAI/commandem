import Combine
import Foundation

/// Exact native identity. DisplayPath is captured presentation, never a selector.
struct NativeNoteTarget {
    let kind: String
    let projectID: String
    let objectID: String
    var displayPath: String? = nil

    func sameIdentity(as other: Self) -> Bool {
        zip([kind, projectID, objectID], [other.kind, other.projectID, other.objectID])
            .allSatisfy { nativeNoteBytesEqual($0, $1) }
    }
}

struct NativeNoteRow: Identifiable {
    var id: Data { Data(noteID.utf8) }
    let noteID: String
    let target: NativeNoteTarget
    let currentRevision: String
    let title: String
    let visibility: String
    let tombstone: Bool
}

enum NativeNoteReaderError: Error { case invalidContract }

enum NativeNoteReaderRequest {
    static let inventoryArguments = ["sync", "collaboration", "--inspect-native-note-inventory", "-", "--json"]
    static let captureArguments = ["sync", "collaboration", "--inspect-native-source", "-", "--json"]

    static func inventory(project: String, privacy: PrivacyMode) throws -> String {
        guard nativeNoteNonblank(project), privacy != .incognito else { throw NativeNoteReaderError.invalidContract }
        struct Request: Encodable {
            let schema_version = 1
            let project_id: String
            let privacy_mode: String
        }
        return try encode(Request(project_id: project, privacy_mode: privacy.rawValue))
    }

    static func capture(row: NativeNoteRow, privacy: PrivacyMode) throws -> String {
        try nativeNoteValidate(row)
        guard privacy != .incognito else { throw NativeNoteReaderError.invalidContract }
        struct Target: Encodable {
            let kind: String
            let project_id: String
            let object_id: String
        }
        struct Request: Encodable {
            let schema_version = 1
            let artifact_kind = "note"
            let artifact_id: String
            let target: Target
            let expected_revision: String
            let privacy_mode: String
        }
        return try encode(Request(artifact_id: row.noteID,
            target: Target(kind: row.target.kind, project_id: row.target.projectID, object_id: row.target.objectID),
            expected_revision: row.currentRevision, privacy_mode: privacy.rawValue))
    }

    private static func encode<T: Encodable>(_ value: T) throws -> String {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return String(decoding: try encoder.encode(value), as: UTF8.self)
    }
}

/// These caps apply after CommandemExec's existing UTF-8 repair/outer trimming.
/// Refusal is whole-result, not a partial inventory or a transport memory bound.
struct NativeNoteInventory {
    static let responseByteLimit = 1024 * 1024 + 4096
    static let maximumRows = 256
    let rows: [NativeNoteRow]
    let stateDigest: String
    let project: String

    init(response: String, project: String) throws {
        guard nativeNoteNonblank(project) else { throw NativeNoteReaderError.invalidContract }
        let document = try SavedDeliveryJSON(response, limit: Self.responseByteLimit)
        let payload = try nativeNotePayload(document.root, named: "native_note_inventory")
        try payload.members(["schema_version", "native_schema_version", "project_id", "state_digest", "notes"])
        try payload.version(); try payload.integer("native_schema_version", equals: 2)
        try payload.match("project_id", project)
        let nodes = try payload.array("notes")
        guard nodes.count <= Self.maximumRows else { throw NativeNoteReaderError.invalidContract }
        var rows: [NativeNoteRow] = [], seen = Set<Data>()
        for node in nodes {
            try node.members(["id", "target", "current_revision", "title", "visibility", "tombstone"])
            let row = NativeNoteRow(noteID: try nativeNoteIdentity(node, "id"),
                target: try nativeNoteTarget(node.field("target"), displayPath: false),
                currentRevision: try nativeNoteIdentity(node, "current_revision"),
                title: try node.string("title"), visibility: try node.string("visibility"),
                tombstone: try node.bool("tombstone"))
            try nativeNoteValidate(row)
            guard nativeNoteBytesEqual(row.target.projectID, project), seen.insert(row.id).inserted else {
                throw NativeNoteReaderError.invalidContract
            }
            rows.append(row)
        }
        self.rows = rows
        self.stateDigest = try payload.proof("state_digest")
        self.project = project
    }
}

/// A point-in-time CLI projection. Proof validation checks shape only; neither
/// digest authenticates the Source or grants future currency/outbound approval.
struct NativeNoteCapture {
    static let responseByteLimit = 12 * 1024 * 1024
    let noteID: String
    let title: String
    let body: String
    let visibility: String
    let tombstone: Bool
    let revision: String
    let sourceDigest: String
    let stateDigest: String
    let target: NativeNoteTarget
    let pages: [String]
    /// Retain all typed metadata and exact strings, including omitted fields.
    let source: SavedDeliveryJSON.Node

    init(response: String, expected: NativeNoteRow) throws {
        try nativeNoteValidate(expected)
        let document = try SavedDeliveryJSON(response, limit: Self.responseByteLimit)
        let capture = try nativeNotePayload(document.root, named: "native_source_capture")
        try capture.members(["schema_version", "native_schema_version", "source", "source_digest", "state_digest"])
        try capture.version(); try capture.integer("native_schema_version", equals: 2)
        let source = try capture.field("source")
        try source.members(["kind", "id", "target", "revision", "body", "visibility", "provenance"],
            optional: ["title", "parent_id", "mentions", "attachments", "reactions", "resolved", "tombstone"])
        try source.match("kind", "note"); try source.match("id", expected.noteID)
        try source.match("revision", expected.currentRevision)
        try source.oneOf("visibility", ["private", "project", "shared"])
        try source.optionalString("title"); try source.optionalString("parent_id", equals: "")
        try source.optionalBoolean("resolved", equals: false); try source.optionalBoolean("tombstone")
        guard try source.optionalArray("reactions").isEmpty else { throw NativeNoteReaderError.invalidContract }
        let target = try nativeNoteTarget(source.field("target"), displayPath: true)
        guard target.sameIdentity(as: expected.target) else { throw NativeNoteReaderError.invalidContract }
        try nativeNoteProvenance(source.field("provenance"))
        for mention in try source.optionalArray("mentions") {
            try mention.members(["id", "author"], optional: ["label"])
            _ = try nativeNoteIdentity(mention, "id"); try mention.optionalString("label")
            try nativeNoteAuthor(mention.field("author"))
        }
        for attachment in try source.optionalArray("attachments") {
            try attachment.members(["id", "name", "digest"], optional: ["media_type", "size_bytes"])
            for key in ["id", "name", "digest"] { _ = try nativeNoteIdentity(attachment, key) }
            try attachment.optionalString("media_type")
            if let size = attachment.optional("size_bytes") {
                guard try size.int64() >= 0 else { throw NativeNoteReaderError.invalidContract }
            }
        }
        let sourceDigest = try capture.proof("source_digest")
        let stateDigest = try capture.proof("state_digest")
        self.noteID = expected.noteID
        self.title = try source.optional("title")?.text() ?? ""
        self.body = try source.string("body")
        self.visibility = try source.string("visibility")
        self.tombstone = source.optional("tombstone") == nil ? false : try source.bool("tombstone")
        self.revision = expected.currentRevision
        self.sourceDigest = sourceDigest
        self.stateDigest = stateDigest
        self.target = target
        self.source = source
        self.pages = NativeNoteReaderDocument.pages(NativeNoteReaderDocument.raw(
            source: source, sourceDigest: sourceDigest, stateDigest: stateDigest))
    }
}

enum NativeNoteReaderDocument {
    static let pageByteLimit = 32768
    static let disclosure = "Read-only captured Note. This is a point-in-time CLI projection, not live currentness or delivery approval."

    static func raw(source: SavedDeliveryJSON.Node, sourceDigest: String, stateDigest: String) -> String {
        var lines = [disclosure]
        for (label, key) in [("Note", "id"), ("Target", "target"), ("Title", "title"),
                             ("Visibility", "visibility"), ("Tombstone", "tombstone"), ("Revision", "revision")] {
            let absent = key == "tombstone" ? "false (omitted)" : "(omitted)"
            lines.append("\(label): \(source.optional(key)?.display() ?? absent)")
        }
        lines.append("Source proof (shape checked, not authentication): \(sourceDigest)")
        lines.append("State proof (one file read, not currentness): \(stateDigest)")
        for (label, key) in [("Provenance", "provenance"), ("Mentions", "mentions"), ("Attachments", "attachments")] {
            if let value = source.optional(key) { lines.append("\(label): \(value.display())") }
        }
        lines.append("Note creator, revision author and timestamps: absent from this Source. Mention authors above are returned metadata.")
        let body = (try? source.string("body")) ?? ""
        lines.append(body.isEmpty ? "Body: (empty)" : "Body:\n" + body)
        return lines.joined(separator: "\n")
    }

    /// Quote metadata first, then escape the entire ordered document. An escaped
    /// scalar is one indivisible page unit, including directional controls.
    static func pages(_ rawDocument: String) -> [String] {
        var pages: [String] = [], page = "", bytes = 0
        page.reserveCapacity(pageByteLimit)
        for scalar in rawDocument.unicodeScalars {
            let unit = escapedScalar(scalar)
            let count = unit.utf8.count
            if bytes + count > pageByteLimit {
                pages.append(page); page = ""; page.reserveCapacity(pageByteLimit); bytes = 0
            }
            page += unit; bytes += count
        }
        if !page.isEmpty || pages.isEmpty { pages.append(page) }
        return pages
    }

    static func escaped(_ document: String) -> String {
        document.unicodeScalars.map(escapedScalar).joined()
    }

    private static func escapedScalar(_ scalar: Unicode.Scalar) -> String {
        switch scalar.value {
        case 10: return "\n"
        case 9: return "\\t"
        case 13: return "\\r"
        default:
            if CharacterSet.controlCharacters.contains(scalar) { return "\\u{\(String(scalar.value, radix: 16))}" }
            return String(scalar)
        }
    }
}

enum NativeNoteReaderPhase: Equatable { case idle, inventory, capture }

/// Publication tickets and physical read leases have separate owners. Retiring
/// a ticket clears private values, but does not pretend a subprocess stopped.
@MainActor
final class NativeNoteReaderModel: ObservableObject {
    @Published private(set) var project: String
    @Published private(set) var inventory: NativeNoteInventory?
    @Published private(set) var selectedRowID: Data?
    @Published private(set) var capture: NativeNoteCapture?
    @Published private(set) var busy = false
    @Published private(set) var error: String?
    @Published private(set) var privacyMode: PrivacyMode
    @Published private(set) var phase: NativeNoteReaderPhase = .idle

    private var commandemPath: String?
    private let runner: LocalCommentSyncRunner?
    private let privacy: (@MainActor () -> PrivacyMode)?
    private var generation = UUID()
    private var publicationTicket: UUID?
    private var readLease: UUID?
    private var closed = false

    private struct Ticket {
        let id: UUID
        let generation: UUID
        let project: Data
        let path: Data
        let privacy: PrivacyMode
    }

    init(project: String, commandemPath: String?, runner: LocalCommentSyncRunner? = nil,
         privacy: (@MainActor () -> PrivacyMode)? = nil) {
        self.project = project; self.commandemPath = commandemPath
        self.runner = runner; self.privacy = privacy
        self.privacyMode = privacy?() ?? PrivacyModePrefs.effective(project: project)
    }

    @discardableResult
    func refresh() -> Task<Void, Never>? {
        guard !closed else { return nil }
        synchronizePrivacy()
        retire(clearInventory: true)
        guard available(), readLease == nil else { return nil }
        let input: String
        do { input = try NativeNoteReaderRequest.inventory(project: project, privacy: privacyMode) }
        catch { self.error = "Stored Notes are unavailable because the project identity is incomplete."; return nil }
        return read(arguments: NativeNoteReaderRequest.inventoryArguments, input: input, phase: .inventory, row: nil)
    }

    @discardableResult
    func select(rowKey: Data?) -> Task<Void, Never>? {
        guard !closed else { return nil }
        synchronizePrivacy()
        retire(clearInventory: false)
        guard available() else { return nil }
        guard let rowKey else { return nil }
        guard let row = inventory?.rows.first(where: { $0.id == rowKey }) else {
            error = "This stored Note is unavailable. Refresh the inventory and select an exact row."
            return nil
        }
        selectedRowID = rowKey
        guard readLease == nil else { return nil }
        let input: String
        do { input = try NativeNoteReaderRequest.capture(row: row, privacy: privacyMode) }
        catch { self.error = "The stored Note selector is incomplete. Refresh the inventory."; return nil }
        return read(arguments: NativeNoteReaderRequest.captureArguments, input: input, phase: .capture, row: row)
    }

    func updateCommandemPath(_ path: String?) {
        guard !closed, !nativeNoteOptionalBytesEqual(commandemPath, path) else { return }
        commandemPath = path
        retire(clearInventory: true)
    }

    func updateProjectContext(_ project: String) {
        guard !closed, !nativeNoteBytesEqual(self.project, project) else { return }
        self.project = project
        retire(clearInventory: true)
        synchronizePrivacy()
    }

    func privacyChanged() {
        guard !closed else { return }
        synchronizePrivacy()
    }

    func close() {
        guard !closed else { return }
        closed = true
        retire(clearInventory: true)
    }

    private func effectivePrivacy() -> PrivacyMode { privacy?() ?? PrivacyModePrefs.effective(project: project) }

    private func synchronizePrivacy() {
        let mode = effectivePrivacy()
        guard mode != privacyMode else { return }
        privacyMode = mode
        retire(clearInventory: true)
        if mode == .incognito { error = Self.incognitoMessage }
    }

    private static let incognitoMessage = "Incognito refuses reading persistent stored Notes."

    private func available() -> Bool {
        guard privacyMode != .incognito else { error = Self.incognitoMessage; return false }
        guard let commandemPath, nativeNoteNonblank(commandemPath) else {
            error = "Stored Notes are unavailable because the connected CLI path is missing."
            return false
        }
        return true
    }

    private func retire(clearInventory: Bool) {
        generation = UUID(); publicationTicket = nil
        selectedRowID = nil; capture = nil; error = nil
        if clearInventory { inventory = nil }
        // A retired request is no longer a current loading presentation. Its
        // physical lease/busy state remains owned until the await returns.
        phase = .idle
    }

    private func current(_ ticket: Ticket) -> Bool {
        !closed && !Task.isCancelled && publicationTicket == ticket.id && generation == ticket.generation &&
            Data(project.utf8) == ticket.project && commandemPath.map { Data($0.utf8) } == ticket.path &&
            privacyMode == ticket.privacy && effectivePrivacy() == ticket.privacy
    }

    private func read(arguments: [String], input: String, phase: NativeNoteReaderPhase,
                      row: NativeNoteRow?) -> Task<Void, Never>? {
        guard readLease == nil, let path = commandemPath else { return nil }
        let lease = UUID()
        let ticket = Ticket(id: UUID(), generation: generation, project: Data(project.utf8),
                            path: Data(path.utf8), privacy: privacyMode)
        let capturedProject = project
        readLease = lease; publicationTicket = ticket.id; busy = true; self.phase = phase
        return Task { [self] in
            defer { release(lease) }
            synchronizePrivacy()
            guard current(ticket) else { return }
            let result: CommandemExec.Result
            if let runner { result = await runner(arguments, input) }
            else { result = await CommandemExec.capture(commandemPath: path, arguments, stdin: input, timeout: 30) }
            synchronizePrivacy()
            guard current(ticket) else { return }
            guard result.ok else {
                error = row == nil ? "Stored Notes could not be read. Check the connected CLI and Refresh."
                    : "The stored Note could not be captured. Its revision may be stale. Refresh the inventory."
                return
            }
            do {
                if let row { capture = try NativeNoteCapture(response: result.output, expected: row) }
                else { inventory = try NativeNoteInventory(response: result.output, project: capturedProject) }
            } catch {
                self.error = row == nil ? "The stored Note inventory is unsupported or incomplete. Update the CLI and Refresh."
                    : "The captured Note is unsupported or does not match the selected revision. Refresh the inventory."
            }
        }
    }

    private func release(_ owner: UUID) {
        guard readLease == owner else { return }
        readLease = nil; busy = false; phase = .idle
    }
}

private func nativeNotePayload(_ root: SavedDeliveryJSON.Node, named key: String) throws -> SavedDeliveryJSON.Node {
    try root.members(["schema_version", "action", "collaboration_sync", key])
    try root.version(); try root.match("action", "preview"); try root.null("collaboration_sync")
    return try root.field(key)
}

private func nativeNoteTarget(_ node: SavedDeliveryJSON.Node, displayPath: Bool) throws -> NativeNoteTarget {
    try node.members(["kind", "project_id", "object_id"], optional: displayPath ? ["display_path"] : [])
    try node.oneOf("kind", ["project", "campaign", "mission"])
    if displayPath { try node.optionalString("display_path") }
    return NativeNoteTarget(kind: try node.string("kind"), projectID: try nativeNoteIdentity(node, "project_id"),
        objectID: try nativeNoteIdentity(node, "object_id"), displayPath: try node.optional("display_path")?.text())
}

private func nativeNoteValidate(_ row: NativeNoteRow) throws {
    guard [row.noteID, row.currentRevision, row.target.projectID, row.target.objectID].allSatisfy(nativeNoteNonblank),
          ["project", "campaign", "mission"].contains(where: { nativeNoteBytesEqual($0, row.target.kind) }),
          ["private", "project", "shared"].contains(where: { nativeNoteBytesEqual($0, row.visibility) }) else {
        throw NativeNoteReaderError.invalidContract
    }
}

private func nativeNoteIdentity(_ node: SavedDeliveryJSON.Node, _ key: String) throws -> String {
    let value = try node.string(key)
    guard nativeNoteNonblank(value) else { throw NativeNoteReaderError.invalidContract }
    return value
}

/// Go strings.TrimSpace uses Unicode White_Space, not Swift canonical equality
/// or a delivery-specific length/control filter. Never trim the selected value.
private func nativeNoteNonblank(_ value: String) -> Bool {
    value.unicodeScalars.contains { scalar in
        switch scalar.value {
        case 9...13, 32, 0x85, 0xa0, 0x1680, 0x2000...0x200a, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000: return false
        default: return true
        }
    }
}

private func nativeNoteBytesEqual(_ lhs: String, _ rhs: String) -> Bool { lhs.utf8.elementsEqual(rhs.utf8) }
private func nativeNoteOptionalBytesEqual(_ lhs: String?, _ rhs: String?) -> Bool {
    switch (lhs, rhs) {
    case (nil, nil): return true
    case let (left?, right?): return nativeNoteBytesEqual(left, right)
    default: return false
    }
}

private func nativeNoteProvenance(_ node: SavedDeliveryJSON.Node) throws {
    try node.members(["origin"], optional: ["provider", "account", "remote_id"])
    try node.oneOf("origin", ["local", "legacy", "provider"])
    for key in ["provider", "account", "remote_id"] { try node.optionalString(key) }
    if nativeNoteBytesEqual(try node.string("origin"), "provider") {
        for key in ["provider", "account", "remote_id"] { _ = try nativeNoteIdentity(node, key) }
    }
}

private func nativeNoteAuthor(_ node: SavedDeliveryJSON.Node) throws {
    try node.members(["kind", "id"], optional: ["display_name", "provider", "account"])
    try node.oneOf("kind", ["human", "agent", "provider_user", "unknown"])
    _ = try nativeNoteIdentity(node, "id")
    for key in ["display_name", "provider", "account"] { try node.optionalString(key) }
    if nativeNoteBytesEqual(try node.string("kind"), "provider_user") {
        for key in ["provider", "account"] { _ = try nativeNoteIdentity(node, key) }
    }
}
