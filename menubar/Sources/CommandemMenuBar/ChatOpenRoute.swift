import AppKit
import Foundation

/// commandem://chat/open?lane=<@name | lane key | provider@UUID> selects the
/// lane's project and focuses its chat tab. Parsing and link rendering are pure;
/// resolution is Go (`announce name resolve`) and runs off the render path.
enum ChatOpenRoute {
    static func isChatOpen(_ url: URL) -> Bool {
        url.scheme == "commandem" && url.host == "chat"
            && url.pathComponents.filter { $0 != "/" } == ["open"]
    }

    /// The decoded lane reference, or nil when the URL is not a chat/open link
    /// or names no lane.
    static func laneRef(_ url: URL) -> String? {
        guard isChatOpen(url),
              let value = URLComponents(url: url, resolvingAgainstBaseURL: false)?
                .queryItems?.first(where: { $0.name == "lane" })?.value
        else { return nil }
        let ref = value.trimmingCharacters(in: .whitespacesAndNewlines)
        return ref.isEmpty ? nil : ref
    }

    /// Builds the link for a lane reference (percent-encoded).
    static func url(forLane ref: String) -> URL? {
        var comps = URLComponents()
        comps.scheme = "commandem"
        comps.host = "chat"
        comps.path = "/open"
        comps.queryItems = [URLQueryItem(name: "lane", value: ref)]
        return comps.url
    }

    struct Target: Equatable {
        let project: String
        let preferenceKey: String
    }

    /// Decodes `announce name resolve --json`; nil for anything else.
    static func target(fromResolveJSON data: Data) -> Target? {
        struct Wire: Decodable {
            struct Lane: Decodable { let project: String; let preference_key: String }
            let lane: Lane
        }
        guard let wire = try? JSONDecoder().decode(Wire.self, from: data),
              !wire.lane.project.isEmpty, !wire.lane.preference_key.isEmpty else { return nil }
        return Target(project: wire.lane.project, preferenceKey: wire.lane.preference_key)
    }

    static func notFoundMessage(_ ref: String) -> String {
        "Chat lane \(ref) was not found. It may have been closed or renamed."
    }

    // Raw commandem://chat/open?lane=... text in prose. The tail stops at
    // whitespace and the closing characters prose wraps a URL in.
    private static let linkPattern = try? NSRegularExpression(
        pattern: #"commandem://chat/open\?lane=[^\s)\]>"'<`]+"#)

    /// Makes each raw chat/open URL in `out` a clickable link. Text that is
    /// already a link is left alone, and a URL that does not parse to a lane
    /// stays plain. Clicks reach the app's onOpenURL, so no handler is wired here.
    static func linkify(_ out: NSMutableAttributedString) {
        guard out.length > 0, let re = linkPattern else { return }
        let text = out.string
        guard text.contains("commandem://chat/open") else { return }
        var hits: [(NSRange, URL)] = []
        re.enumerateMatches(in: text, range: NSRange(location: 0, length: out.length)) { m, _, _ in
            guard let m, out.attribute(.link, at: m.range.location, effectiveRange: nil) == nil,
                  let r = Range(m.range, in: text) else { return }
            var raw = String(text[r])
            while let last = raw.last, ".,;:!?".contains(last) { raw.removeLast() }
            guard let url = URL(string: raw), laneRef(url) != nil else { return }
            hits.append((NSRange(location: m.range.location, length: (raw as NSString).length), url))
        }
        for (range, url) in hits {
            out.addAttributes([.link: url,
                               .foregroundColor: NSColor.linkColor,
                               .underlineStyle: NSUnderlineStyle.single.rawValue,
                               .underlineColor: NSColor.tertiaryLabelColor], range: range)
        }
    }

    /// Resolves in Go off the main actor, then selects the project and tab.
    /// A reference the resolver cannot place, or a tab that is no longer open,
    /// flashes the not-found message and moves nothing.
    @MainActor
    static func open(ref: String, model: CommandemModel) {
        Task { @MainActor in
            let result = await CommandemExec.capture(
                commandemPath: model.commandemPath, ["announce", "name", "resolve", ref, "--json"])
            guard result.ok, let target = target(fromResolveJSON: Data(result.output.utf8)),
                  model.projects.contains(where: { $0.name == target.project }) else {
                model.flash(notFoundMessage(ref))
                return
            }
            if !ChatTabRouting.open(project: target.project, preferenceKey: target.preferenceKey, model: model) {
                model.flash(notFoundMessage(ref))
            }
        }
    }
}
