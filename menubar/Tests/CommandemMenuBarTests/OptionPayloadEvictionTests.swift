import XCTest
@testable import CommandemMenuBar

/// `copyPayloads` (the content-hash cache `registerCopyPayload`/`copyPayload`
/// back) and `optionChecked` (the multi-select checkbox state) are two
/// INDEPENDENT process-wide stores with different lifecycles: a payload is
/// re-registered on every rebuild of its message, but a checked id survives
/// across rebuilds until the user sends or clears it.
///
/// Owner report (2026-10-08): "it selected the 2 options but didn't fill
/// them in" -- "I've seen this issue multiple times." Traced to
/// `registerCopyPayload`'s overflow trim (`copyPayloads = [h: s]`, dropping
/// everything but the one entry just registered) firing from UNRELATED
/// content elsewhere in a busy session (any new code block, any other
/// message) between a checkbox tap and the "Use N selected" tap. The trim's
/// own justification -- "visible blocks re-register on the next build, so a
/// trim only ever drops off-screen entries" -- is false for a CHECKED
/// option specifically: it doesn't re-register on every unrelated rebuild,
/// so the trim could silently evict its payload while `optionChecked` kept
/// reporting it checked. `optionsend`'s `compactMap { copyPayload($0) }`
/// then dropped it with zero signal: no error, no composer text, no rebuild.
///
/// These pin the fix: the trim now protects any id present in `optionChecked`
/// and only evicts idle entries, so a checked-but-not-yet-sent option's
/// payload survives an overflow that happens anywhere else in the session.
final class OptionPayloadEvictionTests: XCTestCase {

    override func setUp() {
        super.setUp()
        // All three stores are process-wide statics (see BlockCopyTests);
        // isolate every test from whatever a prior one left behind.
        TranscriptDoc.resetCopyPayloads()
        TranscriptDoc.clearCopyResult()
        TranscriptDoc.clearOptionChecks()
    }

    override func tearDown() {
        TranscriptDoc.resetCopyPayloads()
        TranscriptDoc.clearOptionChecks()
        super.tearDown()
    }

    /// Floods the cache with enough DISTINCT, never-checked payloads to force
    /// at least one overflow trim (the cap is 4096; content must be distinct
    /// per entry, since the cache is keyed by content hash).
    private func floodPastCap(_ n: Int = 5000) {
        for i in 0..<n {
            _ = TranscriptDoc.registerCopyPayload("flood-payload-\(i)")
        }
    }

    func testEvictionProtectsACheckedOptionsPayload() {
        let id = TranscriptDoc.registerCopyPayload("Close the issues")
        TranscriptDoc.toggleOption(id)
        XCTAssertTrue(TranscriptDoc.optionIsChecked(id))

        floodPastCap() // unrelated content elsewhere registers past the cap

        XCTAssertEqual(TranscriptDoc.copyPayload(id), "Close the issues",
                       "a CHECKED option's payload must survive an overflow trim "
                       + "triggered by unrelated content")
        XCTAssertTrue(TranscriptDoc.optionIsChecked(id), "checked state itself is untouched by the trim")
    }

    func testEvictionProtectsMultipleCheckedOptionsAtOnce() {
        let idA = TranscriptDoc.registerCopyPayload("Commit the deck fixes")
        let idB = TranscriptDoc.registerCopyPayload("Mark LLC filing done")
        let idUnchecked = TranscriptDoc.registerCopyPayload("Commit the demo-recording fixes")
        TranscriptDoc.toggleOption(idA)
        TranscriptDoc.toggleOption(idB)
        // idUnchecked deliberately left unchecked, matching the owner's
        // actual selection (2 of 3 boxes checked).

        floodPastCap()

        XCTAssertEqual(TranscriptDoc.copyPayload(idA), "Commit the deck fixes")
        XCTAssertEqual(TranscriptDoc.copyPayload(idB), "Mark LLC filing done")

        // This is exactly optionsend's own computation (AppKitTranscript.swift):
        // every checked id must still resolve to a real payload.
        let picked = [idA, idB].filter { TranscriptDoc.optionIsChecked($0) }
            .compactMap { TranscriptDoc.copyPayload($0) }
        XCTAssertEqual(picked, ["Commit the deck fixes", "Mark LLC filing done"],
                       "both checked selections must survive to reach copyToComposer")
    }

    /// The fix must not turn the cache unbounded: an IDLE (never-checked)
    /// entry is still dropped once the cap is crossed, preserving the
    /// original guard against pathological growth.
    func testEvictionStillDropsIdleUncheckedEntries() {
        let idleID = TranscriptDoc.registerCopyPayload("never checked, never revisited")
        XCTAssertEqual(TranscriptDoc.copyPayload(idleID), "never checked, never revisited")

        floodPastCap()

        XCTAssertNil(TranscriptDoc.copyPayload(idleID),
                     "an unchecked, idle entry is still evicted -- the cap still guards growth")
    }

    /// A checkbox TOGGLED OFF again loses its protection, matching the
    /// user's own mental model (unchecking means "I don't want this one").
    func testUncheckingRemovesEvictionProtection() {
        let id = TranscriptDoc.registerCopyPayload("toggled back off")
        TranscriptDoc.toggleOption(id)   // check
        TranscriptDoc.toggleOption(id)   // uncheck
        XCTAssertFalse(TranscriptDoc.optionIsChecked(id))

        floodPastCap()

        XCTAssertNil(TranscriptDoc.copyPayload(id),
                     "an unchecked entry (even if briefly checked earlier) is not protected")
    }

    /// Sending (clearOptionChecks, the real optionsend success path) releases
    /// protection -- confirms the fix does not leak unbounded growth by
    /// accumulating every option ever checked for the life of the process.
    func testClearingChecksAfterSendReleasesProtection() {
        let id = TranscriptDoc.registerCopyPayload("sent already")
        TranscriptDoc.toggleOption(id)
        TranscriptDoc.clearOptionChecks()   // what a successful optionsend does

        floodPastCap()

        XCTAssertNil(TranscriptDoc.copyPayload(id),
                     "once sent and cleared, the entry is ordinary and evictable again")
    }
}
