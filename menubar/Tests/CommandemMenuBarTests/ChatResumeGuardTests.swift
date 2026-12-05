import AppKit
import XCTest
@testable import CommandemMenuBar

/// A session a running chat in another tab holds is never resumed a second
/// time (2026-12-05 duplicate-session collisions). Throwaway defaults suite;
/// no process is started, the registry is replaced by a lane fixture.
@MainActor
final class ChatResumeGuardTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!
    private let project = "ResumeGuardFixture-" + UUID().uuidString
    private var nsA: String { ChatRegistry.chatTabKey(paneKey: project, tab: 7) }
    private var nsB: String { ChatRegistry.chatTabKey(paneKey: project, tab: 8) }

    override func setUp() {
        super.setUp()
        suiteName = "commandem-resume-guard-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    private func tabB(lanes: [ChatResumeGuard.Lane]) -> ProjectViewState {
        let b = ProjectViewState(project: project, prefKey: nsB)
        b.chatAgent = "claude"
        b.chatPick = .fresh
        b.liveLanes = { lanes }
        return b
    }

    func testPickOfSessionLiveInAnotherTabIsRefusedAndNamesThatTab() {
        ChatTabCaptionPrefs.set("Release lane", for: nsA)
        let b = tabB(lanes: [.init(namespace: nsA, project: project, sessionID: "76ca6384")])
        let nonce = b.chatReloadNonce
        let tab = b.tab

        b.selectSession("76ca6384")

        XCTAssertEqual(b.chatPick, .fresh, "a refused pick must not change the tab's pick")
        XCTAssertEqual(b.chatReloadNonce, nonce, "no reload means no second process is requested")
        XCTAssertEqual(b.tab, tab)
        XCTAssertEqual(b.resumeRefusal?.message, "This conversation is open in Release lane.")
        XCTAssertEqual(b.resumeRefusal?.namespace, nsA)
        XCTAssertNotEqual(ChatPickPrefs.pick(for: nsB, agent: "claude"), .resume("76ca6384"),
                          "nothing is persisted for a refused pick")
    }

    func testComposerPathAssigningThePickIsRefusedToo() {
        let b = tabB(lanes: [.init(namespace: nsA, project: project, sessionID: "76ca6384")])
        b.chatPick = .resume("76ca6384")
        XCTAssertEqual(b.chatPick, .fresh)
        XCTAssertNotNil(b.resumeRefusal)
        XCTAssertEqual(b.resumeRefusal?.message, "This conversation is open in \(project) tab 7.")
    }

    func testSessionNotLiveAnywhereStillResumes() {
        let b = tabB(lanes: [.init(namespace: nsA, project: project, sessionID: "someone-else")])
        b.selectSession("76ca6384")
        XCTAssertEqual(b.chatPick, .resume("76ca6384"))
        XCTAssertNil(b.resumeRefusal)
        XCTAssertEqual(b.tab, .chat)
    }

    func testATabMayRepickItsOwnLiveSession() {
        let b = tabB(lanes: [.init(namespace: nsB, project: project, sessionID: "76ca6384")])
        b.selectSession("76ca6384")
        XCTAssertEqual(b.chatPick, .resume("76ca6384"))
        XCTAssertNil(b.resumeRefusal)
    }

    func testRefusalBannerSnapshotsRenderLightAndDark() throws {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("resume-refusal-shots-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        Snapshot.renderResumeRefusalSamples(into: dir.path)
        for suffix in ["light", "dark"] {
            let url = dir.appendingPathComponent("chat-resume-refusal-\(suffix).png")
            let image = try XCTUnwrap(NSImage(contentsOf: url), "missing \(url.lastPathComponent)")
            XCTAssertGreaterThan(image.size.width, 100)
            XCTAssertGreaterThan(image.size.height, 20)
        }
    }
}
