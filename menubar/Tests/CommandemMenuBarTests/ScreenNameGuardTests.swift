import Foundation
import XCTest
@testable import CommandemMenuBar

/// Screen vocabulary guard (design-review 18, slice B1; owner 2026-11-12:
/// Fleet / Bridge / Outpost / Crew / Squadron / Log, screens follow Plan,
/// Bridge, Review). Labels only: CLI verbs, wire values and persisted raw
/// values are NOT renamed, which is what the allowlist records.
///
/// Three rules, all scanning the real app sources:
/// 1. A string literal that IS a retired screen name (Team, Swarm, Runs,
///    Monitor) or starts with Team/Swarm as a capitalised word is a failure
///    unless allowlisted with a reason.
/// 2. A literal containing a retired phrase (a label B1 replaced) is a
///    failure, no allowlist: those are gone.
/// 3. Palette and toolbar entries in CommandemWindow.swift: one title may
///    not open two destinations, and one destination may not carry two
///    titles unless the pair is a named pending entry. Both lists may only
///    shrink; a stale entry fails.
final class ScreenNameGuardTests: XCTestCase {
    struct Hit: Equatable { let file: String; let line: Int; let literal: String; let rule: String }

    /// Exact (file, literal) pairs that legitimately keep a retired word.
    /// `reason` says which kind: wire (persisted/raw identifier), verb, historical
    /// (migration table or fixture), or pending (retires in a named slice).
    static let allowed: [(file: String, literal: String, reason: String)] = [
        ("ProjectTabBar.swift", "Monitor", "historical: retiredTitles saved-order migration keys; stays until the migration is rewritten in B5"),
        ("ProjectNavStrip.swift", "Monitor", "wire: section title doubles as the persisted section-memory key (title.lowercased()) and the saved toolbar group order key; a label-only split is a separate migration"),
        ("FleetArea.swift", "Swarms", "wire: FleetAreaTab raw value (selection identifier); display goes through .title"),
    ]

    /// Labels B1 replaced. Substring match on a literal; never allowlisted.
    static let retiredPhrases = [
        "Fleet nodes", "Active swarms", "Nodes & surfaces", "Activity timeline",
        "Activity log", "All activity", "Team personas", "Team role",
        "Fleet runs", "No swarms yet", "Dispatch fleet", "fleet run(s)",
        "Kill all", "Kill All", "Clear sentinel", "Install launchd",
        "Swarm stop requested", "Select a swarm", "Fleet dispatched",
        "fleet in flight", "Plan fleet", "Dispatch \\(plan.count) fleet",
        // Release polish: Monitor / Runs used as a screen name inside prose.
        "Approvals, Runs, Monitor", "before Monitor refreshes", "signal from Monitor",
        "Monitor is partial", "Monitor: all projects",
    ]

    /// (title, destination) pairs for destinations that still carry two
    /// titles. Each retires with the slice named.
    static let pendingDuplicateDestinations: [(destination: String, reason: String)] = [
        ("openMonitor(.projects)", "palette 'Engineering health (Monitor)' vs toolbar 'Health': Project hygiene in B3"),
    ]

    // MARK: lexer

    /// Removes // and nested /* */ comments, keeping line structure.
    static func stripComments(_ s: String) -> String {
        var out = ""; var depth = 0
        let c = Array(s); var i = 0; var inString = false
        while i < c.count {
            if depth == 0 && c[i] == "\"" && (i == 0 || c[i - 1] != "\\") { inString.toggle() }
            if !inString && i + 1 < c.count && c[i] == "/" && c[i + 1] == "*" { depth += 1; i += 2; continue }
            if depth > 0 {
                if i + 1 < c.count && c[i] == "*" && c[i + 1] == "/" { depth -= 1; i += 2; continue }
                if c[i] == "\n" { out.append("\n") }
                i += 1; continue
            }
            if !inString && i + 1 < c.count && c[i] == "/" && c[i + 1] == "/" {
                while i < c.count && c[i] != "\n" { i += 1 }
                continue
            }
            if c[i] == "\n" { inString = false }
            out.append(c[i]); i += 1
        }
        return out
    }

    static func literals(in source: String) -> [(line: Int, text: String)] {
        let stripped = stripComments(source)
        guard let re = try? NSRegularExpression(pattern: ##"#*"((?:[^"\\\n]|\\.)*)"#*"##) else { return [] }
        var out: [(Int, String)] = []
        for (n, line) in stripped.components(separatedBy: "\n").enumerated() {
            let ns = line as NSString
            for m in re.matches(in: line, range: NSRange(location: 0, length: ns.length)) {
                out.append((n + 1, ns.substring(with: m.range(at: 1))))
            }
        }
        return out
    }

    static let retiredExact: Set<String> = ["Team", "Teams", "Swarm", "Swarms", "Runs", "Monitor"]

    static func hits(in source: String, file: String) -> [Hit] {
        var out: [Hit] = []
        for (line, text) in literals(in: source) {
            if retiredExact.contains(text) || text.range(of: #"^(Team|Teams|Swarm|Swarms)\b"#, options: .regularExpression) != nil {
                if !allowed.contains(where: { $0.file == file && $0.literal == text }) {
                    out.append(Hit(file: file, line: line, literal: text, rule: "retired screen name"))
                }
            }
            for p in retiredPhrases where text.contains(p) {
                out.append(Hit(file: file, line: line, literal: text, rule: "retired phrase \"\(p)\""))
            }
        }
        return out
    }

    static func sourceFiles() throws -> [URL] {
        let root: URL
        if let o = ProcessInfo.processInfo.environment["COMMANDEM_SCREEN_GUARD_ROOT"], !o.isEmpty {
            root = URL(fileURLWithPath: o)
        } else {
            root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
                .deletingLastPathComponent().deletingLastPathComponent()
                .appendingPathComponent("Sources/CommandemMenuBar")
        }
        return try FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }.sorted { $0.path < $1.path }
    }

    // MARK: palette / toolbar

    struct Entry: Equatable { let title: String; let destination: String; let surface: String }

    /// A title is a literal or a `ProductWorkspace.<case>.title` property; the property
    /// resolves to the label the owner reads, so Bridge and Review are covered too.
    static func resolveTitle(literal: String?, property: String?) -> String? {
        if let literal, !literal.isEmpty { return literal }
        guard let property else { return nil }
        let parts = property.split(separator: ".").map(String.init)
        guard parts.count == 3, let w = ProductWorkspace(rawValue: parts[1]) else { return nil }
        return w.title
    }

    static func entries(in window: String) -> [Entry] {
        let s = stripComments(window)
        var out: [Entry] = []
        let title = #"(?:"([^"]+)"|(ProductWorkspace\.[A-Za-z]+\.title))"#
        // (pattern, surface, title literal group, title property group, destination group)
        let patterns: [(String, String, Int, Int, Int)] = [
            (#"PaletteCommand\(title: "# + title + #"\) \{ (open[A-Za-z]+\([^)]*\)) \}"#, "palette", 1, 2, 3),
            (#"Button \{ (open[A-Za-z]+\([^)]*\)) \} label: \{ Label\("# + title, "toolbar", 2, 3, 1),
        ]
        for (p, surface, lit, prop, di) in patterns {
            guard let re = try? NSRegularExpression(pattern: p) else { continue }
            let ns = s as NSString
            func group(_ m: NSTextCheckingResult, _ i: Int) -> String? {
                m.range(at: i).location == NSNotFound ? nil : ns.substring(with: m.range(at: i))
            }
            for m in re.matches(in: s, range: NSRange(location: 0, length: ns.length)) {
                guard let t = resolveTitle(literal: group(m, lit), property: group(m, prop)) else { continue }
                out.append(Entry(title: t, destination: ns.substring(with: m.range(at: di)), surface: surface))
            }
        }
        return out
    }

    /// The palette rows now live in `PaletteTable`, not in the window source, so the
    /// scanner reads them from the table: a row whose command routes to a pane is
    /// that pane's `openWorkPane`; the few other direct destinations are named here.
    static func paletteTableEntries() -> [Entry] {
        let direct: [String: String] = [
            "health": "openMonitor(.projects)", "monitor": "openMonitor(nil)",
            "usage": "openMonitor(.providers)", "runMonitor": "openMonitor(.runs)",
            "notifications": "openNeedsYou(.notifications)", "approvals": "openNeedsYou(.approvals)",
            "inbox": "openNeedsYou(.inbox)", "week": "openWeek()", "receipts": "openReceipts()",
        ]
        return PaletteTable.rows.compactMap { row in
            if let d = direct[row.command] { return Entry(title: row.title, destination: d, surface: "palette") }
            if let p = WorkPane.forCommand(row.command) {
                return Entry(title: row.title, destination: "openWorkPane(.\(p.rawValue))", surface: "palette")
            }
            return nil
        }
    }

    static func entryViolations(_ entries: [Entry]) -> (sameTitle: [String], twoTitles: [String]) {
        var sameTitle: [String] = []
        for (title, group) in Dictionary(grouping: entries, by: \.title) {
            let dests = Set(group.map(\.destination))
            if dests.count > 1 { sameTitle.append("\"\(title)\" opens \(dests.sorted())") }
        }
        var twoTitles: [String] = []
        for (dest, group) in Dictionary(grouping: entries, by: \.destination) {
            let titles = Set(group.map(\.title))
            if titles.count > 1 { twoTitles.append(dest) }
        }
        return (sameTitle.sorted(), twoTitles.sorted())
    }

    // MARK: tests

    func testNoRetiredScreenNamesInAppSources() throws {
        let files = try Self.sourceFiles()
        XCTAssertGreaterThan(files.count, 100, "Guard must scan the real app sources")
        var all: [Hit] = []
        for f in files {
            all += Self.hits(in: try String(contentsOf: f, encoding: .utf8), file: f.lastPathComponent)
        }
        for h in all {
            XCTFail("\(h.file):\(h.line): \(h.rule): \"\(h.literal)\". Use the new vocabulary (Fleet/Bridge/Outpost/Crew/Squadron/Log) or allowlist a wire value with a reason.")
        }
    }

    func testAllowlistHasNoStaleEntries() throws {
        let files = try Self.sourceFiles()
        var seen = Set<String>()
        for f in files {
            let name = f.lastPathComponent
            for (_, text) in Self.literals(in: try String(contentsOf: f, encoding: .utf8)) {
                seen.insert(name + "\u{0}" + text)
            }
        }
        for a in Self.allowed {
            XCTAssertTrue(seen.contains(a.file + "\u{0}" + a.literal),
                          "stale allowlist entry \(a.file) \"\(a.literal)\" (\(a.reason)): delete it, the list may only shrink")
        }
    }

    /// The control that must stay red: planted retired labels are flagged by
    /// the real scanner, and a wire-value allowlist entry is honoured.
    func testScannerFlagsPlantedRetiredLabels() {
        let planted = ##"""
        // Text("Swarms")  a comment is not a screen
        Text("Swarm stop requested")
        Label("Team", systemImage: "x")
        Button("Kill all") {}
        let tab = "Runs"
        Text("Teams of anything")
        Text("Stop all runs")
        """##
        let hits = Self.hits(in: planted, file: "NewView.swift")
        XCTAssertEqual(hits.map(\.literal).sorted(),
                       ["Kill all", "Runs", "Swarm stop requested", "Swarm stop requested", "Team", "Teams of anything"].sorted())
        XCTAssertTrue(Self.hits(in: #"case swarms = "Swarms""#, file: "FleetArea.swift").isEmpty,
                      "an allowlisted wire value is not a hit")
        XCTAssertEqual(Self.hits(in: #"case swarms = "Swarms""#, file: "Other.swift").count, 1)
    }

    func testPaletteAndToolbarTitlesMatchDestinations() throws {
        let files = try Self.sourceFiles()
        let window = try XCTUnwrap(files.first { $0.lastPathComponent == "CommandemWindow.swift" })
        let entries = Self.entries(in: try String(contentsOf: window, encoding: .utf8)) + Self.paletteTableEntries()
        XCTAssertGreaterThan(entries.count, 20, "must find the palette and toolbar entries")
        for e in entries {
            XCTAssertFalse(Self.retiredExact.contains(e.title), "\(e.surface) entry uses retired label \(e.title)")
        }
        XCTAssertTrue(entries.contains { $0.title == "Bridge" && $0.destination == "openWorkPane(.bridge)" })
        XCTAssertTrue(entries.contains { $0.title == "Review" && $0.destination == "openWorkPane(.review)" })
        let v = Self.entryViolations(entries)
        XCTAssertEqual(v.sameTitle, [], "one title must open one destination")
        let pending = Set(Self.pendingDuplicateDestinations.map(\.destination))
        XCTAssertEqual(Set(v.twoTitles).subtracting(pending).sorted(), [],
                       "one destination must carry one title (or be a named pending entry)")
        XCTAssertEqual(pending.subtracting(Set(v.twoTitles)).sorted(), [],
                       "stale pending entry: the duplicate is gone, delete it from the list")
    }

    /// The control that must stay red: a new entry with a banned label, written as a
    /// literal or through a property, is seen by the scanner and flagged.
    func testScannerCoversPropertyTitlesAndFlagsBannedLabels() {
        let src = ##"""
        PaletteCommand(title: ProductWorkspace.bridge.title) { openWorkPane(.bridge) },
        PaletteCommand(title: "Monitor") { openWorkPane(.bridge) },
        Button { openWorkPane(.review) } label: { Label("Runs", systemImage: "x") }
        """##
        let entries = Self.entries(in: src)
        XCTAssertEqual(entries.map(\.title), ["Bridge", "Monitor", "Runs"])
        XCTAssertEqual(entries.filter { Self.retiredExact.contains($0.title) }.map(\.title), ["Monitor", "Runs"])
        XCTAssertEqual(Self.entryViolations(entries).twoTitles, ["openWorkPane(.bridge)"],
                       "Bridge carrying two titles is flagged")
        XCTAssertEqual(Self.hits(in: src, file: "NewView.swift").map(\.literal), ["Monitor", "Runs"])
    }

    func testEntryScannerSeesTwoDestinationsForOneTitle() {
        let src = ##"""
        PaletteCommand(title: "Agent runs") { openWorkPane(.agents) },
        Button { openMonitor(.runs) } label: { Label("Agent runs", systemImage: "x") }
        """##
        let v = Self.entryViolations(Self.entries(in: src))
        XCTAssertEqual(v.sameTitle.count, 1)
    }

    func testOutputTabKeepsItsRawValueAndShortcut() {
        XCTAssertEqual(ProjectDetailView.Tab.log.rawValue, "Log")
        XCTAssertEqual(ProjectDetailView.Tab.log.displayName, "Output")
        // Any tab<RawValue> shortcut id and the "tab:Log" route key derive from the
        // raw value, so they are unchanged; only the title the owner reads moves.
        for a in KBCommandAction.tabs where a.id == "tabLog" {
            XCTAssertEqual(a.command, "tab:Log")
            XCTAssertEqual(a.title, "Open Output tab")
        }
        XCTAssertEqual(FleetAreaTab.swarms.title, "Squadrons")
        XCTAssertEqual(FleetAreaTab.swarms.rawValue, "Swarms")
    }

    /// Release polish: the project bar's live section reads Bridge, while the
    /// stored key (saved tab order, section memory, shortcut id) stays Monitor.
    func testMonitorSectionReadsBridgeButKeepsItsStoredKey() {
        let s = ProjectNavStrip.Section.monitor
        XCTAssertEqual(s.title, "Bridge")
        XCTAssertEqual(s.key, "Monitor")
        XCTAssertEqual(ProjectSectionMemory.sectionKey(s), "monitor")
        let g = try! XCTUnwrap(ProjectTabBar.groups.first { $0.section == .monitor })
        XCTAssertEqual(g.title, "Monitor", "group title is the persisted order key")
        XCTAssertEqual(g.label, "Bridge")
        XCTAssertEqual(ProjectTabBar.groups.first { $0.section == .plan }?.label, "Plan")
        let a = try! XCTUnwrap(KBCommandAction.sections.first { $0.id == "sectionMonitor" })
        XCTAssertEqual(a.title, "Open Bridge: this project")
        XCTAssertEqual(ToolbarShortcuts.helpSummary(hiddenRaw: "", orderRaw: ""),
                       "Chat ⌘1, Bridge ⌘2, Plan ⌘3, Review ⌘4, Code ⌘5, Terminal ⌘6")
    }
}
