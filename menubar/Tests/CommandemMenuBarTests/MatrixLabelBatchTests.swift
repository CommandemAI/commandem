import XCTest
@testable import CommandemMenuBar

final class MatrixLabelBatchTests: XCTestCase {
    func testBatchShowsFivePerPageAndRequiresEveryPackDecision() throws {
        let candidates = (0..<6).map(candidate)
        XCTAssertEqual(MatrixLabelBatch.visible(candidates).map(\.from),
                       ["from-0", "from-1", "from-2", "from-3", "from-4"])

        var decisions: [String: MatrixLabelDecision] = [:]
        for (index, item) in candidates.enumerated() {
            decisions[item.id] = index == 2 ? .skip : (index.isMultiple(of: 2) ? .related : .unrelated)
        }

        XCTAssertTrue(MatrixLabelBatch.isComplete(candidates: candidates, decisions: decisions))
        let judgments = try XCTUnwrap(MatrixLabelBatch.judgments(candidates: candidates, decisions: decisions))
        XCTAssertEqual(judgments.count, 5)
        XCTAssertEqual(judgments.map(\.from), ["from-0", "from-1", "from-3", "from-4", "from-5"])
        XCTAssertFalse(judgments.contains { $0.from == "from-2" })

        decisions[candidates[5].id] = nil
        XCTAssertFalse(MatrixLabelBatch.isComplete(candidates: candidates, decisions: decisions))
        XCTAssertNil(MatrixLabelBatch.judgments(candidates: candidates, decisions: decisions))

        XCTAssertEqual(MatrixLabelBatch.page(candidates, index: 1).map(\.from), ["from-5"])
        XCTAssertEqual(MatrixLabelBatch.pageCount(candidates), 2)
    }

    func testReviewPackPayloadBindsEveryDecisionIncludingSkip() throws {
        let candidates = (0..<20).map(candidate)
        var decisions = Dictionary(uniqueKeysWithValues: candidates.map { ($0.id, MatrixLabelDecision.related) })
        decisions[candidates[7].id] = .skip
        let pack = MatrixReviewPack(
            id: "matrix-pack-fixture", featureRevision: "matrix-link-features-v1",
            candidateCount: 20, crossProviderOnly: true
        )
        let payload = try XCTUnwrap(MatrixLabelBatch.encodedPack(
            pack: pack, candidates: candidates, decisions: decisions
        ))
        let decoded = try JSONDecoder().decode(MatrixReviewPackSubmission.self, from: Data(payload.utf8))

        XCTAssertEqual(decoded.packID, pack.id)
        XCTAssertEqual(decoded.decisions.count, 20)
        XCTAssertEqual(decoded.decisions[7].label, "skip")
        XCTAssertEqual(decoded.decisions[7].candidateID, "candidate-7")
        XCTAssertFalse(payload.contains("Source title"))
        XCTAssertFalse(payload.contains("similarity"))
    }

    func testReviewPackDraftResumesOnlyExactPack() throws {
        let suite = "MatrixLabelBatchTests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let decisions = ["candidate-1": MatrixLabelDecision.related,
                         "candidate-2": MatrixLabelDecision.skip]

        MatrixLabelDraftStore.save(packID: "pack-a", decisions: decisions, defaults: defaults)
        XCTAssertEqual(MatrixLabelDraftStore.load(packID: "pack-a", defaults: defaults), decisions)
        XCTAssertTrue(MatrixLabelDraftStore.load(packID: "pack-b", defaults: defaults).isEmpty)
        MatrixLabelDraftStore.clear(packID: "pack-b", defaults: defaults)
        XCTAssertEqual(MatrixLabelDraftStore.load(packID: "pack-a", defaults: defaults), decisions)
        MatrixLabelDraftStore.clear(packID: "pack-a", defaults: defaults)
        XCTAssertTrue(MatrixLabelDraftStore.load(packID: "pack-a", defaults: defaults).isEmpty)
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
            candidateID: "candidate-\(index)",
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
