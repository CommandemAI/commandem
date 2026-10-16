import AppKit
import Foundation

/// Content-free import evidence is one inert document, never a native chat or
/// clickable archive path. Display clipping does not alter declared fidelity.
struct CursorImportReviewDocument {
    static let byteLimit = 64 * 1024
    let text: NSAttributedString
    let bounded: Bool

    init(_ reviewed: CursorImportReviewedPreview) {
        self.init(selection: reviewed.capturedSelection, preview: reviewed.envelope)
    }

    init(selection: CursorImportReviewSelection, preview: CursorImportReviewEnvelope? = nil) {
        let output = NSMutableAttributedString()
        var bytes = 0
        var clipped = false
        func append(_ value: String, heading: Bool = false) {
            var portion = ""
            for scalar in value.unicodeScalars {
                let fragment: String
                switch scalar.value {
                case 0..<9, 11..<32, 127...159, 0x061C, 0x200E...0x200F, 0x202A...0x202E, 0x2066...0x2069:
                    fragment = "\\u{\(String(scalar.value, radix: 16))}"
                default: fragment = String(scalar)
                }
                guard fragment.utf8.count <= Self.byteLimit - bytes else {
                    clipped = true
                    break
                }
                portion += fragment
                bytes += fragment.utf8.count
            }
            output.append(NSAttributedString(string: portion, attributes: [
                .font: heading ? NSFont.systemFont(ofSize: 13, weight: .semibold)
                    : NSFont.monospacedSystemFont(ofSize: 12, weight: .regular),
                .foregroundColor: NSColor.labelColor,
            ]))
        }
        func field(_ label: String, _ value: String) {
            var escaped = ""
            var fieldBytes = 0
            var fieldClipped = false
            for scalar in value.unicodeScalars {
                let fragment: String
                switch scalar.value {
                case 0..<32, 127...159, 0x061C, 0x200E...0x200F, 0x202A...0x202E, 0x2066...0x2069:
                    fragment = "\\u{\(String(scalar.value, radix: 16))}"
                default: fragment = String(scalar)
                }
                guard fragment.utf8.count <= 512 - fieldBytes else {
                    fieldClipped = true
                    break
                }
                escaped += fragment
                fieldBytes += fragment.utf8.count
            }
            clipped = clipped || fieldClipped
            append("\(label): \(escaped.isEmpty ? "Not supplied" : escaped)\(fieldClipped ? "… [display bounded]" : "")\n")
        }
        func losses(_ values: [CursorImportReviewLoss]) {
            if values.isEmpty { append("No loss rows declared. This is not a fidelity certificate.\n") }
            for value in values {
                field("Declared loss", "\(value.field) · \(value.grade) · \(value.code) · count \(value.count)")
            }
        }

        append(preview == nil ? "Current Cursor preview draft\n" : "Read-only Cursor import preview\n", heading: true)
        append("Opaque Markdown is unqualified; rules stay inactive. No source body, native session, Apply consent or import completion is established here.\n\n")
        append("Explicit caller declarations\n", heading: true)
        field("Selected source root", selection.sourceRoot)
        field("Selected existing archive root", selection.archiveRoot)
        field("Declared source owner", selection.ownerID)
        field("Declared workspace", selection.workspaceID)
        field("Declared project association", selection.projectID)
        field("Association acknowledged", selection.reviewedAssociation ? "Yes, for this draft only" : "No")
        append("Labels are opaque declarations, not authenticated native accounts or registry membership.\n")

        if let preview {
            append("\nGo-observed proposal\n", heading: true)
            field("Mode", preview.mode)
            field("Chat schema", preview.qualification.chatSchema)
            field("Rule activation", preview.qualification.ruleActivation)
            field("Outer review token", preview.reviewDigest)
            append("This token is not an operation ID or Apply authorization. Response association is local to the captured request and selection epoch.\n")
            let summary = preview.preview.summary
            field("Items", String(summary.items))
            field("Proposed categories", "create \(summary.creates), already present \(summary.alreadyPresent), duplicate \(summary.duplicates), conflict \(summary.conflicts)")
            field("Observed selected source count", String(summary.sources))
            field("Observed selected source bytes", String(summary.sourceBytes))
            append(summary.conflicts > 0
                ? "Conflict detected: proposal is blocked. No overwrite or conflict resolution is offered.\n"
                : "No conflicts observed in this proposal; this does not certify a real Cursor export or authorize import.\n")
            append("\nDeclared combined losses\n", heading: true)
            losses(summary.losses)
            append("\nProposed items (conversations first, then rules)\n", heading: true)
            for item in preview.preview.items {
                append("\nItem \(item.index)\n", heading: true)
                field("Kind", item.kind)
                field("Generated archive ID", item.archiveID)
                field("Logical destination", item.destination)
                field("Declared content hash", item.contentSHA256)
                field("Disposition", item.disposition)
                if let conflict = item.conflict { field("Conflict", conflict) }
                losses(item.losses)
            }
        } else {
            append("\nNo preview has been observed. Editing or selecting files launches nothing.\n")
        }
        append("\nExplicitly selected files (input order; not zipped to proposal indices)\n", heading: true)
        if selection.sources.isEmpty { append("None selected.\n") }
        for (index, source) in selection.sources.enumerated() {
            field("Selection \(index) · \(source.kind)", source.path)
        }
        text = output
        bounded = clipped
    }
}
