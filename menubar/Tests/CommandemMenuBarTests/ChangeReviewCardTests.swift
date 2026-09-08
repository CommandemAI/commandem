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

    /// The lens needs the groups STRUCTURED, not only composed into the
    /// document -- a joined string cannot be clicked back apart. Both
    /// representations must come from the same decode pass or the buttons and
    /// the text they sit under can disagree about what a group contains.
    func testDecodeAlsoKeepsGroupsStructuredForTheLens() {
        let d = decode(#"""
        {"structured_review":{"available":true,
         "groups":[{"intent":"fix race","files":["a.go","b.go"],"summary":"locks the map"},
                   {"intent":"add tests"}]}}
        """#)
        XCTAssertEqual(d.groups.count, 2)
        XCTAssertEqual(d.groups[0].intent, "fix race")
        XCTAssertEqual(d.groups[0].files, ["a.go", "b.go"])
        XCTAssertEqual(d.groups[0].summary, "locks the map")
        // A group naming no files gets no lens button (it would filter to
        // nothing), but it must still DECODE -- it belongs in the document.
        XCTAssertTrue(d.groups[1].files.isEmpty)
        XCTAssertEqual(d.groups.filter { !$0.files.isEmpty }.count, 1,
                       "only file-bearing groups are lensable")
        // The two representations must agree on membership.
        for g in d.groups { XCTAssertTrue(d.groupsText.contains(g.intent)) }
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
