import AppKit
import XCTest
@testable import CommandemMenuBar

// Pure-logic tests for the recent-project switcher (phase 165). The switcher's
// behavior -- first press jumps to previous, double-tap toggles, cap enforced,
// cycling wraps/advances -- lives in MRUList + MRUSwitcherSession, which carry
// no UI, so they are testable directly (the ChatMessageRow / pane-row boundary
// pattern applied to the MRU list).
final class MRUListTests: XCTestCase {

    // MARK: MRUList

    func testRecordMovesToFrontMostRecentFirst() {
        var l = MRUList()
        l.record("a"); l.record("b"); l.record("c")
        XCTAssertEqual(l.items, ["c", "b", "a"])
    }

    func testRecordDedupesAndPromotes() {
        var l = MRUList()
        l.record("a"); l.record("b"); l.record("a")
        // "a" is promoted to the front, not duplicated.
        XCTAssertEqual(l.items, ["a", "b"])
    }

    func testRecordAlreadyFrontIsNoOp() {
        var l = MRUList()
        l.record("a"); l.record("b")
        let before = l.items
        l.record("b")   // already most-recent
        XCTAssertEqual(l.items, before)
    }

    func testCapIsEnforcedDroppingOldest() {
        var l = MRUList(cap: 3)
        for n in ["a", "b", "c", "d", "e"] { l.record(n) }
        XCTAssertEqual(l.items, ["e", "d", "c"])
        XCTAssertEqual(l.items.count, 3)
    }

    func testRecordIgnoresEmptyAndBlank() {
        var l = MRUList()
        l.record(""); l.record("   ")
        XCTAssertTrue(l.items.isEmpty)
    }

    func testRemoveDropsEntry() {
        var l = MRUList()
        l.record("a"); l.record("b"); l.record("c")
        l.remove("b")
        XCTAssertEqual(l.items, ["c", "a"])
    }

    // MARK: MRUSwitcherSession

    func testFirstCandidateIsPreviousProject() {
        // entries[0] is the CURRENT project, so the first candidate is the
        // PREVIOUS one -- the VS Code "jump to previous" first press.
        let s = MRUSwitcherSession(entries: ["current", "prev", "older"])
        XCTAssertEqual(s.index, 1)
        XCTAssertEqual(s.currentCandidate, "prev")
    }

    func testDoubleTapTogglesTwoMostRecent() {
        // A double-tap = two presses. Press 1 opens on "prev" and commits it;
        // the committed project becomes most-recent (front), so re-recording
        // and opening again lands back on the ORIGINAL project. Model that
        // reorder + re-open here.
        var mru = MRUList()
        mru.record("A"); mru.record("B")      // history: [B, A], B is current
        let first = MRUSwitcherSession(entries: mru.items)
        XCTAssertEqual(first.currentCandidate, "A")   // jumps to previous
        mru.record("A")                        // committing A promotes it: [A, B]
        let second = MRUSwitcherSession(entries: mru.items)
        XCTAssertEqual(second.currentCandidate, "B")  // toggles back
    }

    func testAdvanceWalksDownThenWraps() {
        var s = MRUSwitcherSession(entries: ["c0", "c1", "c2"])
        XCTAssertEqual(s.currentCandidate, "c1")   // starts on previous
        s.advance()
        XCTAssertEqual(s.currentCandidate, "c2")
        s.advance()
        XCTAssertEqual(s.currentCandidate, "c0")   // wraps to the front
        s.advance()
        XCTAssertEqual(s.currentCandidate, "c1")
    }

    func testSingleEntryStaysPut() {
        var s = MRUSwitcherSession(entries: ["only"])
        XCTAssertEqual(s.index, 0)
        XCTAssertEqual(s.currentCandidate, "only")
        s.advance()   // wraps to itself, never out of range
        XCTAssertEqual(s.currentCandidate, "only")
    }

    func testEmptySessionHasNoCandidate() {
        var s = MRUSwitcherSession(entries: [])
        XCTAssertNil(s.currentCandidate)
        s.advance()   // must not crash
        XCTAssertNil(s.currentCandidate)
    }

    // MARK: KeyBinding event glue

    func testProjectSwitcherDefaultIsCtrlTab() {
        let b = KBAction.projectSwitcher.defaultBinding
        XCTAssertEqual(b, KeyBinding(key: "tab", ctrl: true))
        XCTAssertTrue(b.hasModifier)
        XCTAssertEqual(b.display, "⌃⇥")
        XCTAssertEqual(b.holdFlag, .control)
        XCTAssertEqual(b.eventCharacter, "\t")
    }

    func testTabBindingSerializeParseRoundTrip() {
        let b = KeyBinding(key: "tab", ctrl: true)
        XCTAssertEqual(b.serialized, "ctrl+tab")
        XCTAssertEqual(KeyBinding.parse(b.serialized), b)
    }

    func testHoldFlagPrefersCtrlThenCmd() {
        XCTAssertEqual(KeyBinding(key: "tab", cmd: true, ctrl: true).holdFlag, .control)
        XCTAssertEqual(KeyBinding(key: "tab", cmd: true).holdFlag, .command)
        XCTAssertNil(KeyBinding(key: "j").holdFlag)
    }

    func testMatchesKeyAgainstSyntheticEvent() {
        let binding = KeyBinding(key: "tab", ctrl: true)
        let hit = NSEvent.keyEvent(
            with: .keyDown, location: .zero, modifierFlags: .control, timestamp: 0,
            windowNumber: 0, context: nil, characters: "\t",
            charactersIgnoringModifiers: "\t", isARepeat: false, keyCode: 48)
        XCTAssertNotNil(hit)
        if let hit { XCTAssertTrue(binding.matchesKey(hit)) }

        // Same key WITHOUT the control modifier must not match.
        let miss = NSEvent.keyEvent(
            with: .keyDown, location: .zero, modifierFlags: [], timestamp: 0,
            windowNumber: 0, context: nil, characters: "\t",
            charactersIgnoringModifiers: "\t", isARepeat: false, keyCode: 48)
        if let miss { XCTAssertFalse(binding.matchesKey(miss)) }
    }
}
