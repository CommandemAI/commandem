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

    func testEachSurfaceTitleEqualsItsConstant() {
        XCTAssertEqual(ProjectDetailView.Tab.graph.displayName, ProductWorkspace.matrix.title)
        // Storage/route identifier stays compatible.
        XCTAssertEqual(ProjectDetailView.Tab.graph.rawValue, "Graph")

        let palette = Dictionary(uniqueKeysWithValues: KBCommandAction.palette.map { ($0.id, $0) })
        XCTAssertEqual(palette["home"]?.title, ProductWorkspace.commandCenter.title)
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
