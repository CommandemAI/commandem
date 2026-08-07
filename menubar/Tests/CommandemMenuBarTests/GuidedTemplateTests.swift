import XCTest
@testable import CommandemMenuBar

// The guided wizard's blueprint -> scaffold mapping. This exists because the
// mapping silently degraded the flow: every web blueprint resolved to "node"
// or "bare", so "Landing page" scaffolded an EMPTY folder while real starters
// (astro, next) shipped unused in `commandem new`. Nothing failed loudly --
// the wizard just felt thin.
final class GuidedTemplateTests: XCTestCase {
    func testNoBlueprintScaffoldsAnEmptyFolder() {
        let blueprints = ["site-landing", "site-portfolio", "site-blog",
                          "site-docs", "site-dashboard", "site-store",
                          "app-api", "app-cli",
                          "app-macos", "app-mobile", "app-python",
                          "app-rust", "app-desktop", "app-data"]
        for b in blueprints {
            let t = GuidedBlueprint.template(for: b)
            XCTAssertNotEqual(t, "bare", "\(b) scaffolds an empty folder")
            XCTAssertFalse(t.isEmpty, "\(b) has no template")
        }
    }

    // Static-web blueprints get Astro (static-first + a11y + Lighthouse);
    // dashboard/store are honestly framework apps.
    func testWebBlueprintsMatchTheirQualityBar() {
        XCTAssertTrue(GuidedBlueprint.template(for: "site-landing").hasPrefix("astro"))
        XCTAssertTrue(GuidedBlueprint.template(for: "site-blog").hasPrefix("astro"))
        XCTAssertTrue(GuidedBlueprint.template(for: "site-portfolio").hasPrefix("astro"))
        XCTAssertEqual(GuidedBlueprint.template(for: "site-dashboard"), "next")
        XCTAssertEqual(GuidedBlueprint.template(for: "site-store"), "next")
    }

    // Native app blueprints scaffold Swift, not an empty folder.
    func testNativeAppBlueprintsScaffoldSwift() {
        XCTAssertEqual(GuidedBlueprint.template(for: "app-macos"), "swift")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-mobile"), "swift")
    }

    // Breadth: each new family scaffolds its own real toolchain.
    func testBreadthBlueprintsMapToTheirToolchain() {
        XCTAssertEqual(GuidedBlueprint.template(for: "app-python"), "python")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-data"), "python")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-rust"), "rust")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-desktop"), "node")
    }

    func testServiceBlueprintsStayGo() {
        XCTAssertEqual(GuidedBlueprint.template(for: "app-api"), "go")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-cli"), "go")
    }

    func testUnknownBlueprintFallsBackToARealScaffold() {
        XCTAssertNotEqual(GuidedBlueprint.template(for: "site-future"), "bare")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-future"), "go")
    }
}

// PDFs are binary, but they are the one binary format the app can display.
// The Files pane has rendered them since dd32eed while the sidebar browser
// dead-ended at "Binary file (not editable)" -- the same file, two viewers,
// one feature. This pins the classifier both viewers now share.
final class PDFDetectionTests: XCTestCase {
    func testPDFsAreDetectedCaseInsensitively() {
        XCTAssertTrue(fileIsPDF("report.pdf"))
        XCTAssertTrue(fileIsPDF("REPORT.PDF"))
        XCTAssertTrue(fileIsPDF("a/b/paper.Pdf"))
    }

    func testNonPDFsAreNot() {
        for n in ["notes.md", "main.swift", "archive.pdf.zip", "pdf", "x.pdfx"] {
            XCTAssertFalse(fileIsPDF(n), "\(n) misdetected as a PDF")
        }
    }

    // A PDF must not be classed as an image; they take different viewers.
    func testPDFIsNotAnImage() {
        XCTAssertFalse(fileIsImage("report.pdf"))
    }
}
