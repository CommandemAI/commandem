import AppKit
import SwiftUI

// Chat: Mission, commit and lane references become links with hover cards
// (Mission m-539f655a).
//
// Render-path rules (docs/render-performance.md):
//  - The links are attribute runs in the ONE transcript document; there is no
//    per-row view.
//  - Detection is a pure pass over prose text. It reads only in-memory caches
//    (known lane names); it never runs a subprocess or reads a file.
//  - Facts for a hover card come from ChatRefCache, filled by a background
//    resolver. The render and the hover read the cache only; a missing entry
//    shows a "Looking up" card and schedules a lookup that never blocks.
//  - Hover is paint-only: a floating click-through panel. It changes no text
//    layout, writes no preference and keeps no hot property in a body.
// Mission and task ids are linked by MissionNameIndex (existing); this file
// adds commits, branches and lanes, and the cards for all five kinds.

enum ChatRefKind: String, Equatable { case mission, task, commit, branch, lane }

struct ChatRefMatch: Equatable {
    let kind: ChatRefKind
    let range: NSRange
    let value: String
}

enum ChatRefDetector {
    /// 7 to 40 hex, not glued to a word, path, URL query, UUID or `0x` literal.
    static let commitPattern = try? NSRegularExpression(
        pattern: #"(?<![\w/.\-@#:=])([0-9a-f]{7,40})(?![\w/\-]|\.\w)"#)
    static let branchPattern = try? NSRegularExpression(
        pattern: #"(?<![\w/.\-@:])((?:agent|land)/[A-Za-z0-9._\-/]*[A-Za-z0-9])(?![\w/\-]|\.\w)"#)
    static let lanePattern = try? NSRegularExpression(
        pattern: #"(?<![\w@/.\-])@([A-Za-z0-9][A-Za-z0-9_\-]*[A-Za-z0-9])(?![\w@/\-])"#)
    /// `main` is also an ordinary word, so it links only in inline code, as
    /// `origin/main`, or after "on/onto/into/to/from" at the end of a clause.
    static let mainPattern = try? NSRegularExpression(
        pattern: #"(?<![\w/.\-@])(?:(origin/)?main)(?![\w/\-]|\.\w)"#)

    /// All new-kind references in `text`. `isCode` says whether a character
    /// index sits in inline code; `knownLanes` are lowercase live lane names
    /// (an unknown @name is never linked).
    static func matches(in text: String, knownLanes: Set<String>,
                        isCode: (Int) -> Bool = { _ in false }) -> [ChatRefMatch] {
        let ns = text as NSString
        let full = NSRange(location: 0, length: ns.length)
        var out: [ChatRefMatch] = []
        commitPattern?.enumerateMatches(in: text, range: full) { m, _, _ in
            guard let m else { return }
            let r = m.range(at: 1)
            let s = ns.substring(with: r)
            // All digits is a number; all letters is a word. A hash has both.
            guard s.rangeOfCharacter(from: .decimalDigits) != nil,
                  s.rangeOfCharacter(from: CharacterSet(charactersIn: "abcdef")) != nil else { return }
            out.append(ChatRefMatch(kind: .commit, range: r, value: s))
        }
        branchPattern?.enumerateMatches(in: text, range: full) { m, _, _ in
            guard let m else { return }
            out.append(ChatRefMatch(kind: .branch, range: m.range(at: 1), value: ns.substring(with: m.range(at: 1))))
        }
        mainPattern?.enumerateMatches(in: text, range: full) { m, _, _ in
            guard let m else { return }
            let r = m.range
            if m.range(at: 1).location == NSNotFound, !isCode(r.location),
               !mainReadsAsBranch(ns, at: r) { return }
            out.append(ChatRefMatch(kind: .branch, range: r, value: ns.substring(with: r)))
        }
        lanePattern?.enumerateMatches(in: text, range: full) { m, _, _ in
            guard let m else { return }
            let name = ns.substring(with: m.range(at: 1))
            guard knownLanes.contains(name.lowercased()) else { return }
            out.append(ChatRefMatch(kind: .lane, range: m.range, value: name.lowercased()))
        }
        return out.sorted { $0.range.location < $1.range.location }
    }

    private static func mainReadsAsBranch(_ ns: NSString, at r: NSRange) -> Bool {
        let before = ns.substring(to: r.location).lowercased()
        guard ["on ", "onto ", "into ", "to ", "from ", "of "].contains(where: { before.hasSuffix($0) }) else { return false }
        let after = ns.substring(from: NSMaxRange(r))
        guard let first = after.first else { return true }
        if ".,;:)!?\n\u{2014}".contains(first) { return true }
        let rest = after.drop { $0 == " " }.lowercased()
        return ["and ", "with ", "at ", "by ", "before ", "after ", "as ", "(", "head"].contains { rest.hasPrefix($0) }
    }

    static func url(_ m: ChatRefMatch) -> URL? {
        let allowed = CharacterSet.urlPathAllowed
        let enc = m.value.addingPercentEncoding(withAllowedCharacters: allowed) ?? m.value
        return URL(string: "commandem-ref://\(m.kind.rawValue)/\(enc)")
    }

    /// The reference a link URL names, or nil for any other link.
    static func target(of url: URL) -> ChatRefTarget? {
        if url.scheme == "commandem-ref", let host = url.host, let kind = ChatRefKind(rawValue: host) {
            let v = url.path.dropFirst().removingPercentEncoding ?? String(url.path.dropFirst())
            return v.isEmpty ? nil : ChatRefTarget(kind: kind, value: v)
        }
        if url.scheme == "commandem", url.host == "roadmap" {
            let comps = url.pathComponents.filter { $0 != "/" }
            if let id = comps.last, id.hasPrefix("m-") || id.hasPrefix("t-") {
                return ChatRefTarget(kind: id.hasPrefix("m-") ? .mission : .task, value: id)
            }
        }
        return nil
    }
}

struct ChatRefTarget: Hashable, Sendable {
    let kind: ChatRefKind
    let value: String
}

extension TranscriptDoc {
    /// Runs `link` over the parts of plain note text that are outside ``` fences,
    /// so a fenced block in a raw (unrendered) note body is never linked.
    static func linkOutsideFences(_ out: NSMutableAttributedString,
                                  _ link: (NSMutableAttributedString) -> Void) {
        let text = out.string as NSString
        var parts: [NSRange] = []
        var cursor = 0
        var inFence = false
        var lineStart = 0
        while lineStart < text.length {
            let lr = text.lineRange(for: NSRange(location: lineStart, length: 0))
            let isFence = text.substring(with: lr).trimmingCharacters(in: .whitespaces).hasPrefix("```")
            if isFence {
                if !inFence, lr.location > cursor { parts.append(NSRange(location: cursor, length: lr.location - cursor)) }
                inFence.toggle()
                if !inFence { cursor = NSMaxRange(lr) }
            }
            lineStart = NSMaxRange(lr)
        }
        if !inFence, cursor < text.length { parts.append(NSRange(location: cursor, length: text.length - cursor)) }
        for r in parts.reversed() {
            let sub = NSMutableAttributedString(attributedString: out.attributedSubstring(from: r))
            link(sub)
            out.replaceCharacters(in: r, with: sub)
        }
    }

    /// Links commits, branches and known @lanes in prose. Ranges already
    /// carrying a link are skipped; inline code is linked and keeps its styling.
    static func linkChatRefs(_ out: NSMutableAttributedString,
                             knownLanes: Set<String>? = nil) {
        guard out.length >= 2 else { return }
        let lanes = knownLanes ?? ChatRefCache.shared.knownLaneNames()
        let text = out.string
        let found = ChatRefDetector.matches(in: text, knownLanes: lanes) { i in
            guard i < out.length,
                  let f = out.attribute(.font, at: i, effectiveRange: nil) as? NSFont else { return false }
            return f.fontDescriptor.symbolicTraits.contains(.monoSpace)
        }
        for m in found {
            guard let url = ChatRefDetector.url(m),
                  out.attribute(.link, at: m.range.location, effectiveRange: nil) == nil else { continue }
            out.addAttributes([
                .link: url,
                .foregroundColor: NSColor.linkColor,
                .underlineStyle: NSUnderlineStyle.single.rawValue,
                .underlineColor: NSColor.tertiaryLabelColor,
            ], range: m.range)
        }
    }
}

// MARK: - Card facts

struct ChatRefCard: Equatable {
    var title: String
    var lines: [String]
    var pending = false
}

/// Cache-only reads, a background fill. Safe to call from a render path or a
/// hover handler: `card(for:root:)` never waits on a lookup.
final class ChatRefCache: @unchecked Sendable {
    static let shared = ChatRefCache()

    typealias GitRunner = @Sendable (_ root: String, _ args: [String]) async -> String?
    /// Runs `git` off the main thread with a deadline; nil on any failure.
    var git: GitRunner = { root, args in
        let r = await CommandemExec.captureRaw(binary: "/usr/bin/git", args: ["-C", root] + args,
                                               cwd: nil, stdin: nil, timeout: 4)
        return r.ok && r.exitCode == 0 ? r.output.trimmingCharacters(in: .whitespacesAndNewlines) : nil
    }
    /// Live lanes (project, names), from MentionDirectory's in-memory copy.
    var laneSource: @Sendable () -> [MentionLane] = { MentionDirectory.shared.allLanes() }
    /// Called on the main queue when a lookup finishes.
    var onUpdate: (@Sendable (ChatRefTarget) -> Void)?

    private let lock = NSLock()
    private var cards: [String: ChatRefCard] = [:]
    private var inFlight = Set<String>()
    private var laneEpochValue = 0
    private var lastLaneNames: Set<String> = []

    /// Changes when the set of live lane names changes (a document-cache key part).
    var laneEpoch: Int { _ = knownLaneNames(); lock.lock(); defer { lock.unlock() }; return laneEpochValue }

    /// Lowercase names of live lanes, for the linker. Cache read only.
    func knownLaneNames() -> Set<String> {
        let names = Set(laneSource().flatMap { $0.names.map { $0.lowercased() } })
        lock.lock()
        if names != lastLaneNames { lastLaneNames = names; laneEpochValue += 1 }
        lock.unlock()
        return names
    }

    private func key(_ t: ChatRefTarget, _ root: String?) -> String { "\(t.kind.rawValue):\(t.value):\(root ?? "-")" }

    func resetForTesting() {
        lock.lock(); cards.removeAll(); inFlight.removeAll(); lastLaneNames = []; laneEpochValue = 0; lock.unlock()
    }

    /// What to show now. Missions, tasks and lanes answer from in-memory
    /// indexes; commits and branches answer from the cache and schedule one
    /// background `git` lookup on a miss.
    func card(for t: ChatRefTarget, root: String?) -> ChatRefCard {
        switch t.kind {
        case .mission, .task: return Self.missionCard(t)
        case .lane: return laneCard(t)
        case .commit, .branch:
            let k = key(t, root)
            lock.lock()
            if let hit = cards[k] { lock.unlock(); return hit }
            let start = inFlight.insert(k).inserted
            lock.unlock()
            let pending = ChatRefCard(title: Self.shortTitle(t), lines: ["Looking up\u{2026}"], pending: true)
            guard start else { return pending }
            guard let root, !root.isEmpty else {
                finish(k, t, ChatRefCard(title: Self.shortTitle(t), lines: ["No project folder to look this up in."]))
                return cards[k] ?? pending
            }
            let git = self.git
            Task.detached(priority: .utility) { [weak self] in
                let card = await Self.resolveGit(t, root: root, git: git)
                self?.finish(k, t, card)
            }
            return pending
        }
    }

    private func finish(_ k: String, _ t: ChatRefTarget, _ card: ChatRefCard) {
        lock.lock(); cards[k] = card; inFlight.remove(k); lock.unlock()
        let cb = onUpdate
        DispatchQueue.main.async { cb?(t) }
    }

    static func shortTitle(_ t: ChatRefTarget) -> String {
        t.kind == .commit ? String(t.value.prefix(8)) : t.value
    }

    static func missionCard(_ t: ChatRefTarget) -> ChatRefCard {
        guard let e = MissionNameIndex.lookup(t.value) else {
            return ChatRefCard(title: t.value, lines: ["Not in the loaded roadmap yet."])
        }
        var lines: [String] = []
        if t.kind == .task { lines.append("Task in \(MissionNameIndex.displayTitle(e.missionTitle ?? e.missionID, limit: 50))") }
        lines.append("Project: \(e.project)")
        if let s = e.state, !s.isEmpty { lines.append("State: \(s)") }
        if let n = e.openTasks { lines.append(n == 1 ? "1 open task" : "\(n) open tasks") }
        if let ev = e.lastEvidence, !ev.isEmpty { lines.append("Last evidence: \(MissionNameIndex.displayTitle(ev, limit: 80))") }
        return ChatRefCard(title: MissionNameIndex.displayTitle(e.title, limit: 70), lines: lines)
    }

    private func laneCard(_ t: ChatRefTarget) -> ChatRefCard {
        let hit = laneSource().first { $0.names.contains { $0.lowercased() == t.value } }
        guard let hit else {
            return ChatRefCard(title: "@" + t.value, lines: ["Not live right now."])
        }
        return ChatRefCard(title: "@" + t.value, lines: ["Project: \(hit.project)", "State: live (\(ChatAgentPrefs.label(hit.agent)))"])
    }

    static func resolveGit(_ t: ChatRefTarget, root: String, git: GitRunner) async -> ChatRefCard {
        switch t.kind {
        case .commit:
            guard let subject = await git(root, ["log", "-1", "--format=%s", t.value]), !subject.isEmpty else {
                return ChatRefCard(title: shortTitle(t), lines: ["Not found in this project."])
            }
            let onMain = await onMainLine(root: root, rev: t.value, git: git)
            return ChatRefCard(title: subject, lines: [shortTitle(t), onMain])
        case .branch:
            guard await git(root, ["rev-parse", "--verify", "--quiet", t.value + "^{commit}"]) != nil else {
                return ChatRefCard(title: t.value, lines: ["No such branch in this project."])
            }
            if t.value == "main" { return ChatRefCard(title: "main", lines: ["The trunk."]) }
            return ChatRefCard(title: t.value, lines: [await onMainLine(root: root, rev: t.value, git: git)])
        default:
            return ChatRefCard(title: t.value, lines: [])
        }
    }

    private static func onMainLine(root: String, rev: String, git: GitRunner) async -> String {
        for base in ["main", "origin/main"] {
            if await git(root, ["rev-parse", "--verify", "--quiet", base]) == nil { continue }
            // Commits reachable from rev and not from base; zero means contained.
            let ok = await git(root, ["rev-list", "--count", "\(rev)", "^\(base)"])
            if let ok, let n = Int(ok) { return n == 0 ? "On main" : "Not on main yet" }
        }
        return "Could not tell whether it is on main."
    }
}

// MARK: - The card

struct ChatRefHoverCard: View {
    let card: ChatRefCard
    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Text(card.title).font(.callout.weight(.semibold))
                .fixedSize(horizontal: false, vertical: true)
            ForEach(Array(card.lines.enumerated()), id: \.offset) { _, line in
                Text(line).font(.caption).foregroundStyle(card.pending ? .secondary : .primary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(Space.md)
        .frame(width: 280, alignment: .leading)
        .fixedSize(horizontal: false, vertical: true)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: Radius.lg))
        .overlay(RoundedRectangle(cornerRadius: Radius.lg)
            .strokeBorder(Color.secondary.opacity(0.22), lineWidth: 0.5))
        .shadow(color: .black.opacity(0.22), radius: 14, y: 6)
        .accessibilityElement(children: .combine)
    }
}

/// One floating click-through panel, owned by whichever link is hovered.
@MainActor
final class ChatRefHoverController {
    static let shared = ChatRefHoverController()
    private var panel: NSPanel?
    private var shown: ChatRefTarget?
    private var dwell: DispatchWorkItem?
    static let dwellDelay: TimeInterval = 0.4

    var currentTarget: ChatRefTarget? { shown }

    /// Schedules the card after a short dwell. Re-pointing at the same link
    /// keeps the pending or shown card; moving off cancels it.
    func hover(_ t: ChatRefTarget?, root: String?, at point: NSPoint) {
        guard let t else { hide(); return }
        if shown == t || (dwell != nil && pendingTarget == t) { return }
        hide()
        pendingTarget = t
        let item = DispatchWorkItem { [weak self] in
            self?.present(t, root: root, at: point)
        }
        dwell = item
        DispatchQueue.main.asyncAfter(deadline: .now() + Self.dwellDelay, execute: item)
    }
    private var pendingTarget: ChatRefTarget?

    func present(_ t: ChatRefTarget, root: String?, at point: NSPoint) {
        dwell = nil
        if HoverCardPolicy.suppressed { return }
        shown = t
        let cache = ChatRefCache.shared
        cache.onUpdate = { [weak self] updated in
            Task { @MainActor in
                guard let self, self.shown == updated else { return }
                self.render(cache.card(for: updated, root: root), at: point)
            }
        }
        render(cache.card(for: t, root: root), at: point)
    }

    func render(_ card: ChatRefCard, at point: NSPoint) {
        let panel = self.panel ?? makePanel()
        self.panel = panel
        let host = NSHostingView(rootView: ChatRefHoverCard(card: card))
        panel.contentView = host
        let size = host.fittingSize
        var origin = NSPoint(x: point.x + 12, y: point.y - size.height - 12)
        if let screen = NSScreen.screens.first(where: { NSPointInRect(point, $0.frame) }) ?? NSScreen.main {
            origin.x = max(screen.visibleFrame.minX + 4, min(origin.x, screen.visibleFrame.maxX - size.width - 4))
            origin.y = max(screen.visibleFrame.minY + 4, origin.y)
        }
        panel.setFrame(NSRect(origin: origin, size: size), display: true)
        panel.orderFrontRegardless()
    }

    func hide() {
        dwell?.cancel(); dwell = nil
        pendingTarget = nil
        shown = nil
        panel?.orderOut(nil)
        panel?.contentView = nil
    }

    private func makePanel() -> NSPanel {
        let panel = NSPanel(contentRect: .zero, styleMask: [.nonactivatingPanel, .borderless],
                            backing: .buffered, defer: true)
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = false
        panel.level = HoverCardPolicy.level
        panel.hidesOnDeactivate = true
        panel.isReleasedWhenClosed = false
        panel.collectionBehavior = [.transient, .ignoresCycle, .fullScreenAuxiliary]
        panel.ignoresMouseEvents = true
        return panel
    }
}
