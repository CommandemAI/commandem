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

    func testRegistryStaysBounded() {
        let r = ChatRegistry.shared
        for i in 0..<(ChatRegistry.maxRetainedChats + 12) {
            _ = r.chat(for: "bound-probe-\(i)")
        }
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
}
