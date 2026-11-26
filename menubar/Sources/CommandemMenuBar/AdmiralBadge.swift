import AppKit
import SwiftUI

// The Admiral's picture and fixed profile (Mission m-dba62cfd). The picture is
// the app's own badge: the Commandem mascot on the night plate, the same
// drawing that becomes the Dock icon (MascotFace, .icon form), in the
// commanding expression. It is not a generated or hashed robot.
//
// How the profile is special: `AdmiralProfile.row` is built here, not read from
// `commandem profile ls`, and is placed first in the Bots Agents list. Its id
// is reserved, so the rename and picture-generation verbs never see it, and the
// views offer neither action for it.

enum AdmiralBadge {
    /// A tile whose `systemImage` is this token draws the badge instead of an SF Symbol.
    static let tileImageToken = "badge:admiral"

    /// Retina image for a logical `side` (the mascot cache keys on px).
    static func image(side: CGFloat) -> NSImage {
        MascotFace.image(.commanding, form: .icon, px: max(32, side * 2))
    }
}

/// The badge at any size. Corners follow the avatar rounding so it sits with the others.
struct AdmiralBadgeView: View {
    var size: CGFloat = 20
    var ring: Color? = nil
    var body: some View {
        Image(nsImage: AdmiralBadge.image(side: size))
            .resizable().interpolation(.high)
            .frame(width: size, height: size)
            .clipShape(RoundedRectangle(cornerRadius: size * 0.22, style: .continuous))
            .overlay {
                if let ring {
                    RoundedRectangle(cornerRadius: size * 0.22, style: .continuous)
                        .strokeBorder(ring, lineWidth: max(1.5, size * 0.07))
                }
            }
            .accessibilityHidden(true)
    }
}

/// An overview tile's icon: the Admiral badge for its token, else the SF Symbol.
struct OverviewTileIcon: View {
    let name: String
    var size: CGFloat = 12
    var body: some View {
        if name == AdmiralBadge.tileImageToken {
            AdmiralBadgeView(size: size + 6)
        } else {
            Image(systemName: name).font(.system(size: size))
        }
    }
}

enum AdmiralProfile {
    /// Reserved. No real agent can take it: the list drops any real row with this id.
    static let id = "admiral"

    static func isAdmiral(_ id: String) -> Bool { id == Self.id }

    static var row: AgentProfileRow {
        AgentProfileRow(
            id: id, name: AdmiralBranding.name,
            picture: .init(kind: "badge", seed: nil, path: nil),
            tags: .init(agent: "Admiral", role: "orchestrator", model: nil, squadron: nil, loadout: nil, account: nil, workbench: nil),
            tag_line: nil, ring: "idle", squadron_id: nil, project: nil,
            record: .init(squadrons: 0, tasks_done: 0, tasks_failed: 0, checks_reported: 0, missions: nil, evidence: nil),
            kind: "admiral", preference_key: nil, address: nil)
    }

    /// The list as shown: the Admiral first, any real row with its id dropped.
    static func listed(_ rows: [AgentProfileRow]) -> [AgentProfileRow] {
        [row] + rows.filter { !isAdmiral($0.id) }
    }
}
