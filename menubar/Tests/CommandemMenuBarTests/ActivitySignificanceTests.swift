import XCTest
@testable import CommandemMenuBar

/// Significance drives weight (feature/attention full, maintenance
/// collapses). Explicit field wins; otherwise a Conventional-Commits
/// heuristic off title/kind/ok -- these pin BOTH halves of that contract,
/// which `groupedForDisplay`/rendering build on.
final class ActivitySignificanceTests: XCTestCase {

    private func classify(kind: String = "commit", title: String = "t",
                          ok: Bool? = nil, significance: String? = nil) -> ActivitySignificance {
        ActivitySignificance.classify(kind: kind, title: title, ok: ok, significance: significance)
    }

    // -- Explicit field wins, whatever the heuristic would otherwise say --

    func testExplicitSignificanceWinsOverTheHeuristic() {
        XCTAssertEqual(classify(title: "docs: update readme", significance: "feature"), .feature,
                      "an explicit value overrides a maintenance-looking title")
        XCTAssertEqual(classify(title: "feat: add thing", significance: "maintenance"), .maintenance)
        XCTAssertEqual(classify(significance: "attention"), .attention)
    }

    func testUnrecognizedOrAbsentSignificanceFallsBackToTheHeuristic() {
        XCTAssertEqual(classify(title: "docs: update readme", significance: "bogus"), .maintenance,
                      "an unknown string degrades to the heuristic, never an error or a blank")
        XCTAssertEqual(classify(title: "docs: update readme", significance: nil), .maintenance)
    }

    // -- Conventional Commits prefix heuristic (commits only) --

    func testFeatureTypesAreFeature() {
        for t in ["feat", "fix", "perf"] {
            XCTAssertEqual(classify(title: "\(t): did a thing"), .feature, "\(t) should be feature")
        }
    }

    func testMaintenanceTypesAreMaintenance() {
        for t in ["docs", "test", "chore", "style", "refactor"] {
            XCTAssertEqual(classify(title: "\(t): did a thing"), .maintenance, "\(t) should be maintenance")
        }
    }

    func testScopedAndBreakingMarkersAreParsed() {
        XCTAssertEqual(classify(title: "docs(readme): update install steps"), .maintenance)
        XCTAssertEqual(classify(title: "feat(cli)!: breaking change to a flag"), .feature)
        XCTAssertEqual(classify(title: "chore!: drop a legacy path"), .maintenance)
    }

    func testNonConventionalOrUnknownTypeTitleDefaultsToFeature() {
        XCTAssertEqual(classify(title: "closed Pathem#12 and course-a#3 today"), .feature,
                      "no colon at all -- never guessed as routine")
        XCTAssertEqual(classify(title: "wip: still figuring this out"), .feature,
                      "an unrecognized type must not silently fold into maintenance")
    }

    // -- ok / check-kind handling, unchanged from the pre-significance rule --

    func testFailedNonCommitIsAttentionRegardlessOfTitle() {
        XCTAssertEqual(classify(kind: "run", title: "autopilot done", ok: false), .attention)
        XCTAssertEqual(classify(kind: "deploy", title: "deployed v1", ok: false), .attention)
    }

    func testPassingRunOrDeployIsFeature() {
        XCTAssertEqual(classify(kind: "run", title: "autopilot done", ok: true), .feature)
        XCTAssertEqual(classify(kind: "deploy", title: "deployed v1", ok: true), .feature)
    }

    func testCheckKindFollowsItsOwnRule() {
        XCTAssertEqual(classify(kind: "check", title: "still passing", ok: true), .maintenance,
                      "a routine passing check is the canonical maintenance case")
        XCTAssertEqual(classify(kind: "check", title: "still passing", ok: false), .attention)
        XCTAssertEqual(classify(kind: "check", title: "build failed", ok: nil), .attention,
                      "no ok field, but the title itself names a failure")
        XCTAssertEqual(classify(kind: "check", title: "recovered after outage", ok: nil), .attention)
    }

    // -- The Event convenience reads the same decoded fields --

    func testEventClassifiedSignificanceMatchesTheFreeFunction() {
        let e = CommandemActivity.Event(id: "1", kind: "commit", project: "p", ts: "2026-10-20T00:00:00Z",
                                        title: "test: add a fixture", detail: nil, ok: nil, url: nil,
                                        comments: nil)
        XCTAssertEqual(e.classifiedSignificance, .maintenance)
    }
}

/// `CommandemActivity.Event` additive-decode: a Go binary that doesn't send
/// `significance`/`also_in` yet must decode cleanly (lossy, never a blanked
/// row), and a Go binary that does send them must round-trip exactly.
final class ActivityEventAdditiveDecodeTests: XCTestCase {
    private func decode(_ json: String) throws -> CommandemActivity.Event {
        try JSONDecoder().decode(CommandemActivity.Event.self, from: Data(json.utf8))
    }

    func testOlderPayloadWithNeitherFieldDecodesWithNilDefaults() throws {
        let e = try decode("""
        {"id":"1","kind":"commit","project":"p","ts":"2026-10-20T00:00:00Z","title":"feat: x"}
        """)
        XCTAssertNil(e.significance)
        XCTAssertNil(e.alsoIn)
        XCTAssertEqual(e.classifiedSignificance, .feature, "a missing field falls back, never blanks the row")
    }

    func testNewerPayloadDecodesBothAdditiveFields() throws {
        let e = try decode("""
        {"id":"1","kind":"commit","project":"p","ts":"2026-10-20T00:00:00Z","title":"x",
         "significance":"attention","also_in":["Beacon","Pathem"]}
        """)
        XCTAssertEqual(e.significance, "attention")
        XCTAssertEqual(e.alsoIn, ["Beacon", "Pathem"])
        XCTAssertEqual(e.classifiedSignificance, .attention)
    }
}
