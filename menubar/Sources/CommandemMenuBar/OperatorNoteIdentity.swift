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
    }

    /// (owner request) or the short address label; nil for the owner.
    var handle: String?
    /// An `AgentIconKind` identifier ("claude", "codex", ...). nil = unknown.
    var provider: String?
    /// A known role id from the note header. nil = no role (never guessed).
    var roleID: String?
    /// Set only when the sender's tab is currently open.
    var tab: TabTarget?
    var providerKind: AgentIconKind? {
        guard let provider else { return nil }
        let k = AgentIconKind.resolve(provider)
        return k == .unknown ? nil : k
    }

    var role: OperatorNoteRoles.Role? { OperatorNoteRoles.role(roleID) }

    /// "Developer · @handle"; the bare handle without a role.
    var title: String {
        let h = handle ?? "Agent"
        if let role { return role.title + " \u{00B7} " + h }
        return h
    }

    /// Stable string folded into the document's fragment cache key, so a role,
    /// provider, profile or tab-open change repaints the card.
    var cacheToken: String {
        "\(handle ?? ""):\(provider ?? ""):\(roleID ?? ""):\(tab?.preferenceKey ?? "")"
    }

    // MARK: Resolution

    /// Where live facts come from. Injectable so resolution is testable and
    /// the snapshot harness can show every state.
    struct Directory {
        var lookupAddress: (String) -> (provider: String, tab: TabTarget?)?

        @MainActor static var live: Directory {
            Directory(lookupAddress: { address in
                guard let chat = ChatRegistry.shared.runningChat(announceAddress: address) else { return nil }
                let provider = address.components(separatedBy: "@")[0]
                let ns = chat.registryPreferenceKey.isEmpty ? chat.registryProject : chat.registryPreferenceKey
                var tab: TabTarget?
                if !chat.registryProject.isEmpty, !ns.isEmpty, ChatTabStore.isOpen(namespace: ns) {
                    tab = TabTarget(project: chat.registryProject, preferenceKey: ns)
                }
                return (provider, tab)
            })
        }
    }

    /// Resolve a sender for `card`. Provider: the exact lane address (from the
    /// header when the label is an address, else the reply hint's current lane
    /// address); a bare @handle with no address resolves no provider. Role:
    /// the header's, only.
    nonisolated static func resolve(card: OperatorNoteCard, directory: Directory) -> OperatorNoteSender {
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
    nonisolated static func forRender(card: OperatorNoteCard, px: CGFloat) -> (sender: OperatorNoteSender, avatar: NSImage?) {
        if Thread.isMainThread {
            return MainActor.assumeIsolated {
                let s = resolve(card: card)
                return (s, OperatorNoteAvatar.dynamicImage(for: s, px: px))
            }
        }
        return (resolve(card: card, directory: Directory(lookupAddress: { _ in nil })), nil)
    }
}

/// ALL avatar drawing lives here. Role: the role robot (`MascotFace
/// .personaImage`) in a ring of the ROLE's color, the provider icon as a
/// corner badge. No role: the provider icon on a neutral disc. Images are cached per configuration
/// (main-thread only) and the appearance-following wrapper only blits.
@MainActor
enum OperatorNoteAvatar {
    private static var cache: [String: NSImage] = [:]
    #if DEBUG
    private(set) static var drawCountForTesting = 0
    #endif

    /// One fixed-appearance bitmap. Cached.
    static func image(for s: OperatorNoteSender, px: CGFloat, dark: Bool) -> NSImage {
        let key = "\(s.cacheToken)|\(px)|\(dark)"
        if let hit = cache[key] { return hit }
        #if DEBUG
        drawCountForTesting += 1
        #endif
        let img = draw(s, px: px, dark: dark)
        if cache.count > 256 { cache.removeAll() }
        cache[key] = img
        return img
    }

    /// Appearance-following image for text attachments and SwiftUI: picks the
    /// cached light/dark bitmap at draw time.
    static func dynamicImage(for s: OperatorNoteSender, px: CGFloat) -> NSImage {
        let light = image(for: s, px: px, dark: false)
        let dark = image(for: s, px: px, dark: true)
        return NSImage(size: NSSize(width: px, height: px), flipped: false) { rect in
            let isDark = NSAppearance.currentDrawing().bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
            (isDark ? dark : light).draw(in: rect)
            return true
        }
    }

    /// Which face the sender gets (testable without drawing).
    enum Face: Equatable { case role(String), provider(AgentIconKind), neutral }
    static func face(for s: OperatorNoteSender) -> Face {
        if let role = s.role { return .role(role.id) }
        if let p = s.providerKind { return .provider(p) }
        return .neutral
    }

    private static func draw(_ s: OperatorNoteSender, px: CGFloat, dark: Bool) -> NSImage {
        let face = face(for: s)
        let glyph = s.providerKind.map { AgentIconImages.image(for: $0) }
        let neutral: NSColor = dark ? NSColor(white: 0.30, alpha: 1) : NSColor(white: 0.80, alpha: 1)
        let ink: NSColor = dark ? .white : NSColor(white: 0.15, alpha: 1)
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
                if let glyph { badge(glyph, in: rect, dark: dark, ink: ink) }
            case .provider:
                neutral.setFill(); NSBezierPath(ovalIn: disc).fill()
                if let glyph { tinted(glyph, ink).draw(in: disc.insetBy(dx: px * 0.24, dy: px * 0.24)) }
            case .neutral:
                neutral.setFill(); NSBezierPath(ovalIn: disc).fill()
                symbol("terminal", px: px * 0.46, ink).map { $0.draw(in: centered($0.size, in: rect)) }
            }
            return true
        }
    }

    private static func badge(_ glyph: NSImage, in rect: NSRect, dark: Bool, ink: NSColor) {
        let b = rect.width * 0.46
        let br = NSRect(x: rect.maxX - b, y: rect.minY, width: b, height: b)
        (dark ? NSColor(white: 0.14, alpha: 1) : .white).setFill()
        NSBezierPath(ovalIn: br).fill()
        NSColor(white: dark ? 1 : 0, alpha: 0.25).setStroke()
        let o = NSBezierPath(ovalIn: br.insetBy(dx: 0.25, dy: 0.25)); o.lineWidth = 0.5; o.stroke()
        tinted(glyph, ink).draw(in: br.insetBy(dx: b * 0.2, dy: b * 0.2))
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
