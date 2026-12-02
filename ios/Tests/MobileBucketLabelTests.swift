import XCTest
@testable import Commandem

// The project page STATUS row showed the raw bucket id ("Attention"). The label
// must be the shared vocabulary's (contract/vocab.json bucket_labels), compared
// through the enum, not a literal.
final class MobileBucketLabelTests: XCTestCase {
    private func vocabLabels() throws -> [String: [String: String]] {
        let url = IOSSourceTree.root.deletingLastPathComponent().appendingPathComponent("contract/vocab.json")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        return try XCTUnwrap(object["bucket_labels"] as? [String: [String: String]])
    }

    func testEveryVocabBucketLabelMatchesTheEnum() throws {
        for (id, label) in try vocabLabels() {
            let bucket = try XCTUnwrap(MobileBucket(rawValue: id), "\(id) missing from MobileBucket")
            XCTAssertEqual(bucket.label, label["long"], id)
        }
    }

    func testAttentionFixtureRendersNeedsYou() {
        let project = DemoData.status.attention[0]
        XCTAssertEqual(project.bucket, MobileBucket.attention.rawValue)
        XCTAssertEqual(MobileBucket.label(forWire: project.bucket), "Needs you")
        XCTAssertEqual(MobileBucket.label(forWire: DemoData.projectDetail(name: project.name).bucket), "Needs you")
    }

    func testUnknownBucketFallsBackToCapitalizedWire() {
        XCTAssertEqual(MobileBucket.label(forWire: "idle"), "Idle")
    }
}
