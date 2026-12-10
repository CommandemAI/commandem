import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission links open a Mission window (owner idea 2026-12-10, Mission
/// m-ac920c5c). Routing is pure; the window controller reuses one window per
/// Mission and never activates the app in tests.
@MainActor
final class MissionWindowTests: XCTestCase {
    func testMissionRefRoutesToAMissionWindowRequest() throws {
        let byID = try XCTUnwrap(MissionWindowRequest.from(
            ref: TranscriptDoc.RoadmapRef(missionID: "m-ac920c5c"), project: "Commandem"))
        XCTAssertEqual(byID.project, "Commandem")
        XCTAssertEqual(byID.missionID, "m-ac920c5c")
        XCTAssertNil(byID.task)
        let byIndex = try XCTUnwrap(MissionWindowRequest.from(
            ref: TranscriptDoc.RoadmapRef(mission: 4), project: "Commandem"))
        XCTAssertEqual(byIndex.mission, 4)
    }

    func testTaskRefCarriesTheTask() throws {
        let r = try XCTUnwrap(MissionWindowRequest.from(
            ref: TranscriptDoc.RoadmapRef(mission: 4, task: 2), project: "Commandem"))
        XCTAssertEqual(r.mission, 4)
        XCTAssertEqual(r.task, 2)
    }

    func testCampaignAndEmptyRefsAreNotMissionWindows() {
        XCTAssertNil(MissionWindowRequest.from(ref: TranscriptDoc.RoadmapRef(campaign: 2), project: "P"))
        XCTAssertNil(MissionWindowRequest.from(ref: TranscriptDoc.RoadmapRef(), project: "P"))
        XCTAssertNil(MissionWindowRequest.from(ref: TranscriptDoc.RoadmapRef(mission: 1), project: ""))
    }

    func testDeepLinkRoutesMissionTokens() throws {
        let r = try XCTUnwrap(MissionWindowRequest.from(url: URL(string: "commandem://roadmap/Commandem/m-ac920c5c")!))
        XCTAssertEqual(r.project, "Commandem")
        XCTAssertEqual(r.missionID, "m-ac920c5c")
        XCTAssertEqual(MissionWindowRequest.from(url: URL(string: "commandem://roadmap/Commandem/7")!)?.mission, 7)
        XCTAssertNil(MissionWindowRequest.from(url: URL(string: "commandem://roadmap/Commandem")!),
                     "a project-only link still opens the Roadmap tab")
    }

    func testRoutedRefOpensWindowAndCampaignFallsThrough() throws {
        let controller = MissionWindowController(show: { $0.orderFrontRegardless() })
        let model = CommandemModel()
        let handled = MissionWindowRouting.open(ref: TranscriptDoc.RoadmapRef(mission: 3, task: 1),
                                                project: "Commandem", model: model, controller: controller)
        XCTAssertTrue(handled)
        XCTAssertEqual(controller.openCount, 1)
        XCTAssertFalse(MissionWindowRouting.open(ref: TranscriptDoc.RoadmapRef(campaign: 1),
                                                 project: "Commandem", model: model, controller: controller))
        XCTAssertEqual(controller.openCount, 1)
        controller.closeAll()
    }

    func testSecondOpenReusesTheWindowAndUpdatesTheTask() throws {
        var shown = 0
        let controller = MissionWindowController(show: { shown += 1; $0.orderFrontRegardless() })
        let model = CommandemModel()
        let a = MissionWindowRequest(project: "Commandem", missionID: "m-1", mission: nil, task: nil)
        let b = MissionWindowRequest(project: "Commandem", missionID: "m-1", mission: nil, task: 3)
        let w1 = controller.open(a, model: model)
        let w2 = controller.open(b, model: model)
        XCTAssertNotNil(w1)
        XCTAssertTrue(w1 === w2, "the same Mission opened a second window")
        XCTAssertEqual(shown, 2, "reuse must still bring the window front")
        XCTAssertEqual(controller.openCount, 1)
        XCTAssertEqual(controller.requestedTask(for: a), 3)
        let other = controller.open(MissionWindowRequest(project: "Commandem", missionID: "m-2", mission: nil, task: nil), model: model)
        XCTAssertFalse(other === w1, "a different Mission shares a window")
        XCTAssertEqual(controller.openCount, 2)
        w1?.close()
        XCTAssertEqual(controller.openCount, 1, "closing did not release the window")
        controller.closeAll()
    }
}
