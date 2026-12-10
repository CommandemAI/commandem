import AppKit
import os

/// INSTRUMENT (Mission m-ac920c5c): why a chat ref hover card did or did not
/// show. Trigger: the owner reports hover cards on internal links are not
/// showing, and nothing says why. This names the reason once per hover (not per
/// mouse move) in the unified log, category "ref-hover":
///   log show --last 1h --predicate 'subsystem == "com.scarcrux.commandem.menubar" AND category == "ref-hover"'
/// With COMMANDEM_TRACE_LINKS=1 the same line also goes to stderr. It changes no
/// behavior: every hook only reads state the hover path already has, and
/// os.Logger does not block the render path.
enum ChatRefHoverReason: String, Equatable {
    case shown
    /// HoverCardPolicy.suppressed: a menu is tracking, or one just closed and
    /// the mouse has not moved since.
    case suppressedByMenu = "suppressed_by_menu"
    /// No link under the pointer resolves to a ref target.
    case noRef = "no_ref"
    /// A Mission or task ref that MissionNameIndex does not know (the card says
    /// "Not in the loaded roadmap yet").
    case missionUnknown = "mission_unknown"
    /// The transcript window is not key.
    case windowNotKey = "window_not_key"
}

@MainActor
enum ChatRefHoverTrace {
    private static let log = Logger(subsystem: "com.scarcrux.commandem.menubar", category: "ref-hover")
    /// The last (reason, target) logged; a repeat is not logged again.
    private static var last: String?

    /// Pure: the reason a hover at this moment would not show a card, or shown.
    /// Order: no ref first (nothing to show), then the window, then the menu
    /// switch, then an unknown Mission (a card still shows, saying so).
    static func reason(hasRef: Bool, windowKey: Bool, suppressed: Bool,
                       kind: ChatRefKind?, missionKnown: Bool) -> ChatRefHoverReason {
        if !hasRef { return .noRef }
        if !windowKey { return .windowNotKey }
        if suppressed { return .suppressedByMenu }
        if kind == .mission || kind == .task, !missionKnown { return .missionUnknown }
        return .shown
    }

    /// The log line, without logging (tests read it).
    static func line(_ r: ChatRefHoverReason, target: ChatRefTarget?, menuDepth: Int) -> String {
        var s = "ref-hover: \(r.rawValue)"
        if let t = target { s += " target=\(t.kind.rawValue):\(t.value)" }
        if r == .suppressedByMenu { s += " menu_depth=\(menuDepth)" }
        return s
    }

    /// Logs once per hover: only when the reason or target changed since the
    /// last line. Returns whether it logged (tests).
    @discardableResult
    static func note(_ r: ChatRefHoverReason, target: ChatRefTarget?, menuDepth: Int? = nil) -> Bool {
        let key = r.rawValue + "|" + (target.map { $0.kind.rawValue + ":" + $0.value } ?? "")
        guard key != last else { return false }
        last = key
        let text = line(r, target: target, menuDepth: menuDepth ?? HoverCardPolicy.trackingDepth)
        log.notice("\(text, privacy: .public)")
        traceLinkEvent(text)
        return true
    }

    /// The pointer left the transcript: the next hover logs again.
    static func reset() { last = nil }

    static func missionKnown(_ t: ChatRefTarget?) -> Bool {
        guard let t, t.kind == .mission || t.kind == .task else { return true }
        return MissionNameIndex.lookup(t.value) != nil
    }
}
