import XCTest
@testable import CommandemMenuBar

// The registry holds a live CommandemChat per project, each with up to
// maxRetainedHistory rows at up to 16KB of historical text apiece. Two
// competing failure modes, and today we hit both in one day:
//
//   Reap too eagerly -> split panes destroy each other's chats every render
//     (fixed by requiring everStarted && !hasMessages).
//   Reap not at all  -> every project browsed stays resident forever
//     (that fix removed the only thing reclaiming them; ~398MB after an
//      evening's use).
//
// So liveness alone is not a bound. These pin the count bound that resolves it.
@MainActor
final class ChatRegistryBoundTests: XCTestCase {

    // Eviction is deferred one main-queue turn (never inside a lookup), and a
    // pass spares keys touched since the previous pass, so the bound is
    // reached after the second pass.
    private func drainEviction() async {
        await withCheckedContinuation { (k: CheckedContinuation<Void, Never>) in
            DispatchQueue.main.async { k.resume() }
        }
        // Past the delayed follow-up pass.
        try? await Task.sleep(nanoseconds: 600_000_000)
    }

    func testRegistryStaysBounded() async {
        let r = ChatRegistry.shared
        for i in 0..<(ChatRegistry.maxRetainedChats + 12) {
            _ = r.chat(for: "bound-probe-\(i)")
        }
        await drainEviction()
        await drainEviction()
        XCTAssertLessThanOrEqual(r.liveChatCountForTesting,
                                 ChatRegistry.maxRetainedChats + 1,
                                 "registry grew without bound as projects were browsed")
    }

    // The requested project must survive its own lookup -- evicting the chat
    // you just asked for would reintroduce the split-pane bug by another route.
    func testRequestedProjectIsNeverEvicted() {
        let r = ChatRegistry.shared
        for i in 0..<(ChatRegistry.maxRetainedChats + 6) {
            _ = r.chat(for: "keep-probe-\(i)")
        }
        let wanted = "keep-probe-final"
        let c = r.chat(for: wanted)
        XCTAssertTrue(r.chat(for: wanted) === c,
                      "the requested chat was evicted by its own lookup")
    }

    // The bound must be generous enough that a normal working set never
    // re-replays, or every project switch pays a 3s resume.
    func testBoundCoversARealisticWorkingSet() {
        XCTAssertGreaterThanOrEqual(ChatRegistry.maxRetainedChats, 5,
            "too small: switching among a few projects would re-replay each time")
    }

    // A chat a visible pane is HOSTING must survive lookups for OTHER
    // projects (field report 2026-08-09, minutes after the keyed-IsolatedHost
    // ship): the count cap spared only the REQUESTED project, so the launch
    // armed-resume burst (a chat(for:) per armed project) evicted the
    // on-screen pane's stopped chat -- and a keyed host then observed the
    // DEAD instance forever: a blank transcript under a 6-message session
    // badge. The window now reports displayed projects via setDisplayed and
    // both eviction paths spare them.
    func testDisplayedChatSurvivesLookupChurn() async {
        let r = ChatRegistry.shared
        defer { r.setDisplayed([]) }  // never leak the pin into other tests

        r.setDisplayed(["pin-displayed"])
        let hosted = r.chat(for: "pin-displayed")
        // The armed-resume shape: a burst of lookups for OTHER projects,
        // enough to trip the count cap several times over.
        for i in 0..<(ChatRegistry.maxRetainedChats + 8) {
            _ = r.chat(for: "pin-churn-\(i)")
        }
        await drainEviction()
        await drainEviction()
        XCTAssertTrue(r.chat(for: "pin-displayed") === hosted, """
            the displayed pane's chat was evicted by other projects' lookups \
            -- the hosted (keyed) pane would observe a dead instance and \
            render a blank transcript
            """)

        // Control: WITHOUT the pin the same churn does evict -- proves this
        // test can actually detect eviction (not vacuously green).
        r.setDisplayed([])
        let unpinned = r.chat(for: "pin-unpinned")
        for i in 0..<(ChatRegistry.maxRetainedChats + 8) {
            _ = r.chat(for: "pin-churn2-\(i)")
        }
        await drainEviction()
        await drainEviction()
        XCTAssertFalse(r.chat(for: "pin-unpinned") === unpinned,
                       "control failed: churn no longer evicts, the pin assertion above is vacuous")
    }
}
