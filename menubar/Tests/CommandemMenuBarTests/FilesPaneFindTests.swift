import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class FilesPaneFindTests: ProjectPaneFindFixture {
    func testMountedFilesHostRoutesCommandFToExistingFilterInEitherPane() throws {
        for secondary in [false, true] {
            let (w, _) = try mount(secondary: secondary)
            let f = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Filter files…" })
            w.makeFirstResponder(w.contentView)
            try click(w)
            XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w))
            settle(w)
            XCTAssertTrue(f.currentEditor() === w.firstResponder)
            XCTAssertNotNil(f.currentEditor())
        }
    }
    func testRepeatedFindPreservesQueryAndForeignTargetDoesNotFocus() throws {
        let (w, key) = try mount()
        let f = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Filter files…" })
        XCTAssertTrue(PaneFindRequest.post(in: w, paneKey: key, tab: .files)); settle(w)
        let editor = try XCTUnwrap(f.currentEditor() as? NSTextView)
        editor.insertText("alpha", replacementRange: NSRange(location: 0, length: 0)); settle(w)
        XCTAssertEqual(f.stringValue, "alpha")
        XCTAssertTrue(PaneFindRequest.post(in: w, paneKey: key, tab: .files)); settle(w)
        XCTAssertEqual(f.stringValue, "alpha")
        editor.doCommand(by: #selector(NSResponder.cancelOperation(_:))); settle(w)
        XCTAssertEqual(f.stringValue, "")
        XCTAssertNil(f.currentEditor())
        w.makeFirstResponder(w.contentView)
        XCTAssertFalse(PaneFindRequest.post(in: w, paneKey: key + "foreign", tab: .files)); settle(w)
        XCTAssertNil(f.currentEditor())
        XCTAssertEqual(f.stringValue, "")
    }
}
