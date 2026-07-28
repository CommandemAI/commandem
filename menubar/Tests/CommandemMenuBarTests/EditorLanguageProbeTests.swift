import XCTest
import CodeEditLanguages
@testable import CommandemMenuBar

// Roadmap 54.1 probe: is the monochrome editor a DETECTION failure (every
// file resolves .default -> no grammar) or a query-resolution failure
// (grammar found, highlight queries unloadable)?
final class EditorLanguageProbeTests: XCTestCase {
    // Self-healing: upstream CodeEditLanguages doubles the Resources segment
    // (queryURL appends "Resources/" to a resourceURL already ending in
    // Resources under SwiftPM). build.sh plants the same self-symlink in the
    // release bundles; tests run against the debug bundle, so plant it here
    // too -- which also fixes the debug-run editor. If upstream fixes the
    // path, the symlink is a harmless no-op.
    override func setUp() {
        super.setUp()
        if let res = Bundle(for: type(of: self)).resourceURL { _ = res } // silence unused hint
        let go = CodeLanguage.detectLanguageFrom(url: URL(fileURLWithPath: "/tmp/x.go"))
        guard let q = go.queryURL else { return }
        // q = .../Resources/Resources/tree-sitter-go/highlights.scm; the
        // bundle's real Resources dir is two levels up from the doubled one.
        let doubled = q.deletingLastPathComponent().deletingLastPathComponent() // .../Resources/Resources
        let real = doubled.deletingLastPathComponent()                          // .../Resources
        if !FileManager.default.fileExists(atPath: doubled.path),
           FileManager.default.fileExists(atPath: real.path) {
            try? FileManager.default.createSymbolicLink(atPath: doubled.path,
                                                        withDestinationPath: ".")
        }
    }

    func testDetectionResolvesRealLanguages() {
        let go = CodeLanguage.detectLanguageFrom(url: URL(fileURLWithPath: "/tmp/x.go"))
        let swift = CodeLanguage.detectLanguageFrom(url: URL(fileURLWithPath: "/tmp/x.swift"))
        XCTAssertNotEqual(go.id, CodeLanguage.default.id, "go detection fell to plain")
        XCTAssertNotEqual(swift.id, CodeLanguage.default.id, "swift detection fell to plain")
    }

    func testHighlightQueriesLoad() {
        let go = CodeLanguage.detectLanguageFrom(url: URL(fileURLWithPath: "/tmp/x.go"))
        XCTAssertNotNil(go.language, "tree-sitter grammar pointer missing for go")
        let q = go.queryURL
        XCTAssertNotNil(q, "highlights query URL missing for go")
        if let q { XCTAssertTrue(FileManager.default.fileExists(atPath: q.path),
                                 "query file absent at \(q.path)") }
    }
}
