import AppKit
import CollaborationSyncContract
import SwiftUI

/// Display-only catalog navigation. Capability values remain CLI-owned;
/// neither presence in search nor a reference badge authorizes delivery.
enum CollaborationCatalogBrowserContent {
    enum Resource: String, CaseIterable, Identifiable {
        case all = "All resources", notes = "Notes", comments = "Comments"
        var id: String { rawValue }
    }

    static let maxRows = 80
    static let maxDetailBytes = 24 * 1024
    static let maxCapabilityRows = 80
    static let maxFileModeRows = 16
    static let maxFileModeLimitRows = 16

    static func inventoryHeight(count: Int) -> CGFloat {
        min(180, max(72, CGFloat(min(maxRows, max(0, count))) * 48 + 16))
    }

    static func clip(_ text: String, limit: Int = 400) -> String {
        prefixUTF8(text, limit: limit).replacingOccurrences(of: "\n", with: " ")
    }

    static func prefixUTF8(_ text: String, limit: Int) -> String {
        var out = ""
        var bytes = 0
        // A Character can be an arbitrarily large combining sequence. Scalar
        // traversal keeps the UTF-8 budget real without replacement characters.
        for scalar in text.unicodeScalars {
            let size = scalar.utf8.count
            guard bytes + size <= max(0, limit) else { break }
            out.unicodeScalars.append(scalar)
            bytes += size
        }
        return out
    }

    /// Optional mode metadata is untrusted prose. Escape before byte clipping
    /// so it cannot create document lines or redirect the evidence's reading order.
    static func fileModeText(_ text: String) -> String {
        var out = ""
        for scalar in text.unicodeScalars {
            switch scalar.properties.generalCategory {
            case .control, .format, .lineSeparator, .paragraphSeparator:
                out += String(format: "\\u{%04X}", scalar.value)
            default:
                out.unicodeScalars.append(scalar)
            }
        }
        return out
    }

    static func matches(_ adapter: CollaborationAdapterRecord, query: String,
                        resource: Resource, localOnly: Bool) -> Bool {
        guard !adapter.testOnly && adapter.status != .testOnly else { return false }
        guard !localOnly || !adapter.network else { return false }
        switch resource {
        case .all: break
        case .notes: guard adapter.supportsNotes else { return false }
        case .comments: guard adapter.supportsComments else { return false }
        }
        let terms = clip(query, limit: 256).lowercased().split(whereSeparator: { $0.isWhitespace })
        guard !terms.isEmpty else { return true }
        // Search metadata, not Notes/Comments content or credentials. Bound
        // each field before constructing this display-only search corpus.
        var fields = [adapter.id, adapter.label, adapter.conformance,
                      adapter.supportsNotes ? "Notes" : "", adapter.supportsComments ? "Comments" : ""]
        fields += adapter.limitations.prefix(80)
        if !adapter.fileModeCatalogUnavailable {
            for mode in adapter.fileModes.prefix(maxFileModeRows) {
                fields += ([mode.id, mode.label, mode.transport, mode.scope, mode.conformance]
                    + mode.limitations.prefix(maxFileModeLimitRows)).map { clip(fileModeText($0)) }
            }
        }
        for (name, capabilities) in adapter.capabilities.resources.sorted(by: { $0.key < $1.key }).prefix(8) {
            fields += [name] + capabilities.remoteKinds.prefix(80)
            fields += capabilities.operations.keys.sorted().prefix(80)
            fields += capabilities.fields.keys.sorted().prefix(80)
            fields += capabilities.features.keys.sorted().prefix(80)
        }
        let corpus = fields.map { clip($0).lowercased() }.joined(separator: " ")
        return terms.allSatisfy { corpus.contains($0) }
    }

    static func filtered(_ adapters: [CollaborationAdapterRecord], query: String,
                         resource: Resource, localOnly: Bool) -> [CollaborationAdapterRecord] {
        adapters.filter { matches($0, query: query, resource: resource, localOnly: localOnly) }
    }

    static func selection(_ requested: String?, in adapters: [CollaborationAdapterRecord]) -> String? {
        if let requested, adapters.prefix(maxRows).contains(where: { $0.id == requested }) { return requested }
        return adapters.first?.id
    }

    static func link(index: Int) -> URL {
        URL(string: "commandem-adapter://select/\(index)")!
    }

    static func index(for url: URL, count: Int) -> Int? {
        guard url.scheme == "commandem-adapter", url.host == "select",
              url.query == nil, url.fragment == nil,
              let index = Int(url.path.dropFirst()), index >= 0,
              index < min(count, maxRows) else { return nil }
        return index
    }

    static func inventory(_ adapters: [CollaborationAdapterRecord], selectedID: String?) -> NSAttributedString {
        let out = NSMutableAttributedString()
        for (index, adapter) in adapters.prefix(maxRows).enumerated() {
            let selected = adapter.id == selectedID
            let resources = [adapter.supportsNotes ? "Notes" : nil,
                             adapter.supportsComments ? "Comments" : nil].compactMap { $0 }.joined(separator: " + ")
            out.append(NSAttributedString(string: "\(selected ? "▸ " : "")\(clip(adapter.label, limit: 120))\n", attributes: [
                .font: NSFont.systemFont(ofSize: 12, weight: .semibold),
                .foregroundColor: NSColor.labelColor,
                .link: link(index: index),
            ]))
            out.append(NSAttributedString(string: "\(adapter.status.rawValue.capitalized) · \(adapter.network ? "Provider network" : "On this Mac") · \(resources.isEmpty ? "No declared resources" : resources)\n\n", attributes: [
                .font: NSFont.systemFont(ofSize: 11), .foregroundColor: NSColor.secondaryLabelColor,
            ]))
        }
        return out
    }

    /// One bounded detail document replaces the old repeated provider cards.
    /// Affordance ledger: select becomes a link; all capability/support/reason
    /// evidence and limits remain selectable; no binding or recovery action
    /// moves here. Inventory pages disclose omitted rows explicitly.
    static func detail(_ adapter: CollaborationAdapterRecord) -> NSAttributedString {
        let out = NSMutableAttributedString()
        var remaining = maxDetailBytes
        var clipped = false
        func field(_ text: String, limit: Int = 400) -> String {
            let bounded = clip(text, limit: limit)
            if text.utf8.prefix(limit + 1).count > limit { clipped = true }
            return bounded
        }
        func add(_ text: String, heading: Bool = false) {
            guard remaining > 0 else { clipped = true; return }
            let bounded = prefixUTF8(text, limit: max(0, remaining - 1))
            if bounded != text { clipped = true }
            let run = bounded + "\n"
            remaining = max(0, remaining - run.utf8.count)
            out.append(NSAttributedString(string: run, attributes: [
                .font: NSFont.systemFont(ofSize: heading ? 12 : 11, weight: heading ? .semibold : .regular),
                .foregroundColor: heading ? NSColor.labelColor : NSColor.secondaryLabelColor,
            ]))
        }
        add(field(adapter.label, limit: 160), heading: true)
        add("Catalog status: \(adapter.status.rawValue.capitalized)")
        add("Catalog evidence alone does not authorize a live provider operation.")
        add("\(adapter.network ? "Uses a provider network" : "On this Mac") · \(adapter.credential == "none" ? "No credentials" : "Credential required")")
        switch adapter.privateResourceSupport {
        case .supported: add("Private resources supported by the declared capability evidence.")
        case .partial, .readOnly, .writeOnly: add("Private resources partially supported. Inspect the feature declarations below.")
        case .unsupported: add("Private resources unavailable.")
        case nil: add("Private-resource support unknown; no permission is inferred.")
        }
        add("Evidence revision: \(field(adapter.capabilities.evidenceRevision))")
        add("Conformance: \(field(adapter.conformance))")
        add("\nCurrent limits", heading: true)
        for limitation in adapter.limitations.prefix(80) { add("• \(field(limitation))") }
        if adapter.limitations.count > 80 { add("Additional limits omitted from this bounded view."); clipped = true }
        // Keep both test-only representations excluded even when callers
        // bypass the browser's normal product filter to request a detail.
        if !adapter.testOnly && adapter.status != .testOnly,
           adapter.fileModeCatalogUnavailable || !adapter.fileModes.isEmpty {
            add("\nStatic file compatibility declarations", heading: true)
            add("Configured modes and live providers remain unverified.")
            add("Catalog metadata does not discover or configure a vault, grant authorization, or certify app, Properties, plugin, or Sync behavior.")
            if adapter.fileModeCatalogUnavailable {
                add("File-mode metadata unavailable because the optional catalog metadata was invalid. The adapter's capability evidence remains available.")
            } else {
                func modeField(_ text: String, limit: Int = 400) -> String {
                    field(fileModeText(text), limit: limit)
                }
                for mode in adapter.fileModes.prefix(maxFileModeRows) {
                    add("\n\(modeField(mode.label, limit: 160))", heading: true)
                    add("Mode identity: \(modeField(mode.id, limit: 120))")
                    add("Transport: \(modeField(mode.transport, limit: 120))")
                    add("Scope: \(modeField(mode.scope))")
                    add("Mode conformance: \(modeField(mode.conformance))")
                    add("Mode limits", heading: true)
                    for limitation in mode.limitations.prefix(maxFileModeLimitRows) {
                        add("• \(modeField(limitation))")
                    }
                    if mode.limitations.count > maxFileModeLimitRows { clipped = true }
                }
                if adapter.fileModes.count > maxFileModeRows { clipped = true }
            }
        }
        for (resource, capability) in adapter.capabilities.resources.sorted(by: { $0.key < $1.key }).prefix(8) {
            add("\n\(field(resource).capitalized) capabilities", heading: true)
            add("Remote kinds: \(capability.remoteKinds.prefix(30).map { field($0, limit: 80) }.joined(separator: ", "))")
            if capability.remoteKinds.count > 30 { clipped = true }
            let groups: [(String, [(String, String, String?)])] = [
                ("Operations", capability.operations.map { ($0.key, $0.value.support.rawValue, $0.value.reason) }),
                ("Fields", capability.fields.map { key, declaration in
                    let values = declaration.allowedValues.map {
                        if $0.count > 30 { clipped = true }
                        return "Allowed values: " + $0.prefix(30).map { field($0, limit: 80) }.joined(separator: ", ")
                    }
                    let reason = [declaration.reason, values].compactMap { $0 }.joined(separator: ". ")
                    return (key, declaration.support.rawValue, reason.isEmpty ? nil : reason)
                }),
                ("Features", capability.features.map { ($0.key, $0.value.support.rawValue, $0.value.reason) }),
            ]
            for (name, rows) in groups {
                add(name, heading: true)
                if rows.isEmpty { add("No declarations; support is unknown.") }
                for (key, support, reason) in rows.sorted(by: { $0.0 < $1.0 }).prefix(maxCapabilityRows) {
                    let explanation = reason.map { ": \(field($0))" } ?? ""
                    add("• \(field(key, limit: 120)): \(support)\(explanation)")
                }
                if rows.count > maxCapabilityRows { clipped = true }
            }
        }
        if adapter.capabilities.resources.count > 8 { clipped = true }
        if clipped {
            out.append(NSAttributedString(string: "\nDisplay bounded. Inspect the CLI catalog for full capability evidence.", attributes: [
                .font: NSFont.systemFont(ofSize: 11, weight: .semibold), .foregroundColor: NSColor.secondaryLabelColor,
            ]))
        }
        return out
    }
}

struct CollaborationCatalogBrowser: View {
    let adapters: [CollaborationAdapterRecord]
    @State private var query: String
    @State private var resource: CollaborationCatalogBrowserContent.Resource
    @State private var localOnly: Bool
    @State private var selectedID: String?

    init(adapters: [CollaborationAdapterRecord], query: String = "",
         resource: CollaborationCatalogBrowserContent.Resource = .all, localOnly: Bool = false) {
        self.adapters = adapters
        _query = State(initialValue: query)
        _resource = State(initialValue: resource)
        _localOnly = State(initialValue: localOnly)
    }

    var body: some View {
        let visible = CollaborationCatalogBrowserContent.filtered(adapters, query: query, resource: resource, localOnly: localOnly)
        let selected = CollaborationCatalogBrowserContent.selection(selectedID, in: visible)
        VStack(alignment: .leading, spacing: 10) {
            Label("Find an adapter", systemImage: "magnifyingglass").font(.headline)
            TextField("Search providers, file modes, capabilities, or limits", text: $query)
                .textFieldStyle(.roundedBorder)
                .accessibilityLabel("Search collaboration adapters")
            HStack {
                Picker("Resources", selection: $resource) {
                    ForEach(CollaborationCatalogBrowserContent.Resource.allCases) { Text($0.rawValue).tag($0) }
                }.frame(maxWidth: 270)
                Toggle("On this Mac only", isOn: $localOnly).toggleStyle(.checkbox)
                Spacer()
                if !query.isEmpty || resource != .all || localOnly {
                    Button("Clear filters") { query = ""; resource = .all; localOnly = false }
                        .buttonStyle(.borderless)
                }
            }
            Text("\(visible.count) matching catalog entries · Reference is not live certification")
                .font(.caption).foregroundStyle(.secondary)
            Text("Select an entry to inspect its declared capabilities and limits.")
                .font(.caption2).foregroundStyle(.secondary)
            if visible.isEmpty {
                ContentUnavailableView("No matching adapters", systemImage: "line.3.horizontal.decrease.circle",
                    description: Text("Try another provider or capability, or clear the filters. Test fixtures are never product choices."))
                    .frame(height: 140)
            } else {
                DecoratedDocView(text: CollaborationCatalogBrowserContent.inventory(visible, selectedID: selected), onLink: { url in
                    guard let index = CollaborationCatalogBrowserContent.index(for: url, count: visible.count) else { return true }
                    selectedID = visible[index].id
                    return true
                })
                .frame(height: CollaborationCatalogBrowserContent.inventoryHeight(count: visible.count))
                .background(Color.secondary.opacity(0.05), in: RoundedRectangle(cornerRadius: 8))
                if visible.count > CollaborationCatalogBrowserContent.maxRows {
                    Text("Showing first \(CollaborationCatalogBrowserContent.maxRows) matches. Narrow the search to inspect other adapters.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                if let adapter = visible.first(where: { $0.id == selected }) {
                    DecoratedDocInlineView(text: CollaborationCatalogBrowserContent.detail(adapter), onLink: { _ in true })
                        .background(Color.secondary.opacity(0.05), in: RoundedRectangle(cornerRadius: 8))
                }
            }
        }
        .padding(12)
        .background(Color.secondary.opacity(0.04), in: RoundedRectangle(cornerRadius: 10))
    }
}
