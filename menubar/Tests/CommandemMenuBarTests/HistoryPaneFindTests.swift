import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class HistoryPaneFindTests: ProjectPaneFindFixture {
    func testMountedHistoryHostRoutesFindToExistingSessionFieldInEitherPane() throws {
        for secondary in [false, true] {
            let (w, _) = try mount(tab: .history, secondary: secondary)
            let f = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Search sessions" })
            w.makeFirstResponder(w.contentView); try click(w)
            XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w))
            settle(w)
            XCTAssertNotNil(f.currentEditor())
            XCTAssertTrue(f.currentEditor() === w.firstResponder)
        }
    }
    func testRepeatedHistoryFindPreservesQueryThenEscapeClearsWithoutForeignFocus() throws {
        let (w, key) = try mount(tab: .history)
        let f = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Search sessions" })
        XCTAssertTrue(PaneFindRequest.post(in: w, paneKey: key, tab: .history)); settle(w)
        let editor = try XCTUnwrap(f.currentEditor() as? NSTextView)
        editor.insertText("saved", replacementRange: NSRange(location: 0, length: 0)); settle(w)
        XCTAssertEqual(f.stringValue, "saved")
        XCTAssertTrue(PaneFindRequest.post(in: w, paneKey: key, tab: .history)); settle(w)
        XCTAssertEqual(f.stringValue, "saved")
        editor.doCommand(by: #selector(NSResponder.cancelOperation(_:))); settle(w)
        XCTAssertEqual(f.stringValue, ""); XCTAssertNil(f.currentEditor())
        XCTAssertFalse(PaneFindRequest.post(in: w, paneKey: key + "foreign", tab: .history))
        XCTAssertNil(f.currentEditor())
    }
}
