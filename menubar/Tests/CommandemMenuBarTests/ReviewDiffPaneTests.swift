import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ReviewDiffPaneTests: XCTestCase {
    func testLayoutBreakpointsByContentWidth() {
        XCTAssertEqual(ReviewDiffLayout.forWidth(1100), .threeColumn)
        XCTAssertEqual(ReviewDiffLayout.forWidth(1099), .twoColumn)
        XCTAssertEqual(ReviewDiffLayout.forWidth(760), .twoColumn)
        XCTAssertEqual(ReviewDiffLayout.forWidth(759), .itemsOnly)
    }

    func testKeysMapAndNoSingleKeyMergesOrRejects() {
        func e(_ c: String, _ m: NSEvent.ModifierFlags = [], typing: Bool = false) -> ReviewDiffKeyEvent? {
            ReviewDiffKeyRouter.event(chars: c, modifiers: m, textInputFocused: typing)
        }
        XCTAssertEqual(e("j"), .model(.nextItem))
        XCTAssertEqual(e("p"), .model(.prevFile))
        XCTAssertEqual(e("\r"), .focusDiff)
        XCTAssertEqual(e("\u{1b}"), .back)
        for c in ["m", "r", "d", "x", "y", "a"] { XCTAssertNil(e(c), "\(c) must not be a review key") }
        XCTAssertNil(e("j", typing: true), "inactive while a text field has focus")
        XCTAssertNil(e("j", .command), "Cmd-J passes through")
    }

    func testPaneDocumentBuildsTheRealFileDocument() {
        let doc = ReviewDiffPaneDocs.diff(.ready(ReviewDiffSnapshotCatalog.diff), file: 0, mode: .unified, dark: true).string
        XCTAssertTrue(doc.contains("internal/gate/gate.go"))
        XCTAssertTrue(doc.contains("+\tout, err := run(ctx, base)"))
        XCTAssertTrue(ReviewDiffPaneDocs.diff(.branchGone, file: 0, mode: .unified, dark: true).string
            .contains("Branch no longer exists."))
    }

    // MARK: snapshots, off-screen on the host

    private var dir = ""
    private var suiteName = ""
    private var priorOverride: UserDefaults?
    override func setUp() {
        super.setUp()
        // Harness preference writes must never reach the real domain.
        suiteName = "review-diff-pane-tests-" + UUID().uuidString
        priorOverride = TestPrefsOverride.active
        TestPrefsOverride.active = ScratchDefaults(suiteName: suiteName)
        dir = NSTemporaryDirectory() + "review-diff-\(UUID().uuidString)"
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        ReviewDiffPaneDocs.plantBlankDocument = ProcessInfo.processInfo.environment["COMMANDEM_PLANT_BLANK_REVIEW_DIFF"] == "1"
    }
    override func tearDown() {
        TestPrefsOverride.active = priorOverride
        UserDefaults.standard.removePersistentDomain(forName: suiteName)
        ReviewDiffPaneDocs.plantBlankDocument = false
        try? FileManager.default.removeItem(atPath: dir)
        super.tearDown()
    }

    /// Distinct quantized colors in the diff region (right 55%, middle band).
    private func diffRegionColors(_ path: String) throws -> Int {
        let rep = try XCTUnwrap(NSBitmapImageRep(data: try Data(contentsOf: URL(fileURLWithPath: path))))
        var seen = Set<UInt32>()
        let x0 = Int(Double(rep.pixelsWide) * 0.45), y0 = Int(Double(rep.pixelsHigh) * 0.4)
        let y1 = Int(Double(rep.pixelsHigh) * 0.85)
        for y in stride(from: y0, to: y1, by: 2) {
            for x in stride(from: x0, to: rep.pixelsWide, by: 2) {
                guard let c = rep.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else { continue }
                seen.insert(UInt32(c.redComponent * 7) << 16 | UInt32(c.greenComponent * 7) << 8 | UInt32(c.blueComponent * 7))
            }
        }
        return seen.count
    }

    func testPopulatedSnapshotsShowDiffInk() throws {
        Snapshot.renderReviewDiffSamples(into: dir)
        for name in ReviewDiffSnapshotCatalog.names {
            XCTAssertTrue(FileManager.default.fileExists(atPath: "\(dir)/\(name)"), "\(name) missing")
        }
        for name in ReviewDiffSnapshotCatalog.names where name.contains("populated") {
            let colors = try diffRegionColors("\(dir)/\(name)")
            XCTAssertGreaterThanOrEqual(colors, 5,
                "\(name): diff region looks blank (\(colors) colors); added and removed lines must tint it")
        }
    }
}
