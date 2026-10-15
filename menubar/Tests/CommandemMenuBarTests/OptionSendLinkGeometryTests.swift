import AppKit
import XCTest
@testable import CommandemMenuBar

/// Regression test for the CONVICTED mechanism behind "Use N selected does
/// nothing" (owner report 2026-10-13: tapping a checkbox works, but tapping
/// the "Use N selected" button never loads the composer), pinned at the
/// layer that actually failed: TEXT LAYOUT GEOMETRY, not click dispatch.
///
/// A real-click synthetic-`NSEvent` harness (the first attempt at pinning
/// this) was abandoned as UNTRUSTWORTHY: its own calibration check --
/// clicking the checkbox marker, which the owner confirms physically works
/// -- ALSO failed to fire `clickedOnLink` under `NSWindow.sendEvent` in a
/// headless, non-active `swift test` process, so a RED on optionsend there
/// was equally explained by the harness never engaging AppKit's real link
/// dispatch at all, in either case.
///
/// The real mechanism was instead convicted against a REAL, on-screen,
/// activated window (`OptionSendLiveProbe.swift` /
/// `scripts/verify-optionsend-click.sh`, isolated-bundle doctrine, never the
/// shared installed app): there, the SAME calibration click (checkbox) DID
/// fire, proving click delivery itself works -- yet a click at the
/// geometrically-computed midpoint of "Use N selected" never reached
/// `clickedOnLink` at all (confirmed via `COMMANDEM_TRACE_LINKS=1` stderr
/// tracing added for this diagnosis). The named cause: the optionsend
/// link's bounding rect measured 303pt wide for a label ("Use 1 selected",
/// 11pt semibold) that renders nowhere near that wide, because the trailing
/// "\n" carried the SAME `.link` attribute as the visible text, and that
/// paragraph style carries no `tailIndent` (unlike an option row's
/// `tail: -14`) -- so `NSLayoutManager.boundingRect(forGlyphRange:)` for a
/// `.link` range ending in a newline extends to the newline's own
/// caret-placement "glyph", which fills the REST of the line out to the
/// container's full width. A click aimed at the middle of what looks
/// clickable -- the real geometry both a human's click and this very API
/// land on -- fell in that phantom extension, well past the real glyphs,
/// where AppKit's link dispatch finds nothing to hit. Fixed in
/// `TranscriptDoc.optionChips()` by splitting the trailing newline into its
/// own, unlinked run (identical paragraph style, so layout is unchanged;
/// only the `.link` attribute's extent shrinks to the rendered label).
///
/// This IS testable deterministically and headlessly, with no window and no
/// event synthesis: lay the block out in the SAME TextKit stack
/// `AppKitTranscriptView.makeNSView` builds and assert the optionsend
/// link's range excludes the trailing newline, and that its bounding rect
/// stays tight around the visible label instead of ballooning to the
/// container width. Both assertions are RED against the pre-fix
/// construction and GREEN after it (verified by hand against both).
final class OptionSendLinkGeometryTests: XCTestCase {
    override func setUp() {
        super.setUp()
        TranscriptDoc.resetCopyPayloads()
        TranscriptDoc.clearOptionChecks()
    }

    override func tearDown() {
        TranscriptDoc.resetCopyPayloads()
        TranscriptDoc.clearOptionChecks()
        super.tearDown()
    }

    private let style = TranscriptDoc.Style(bodySize: 13, designName: "default")

    private func firstLink(host: String, in s: NSAttributedString) -> (url: URL, range: NSRange)? {
        var found: (URL, NSRange)?
        s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, r, stop in
            if let u = v as? URL, u.host == host { found = (u, r); stop.pointee = true }
        }
        return found
    }

    /// Lays a real options-multi block out in the SAME TextKit stack
    /// `AppKitTranscriptView.makeNSView` builds (BubbleLayoutManager, a
    /// 420pt-wide container, zero line-fragment padding), optionally with
    /// one box pre-checked so "Use N selected" renders.
    private func layout(_ body: String, checkedID: Int?)
        -> (doc: NSAttributedString, lm: NSLayoutManager, tc: NSTextContainer) {
        let m = CommandemChat.ChatMessage(role: "assistant", text: body)
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [])
        if let checkedID { TranscriptDoc.toggleOption(checkedID) }
        let doc = TranscriptDoc.buildWithRanges([m], style: style, newMarker: nil, policy: policy).text

        let storage = NSTextStorage()
        let lm = BubbleLayoutManager()
        let tc = NSTextContainer(size: NSSize(width: 420, height: CGFloat.greatestFiniteMagnitude))
        tc.widthTracksTextView = true
        tc.lineFragmentPadding = 0
        storage.addLayoutManager(lm)
        lm.addTextContainer(tc)
        storage.setAttributedString(doc)
        lm.ensureLayout(for: tc)
        return (doc, lm, tc)
    }

    /// Finds the toggle id for "Alpha" and returns a layout with it checked
    /// (so "Use N selected" is the live, clickable state, not the inert
    /// "(check one or more)" placeholder).
    private func checkedLayout(_ body: String) throws
        -> (doc: NSAttributedString, lm: NSLayoutManager, tc: NSTextContainer) {
        let probe = layout(body, checkedID: nil)
        guard let toggle = firstLink(host: "optiontoggle", in: probe.doc) else {
            throw XCTSkip("fixture must render an optiontoggle link")
        }
        let id = try XCTUnwrap(Int(toggle.url.pathComponents.filter { $0 != "/" }.first ?? ""))
        return layout(body, checkedID: id)
    }

    func testOptionSendLinkRangeExcludesTheTrailingNewline() throws {
        let body = "Pick:\n\n```options-multi\nAlpha\nBeta\n```\n"
        let checked = try checkedLayout(body)
        guard let send = firstLink(host: "optionsend", in: checked.doc) else {
            return XCTFail("fixture must render an optionsend link once a box is checked")
        }

        let lastCharIndex = send.range.location + send.range.length - 1
        let lastChar = (checked.doc.string as NSString).substring(
            with: NSRange(location: lastCharIndex, length: 1))
        XCTAssertNotEqual(lastChar, "\n",
                          "the optionsend .link range must not include its own trailing newline -- "
                          + "that is what balloons its bounding rect to the full container width "
                          + "(see testOptionSendLinkGeometryStaysNearTheVisibleLabel)")
    }

    func testOptionSendLinkGeometryStaysNearTheVisibleLabel() throws {
        let body = "Pick:\n\n```options-multi\nAlpha\nBeta\n```\n"
        let checked = try checkedLayout(body)
        guard let send = firstLink(host: "optionsend", in: checked.doc) else {
            return XCTFail("fixture must render an optionsend link once a box is checked")
        }
        let glyphs = checked.lm.glyphRange(forCharacterRange: send.range, actualCharacterRange: nil)
        let rect = checked.lm.boundingRect(forGlyphRange: glyphs, in: checked.tc)

        // Measured BEFORE the fix, in the live-window probe: 303pt for a
        // label that is "Use 1 selected" at 11pt semibold -- nowhere near
        // that wide. A generous ceiling (half the 420pt container) still
        // catches the regression without being a brittle pixel-exact
        // assertion against font metrics. This is the direct geometry proof
        // of the mechanism: a real NSEvent click at the midpoint of a
        // 303pt-wide rect for a ~79pt-wide label lands in dead space past
        // the glyphs -- exactly what the live-window probe measured
        // (OptionSendLiveProbe.swift / scripts/verify-optionsend-click.sh;
        // `clickedOnLink` never invoked) before this fix, and measured
        // firing correctly (composer draft "Alpha") after it. A bare
        // NSLayoutManager/NSTextContainer with no hosting NSTextView (as
        // built here) does not reproduce glyph positions precisely enough
        // for a further in-process hit-test to be a reliable assertion --
        // that end-to-end proof is what the live-window probe is for; this
        // test pins the geometry regression a unit test CAN assert
        // deterministically.
        XCTAssertLessThan(rect.width, 210,
                          "the optionsend link's bounding rect ballooned toward the full container "
                          + "width (\(rect.width)pt) -- the newline-in-the-link-range regression "
                          + "that put a real click's midpoint past the visible glyphs")
    }

    /// Owner report 2026-10-15: "options like this still don't work when
    /// they're followed by text" -- a DIFFERENT failure than b201ddbb's
    /// phantom-width regression (that fix stands; this proves it). Pins that
    /// a LATER message in the transcript cannot reopen the geometry bug: the
    /// optionsend link's range and bounding rect must stay exactly as tight
    /// when a message follows the options block as when it is the last
    /// message (OptionSendLinkGeometryStaysNearTheVisibleLabel, above).
    /// Ruling this layer out is what pointed the investigation at the
    /// VIEWPORT instead -- see OptionPendingSelectionAutoScrollTests.
    func testOptionSendLinkGeometryUnaffectedByAFollowingMessage() throws {
        let body = "Pick:\n\n```options-multi\nAlpha\nBeta\n```\n"
        let m0 = CommandemChat.ChatMessage(role: "assistant", text: body)
        let m1 = CommandemChat.ChatMessage(role: "assistant", text: "A later message after the options block.")
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [])

        let probe = TranscriptDoc.buildWithRanges([m0, m1], style: style, newMarker: nil, policy: policy).text
        guard let toggle = firstLink(host: "optiontoggle", in: probe) else {
            return XCTFail("fixture must render an optiontoggle link")
        }
        let id = try XCTUnwrap(Int(toggle.url.pathComponents.filter { $0 != "/" }.first ?? ""))
        TranscriptDoc.toggleOption(id)
        defer { TranscriptDoc.clearOptionChecks() }

        let doc = TranscriptDoc.buildWithRanges([m0, m1], style: style, newMarker: nil, policy: policy).text
        guard let send = firstLink(host: "optionsend", in: doc) else {
            return XCTFail("fixture must render an optionsend link once a box is checked")
        }
        let lastCharIndex = send.range.location + send.range.length - 1
        let lastChar = (doc.string as NSString).substring(with: NSRange(location: lastCharIndex, length: 1))
        XCTAssertNotEqual(lastChar, "\n",
                          "the optionsend range must not include its trailing newline even with a "
                          + "later message present")

        let storage = NSTextStorage()
        let lm = BubbleLayoutManager()
        let tc = NSTextContainer(size: NSSize(width: 420, height: CGFloat.greatestFiniteMagnitude))
        tc.widthTracksTextView = true
        tc.lineFragmentPadding = 0
        storage.addLayoutManager(lm)
        lm.addTextContainer(tc)
        storage.setAttributedString(doc)
        lm.ensureLayout(for: tc)
        let glyphs = lm.glyphRange(forCharacterRange: send.range, actualCharacterRange: nil)
        let rect = lm.boundingRect(forGlyphRange: glyphs, in: tc)
        XCTAssertLessThan(rect.width, 210,
                          "a following message must not reopen the phantom-width regression "
                          + "(rect=\(rect.width)pt)")
    }
}
