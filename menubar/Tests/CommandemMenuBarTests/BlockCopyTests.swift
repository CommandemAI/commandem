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
/// The payload is addressed by INDEX rather than embedded in the URL, so the
/// contract worth pinning is that indices track the document currently on
/// screen -- a stale index would copy the wrong block, which is a quiet,
/// nasty failure (you paste something plausible and wrong).
final class BlockCopyTests: XCTestCase {

    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    override func setUp() {
        super.setUp()
        // recentCopy is a process-wide static; clear any leak from a prior
        // test so a build here doesn't inherit a stray checkmark.
        TranscriptDoc.clearCopyResult()
    }

    private func msg(_ text: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: "assistant", text: text)
    }

    func testEveryCodeFenceGetsACopyControl() {
        let doc = TranscriptDoc.build([msg("here\n\n```swift\nlet x = 1\n```\n")],
                                      style: style, newMarker: nil)
        XCTAssertTrue(doc.string.contains("copy"), "a fence must offer to copy itself")
        var hosts: [String] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let u = v as? URL, u.host == "copyblock" { hosts.append(u.absoluteString) }
        }
        XCTAssertEqual(hosts.count, 1)
    }

    func testTheRegisteredPayloadIsTheFencesOwnText() {
        _ = TranscriptDoc.build([msg("```swift\nlet answer = 42\n```")],
                                style: style, newMarker: nil)
        XCTAssertEqual(TranscriptDoc.copyPayload(0)?.trimmingCharacters(in: .whitespacesAndNewlines),
                       "let answer = 42")
    }

    /// Two fences must not share a payload -- the failure would be copying the
    /// wrong block, which pastes something plausible and wrong.
    func testMultipleFencesGetDistinctPayloads() {
        _ = TranscriptDoc.build([msg("```sh\nfirst\n```\n\ntext\n\n```sh\nsecond\n```")],
                                style: style, newMarker: nil)
        XCTAssertEqual(TranscriptDoc.copyPayload(0)?.trimmingCharacters(in: .whitespacesAndNewlines),
                       "first")
        XCTAssertEqual(TranscriptDoc.copyPayload(1)?.trimmingCharacters(in: .whitespacesAndNewlines),
                       "second")
    }

    /// A rebuild RESETS the registry, so indices always address the document
    /// on screen rather than accumulating across renders.
    func testRebuildResetsTheRegistry() {
        _ = TranscriptDoc.build([msg("```sh\nold\n```")], style: style, newMarker: nil)
        _ = TranscriptDoc.build([msg("```sh\nnew\n```")], style: style, newMarker: nil)
        XCTAssertEqual(TranscriptDoc.copyPayload(0)?.trimmingCharacters(in: .whitespacesAndNewlines),
                       "new", "index 0 must mean the CURRENT document's first fence")
        XCTAssertNil(TranscriptDoc.copyPayload(1),
                     "the previous build's entries must not linger")
    }

    func testAnOutOfRangeIndexIsNilRatherThanACrash() {
        _ = TranscriptDoc.build([msg("no fences here")], style: style, newMarker: nil)
        XCTAssertNil(TranscriptDoc.copyPayload(0))
        XCTAssertNil(TranscriptDoc.copyPayload(-1))
        XCTAssertNil(TranscriptDoc.copyPayload(99))
    }

    /// A fence with no language still gets the control: "```" blocks are the
    /// commonest shape for a pasted command, which is exactly the case the
    /// owner raised.
    func testAnUnlabelledFenceStillOffersCopy() {
        let doc = TranscriptDoc.build([msg("```\nbrew install jq\n```")],
                                      style: style, newMarker: nil)
        XCTAssertTrue(doc.string.contains("copy"))
        XCTAssertEqual(TranscriptDoc.copyPayload(0)?.trimmingCharacters(in: .whitespacesAndNewlines),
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

    func testDocumentRendersACheckmarkAfterASuccessfulCopy() {
        let code = "```sh\ndig NS example.com\n```"
        let m = msg(code)
        // Build once so the fence's payload string is the exact content hashed.
        _ = TranscriptDoc.build([m], style: style, newMarker: nil)
        let payload = TranscriptDoc.copyPayload(0)!
        TranscriptDoc.noteCopyResult(hash: payload.hashValue, ok: true)
        let doc = TranscriptDoc.build([m], style: style, newMarker: nil)
        XCTAssertTrue(doc.string.contains("\u{2713} copied"),
                      "a successful copy flips the control to a checkmark")
        XCTAssertFalse(doc.string.contains("\u{29C9} copy"),
                       "the plain copy affordance is replaced while confirmed")
    }

    func testDocumentRendersAnErrorMarkAfterAFailedCopy() {
        let m = msg("```sh\nfailing copy\n```")
        _ = TranscriptDoc.build([m], style: style, newMarker: nil)
        let payload = TranscriptDoc.copyPayload(0)!
        TranscriptDoc.noteCopyResult(hash: payload.hashValue, ok: false)
        let doc = TranscriptDoc.build([m], style: style, newMarker: nil)
        XCTAssertTrue(doc.string.contains("copy failed"),
                      "a failed copy shows an error mark, never a checkmark")
        XCTAssertFalse(doc.string.contains("\u{2713} copied"))
    }

    /// After the confirmation clears, the fence returns to the plain control --
    /// proving the key-driven cache flip is reversible, not a stuck checkmark.
    func testDocumentRevertsToPlainCopyAfterClear() {
        let m = msg("```sh\nls -la\n```")
        _ = TranscriptDoc.build([m], style: style, newMarker: nil)
        let payload = TranscriptDoc.copyPayload(0)!
        TranscriptDoc.noteCopyResult(hash: payload.hashValue, ok: true)
        _ = TranscriptDoc.build([m], style: style, newMarker: nil) // shows checkmark
        TranscriptDoc.clearCopyResult()
        let doc = TranscriptDoc.build([m], style: style, newMarker: nil)
        XCTAssertTrue(doc.string.contains("\u{29C9} copy"),
                      "clearing restores the plain copy control")
        XCTAssertFalse(doc.string.contains("\u{2713} copied"))
    }
}
