import XCTest
@testable import Commandem

// The read-only Bots screen: GET /api/bots decoded from payloads built out of
// contract/schema/bots.v1.json (generated from the Go handler's type), and the
// screen model that words it. A schema field the decoder does not read, or a
// renamed vocab label, fails here. Same rules as web/src/screens/BotsScreen.tsx: a failed read never
// looks like an empty list, and an unreadable Loadouts file never hides the
// templates.
final class MobileBotsTests: XCTestCase {
    private static let okJSON = #"""
    {
      "templates": [
        {"name": "review-pair", "description": "Two reviewers", "version": 1, "builtin": true},
        {"name": "nightly", "description": "My nightly sweep", "version": 3, "builtin": false},
        {"name": "audit", "version": 2, "builtin": false, "shadows_builtin": true}
      ],
      "loadouts": [
        {"id": "l1", "name": "Careful", "agent": "claude"},
        {"id": "l2", "name": "Fast", "built_in": true}
      ]
    }
    """#

    // MARK: contract/schema/bots.v1.json

    private static func schema() throws -> [String: Any] {
        let url = IOSSourceTree.root.deletingLastPathComponent().appendingPathComponent("contract/schema/bots.v1.json")
        return try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    }

    /// A value for a schema node with every property filled, each string
    /// distinct ("<path>") so a decoder that reads the wrong key shows up.
    private static func sample(_ node: [String: Any], path: String) -> Any {
        let types = (node["type"] as? [String]) ?? [node["type"] as? String ?? "object"]
        if types.contains("array"), let items = node["items"] as? [String: Any] {
            return [sample(items, path: path + "[]")]
        }
        if types.contains("object"), let props = node["properties"] as? [String: [String: Any]] {
            return Dictionary(uniqueKeysWithValues: props.map { ($0.key, sample($0.value, path: path + "." + $0.key)) })
        }
        if types.contains("boolean") { return true }
        if types.contains("integer") { return 7 }
        return path
    }

    func testSchemaFilledPayloadDecodesEveryField() throws {
        let schema = try Self.schema()
        let payload = try XCTUnwrap(Self.sample(schema, path: "$") as? [String: Any])
        let data = try JSONSerialization.data(withJSONObject: payload)
        let r = try JSONDecoder().decode(BotsResponse.self, from: data)
        XCTAssertEqual(r.templates.count, 1)
        XCTAssertEqual(r.templates[0].name, "$.templates[].name")
        XCTAssertEqual(r.templates[0].description, "$.templates[].description")
        XCTAssertEqual(r.templates[0].version, 7)
        XCTAssertTrue(r.templates[0].builtin)
        XCTAssertEqual(r.templates[0].shadowsBuiltin, true)
        XCTAssertEqual(r.loadouts.count, 1)
        XCTAssertEqual(r.loadouts[0].id, "$.loadouts[].id")
        XCTAssertEqual(r.loadouts[0].name, "$.loadouts[].name")
        XCTAssertEqual(r.loadouts[0].agent, "$.loadouts[].agent")
        XCTAssertEqual(r.loadouts[0].builtIn, true)
        XCTAssertEqual(r.loadoutsError, "$.loadouts_error")
    }

    func testSchemaRequiredOnlyPayloadDecodes() throws {
        let schema = try Self.schema()
        XCTAssertEqual((schema["required"] as? [String])?.sorted(), ["loadouts", "templates"])
        let r = try JSONDecoder().decode(BotsResponse.self, from: Data(#"{"templates":null,"loadouts":null}"#.utf8))
        XCTAssertEqual(r.templates, [])
        XCTAssertEqual(r.loadouts, [])
    }

    func testSchemaPropertySetIsTheOneTheModelKnows() throws {
        let schema = try Self.schema()
        let top = try XCTUnwrap(schema["properties"] as? [String: Any])
        XCTAssertEqual(Set(top.keys), ["templates", "loadouts", "loadouts_error"])
        let tItems = try XCTUnwrap(((top["templates"] as? [String: Any])?["items"] as? [String: Any])?["properties"] as? [String: Any])
        XCTAssertEqual(Set(tItems.keys), ["name", "description", "version", "builtin", "shadows_builtin"])
        let lItems = try XCTUnwrap(((top["loadouts"] as? [String: Any])?["items"] as? [String: Any])?["properties"] as? [String: Any])
        XCTAssertEqual(Set(lItems.keys), ["id", "name", "agent", "built_in"])
    }

    func testTitleIsTheVocabLabel() throws {
        let url = IOSSourceTree.root.deletingLastPathComponent().appendingPathComponent("contract/vocab.json")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let labels = try XCTUnwrap(object["web_screen_labels"] as? [String: String])
        XCTAssertEqual(MobileBotsScreen.title, labels["bots"])
    }

    /// concept_labels in contract/vocab.json is the owner-approved vocabulary (2026-12-03).
    func testConceptLabelsArePinned() throws {
        let url = IOSSourceTree.root.deletingLastPathComponent().appendingPathComponent("contract/vocab.json")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let labels = try XCTUnwrap(object["concept_labels"] as? [String: [String: String]])
        let want: [String: [String]] = [
            "account": ["Account", "Accounts"], "profile": ["Profile", "Profiles"],
            "persona": ["Persona", "Personas"], "guardrails": ["Guardrails", "Guardrails"],
            "member": ["Member", "Members"], "squadron_template": ["Squadron template", "Squadron templates"],
            "tier": ["Tier", "Tiers"], "loadout": ["Loadout", "Loadouts"],
            "standing_squadron": ["Admiral's Guard", "Admiral's Guards"],
        ]
        XCTAssertEqual(Set(labels.keys), Set(want.keys))
        for (id, pair) in want {
            XCTAssertEqual([labels[id]?["singular"], labels[id]?["plural"]], pair.map { Optional($0) }, id)
        }
        // The client's own constants and the Bots wording follow vocab.json.
        XCTAssertEqual(Set(MobileConceptLabels.all.keys), Set(labels.keys))
        for (id, pair) in MobileConceptLabels.all {
            XCTAssertEqual(pair.singular, labels[id]?["singular"], "\(id) singular")
            XCTAssertEqual(pair.plural, labels[id]?["plural"], "\(id) plural")
        }
        let templates = try XCTUnwrap(labels["squadron_template"]?["plural"])
        let loadouts = try XCTUnwrap(labels["loadout"]?["plural"])
        XCTAssertEqual(MobileBotsScreen.templatesHeading, templates)
        XCTAssertEqual(MobileBotsScreen.loadoutsHeading, loadouts)
        XCTAssertEqual(MobileBotsScreen.readOnlyNote, "Read-only. \(templates) and \(loadouts) are authored on the Mac.")
    }

    private func decode(_ json: String) throws -> BotsResponse {
        try JSONDecoder().decode(BotsResponse.self, from: Data(json.utf8))
    }

    func testDecodesTemplatesAndLoadoutsFromGoShape() throws {
        let r = try decode(Self.okJSON)
        XCTAssertEqual(r.templates.map(\.name), ["review-pair", "nightly", "audit"])
        XCTAssertEqual(r.templates[1].version, 3)
        XCTAssertTrue(r.templates[0].builtin)
        XCTAssertEqual(r.templates[2].shadowsBuiltin, true)
        XCTAssertEqual(r.loadouts.map(\.name), ["Careful", "Fast"])
        XCTAssertEqual(r.loadouts[1].builtIn, true)
        XCTAssertNil(r.loadoutsError)
    }

    func testDecodesNullListsAndUnknownFieldsLeniently() throws {
        let r = try decode(#"{"templates":null,"loadouts":null,"loadouts_error":"unreadable","future":1}"#)
        XCTAssertEqual(r.templates, [])
        XCTAssertEqual(r.loadouts, [])
        XCTAssertEqual(r.loadoutsError, "unreadable")
    }

    func testTemplateRowsCarryVersionBadgeAndShadowNote() throws {
        let screen = MobileBotsScreen(data: try decode(Self.okJSON), error: nil)
        XCTAssertEqual(screen.phase, .ok)
        let rows = screen.templateRows
        XCTAssertEqual(rows[0].versionLine, "Version 1 · Built-in")
        XCTAssertEqual(rows[0].badge, "Built-in")
        XCTAssertEqual(rows[1].versionLine, "Version 3 · Yours")
        XCTAssertEqual(rows[1].badge, "Yours")
        XCTAssertEqual(rows[1].description, "My nightly sweep")
        XCTAssertEqual(rows[2].versionLine, "Version 2 · Yours (replaces the built-in)")
        XCTAssertNil(rows[2].description)
        XCTAssertEqual(screen.loadoutRows.map(\.name), ["Careful", "Fast"])
        XCTAssertNil(screen.loadoutRows[0].badge)
        XCTAssertEqual(screen.loadoutRows[1].badge, "Built-in")
    }

    func testPhaseMapping() throws {
        let data = try decode(Self.okJSON)
        XCTAssertEqual(MobileBotsScreen(data: nil, error: nil).phase, .loading)
        XCTAssertEqual(MobileBotsScreen(data: nil, error: "boom").phase, .failed)
        XCTAssertEqual(MobileBotsScreen(data: data, error: nil).phase, .ok)
        XCTAssertEqual(MobileBotsScreen(data: data, error: "boom").phase, .stale)
    }

    func testFailureIsNotAnEmptyList() {
        let screen = MobileBotsScreen(data: nil, error: "boom")
        XCTAssertEqual(screen.failureMessage, "Could not reach your Mac: boom")
        XCTAssertNil(screen.templatesEmptyMessage)
        XCTAssertNil(screen.loadoutsEmptyMessage)
        XCTAssertTrue(screen.templateRows.isEmpty)
    }

    func testLoadingShowsNeitherListNorError() {
        let screen = MobileBotsScreen(data: nil, error: nil)
        XCTAssertNil(screen.failureMessage)
        XCTAssertNil(screen.templatesEmptyMessage)
        XCTAssertFalse(screen.hasData)
    }

    func testEmptyListsSayEmpty() throws {
        let screen = MobileBotsScreen(data: try decode(#"{"templates":[],"loadouts":[]}"#), error: nil)
        XCTAssertEqual(screen.templatesEmptyMessage, "No squadron templates yet.")
        XCTAssertEqual(screen.loadoutsEmptyMessage, "No Loadouts yet.")
        XCTAssertNil(screen.failureMessage)
    }

    func testUnreadableLoadoutsKeepTemplates() throws {
        let data = try decode(#"{"templates":[{"name":"review-pair","version":1,"builtin":true}],"loadouts":[],"loadouts_error":"loadouts file is unreadable"}"#)
        let screen = MobileBotsScreen(data: data, error: nil)
        XCTAssertEqual(screen.templateRows.count, 1)
        XCTAssertEqual(screen.loadoutsEmptyMessage, "Loadouts could not be read: loadouts file is unreadable")
    }

    func testStaleKeepsRowsAndExplains() throws {
        let screen = MobileBotsScreen(data: try decode(Self.okJSON), error: "offline")
        XCTAssertEqual(screen.templateRows.count, 3)
        XCTAssertEqual(screen.staleMessage, "The last refresh failed (offline). Showing the last list that was read.")
        XCTAssertNil(screen.failureMessage)
    }

    func testDemoDataDecodesAndHasBothBadges() {
        let screen = MobileBotsScreen(data: DemoData.bots, error: nil)
        XCTAssertEqual(Set(screen.templateRows.map(\.badge)), ["Built-in", "Yours"])
        XCTAssertFalse(screen.loadoutRows.isEmpty)
    }

    func testCopyHasNoEmDash() {
        let screen = MobileBotsScreen(data: DemoData.bots, error: "x")
        let all = screen.templateRows.map(\.versionLine) + [screen.failureMessage, screen.staleMessage].compactMap { $0 }
        for s in all { XCTAssertFalse(s.contains("\u{2014}"), s) }
    }
}
