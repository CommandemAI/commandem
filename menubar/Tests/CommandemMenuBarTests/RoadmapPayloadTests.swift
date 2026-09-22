import XCTest
@testable import CommandemMenuBar

final class RoadmapPayloadTests: XCTestCase {
    func testCanonicalMissionCampaignPayloadDecodes() throws {
        let payload = try RoadmapPayload.decodeCLIOutput(#"""
        {
          "project":"Commandem",
          "campaigns":[{"title":"Release","status":"now","missions_done":1,"missions_total":2}],
          "missions":[{"title":"Protect roadmap reads","status":"now","campaign":"Release"}]
        }
        """#)

        XCTAssertEqual(payload.project, "Commandem")
        XCTAssertEqual(payload.missions.map(\.title), ["Protect roadmap reads"])
        XCTAssertEqual(payload.campaigns?.map(\.title), ["Release"])
    }

    func testLegacyPhaseMilestonePayloadStillDecodes() throws {
        let payload = try RoadmapPayload.decodeCLIOutput(#"""
        {
          "project":"Commandem",
          "milestones":[{"title":"Release","status":"now","phases_done":1,"phases_total":2}],
          "phases":[{"title":"Protect roadmap reads","status":"now","milestone":"Release"}]
        }
        """#)

        XCTAssertEqual(payload.missions.map(\.title), ["Protect roadmap reads"])
        XCTAssertEqual(payload.missions.first?.campaign, "Release")
        XCTAssertEqual(payload.campaigns?.map(\.title), ["Release"])
    }

    func testMalformedPayloadProducesVisibleReadFailure() {
        XCTAssertThrowsError(try RoadmapPayload.decodeCLIOutput("not json")) { error in
            let message = RoadmapPayload.decodeFailure(error)
            XCTAssertTrue(message.contains("stored data was not changed"))
            XCTAssertFalse(message.isEmpty)
        }
    }
}
