import XCTest
@testable import CommandemMenuBar

/// ChatLastRead's coalescing contract.
///
/// This is a RENDER fix wearing I/O clothing, so the test protects the render
/// property, not the storage one: markRead() runs on every message that lands
/// while you sit at the transcript bottom, and each UserDefaults write fires
/// the GLOBAL didChangeNotification that @AppStorage observes -- invalidating
/// all eighteen @AppStorage properties in CommandemWindowView, the app's most
/// expensive body. Measured: 63 writes in a 45s soak across four streaming
/// chats, re-rendering the whole window at ~1.4/s.
///
/// The two things that must both hold: writes are RARE, and reads are still
/// CORRECT within the session (the "New" divider anchor reads back what was
/// just set, or the divider chases the bottom while you read).
@MainActor
final class ChatLastReadTests: XCTestCase {

    private let proj = "test-lastread-project-\(UUID().uuidString)"
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-lastread-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ChatLastRead.resetForTesting()
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        ChatLastRead.resetForTesting()
        super.tearDown()
    }

    /// The render property: a burst of messages must not become a burst of
    /// defaults writes. The first set writes through (so a crash right after
    /// opening a chat still records something); the rest coalesce in memory.
    func testABurstOfMessagesWritesDefaultsOnce() {
        let t0 = Date()
        for i in 0..<50 {
            ChatLastRead.set(proj, t0.addingTimeInterval(Double(i)))
        }
        let stored = defaults.double(forKey: "commandem.chatLastRead.\(proj)")
        XCTAssertEqual(stored, t0.timeIntervalSince1970, accuracy: 0.001,
                       "50 messages must leave the FIRST write on disk, not the 50th -- "
                       + "every extra write re-renders the window body")
    }

    /// The correctness property: reads prefer the in-memory value, so within a
    /// session behaviour is identical to writing through every time.
    func testReadSeesTheLatestValueEvenThoughDiskDoesNot() {
        let t0 = Date()
        ChatLastRead.set(proj, t0)
        let newest = t0.addingTimeInterval(120)
        ChatLastRead.set(proj, newest)
        XCTAssertEqual(ChatLastRead.get(proj)?.timeIntervalSince1970 ?? 0,
                       newest.timeIntervalSince1970, accuracy: 0.001,
                       "the divider anchor must read what was just set")
        XCTAssertEqual(defaults.double(forKey: "commandem.chatLastRead.\(proj)"),
                       t0.timeIntervalSince1970, accuracy: 0.001,
                       "...while disk still holds the coalesced value")
    }

    /// The durability property: whatever is pending reaches disk at teardown,
    /// which is what makes the coalescing safe (applicationWillTerminate calls
    /// flushAll). Without this the bookmark would silently lose up to
    /// flushInterval of reading on every quit.
    func testFlushPersistsThePendingValue() {
        let t0 = Date()
        ChatLastRead.set(proj, t0)
        let newest = t0.addingTimeInterval(300)
        ChatLastRead.set(proj, newest)
        ChatLastRead.flush(proj)
        XCTAssertEqual(defaults.double(forKey: "commandem.chatLastRead.\(proj)"),
                       newest.timeIntervalSince1970, accuracy: 0.001)
    }

    func testFlushAllPersistsEveryProject() {
        let a = "test-lastread-a", b = "test-lastread-b"
        defer {
            for p in [a, b] {
                defaults.removeObject(forKey: "commandem.chatLastRead.\(p)")
            }
        }
        let t = Date()
        ChatLastRead.set(a, t)
        ChatLastRead.set(a, t.addingTimeInterval(60))
        ChatLastRead.set(b, t.addingTimeInterval(90))
        ChatLastRead.flushAll()
        XCTAssertEqual(defaults.double(forKey: "commandem.chatLastRead.\(a)"),
                       t.addingTimeInterval(60).timeIntervalSince1970, accuracy: 0.001)
        XCTAssertEqual(defaults.double(forKey: "commandem.chatLastRead.\(b)"),
                       t.addingTimeInterval(90).timeIntervalSince1970, accuracy: 0.001)
    }

    /// An absent project reads through to disk (the relaunch path), so a
    /// pending-empty store is not mistaken for "never read".
    func testReadFallsBackToDiskWhenNothingIsPending() {
        let t = Date().addingTimeInterval(-500)
        defaults.set(t.timeIntervalSince1970,
                                  forKey: "commandem.chatLastRead.\(proj)")
        XCTAssertEqual(ChatLastRead.get(proj)?.timeIntervalSince1970 ?? 0,
                       t.timeIntervalSince1970, accuracy: 0.001)
    }
}
