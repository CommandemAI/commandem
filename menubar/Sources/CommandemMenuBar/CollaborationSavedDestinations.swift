import AppKit
import CollaborationSyncContract
import SwiftUI

/// A captured, read-only inventory. Links identify entries in this value, not
/// provider IDs. Refresh cannot substitute a different record into an inspection.
struct CollaborationSavedDestinations {
    static let maxEntries = 80
    static let fieldByteLimit = 2048
    static let documentByteLimit = 24 * 1024
    static let unknown = CollaborationOperationEvidence.unknown

    struct Inspection: Identifiable {
        let id: UUID
        let text: String
        let bounded: Bool
        let removalRequest: CollaborationDestinationRemovalRequest?

        init(id: UUID, text: String, bounded: Bool,
             removalRequest: CollaborationDestinationRemovalRequest? = nil) {
            self.id = id; self.text = text; self.bounded = bounded
            self.removalRequest = removalRequest
        }
    }

    private struct Entry {
        let key: UUID
        let record: CollaborationSyncBindingRecord
        let identityStatus: String
        let unique: Bool
    }

    let text: NSAttributedString
    let recordedCount: Int
    let displayedCount: Int
    let bounded: Bool
    private let entries: [URL: Entry]

    init(bindings: [CollaborationSyncBindingRecord]) {
        recordedCount = bindings.count
        let scope = UUID().uuidString
        let idCounts = Dictionary(bindings.compactMap { $0.binding?.id }.map { ($0, 1) },
            uniquingKeysWith: +)
        let output = NSMutableAttributedString()
        var captured: [URL: Entry] = [:]
        var bytes = 0
        var clipped = bindings.count > Self.maxEntries
        for record in bindings.prefix(Self.maxEntries) {
            let id = record.binding?.id
            let unique = id.map { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && idCounts[$0] == 1 } ?? false
            let status = id.map { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
                == true ? (unique ? "Unique recorded ID" : "Ambiguous recorded ID") : "Unknown recorded ID"
            let entry = Entry(key: UUID(), record: record, identityStatus: status, unique: unique)
            let url = URL(string: "commandem-destination://inspect/\(scope)/\(entry.key.uuidString)")!
            let (label, labelClipped) = Self.field(id)
            let (project, projectClipped) = Self.field(unique ? record.binding?.localProjectID : nil)
            let (provider, providerClipped) = Self.field(unique ? record.binding?.connection?.provider : nil)
            let heading = "› \(label)\n"
            let detail = "\(status) · Project: \(project) · Provider: \(provider)\n\n"
            let size = heading.utf8.count + detail.utf8.count
            guard bytes + size <= Self.documentByteLimit else { clipped = true; break }
            bytes += size
            clipped = clipped || labelClipped || projectClipped || providerClipped
            output.append(NSAttributedString(string: heading, attributes: [
                .font: NSFont.systemFont(ofSize: 12, weight: .semibold),
                .foregroundColor: NSColor.labelColor, .link: url,
            ]))
            output.append(NSAttributedString(string: detail, attributes: [
                .font: NSFont.systemFont(ofSize: 11), .foregroundColor: NSColor.secondaryLabelColor,
            ]))
            captured[url] = entry
        }
        text = output
        displayedCount = captured.count
        bounded = clipped
        entries = captured
    }

    /// Exact generated links only. A malformed, foreign or stale link returns
    /// no inspection and is still consumed by the native document callback.
    func inspect(_ url: URL) -> Inspection? {
        guard let entry = entries[url] else { return nil }
        let binding = entry.unique ? entry.record.binding : nil
        let credential: String?
        switch entry.record.credentialConfigured {
        case true: credential = "Configured reference (credential availability and access are unverified)"
        case false: credential = "No credential reference configured"
        case nil: credential = nil
        }
        let rows: [(String, String?)] = [
            ("Recorded binding ID", entry.record.binding?.id),
            ("Identity interpretation", entry.unique
                ? "Unique ID in this captured catalog. This is not an authorization check."
                : "\(entry.identityStatus). Destination identity is unknown."),
            ("Current project", binding?.localProjectID), ("Current provider", binding?.connection?.provider),
            ("Current account", binding?.connection?.account), ("Current Profile", binding?.connection?.profile),
            ("Current container", binding?.remoteContainer), ("Current direction", binding?.direction),
            ("Current authority", binding?.authority),
            ("Recorded capability revision", entry.record.capabilityRevision),
            ("Recorded contract proof", entry.record.contractDigest),
            ("Credential reference", credential), ("Created", entry.record.createdAt),
            ("Updated", entry.record.updatedAt),
            ("Audience", "Unknown (not provided by this catalog)"),
            ("Retention", "Unknown (not provided by this catalog)"),
        ]
        var output = ""
        var clipped = false
        for (label, value) in rows {
            let (display, fieldClipped) = Self.field(value)
            let row = "\(label): \(display)\n"
            guard output.utf8.count + row.utf8.count <= Self.documentByteLimit else { clipped = true; break }
            output += row
            clipped = clipped || fieldClipped
        }
        let request = binding?.id.flatMap { id in
            entry.record.contractDigest.flatMap { digest in
                let value = CollaborationDestinationRemovalRequest(bindingID: id, contractDigest: digest)
                return value.valid ? value : nil
            }
        }
        return Inspection(id: entry.key, text: output, bounded: clipped, removalRequest: request)
    }

    private static func field(_ value: String?) -> (String, Bool) {
        let raw = value.flatMap { $0.isEmpty ? nil : $0 } ?? unknown
        return CollaborationOperationEvidence.escaped(raw, limit: fieldByteLimit)
    }
}

struct CollaborationSavedDestinationsView: View {
    let bindings: [CollaborationSyncBindingRecord]
    let commandemPath: String
    let onRemoved: () -> Void
    @State private var inspection: CollaborationSavedDestinations.Inspection?

    init(bindings: [CollaborationSyncBindingRecord], commandemPath: String = "",
         onRemoved: @escaping () -> Void = {}) {
        self.bindings = bindings; self.commandemPath = commandemPath; self.onRemoved = onRemoved
    }

    var body: some View {
        let captured = CollaborationSavedDestinations(bindings: bindings)
        VStack(alignment: .leading, spacing: 8) {
            Label("Saved destinations", systemImage: "tray.full").font(.headline)
            Text("\(captured.recordedCount) recorded entries. Select one to inspect current settings, not delivery receipts or connection health.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if captured.recordedCount == 0 {
                Text("No saved destination entries in this catalog. Local only remains the default.")
                    .font(.caption).foregroundStyle(.secondary)
            } else {
                DecoratedDocView(text: captured.text, onLink: { url in
                    inspection = captured.inspect(url)
                    return true
                })
                .frame(height: CollaborationCatalogBrowserContent.inventoryHeight(count: captured.displayedCount))
                .accessibilityIdentifier("collaboration.destinations.inventory")
                if captured.bounded {
                    Text("Display bounded to \(captured.displayedCount) of \(captured.recordedCount) entries and 24 KiB. Some fields may be clipped. Inspect the CLI catalog for complete metadata.")
                        .font(.caption).foregroundStyle(.orange)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .sheet(item: $inspection) { value in
            CollaborationSavedDestinationSheet(inspection: value, commandemPath: commandemPath,
                close: { inspection = nil }, onRemoved: { inspection = nil; onRemoved() })
        }
    }
}

struct CollaborationSavedDestinationSheet: View {
    let inspection: CollaborationSavedDestinations.Inspection
    var commandemPath: String = ""
    let close: () -> Void
    var onRemoved: () -> Void = {}
    @State private var removing = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Saved destination").font(.headline)
            Text("Captured current settings, not a historical execution-account receipt. A configured reference does not prove credentials, authentication, permissions or live capability.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            DecoratedDocView(text: NSAttributedString(string: inspection.text, attributes: [
                .font: NSFont.monospacedSystemFont(ofSize: 11, weight: .regular),
                .foregroundColor: NSColor.labelColor,
            ]), onLink: { _ in true })
            .accessibilityIdentifier("collaboration.destinations.inspection")
            if inspection.bounded {
                Text("Display bounded. Inspect the CLI catalog for complete metadata.")
                    .font(.caption).foregroundStyle(.orange)
            }
            HStack {
                Button("Review removal of unused destination", role: .destructive) { removing = true }
                    .disabled(commandemPath.isEmpty || inspection.removalRequest == nil)
                    .accessibilityIdentifier("collaboration.destinations.remove-preview")
                Spacer()
            }
            Text("Removal needs a connected CLI and an exact stored contract proof. A separate review refuses recorded activity. No exported files or provider content are deleted.")
                .font(.caption2).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                Text("Inspecting starts no sync, configuration change or provider request.")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
                Button("Close", action: close).keyboardShortcut(.cancelAction)
            }
        }
        .padding(18).frame(width: 640, height: 580)
        .sheet(isPresented: $removing) {
            if let request = inspection.removalRequest {
                CollaborationDestinationRemovalSheet(commandemPath: commandemPath, request: request,
                    close: { removing = false }, onRemoved: { removing = false; onRemoved() })
            }
        }
    }
}
