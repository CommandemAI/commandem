import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class AXTreeDumpTests: XCTestCase {
    private func fixture() -> NSView {
        let root = NSView(frame: .zero)
        for i in 0..<3 {
            let b = NSButton(title: "Button \(i)", target: nil, action: nil)
            root.addSubview(b)
        }
        let t = NSTextField(labelWithString: "hello")
        root.addSubview(t)
        return root
    }

    func testHistogramCountsRolesAndSamples() {
        let r = AXTreeDump.build(root: fixture())
        XCTAssertEqual(r.roles["AXButton"], 3)
        XCTAssertEqual(r.roles["AXStaticText"], 1)
        XCTAssertEqual(r.total, 5)
        XCTAssertFalse(r.truncated)
        XCTAssertEqual(r.samples["AXButton"]?.first, "Button 0")
    }

    func testCapsRecordTruncation() {
        var limits = AXTreeDump.Limits()
        limits.maxNodes = 3
        limits.maxSamplesPerRole = 1
        let r = AXTreeDump.build(root: fixture(), limits: limits)
        XCTAssertEqual(r.total, 3)
        XCTAssertTrue(r.truncated)
        XCTAssertTrue(r.truncatedBy.contains("maxNodes"))
        XCTAssertLessThanOrEqual(r.samples["AXButton"]?.count ?? 0, 1)
        var d = AXTreeDump.Limits(); d.maxDepth = 0
        let shallow = AXTreeDump.build(root: fixture(), limits: d)
        XCTAssertEqual(shallow.total, 1)
        XCTAssertTrue(shallow.truncatedBy.contains("maxDepth"))
    }
}
