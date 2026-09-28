import XCTest
@testable import CommandemMenuBar

final class MatrixLabelBatchTests: XCTestCase {
    func testBatchShowsFiveAndRequiresEveryDecision() throws {
        let candidates = (0..<6).map(candidate)
        XCTAssertEqual(MatrixLabelBatch.visible(candidates).map(\.from),
                       ["from-0", "from-1", "from-2", "from-3", "from-4"])

        var decisions: [String: MatrixLabelDecision] = [:]
        for (index, item) in MatrixLabelBatch.visible(candidates).enumerated() {
            decisions[item.id] = index == 2 ? .skip : (index.isMultiple(of: 2) ? .related : .unrelated)
        }

        XCTAssertTrue(MatrixLabelBatch.isComplete(candidates: candidates, decisions: decisions))
        let judgments = try XCTUnwrap(MatrixLabelBatch.judgments(candidates: candidates, decisions: decisions))
        XCTAssertEqual(judgments.count, 4)
        XCTAssertEqual(judgments.map(\.from), ["from-0", "from-1", "from-3", "from-4"])
        XCTAssertFalse(judgments.contains { $0.from == "from-2" })

        decisions[candidates[4].id] = nil
        XCTAssertFalse(MatrixLabelBatch.isComplete(candidates: candidates, decisions: decisions))
        XCTAssertNil(MatrixLabelBatch.judgments(candidates: candidates, decisions: decisions))
    }

    func testBatchPayloadContainsOnlyPairIdentityAndJudgment() throws {
        let candidates = (0..<5).map(candidate)
        let decisions = Dictionary(uniqueKeysWithValues: candidates.map { ($0.id, MatrixLabelDecision.related) })
        let payload = try XCTUnwrap(MatrixLabelBatch.encoded(candidates: candidates, decisions: decisions))
        let decoded = try JSONDecoder().decode([MatrixBatchJudgment].self, from: Data(payload.utf8))

        XCTAssertEqual(decoded.count, 5)
        XCTAssertEqual(decoded[0], MatrixBatchJudgment(from: "from-0", to: "to-0", label: "related"))
        XCTAssertFalse(payload.contains("similarity"))
        XCTAssertFalse(payload.contains("project"))
        XCTAssertFalse(payload.contains("provider"))
    }

    private func candidate(_ index: Int) -> MatrixLabelCandidate {
        MatrixLabelCandidate(
            from: "from-\(index)", to: "to-\(index)",
            fromProject: "Source", toProject: "Destination",
            fromProvider: "claude", toProvider: "codex",
            fromTitle: "Source title", toTitle: "Destination title",
            features: MatrixLinkFeatures(
                similarity: 0.1 + Double(index) / 100,
                sharedFile: false, sharedMission: false,
                sameModel: false, crossProvider: true
            ),
            reasons: ["cross-provider"],
            candidateSource: "measured_below_threshold"
        )
    }
}
