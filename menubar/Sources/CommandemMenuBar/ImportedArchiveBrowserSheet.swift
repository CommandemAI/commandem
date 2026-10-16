import AppKit
import SwiftUI

// External content is one inert document, not a native transcript or composed
// list of messages. Display bounds are independent of stored fidelity/losses.
struct ImportedArchiveBrowserDocument {
    static let byteLimit = 64 * 1024
    let text: NSAttributedString
    let bounded: Bool

    init(_ item: ImportedArchiveItemRead) {
        let output = NSMutableAttributedString()
        var bytes = 0
        var clipped = false
        func append(_ value: String, heading: Bool = false) {
            guard bytes < Self.byteLimit else { clipped = true; return }
            var portion = ""
            for scalar in value.unicodeScalars {
                let fragment: String
                switch scalar.value {
                case 0..<9, 11..<32, 127, 0x202A...0x202E, 0x2066...0x2069:
                    fragment = "\\u{\(String(scalar.value, radix: 16))}"
                default: fragment = String(scalar)
                }
                guard bytes + fragment.utf8.count <= Self.byteLimit else { clipped = true; break }
                portion += fragment
                bytes += fragment.utf8.count
            }
            output.append(NSAttributedString(string: portion, attributes: [
                .font: heading ? NSFont.systemFont(ofSize: 13, weight: .semibold)
                    : NSFont.monospacedSystemFont(ofSize: 12, weight: .regular),
                .foregroundColor: NSColor.labelColor,
            ]))
        }
        func field(_ label: String, _ value: String?) {
            let value = value.flatMap { $0.isEmpty ? nil : $0 } ?? "Unknown (not recorded)"
            let escaped = CollaborationOperationEvidence.escaped(value, limit: 512)
            clipped = clipped || escaped.1
            append("\(label): \(escaped.0)\(escaped.1 ? "… [display bounded]" : "")\n")
        }
        func source(_ value: ImportedArchiveSource) {
            field("Declared source", value.path)
            field("Original ID", value.originalID)
            field("Declared source hash", value.sha256)
            field("Declared source bytes", String(value.bytes))
        }
        func fidelity(_ values: [ImportedArchiveFidelity]) {
            append("\nDeclared fidelity and losses\n", heading: true)
            for value in values {
                field(value.field, value.grade)
                for loss in value.losses { field("Loss", loss) }
            }
        }
        let record = item.record
        append("Imported external archive\n", heading: true)
        field("Selected operation", item.operationID)
        field("Creating operation", item.ownershipOperationID)
        field("Archive ID", record.id)
        field("Declared platform", record.origin.platform)
        field("Declared source owner", record.origin.ownerID)
        field("Declared workspace", record.origin.workspaceID)
        field("Parser", record.parser.id)
        field("Parser version", record.parser.version)
        if let conversation = record.conversation {
            field("Title", conversation.title)
            field("Representation", conversation.representation)
            source(conversation.source)
            fidelity(conversation.fidelity)
            append("\nExternal content (not a native session)\n", heading: true)
            if conversation.representation == "document" {
                append(conversation.document ?? "")
            } else {
                for turn in conversation.turns ?? [] {
                    append("\nDeclared turn\n", heading: true)
                    field("Role", turn.role)
                    field("Timestamp", turn.timestamp)
                    field("Source turn ID", turn.sourceID)
                    append(turn.text + "\n")
                    for attachment in turn.attachments ?? [] {
                        field("Attachment label", attachment.label)
                        field("Inert attachment reference", attachment.reference)
                    }
                }
            }
        } else if let rule = record.rule {
            source(rule.source)
            field("Rule activation", "Inactive; reading does not enable this rule")
            field("Declared source activation", rule.sourceActivation)
            field("Declared scope", rule.scope.kind)
            field("Scope path", rule.scope.path)
            for glob in rule.scope.globs ?? [] { field("Scope glob", glob) }
            fidelity(rule.fidelity)
            append("\nInactive external rule content\n", heading: true)
            append(rule.content)
        }
        text = output
        bounded = clipped
    }
}

// Synthetic snapshot data admitted by the real wire decoder; no process or
// owner archive is touched when this fixture is constructed.
enum ImportedArchiveBrowserFixture {
    static func document() -> (ImportedArchiveInspection, ImportedArchiveItemRead)? {
        let operation = String(repeating: "a", count: 64)
        let archive = String(repeating: "b", count: 64)
        let inspection: [String: Any] = [
            "format": "commandem.archive-operation-inspection", "schema_version": 1,
            "mode": "read_only", "inspection": [
                "operation_id": operation, "completion_recorded": true,
                "items": [["index": 0, "archive_id": archive, "disposition": "create",
                           "state": "owned_matching", "ownership_operation_id": operation]],
            ],
        ]
        let record: [String: Any] = [
            "format": "commandem.external-archive", "schema_version": 1,
            "owner": "commandem.platformimport.v1", "id": archive,
            "origin": ["platform": "cursor", "owner_id": "selected-source", "workspace_id": "export-workspace"],
            "parser": ["id": "cursor-selected-markdown", "version": "1"],
            "kind": "conversation", "conversation": [
                "id": archive, "kind": "external_archive", "title": "Example imported document",
                "source": ["path": "exports/example.md", "sha256": String(repeating: "c", count: 64),
                           "bytes": 80, "original_id": "export-example"],
                "representation": "document",
                "document": "# Imported Markdown\n\nThis is source-labelled external content, not a native conversation.\n\nNo role, timestamp or tool execution is invented.\nAttachment references are not fetched.",
                "fidelity": [
                    ["field": "text", "grade": "preserved", "losses": []],
                    ["field": "role", "grade": "unknown", "losses": ["unverified"]],
                    ["field": "order", "grade": "unknown", "losses": ["unverified"]],
                    ["field": "timestamps", "grade": "missing", "losses": ["not_exported"]],
                    ["field": "source_ids", "grade": "unknown", "losses": ["unverified"]],
                    ["field": "attachments", "grade": "missing", "losses": ["not_exported"]],
                    ["field": "tool_history", "grade": "unknown", "losses": ["unverified"]],
                ],
            ],
        ]
        let read: [String: Any] = [
            "format": "commandem.external-archive-read", "schema_version": 1,
            "mode": "read_only", "item": ["operation_id": operation, "index": 0,
                                              "ownership_operation_id": operation, "record": record],
        ]
        guard let inspectData = try? JSONSerialization.data(withJSONObject: inspection),
              let readData = try? JSONSerialization.data(withJSONObject: read),
              let inspected = try? ImportedArchiveInspection.decode(inspectData, operationID: operation),
              let item = try? ImportedArchiveItemRead.decode(readData, operationID: operation,
                index: 0, archiveID: archive, ownershipOperationID: operation) else { return nil }
        return (inspected, item)
    }

    static func search() -> (ImportedArchiveInspection, ImportedArchiveItemRead, ImportedArchiveSearch)? {
        guard let (inspection, item) = document(), let conversation = item.record.conversation else { return nil }
        let envelope: [String: Any] = [
            "format": "commandem.external-archive-search", "schema_version": 1, "mode": "read_only",
            "search": ["operation_id": inspection.operationID,
                "summary": ["total_items": 1, "searched_items": 1, "skipped_absent": 0,
                            "skipped_unverified": 0, "matched_items": 1],
                "matches": [["index": 0, "archive_id": item.record.id,
                    "ownership_operation_id": item.ownershipOperationID, "platform": item.record.origin.platform,
                    "parser": ["id": item.record.parser.id, "version": item.record.parser.version],
                    "kind": "conversation", "representation": conversation.representation,
                    "fidelity": conversation.fidelity.map { ["field": $0.field, "grade": $0.grade, "losses": $0.losses] }]]],
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: envelope),
              let search = try? ImportedArchiveSearch.decode(data, inspection: inspection) else { return nil }
        return (inspection, item, search)
    }
}

struct ImportedArchiveBrowserContent: View {
    @Binding var root: String
    @Binding var operationID: String
    let inspection: ImportedArchiveInspection?
    let selectedIndex: Int?
    let item: ImportedArchiveItemRead?
    let loading: Bool
    let error: String?
    let connected: Bool
    let chooseRoot: () -> Void
    let inspect: () -> Void
    let read: () -> Void
    let select: (Int) -> Void
    let close: () -> Void
    var searchQuery: Binding<String> = .constant("")
    var searchResult: ImportedArchiveSearch? = nil
    var search: () -> Void = {}
    var clearSearch: () -> Void = {}

    private var visibleItems: [ImportedArchiveInspectionItem] {
        guard let inspection else { return [] }
        guard let searchResult else { return inspection.items }
        let matches = Set(searchResult.matches.map(\.index))
        // A5 filter omission control must expose a nonmatching item after a
        // mounted Search action, while the admitted matching item stays usable.
        return inspection.items.filter { matches.contains($0.index) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Imported archive browser").font(.headline)
            Text("Read one explicitly selected external archive. Source labels and losses are declarations, not native session or export certification. Nothing is sent to an agent or activated.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                TextField("Existing private archive directory", text: $root)
                    .textFieldStyle(.roundedBorder)
                    .accessibilityIdentifier("imported-archive.root")
                Button("Choose…", action: chooseRoot)
            }
            TextField("Operation ID from the import receipt", text: $operationID)
                .textFieldStyle(.roundedBorder).font(.caption.monospaced())
                .accessibilityIdentifier("imported-archive.operation")
            HStack {
                TextField("Literal text in this operation", text: searchQuery)
                    .textFieldStyle(.roundedBorder)
                    .accessibilityIdentifier("imported-archive.query")
                Button("Search operation", action: search)
                    .disabled(loading || !connected || inspection == nil || !ImportedArchiveBrowserModel.validQuery(searchQuery.wrappedValue))
                    .accessibilityIdentifier("imported-archive.search")
                Button("Clear search", action: clearSearch)
                    .disabled(searchQuery.wrappedValue.isEmpty && searchResult == nil)
                    .accessibilityIdentifier("imported-archive.clear-search")
            }
            Text("Literal and case-sensitive. Searches only this operation; up to 512 UTF-8 bytes. No snippets or automatic reading.")
                .font(.caption2).foregroundStyle(.secondary)
            if let searchResult {
                let counts = searchResult.summary
                Text("Search observed \(counts.searchedItems) owned item\(counts.searchedItems == 1 ? "" : "s"): \(counts.matchedItems) match\(counts.matchedItems == 1 ? "" : "es"). Skipped \(counts.skippedAbsent) absent and \(counts.skippedUnverified) unverified. Inspection listed \(counts.totalItems) item\(counts.totalItems == 1 ? "" : "s").")
                    .font(.caption).foregroundStyle(.secondary)
                    .accessibilityIdentifier("imported-archive.search-summary")
            }
            HStack {
                Button(error != nil ? "Retry operation load" : inspection == nil ? "Inspect operation" : "Reload operation", action: inspect)
                    .disabled(loading || !connected)
                    .accessibilityIdentifier("imported-archive.inspect")
                if inspection != nil {
                    Picker("Item", selection: Binding(get: { selectedIndex ?? -1 }, set: select)) {
                        Text("Choose an item").tag(-1)
                        ForEach(visibleItems, id: \.index) { value in
                            Text("\(value.index): \(value.archiveID.prefix(12)) · \(value.state)")
                                .tag(value.index)
                        }
                    }
                    .accessibilityIdentifier("imported-archive.item")
                    Button("Read selected item", action: read)
                        .disabled(loading || !visibleItems.contains(where: { $0.index == selectedIndex && $0.canRead }))
                        .accessibilityIdentifier("imported-archive.read")
                }
                if loading { ProgressView().controlSize(.small) }
            }
            if let error {
                Text(error).font(.caption).foregroundStyle(.red)
                    .accessibilityIdentifier("imported-archive.error")
            }
            if let item {
                let document = ImportedArchiveBrowserDocument(item)
                DecoratedDocView(text: document.text, onLink: { _ in true })
                    .accessibilityIdentifier("imported-archive.document")
                if document.bounded {
                    Text("Display bounded: 64 KiB document and 512-byte metadata fields. Stored content and its declared fidelity are unchanged.")
                        .font(.caption).foregroundStyle(.orange)
                        .accessibilityIdentifier("imported-archive.bounded")
                }
            } else {
                Text(!connected ? "A connected Commandem CLI is required. No archive has been read."
                    : searchResult?.matches.isEmpty == true ? "No matching owned items in this search. Clear or change the literal query."
                    : "Inspect an operation, optionally search, choose a currently owned item, then explicitly read it. Absent or unverified files cannot be read here.")
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .center)
            }
            HStack {
                Text("Read-only · no repair, native resume or attachment fetch")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
                Button("Close", action: close).keyboardShortcut(.cancelAction)
            }
        }
        .padding(16)
        .frame(width: 760, height: 640)
    }
}

@MainActor
struct ImportedArchiveBrowserSheet: View {
    @StateObject private var model: ImportedArchiveBrowserModel
    let close: () -> Void

    init(model: ImportedArchiveBrowserModel, close: @escaping () -> Void) {
        _model = StateObject(wrappedValue: model)
        self.close = close
    }

    init(commandemPath: String?, close: @escaping () -> Void) {
        self.init(model: ImportedArchiveBrowserModel(commandemPath: commandemPath ?? ""), close: close)
    }

    var body: some View {
        ImportedArchiveBrowserContent(
            root: Binding(get: { model.archiveRoot }, set: { model.setSelection(root: $0, operationID: model.operationID) }),
            operationID: Binding(get: { model.operationID }, set: { model.setSelection(root: model.archiveRoot, operationID: $0) }),
            inspection: model.inspection, selectedIndex: model.selectedIndex,
            item: model.item, loading: model.loading, error: model.error,
            connected: !model.commandemPath.isEmpty,
            chooseRoot: chooseRoot, inspect: { Task { await model.inspect() } },
            read: { Task { await model.read() } }, select: model.selectItem,
            close: { model.cancel(); close() },
            searchQuery: Binding(get: { model.searchQuery }, set: model.setSearchQuery),
            searchResult: model.searchResult,
            search: { Task { await model.searchOperation() } }, clearSearch: model.clearSearch)
            .onDisappear { model.cancel() }
    }

    private func chooseRoot() {
        let panel = NSOpenPanel()
        panel.title = "Choose an existing private archive directory"
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        guard panel.runModal() == .OK, let url = panel.url else { return }
        model.setSelection(root: url.path, operationID: model.operationID)
    }
}
