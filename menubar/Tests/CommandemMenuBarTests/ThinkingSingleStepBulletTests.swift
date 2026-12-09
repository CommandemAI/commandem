import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-12-09: a "Thinking · 1 step" block drew its one paragraph behind a list dot, which
/// reads as a stray bullet. A lone step renders as plain text; 2+ steps keep their timeline dots. Runs on
/// the `timeline-steps` snapshot fixture so the snapshot case and this check see the same document.
@MainActor
final class ThinkingSingleStepBulletTests: XCTestCase {
    private func built() -> NSString {
        _ = NSApplication.shared
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        style.colour = .vivid; style.dark = true
        style.thinkLook = .timeline
        return TranscriptDoc.buildWithRanges(Snapshot.timelineStepCountsFixture(), style: style, newMarker: nil)
            .text.string as NSString
    }

    /// The first character of the paragraph holding the step text that follows `after`.
    private func lead(_ s: NSString, step: String, after: String) throws -> Unicode.Scalar {
        let anchor = s.range(of: after)
        XCTAssertNotEqual(anchor.location, NSNotFound, after)
        let at = s.range(of: step, range: NSRange(location: anchor.location, length: s.length - anchor.location))
        XCTAssertNotEqual(at.location, NSNotFound, step)
        let para = s.paragraphRange(for: NSRange(location: at.location, length: 0))
        return try XCTUnwrap(s.substring(with: NSRange(location: para.location, length: 1)).unicodeScalars.first)
    }

    func testOneStepThinkingHasNoBulletButKeepsItsHeader() throws {
        let s = built()
        XCTAssertTrue(s.contains("Thinking \u{00B7} 1 step"), "the header stays")
        let first = try lead(s, step: "Reading the journal reader entry point", after: "One step first.")
        XCTAssertFalse(TranscriptDoc.timelineDotScalars.contains(first), "a lone step is plain text, no dot")
        XCTAssertEqual(first, "R")
    }

    func testTwoOrMoreStepsKeepTheirBullets() throws {
        let s = built()
        XCTAssertTrue(s.contains("Thinking \u{00B7} 3 steps"))
        for step in ["Reading the journal reader entry point", "Checking how rows with an empty node are filtered",
                     "Planning the focused test run"] {
            let first = try lead(s, step: step, after: "Now three steps.")
            XCTAssertTrue(TranscriptDoc.timelineDotScalars.contains(first), "\(step) keeps its dot")
        }
        let wrapped = try lead(s, step: "Reading the journal reader entry point", after: "Now a last step that wraps.")
        XCTAssertTrue(TranscriptDoc.timelineDotScalars.contains(wrapped), "two steps keep dots")
    }
}
