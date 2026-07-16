import AppKit
import SwiftUI

// ProjectAvatar renders a project's visual identity -- the "profile pic"
// shown wherever many projects sit side by side (sidebar rows, Mission
// Control's multi-stream cards). The IDENTITY is resolved Go-side
// (internal/identity; icon_emoji / icon_image / icon_color / monogram on
// the snapshot): this view only renders the precedence the core decided:
//
//   custom image > emoji > monogram on the deterministic accent color.
//
// A nil-identity project (older Go binary) degrades to a neutral "?"
// monogram, never an empty gap, so mixed-version streams stay legible.
struct ProjectAvatar: View, Equatable {
    let emoji: String?
    let imagePath: String?
    let colorHex: String?
    let monogram: String?
    var size: CGFloat = 18

    // Value-Equatable so ProjectRow (which embeds an avatar) can skip
    // re-rendering when only the sidebar SELECTION changed.
    static func == (a: ProjectAvatar, b: ProjectAvatar) -> Bool {
        a.emoji == b.emoji && a.imagePath == b.imagePath
            && a.colorHex == b.colorHex && a.monogram == b.monogram && a.size == b.size
    }

    init(_ p: CommandemProject, size: CGFloat = 18) {
        self.emoji = p.iconEmoji
        self.imagePath = p.iconImage
        self.colorHex = p.iconColor
        // Display-only fallback for an older Go binary that doesn't emit
        // identity: the name's first letter beats a "?" row. When the
        // core speaks, its monogram always wins (never re-derived here).
        self.monogram = p.monogram ?? String(p.name.prefix(1)).uppercased()
        self.size = size
    }

    // Field-wise init for fixtures/tests and non-project call sites.
    init(emoji: String? = nil, imagePath: String? = nil,
         colorHex: String? = nil, monogram: String? = nil,
         size: CGFloat = 18) {
        self.emoji = emoji
        self.imagePath = imagePath
        self.colorHex = colorHex
        self.monogram = monogram
        self.size = size
    }

    // Custom images are read from disk once and cached: body re-evals are
    // frequent (every stream tick re-renders rows), and a per-eval
    // NSImage(contentsOfFile:) is exactly the kind of hidden I/O the
    // RenderWatch storm doctrine exists to keep out of view bodies.
    private static let imageCache = NSCache<NSString, NSImage>()

    private static func cachedImage(_ path: String) -> NSImage? {
        if let hit = imageCache.object(forKey: path as NSString) { return hit }
        guard let img = NSImage(contentsOfFile: path) else { return nil }
        imageCache.setObject(img, forKey: path as NSString)
        return img
    }

    private var accent: Color {
        guard let colorHex, !colorHex.isEmpty else { return Color.gray.opacity(0.6) }
        return Color(hex: colorHex)
    }

    var body: some View {
        Group {
            if let imagePath, !imagePath.isEmpty,
               let img = Self.cachedImage(imagePath) {
                Image(nsImage: img)
                    .resizable()
                    .scaledToFill()
                    .frame(width: size, height: size)
                    .clipShape(Circle())
            } else if let emoji, !emoji.isEmpty {
                Text(emoji)
                    .font(.system(size: size * 0.78))
                    .frame(width: size, height: size)
            } else {
                Circle()
                    .fill(accent)
                    .frame(width: size, height: size)
                    .overlay(
                        Text(monogram?.isEmpty == false ? monogram! : "?")
                            .font(.system(size: size * 0.42, weight: .semibold))
                            .foregroundStyle(.white)
                            .lineLimit(1)
                            .minimumScaleFactor(0.5)
                    )
            }
        }
        .accessibilityHidden(true) // decorative; the row label carries the name
    }
}
