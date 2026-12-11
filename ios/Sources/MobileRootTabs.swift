import Foundation

/// The root destinations of the phone and tablet shell: the shared layout,
/// Needs you / Chats / Fleet / Bridge in that order. Ids and order mirror
/// `app_tabs` in contract/vocab.json; labels mirror `app_tab_labels`. Owner
/// decision 2026-12-01: Bridge is the fourth tab on iOS, Android and web.
/// vocab.json lists it today only under `web_extra_sections`, so the table
/// here carries it until `app_tabs` does.
enum MobileRootTab: String, CaseIterable, Identifiable {
    case needsYou = "needs_you"
    case chats
    case fleet
    case bridge

    var id: String { rawValue }

    /// The Needs you badge: pending reviews and approvals plus the owner steps
    /// still waiting. Counts come from the Mac; this only adds them.
    static func needsYouBadge(reviews: Int, steps: Int) -> Int { reviews + steps }

    var label: String {
        switch self {
        case .needsYou: "Needs you"
        case .chats: "Chats"
        case .fleet: "Fleet"
        case .bridge: "Bridge"
        }
    }

    var symbol: String {
        switch self {
        case .needsYou: "bell.badge"
        case .chats: "bubble.left.and.bubble.right"
        case .fleet: "point.3.connected.trianglepath.dotted"
        case .bridge: "gauge.with.dots.needle.bottom.50percent"
        }
    }

    /// Resolves an id from a persisted gesture binding or a debug seam.
    /// Bindings saved before the shared layout name the old five tabs; those
    /// state files evolve additively, so the old ids still resolve:
    /// status and the inbox are Needs you, chat is Chats, and the roadmap now
    /// lives under Fleet (the project page).
    init?(shortcutID: String) {
        switch shortcutID {
        case "status", "approvals": self = .needsYou
        case "chat": self = .chats
        case "roadmap": self = .fleet
        default:
            guard let tab = MobileRootTab(rawValue: shortcutID) else { return nil }
            self = tab
        }
    }
}
