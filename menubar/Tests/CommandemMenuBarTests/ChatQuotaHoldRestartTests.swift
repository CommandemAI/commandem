import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatQuotaHoldRestartTests: XCTestCase {
    private func withHeldChat(_ body: (CommandemChat) -> Void) throws {
        let suite = "quota-restart-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(suite)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        let oldJournal = InteractionEventJournal.pathOverride
        let oldDefaults = TestPrefsOverride.active
        let keys = ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_HOME", "POLARIS_SUPPORT_DIR"]
        let oldEnvironment = keys.map { ($0, getenv($0).map { String(cString: $0) }) }
        for key in keys { setenv(key, root.path, 1) }
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("events.jsonl")
        XCTAssertEqual(CommandemSupportDir.resolved.standardizedFileURL, root.standardizedFileURL)
        defaults.set(false, forKey: ChatAutoContinuePrefs.defaultOnKey)
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = oldJournal
            TestPrefsOverride.active = oldDefaults
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in oldEnvironment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
            try? FileManager.default.removeItem(at: root)
        }
        let chat = CommandemChat()
        chat.registryProject = "Fixture"
        chat.registryPreferenceKey = "Fixture\u{1}tab:quota-restart"
        chat.setLastStartArgsForTesting(project: "Fixture", agent: "claude")
        chat.setSessionIDForTesting("quota-restart-session")
        chat.quotaHold = .init(kind: .limit, reason: "Fixture quota", resetsAt: Date().addingTimeInterval(3600),
                               hits: 1, startedAt: Date(), sendAtReset: true, agent: "claude")
        chat.send("held owner message")
        XCTAssertEqual(chat.heldCount, 1)
        XCTAssertTrue(chat.hasScheduledQuotaReleaseForTesting, "control: typed hold arms the timer")
        defer { chat.releaseQuotaHold(dispatch: false); chat.stop() }
        body(chat)
        XCTAssertNil(chat.processIdentifierForTesting, "nil binary must never spawn a provider")
    }

    func testSameTargetRestartRearmsQuotaReleaseWithoutAnotherOwnerSend() throws {
        try withHeldChat { chat in
            chat.stop()
            XCTAssertFalse(chat.hasScheduledQuotaReleaseForTesting)
            XCTAssertEqual(chat.heldCount, 1)
            chat.start(commandemPath: nil, project: "Fixture", mode: "default", resume: "quota-restart-session")
            XCTAssertNotNil(chat.quotaHold)
            XCTAssertTrue(chat.hasScheduledQuotaReleaseForTesting,
                          "restart must restore reset delivery without requiring an owner send")
            XCTAssertEqual(chat.heldCount, 1, "rearming is not an early send")
        }
    }

    func testDifferentAccountRestartDoesNotRearmUncoveredHold() throws {
        try withHeldChat { chat in
            chat.stop()
            chat.start(commandemPath: nil, project: "Fixture", mode: "default", resume: "quota-restart-session",
                       account: "other-account")
            XCTAssertNil(chat.quotaHold)
            XCTAssertFalse(chat.hasScheduledQuotaReleaseForTesting)
        }
    }
}
