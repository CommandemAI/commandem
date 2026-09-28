import XCTest
@testable import CommandemMenuBar

final class DecodingTests: XCTestCase {

    // A lossy array drops a single malformed element (one bad project =>
    // one missing sidebar row) instead of failing the whole decode.
    private struct LossyWrap: Decodable {
        let items: [CommandemProject]
        let dropped: Int
        enum CodingKeys: String, CodingKey { case items }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            var arr = try c.nestedUnkeyedContainer(forKey: .items)
            (items, dropped) = try decodeLossyArray(CommandemProject.self, from: &arr)
        }
    }

    func testLossyArrayDropsMalformedElement() throws {
        // Middle element is missing the required `name` -> dropped.
        let json = """
        {"items":[
          {"name":"a","working_dir":"/a"},
          {"working_dir":"/b"},
          {"name":"c","working_dir":"/c"}
        ]}
        """
        let w = try JSONDecoder().decode(LossyWrap.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(w.items.map(\.name), ["a", "c"], "good projects survive")
        XCTAssertEqual(w.dropped, 1, "one malformed project counted as dropped")
    }

    func testLossyArrayAllGood() throws {
        let json = #"{"items":[{"name":"a","working_dir":"/a"}]}"#
        let w = try JSONDecoder().decode(LossyWrap.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(w.dropped, 0)
        XCTAssertEqual(w.items.count, 1)
    }

    // A renamed/dropped numeric field defaults to 0 rather than failing
    // the whole usage Report decode (which would blank the pane).
    func testUsageTolerantToRenamedNumeric() throws {
        // "output_tokens" renamed to "out_tokens" (a Go-side drift).
        let json = """
        {"total":{"sessions":2,"user_messages":5,"assistant_messages":5,
                  "input_tokens":100,"out_tokens":200},
         "projects":[]}
        """
        let r = try JSONDecoder().decode(CommandemUsage.Report.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(r.total.sessions, 2, "present fields still decode")
        XCTAssertEqual(r.total.outputTokens, 0, "the renamed field degrades to 0, not a decode failure")
    }

    func testMatrixLabelQueueContractDecodesCLIResponse() throws {
        let json = """
        {
          "corpus": {
            "labels": 17, "minimum_labels": 120,
            "projects": 4, "minimum_projects": 8,
            "providers": 3, "minimum_providers": 3,
            "cross_provider_labels": 7, "minimum_cross_provider_labels": 30,
            "related": 9, "unrelated": 8,
            "evaluation": "leave-one-project-out", "ready": false,
            "blocked_reason": "need 103 more labels"
          },
          "candidates": [{
            "candidate_id": "matrix-pair-fixture",
            "from": "claude-1", "to": "codex-2",
            "from_project": "Commandem", "to_project": "MIDS-Capstone",
            "from_provider": "claude", "to_provider": "codex",
            "from_title": "Matrix retrieval", "to_title": "Evaluation protocol",
            "features": {
              "similarity": 0.51, "shared_file": false,
              "shared_mission": true, "same_model": false,
              "cross_provider": true
            },
            "reasons": ["cross-provider", "underrepresented project"]
          }],
          "review_pack": {
            "id": "matrix-pack-fixture",
            "feature_revision": "matrix-link-features-v1",
            "candidate_count": 1,
            "cross_provider_only": true
          }
        }
        """

        let response = try JSONDecoder().decode(
            MatrixLabelQueueResponse.self,
            from: XCTUnwrap(json.data(using: .utf8))
        )

        XCTAssertEqual(response.corpus.labels, 17)
        XCTAssertEqual(response.corpus.providers, 3)
        XCTAssertEqual(response.corpus.crossProviderLabels, 7)
        XCTAssertEqual(response.candidates.first?.fromProject, "Commandem")
        XCTAssertEqual(response.candidates.first?.candidateID, "matrix-pair-fixture")
        XCTAssertEqual(response.candidates.first?.toProvider, "codex")
        XCTAssertEqual(response.candidates.first?.features.similarity, 0.51)
        XCTAssertEqual(response.candidates.first?.features.crossProvider, true)
        XCTAssertEqual(response.candidates.first?.reasons.first, "cross-provider")
        XCTAssertEqual(response.reviewPack?.id, "matrix-pack-fixture")
        XCTAssertEqual(response.reviewPack?.candidateCount, 1)
    }

    func testMatrixFeedbackUsesBaselineAfterLearnedScoring() throws {
        let json = """
        {
          "nodes": [
            {"id":"a","project":"Alpha","title":"One","root":true,"source":"claude",
             "degree":1,"hub":true,"community":0,"roadmap_refs":null},
            {"id":"b","project":"Beta","title":"Two","root":true,"source":"codex",
             "degree":1,"hub":true,"community":0,"roadmap_refs":null}
          ],
          "edges": [{
            "parent":"a","child":"b","kind":"similar","weight":0.82,
            "baseline_weight":0.51,"score_source":"learned:fixture-v1"
          }]
        }
        """
        let graph = try JSONDecoder().decode(
            SessionGraphData.self,
            from: XCTUnwrap(json.data(using: .utf8))
        )

        let connection = try XCTUnwrap(AllSessionsGraphView.derive(graph).conns.first)
        XCTAssertEqual(connection.w, 0.82, accuracy: 0.001)
        XCTAssertEqual(connection.feedbackWeight, 0.51, accuracy: 0.001,
                       "human feedback must not train the scorer on its own output")
    }
}
