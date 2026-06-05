import XCTest
@testable import PolarisMenuBar

// Tests for PolarisModel's attention/active/quiet bucketing. The
// menubar AND the desktop window's sidebar BOTH depend on this
// split, so its decision tree is one of the most load-bearing
// things in the shell.
@MainActor
final class PolarisModelTests: XCTestCase {

    func testApprovalItemDecodesFromStreamShape() {
        let json = #"{"id":"tu1","project":"polaris","tool":"Bash","preview":"go test ./..."}"#
        let item = try! JSONDecoder().decode(
            ApprovalItem.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(item.id, "tu1")
        XCTAssertEqual(item.project, "polaris")
        XCTAssertEqual(item.tool, "Bash")
        XCTAssertEqual(item.preview, "go test ./...")
    }

    func testGroupOverrideAppliesAndReconciles() {
        func proj(_ name: String, group: String? = nil) -> PolarisProject {
            var f = ["\"name\":\"\(name)\"", "\"working_dir\":\"/tmp/\(name)\""]
            if let group { f.append("\"group\":\"\(group)\"") }
            return try! JSONDecoder().decode(
                PolarisProject.self, from: ("{" + f.joined(separator: ",") + "}").data(using: .utf8)!)
        }
        let m = PolarisModel()
        m.projects = [proj("polaris")]
        XCTAssertNil(m.effectiveGroup(m.projects[0]))

        // Optimistic add shows instantly.
        m.setGroupOverride("polaris", to: "<redacted>")
        XCTAssertEqual(m.effectiveGroup(m.projects[0]), "<redacted>")

        // A snapshot whose real group matches clears the override.
        m.projects = [proj("polaris", group: "<redacted>")]
        XCTAssertTrue(m.groupOverrides.isEmpty)
        XCTAssertEqual(m.effectiveGroup(m.projects[0]), "<redacted>")

        // Optimistic remove -> ungrouped instantly.
        m.setGroupOverride("polaris", to: nil)
        XCTAssertNil(m.effectiveGroup(m.projects[0]))
        // ...and reconciles when a snapshot confirms ungrouped.
        m.projects = [proj("polaris")]
        XCTAssertTrue(m.groupOverrides.isEmpty)
    }

    func testEmptyModelBucketsAllEmpty() {
        let m = PolarisModel()
        XCTAssertTrue(m.attentionProjects.isEmpty)
        XCTAssertTrue(m.activeProjects.isEmpty)
        XCTAssertTrue(m.quietProjects.isEmpty)
    }

    func testExplicitErrorWinsAttention() {
        let m = PolarisModel()
        m.projects = [proj("X", error: "kaboom")]
        XCTAssertEqual(m.attentionProjects.map(\.name), ["X"])
        XCTAssertTrue(m.activeProjects.isEmpty)
        XCTAssertTrue(m.quietProjects.isEmpty)
    }

    func testPrAwaitingReviewIsAttention() {
        let m = PolarisModel()
        m.projects = [proj("X", awaitingReview: 1)]
        XCTAssertEqual(m.attentionProjects.map(\.name), ["X"])
    }

    func testPeriodicCheckFailingIsAttention() {
        let m = PolarisModel()
        m.projects = [proj("X", isPeriodic: true, checkOK: false)]
        XCTAssertEqual(m.attentionProjects.map(\.name), ["X"])
    }

    func testPeriodicCheckOKIsNotAttentionNotActive() {
        // A passing-checks project with no focus signal is QUIET.
        let m = PolarisModel()
        m.projects = [proj("X", isPeriodic: true, checkOK: true)]
        XCTAssertTrue(m.attentionProjects.isEmpty)
        XCTAssertTrue(m.activeProjects.isEmpty)
        XCTAssertEqual(m.quietProjects.map(\.name), ["X"])
    }

    func testFinishedLongRunIsAttention() {
        // running_pid is nil AND last_completion is set -> finished
        // and awaiting review.
        let m = PolarisModel()
        m.projects = [proj("X", runningPID: nil,
                           lastCompletion: "results.log")]
        XCTAssertEqual(m.attentionProjects.map(\.name), ["X"])
    }

    func testRunningLongRunIsActive() {
        // running_pid present -> the job is in flight; not attention,
        // not quiet.
        let m = PolarisModel()
        m.projects = [proj("X", runningPID: 12345)]
        XCTAssertTrue(m.attentionProjects.isEmpty)
        XCTAssertEqual(m.activeProjects.map(\.name), ["X"])
    }

    func testIdleProjectIsQuiet() {
        // No periodic check, no running pid, no last completion, no
        // focus, no PR. The catch-all bucket.
        let m = PolarisModel()
        m.projects = [proj("X")]
        XCTAssertTrue(m.attentionProjects.isEmpty)
        XCTAssertTrue(m.activeProjects.isEmpty)
        XCTAssertEqual(m.quietProjects.map(\.name), ["X"])
    }

    func testWaitingInputIsActive() {
        // A project with an active chat waiting for user input should
        // be promoted to active, not sit in quiet.
        let m = PolarisModel()
        m.projects = [proj("X", waitingInput: true)]
        XCTAssertTrue(m.attentionProjects.isEmpty)
        XCTAssertEqual(m.activeProjects.map(\.name), ["X"])
        XCTAssertTrue(m.quietProjects.isEmpty)
    }

    func testWaitingInputDoesNotOverrideAttention() {
        // Attention-bucket projects stay attention even with waiting input.
        let m = PolarisModel()
        m.projects = [proj("X", error: "kaboom", waitingInput: true)]
        XCTAssertEqual(m.attentionProjects.map(\.name), ["X"])
        XCTAssertTrue(m.activeProjects.isEmpty)
    }

    func testBucketsArePartition() {
        // Every project lands in exactly one bucket. This is the
        // load-bearing invariant the sidebar sections rely on (a
        // duplicate would render twice; a drop would make a project
        // invisible).
        let m = PolarisModel()
        m.projects = [
            proj("att", error: "x"),
            proj("act", runningPID: 1),
            proj("q1"),
            proj("q2", isPeriodic: true, checkOK: true),
        ]
        let all = (m.attentionProjects + m.activeProjects + m.quietProjects)
            .map(\.name).sorted()
        XCTAssertEqual(all, ["act", "att", "q1", "q2"])
    }

    // MARK: - helper

    private func proj(_ name: String,
                      runningPID: Int? = nil,
                      lastCompletion: String? = nil,
                      isPeriodic: Bool? = nil,
                      checkOK: Bool? = nil,
                      error: String? = nil,
                      awaitingReview: Int? = nil,
                      waitingInput: Bool? = nil) -> PolarisProject {
        var fields = [
            "\"name\":\"\(name)\"",
            "\"working_dir\":\"/tmp/\(name)\"",
        ]
        if let runningPID { fields.append("\"running_pid\":\(runningPID)") }
        if let lastCompletion {
            fields.append("\"last_completion\":\"\(lastCompletion)\"")
        }
        if let checkOK { fields.append("\"check_ok\":\(checkOK)") }
        if let isPeriodic { fields.append("\"is_periodic\":\(isPeriodic)") }
        if let error { fields.append("\"error\":\"\(error)\"") }
        if let n = awaitingReview {
            fields.append(#""gh":{"open_prs":0,"my_open_prs":0,"awaiting_my_review":\#(n)}"#)
        }
        if let w = waitingInput {
            fields.append(#""claude":{"session_count":1,"waiting_input":\#(w)}"#)
        }
        let json = "{" + fields.joined(separator: ",") + "}"
        return try! JSONDecoder().decode(
            PolarisProject.self, from: json.data(using: .utf8)!)
    }
}
