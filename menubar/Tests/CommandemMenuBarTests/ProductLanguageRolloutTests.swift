import CryptoKit
import XCTest
@testable import CommandemMenuBar

/// Mission 532 task 8: Command Center, Matrix, Monitor, Experiments, and
/// Replay render from `ProductWorkspace`, never from a scattered literal.
/// Routes, raw values, and storage keys ("Graph", "allGraph", "monitor:runs")
/// are compatibility identifiers and are deliberately NOT label positions.
final class ProductLanguageRolloutTests: XCTestCase {
    private static let canonical = ["Command Center", "Matrix", "Monitor", "All signals", "Experiments", "Replay"]
    /// Retired user-facing names that must not reappear as a label.
    private static let retired = ["GNN", "Graph", "Run detail", "Run Detail"]

    /// Files that legitimately hold the words as data: the contract itself.
    private static let allowlistedFiles: Set<String> = ["ProductLanguage.swift"]

    /// A label position is a SwiftUI/palette title argument whose literal
    /// STARTS with a product term (e.g. `Button("Replay")`,
    /// `.help("Monitor unavailable")`). Prose that mentions a term mid-sentence
    /// is an explanation, not a name, and is out of scope.
    static func labelLiteralViolations(in source: String, terms: [String]) -> [String] {
        let callers = #"(?:Text|Label|Button|Link|Section|Toggle|Menu|navigationTitle|help|accessibilityLabel|heading|metadata|PaletteCommand|title:|description:|message:|AttributedString|\?)"#
        let alternation = terms.map(NSRegularExpression.escapedPattern(for:)).joined(separator: "|")
        let pattern = callers + #"\(?\s*(?:title:\s*)?"(?:Loading |Open |All |Back to |Analyze |Reload |Close the |Reload the |Couldn't load the |Couldn't parse the )?(?:"# + alternation + #")\b"#
        guard let regex = try? NSRegularExpression(pattern: pattern) else { return ["bad pattern"] }
        var hits: [String] = []
        for (i, line) in source.components(separatedBy: "\n").enumerated() {
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("//") { continue }
            let range = NSRange(line.startIndex..., in: line)
            if regex.firstMatch(in: line, range: range) != nil {
                hits.append("\(i + 1): \(trimmed)")
            }
        }
        return hits
    }

    private func sourceFiles() throws -> [(String, String)] {
        let dir = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let names = try FileManager.default.contentsOfDirectory(atPath: dir.path)
            .filter { $0.hasSuffix(".swift") && !Self.allowlistedFiles.contains($0) }
        XCTAssertGreaterThan(names.count, 20, "source scan found too few files; path drifted?")
        return try names.sorted().map { ($0, try String(contentsOf: dir.appendingPathComponent($0), encoding: .utf8)) }
    }

    func testNoCanonicalOrRetiredTermRenderedFromALiteral() throws {
        var violations: [String] = []
        for (name, text) in try sourceFiles() {
            for hit in Self.labelLiteralViolations(in: text, terms: Self.canonical + Self.retired) {
                violations.append("\(name):\(hit)")
            }
        }
        XCTAssertEqual(violations, [], "render these from ProductWorkspace.<term>.title")
    }

    /// The guard must be seen red: it has to catch each drift shape.
    func testScannerCatchesLiteralDrift() {
        let drift = """
        Button("Replay") { }
        Label("Monitor", systemImage: "x")
        .help("Reload the Matrix")
        PaletteCommand(title: "Experiments") { }
        Text("Loading Replay…")
        Text("Graph")
        error = empty ? "Replay could not be loaded." : out
        loadError = empty ? "Couldn't load the Matrix." : out
        """
        XCTAssertEqual(Self.labelLiteralViolations(in: drift, terms: Self.canonical + Self.retired).count, 8)
        let clean = """
        Button(ProductWorkspace.replay.title) { }
        case graph = "Graph"
        run("tab:Graph")
        // Button("Replay") in a comment
        Text("Cleared work remains available in Approvals, Runs, Monitor, and its owning workspace.")
        """
        XCTAssertEqual(Self.labelLiteralViolations(in: clean, terms: Self.canonical + Self.retired), [])
    }

    // MARK: Banned labels (Mission m-004f079c Stage 6, slice 2)

    /// contract/banned_labels.json is shared with scripts/banned_labels.cjs
    /// (TS, Kotlin, CLI help). This side owns the Swift sources of the macOS
    /// and iOS apps.
    struct BannedLabelConfig: Decodable {
        let phrases: [String]
        /// Phrases the Swift scan adds (Go and Kotlin help text still says "agent runs" in places).
        let swift_phrases: [String]?
        let account_words: String
        let allowlist: [String]
        let exemptions: [Exemption]?
    }

    /// A permanent, reasoned exception to the banned-label lint.
    struct Exemption: Decodable {
        let entry: String
        let reason: String
    }

    static func bannedConfig() throws -> BannedLabelConfig {
        let url = repoRoot().appendingPathComponent("contract/banned_labels.json")
        return try JSONDecoder().decode(BannedLabelConfig.self, from: Data(contentsOf: url))
    }

    static func repoRoot() -> URL {
        URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
    }

    /// Allowlist key: path plus a hash of the offending literal text (never a
    /// line number, so unrelated edits do not turn the lint red). An entry is
    /// "path#hash12  preview"; the key is the text before the first space.
    static func bannedKey(path: String, text: String) -> String {
        let digest = SHA256.hash(data: Data(text.utf8)).map { String(format: "%02x", $0) }.joined()
        return path + "#" + String(digest.prefix(12))
    }

    static func bannedLabelLines(in source: String, config: BannedLabelConfig) -> [Int] {
        bannedLabelHits(in: source, config: config).map(\.line)
    }

    /// Lines (1-based) and literal text whose string literals carry a banned
    /// label. Only the text inside literals counts; comments and identifiers
    /// never do.
    static func bannedLabelHits(in source: String, config: BannedLabelConfig) -> [(line: Int, text: String)] {
        func re(_ p: String) -> NSRegularExpression? { try? NSRegularExpression(pattern: p, options: .caseInsensitive) }
        let phrases = (config.phrases + (config.swift_phrases ?? [])).compactMap { re($0.replacingOccurrences(of: " ", with: "\\s+")) }
        let profile = re(#"\bprofiles?\b"#)
        let account = re(config.account_words)
        // The fleet orchestrator is the Admiral; the old name Commander is a hidden alias and a stored
        // slug. As a visible capitalized word it is banned (case-sensitive: the slug `commander` is a key).
        let commander = try? NSRegularExpression(pattern: #"\bCommander\b"#)
        let literal = try? NSRegularExpression(pattern: #""(?:[^"\\]|\\.)*""#)
        func hit(_ r: NSRegularExpression?, _ t: String) -> Bool {
            r?.firstMatch(in: t, range: NSRange(t.startIndex..., in: t)) != nil
        }
        var out: [(line: Int, text: String)] = []
        var inRaw = false
        for (i, line) in source.components(separatedBy: "\n").enumerated() {
            let t = line.trimmingCharacters(in: .whitespaces)
            let wasRaw = inRaw
            if (line.components(separatedBy: "\"\"\"").count - 1) % 2 == 1 { inRaw.toggle() }
            if !wasRaw, t.hasPrefix("//") || t.hasPrefix("*") || t.hasPrefix("/*") { continue }
            var text = line
            if !wasRaw && !inRaw {
                let ns = line as NSString
                text = (literal?.matches(in: line, range: NSRange(location: 0, length: ns.length)) ?? [])
                    .map { ns.substring(with: $0.range) }.joined(separator: " ")
            }
            if text.isEmpty { continue }
            // Interpolations hold identifiers, never visible words: match without them.
            let visible = text.replacingOccurrences(
                of: #"\\\((?:[^()]|\((?:[^()]|\([^()]*\))*\))*\)"#, with: " ", options: .regularExpression)
            if phrases.contains(where: { hit($0, visible) }) || (hit(profile, visible) && hit(account, visible))
                || hit(commander, visible) {
                out.append((i + 1, text.trimmingCharacters(in: .whitespaces)))
            }
        }
        return out
    }

    private func bannedLabelViolations() throws -> (new: [String], stale: [String]) {
        let config = try Self.bannedConfig()
        let root = Self.repoRoot()
        var found: [String] = []
        var where_: [String: String] = [:]
        for dir in ["menubar/Sources", "ios/Sources"] {
            guard let walker = FileManager.default.enumerator(atPath: root.appendingPathComponent(dir).path) else { continue }
            for case let rel as String in walker where rel.hasSuffix(".swift") && !rel.contains(".build") {
                let path = dir + "/" + rel
                let text = try String(contentsOf: root.appendingPathComponent(path), encoding: .utf8)
                for h in Self.bannedLabelHits(in: text, config: config) {
                    let key = Self.bannedKey(path: path, text: h.text)
                    found.append(key)
                    where_[key] = "\(path):\(h.line)"
                }
            }
        }
        XCTAssertGreaterThan(found.count + config.allowlist.count + (config.exemptions?.count ?? 0), 0, "banned-label scan found nothing to compare; path drifted?")
        // The allowlist is a multiset of keys: a repeated literal repeats the entry.
        var allow: [String: Int] = [:]
        for e in config.allowlist + (config.exemptions ?? []).map(\.entry) {
            let key = String(e.split(separator: " ", maxSplits: 1).first ?? "")
            if key.hasPrefix("menubar/") || key.hasPrefix("ios/") { allow[key, default: 0] += 1 }
        }
        var have: [String: Int] = [:]
        var fresh: [String] = []
        for k in found {
            have[k, default: 0] += 1
            if have[k]! > (allow[k] ?? 0) { fresh.append(where_[k] ?? k) }
        }
        var stale: [String] = []
        for (k, n) in allow where (have[k] ?? 0) < n { stale.append(k) }
        return (fresh.sorted(), stale.sorted())
    }

    func testNoBannedLabelInSwiftLiteralsBeyondTheAllowlist() throws {
        let r = try bannedLabelViolations()
        XCTAssertEqual(r.new, [], "banned label (see contract/vocab.json concept_labels); fix it, do not allowlist it")
        XCTAssertEqual(r.stale, [], "fixed? remove the entry from contract/banned_labels.json allowlist")
    }

    /// An exemption is a permanent exception, so it must say why in writing.
    func testEveryBannedLabelExemptionCarriesAReason() throws {
        let config = try Self.bannedConfig()
        for x in config.exemptions ?? [] {
            XCTAssertGreaterThanOrEqual(x.reason.trimmingCharacters(in: .whitespaces).count, 40, "exemption without a written reason: \(x.entry)")
            XCTAssertNotNil(x.entry.range(of: #"^[^ ]+#[0-9a-f]{12} "#, options: .regularExpression), "malformed exemption entry: \(x.entry)")
        }
        // The check can fail: a reasonless exemption is rejected.
        XCTAssertLessThan(Exemption(entry: "a#0123456789ab x", reason: "").reason.count, 40)
    }

    /// The lint must be seen red: each shape is caught, clean text is not.
    func testBannedLabelScannerCatchesEachShape() throws {
        let config = try Self.bannedConfig()
        let drift = """
        Text("Guardrail profile")
        Text("Security personas")
        Text("Crew role: none")
        Text("Pick a Profile to sign in")
        Text("Summon the Commander agent here")
        """
        XCTAssertEqual(Self.bannedLabelLines(in: drift, config: config), [1, 2, 3, 4, 5])
        let clean = """
        // guardrail profile in a comment
        let guardrailProfile = 1
        Text("Guardrails")
        Text("Profile: reviewer")
        Text("\\(identity.provider) account \\(identity.profile)")
        let slug = "commander"
        // Commander in a comment
        """
        XCTAssertEqual(Self.bannedLabelLines(in: clean, config: config), [])
    }

    func testEachSurfaceTitleEqualsItsConstant() {
        XCTAssertEqual(ProjectDetailView.Tab.graph.displayName, ProductWorkspace.matrix.title)
        // Storage/route identifier stays compatible.
        XCTAssertEqual(ProjectDetailView.Tab.graph.rawValue, "Graph")

        let palette = Dictionary(uniqueKeysWithValues: KBCommandAction.palette.map { ($0.id, $0) })
        XCTAssertEqual(palette["home"]?.title, "Bridge (alternate shortcut)")
        XCTAssertEqual(palette["home"]?.command, "home")
        XCTAssertEqual(palette["monitor"]?.title, ProductWorkspace.monitor.title)
        XCTAssertEqual(palette["monitor"]?.command, "monitor")
        XCTAssertEqual(palette["matrix"]?.title, ProductWorkspace.matrix.title)
        XCTAssertEqual(palette["matrix"]?.command, "allGraph")
        XCTAssertEqual(palette["experiments"]?.title, ProductWorkspace.experiments.title)
        XCTAssertEqual(palette["experiments"]?.command, "experiments")
    }

    func testReplayDocumentHeadingUsesTheConstant() throws {
        let files = Dictionary(uniqueKeysWithValues: try sourceFiles())
        XCTAssertTrue(files["ReplayDoc.swift"]?.contains("ProductWorkspace.replay.title") == true)
        XCTAssertTrue(files["ExperimentsView.swift"]?.contains("ProductWorkspace.experiments.title") == true)
        XCTAssertTrue(files["MonitorDialog.swift"]?.contains("ProductWorkspace.monitor.title") == true)
    }
}
