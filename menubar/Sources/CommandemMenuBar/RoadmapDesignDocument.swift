import SwiftUI

/// The CLI strips frontmatter and computes approval. This boundary only limits
/// display work, so a long design cannot recreate the roadmap's layout wedge.
enum RoadmapDesignDocument {
    static let byteLimit = 48 * 1024

    static func statusLabel(_ mission: RoadmapMission) -> String {
        mission.design_status == "approved" ? "approved" : "draft"
    }

    static func body(_ mission: RoadmapMission) -> String {
        let text = mission.design_body ?? ""
        guard text.utf8.count > byteLimit else { return text }
        let bytes = Array(text.utf8.prefix(byteLimit))
        guard let newline = bytes.lastIndex(of: 10) else { return "" }
        return String(decoding: bytes[...newline], as: UTF8.self)
    }

    static func isTruncated(_ mission: RoadmapMission) -> Bool {
        mission.design_truncated == true || (mission.design_body ?? "").utf8.count > byteLimit
    }
}

/// The per-item body payload of `roadmap <project> --design N --json`. The
/// whole-roadmap list carries only design_status + design_resolved (~500
/// missions are decoded per tab open); the body is fetched for ONE mission when
/// its detail sheet opens, and rendered inside that sheet's document.
struct RoadmapDesignPayload: Decodable {
    struct Info: Decodable {
        var design_status: String?
        var design_resolved: String?
        var design_body: String?
        var design_truncated: Bool?
    }
    let mission: Int
    let design: Info
}

/// The live row's design STRIP: status pill + actions, never the body. The
/// selected mission is a live SwiftUI row spliced into the roadmap document,
/// and a 48 KB markdown body laid out there is the roadmap-wedge class
/// (RoadmapDocProbeTests, 43.7x); the body lives in the detail sheet, which
/// is one NSTextView document.
struct RoadmapDesignSection: View {
    let mission: RoadmapMission
    let approve: () -> Void
    let open: () -> Void
    let details: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            Text("Design").font(.caption.bold())
            Text(RoadmapDesignDocument.statusLabel(mission))
                .font(.caption2)
                .padding(.horizontal, 6).padding(.vertical, 2)
                .background(mission.design_status == "approved" ? Color.green.opacity(0.18) : Color.orange.opacity(0.18), in: Capsule())
            Button("Read", action: details).buttonStyle(.link).font(.caption)
            Spacer()
            Button("Approve", action: approve)
                .disabled(mission.design_status == "approved" || !(mission.design_resolved ?? "").hasPrefix("/"))
            Button("Open in editor", action: open)
        }
        .controlSize(.small)
    }
}
