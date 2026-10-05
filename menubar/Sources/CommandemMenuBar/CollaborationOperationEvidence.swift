import AppKit
import CollaborationSyncContract
import SwiftUI

/// Inspection of existing content-free catalog bytes only. A stored digest
/// is evidence identity, not fresh review, permission or delivery validation.
struct CollaborationOperationEvidence: Identifiable {
    static let fieldByteLimit = 2048
    static let documentByteLimit = 24 * 1024
    static let unknown = "Unknown (not available in this catalog)"
    let id: String
    let text: String
    let bounded: Bool

    init(operation: CollaborationSyncOperation, bindings: [CollaborationSyncBindingRecord]) {
        id = operation.id
        var rows: [(String, String?)] = [
            ("Operation", operation.id), ("Binding", operation.bindingID),
            ("State", operation.state), ("Action", operation.action),
            ("Attempts", String(operation.attempts)), ("Updated", operation.updatedAt),
            ("Failure code", operation.failureCode), ("Not before", operation.nextAttemptAt),
            ("Source kind", operation.source?.kind), ("Source ID", operation.source?.id),
            ("Source revision", operation.source?.revision),
            ("Target kind", operation.source?.target?.kind),
            ("Target project", operation.source?.target?.projectID),
            ("Target object", operation.source?.target?.objectID),
            ("Source visibility", operation.source?.visibility),
            ("Stored preview digest", operation.previewDigest),
            ("Stored review digest", operation.reviewDigest),
            ("Recorded remote ID", operation.remoteID), ("Recorded remote revision", operation.remoteRevision),
        ]
        let matches = bindings.compactMap(\.binding).filter { $0.id == operation.bindingID }
        var binding: CollaborationSyncBindingIdentity?
        let bindingStatus: String
        if matches.isEmpty {
            bindingStatus = "No matching binding recorded. Destination identity is unknown."
        } else if matches.count != 1 {
            bindingStatus = "Ambiguous binding identity. Destination identity is unknown."
        } else if let sourceProject = operation.source?.target?.projectID,
                  !sourceProject.isEmpty, let bindingProject = matches[0].localProjectID,
                  !bindingProject.isEmpty, sourceProject != bindingProject {
            bindingStatus = "Binding project does not match the source target. Destination identity is unknown."
        } else {
            binding = matches[0]
            bindingStatus = "Exact binding ID matched in this catalog. This is not an authorization check."
        }
        rows += [
            ("Current binding evidence", bindingStatus), ("Current provider", binding?.connection?.provider),
            ("Current account", binding?.connection?.account), ("Current Profile", binding?.connection?.profile),
            ("Current binding project", binding?.localProjectID), ("Current container", binding?.remoteContainer),
            ("Current direction", binding?.direction), ("Current authority", binding?.authority),
        ]
        if !["queued", "retry", "executing", "done", "failed"].contains(operation.state) {
            rows.insert(("State interpretation", "Unrecognized state. No success or recovery action is inferred."), at: 3)
        }
        var output = ""
        var clipped = false
        for (label, value) in rows {
            let original = value.flatMap { $0.isEmpty ? nil : $0 } ?? Self.unknown
            // Retain line boundaries controlled by this document, not by an
            // arbitrary metadata value masquerading as a separate field.
            let (display, fieldClipped) = Self.escaped(original, limit: Self.fieldByteLimit)
            clipped = clipped || fieldClipped
            let row = "\(label): \(display)\n"
            guard output.utf8.count + row.utf8.count <= Self.documentByteLimit else {
                clipped = true
                break
            }
            output += row
        }
        text = output
        bounded = clipped
    }

    /// Keep raw identities intact in the decoder; encode controls only in the
    /// display. Unicode separators and bidi/format marks can otherwise make
    /// arbitrary metadata paint as another field or reverse identity text.
    static func escaped(_ value: String, limit: Int) -> (String, Bool) {
        var output = ""
        var bytes = 0
        for scalar in value.unicodeScalars {
            let run: String
            switch scalar.value {
            case 92: run = "\\\\"
            case 10: run = "\\n"
            case 13: run = "\\r"
            case 9: run = "\\t"
            default:
                let category = scalar.properties.generalCategory
                if [.control, .format, .lineSeparator, .paragraphSeparator].contains(category) {
                    run = "\\u{\(String(scalar.value, radix: 16))}"
                } else { run = String(scalar) }
            }
            guard bytes + run.utf8.count <= max(0, limit) else { return (output, true) }
            output += run
            bytes += run.utf8.count
        }
        return (output, false)
    }
}

struct CollaborationOperationEvidenceSheet: View {
    let evidence: CollaborationOperationEvidence
    let close: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Delivery evidence").font(.headline)
            Text("Captured catalog metadata. Current binding settings may differ from those used for delivery. Digests and labels do not prove fresh review, account rights or live provider capability.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            DecoratedDocView(text: NSAttributedString(string: evidence.text, attributes: [
                .font: NSFont.monospacedSystemFont(ofSize: 11, weight: .regular),
                .foregroundColor: NSColor.labelColor,
            ]))
            .accessibilityIdentifier("collaboration.operation.evidence")
            if evidence.bounded {
                Text("Display bounded. Inspect the existing CLI catalog for complete metadata.")
                    .font(.caption).foregroundStyle(.orange)
            }
            HStack {
                Text("Inspecting starts no sync, retry or provider request.")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
                Button("Close", action: close).keyboardShortcut(.cancelAction)
            }
        }
        .padding(18).frame(width: 640, height: 660)
    }
}
