import AppKit
import XCTest
@testable import CommandemMenuBar

/// Per-code-block copy.
///
/// Owner: "we also need better parsing of chat sessions like when there's a
/// message that's supposed to be copied". A code fence is the one thing in a
/// transcript that exists to be taken elsewhere, and hand-selecting it in a
/// scrolling document is fiddly and easy to get wrong at the edges.
///
/// The payload is addressed by a CONTENT-HASH id carried in the URL, so the
/// contract worth pinning is that an id resolves to its own block's text and
/// stays valid across rebuilds (including a second transcript pane rebuilding)
/// -- a stale/colliding id would copy the wrong block, a quiet, nasty failure
/// (you paste something plausible and wrong).
final class BlockCopyTests: XCTestCase {

    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    override func setUp() {
        super.setUp()
        // Both stores are process-wide statics; clear any leak from a prior
        // test so a build here starts clean (no stray checkmark, no stray
        // payloads -- payloads now accumulate across builds by design).
        TranscriptDoc.clearCopyResult()
        TranscriptDoc.resetCopyPayloads()
    }

    private func msg(_ text: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: "assistant", text: text)
    }

    /// The copyblock ids embedded in a built document, in document order.
    private func copyIds(_ doc: NSAttributedString) -> [Int] {
        var ids: [Int] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            guard let u = v as? URL, u.host == "copyblock",
                  let s = u.pathComponents.first(where: { $0 != "/" }), let n = Int(s) else { return }
            ids.append(n)
        }
        return ids
    }

    func testEveryCodeFenceGetsACopyControl() {
        let doc = TranscriptDoc.build([msg("here\n\n```swift\nlet x = 1\n```\n")],
                                      style: style, newMarker: nil)
        XCTAssertTrue(doc.string.contains("Copy"), "a fence must offer to copy itself")
        var hosts: [String] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let u = v as? URL, u.host == "copyblock" { hosts.append(u.absoluteString) }
        }
        XCTAssertEqual(hosts.count, 1)
    }

    /// The copy control is a BUTTON CHIP, not a bare text-link (owner: "i
    /// expected the bash commands to have a copy button next to them"). The
    /// copyblock link run must carry a background fill -- that is what turns a
    /// gray word into an affordance that reads as a button.
    func testCopyControlIsAButtonChipNotBareText() {
        let doc = TranscriptDoc.build([msg("```bash\nmake install\n```")],
                                      style: style, newMarker: nil)
        var sawChip = false
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, range, _ in
            guard let u = v as? URL, u.host == "copyblock" else { return }
            if doc.attribute(.backgroundColor, at: range.location, effectiveRange: nil) != nil {
                sawChip = true
            }
        }
        XCTAssertTrue(sawChip, "the copy control must render as a filled chip (has a background)")
    }

    func testTheRegisteredPayloadIsTheFencesOwnText() {
        let doc = TranscriptDoc.build([msg("```swift\nlet answer = 42\n```")],
                                      style: style, newMarker: nil)
        let ids = copyIds(doc)
        XCTAssertEqual(ids.count, 1)
        XCTAssertEqual(TranscriptDoc.copyPayload(ids[0])?.trimmingCharacters(in: .whitespacesAndNewlines),
                       "let answer = 42")
    }

    /// Two fences must not share a payload -- the failure would be copying the
    /// wrong block, which pastes something plausible and wrong.
    func testMultipleFencesGetDistinctPayloads() {
        let doc = TranscriptDoc.build([msg("```sh\nfirst\n```\n\ntext\n\n```sh\nsecond\n```")],
                                      style: style, newMarker: nil)
        let ids = copyIds(doc)
        XCTAssertEqual(ids.count, 2)
        XCTAssertNotEqual(ids[0], ids[1], "two fences must not share an id")
        XCTAssertEqual(TranscriptDoc.copyPayload(ids[0])?.trimmingCharacters(in: .whitespacesAndNewlines),
                       "first")
        XCTAssertEqual(TranscriptDoc.copyPayload(ids[1])?.trimmingCharacters(in: .whitespacesAndNewlines),
                       "second")
    }

    /// The FIX for the multi-pane copy bug: an id embedded in an on-screen
    /// document stays valid after ANOTHER build. A second transcript pane
    /// rebuilding (or a checkmark-flip rebuild) must NOT invalidate this pane's
    /// live copy ids. The old design reset per build and broke exactly this --
    /// a click then copied the wrong block or failed.
    func testIdsSurviveASubsequentBuild() {
        let docA = TranscriptDoc.build([msg("```sh\nold\n```")], style: style, newMarker: nil)
        let idA = copyIds(docA)[0]
        _ = TranscriptDoc.build([msg("```sh\nnew\n```")], style: style, newMarker: nil)
        XCTAssertEqual(TranscriptDoc.copyPayload(idA)?.trimmingCharacters(in: .whitespacesAndNewlines),
                       "old", "a prior build's id must still resolve after another build (second-pane safe)")
    }

    func testAnUnregisteredIdIsNilRatherThanACrash() {
        _ = TranscriptDoc.build([msg("no fences here")], style: style, newMarker: nil)
        // setUp reset the store and this message registers nothing, so any id
        // resolves to nil (no crash, no stray content).
        XCTAssertNil(TranscriptDoc.copyPayload(0xDEAD_BEEF))
        XCTAssertNil(TranscriptDoc.copyPayload(-999_999))
    }

    /// A fence with no language still gets the control: "```" blocks are the
    /// commonest shape for a pasted command, which is exactly the case the
    /// owner raised.
    func testAnUnlabelledFenceStillOffersCopy() {
        let doc = TranscriptDoc.build([msg("```\nbrew install jq\n```")],
                                      style: style, newMarker: nil)
        XCTAssertTrue(doc.string.contains("Copy"))
        let ids = copyIds(doc)
        XCTAssertEqual(ids.count, 1)
        XCTAssertEqual(TranscriptDoc.copyPayload(ids[0])?.trimmingCharacters(in: .whitespacesAndNewlines),
                       "brew install jq")
    }

    // MARK: - Copy-result feedback (checkmark unless error)
    //
    // Owner: "when the copy button is clicked it changes to a checkmark unless
    // there's an error." The control is a document run, so the flip is driven
    // by a content-hash-keyed result the builder reads -- these pin that
    // contract (match, error flag, window expiry, hash mismatch) plus the
    // actual rendered glyph.

    func testCopyResultReportsSuccess() {
        TranscriptDoc.noteCopyResult(hash: 123, ok: true)
        XCTAssertEqual(TranscriptDoc.copyResult(forHash: 123), true)
    }

    func testCopyResultReportsFailure() {
        TranscriptDoc.noteCopyResult(hash: 7, ok: false)
        XCTAssertEqual(TranscriptDoc.copyResult(forHash: 7), false)
    }

    func testCopyResultIsNilForAnotherBlocksHash() {
        TranscriptDoc.noteCopyResult(hash: 123, ok: true)
        XCTAssertNil(TranscriptDoc.copyResult(forHash: 456),
                     "only the block that was copied flips -- not its neighbours")
    }

    func testClearRevertsToTheCopyControl() {
        TranscriptDoc.noteCopyResult(hash: 99, ok: true)
        XCTAssertEqual(TranscriptDoc.copyResult(forHash: 99), true)
        TranscriptDoc.clearCopyResult()
        XCTAssertNil(TranscriptDoc.copyResult(forHash: 99),
                     "the confirmation is transient -- clear reverts to the copy control")
    }

    /// The cache-key component is what lets a CACHED code fragment repaint the
    /// flip; empty state must not disturb the cache, and a copy must change it.
    func testCopyKeyComponentChangesOnlyWhenConfirmed() {
        TranscriptDoc.clearCopyResult()
        XCTAssertEqual(TranscriptDoc.copyKeyComponent(), "",
                       "no confirmation must leave the fragment cache undisturbed")
        TranscriptDoc.noteCopyResult(hash: 42, ok: true)
        XCTAssertNotEqual(TranscriptDoc.copyKeyComponent(), "",
                          "a copy must change the key so the cached fragment rebuilds")
    }

    /// The chip's glyph and word are joined by NBSP (so the pill is an atomic
    /// run that cannot break across lines). These assertions care about WHICH
    /// state the control is in, not how it is spaced, so they match the two
    /// pieces rather than a literal separator.
    private func docContainsLabel(_ doc: NSAttributedString,
                                  _ glyph: String, _ word: String) -> Bool {
        doc.string.contains(glyph + "\u{00A0}" + word) || doc.string.contains(glyph + " " + word)
    }

    func testDocumentRendersACheckmarkAfterASuccessfulCopy() {
        let code = "```sh\ndig NS example.com\n```"
        let m = msg(code)
        // Build once so the fence's payload string is the exact content hashed.
        let doc0 = TranscriptDoc.build([m], style: style, newMarker: nil)
        let payload = TranscriptDoc.copyPayload(copyIds(doc0)[0])!
        TranscriptDoc.noteCopyResult(hash: payload.hashValue, ok: true)
        let doc = TranscriptDoc.build([m], style: style, newMarker: nil)
        XCTAssertTrue(docContainsLabel(doc, "\u{2713}", "Copied"),
                      "a successful copy flips the control to a checkmark")
        XCTAssertFalse(docContainsLabel(doc, "\u{29C9}", "Copy"),
                       "the plain copy affordance is replaced while confirmed")
    }

    func testDocumentRendersAnErrorMarkAfterAFailedCopy() {
        let m = msg("```sh\nfailing copy\n```")
        let doc0 = TranscriptDoc.build([m], style: style, newMarker: nil)
        let payload = TranscriptDoc.copyPayload(copyIds(doc0)[0])!
        TranscriptDoc.noteCopyResult(hash: payload.hashValue, ok: false)
        let doc = TranscriptDoc.build([m], style: style, newMarker: nil)
        XCTAssertTrue(docContainsLabel(doc, "\u{26A0}", "Failed"),
                      "a failed copy shows an error mark, never a checkmark")
        XCTAssertFalse(docContainsLabel(doc, "\u{2713}", "Copied"))
    }

    /// After the confirmation clears, the fence returns to the plain control --
    /// proving the key-driven cache flip is reversible, not a stuck checkmark.
    func testDocumentRevertsToPlainCopyAfterClear() {
        let m = msg("```sh\nls -la\n```")
        let doc0 = TranscriptDoc.build([m], style: style, newMarker: nil)
        let payload = TranscriptDoc.copyPayload(copyIds(doc0)[0])!
        TranscriptDoc.noteCopyResult(hash: payload.hashValue, ok: true)
        _ = TranscriptDoc.build([m], style: style, newMarker: nil) // shows checkmark
        TranscriptDoc.clearCopyResult()
        let doc = TranscriptDoc.build([m], style: style, newMarker: nil)
        XCTAssertTrue(docContainsLabel(doc, "\u{29C9}", "Copy"),
                      "clearing restores the plain copy control")
        XCTAssertFalse(docContainsLabel(doc, "\u{2713}", "Copied"))
    }
}
