import AppKit
import Foundation
import SwiftUI

// Who sent an operator note, as far as the app can HONESTLY tell. Presentation
// only: nothing here reaches an agent, and every field that cannot be resolved
// stays nil so the card falls back instead of inventing a persona.
//
// Wire facts: a delivered note carries the sender's `@handle` (or exact
// provider@lane address) and, since the Role setting, an optional
// ` as <role>` in its header (`[operator from @name as developer]`). The role
// comes from the sending TAB's Role (tab context menu -> COMMANDEM_CHAT_ROLE ->
// `announce`) or an explicit `announce --role`; it is never inferred.

/// Per-tab Role preference. Keyed by the tab's own namespace (its preference
/// key, or the project for a single-tab pane) so closing a tab purges it with
/// the rest of the tab's identity prefs (`ChatTabStore.purgePreferences`).
/// A direct UserDefaults read, never an @AppStorage subscription.
enum ChatTabRolePrefs {
    static let envKey = "COMMANDEM_CHAT_ROLE"
    private static let prefix = "commandem.chatTabRole."

    static func key(project: String, preferenceKey: String) -> String {
        prefix + (preferenceKey.isEmpty ? project : preferenceKey)
    }

    /// The tab's role id, or nil. A stored value that is not a known role is
    /// treated as none (a hand-edited default must never reach the wire).
    static func role(project: String, preferenceKey: String) -> String? {
        guard let v = TestPrefsOverride.defaults.string(forKey: key(project: project, preferenceKey: preferenceKey)),
              MascotPersona.roleIDs.contains(v) else { return nil }
        return v
    }

    /// The chat process environment for a tab: the role when one is set, else
    /// the variable is removed (a stale inherited value never leaks through).
    static func export(into env: inout [String: String], project: String, preferenceKey: String) {
        env.removeValue(forKey: envKey)
        if let role = role(project: project, preferenceKey: preferenceKey) { env[envKey] = role }
    }

    static func setRole(_ id: String?, project: String, preferenceKey: String) {
        let k = key(project: project, preferenceKey: preferenceKey)
        if let id, MascotPersona.roleIDs.contains(id) {
            TestPrefsOverride.defaults.set(id, forKey: k)
        } else {
            TestPrefsOverride.defaults.removeObject(forKey: k)
        }
    }
}

/// The "Role" submenu of the chat tab's context menu: None plus the seven
/// roles, the current one checked. Pure descriptors; the tab owner supplies
/// `select`, which persists and reports.
enum ChatTabRoleMenu {
    struct ID: ContextMenuActionID, Hashable {
        let role: String?
        var menuIdentifier: String { "chat.tab.context.role." + (role ?? "none") }
    }

    static func title(for id: String) -> String { OperatorNoteRoles.role(id)?.title ?? id }

    static func entry(current: String?, select: @escaping (String?) -> Void) -> ContextMenuEntry<ID> {
        var items: [ContextMenuEntry<ID>] = [
            .action(ContextMenuAction(id: ID(role: nil), title: "None", checked: current == nil) { select(nil) }),
            .separator,
        ]
        for role in OperatorNoteRoles.table {
            items.append(.action(ContextMenuAction(id: ID(role: role.id), title: role.title,
                                                   checked: current == role.id) { select(role.id) }))
        }
        return .submenu(title: "Role", items: items)
    }
}

/// One table; add a role by adding a row. Ids are the lowercase role ids the
/// mascot persona renderer and `internal/announce.Roles` share.
enum OperatorNoteRoles {
    struct Role: Equatable {
        let id: String
        let title: String
        var color: NSColor { MascotPersona.tint(id) }
    }
    static let table: [Role] = MascotPersona.roleIDs.map { id in
        Role(id: id, title: id.prefix(1).uppercased() + id.dropFirst())
    }
    static func role(_ id: String?) -> Role? {
        guard let id else { return nil }
        return table.first { $0.id == id }
    }
}

/// The sender as the card presents it. Equatable value; no live references.
struct OperatorNoteSender: Equatable {

    /// The sender's tab, for the "go to this tab" link.
    struct TabTarget: Equatable {
        let project: String
        let preferenceKey: String
        var caption: String? = nil
    }

    /// The owner's display identity, read from the profile prefs (see
    /// `UserProfilePrefs`). Present only for an owner-signed note.
    struct OwnerProfile: Equatable {
        var name: String = ""
        var emoji: String = ""
        var colorHex: String = ""
        /// The macOS profile picture (cached; never fetched on a render path).
        var picture: NSImage?
        static func == (a: OwnerProfile, b: OwnerProfile) -> Bool {
            a.name == b.name && a.emoji == b.emoji && a.colorHex == b.colorHex && a.picture === b.picture
        }
        /// One or two uppercase initials; nil when there is no name.
        var initials: String? {
            let parts = name.split(whereSeparator: { $0.isWhitespace })
            guard !parts.isEmpty else { return nil }
            let letters = parts.count == 1 ? [parts[0]] : [parts[0], parts[parts.count - 1]]
            return letters.compactMap { $0.first.map { String($0).uppercased() } }.joined()
        }
    }

    /// (owner request) or the short address label; nil for the owner.
    var handle: String?
    /// Non-nil marks the owner as the sender (a person, not an agent).
    var owner: OwnerProfile?
    var isOwner: Bool { owner != nil }
    /// An `AgentIconKind` identifier ("claude", "codex", ...). nil = unknown.
    var provider: String?
    /// A known role id from the note header. nil = no role (never guessed).
    var roleID: String?
    /// Set only when the sender's tab is currently open.
    var tab: TabTarget?
    /// Commandem itself (a bare `[operator]` system notice): a quiet neutral identity, no tab, no provider.
    var isSystem = false
    var providerKind: AgentIconKind? {
        guard let provider else { return nil }
        let k = AgentIconKind.resolve(provider)
        return k == .unknown ? nil : k
    }

    var role: OperatorNoteRoles.Role? { OperatorNoteRoles.role(roleID) }

    /// "Developer · @handle"; the bare handle without a role.
    var title: String {
        if let owner {
            let n = owner.name.trimmingCharacters(in: .whitespaces)
            return n.isEmpty ? "You" : n + " (you)"
        }
        if isSystem { return OperatorNoteCard.systemLabel }
        let h = handle ?? "Agent"
        let identity = tab?.caption.map { $0 + " · " + h } ?? h
        if let role { return tab?.caption.map { $0 + " · " + role.title + " · " + h } ?? role.title + " · " + h }
        return identity
    }

    /// Stable string folded into the document's fragment cache key, so a role,
    /// provider, profile or tab-open change repaints the card.
    var cacheToken: String {
        (isSystem ? "system:" : "") + "\(handle ?? ""):\(provider ?? ""):\(roleID ?? ""):\(tab?.preferenceKey ?? ""):\(tab?.caption ?? "")"
            + (owner.map { ":owner:\($0.name):\($0.emoji):\($0.colorHex):\($0.picture == nil ? 0 : 1)" } ?? "")
    }

    // MARK: Resolution

    /// Where live facts come from. Injectable so resolution is testable and
    /// the snapshot harness can show every state.
    struct Directory {
        var lookupAddress: (String) -> (provider: String, tab: TabTarget?)?
        /// The owner's profile. One UserDefaults read per card resolve (a
        /// cached in-memory lookup, not file IO); the result is then cached
        /// with the fragment/avatar, so no render path re-reads it.
        var ownerProfile: () -> OwnerProfile = { OwnerProfile() }

        @MainActor static var live: Directory {
            Directory(lookupAddress: { address in
                guard let chat = ChatRegistry.shared.runningChat(announceAddress: address) else { return nil }
                let provider = address.components(separatedBy: "@")[0]
                let ns = chat.registryPreferenceKey.isEmpty ? chat.registryProject : chat.registryPreferenceKey
                var tab: TabTarget?
                if !chat.registryProject.isEmpty, !ns.isEmpty, ChatTabStore.isOpen(namespace: ns) {
                    tab = TabTarget(project: chat.registryProject, preferenceKey: ns,
                        caption: ChatTabCaptionPrefs.presentationCaption(project: chat.registryProject, namespace: ns, agent: chat.registryAgent))
                }
                return (provider, tab)
            }, ownerProfile: {
                let d = TestPrefsOverride.defaults
                // App profile name wins; else the macOS full name. Picture is
                // the cached macOS one (nil until its one-time load lands).
                let appName = d.string(forKey: UserProfilePrefs.nameKey) ?? ""
                return OwnerProfile(name: appName.isEmpty ? OwnerMacProfile.fullName : appName,
                                    emoji: d.string(forKey: UserProfilePrefs.emojiKey) ?? "",
                                    colorHex: d.string(forKey: UserProfilePrefs.colorKey) ?? "",
                                    picture: OwnerMacProfile.cached)
            })
        }
    }

    /// Resolve a sender for `card`. Provider: the exact lane address (from the
    /// header when the label is an address, else the reply hint's current lane
    /// address); a bare @handle with no address resolves no provider. Role:
    /// the header's, only.
    nonisolated static func resolve(card: OperatorNoteCard, directory: Directory) -> OperatorNoteSender {
        if card.fromOwner {
            return OperatorNoteSender(handle: nil, owner: directory.ownerProfile())
        }
        if card.isSystem { return OperatorNoteSender(handle: card.senderLabel, isSystem: true) }
        let label = card.senderLabel
        let address = card.laneAddress ?? (label.hasPrefix("@") ? nil : label)
        var s = OperatorNoteSender(handle: card.displayLabel, roleID: card.roleID)
        if let address {
            let provider = address.components(separatedBy: "@")[0]
            if AgentIconKind.resolve(provider) != .unknown { s.provider = provider }
            if let live = directory.lookupAddress(address) {
                s.provider = live.provider
                s.tab = live.tab
            }
        }
        return s
    }

    /// Live resolution (open tabs, owner profile). Main actor.
    @MainActor
    static func resolve(card: OperatorNoteCard) -> OperatorNoteSender { resolve(card: card, directory: .live) }

    /// The row/document entry point: nil when `m` is not an operator-note card.
    @MainActor
    static func resolve(for m: CommandemChat.ChatMessage, directory: Directory) -> OperatorNoteSender? {
        OperatorNoteCard.card(for: m).map { resolve(card: $0, directory: directory) }
    }

    @MainActor
    static func resolve(for m: CommandemChat.ChatMessage) -> OperatorNoteSender? {
        resolve(for: m, directory: .live)
    }

    /// For the (nonisolated) document builder: live + avatar on the main
    /// thread, which is where documents are built; elsewhere the offline
    /// header facts only and no avatar, never a crash.
    nonisolated static func forRender(card: OperatorNoteCard, px: CGFloat,
                                      level: ChatColourLevel = .calm,
                                      providerSeeds: ProviderSeedContext = .production) -> (sender: OperatorNoteSender, avatar: NSImage?) {
        if Thread.isMainThread {
            return MainActor.assumeIsolated {
                let s = resolve(card: card)
                return (s, OperatorNoteAvatar.dynamicImage(for: s, px: px, level: level, providerSeeds: providerSeeds))
            }
        }
        return (resolve(card: card, directory: Directory(lookupAddress: { _ in nil })), nil)
    }
}

/// A note sender's avatar inside the transcript document. Its OWN attachment type so the history seal can
/// admit it by name (ChatHistoryViewport.sealNativeBody): a plain NSTextAttachment made the seal refuse the
/// whole body ("unsupported-attribute key=NSAttachment"), so a restored session that held one note never
/// installed a source projection and older history stopped paging (seen end to end in
/// RestoredHistoryAppKitPagingTests, 2026-11-13). The image and bounds are set once, at creation, and the
/// instance is never mutated afterwards; the seal keeps it by identity like the decoration objects.
final class NoteAvatarAttachment: NSTextAttachment {
    convenience init(image: NSImage, side: CGFloat, baseline: CGFloat) {
        self.init(data: nil, ofType: nil)
        self.image = image
        bounds = CGRect(x: 0, y: baseline, width: side, height: side)
    }
}

/// ALL avatar drawing lives here. Role: the role robot (`MascotFace
/// .personaImage`) in a ring of the ROLE's color, the provider icon as a
/// corner badge. No role: the provider icon on a neutral disc. Images are cached per configuration
/// (main-thread only) and the appearance-following wrapper only blits.
@MainActor
enum OperatorNoteAvatar {
    private static var cache: [String: NSImage] = [:]
    private static var dynamicCache: [String: NSImage] = [:]
    // Shape-only normalized bounds; finite provider kinds, independent of tint.
    // Prepared once on an avatar cache miss, never scanned inside its drawer.
    private static var providerInkBounds: [AgentIconKind: CGRect] = [:]
    #if DEBUG
    private(set) static var drawCountForTesting = 0
    #endif

    /// One fixed-appearance bitmap. Cached.
    static func image(for s: OperatorNoteSender, px: CGFloat, dark: Bool,
                      level: ChatColourLevel = .calm,
                      providerSeeds: ProviderSeedContext = .production) -> NSImage {
        let palette = TranscriptPalette.current(dark: dark, providerSeeds: providerSeeds)
        let key = "\(s.cacheToken)|\(px)|\(dark)|\(level.rawValue)|\(palette.key)"
        if let hit = cache[key] { return hit }
        #if DEBUG
        drawCountForTesting += 1
        #endif
        let drawn = draw(s, px: px, dark: dark, level: level, palette: palette)
        let geminiRing = face(for: s) == .provider(.gemini) && level.atLeast(.balanced)
        // An exceptional raster allocation failure must not cache the gradient
        // drawing handler. Degrade to the existing prepared monochrome glyph.
        let img = geminiRing ? (AgentIconImages.rasterized(drawn)
            ?? AgentIconImages.paintedImage(for: .gemini, ink: palette.color(.agentGemini))) : drawn
        if cache.count >= 256 { cache.removeAll() }
        cache[key] = img
        return img
    }

    /// Appearance-following image for text attachments and SwiftUI: picks the
    /// cached light/dark bitmap at draw time.
    static func dynamicImage(for s: OperatorNoteSender, px: CGFloat,
                             level: ChatColourLevel = .calm,
                             providerSeeds: ProviderSeedContext = .production) -> NSImage {
        let light = image(for: s, px: px, dark: false, level: level, providerSeeds: providerSeeds)
        let dark = image(for: s, px: px, dark: true, level: level, providerSeeds: providerSeeds)
        let lightKey = TranscriptPalette.current(dark: false, providerSeeds: providerSeeds).key
        let darkKey = TranscriptPalette.current(dark: true, providerSeeds: providerSeeds).key
        let key = "\(s.cacheToken)|\(px)|\(level.rawValue)|\(providerSeeds.rawValue)|\(lightKey)|\(darkKey)"
        if let hit = dynamicCache[key] { return hit }
        let image = NSImage(size: NSSize(width: px, height: px), flipped: false) { rect in
            let isDark = NSAppearance.currentDrawing().bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
            (isDark ? dark : light).draw(in: rect)
            return true
        }
        if dynamicCache.count >= 256 { dynamicCache.removeAll() }
        dynamicCache[key] = image
        return image
    }

    /// Which face the sender gets (testable without drawing).
    enum Face: Equatable { case role(String), provider(AgentIconKind), neutral, owner
        /// Commandem's own automatic notes (slot job, Lookout, squadron, relaunch): the app's mascot mark.
        case system
    }
    /// Avatar edge in points: 30 (was 26). Chosen so the seven role robots
    /// resolve their distinct antennae/visors (the ring and corner badge scale
    /// from this) while the header line stays one tidy ~34pt row; 32 pushed the
    /// header past the bubble's line rhythm.
    static let cardSide: CGFloat = 30

    static func face(for s: OperatorNoteSender) -> Face {
        if s.isOwner { return .owner }
        if s.isSystem { return .system }
        if let role = s.role { return .role(role.id) }
        if let p = s.providerKind { return .provider(p) }
        return .neutral
    }

    private static func draw(_ s: OperatorNoteSender, px: CGFloat, dark: Bool,
                             level: ChatColourLevel, palette: TranscriptPalette) -> NSImage {
        let face = face(for: s)
        let neutral: NSColor = dark ? NSColor(white: 0.30, alpha: 1) : NSColor(white: 0.80, alpha: 1)
        let ink: NSColor = dark ? .white : NSColor(white: 0.15, alpha: 1)
        let badgeGround: NSColor = dark ? NSColor(white: 0.14, alpha: 1) : .white
        // Prepared once at cache miss, never recoloured/allocated in the drawer.
        let glyph = s.providerKind.map { ProviderGlyphPaint.image(for: $0, palette: palette,
            level: level, background: neutral, neutral: ink) }
        let badgeGlyph = s.providerKind.map { ProviderGlyphPaint.image(for: $0, palette: palette,
            level: level, background: badgeGround, neutral: ink) }
        let ring = face == .provider(.gemini) && level.atLeast(.balanced)
            ? ProviderIdentityPalette.gradientPaint(on: neutral, minimum: 3) : nil
        let providerBounds: CGRect?
        if case let .provider(kind) = face, let glyph {
            providerBounds = opticalBounds(for: kind, image: glyph)
        } else { providerBounds = nil }
        return NSImage(size: NSSize(width: px, height: px), flipped: false) { rect in
            let disc = rect.insetBy(dx: px * 0.04, dy: px * 0.04)
            switch face {
            case .role(let id):
                let ring = max(1.5, px * 0.07)
                NSGraphicsContext.saveGraphicsState()
                NSBezierPath(ovalIn: disc).addClip()
                MascotFace.personaImage(roleID: id, px: px, dark: dark).draw(in: rect)
                NSGraphicsContext.restoreGraphicsState()
                MascotPersona.tint(id).setStroke()
                let r = NSBezierPath(ovalIn: disc.insetBy(dx: ring / 2, dy: ring / 2))
                r.lineWidth = ring
                r.stroke()
                if let badgeGlyph { badge(badgeGlyph, in: rect, dark: dark) }
            case .owner:
                let p = s.owner ?? OperatorNoteSender.OwnerProfile()
                let base: NSColor = p.colorHex.isEmpty ? .controlAccentColor : (NSColor(hex: p.colorHex) ?? .controlAccentColor)
                base.withAlphaComponent(p.emoji.isEmpty || p.picture != nil ? 1 : 0.18).setFill()
                NSBezierPath(ovalIn: disc).fill()
                if let pic = p.picture {
                    NSGraphicsContext.saveGraphicsState()
                    NSBezierPath(ovalIn: disc).addClip()
                    pic.draw(in: disc, from: .zero, operation: .sourceOver, fraction: 1)
                    NSGraphicsContext.restoreGraphicsState()
                } else if !p.emoji.isEmpty {
                    drawText(p.emoji, size: px * 0.56, color: ink, in: rect)
                } else if let initials = p.initials {
                    drawText(initials, size: px * (initials.count > 1 ? 0.40 : 0.50), color: .white, in: rect, weight: .semibold)
                } else {
                    // No profile: the person glyph on the accent disc.
                    symbol("person.fill", px: px * 0.52, .white).map { $0.draw(in: centered($0.size, in: rect)) }
                }
            case .provider:
                neutral.setFill(); NSBezierPath(ovalIn: disc).fill()
                if let ring {
                    let annulus = NSBezierPath(ovalIn: disc)
                    annulus.appendOval(in: disc.insetBy(dx: px * 0.07, dy: px * 0.07))
                    annulus.windingRule = .evenOdd
                    ring.draw(in: annulus)
                }
                if let glyph {
                    let ink = providerBounds ?? CGRect(x: 1.0 / 16, y: 1.0 / 16, width: 14.0 / 16, height: 14.0 / 16)
                    let canvasSide = px * 0.60 / max(ink.width, ink.height)
                    let canvas = NSRect(x: rect.midX - ink.midX * canvasSide,
                                        y: rect.midY - ink.midY * canvasSide,
                                        width: canvasSide, height: canvasSide)
                    glyph.draw(in: canvas)
                }
            case .system:
                // The resting mascot on its icon plate (the same asset as the app icon), cached by
                // MascotFace; the drawer only blits. A hairline keeps the dark plate edged on dark bubbles.
                let plate = rect.insetBy(dx: px * 0.02, dy: px * 0.02)
                MascotFace.image(.resting, form: .icon, px: px).draw(in: plate)
                NSColor(white: dark ? 1 : 0, alpha: 0.18).setStroke()
                let edge = NSBezierPath(roundedRect: plate.insetBy(dx: 0.25, dy: 0.25),
                                        xRadius: px * 0.22, yRadius: px * 0.22)
                edge.lineWidth = 0.5; edge.stroke()
            case .neutral:
                neutral.setFill(); NSBezierPath(ovalIn: disc).fill()
                symbol("terminal", px: px * 0.46, ink).map { $0.draw(in: centered($0.size, in: rect)) }
            }
            return true
        }
    }

    /// The prepared glyph raster supplies optical bounds even for finite text
    /// fallbacks (Copilot CP), whose ink does not fill the vector template box.
    /// Bitmap scan rows run top to bottom; NSImage drawing coordinates run up.
    private static func opticalBounds(for kind: AgentIconKind, image: NSImage) -> CGRect? {
        if let cached = providerInkBounds[kind] { return cached }
        let bitmap = (image.representations.first as? NSBitmapImageRep)
            ?? image.tiffRepresentation.flatMap(NSBitmapImageRep.init(data:))
        guard let bitmap, bitmap.pixelsWide > 0, bitmap.pixelsWide <= 256,
              bitmap.pixelsHigh > 0, bitmap.pixelsHigh <= 256 else { return nil }
        var minX = bitmap.pixelsWide, minY = bitmap.pixelsHigh, maxX = -1, maxY = -1
        for y in 0..<bitmap.pixelsHigh { for x in 0..<bitmap.pixelsWide {
            guard let color = bitmap.colorAt(x: x, y: y), color.alphaComponent > 0.95 else { continue }
            minX = min(minX, x); maxX = max(maxX, x)
            minY = min(minY, y); maxY = max(maxY, y)
        } }
        guard maxX >= minX, maxY >= minY else { return nil }
        let width = CGFloat(bitmap.pixelsWide), height = CGFloat(bitmap.pixelsHigh)
        let bounds = CGRect(x: CGFloat(minX) / width, y: 1 - CGFloat(maxY + 1) / height,
                            width: CGFloat(maxX - minX + 1) / width,
                            height: CGFloat(maxY - minY + 1) / height)
        providerInkBounds[kind] = bounds
        return bounds
    }

    private static func badge(_ glyph: NSImage, in rect: NSRect, dark: Bool) {
        let b = rect.width * 0.46
        let br = NSRect(x: rect.maxX - b, y: rect.minY, width: b, height: b)
        (dark ? NSColor(white: 0.14, alpha: 1) : .white).setFill()
        NSBezierPath(ovalIn: br).fill()
        NSColor(white: dark ? 1 : 0, alpha: 0.25).setStroke()
        let o = NSBezierPath(ovalIn: br.insetBy(dx: 0.25, dy: 0.25)); o.lineWidth = 0.5; o.stroke()
        glyph.draw(in: br.insetBy(dx: b * 0.2, dy: b * 0.2))
    }

    private static func drawText(_ s: String, size: CGFloat, color: NSColor, in rect: NSRect,
                                 weight: NSFont.Weight = .regular) {
        let a = NSAttributedString(string: s, attributes: [
            .font: NSFont.systemFont(ofSize: size, weight: weight), .foregroundColor: color])
        let sz = a.size()
        a.draw(at: NSPoint(x: rect.midX - sz.width / 2, y: rect.midY - sz.height / 2))
    }

    private static func symbol(_ name: String, px: CGFloat, _ color: NSColor) -> NSImage? {
        NSImage(systemSymbolName: name, accessibilityDescription: nil)?
            .withSymbolConfiguration(.init(pointSize: px, weight: .semibold)).map { tinted($0, color) }
    }

    private static func centered(_ size: NSSize, in rect: NSRect) -> NSRect {
        NSRect(x: rect.midX - size.width / 2, y: rect.midY - size.height / 2, width: size.width, height: size.height)
    }

    private static func tinted(_ i: NSImage, _ c: NSColor) -> NSImage {
        NSImage(size: i.size, flipped: false) { r in
            i.draw(in: r)
            c.set()
            r.fill(using: .sourceAtop)
            return true
        }
    }
}
