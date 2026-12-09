import AppKit

// PathemAvailability reports whether the Pathem file manager is installed, so
// the row context menu can offer "Open with Pathem" only when it's present
// (unlike Terminal/VS Code, which are near-universal and fail with a message).
// Detection is by bundle id via LaunchServices, so it finds Pathem wherever it
// lives (/Applications, ~/Applications, a dev build) - not a hardcoded path.
enum PathemAvailability {
    static let bundleID = "com.scarcrux.pathem"

    // CACHED with a slow TTL. The original claim here -- "recomputed on each
    // menu build (when it opens); the lookup is cached by the OS and cheap" --
    // was refuted by the 2026-07-26 stall sample: a .contextMenu closure is
    // evaluated during ROW RENDER (eager, like Menu), so this ran a
    // LaunchServices lookup (_LSCopyBundleURLWithIdentifier) per sidebar row
    // per render -- the blocking-call-in-render class. The TTL keeps the
    // original goal (installing Pathem surfaces without a relaunch, within a
    // minute) with at most one lookup per interval.
    private static var cached: (value: URL?, at: Date)?
    private static let ttl: TimeInterval = 60
    static var applicationURL: URL? {
        if let c = cached, Date().timeIntervalSince(c.at) < ttl { return c.value }
        let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: bundleID)
        cached = (url, Date())
        return url
    }
    static var isInstalled: Bool { applicationURL != nil }

    enum HandoffVerb: String {
        case open      // navigate into a directory
        case reveal    // show a file in its folder, selected
        case preview
    }

    struct HandoffRequest: Equatable {
        let url: URL
        let applicationURL: URL
    }

    /// One URL contract shared with Pathem's CLI. URLComponents owns escaping
    /// so spaces, `#`, `?`, and Unicode remain path data.
    static func handoffURL(_ verb: HandoffVerb, path: String) -> URL? {
        var components = URLComponents()
        components.scheme = "pathem"
        components.host = verb.rawValue
        components.queryItems = [URLQueryItem(name: "path", value: path)]
        return components.url
    }

    static func handoffRequest(_ verb: HandoffVerb, path: String,
                               applicationURL: URL) -> HandoffRequest? {
        guard let url = handoffURL(verb, path: path) else { return nil }
        return HandoffRequest(url: url, applicationURL: applicationURL)
    }
}
