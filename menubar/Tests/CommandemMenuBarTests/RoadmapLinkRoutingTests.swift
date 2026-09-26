import XCTest
@testable import CommandemMenuBar

final class RoadmapLinkRoutingTests: XCTestCase {
    func testPrimaryChatReusesVisibleSecondaryRoadmap() {
        XCTAssertEqual(RoadmapLinkRouting.destination(
            sourceIsSecondary: false,
            primaryRoadmapVisible: false,
            secondaryRoadmapVisible: true,
            fullCompanionVisible: false), .secondary)
    }

    func testSecondaryChatReusesVisiblePrimaryRoadmap() {
        XCTAssertEqual(RoadmapLinkRouting.destination(
            sourceIsSecondary: true,
            primaryRoadmapVisible: true,
            secondaryRoadmapVisible: false,
            fullCompanionVisible: false), .primary)
    }

    func testPrimaryChatReusesFullAutomaticCompanion() {
        XCTAssertEqual(RoadmapLinkRouting.destination(
            sourceIsSecondary: false,
            primaryRoadmapVisible: false,
            secondaryRoadmapVisible: false,
            fullCompanionVisible: true), .companion)
    }

    func testNoVisibleRoadmapSwitchesOnlyTheSourcePane() {
        XCTAssertEqual(RoadmapLinkRouting.destination(
            sourceIsSecondary: false,
            primaryRoadmapVisible: false,
            secondaryRoadmapVisible: false,
            fullCompanionVisible: false), .primary)
        XCTAssertEqual(RoadmapLinkRouting.destination(
            sourceIsSecondary: true,
            primaryRoadmapVisible: false,
            secondaryRoadmapVisible: false,
            fullCompanionVisible: false), .secondary)
    }

    func testExplicitRoadmapWinsOverCompanionDuringTransientOverlap() {
        XCTAssertEqual(RoadmapLinkRouting.destination(
            sourceIsSecondary: false,
            primaryRoadmapVisible: false,
            secondaryRoadmapVisible: true,
            fullCompanionVisible: true), .secondary)
    }
}
