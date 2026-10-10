import AppKit
import CollaborationSyncContract
import SwiftUI

/// Saved status is local evidence, not a provider/authentication/ACL probe.
/// One bounded, plain native document keeps metadata selectable without
/// composing a SwiftUI view per record or allowing metadata-created links.
enum CollaborationHealthEvidence {
    static let maxRows = 40
    static let maxBytes = 24 * 1024
    static let maxFieldBytes = 160
    static let maxExplanationBytes = 1200
    static let truncationNotice = "\nDisplay truncated; refresh does not verify provider health.\n"

    static func document(_ health: [CollaborationSyncHealth]) -> NSAttributedString {
        let out = NSMutableAttributedString()
        var remaining = maxBytes - truncationNotice.utf8.count
        var truncated = health.count > maxRows

        func field(_ text: String, limit: Int = maxFieldBytes) -> String {
            var bounded = ""
            var bytes = 0
            for scalar in text.unicodeScalars {
                let piece: String
                switch scalar.properties.generalCategory {
                case .control, .format, .lineSeparator, .paragraphSeparator:
                    piece = String(format: "\\u{%04X}", scalar.value)
                default: piece = String(scalar)
                }
                guard bytes + piece.utf8.count <= limit else {
                    truncated = true
                    break
                }
                bounded += piece
                bytes += piece.utf8.count
            }
            return bounded.isEmpty ? "Unknown" : bounded
        }

        func add(_ text: String, heading: Bool = false) {
            guard remaining > 0 else { truncated = true; return }
            let run = text + "\n"
            let bounded = CollaborationCatalogBrowserContent.prefixUTF8(run, limit: remaining)
            if bounded != run { truncated = true }
            remaining -= bounded.utf8.count
            out.append(NSAttributedString(string: bounded, attributes: [
                .font: NSFont.systemFont(ofSize: heading ? 13 : 11,
                                         weight: heading ? .semibold : .regular),
                .foregroundColor: heading ? NSColor.labelColor : NSColor.secondaryLabelColor,
            ]))
        }

        add("Saved local status", heading: true)
        add("Stored records only; no provider availability, credentials or ACL check.")
        for record in health.prefix(maxRows) {
            guard remaining > 0 else { truncated = true; break }
            add("")
            add("Binding: \(field(record.bindingID))", heading: true)
            let localScope = record.evidenceScope == "local_runtime_records"
                && record.providerHealth == "unknown"
            add("\(localScope ? "Local record state" : "Recorded state"): \(field(field(record.state).capitalized))")
            add(localScope ? "Provider health: Unknown (not checked)"
                : "Provider health: Unknown (evidence unavailable)")
            if localScope {
                add("Explanation: \(record.explanation.map { field($0, limit: maxExplanationBytes) } ?? "Not supplied by this CLI")")
            } else {
                add("Scope metadata is missing or unrecognized; no verification is inferred.")
            }
            add("Queued: \(record.queued) · Retrying: \(record.retrying) · Failed: \(record.failed)")
            add("Pending inbox: \(record.pendingInbox) · Pending conflicts: \(record.pendingConflicts)")
            if let until = record.rateLimitedUntil { add("Rate limited until: \(field(until))") }
            add("Updated: \(field(record.updatedAt))")
        }
        if truncated {
            // Reserved before any records so even a total-budget refusal
            // remains explicit. No original health value is mutated.
            out.append(NSAttributedString(string: truncationNotice, attributes: [
                .font: NSFont.systemFont(ofSize: 11), .foregroundColor: NSColor.secondaryLabelColor,
            ]))
        }
        return out
    }
}

struct CollaborationHealthEvidenceView: View {
    let document: NSAttributedString

    var body: some View {
        DecoratedDocInlineView(text: document, onLink: { _ in true })
            .padding(6)
            .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: 10))
            .accessibilityIdentifier("collaboration.health.saved-local-status")
    }
}
