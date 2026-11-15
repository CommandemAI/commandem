import Foundation
import XCTest

/// Finite brand-title guard; not a Swift lexer or general data-flow scanner.
/// Plain prose and platform identities are excluded by the canonical-title pattern.
final class BrandWordmarkSourceGuardTests: XCTestCase {
    private var source: URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
    }

    private func read(_ name: String) throws -> String {
        try String(contentsOf: source.appendingPathComponent(name), encoding: .utf8)
    }

    func testTheThreeNativeBrandHeadingsUseTheSharedLeafAndKeepTheirFonts() throws {
        let expected = [
            ("HomeVitals.swift", "CommandemWordmark().font(.headline)"),
            ("OverviewDialog.swift", "CommandemWordmark(prefix: \"Welcome to \").font(.title2.weight(.bold))"),
            ("PrivateDemoView.swift", "CommandemWordmark().font(.title.weight(.bold))"),
        ]
        for (file, join) in expected {
            XCTAssertTrue(try read(file).contains(join),
                          "Brand heading must use the one inherited wordmark leaf: \(file)")
        }
    }

    func testCanonicalBrandTitlesCannotBypassTheSharedLeaf() throws {
        // Covers plain/verbatim Text and Label, whitespace, and up to eight raw
        // delimiters for the known canonical brand titles. It does not attempt
        // arbitrary escaped/computed/localized Swift constant interpretation.
        let pattern = "\\b(?:Text|Label)\\s*\\(\\s*(?:verbatim\\s*:\\s*)?#{0,8}\"(?:Welcome to |About )?Commandem\"#{0,8}\\s*(?=\\)|,)"
        let expression = try NSRegularExpression(pattern: pattern)
        let files = try FileManager.default.contentsOfDirectory(at: source,
            includingPropertiesForKeys: nil).filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 100, "Source-root admission failed")
        for file in files where file.lastPathComponent != "CommandemWordmark.swift" {
            let text = try String(contentsOf: file, encoding: .utf8)
            let matches = expression.matches(in: text, range: NSRange(text.startIndex..., in: text))
            XCTAssertTrue(matches.isEmpty, "Canonical brand title outside the shared leaf: \(file.lastPathComponent)")
        }
    }

    func testProjectNamesAndPlatformIdentitiesRemainPlain() throws {
        let window = try read("CommandemWindow.swift")
        XCTAssertTrue(window.contains("Text(project.name).font(.title2).bold()"))
        XCTAssertTrue(window.contains(".navigationTitle(\"Commandem\")"))
        XCTAssertTrue(try read("CommandemApp.swift").contains("WindowGroup(\"Commandem\", id:"))
        XCTAssertFalse(window.contains("project.name == \"Commandem\""),
                       "Do not recolour a project by matching its name")
    }
}
