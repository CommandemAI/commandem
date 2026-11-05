import XCTest
@testable import CommandemMenuBar

final class MissionChatDraftTests: XCTestCase {
    func testDraftLineNamesMissionAndUniqueGate() {
        var p = MissionLaunchPreview()
        p.missionRef = "P@m-12345678"
        p.doneMeans.state = .gate
        p.doneMeans.gate = "sync-retry"
        XCTAssertEqual(MissionChatDraft.line(missionRef: p.missionRef, preview: p),
                       "Mission P@m-12345678. Done means: sync-retry.")
    }
    func testDraftLineNamesMissionWithoutGate() {
        var p = MissionLaunchPreview()
        p.missionRef = "P@m-12345678"
        p.doneMeans.state = .noGate
        XCTAssertEqual(MissionChatDraft.line(missionRef: p.missionRef, preview: p),
                       "Mission P@m-12345678. No check is set for this Mission.")
    }
    func testPreviewOnlyAppendsOneLineAndPreservesTheDraft() async {
        let draft = "Let's work on roadmap mission P@m-12345678: Ship. Remaining: preserve this."
        var calls: [[String]] = []
        let result = await MissionChatDraft.prepare(draft, project: "P") { args in
            calls.append(args)
            return CommandemExec.Result(ok: true, output: #"{"launch":{"project":"P","mission_ref":"P@m-12345678","done_means":{"state":"gate","gate":"sync-retry"}}}"#, stderr: "", exitCode: 0)
        }
        XCTAssertEqual(result, draft + "\nMission P@m-12345678. Done means: sync-retry.")
        XCTAssertEqual(calls, [["launch", "P", "--mission", "P@m-12345678", "--json"]])
    }

    func testUnreadablePreviewDoesNotInventMissingGate() async {
        let draft = "Let's work on roadmap mission P@m-12345678: Ship."
        let result = await MissionChatDraft.prepare(draft, project: "P") { _ in
            CommandemExec.Result(ok: false, output: "", stderr: "unreadable", exitCode: 1)
        }
        XCTAssertTrue(result.hasSuffix("Mission P@m-12345678. Check configuration could not be read."))
    }

    @MainActor
    func testRoadmapWorkInChatLinkHasTheDisclosureTooltip() throws {
        let mission = RoadmapMission(title: "Ship", status: "now")
        let doc = RoadmapView.editorDoc(missions: [mission], order: [0], selected: nil)
        let range = (doc.string as NSString).range(of: ConversationLanguage.workInChat)
        XCTAssertNotEqual(range.location, NSNotFound)
        XCTAssertEqual(doc.attribute(.toolTip, at: range.location, effectiveRange: nil) as? String,
                       "Chat work is not checked automatically.")
    }

}
