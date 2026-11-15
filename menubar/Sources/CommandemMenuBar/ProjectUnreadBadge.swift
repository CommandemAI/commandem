import AppKit
import SwiftUI

/// The existing numeric board-unread mark, independent of project state.
/// The row owns visibility, tooltip, accessibility and compact placement.
struct ProjectUnreadBadge: View {
    enum Density { case compact, expanded }
    let count: Int
    let density: Density
    /// Filter navigation needs exact counts; unread marks keep their existing cap.
    var maximum: Int? = 9
    private var text: String { maximum.map { cappedBadgeCount(count, max: $0) } ?? String(count) }
    @AppStorage(TranscriptLookPrefs.colourKey) private var storedColourLevel = ChatColourLevel.chatDefault.rawValue
    @Environment(\.colorScheme) private var colourScheme

    private var paint: (fill: Color, text: Color) {
        // Preserve today's white-on-accent treatment at every other level.
        guard ChatColourLevel(rawValue: storedColourLevel) == .off else { return (.accentColor, .white) }
        var ground = NSColor(Surface.sidebar.color ?? Color(nsColor: .windowBackgroundColor))
        NSAppearance(named: colourScheme == .dark ? .darkAqua : .aqua)?.performAsCurrentDrawingAppearance {
            ground = ground.usingColorSpace(.sRGB) ?? ground
        }
        let value = ProjectUnreadBadgeAppearance.neutral(on: ground)
        return (Color(nsColor: value.fill), Color(nsColor: value.text))
    }

    var body: some View {
        let colours = paint
        Group {
            if density == .compact {
                Text(text)
                    .font(.system(size: 7, weight: .bold))
                    .foregroundStyle(colours.text)
                    .padding(.horizontal, 3).padding(.vertical, 1)
                    .background(colours.fill, in: Capsule())
            } else {
                Text(text)
                    .font(.caption2).fontWeight(.semibold)
                    .foregroundStyle(colours.text)
                    .padding(.horizontal, 5).padding(.vertical, 0.5)
                    .background(colours.fill)
                    .clipShape(Capsule())
            }
        }
    }
}

/// Finite cached paint for a small numeric leaf. Fill reuses the shared Off
/// status-ink decision; the smaller text needs its own 4.6:1 contrast against it.
enum ProjectUnreadBadgeAppearance {
    struct Paint { let fill: NSColor; let text: NSColor }
    private struct Key: Hashable { let red: CGFloat; let green: CGFloat; let blue: CGFloat }
    @MainActor private static var cache: [Key: Paint] = [:]
    @MainActor static func neutral(on ground: NSColor) -> Paint {
        let rgb = TranscriptContrast.rgb(ground)
        let key = Key(red: rgb.r, green: rgb.g, blue: rgb.b)
        if let hit = cache[key] { return hit }
        let fill = IconStatusBadgeAppearance.ink(colour: .secondaryLabelColor, ground: ground, level: .off)
        let paint = Paint(fill: fill, text: legible(.white, on: fill, min: 4.6))
        if cache.count >= 16 { cache.removeAll(keepingCapacity: true) }
        cache[key] = paint
        return paint
    }
}
