import XCTest
@testable import CommandemMenuBar

// Mission m-a78cf336. The Overview's "Waiting on you" tile and its Needs you
// list must read the ONE live list (NeedsYouStore, which includes owner
// steps), never the saved dashboard's needs_you. Trigger: site-shots capture
// showed "Nothing needs you" / 0 under a "Your steps 3" card.
@MainActor
final class OverviewLiveNeedsTests: XCTestCase {
    private func wire(_ id: String, _ kind: NeedsYouItem.Kind, _ project: String) -> NextItemWire {
        NextItemWire(id: id, source: "snapshot", kind: kind.rawValue, project: project, reason: "r-\(id)")
    }

    /// A page whose saved dashboard says nothing needs the owner.
    private func savedCalmPage() throws -> ProjectOverviewModel {
        let sample = try XCTUnwrap(ProjectOverviewSnapshotData.samples(now: Date()).first { $0.inputs.project == "Sample" && ProjectOverviewModel.make($0.inputs, now: Date()).needsYou.value?.isEmpty == true })
        return ProjectOverviewModel.make(sample.inputs, now: Date())
    }

    private func summary(_ items: [NextItemWire]) -> NeedsYouSummary {
        NeedsYouStore(preview: .next(items, failed: [], muted: 0)).currentSummary(model: CommandemModel())
    }

    private func waiting(_ m: ProjectOverviewModel) throws -> OverviewTile {
        try XCTUnwrap(m.workTiles.first { $0.id == "waiting" })
    }

    func testTileAndListFollowTheLiveListIncludingOwnerSteps() throws {
        let saved = try savedCalmPage()
        XCTAssertEqual(try waiting(saved).value, "0", "fixture: the saved dashboard has nothing")
        let live = saved.withLiveNeeds(summary([
            wire("check:Sample", .check, "Sample"),
            wire("step:1", .ownerStep, "Sample"),
            wire("step:2", .ownerStep, "Sample"),
            wire("check:Other", .check, "Other"),
        ]), project: "Sample")
        XCTAssertEqual(live.needsYou.value?.count, 3)
        let tile = try waiting(live)
        XCTAssertEqual(tile.value, "3", "tile count equals the list count")
        XCTAssertEqual(tile.detail, "Needs your decision")
        XCTAssertEqual(tile.tone, .needsYou)
    }

    func testOnlyOwnerStepsNeverReadsNothingNeedsYou() throws {
        let live = try savedCalmPage().withLiveNeeds(summary([
            wire("step:1", .ownerStep, "Sample"), wire("step:2", .ownerStep, "Sample"), wire("step:3", .ownerStep, "Sample"),
        ]), project: "Sample")
        XCTAssertEqual(live.needsYou.value?.count, 3, "the list is not empty")
        let tile = try waiting(live)
        XCTAssertEqual(tile.value, "3")
        XCTAssertNotEqual(tile.detail, "Nothing needs you")
    }

    func testLiveZeroOverridesAStaleSavedCount() throws {
        let sample = try XCTUnwrap(ProjectOverviewSnapshotData.samples(now: Date()).first { ProjectOverviewModel.make($0.inputs, now: Date()).needsYou.value?.isEmpty == false })
        let busy = ProjectOverviewModel.make(sample.inputs, now: Date())
        let live = busy.withLiveNeeds(summary([wire("check:Z", .check, "Z")]), project: busy.title)
        XCTAssertEqual(try waiting(live).value, "0")
        XCTAssertEqual(live.needsYou.value?.count, 0)
    }

    func testUnknownLiveListKeepsTheSavedPage() throws {
        let busy = try savedCalmPage()
        XCTAssertEqual(busy.withLiveNeeds(.empty, project: "Sample"), busy)
    }
}
