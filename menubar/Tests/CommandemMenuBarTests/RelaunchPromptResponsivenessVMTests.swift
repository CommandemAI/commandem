import AppKit
import XCTest
@testable import CommandemMenuBar

// VM-ONLY live check (Mission m-b270daa6, "the Relaunch prompt froze").
//
// Owner report: the Relaunch-to-update prompt froze while chats streamed. The
// hang sample showed the main thread inside NSAlert.runModal in every sample,
// flooded by per-message work: LiveChatSessionOwnership.reserve rebuilding its
// dictionary and ChatLiveSessionPrefs.set writing an unchanged id (each write
// notifying every SwiftUI defaults observer).
//
// This check queues a backlog of that per-message work on the main queue, as a
// burst of chat output does, presents the real relaunch confirmation, and
// requires the alert to answer a click within the budget. It runs only in the
// Tart guest (COMMANDEM_IN_VM=1; swift-test-batch-vm sets it) and reports SKIP
// on the host, so synthetic load never runs on the owner's machine.
//
// Budget: 250 ms from presenting the alert to its click being delivered. People
// read a response under about 100 ms as instant and above about 250 ms as lag.
// With the fixes the backlog drains in well under 100 ms; before them the same
// backlog took over a second (see the commit body for the measured values).
// The unflooded latency is measured first and must be far below the budget, or
// the instrument is invalid.
@MainActor
final class RelaunchPromptResponsivenessVMTests: XCTestCase {
    static let budgetMillis = 250.0
    static let backlogEvents = 4000
    static let sessions = 200
    static let observers = 200

    private var previousDefaults: UserDefaults?
    private let suite = "commandem.test.relaunchprompt.\(UUID().uuidString)"
    private var tokens: [NSObjectProtocol] = []
    private var chats: [CommandemChat] = []

    override func tearDown() {
        tokens.forEach { NotificationCenter.default.removeObserver($0) }
        tokens = []
        for (i, chat) in chats.enumerated() {
            if let id = identity(i) { LiveChatSessionOwnership.shared.release(id, for: chat) }
        }
        chats = []
        if let previousDefaults { TestPrefsOverride.active = previousDefaults } else { TestPrefsOverride.active = nil }
        UserDefaults.standard.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    private func identity(_ n: Int) -> LiveChatSessionIdentity? {
        LiveChatSessionIdentity(provider: "claude", account: "default", session: "live-session-\(n)")
    }

    /// One streamed message's worth of the app's main-thread work: the session
    /// id is claimed and recorded each time, as `CommandemChat.handle` does.
    private func perMessageWork(_ i: Int) {
        let n = i % Self.sessions
        if let id = identity(n) { _ = LiveChatSessionOwnership.shared.reserve(id, for: chats[n]) }
        ChatLiveSessionPrefs.set("live-session-\(n)", for: "LiveProject", agent: "claude", preferenceKey: "tab-\(n)")
    }

    /// Milliseconds from presenting the confirmation to its "Not now" click being
    /// delivered, with `backlog` per-message blocks already queued ahead of it.
    private func measureMillis(backlog: Int) throws -> Double {
        guard AppUpdateWatch.activeRelaunchConfirmationForTesting == nil else {
            throw XCTSkip("INSTRUMENT_INVALID: another relaunch confirmation is retained")
        }
        for i in 0..<backlog { DispatchQueue.main.async { [self] in perMessageWork(i) } }
        var finished: Double?
        let start = ProcessInfo.processInfo.systemUptime
        AppUpdateWatch.presentRelaunchConfirmation(chats: [
            .init(id: "vm-live-1", label: "Live project · Chat 1", agent: "claude", busy: true, live: true, pid: nil, willDetach: false),
        ]) { _ in
            finished = (ProcessInfo.processInfo.systemUptime - start) * 1000
        }
        var clicked = false
        func tick() {
            guard !clicked else { return }
            if let alert = AppUpdateWatch.activeRelaunchConfirmationForTesting, alert.window.isVisible {
                clicked = true
                alert.buttons[0].performClick(nil)
            } else {
                DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(2)) { tick() }
            }
        }
        DispatchQueue.main.async { tick() }
        let deadline = ProcessInfo.processInfo.systemUptime + 20
        while finished == nil && ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.005))
        }
        if finished == nil {
            AppUpdateWatch.dismissRelaunchConfirmation()
            return 20_000 // never answered
        }
        return finished!
    }

    func testRelaunchPromptAnswersWhileChatsStream() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_IN_VM"] == "1",
                          "vm-only: synthetic chat load runs only in the Tart guest, never on the host")
        _ = NSApplication.shared
        previousDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = ScratchDefaults(suiteName: suite)!
        // Live sessions held by live chats, and observers that read the defaults on
        // every change, as the app's SwiftUI views do.
        chats = (0..<Self.sessions).map { _ in CommandemChat() }
        for (i, chat) in chats.enumerated() {
            if let id = identity(i) { XCTAssertNil(LiveChatSessionOwnership.shared.reserve(id, for: chat)) }
        }
        for _ in 0..<Self.observers {
            tokens.append(NotificationCenter.default.addObserver(
                forName: UserDefaults.didChangeNotification, object: nil, queue: .main) { _ in
                _ = TestPrefsOverride.defaults.string(forKey: "observer-read")
            })
        }
        // A visible window that is not key, as when the app is not frontmost: the
        // confirmation must still attach to it as a sheet. Offscreen; never activated.
        let host = NSWindow(contentRect: NSRect(x: -20000, y: -20000, width: 640, height: 480),
                            styleMask: [.titled], backing: .buffered, defer: false)
        host.isReleasedWhenClosed = false
        host.orderFrontRegardless()
        defer { host.orderOut(nil); host.close() }

        let idle = try measureMillis(backlog: 0)
        print("RELAUNCH_RESPONSIVENESS idle_ms=\(idle)")
        XCTAssertLessThan(idle, Self.budgetMillis, "INSTRUMENT_INVALID: the alert is slow with no load at all")
        let flooded = try measureMillis(backlog: Self.backlogEvents)
        print("RELAUNCH_RESPONSIVENESS flooded_ms=\(flooded) backlog=\(Self.backlogEvents) budget_ms=\(Self.budgetMillis)")
        XCTAssertLessThan(flooded, Self.budgetMillis,
                          "the relaunch prompt took \(Int(flooded)) ms to answer while \(Self.backlogEvents) streamed messages were queued; the budget is \(Int(Self.budgetMillis)) ms")
    }
}
