import XCTest
@testable import CommandemMenuBar

// The review card's pure seams (phase 167): the wire decoder that folds the
// `structured_review` contract into section DOCUMENTS (one Text per section,
// never rows -- the render doctrine baked in at the data layer), decoded
// lossily so an additive Go-side change can never blank the card.
@MainActor
final class ChangeReviewCardTests: XCTestCase {

    private func decode(_ json: String) -> StructuredReviewData {
        StructuredReviewData.from(
            json: try? JSONSerialization.jsonObject(with: Data(json.utf8)))
    }

    func testDecodeFoldsGroupsIntoOneDocument() {
        let d = decode(#"""
        {"structured_review":{"available":true,"cached":true,"provider":"apple",
         "groups":[{"intent":"fix race","files":["a.go","b.go"],"summary":"locks the map"},
                   {"intent":"add tests"}],
         "contracts":["Store API"],"migrations":[],"risks":["concurrency"]}}
        """#)
        XCTAssertTrue(d.loaded && d.available && d.cached)
        XCTAssertEqual(d.provider, "apple")
        XCTAssertTrue(d.groupsText.contains("fix race"))
        XCTAssertTrue(d.groupsText.contains("files: a.go, b.go"))
        XCTAssertTrue(d.groupsText.contains("add tests"),
                      "a group with only an intent still renders")
        XCTAssertEqual(d.groupsText.components(separatedBy: "\n").count, 4,
                       "two groups fold to four document lines (3 + 1), not rows")
        XCTAssertTrue(d.contractsText.contains("Store API"))
        XCTAssertTrue(d.migrationsText.isEmpty, "empty sections collapse")
        XCTAssertTrue(d.risksText.contains("concurrency"))
    }

    func testDecodeUnavailableAndGarbage() {
        let un = decode(#"{"structured_review":{"available":false,"reason":"no free provider"}}"#)
        XCTAssertTrue(un.loaded)
        XCTAssertFalse(un.available)
        XCTAssertEqual(un.reason, "no free provider")

        let garbage = StructuredReviewData.from(json: nil)
        XCTAssertFalse(garbage.loaded, "nil JSON must read as not-loaded, never as empty-success")

        let wrongShape = decode(#"{"something_else":{}}"#)
        XCTAssertFalse(wrongShape.loaded)
    }

    func testDecodeKeepsRawOnUnstructuredFallback() {
        let d = decode(#"{"structured_review":{"available":true,"risks":["model returned unstructured output (kept in raw)"],"raw":"the model rambled"}}"#)
        XCTAssertTrue(d.available)
        XCTAssertEqual(d.raw, "the model rambled")
        XCTAssertTrue(d.risksText.contains("unstructured"))
    }
}
