import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Agent Builder compile preview (Mission m-ad137ec2 task t-761b418c, U2
// slice). Covers `AgentCompileDoc.build`'s pure document-text contract --
// the ONE-document render the design doc's affordance ledger calls for
// ("Compile preview | Compile | `DiffDoc` (one document) | per-file
// collapse becomes headers in one document") -- without mounting a view:
// every assertion reads the built `AttributedString`'s plain-text content
// (`String(attributed.characters)`), the same way DiffDocTests would.
final class AgentBuilderCompileViewTests: XCTestCase {

    private func plain(_ a: AttributedString) -> String { String(a.characters) }

    func testEmptyTargetsReportsNoCompileTargets() {
        let result = AgentCompileResult(slug: "blank", applied: false, targets: [])
        XCTAssertTrue(plain(AgentCompileDoc.build(result)).contains("No compile targets"))
    }

    func testDryRunListsEveryTargetHeaderAndFile() {
        let result = AgentCompileResult(slug: "deep-researcher", applied: false, targets: [
            .init(target: "claude", files: [.init(path: ".claude/agents/deep-researcher.md", status: "new")]),
            .init(target: "codex", files: [.init(path: ".codex/agents/deep-researcher.toml", status: "current")]),
        ])
        let text = plain(AgentCompileDoc.build(result))
        XCTAssertTrue(text.contains("[claude]"))
        XCTAssertTrue(text.contains(".claude/agents/deep-researcher.md"))
        XCTAssertTrue(text.contains("would create"), "a \"new\" dry-run file reads as a plain English verb, not a raw status code")
        XCTAssertTrue(text.contains("[codex]"))
        XCTAssertTrue(text.contains("unchanged"))
        XCTAssertFalse(text.contains("These files have been written"),
            "a dry run (applied=false) must never claim anything was written")
        XCTAssertTrue(text.contains("Nothing has been written yet"))
    }

    func testAppliedResultReportsWrittenAndRefused() {
        let result = AgentCompileResult(slug: "deep-researcher", applied: true, targets: [
            .init(target: "claude", files: [.init(path: ".claude/agents/x.md", status: "new", written: true)]),
            .init(target: "codex", files: [.init(path: ".codex/agents/x.toml", status: "unmarked", refused: true)]),
        ])
        let text = plain(AgentCompileDoc.build(result))
        XCTAssertTrue(text.contains("written"))
        XCTAssertTrue(text.contains("refused (hand-authored)"))
        XCTAssertTrue(text.contains("have been written"))
        XCTAssertFalse(text.contains("Nothing has been written yet"))
    }

    func testWarningsAreListedUnderTheirTarget() {
        let result = AgentCompileResult(slug: "release-manager", applied: false, targets: [
            .init(target: "codex",
                  files: [.init(path: ".codex/agents/release-manager.toml", status: "new")],
                  warnings: [.init(field: "mcp_servers", message: "not settable per-agent")]),
        ])
        let text = plain(AgentCompileDoc.build(result))
        XCTAssertTrue(text.contains("mcp_servers"))
        XCTAssertTrue(text.contains("not settable per-agent"))
    }

    func testWarningsBeyondTheCapCollapseIntoAMoreLine() {
        let many = (0..<(AgentCompileDoc.maxWarnings + 5)).map {
            AgentCompileResult.Warning(field: "f\($0)", message: "m\($0)")
        }
        let result = AgentCompileResult(slug: "x", applied: false, targets: [
            .init(target: "codex", files: [], warnings: many),
        ])
        let text = plain(AgentCompileDoc.build(result))
        XCTAssertTrue(text.contains("5 more warning(s) not shown"))
        // Every warning past the cap must be a HIDE, not a silent drop of an
        // earlier one: the first warning is still present.
        XCTAssertTrue(text.contains("f0"))
    }

    func testNoFileForTargetIsDisclosedNotBlank() {
        let result = AgentCompileResult(slug: "blank", applied: false, targets: [
            .init(target: "local", files: [], warnings: []),
        ])
        let text = plain(AgentCompileDoc.build(result))
        XCTAssertTrue(text.contains("(no file for this target)"))
    }

    // MARK: - docKey (content-change detection, the DiffDoc.docKey precedent)

    func testDocKeyStableForIdenticalResult() {
        let result = AgentCompileResult(slug: "x", applied: false, targets: [
            .init(target: "claude", files: [.init(path: "a", status: "new")]),
        ])
        XCTAssertEqual(AgentCompileDoc.docKey(result), AgentCompileDoc.docKey(result))
    }

    func testDocKeyChangesWhenAFileStatusChanges() {
        let before = AgentCompileResult(slug: "x", applied: false, targets: [
            .init(target: "claude", files: [.init(path: "a", status: "new")]),
        ])
        let after = AgentCompileResult(slug: "x", applied: false, targets: [
            .init(target: "claude", files: [.init(path: "a", status: "current")]),
        ])
        XCTAssertNotEqual(AgentCompileDoc.docKey(before), AgentCompileDoc.docKey(after))
    }

    // MARK: - Apply semantics (owner review, same-day follow-up)
    //
    // Trigger: the shipped preview could show claude "unchanged" and codex
    // "would be refused (hand-authored)" while the Apply button sat enabled
    // -- a click would write nothing and partially fail, with no stated
    // outcome telling the user that first. These pin the fix: Apply is only
    // ever "enabled" when it would actually write something, the outcome is
    // always stated in plain words, and `--force` never rides along with a
    // plain Apply (it only ever reaches a SEPARATE Overwrite action).

    func testWritableFilesEmptyWhenEverythingIsUnchangedOrUnmarked() {
        // The exact reported scenario: claude already current, codex
        // hand-authored. Nothing a plain Apply could write.
        let result = AgentCompileResult(slug: "code-reviewer", applied: false, targets: [
            .init(target: "claude", files: [.init(path: ".claude/agents/code-reviewer.md", status: "current")]),
            .init(target: "codex", files: [.init(path: ".codex/agents/code-reviewer.toml", status: "unmarked")]),
        ])
        XCTAssertTrue(AgentCompilePreviewView.writableFiles(result).isEmpty,
            "a plain Apply must have nothing to write here -- the exact case that shipped with Apply wrongly enabled")
        XCTAssertEqual(AgentCompilePreviewView.refusedPaths(result), ["codex: .codex/agents/code-reviewer.toml"])
        XCTAssertEqual(AgentCompilePreviewView.outcomeText(result),
            "Apply writes 0 files. 1 file is hand-authored and stays as is, unless you choose Overwrite.")
    }

    func testWritableFilesCountsNewAndDrifted() {
        let result = AgentCompileResult(slug: "x", applied: false, targets: [
            .init(target: "claude", files: [.init(path: "a", status: "new")]),
            .init(target: "codex", files: [.init(path: "b", status: "drifted")]),
            .init(target: "gemini", files: [.init(path: "c", status: "current")]),
        ])
        XCTAssertEqual(AgentCompilePreviewView.writableFiles(result).map(\.path).sorted(), ["a", "b"])
        XCTAssertEqual(AgentCompilePreviewView.outcomeText(result), "Apply writes 2 files.")
    }

    func testOutcomeTextEverythingUpToDateNoRefusals() {
        let result = AgentCompileResult(slug: "x", applied: false, targets: [
            .init(target: "claude", files: [.init(path: "a", status: "current")]),
        ])
        XCTAssertTrue(AgentCompilePreviewView.writableFiles(result).isEmpty)
        XCTAssertTrue(AgentCompilePreviewView.refusedPaths(result).isEmpty)
        XCTAssertEqual(AgentCompilePreviewView.outcomeText(result),
            "Nothing to apply; every file is already up to date.")
    }

    func testOutcomeTextAfterApplyReportsWrittenAndStillRefused() {
        let result = AgentCompileResult(slug: "x", applied: true, targets: [
            .init(target: "claude", files: [.init(path: "a", status: "new", written: true)]),
            .init(target: "codex", files: [.init(path: "b", status: "unmarked", refused: true)]),
        ])
        XCTAssertEqual(AgentCompilePreviewView.writableFiles(result).map(\.path), ["a"])
        XCTAssertEqual(AgentCompilePreviewView.refusedPaths(result), ["codex: b"])
        XCTAssertEqual(AgentCompilePreviewView.outcomeText(result),
            "Apply wrote 1 file. 1 file is hand-authored and stayed as is, unless you choose Overwrite.")
    }

    // MARK: - Round 1: per-engine skip rows

    func testSkippedTargetRendersItsPlainReasonNotAFileLine() {
        let result = AgentCompileResult(slug: "a", applied: false, targets: [
            .init(target: "claude", files: [.init(path: ".claude/agents/a.md", status: "new")]),
            .init(target: "codex", skipped: true,
                  skipReason: "this agent is pinned to a Claude model, which Codex cannot run."),
        ])
        let text = String(AgentCompileDoc.build(result).characters)
        XCTAssertTrue(text.contains("[codex]"))
        XCTAssertTrue(text.contains("skipped"))
        XCTAssertTrue(text.contains("pinned to a Claude model, which Codex cannot run."))
        XCTAssertFalse(text.contains("(no file for this target)"), "a skip is not an empty target")
    }

    func testSkipChangesDocKeyAndIsCountedInOutcomeText() {
        let base = AgentCompileResult(slug: "a", applied: false, targets: [
            .init(target: "claude", files: [.init(path: "p", status: "new")]),
            .init(target: "codex", files: []),
        ])
        let skipped = AgentCompileResult(slug: "a", applied: false, targets: [
            .init(target: "claude", files: [.init(path: "p", status: "new")]),
            .init(target: "codex", skipped: true, skipReason: "r"),
        ])
        XCTAssertNotEqual(AgentCompileDoc.docKey(base), AgentCompileDoc.docKey(skipped))
        XCTAssertTrue(AgentCompilePreviewView.outcomeText(skipped).contains("1 engine is skipped"))
        XCTAssertEqual(AgentCompilePreviewView.outcomeText(base), "Apply writes 1 file.")
    }
}
