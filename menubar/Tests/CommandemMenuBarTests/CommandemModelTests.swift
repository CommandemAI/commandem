import XCTest
@testable import CommandemMenuBar

// Tests for CommandemModel's attention/active/quiet bucketing. The
// menubar AND the desktop window's sidebar BOTH depend on this split,
// so the grouping is one of the most load-bearing things in the shell.
//
// The shell no longer derives the bucket -- it reads the `bucket` field
// the Go core emits in the stream snapshot (rules.Bucket). So these
// tests verify the model groups by that field (and falls back to quiet
// when it's absent). The attention/active *policy* itself is owned and
// tested Go-side in internal/rules; duplicating that decision tree here
// is exactly the drift this change removed.
@MainActor
final class CommandemModelTests: XCTestCase {

    func testAgentRunApprovalClaimIsAppWideAndIdempotent() {
        let model = CommandemModel()

        XCTAssertTrue(model.beginAgentRunApproval(runID: "run-1", project: "alpha"))
        XCTAssertTrue(model.isApprovingAgentRun(runID: "run-1", project: "alpha"))
        XCTAssertFalse(model.beginAgentRunApproval(runID: "run-1", project: "alpha"),
                       "a second surface must not launch the same approval")
        XCTAssertFalse(model.beginAgentRunApproval(runID: "run-1", project: "beta"),
                       "run identity, not the rendering surface's project label, owns the claim")

        model.finishAgentRunApproval(runID: "run-1", project: "alpha")
        XCTAssertFalse(model.isApprovingAgentRun(runID: "run-1", project: "alpha"))
        XCTAssertTrue(model.beginAgentRunApproval(runID: "run-1", project: "alpha"),
                      "a completed attempt must allow an explicit retry")
    }

    func testLegacyProjectApprovalClaimsRemainIndependent() {
        let model = CommandemModel()
        XCTAssertTrue(model.beginAgentRunApproval(runID: nil, project: "alpha"))
        XCTAssertFalse(model.beginAgentRunApproval(runID: "", project: "alpha"))
        XCTAssertTrue(model.beginAgentRunApproval(runID: nil, project: "beta"))
    }

    // 2026-09-25 owner report: opening a project from Notifications to
    // approve its plan never returned to whatever was open before --
    // Commandem had no "remember where I was" concept at all. These pin the
    // arm/restore/cancel state machine that fixes it, and the notification
    // open helper that arms it.

    func testNotificationRestoreActionArmsThenRestores() {
        // Not yet armed, target still needs approval: arm, don't restore.
        XCTAssertEqual(
            CommandemModel.notificationRestoreAction(armed: false, needsApproval: true, selectionMatchesTarget: true),
            .arm)
        // Armed, still needs approval: keep waiting.
        XCTAssertEqual(
            CommandemModel.notificationRestoreAction(armed: true, needsApproval: true, selectionMatchesTarget: true),
            .none)
        // Armed, no longer needs approval: fire.
        XCTAssertEqual(
            CommandemModel.notificationRestoreAction(armed: true, needsApproval: false, selectionMatchesTarget: true),
            .restore)
        // NOT armed, already doesn't need approval (never observed pending):
        // do nothing -- this is the guard against restoring before the
        // snapshot even loads the target's real phase.
        XCTAssertEqual(
            CommandemModel.notificationRestoreAction(armed: false, needsApproval: false, selectionMatchesTarget: true),
            .none)
    }

    func testNotificationRestoreActionCancelsWhenUserNavigatedAway() {
        // Regardless of armed/needsApproval, the user leaving the target on
        // their own always cancels rather than yanking them back later.
        for armed in [false, true] {
            for needsApproval in [false, true] {
                XCTAssertEqual(
                    CommandemModel.notificationRestoreAction(
                        armed: armed, needsApproval: needsApproval, selectionMatchesTarget: false),
                    .cancel)
            }
        }
    }

    func testNavigateFromNotificationCapturesSelectionOnce() {
        let model = CommandemModel()
        model.navigateFromNotification(to: "alpha", currentSelection: "home")
        XCTAssertEqual(model.preNotificationSelection, "home")
        XCTAssertEqual(model.preNotificationRestoreTarget, "alpha")
        XCTAssertEqual(model.pendingNavigation, "alpha")
        XCTAssertFalse(model.preNotificationArmed)

        // A second notification open before the first resolves re-targets
        // the arm but keeps the ORIGINAL pre-notification selection -- a
        // chain of notification hops still lands back at the true start.
        model.preNotificationArmed = true
        model.navigateFromNotification(to: "beta", currentSelection: "alpha")
        XCTAssertEqual(model.preNotificationSelection, "home")
        XCTAssertEqual(model.preNotificationRestoreTarget, "beta")
        XCTAssertFalse(model.preNotificationArmed, "re-targeting must re-arm from scratch")
    }

    func testCancelNotificationRestoreClearsAllThreeFields() {
        let model = CommandemModel()
        model.navigateFromNotification(to: "alpha", currentSelection: "home")
        model.preNotificationArmed = true
        model.cancelNotificationRestore()
        XCTAssertNil(model.preNotificationSelection)
        XCTAssertNil(model.preNotificationRestoreTarget)
        XCTAssertFalse(model.preNotificationArmed)
    }

    func testApprovalItemDecodesFromStreamShape() {
        let json = #"{"id":"tu1","project":"commandem","tool":"Bash","preview":"go test ./..."}"#
        let item = try! JSONDecoder().decode(
            ApprovalItem.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(item.id, "tu1")
        XCTAssertEqual(item.project, "commandem")
        XCTAssertEqual(item.tool, "Bash")
        XCTAssertEqual(item.preview, "go test ./...")
        XCTAssertNil(item.approvalSource)
        XCTAssertNil(item.approvalReason)
    }

    func testApprovalInboxItemDecodesProvenanceAndReasonFromEntry() throws {
        let data = Data("""
        {"id":"approval-1","project":"fixture","tool":"Edit","preview":"private preview",
         "approval_source":"engine","approval_reason":"The agent asked to edit a file."}
        """.utf8)
        let item = try JSONDecoder().decode(ApprovalItem.self, from: data)
        XCTAssertEqual(item.approvalSource, "engine")
        XCTAssertEqual(item.approvalReason, "The agent asked to edit a file.")
    }

    func testGroupOverrideAppliesAndReconciles() {
        func proj(_ name: String, group: String? = nil) -> CommandemProject {
            var f = ["\"name\":\"\(name)\"", "\"working_dir\":\"/tmp/\(name)\""]
            if let group { f.append("\"group\":\"\(group)\"") }
            return try! JSONDecoder().decode(
                CommandemProject.self, from: ("{" + f.joined(separator: ",") + "}").data(using: .utf8)!)
        }
        let m = CommandemModel()
        m.projects = [proj("commandem")]
        XCTAssertNil(m.effectiveGroup(m.projects[0]))

        // Optimistic add shows instantly.
        m.setGroupOverride("commandem", to: "Personal")
        XCTAssertEqual(m.effectiveGroup(m.projects[0]), "Personal")

        // A snapshot whose real group matches clears the override.
        m.projects = [proj("commandem", group: "Personal")]
        XCTAssertTrue(m.groupOverrides.isEmpty)
        XCTAssertEqual(m.effectiveGroup(m.projects[0]), "Personal")

        // Optimistic remove -> ungrouped instantly.
        m.setGroupOverride("commandem", to: nil)
        XCTAssertNil(m.effectiveGroup(m.projects[0]))
        // ...and reconciles when a snapshot confirms ungrouped.
        m.projects = [proj("commandem")]
        XCTAssertTrue(m.groupOverrides.isEmpty)
    }

    func testEmptyModelBucketsAllEmpty() {
        let m = CommandemModel()
        XCTAssertTrue(m.attentionProjects.isEmpty)
        XCTAssertTrue(m.activeProjects.isEmpty)
        XCTAssertTrue(m.quietProjects.isEmpty)
    }

    func testAttentionBucketGroupsByField() {
        let m = CommandemModel()
        m.projects = [proj("X", bucket: "attention")]
        XCTAssertEqual(m.attentionProjects.map(\.name), ["X"])
        XCTAssertTrue(m.activeProjects.isEmpty)
        XCTAssertTrue(m.quietProjects.isEmpty)
    }

    func testActiveBucketGroupsByField() {
        let m = CommandemModel()
        m.projects = [proj("X", bucket: "active")]
        XCTAssertTrue(m.attentionProjects.isEmpty)
        XCTAssertEqual(m.activeProjects.map(\.name), ["X"])
        XCTAssertTrue(m.quietProjects.isEmpty)
    }

    func testQuietBucketGroupsByField() {
        let m = CommandemModel()
        m.projects = [proj("X", bucket: "quiet")]
        XCTAssertTrue(m.attentionProjects.isEmpty)
        XCTAssertTrue(m.activeProjects.isEmpty)
        XCTAssertEqual(m.quietProjects.map(\.name), ["X"])
    }

    func testNilBucketFallsBackToQuiet() {
        // An older Go binary (or any non-stream decode path) emits no
        // bucket field. The project must still appear -- in the quiet
        // group -- never vanish from all three sections.
        let m = CommandemModel()
        m.projects = [proj("X", bucket: nil)]
        XCTAssertTrue(m.attentionProjects.isEmpty)
        XCTAssertTrue(m.activeProjects.isEmpty)
        XCTAssertEqual(m.quietProjects.map(\.name), ["X"])
    }

    func testUnknownBucketFallsBackToQuiet() {
        // A future bucket name the shell doesn't recognize must also
        // degrade to quiet rather than disappear.
        let m = CommandemModel()
        m.projects = [proj("X", bucket: "someFutureBucket")]
        XCTAssertEqual(m.quietProjects.map(\.name), ["X"])
    }

    func testBucketsArePartition() {
        // Every project lands in exactly one bucket. This is the
        // load-bearing invariant the sidebar sections rely on (a
        // duplicate would render twice; a drop would make a project
        // invisible). Includes a nil bucket, which must count once (quiet).
        let m = CommandemModel()
        m.projects = [
            proj("att", bucket: "attention"),
            proj("act", bucket: "active"),
            proj("q1", bucket: "quiet"),
            proj("q2", bucket: nil),
        ]
        let all = (m.attentionProjects + m.activeProjects + m.quietProjects)
            .map(\.name).sorted()
        XCTAssertEqual(all, ["act", "att", "q1", "q2"])
    }

    func testRecomputeBucketsMembershipSets() {
        // attentionNames/activeNames back the O(1) per-row sidebar color
        // lookup; they must agree with the grouped lists.
        let m = CommandemModel()
        m.projects = [
            proj("att", bucket: "attention"),
            proj("act", bucket: "active"),
            proj("q", bucket: "quiet"),
        ]
        XCTAssertEqual(m.attentionNames, ["att"])
        XCTAssertEqual(m.activeNames, ["act"])
    }

    func testHomeDismissesImmediatelyThenRearmsAfterQuietConfirmation() {
        let m = CommandemModel()
        let attention = proj("att", bucket: "attention")
        m.projects = [attention]

        m.beginAttentionDismissal(attention)
        XCTAssertTrue(m.attentionProjects.isEmpty)
        XCTAssertTrue(m.attentionNames.isEmpty)
        XCTAssertEqual(Set(m.optimisticAttentionDismissals.keys), ["att"])

        // The state-aware stream confirms the durable acknowledgement by
        // moving the project to quiet, which retires the optimistic layer.
        m.projects = [proj("att", bucket: "quiet")]
        XCTAssertTrue(m.optimisticAttentionDismissals.isEmpty)

        // A genuinely later attention episode must be visible again.
        m.projects = [proj("att", bucket: "attention")]
        XCTAssertEqual(m.attentionProjects.map(\.name), ["att"])
        XCTAssertEqual(m.attentionNames, ["att"])
    }

    func testChangedAttentionConditionRearmsWithoutAQuietIntermediateSnapshot() {
        let m = CommandemModel()
        let first = proj("att", bucket: "attention", suggest: "checks failing")
        m.projects = [first]
        m.beginAttentionDismissal(first)
        XCTAssertTrue(m.attentionProjects.isEmpty)

        let changed = proj("att", bucket: "attention", suggest: "approval required")
        m.projects = [changed]

        XCTAssertTrue(m.optimisticAttentionDismissals.isEmpty)
        XCTAssertEqual(m.attentionProjects.map(\.name), ["att"],
                       "a genuinely changed condition must not inherit an older dismissal")
    }

    func testFailedHomeDismissalRollsBackPresentation() {
        let m = CommandemModel()
        let attention = proj("att", bucket: "attention")
        m.projects = [attention]
        m.beginAttentionDismissal(attention)
        m.cancelAttentionDismissal("att")

        XCTAssertEqual(m.attentionProjects.map(\.name), ["att"])
        XCTAssertEqual(m.attentionNames, ["att"])
    }

    // MARK: - helper

    private func proj(_ name: String, bucket: String?, suggest: String? = nil) -> CommandemProject {
        var fields = [
            "\"name\":\"\(name)\"",
            "\"working_dir\":\"/tmp/\(name)\"",
        ]
        if let bucket { fields.append("\"bucket\":\"\(bucket)\"") }
        if let suggest { fields.append("\"suggest\":\"\(suggest)\"") }
        let json = "{" + fields.joined(separator: ",") + "}"
        return try! JSONDecoder().decode(
            CommandemProject.self, from: json.data(using: .utf8)!)
    }
}
