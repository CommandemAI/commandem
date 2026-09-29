import XCTest

@testable import CommandemMenuBar

@MainActor
final class MatrixBridgePreviewTests: XCTestCase {
  private func request(workbench: Bool = false) -> MatrixBridgePreview.Request {
    MatrixBridgePreview.Request(
      project: "Commandem",
      sourceProvider: "codex",
      sourceAccount: "work",
      sourceModel: "gpt-6-sol",
      sourceEffort: "high",
      sourceSession: "session-123",
      targetProvider: "claude",
      targetAccount: "default",
      targetModel: "opus",
      targetEffort: "max",
      workbench: workbench,
      privacy: .standard)
  }

  func testRequestBindsExactNativeAndMatrixIdentityWithoutContent() {
    let request = request(workbench: true)

    XCTAssertEqual(request.sourceNodeID, "matrix-d7d31fdcdc7a93ce788cf876")
    XCTAssertEqual(
      request.previewArguments,
      [
        "transition", "preview", "--json",
        "--from-project", "Commandem",
        "--from-provider", "codex",
        "--from-account", "work",
        "--from-session", "session-123",
        "--from-node", "matrix-d7d31fdcdc7a93ce788cf876",
        "--to-project", "Commandem",
        "--to-provider", "claude",
        "--to-account", "default",
        "--reason", "agent_change",
        "--intent", "continue",
        "--policy", "matrix_bridge",
        "--privacy", "standard",
        "--from-model", "gpt-6-sol",
        "--from-effort", "high",
        "--to-model", "opus",
        "--to-effort", "max",
        "--from-workbench", "codex",
        "--to-workbench", "claude",
      ])
    XCTAssertFalse(request.previewArguments.contains(where: { $0.contains("private transcript") }))
  }

  func testReviewedHandoffRetainsTheExactDestinationTuple() {
    let handoff = request(workbench: true).handoff(capsule: "reviewed payload")

    XCTAssertEqual(handoff.sourceAgent, "codex")
    XCTAssertEqual(handoff.sourceSession, "session-123")
    XCTAssertEqual(handoff.targetAgent, "claude")
    XCTAssertEqual(handoff.targetAccount, "default")
    XCTAssertEqual(handoff.targetModel, "opus")
    XCTAssertEqual(handoff.targetEffort, "max")
    XCTAssertEqual(handoff.targetWorkbench, true)
    XCTAssertEqual(handoff.capsule, "reviewed payload")
  }

  func testInstallSelectsOnlyReviewableSourcesAndSupportsRemoveAndOpen() throws {
    let raw = #"""
      {
        "schema_version": 1,
        "plan": {
          "transition_id": "transition:1",
          "status": "needs_review",
          "errors": []
        },
        "preview": {
          "transition_id": "transition:1",
          "preview_revision": "sha256:preview",
          "items": [
            {
              "candidate_id": "candidate:current",
              "kind": "session",
              "source": {
                "project_id": "Commandem",
                "provider": "codex",
                "account": "work",
                "session": {"native_session_id": "session-123"}
              },
              "title": "Matrix router",
              "display_text": "bounded visible source",
              "rank": 1,
              "reason_codes": ["current_source"],
              "state": "selected"
            },
            {
              "candidate_id": "candidate:excluded",
              "kind": "neighbor",
              "source": {
                "project_id": "Other",
                "provider": "claude",
                "account": "default",
                "session": {"native_session_id": "other-session"}
              },
              "title": "Private neighbor",
              "rank": 2,
              "reason_codes": ["direct_neighbor"],
              "state": "excluded",
              "exclusion": "privacy_blocked"
            }
          ]
        }
      }
      """#
    let envelope = try JSONDecoder().decode(
      MatrixBridgePreview.PreviewEnvelope.self, from: Data(raw.utf8))
    var pending = MatrixBridgePreview.Pending.loading(request())

    pending.install(envelope, raw: raw)

    XCTAssertEqual(pending.phase, .ready)
    XCTAssertEqual(pending.selectedIDs, ["candidate:current"])
    XCTAssertEqual(pending.rawPreview, raw)
    pending.toggleSelection("candidate:current")
    XCTAssertTrue(pending.selectedIDs.isEmpty)
    pending.toggleSelection("candidate:excluded")
    XCTAssertTrue(pending.selectedIDs.isEmpty)
    pending.toggleExpanded("candidate:current")
    XCTAssertEqual(pending.expandedIDs, ["candidate:current"])
  }

  func testBlockedPlanExplainsWhyAndKeepsStartCleanState() throws {
    let raw = #"""
      {
        "schema_version": 1,
        "plan": {
          "transition_id": "transition:blocked",
          "status": "blocked",
          "errors": [{
            "code": "session_identity_mismatch",
            "detail": "The exact source is not indexed."
          }]
        }
      }
      """#
    let envelope = try JSONDecoder().decode(
      MatrixBridgePreview.PreviewEnvelope.self, from: Data(raw.utf8))
    var pending = MatrixBridgePreview.Pending.loading(request())

    pending.install(envelope, raw: raw)

    XCTAssertEqual(pending.phase, .blocked("The exact source is not indexed."))
    XCTAssertNil(pending.preview)
    XCTAssertTrue(pending.selectedIDs.isEmpty)
  }
}
