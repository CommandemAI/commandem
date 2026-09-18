import SwiftUI

/// The CLI strips frontmatter and computes approval. This boundary only limits
/// display work, so a long design cannot recreate the roadmap's layout wedge.
enum RoadmapDesignDocument {
    static let byteLimit = 48 * 1024

    static func statusLabel(_ phase: RoadmapPhase) -> String {
        phase.design_status == "approved" ? "approved" : "draft"
    }

    static func body(_ phase: RoadmapPhase) -> String {
        let text = phase.design_body ?? ""
        guard text.utf8.count > byteLimit else { return text }
        let bytes = Array(text.utf8.prefix(byteLimit))
        guard let newline = bytes.lastIndex(of: 10) else { return "" }
        return String(decoding: bytes[...newline], as: UTF8.self)
    }

    static func isTruncated(_ phase: RoadmapPhase) -> Bool {
        phase.design_truncated == true || (phase.design_body ?? "").utf8.count > byteLimit
    }
}

struct RoadmapDesignSection: View {
    let phase: RoadmapPhase
    let approve: () -> Void
    let open: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text("Design").font(.caption.bold())
                Text(RoadmapDesignDocument.statusLabel(phase))
                    .font(.caption2)
                    .padding(.horizontal, 6).padding(.vertical, 2)
                    .background(phase.design_status == "approved" ? Color.green.opacity(0.18) : Color.orange.opacity(0.18), in: Capsule())
                Spacer()
                Button("Approve", action: approve)
                    .disabled(phase.design_status == "approved" || !(phase.design_resolved ?? "").hasPrefix("/"))
                Button("Open in editor", action: open)
            }
            MarkdownText(text: RoadmapDesignDocument.body(phase))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
            if RoadmapDesignDocument.isTruncated(phase) {
                Text("Preview limited to 48 KB. Open in editor for the full design.")
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
    }
}
