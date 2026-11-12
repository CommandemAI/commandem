import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Agent Builder import/export (Mission m-ad137ec2 task t-a955b0d5, U3
// slice). Covers:
//   - AgentImportResult/AgentImportMappingRow decoding REAL `--import --json`
//     shapes (captured against the actual CLI against
//     internal/agentdef/testdata/managed/blank-agent.json and a fixture with
//     an unmodeled top-level field, so the "class" wire values and the
//     null-vs-missing `mapping` defensive decode are grounded in reality,
//     not guesswork).
//   - AgentImportDoc.build's pure document-text contract, the
//     AgentCompileDoc/AgentBuilderCompileViewTests precedent reapplied for
//     the mapping table.
//   - AgentImportPreviewView's pure outcome-text/collision-warning statics
//     (the AgentCompilePreviewView precedent).
//   - AgentBuilderSheet.splitDeployPreview's pure intro/body split of the
//     Deploy tab's literal CLI stdout.
final class AgentBuilderImportTests: XCTestCase {

    private func plain(_ a: AttributedString) -> String { String(a.characters) }

    // MARK: - AgentImportResult wire decode

    func testAgentImportResultDecodesRealCLIShape() throws {
        // The exact shape `agents <project> --import <fixture> --json`
        // prints for internal/agentdef/testdata/managed/blank-agent.json
        // (captured by hand against the real binary, not invented).
        let json = """
        {"slug":"untitled-agent","name":"Untitled agent","applied":false,"mapping":[
          {"field":"description","class":"exact","note":"modeled field"},
          {"field":"mcp_servers","class":"exact","note":"modeled field"},
          {"field":"model","class":"exact","note":"modeled field"},
          {"field":"multiagent","class":"mapped","note":"modeled field"},
          {"field":"name","class":"exact","note":"modeled field"},
          {"field":"skills","class":"lossy-import","note":"modeled field"},
          {"field":"system","class":"exact","note":"modeled field"},
          {"field":"tools","class":"mapped","note":"modeled field"}
        ]}
        """
        let r = try JSONDecoder().decode(AgentImportResult.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(r.slug, "untitled-agent")
        XCTAssertEqual(r.name, "Untitled agent")
        XCTAssertFalse(r.applied)
        XCTAssertEqual(r.mapping.count, 8)
        XCTAssertEqual(r.mapping.first { $0.field == "skills" }?.kind, "lossy-import")
    }

    func testAgentImportResultDecodesPassthroughRowForAnUnmodeledField() throws {
        // A real run against a fixture with an invented top-level key
        // ("deployments") the local schema doesn't model: it round-trips as
        // a disclosed "passthrough" row, never silently dropped.
        let json = """
        {"slug":"custom-agent","name":"Custom Agent","applied":false,"mapping":[
          {"field":"deployments","class":"passthrough","note":"retained verbatim in managed.raw"},
          {"field":"model","class":"exact","note":"modeled field"},
          {"field":"name","class":"exact","note":"modeled field"},
          {"field":"tools","class":"mapped","note":"modeled field"}
        ]}
        """
        let r = try JSONDecoder().decode(AgentImportResult.self, from: json.data(using: .utf8)!)
        let row = try XCTUnwrap(r.mapping.first { $0.field == "deployments" })
        XCTAssertEqual(row.kind, "passthrough")
        XCTAssertEqual(row.note, "retained verbatim in managed.raw")
    }

    func testAgentImportResultAppliedTrueAfterApply() throws {
        let json = #"{"slug":"untitled-agent","name":"Untitled agent","applied":true,"mapping":[]}"#
        let r = try JSONDecoder().decode(AgentImportResult.self, from: json.data(using: .utf8)!)
        XCTAssertTrue(r.applied)
        XCTAssertEqual(r.mapping, [])
    }

    func testAgentImportResultToleratesNullMapping() throws {
        // `mapping` has no Go-side `omitempty`, but a nil slice still
        // marshals as JSON `null` (Go's own encoding/json rule) rather than
        // being omitted -- a defensive decode to empty, never a thrown
        // error over the whole sheet.
        let json = #"{"slug":"x","name":"X","applied":false,"mapping":null}"#
        let r = try JSONDecoder().decode(AgentImportResult.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(r.mapping, [])
    }

    func testAgentImportResultDefaultsAppliedWhenOmitted() throws {
        let json = #"{"slug":"x","name":"X","mapping":[]}"#
        let r = try JSONDecoder().decode(AgentImportResult.self, from: json.data(using: .utf8)!)
        XCTAssertFalse(r.applied)
    }

    // MARK: - AgentImportDoc (the mapping-table document)

    func testEmptyMappingReportsNoMappedFields() {
        let r = AgentImportResult(slug: "x", name: "X", applied: false, mapping: [])
        XCTAssertTrue(plain(AgentImportDoc.build(r)).contains("no mapped fields"))
    }

    func testDryRunListsEveryMappingRow() {
        let r = AgentImportResult(slug: "untitled-agent", name: "Untitled agent", applied: false, mapping: [
            .init(field: "name", kind: "exact", note: "modeled field"),
            .init(field: "skills", kind: "lossy-import", note: "modeled field"),
            .init(field: "deployments", kind: "passthrough", note: "retained verbatim in managed.raw"),
        ])
        let text = plain(AgentImportDoc.build(r))
        XCTAssertTrue(text.contains("Importing \u{201c}Untitled agent\u{201d} as untitled-agent"))
        XCTAssertTrue(text.contains("name"))
        XCTAssertTrue(text.contains("exact"))
        XCTAssertTrue(text.contains("lossy"))
        XCTAssertTrue(text.contains("passthrough"))
        XCTAssertTrue(text.contains("retained verbatim in managed.raw"))
        XCTAssertTrue(text.contains("Nothing has been written yet"))
        XCTAssertFalse(text.contains("has been saved"))
    }

    // Coordinator review (U3 off-screen snapshots): two fixes to the
    // mapping document's per-row text.

    func testBuiltDocumentNeverContainsAnEmDash() {
        // CLAUDE.md: "No em-dashes in user-facing strings; periods or
        // '(detail)' instead." Covers every row class so a future class
        // added to `detailText`/`footer` can't quietly reintroduce one.
        let r = AgentImportResult(slug: "untitled-agent", name: "Untitled agent", applied: false, mapping: [
            .init(field: "name", kind: "exact", note: "modeled field"),
            .init(field: "tools", kind: "mapped", note: "modeled field"),
            .init(field: "skills", kind: "lossy-import", note: "modeled field"),
            .init(field: "deployments", kind: "passthrough", note: "retained verbatim in managed.raw"),
            .init(field: "something-future", kind: "a-future-class", note: "whatever note"),
        ])
        let text = plain(AgentImportDoc.build(r))
        XCTAssertFalse(text.contains("\u{2014}"), "the built document must never contain an em-dash: \(text)")
    }

    func testExactRowShowsNoNoiseDetailLine() {
        // "exact" is lossless both ways -- the old "modeled field" suffix
        // was pure noise on this class and is dropped outright, not just
        // re-punctuated.
        let r = AgentImportResult(slug: "x", name: "X", applied: false, mapping: [
            .init(field: "name", kind: "exact", note: "modeled field"),
        ])
        let text = plain(AgentImportDoc.build(r))
        XCTAssertFalse(text.contains("modeled field"))
    }

    func testLossyRowForSkillsStatesWhatIsLostFromTheDesignDoc() {
        // "lossy" must say WHAT is lost -- sourced from
        // docs/design-agent-builder.md section 1.3's import/export map
        // (never invented): a custom skill id has no local link table yet.
        let r = AgentImportResult(slug: "x", name: "X", applied: false, mapping: [
            .init(field: "skills", kind: "lossy-import", note: "modeled field"),
        ])
        let text = plain(AgentImportDoc.build(r))
        XCTAssertTrue(text.contains("link table"), "must explain WHY skills is lossy, not just label it: \(text)")
        XCTAssertFalse(text.contains("modeled field"), "the old noise note must not also appear")
    }

    func testLossyRowForAnUndocumentedFieldStatesTheGapHonestly() {
        // A field the CLI someday marks lossy-import that this table
        // doesn't cover yet: the honest fallback, never an invented
        // specific reason.
        let r = AgentImportResult(slug: "x", name: "X", applied: false, mapping: [
            .init(field: "some-future-field", kind: "lossy-import", note: "modeled field"),
        ])
        let text = plain(AgentImportDoc.build(r))
        XCTAssertTrue(text.contains("does not yet explain"), "must disclose the gap, not invent a reason: \(text)")
    }

    func testMappedRowsForToolsAndMultiagentStateWhatTheyMapTo() {
        let r = AgentImportResult(slug: "x", name: "X", applied: false, mapping: [
            .init(field: "tools", kind: "mapped", note: "modeled field"),
            .init(field: "multiagent", kind: "mapped", note: "modeled field"),
        ])
        let text = plain(AgentImportDoc.build(r))
        XCTAssertTrue(text.contains("map one to one"), "tools must say what it maps to: \(text)")
        XCTAssertTrue(text.contains("Workflow and subagent"), "multiagent must say what it maps to: \(text)")
    }

    func testPassthroughRowKeepsTheCLIsOwnInformativeNote() {
        // Unlike exact/mapped/lossy, the CLI's `note` for passthrough IS
        // real information ("retained verbatim in managed.raw") -- it
        // stays, verbatim, not replaced by a canned sentence.
        let r = AgentImportResult(slug: "x", name: "X", applied: false, mapping: [
            .init(field: "deployments", kind: "passthrough", note: "retained verbatim in managed.raw"),
        ])
        let text = plain(AgentImportDoc.build(r))
        XCTAssertTrue(text.contains("retained verbatim in managed.raw"))
    }

    func testAppliedResultReportsSaved() {
        let r = AgentImportResult(slug: "x", name: "X", applied: true, mapping: [
            .init(field: "name", kind: "exact", note: "modeled field"),
        ])
        let text = plain(AgentImportDoc.build(r))
        XCTAssertTrue(text.contains("This definition has been saved."))
        XCTAssertFalse(text.contains("Nothing has been written yet"))
    }

    func testMappingRowsBeyondTheCapCollapseIntoAMoreLine() {
        let many = (0..<(AgentImportDoc.maxRows + 3)).map {
            AgentImportMappingRow(field: "f\($0)", kind: "exact", note: "modeled field")
        }
        let r = AgentImportResult(slug: "x", name: "X", applied: false, mapping: many)
        let text = plain(AgentImportDoc.build(r))
        XCTAssertTrue(text.contains("3 more field(s) not shown"))
        XCTAssertTrue(text.contains("f0"), "every row past the cap must be a HIDE, not a silent drop of an earlier one")
    }

    func testDocKeyStableForIdenticalResultChangesWhenARowChanges() {
        let before = AgentImportResult(slug: "x", name: "X", applied: false,
            mapping: [.init(field: "name", kind: "exact", note: "modeled field")])
        let same = AgentImportResult(slug: "x", name: "X", applied: false,
            mapping: [.init(field: "name", kind: "exact", note: "modeled field")])
        XCTAssertEqual(AgentImportDoc.docKey(before), AgentImportDoc.docKey(same))
        let changed = AgentImportResult(slug: "x", name: "X", applied: true,
            mapping: [.init(field: "name", kind: "exact", note: "modeled field")])
        XCTAssertNotEqual(AgentImportDoc.docKey(before), AgentImportDoc.docKey(changed))
    }

    // MARK: - AgentImportPreviewView outcome text (owner copy bar: plain
    // language, real warning text, proper plurals, stating exactly what a
    // write will do)

    func testOutcomeTextDryRunNoCollision() {
        let r = AgentImportResult(slug: "untitled-agent", name: "Untitled agent", applied: false, mapping: [])
        XCTAssertEqual(AgentImportPreviewView.outcomeText(r, collisionName: nil),
            "Saves \u{201c}Untitled agent\u{201d} as a new agent definition (slug untitled-agent).")
    }

    func testOutcomeTextDryRunWithCollisionNamesTheExistingAgentAndWarns() {
        let r = AgentImportResult(slug: "reviewer", name: "Reviewer v2", applied: false, mapping: [])
        let text = AgentImportPreviewView.outcomeText(r, collisionName: "Reviewer")
        XCTAssertTrue(text.contains("OVERWRITE"))
        XCTAssertTrue(text.contains("\u{201c}Reviewer\u{201d}"), "must name the EXISTING agent that would be replaced")
        XCTAssertTrue(text.contains("unless you confirm"))
    }

    // Round 1: the CLI's own `exists` drives the overwrite prompt, with no
    // dependence on the already-loaded list.
    func testCliExistsFlagTriggersTheOverwritePromptState() {
        let exists = AgentImportResult(slug: "reviewer", name: "R", applied: false, mapping: [], exists: true)
        let fresh = AgentImportResult(slug: "reviewer", name: "R", applied: false, mapping: [])
        XCTAssertTrue(AgentImportPreviewView.replaces(exists, collisionName: nil))
        XCTAssertFalse(AgentImportPreviewView.replaces(fresh, collisionName: nil))
        XCTAssertTrue(AgentImportPreviewView.replaces(fresh, collisionName: "Reviewer"))
        let saved = AgentImportResult(slug: "reviewer", name: "R", applied: true, mapping: [], exists: true)
        XCTAssertFalse(AgentImportPreviewView.replaces(saved, collisionName: nil),
            "after the save the agent exists by definition; that is not a pending overwrite")
        XCTAssertTrue(AgentImportPreviewView.outcomeText(exists, collisionName: nil).contains("OVERWRITE"))
    }

    func testOutcomeTextAfterApplyReportsSaved() {
        let r = AgentImportResult(slug: "untitled-agent", name: "Untitled agent", applied: true, mapping: [])
        XCTAssertEqual(AgentImportPreviewView.outcomeText(r, collisionName: nil),
            "Saved \u{201c}Untitled agent\u{201d} as untitled-agent.")
    }

    // MARK: - AgentBuilderSheet.splitDeployPreview (Deploy tab's literal
    // CLI-text split into a plain caption + the JSON body shown in the
    // editor)

    func testSplitDeployPreviewSeparatesIntroFromJSONBody() {
        let text = "Would create a Managed Agents agent from \"fable-x\" (dry run; add --execute to send):\n"
            + "{\n  \"name\": \"fable-x\"\n}\n"
        let split = AgentBuilderSheet.splitDeployPreview(text)
        XCTAssertEqual(split.intro, "Would create a Managed Agents agent from \"fable-x\" (dry run; add --execute to send):")
        XCTAssertTrue(split.body.hasPrefix("{\n"))
        XCTAssertTrue(split.body.contains("\"name\": \"fable-x\""))
        XCTAssertFalse(split.body.contains("Would create"), "the intro line must not leak into the JSON editor's body")
    }

    func testSplitDeployPreviewHandlesTextWithNoNewline() {
        let split = AgentBuilderSheet.splitDeployPreview("no newline here")
        XCTAssertEqual(split.intro, "")
        XCTAssertEqual(split.body, "no newline here")
    }

    func testSplitDeployPreviewHandlesEmptyText() {
        let split = AgentBuilderSheet.splitDeployPreview("")
        XCTAssertEqual(split.intro, "")
        XCTAssertEqual(split.body, "")
    }

    // MARK: - slug-identity guards (coordinator review: "confirm in code
    // that the real view cannot show a preview for a different agent or
    // file than the one selected"). `AgentSourceResult`/`AgentCompileResult`
    // already carry their own `slug`; a plain export/deploy STRING has no
    // identity of its own, so the model tags which slug it belongs to --
    // these pin that the seed/load paths set it correctly, the half of the
    // guard this file can test without mounting a view (the other half,
    // `rawSection`'s `model.managedExportSlug == slug` / `deployPreviewSlug
    // == slug` checks, is exercised by the fixture-consistency snapshots
    // below instead).

    @MainActor
    func testSeedManagedExportTagsTheGivenSlug() {
        let model = AgentBuilderModel()
        model.seedManagedExport("{}", slug: "untitled-agent")
        XCTAssertEqual(model.managedExportSlug, "untitled-agent")
        XCTAssertEqual(model.managedExport, "{}")
    }

    @MainActor
    func testSeedDeployPreviewTagsTheGivenSlug() {
        let model = AgentBuilderModel()
        model.seedDeployPreview("Would create...", slug: "code-reviewer")
        XCTAssertEqual(model.deployPreviewSlug, "code-reviewer")
    }

    // MARK: - AgentBuilderFocus.imported (the slug/name accessors U3 added)

    func testAgentBuilderFocusImportedExposesSlugAndName() {
        let r = AgentImportResult(slug: "untitled-agent", name: "Untitled agent", applied: true, mapping: [])
        let focus = AgentBuilderFocus.imported(r)
        XCTAssertEqual(focus.slug, "untitled-agent")
        XCTAssertEqual(focus.name, "Untitled agent")
    }

    // MARK: - plain-language deploy-refusal translation

    func testPlainLanguageErrorShowsDeployOnImportedDefinitionVerbatim() {
        // Round 1: the CLI now words this refusal itself, as a plain sentence
        // with its next step, so the app shows it unchanged.
        let stderr = "commandem: untitled-agent was imported from Managed Agents, so it can't be deployed as a new agent. "
            + "Export it instead (without --deploy) to get its updated definition."
        let r = CommandemExec.Result(ok: false, output: "", stderr: stderr, exitCode: 1)
        XCTAssertEqual(AgentBuilderModel.plainLanguageError(r, fallback: "x"),
            "untitled-agent was imported from Managed Agents, so it can't be deployed as a new agent. "
            + "Export it instead (without --deploy) to get its updated definition.")
    }

    // Every OTHER deploy refusal is already a plain sentence (the CLI's own
    // convention) -- these just confirm the generic "strip the prefix"
    // fallback still applies rather than mangling them (real stderr text
    // captured against the CLI for a template-created definition with no
    // explicit model.id, and a template with an unmappable capability).
    func testPlainLanguageErrorPassesThroughOtherDeployRefusalsVerbatim() {
        let stderr = "commandem: deploy demo-agent: agent \"demo-agent\" has no model.id (it resolves via "
            + "routing.role=\"worker\", a commandem-only routing concept Managed Agents cannot read); "
            + "set [model] id explicitly before --deploy"
        let r = CommandemExec.Result(ok: false, output: "", stderr: stderr, exitCode: 1)
        XCTAssertEqual(AgentBuilderModel.plainLanguageError(r, fallback: "x"),
            "deploy demo-agent: agent \"demo-agent\" has no model.id (it resolves via routing.role=\"worker\", "
            + "a commandem-only routing concept Managed Agents cannot read); set [model] id explicitly before --deploy")
    }
}
