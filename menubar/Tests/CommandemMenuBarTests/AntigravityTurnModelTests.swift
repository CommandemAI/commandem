import XCTest
@testable import CommandemMenuBar

/// Owner decision 2026-12-06: the Antigravity picker shows base names, the
/// effort control picks the exact variant, and every turn carries the exact
/// selector (Antigravity spawns a new process per turn).
final class AntigravityTurnModelTests: XCTestCase {
    private let wire = """
    {"agent":"antigravity","catalog_text":"x","catalog_status":"available",
     "models":["claude-opus-5-5-medium","claude-opus-5-5-high","gemini-4-pro"],
     "model_labels":{"claude-opus-5-5-medium":"Claude Opus 5.5 (Medium)","claude-opus-5-5-high":"Claude Opus 5.5 (High)","gemini-4-pro":"Gemini 4 Pro"},
     "model_families":[
      {"id":"claude-opus-5-5","label":"Claude Opus 5.5","variants":{"medium":"claude-opus-5-5-medium","high":"claude-opus-5-5-high"},
       "choices":{"medium":{"selector":"claude-opus-5-5-medium","requested_effort":"medium","applied_effort":"medium"},
                  "low":{"selector":"claude-opus-5-5-medium","requested_effort":"low","applied_effort":"medium"},
                  "default":{"selector":"claude-opus-5-5-medium","applied_effort":"medium"}}},
      {"id":"gemini-4-pro","label":"Gemini 4 Pro","variants":{"":"gemini-4-pro"},
       "choices":{"default":{"selector":"gemini-4-pro"}}}]}
    """

    private func families() throws -> [AntigravityModelFamily] {
        struct W: Decodable { let model_families: [AntigravityModelFamily] }
        return try JSONDecoder().decode(W.self, from: Data(wire.utf8)).model_families
    }

    func testOpusMediumSendsTheExactVariant() throws {
        let p = AntigravityTurnModel.payload(families: try families(), model: "claude-opus-5-5", effort: "medium")
        XCTAssertEqual(p?["selector"], "claude-opus-5-5-medium")
        XCTAssertEqual(p?["applied_effort"], "medium")
    }

    func testMissingLevelFallsBackAndCarriesBothEfforts() throws {
        let p = AntigravityTurnModel.payload(families: try families(), model: "claude-opus-5-5", effort: "low")
        XCTAssertEqual(p?["selector"], "claude-opus-5-5-medium")
        XCTAssertEqual(p?["requested_effort"], "low")
        XCTAssertEqual(p?["applied_effort"], "medium", "the proxy discloses the fallback from these two fields")
    }

    func testDefaultModelSendsNothingAndPlainModelsKeepTheirSelector() throws {
        XCTAssertNil(AntigravityTurnModel.payload(families: try families(), model: "default", effort: "high"))
        XCTAssertEqual(AntigravityTurnModel.payload(families: try families(), model: "gemini-4-pro", effort: "default")?["selector"], "gemini-4-pro")
    }

    @MainActor func testCatalogStateShowsBaseNamesOnce() throws {
        let state = AntigravityCatalogState(agent: "antigravity")
        XCTAssertTrue(state.accept(Data(wire.utf8), account: "default"))
        let ids = state.families(for: "default").map(\.id)
        XCTAssertEqual(ids, ["claude-opus-5-5", "gemini-4-pro"])
        XCTAssertEqual(Set(ids).count, ids.count, "no duplicate base names")
        XCTAssertEqual(state.labels["claude-opus-5-5"], "Claude Opus 5.5", "the picker shows the base name, not the effort variant")
    }
}
