import XCTest
@testable import CommandemMenuBar

/// Phase 272: roadmap refs in feed titles are live deep links.
final class ActivityRefLinkTests: XCTestCase {
    private func links(_ s: String) -> [String] {
        ActivityRefLink.attributed(s).runs.compactMap { $0.link?.absoluteString }
    }

    func testRefsBecomeDeepLinksAndPlainTextDoesNot() {
        XCTAssertEqual(links("closed Pathem#12 and mids-261#3 today"),
                       ["commandem://roadmap/Pathem/12", "commandem://roadmap/mids-261/3"])
        XCTAssertEqual(links("continue Commandem@m-12abcdef"),
                       ["commandem://roadmap/Commandem/m-12abcdef"])
        XCTAssertTrue(links("no refs here").isEmpty)
        XCTAssertTrue(links("hex color #fff and issue #12 alone").isEmpty,
                      "a bare #n or #hex is not a project ref")
        XCTAssertEqual(String(ActivityRefLink.attributed("Pathem#12").characters), "Pathem#12",
                       "linkifying never rewrites the text")
    }
}

/// 272 leg 2: commit trailers link to the event's OWN project's phase.
final class ActivityTrailerLinkTests: XCTestCase {
    private func links(_ s: String, project: String) -> [String] {
        ActivityRefLink.attributed(s, project: project).runs.compactMap { $0.link?.absoluteString }
    }

    func testTrailersLinkToTheEventsProject() {
        let header = "fix(ui): a thing\n\nPhase: 411\nTicket: 7"
        XCTAssertEqual(links(header, project: "Commandem"),
                       ["commandem://roadmap/Commandem/411", "commandem://roadmap/Commandem/7"])
        XCTAssertEqual(links("both Pathem#3 and Phase: 2", project: "Beacon"),
                       ["commandem://roadmap/Pathem/3", "commandem://roadmap/Beacon/2"],
                       "explicit refs keep their own project; trailers take the event's")
        XCTAssertTrue(links("no trailers here", project: "X").isEmpty)
        XCTAssertTrue(links("Phase: 4", project: "").isEmpty,
                      "no project context, no trailer link")
    }
}
