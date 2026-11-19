import AppKit
import XCTest
@testable import CommandemMenuBar

/// A SwiftUI picture row holds its box while it loads, so the text below
/// does not jump when the picture arrives.
final class TranscriptMediaRowBoxTests: XCTestCase {
    func testTheRowReservesItsBoxWhileLoadingAndKeepsTheLoadedShape() {
        XCTAssertEqual(TranscriptMedia.rowBox(loading: true, picture: nil), TranscriptMedia.box(for: nil), "reserved while loading")
        let image = NSImage(size: NSSize(width: 100, height: 50))
        XCTAssertEqual(TranscriptMedia.rowBox(loading: false, picture: image), NSSize(width: 100, height: 50))
        XCTAssertNil(TranscriptMedia.rowBox(loading: false, picture: nil), "failed: the label, no empty box")
    }
}
