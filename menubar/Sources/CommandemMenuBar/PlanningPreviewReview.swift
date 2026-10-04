import AppKit
import PlanningSyncContract
import SwiftUI
import UniformTypeIdentifiers

/// Inspection is deliberately not authorization: no apply, save or provider
/// action exists here, and imported evidence is never declared fresh or trusted.
struct PlanningPreviewSelection: Identifiable, Sendable {
    let id = UUID()
    let preview: PlanningSyncPreview
    let authored: PlanningSyncAuthoredSource?
}

enum PlanningPreviewDocument {
    static let maxFieldBytes = 4096
    static let maxItems = 80
    static let maxBytes = 64 * 1024

    static func clip(_ value: String, limit: Int = maxFieldBytes) -> String {
        var probe = Array(value.utf8.prefix(limit + 1))
        guard probe.count > limit else { return value }
        probe.removeLast()
        // A byte budget, not a grapheme budget: one enormous combining
        // character must not bypass it. Trim at most three UTF-8 tail bytes.
        while String(bytes: probe, encoding: .utf8) == nil { probe.removeLast() }
        return String(decoding: probe, as: UTF8.self)
            + "\n[Display shortened; inspect the original JSON for full content.]"
    }

    static func reference(_ ref: PlanningSyncObjectRef) -> String {
        "\(clip(ref.project)) · \(clip(ref.kind)) · \(clip(ref.id))"
    }

    static func build(_ selection: PlanningPreviewSelection) -> AttributedString {
        let p = selection.preview
        var out = AttributedString()
        var exhausted = false
        var bytes = 0
        func append(_ value: String, heading: Bool = false) {
            guard !exhausted else { return }
            let size = value.utf8.count + 1
            guard bytes + size <= maxBytes else {
                out += AttributedString("\n[Display budget reached; inspect the original JSON. This is not a complete review.]\n")
                exhausted = true
                return
            }
            var run = AttributedString(value + "\n")
            if heading { run.font = .headline }
            out += run
            bytes += size
        }
        func field(_ title: String, _ value: String) { append("\(title): \(clip(value))") }
        func section<T>(_ title: String, _ rows: [T], render: (T) -> String) {
            append("\n\(title) (\(rows.count))", heading: true)
            if rows.isEmpty { append("None supplied.") }
            for row in rows.prefix(maxItems) { append(render(row)) }
            if rows.count > maxItems { append("[\(rows.count - maxItems) more; inspect the original JSON.]") }
        }

        append(p.blocked ? "Blocked by the planner" : "Inspection only — not send approval", heading: true)
        append("These supplied bytes are not a fresh permission probe. No provider is contacted and no state is written.")
        append("\nSource and destination", heading: true)
        field("Source", reference(p.source))
        field("Provider / account / Profile", "\(p.connection.provider) / \(p.connection.account) / \(p.connection.profile)")
        field("Operation / remote kind", "\(p.operation) / \(p.remoteKind)")
        field("Remote container", p.remoteContainer)
        if let remote = p.remoteObject {
            field("Exact remote object", "\(remote.remoteKind) · \(remote.remoteID)")
            field("Remote object owner", reference(remote.source))
        } else { append("Exact remote object: not supplied (no identity inferred).") }
        field("Representation", p.projectionMode ?? "not supplied")
        if let container = p.container { field("Local container", reference(container)) }
        if let fieldName = p.containerField { field("Container field", fieldName) }
        field("Direction / authority", "\(p.direction) / \(p.authority)")
        field("Private-resource support", p.privateResources?.support ?? "not supplied")
        if let reason = p.privateResources?.reason { field("Private-resource reason", reason) }

        section("Proposed field writes", p.writes) {
            "• \(clip($0.localField)) → \(clip($0.remoteField))\n\(clip($0.value))\n"
        }
        section("Proposed relationships", p.relations) {
            "• \(clip($0.localRelation)) → \(clip($0.remoteType))\n\(reference($0.target))\n"
        }
        section("Coercions", p.coercions) {
            "• \(clip($0.field)): \(clip($0.from)) → \(clip($0.to))\nReason: \(clip($0.reason))\n"
        }
        section("Losses", p.losses) {
            var line = "• \(clip($0.severity)) · \(clip($0.field))\nReason: \(clip($0.reason))"
            if let relation = $0.relation { line += "\nRelation: \(clip(relation))" }
            if let target = $0.target { line += "\nTarget: \(reference(target))" }
            return line + "\n"
        }
        if let authored = selection.authored {
            section("Authored-source omissions", authored.omissions) {
                "• \(clip($0.kind)) · \($0.count)\nReason: \(clip($0.reason))\n"
            }
        } else {
            append("\nAuthored-source omissions", heading: true)
            append("Not supplied by this preview. Do not interpret this as zero omissions. Open an authored Mission/Campaign preview JSON to inspect its source evidence.")
        }
        append("\nProvenance — supplied evidence, not refreshed", heading: true)
        field("Source revision", p.sourceRevision)
        field("Binding", p.bindingID)
        field("Mapping version", p.mappingVersion)
        field("Capability evidence", p.capabilityEvidence)
        field("Preview digest (not an approval)", p.digest)
        return out
    }

    static func index(_ previews: [PlanningSyncPreview]) -> AttributedString {
        var out = AttributedString()
        for (index, preview) in previews.prefix(40).enumerated() {
            out += AttributedString("\(clip(preview.source.kind, limit: 128)) · \(clip(preview.source.id, limit: 128))\n")
            out += AttributedString("\(preview.writes.count) writes · \(preview.relations.count) relationships · \(preview.coercions.count) coercions · \(preview.losses.count) losses\(preview.blocked ? " · BLOCKED" : "")  ")
            var inspect = AttributedString("Inspect preview")
            inspect.link = URL(string: "commandem-planning://inspect/\(index)")
            out += inspect
            out += AttributedString("\n\n")
        }
        if previews.count > 40 { out += AttributedString("\(previews.count - 40) more previews are not displayed.\n") }
        return out
    }
}

enum PlanningPreviewFile {
    static let maxBytes = 2 * 1024 * 1024
    enum Failure: Error { case tooLarge, notPreview }

    static func decode(_ data: Data) throws -> PlanningPreviewSelection {
        guard data.count <= maxBytes else { throw Failure.tooLarge }
        let envelope = try PlanningSyncEnvelope.decode(data)
        guard envelope.action == .preview, let preview = envelope.preview else { throw Failure.notPreview }
        return .init(preview: preview, authored: envelope.missionSource ?? envelope.campaignSource)
    }

    static func read(_ url: URL) throws -> PlanningPreviewSelection {
        let file = try FileHandle(forReadingFrom: url)
        defer { try? file.close() }
        return try decode(file.read(upToCount: maxBytes + 1) ?? Data())
    }
}

struct PlanningPreviewReview: View {
    let selection: PlanningPreviewSelection
    private let document: AttributedString
    @Environment(\.dismiss) private var dismiss

    init(selection: PlanningPreviewSelection) {
        self.selection = selection
        document = PlanningPreviewDocument.build(selection)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Label("Planning preview", systemImage: "doc.text.magnifyingglass")
                    .font(.title3.weight(.semibold))
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            Text("Read-only · No send approval or sync operation")
                .font(.caption).foregroundStyle(.secondary)
            Divider()
            ScrollView {
                Text(document).font(.callout).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 4)
            }
        }
        .padding(20)
        .frame(minWidth: 600, idealWidth: 700, minHeight: 560, idealHeight: 720)
    }
}
