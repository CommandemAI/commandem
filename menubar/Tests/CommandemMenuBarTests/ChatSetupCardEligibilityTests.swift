import XCTest
@testable import CommandemMenuBar

final class ChatSetupCardEligibilityTests: XCTestCase {
    private func eligible(project: String, key: String? = nil, dismissed: Bool = false) -> Bool {
        ChatSetupCardEligibility.isEligible(project: project, agent: "claude", preferenceKey: key,
                                            hasMessages: false, loading: false, busy: false, dismissed: dismissed)
    }

    func testNeverStartedChatWithARecordedSessionDoesNotShowSetup() {
        let project = "SetupCardFixture-\(UUID().uuidString)"
        XCTAssertTrue(eligible(project: project), "a truly new chat still shows setup")
        ChatLiveSessionPrefs.set("460b93dd-0000-4000-8000-000000000001", for: project, agent: "claude", preferenceKey: nil)
        defer { ChatLiveSessionPrefs.clear(for: project, agent: "claude", preferenceKey: nil) }
        XCTAssertFalse(eligible(project: project), "a recorded session means history exists, not a setup gap")
    }

    func testPerTabRecordedSessionIsReadFromTheTabsOwnKey() {
        let project = "SetupCardFixture-\(UUID().uuidString)", tab = project + "tab:2"
        ChatLiveSessionPrefs.set("460b93dd-0000-4000-8000-000000000002", for: project, agent: "claude", preferenceKey: tab)
        defer { ChatLiveSessionPrefs.clear(for: project, agent: "claude", preferenceKey: tab) }
        XCTAssertFalse(eligible(project: project, key: tab))
        XCTAssertTrue(eligible(project: project, key: project + "tab:3"), "another tab has no record")
    }

    func testOtherGatesStillApply() {
        let project = "SetupCardFixture-\(UUID().uuidString)"
        XCTAssertFalse(eligible(project: project, dismissed: true))
        XCTAssertFalse(ChatSetupCardEligibility.isEligible(project: project, agent: "claude", preferenceKey: nil,
            hasMessages: true, loading: false, busy: false, dismissed: false))
    }
}
