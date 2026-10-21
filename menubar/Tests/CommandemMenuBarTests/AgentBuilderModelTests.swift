import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Agent Builder (Mission m-ad137ec2 task t-04075665, U1 slice). Covers the
// three things the sheet needs from the Go core's --json surfaces:
// tolerant decode of `agents --templates --json` (one bad row drops, not the
// sheet -- the DecodingTests.testLossyArrayDropsMalformedElement contract,
// reapplied here), the `--validate`/`--compile` dry-run shapes, and the
// plain-language translation of a few known CLI refusals. Plus the
// AgentTemplateRow Equatable-row boundary (PaneRowBoundaryTests pattern).
final class AgentBuilderModelTests: XCTestCase {

    // MARK: - tolerant template decode

    // A test-local wrapper around the PRODUCTION row type, mirroring
    // DecodingTests.LossyWrap exactly: the private production envelope
    // (AgentTemplatesWire) need not be exposed for this to be proven.
    private struct TemplatesWrap: Decodable {
        let templates: [AgentTemplateInfo]
        let dropped: Int
        enum CodingKeys: String, CodingKey { case templates }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            var arr = try c.nestedUnkeyedContainer(forKey: .templates)
            (templates, dropped) = try decodeLossyArray(AgentTemplateInfo.self, from: &arr)
        }
    }

    func testTemplatesTolerantDecodeDropsMalformedRow() throws {
        // The middle template is missing the required `slug` -> dropped;
        // the sheet still shows the two good templates instead of going
        // empty over one malformed row (a future template this build
        // doesn't fully understand yet, say).
        let json = """
        {"templates":[
          {"slug":"deep-researcher","name":"Deep researcher","description":"d"},
          {"name":"missing-slug"},
          {"slug":"blank","name":"Blank"}
        ]}
        """
        let w = try JSONDecoder().decode(TemplatesWrap.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(w.templates.map(\.slug), ["deep-researcher", "blank"])
        XCTAssertEqual(w.dropped, 1)
    }

    func testTemplatesAllGoodDecode() throws {
        let json = #"{"templates":[{"slug":"blank","name":"Blank","engine":"claude","has_outcome":false}]}"#
        let w = try JSONDecoder().decode(TemplatesWrap.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(w.dropped, 0)
        XCTAssertEqual(w.templates.first?.engine, "claude")
        XCTAssertEqual(w.templates.first?.hasOutcome, false)
    }

    func testTemplatesEmptyArrayDecodesToEmptyNeverNil() throws {
        let json = #"{"templates":[]}"#
        let w = try JSONDecoder().decode(TemplatesWrap.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(w.templates, [])
        XCTAssertEqual(w.dropped, 0)
    }

    // MARK: - plain-language errors

    func testPlainLanguageErrorTranslatesSelfGateRefusal() {
        let stderr = "commandem: `agents --create --template` is refused inside an unattended agent run"
            + " -- a run may not author or widen its own agent definitions. Run it yourself."
        let r = CommandemExec.Result(ok: false, output: "", stderr: stderr, exitCode: 1)
        XCTAssertEqual(AgentBuilderModel.plainLanguageError(r, fallback: "x"),
                       "Agent definitions can only be created from this interactive session, not an automated run.")
    }

    func testPlainLanguageErrorTranslatesAlreadyExists() {
        let stderr = "commandem: an agent named \"reviewer\" already exists in Commandem;"
            + " use --compile/--convert to change it."
        let r = CommandemExec.Result(ok: false, output: "", stderr: stderr, exitCode: 1)
        XCTAssertEqual(AgentBuilderModel.plainLanguageError(r, fallback: "x"),
                       "An agent with that name already exists in this project. Pick a different name, "
                       + "or edit the existing one from Personas.")
    }

    // Every other CLI refusal is already written as a plain sentence
    // (project convention); this only strips the "commandem: " wire prefix.
    func testPlainLanguageErrorStripsCommandemPrefixForOtherMessages() {
        let stderr = "commandem: template \"bogus\": no such template"
        let r = CommandemExec.Result(ok: false, output: "", stderr: stderr, exitCode: 1)
        XCTAssertEqual(AgentBuilderModel.plainLanguageError(r, fallback: "x"),
                       "template \"bogus\": no such template")
    }

    func testPlainLanguageErrorFallsBackWhenEmpty() {
        let r = CommandemExec.Result(ok: false, output: "", stderr: "", exitCode: 1)
        XCTAssertEqual(AgentBuilderModel.plainLanguageError(r, fallback: "fallback text"), "fallback text")
    }

    // MARK: - validate/compile/create wire decode (the CLI dry-run shapes)

    func testAgentValidateResultDecodesValidCase() throws {
        let json = #"{"slug":"deep-researcher","valid":true}"#
        let v = try JSONDecoder().decode(AgentValidateResult.self, from: json.data(using: .utf8)!)
        XCTAssertTrue(v.valid)
        XCTAssertNil(v.gate)
    }

    func testAgentValidateResultDecodesInvalidGateCase() throws {
        let json = """
        {"slug":"deep-researcher","valid":false,
         "gate":{"path":".commandem/gates/deep-researcher.json","valid":false,"error":"no such file"}}
        """
        let v = try JSONDecoder().decode(AgentValidateResult.self, from: json.data(using: .utf8)!)
        XCTAssertFalse(v.valid)
        XCTAssertEqual(v.gate?.error, "no such file")
    }

    func testAgentCompileResultCountsFilesAndWarningsAcrossTargets() throws {
        // The real --compile --json shape (dry-run: no "--apply" sent, so
        // this never implies a write): two engine targets, one of them
        // carrying a warning.
        let json = """
        {"slug":"deep-researcher","applied":false,"targets":[
          {"target":"claude","files":[{"path":".claude/agents/deep-researcher.md","status":"new"}]},
          {"target":"codex","files":[{"path":".codex/agents/deep-researcher.toml","status":"new"}],
           "warnings":[{"field":"mcp_servers","message":"not settable per-agent"}]}
        ]}
        """
        let c = try JSONDecoder().decode(AgentCompileResult.self, from: json.data(using: .utf8)!)
        XCTAssertFalse(c.applied)
        XCTAssertEqual(c.targets.count, 2)
        XCTAssertEqual(c.fileCount, 2)
        XCTAssertEqual(c.warningCount, 1)
    }

    func testAgentCompileResultToleratesMissingOptionalArrays() throws {
        // A target with neither files nor warnings present (both omitempty
        // Go-side) must decode, not throw.
        let json = #"{"slug":"blank","applied":false,"targets":[{"target":"local"}]}"#
        let c = try JSONDecoder().decode(AgentCompileResult.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(c.fileCount, 0)
        XCTAssertEqual(c.warningCount, 0)
    }

    func testAgentCreatedDefinitionDecodesCLIShape() throws {
        let json = #"{"slug":"deep-researcher","name":"Deep researcher","template":"deep-researcher","project":"Commandem"}"#
        let d = try JSONDecoder().decode(AgentCreatedDefinition.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(d.slug, "deep-researcher")
        XCTAssertEqual(d.project, "Commandem")
    }

    // MARK: - source wire decode (U2's Raw-toggle backend, `--source --json`)

    func testAgentSourceResultDecodesCLIShape() throws {
        let json = #"""
        {"slug":"deep-researcher","path":".commandem/agents/deep-researcher.toml",
         "format":"toml","data":"schema = \"commandem.agent\"\nversion = 1\n"}
        """#
        let s = try JSONDecoder().decode(AgentSourceResult.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(s.slug, "deep-researcher")
        XCTAssertEqual(s.format, "toml")
        XCTAssertTrue(s.data.contains("commandem.agent"))
    }

    // MARK: - AgentTemplateRow Equatable boundary (PaneRowBoundaryTests pattern)

    func testAgentTemplateRowEquality() {
        let t = AgentTemplateInfo(slug: "blank", name: "Blank", description: "A blank starting point.")
        XCTAssertEqual(AgentTemplateRow(template: t, selected: false, onSelect: {}),
                       AgentTemplateRow(template: t, selected: false, onSelect: { _ = 1 }),
                       "identical template + selection compares equal despite freshly-captured closures")
        XCTAssertNotEqual(AgentTemplateRow(template: t, selected: false, onSelect: {}),
                          AgentTemplateRow(template: t, selected: true, onSelect: {}),
                          "selecting this row must change its own equatable identity")
        let other = AgentTemplateInfo(slug: "deep-researcher", name: "Deep researcher")
        XCTAssertNotEqual(AgentTemplateRow(template: t, selected: false, onSelect: {}),
                          AgentTemplateRow(template: other, selected: false, onSelect: {}))
    }
}

// Runtime body-eval probe (the PaneRowBodyEvalTests pattern): mounts
// AgentTemplateRow in a real NSHostingView alongside a Text driven by state
// that stands in for the sheet's Name TextField, and drives the probe
// counter. Carries the SAME audit caveat PaneRowBoundaryTests records: under
// an NSHostingView test host, `.equatable()`'s `==` is not reliably
// consulted by the engine, so "typing never triggers a re-render" is not
// decidable here and is NOT asserted. What IS asserted, and is exactly the
// contract the task's render-doctrine note depends on: the row's OWN
// equatable identity is UNCHANGED by typing in an unrelated field (so a
// correct SwiftUI implementation CAN skip it) and IS changed when the row's
// own data (its selection) changes (so a correct implementation MUST
// re-render it).
@MainActor
final class AgentTemplateRowBodyEvalTests: XCTestCase {
    final class Driver: ObservableObject {
        @Published var name = ""
        @Published var selected = false
    }

    struct Host: View {
        @ObservedObject var driver: Driver
        let template: AgentTemplateInfo
        var body: some View {
            VStack {
                // The Name-field stand-in: typing here re-evaluates THIS
                // parent body on every keystroke, same as the real sheet.
                Text("name \(driver.name)")
                AgentTemplateRow(template: template, selected: driver.selected).equatable()
            }
        }
    }

    private func pump(_ seconds: TimeInterval = 0.05) {
        RunLoop.main.run(until: Date().addingTimeInterval(seconds))
    }

    func testTypingInTheNameFieldDoesNotChangeTemplateRowIdentity() throws {
        var count = 0
        AgentTemplateRow.bodyEvalProbe = { _ in count += 1 }
        defer { AgentTemplateRow.bodyEvalProbe = nil }

        let template = AgentTemplateInfo(slug: "blank", name: "Blank", description: "A blank starting point.")
        let driver = Driver()
        let hosting = NSHostingView(rootView: Host(driver: driver, template: template))
        hosting.frame = NSRect(x: 0, y: 0, width: 420, height: 160)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        pump()

        guard count > 0 else {
            throw XCTSkip("NSHostingView did not evaluate SwiftUI bodies in this environment")
        }

        let before = AgentTemplateRow(template: template, selected: driver.selected)
        driver.name = "re"
        hosting.layoutSubtreeIfNeeded()
        pump()
        driver.name = "rev"
        hosting.layoutSubtreeIfNeeded()
        pump()
        let after = AgentTemplateRow(template: template, selected: driver.selected)
        XCTAssertEqual(before, after,
            "typing in the name field must never change the template row's own equatable identity")

        driver.selected = true
        hosting.layoutSubtreeIfNeeded()
        pump()
        let selected = AgentTemplateRow(template: template, selected: driver.selected)
        XCTAssertNotEqual(after, selected,
            "selecting the template must change the row's own equatable identity")
    }
}
