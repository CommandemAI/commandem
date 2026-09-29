import XCTest

@testable import CommandemMenuBar

@MainActor
final class MatrixBridgeFeedbackTests: XCTestCase {
  private let receipt = """
    {"schema_version":1,"transition_id":"transition:exact","manifest_id":"manifest:exact",\
    "owner_id":"owner:exact","session_id":"session:exact","turn_id":"turn:exact",\
    "turn_sequence":7,"duplicate":false}
    """

  func testOnlyExactDeliveredReceiptCreatesPrompt() throws {
    let prompt = try XCTUnwrap(
      MatrixBridgeFeedback.prompt(
        deliveryJSON: receipt, expectedTransitionID: "transition:exact",
        commandemPath: "/tmp/commandem"))
    XCTAssertEqual(prompt.receipt.ownerID, "owner:exact")
    XCTAssertEqual(prompt.receipt.turnSequence, 7)
    XCTAssertEqual(prompt.receipt.transitionID, "transition:exact")

    XCTAssertNil(
      MatrixBridgeFeedback.prompt(
        deliveryJSON: receipt, expectedTransitionID: "transition:other",
        commandemPath: "/tmp/commandem"))
    XCTAssertNil(
      MatrixBridgeFeedback.prompt(
        deliveryJSON: #"{"schema_version":1,"reviewed":{"status":"ready"}}"#,
        expectedTransitionID: "transition:exact", commandemPath: nil))
  }

  func testArgumentsBindExactManifestAndExcludeContent() throws {
    let prompt = try XCTUnwrap(
      MatrixBridgeFeedback.prompt(
        deliveryJSON: receipt, expectedTransitionID: "transition:exact",
        commandemPath: "/tmp/commandem"))
    let arguments = try XCTUnwrap(
      MatrixBridgeFeedback.arguments(prompt: prompt, rating: "distracting"))
    XCTAssertEqual(
      arguments,
      [
        "transition", "feedback", "--json", "--manifest-owner", "owner:exact",
        "--manifest-turn", "7", "--rating", "distracting",
      ])
    XCTAssertFalse(arguments.joined(separator: " ").contains("transcript"))
    XCTAssertNil(MatrixBridgeFeedback.arguments(prompt: prompt, rating: "unrelated"))
    XCTAssertEqual(MatrixBridgeFeedback.ratings, ["useful", "distracting", "stale"])
  }

  func testSuccessMustConfirmExactTransitionAndOutcome() throws {
    let prompt = try XCTUnwrap(
      MatrixBridgeFeedback.prompt(
        deliveryJSON: receipt, expectedTransitionID: "transition:exact",
        commandemPath: nil))
    let accepted =
      #"{"recorded":true,"feedback":{"transition_id":"transition:exact","outcome":"useful"}}"#
    XCTAssertTrue(
      MatrixBridgeFeedback.accepted(
        output: accepted, prompt: prompt, rating: "useful"))
    XCTAssertFalse(
      MatrixBridgeFeedback.accepted(
        output: accepted, prompt: prompt, rating: "stale"))
    XCTAssertFalse(
      MatrixBridgeFeedback.accepted(
        output:
          #"{"recorded":true,"feedback":{"transition_id":"transition:other","outcome":"useful"}}"#,
        prompt: prompt, rating: "useful"))
  }

  func testDismissalClearsPromptWithoutInventingRating() throws {
    let chat = CommandemChat()
    chat.matrixBridgeFeedbackPrompt = try XCTUnwrap(
      MatrixBridgeFeedback.prompt(
        deliveryJSON: receipt, expectedTransitionID: "transition:exact",
        commandemPath: nil))
    chat.dismissMatrixBridgeFeedback()
    XCTAssertNil(chat.matrixBridgeFeedbackPrompt)
  }

  func testFailedSaveRemainsVisibleAndExactRetryClearsIt() async throws {
    let root = FileManager.default.temporaryDirectory
      .appendingPathComponent("matrix-feedback-" + UUID().uuidString)
    try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: root) }
    let fixture = root.appendingPathComponent("commandem")
    let attempts = root.appendingPathComponent("attempts")
    let marker = root.appendingPathComponent("failed-once")
    try """
    #!/bin/sh
    printf '%s\n' "$*" >> \(shellQuote(attempts.path))
    if [ ! -e \(shellQuote(marker.path)) ]; then
      touch \(shellQuote(marker.path))
      printf '%s\n' '{"error":{"message":"Delivered manifest is temporarily unavailable."}}'
      exit 1
    fi
    printf '%s\n' '{"recorded":true,"feedback":{"transition_id":"transition:exact","outcome":"useful"}}'
    """.write(to: fixture, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes(
      [.posixPermissions: 0o700], ofItemAtPath: fixture.path)

    let chat = CommandemChat()
    chat.matrixBridgeFeedbackPrompt = try XCTUnwrap(
      MatrixBridgeFeedback.prompt(
        deliveryJSON: receipt, expectedTransitionID: "transition:exact",
        commandemPath: fixture.path))
    chat.busy = true
    chat.rateLastMatrixBridge("useful")
    XCTAssertFalse(FileManager.default.fileExists(atPath: attempts.path))
    XCTAssertEqual(chat.matrixBridgeFeedbackPrompt?.submitting, false)
    chat.busy = false
    chat.rateLastMatrixBridge("useful")
    try await waitFor("retryable feedback failure") {
      chat.matrixBridgeFeedbackPrompt?.error != nil
    }
    XCTAssertEqual(
      chat.matrixBridgeFeedbackPrompt?.error,
      "Delivered manifest is temporarily unavailable.")
    XCTAssertEqual(chat.matrixBridgeFeedbackPrompt?.submitting, false)

    chat.rateLastMatrixBridge("useful")
    try await waitFor("accepted feedback") { chat.matrixBridgeFeedbackPrompt == nil }
    let calls = try String(contentsOf: attempts, encoding: .utf8)
      .split(separator: "\n").map(String.init)
    XCTAssertEqual(calls.count, 2)
    for call in calls {
      XCTAssertTrue(call.contains("--manifest-owner owner:exact"))
      XCTAssertTrue(call.contains("--manifest-turn 7"))
      XCTAssertTrue(call.contains("--rating useful"))
    }
  }

  private func waitFor(
    _ label: String, timeout: TimeInterval = 4,
    condition: @escaping @MainActor () -> Bool
  ) async throws {
    let deadline = Date().addingTimeInterval(timeout)
    while Date() < deadline {
      if condition() { return }
      try await Task.sleep(nanoseconds: 20_000_000)
    }
    XCTFail("Timed out waiting for \(label)")
  }

  private func shellQuote(_ string: String) -> String {
    "'" + string.replacingOccurrences(of: "'", with: "'\\''") + "'"
  }
}
