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
        XCTAssertTrue(links("no refs here").isEmpty)
        XCTAssertTrue(links("hex color #fff and issue #12 alone").isEmpty,
                      "a bare #n or #hex is not a project ref")
        XCTAssertEqual(String(ActivityRefLink.attributed("Pathem#12").characters), "Pathem#12",
                       "linkifying never rewrites the text")
    }
}
