import XCTest
@testable import CommandemMenuBar

/// A multi-select checkbox must REDRAW checked after a toggle when the
/// document is rebuilt through the real path -- TranscriptDoc.fragment(), which
/// CACHES a message's rendering. Owner report (2026-09-16 screenshot): "i
/// couldn't select any of those boxes". The pure optionChips() round trip
/// always passed; the cache in front of it returned the stale unchecked
/// rendering because the option-check state was not part of the cache key.
final class OptionToggleRoundTripProbeTests: XCTestCase {
    private let body = "Closing the issues touches GitHub, so pick:\n\n```options-multi\nClose the issues\nRepoint the doc\nLeave both\n```\n"

    private func firstToggleIndex(in s: NSAttributedString) -> Int? {
        var found: Int?
        s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, _, stop in
            if let u = v as? URL, u.host == "optiontoggle",
               let i = Int(u.pathComponents.filter({ $0 != "/" }).first ?? "") { found = i; stop.pointee = true }
        }
        return found
    }

    func testToggleRedrawsCheckedThroughTheFragmentCache() {
        TranscriptDoc.clearOptionChecks()
        let style = TranscriptDoc.Style(bodySize: 13, designName: "default")
        let m = CommandemChat.ChatMessage(role: "assistant", text: body)
        let before = TranscriptDoc.fragment(m, style: style)
        XCTAssertTrue(before.string.contains("\u{2610}"), "starts unchecked")
        guard let i = firstToggleIndex(in: before) else { return XCTFail("no optiontoggle link") }

        TranscriptDoc.toggleOption(i)                 // what the click handler does
        let after = TranscriptDoc.fragment(m, style: style)   // what rebuild() does
        XCTAssertTrue(after.string.contains("\u{2611}"),
                      "rebuild must redraw the checked box, not serve the cached unchecked one")
        // "Send N selected" (2026-10-21): renamed from "Use N selected" when
        // the trailer became a real filled button and checking a box
        // started live-populating the composer directly -- see
        // OptionDraftMergeTests / ChatTranscriptDoc.optionChips.
        XCTAssertTrue(after.string.contains("Send 1 selected"))
        TranscriptDoc.clearOptionChecks()
    }
}
