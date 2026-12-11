import XCTest
@testable import CommandemMenuBar

// The chatgen remount storm behind the 2026-12-10 crashes (22:14 and 23:22,
// `_crashOnException` in _NSViewLayout / _NSViewUpdateConstraints, each
// preceded by bursts of "HOST reassign second[chatgen]" and, live at 04:36Z,
// "primary[chatgen]").
//
// Mechanism: a pane body always looks up its pane's OWN (tab 1) chat via
// chat(for:). The displayed-chat pin only covers the SELECTED namespace, so
// when the pane shows another tab (tab:40, tab:2 in the field log) the pane's
// own chat is unprotected. With more running chats than maxRetainedChats (17
// in the field) every lookup miss runs the count eviction, which removes that
// chat; the next pane body eval re-creates it, ChatIdentityMemo sees a new
// ObjectIdentifier, bumps the generation and IsolatedHost remounts the pane.
@MainActor
final class ChatRegistryPaneProtectTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-registry-pane-protect-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ChatTabStore.resetForTesting()
    }

    override func tearDown() {
        ChatRegistry.shared.setDisplayed([])
        TestPrefsOverride.active = nil
        ChatTabStore.reloadForTesting()
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    /// Eviction is deferred: one main-queue turn, then a delayed follow-up.
    private func drainEviction() async {
        await withCheckedContinuation { (k: CheckedContinuation<Void, Never>) in
            DispatchQueue.main.async { k.resume() }
        }
        try? await Task.sleep(nanoseconds: 600_000_000)
    }

    func testPaneOwnChatSurvivesChurnWhileAnotherTabIsSelected() async {
        let r = ChatRegistry.shared
        let pane = "pane-protect-" + UUID().uuidString
        _ = ChatTabStore.addTab(to: pane)
        let st = ChatTabStore.state(for: pane)
        let other = st.ids.first { $0 != 0 } ?? 1
        _ = ChatTabStore.select(other, in: pane)
        r.setDisplayed([pane])

        let memo = ChatIdentityMemo()
        // The storm shape: the pane body looks up its own chat, then some
        // other lookup misses (over the count cap), then the body again.
        for round in 0..<6 {
            let own = r.chat(for: pane)
            _ = memo.component(project: pane, id: ObjectIdentifier(own))
            for i in 0..<(ChatRegistry.maxRetainedChats + 2) {
                _ = r.chat(for: "pane-protect-churn-\(round)-\(i)-" + pane)
            }
            await drainEviction()
        }
        let gen = memo.component(project: pane, id: ObjectIdentifier(r.chat(for: pane)))
        XCTAssertEqual(gen, 0, "the displayed pane's own chat was evicted while another tab was "
            + "selected; the pane re-created it and the chat generation bumped (remount storm)")

        // Control: the same churn on an undisplayed pane does bump, so the
        // assertion above can fail.
        r.setDisplayed([])
        var evictions: [String] = []
        ChatTrace.sinkForTesting = { if $0.hasPrefix("registry-eviction") { evictions.append($0) } }
        defer { ChatTrace.sinkForTesting = nil }
        let ctl = ChatIdentityMemo()
        for round in 0..<3 {
            _ = ctl.component(project: pane, id: ObjectIdentifier(r.chat(for: pane)))
            for i in 0..<(ChatRegistry.maxRetainedChats + 2) {
                _ = r.chat(for: "pane-protect-ctl-\(round)-\(i)-" + pane)
            }
            await drainEviction()
        }
        XCTAssertGreaterThan(ctl.component(project: pane, id: ObjectIdentifier(r.chat(for: pane))), 0,
                             "control failed: churn no longer evicts an undisplayed chat")
        XCTAssertTrue(evictions.contains { $0.contains("key=\(pane)|agent:") && $0.contains("reason=count-cap") },
                      "an eviction of the pane's chat must log a registry-eviction line: \(evictions.prefix(3))")
    }

    func testStormTripwireFiresOnlyAboveThreshold() {
        let t = ChatGenStormTripwire(threshold: 20, window: 5)
        for i in 0..<20 {
            XCTAssertNil(t.note(at: Double(i) * 0.1), "20 bumps in 5s must not trip")
        }
        XCTAssertEqual(t.note(at: 2.05), 21, "report the count that triggered the storm")
        for i in 0..<1000 {
            XCTAssertNil(t.note(at: 2.1 + Double(i) * 0.001), "each storm trips once")
        }
        XCTAssertEqual(t.retainedCountForTesting, 21, "retain at most threshold + 1 stamps")
        for i in 0..<20 {
            XCTAssertNil(t.note(at: 100 + Double(i) * 0.1))
        }
        XCTAssertEqual(t.note(at: 102.05), 21, "a quiet gap rearms the tripwire")
    }

    func testExceptionLineCarriesReasonAndKind() throws {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("exception-line-\(UUID().uuidString).log")
        defer { try? FileManager.default.removeItem(at: url) }
        let ex = NSException(name: .internalInconsistencyException,
                             reason: "probe reason for the layout trap", userInfo: nil)
        var syncCalls = 0
        let sync: (Int32) -> Int32 = { _ in syncCalls += 1; return 0 }
        RenderWatch.persistExceptionSynchronously(ex, kind: "EXCEPTION reported", via: "reportException",
                                                    to: url, sync: sync)
        XCTAssertEqual(syncCalls, 0, "ordinary reports must not flush storage synchronously")
        RenderWatch.persistExceptionSynchronously(ex, kind: "CRASH", via: "crashOnException",
                                                    to: url, sync: sync)
        XCTAssertEqual(syncCalls, 1, "crashes must still flush before the trap")
        let text = try String(contentsOf: url, encoding: .utf8)
        XCTAssertTrue(text.contains("EXCEPTION reported exception(reportException) NSInternalInconsistencyException: "
            + "probe reason for the layout trap"), text)
        XCTAssertTrue(text.contains("CRASH exception(crashOnException) NSInternalInconsistencyException"), text)
        XCTAssertFalse(text.contains("CRASH exception(reportException)"), "a reported exception is not a crash")
    }

    func testCrashOnExceptionHookTargetExists() {
        // The hook installs only when the private class method responds; if
        // AppKit drops it this test turns red instead of the hook silently
        // doing nothing.
        XCTAssertTrue(NSApplication.responds(to: NSSelectorFromString("_crashOnException:")))
    }
}
