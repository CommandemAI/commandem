import AppKit
import SwiftUI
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

  func testVisibleGuideUsesOutcomeVocabularyNotRelationshipLabels() {
    let choices = MatrixBridgeFeedbackPresentation.choices
    XCTAssertEqual(choices.map(\.value), MatrixBridgeFeedback.ratings)
    XCTAssertEqual(Set(choices.map(\.id)).count, choices.count)
    XCTAssertEqual(choices.map(\.title), ["Useful", "Distracting", "Stale"])
    XCTAssertEqual(
      MatrixBridgeFeedbackPresentation.question, "Did the transferred context help?")
    XCTAssertTrue(MatrixBridgeFeedbackPresentation.separation.contains("not whether the sessions are related"))
    XCTAssertTrue(choices[0].criterion.contains("avoided repeating prior work"))
    XCTAssertTrue(choices[1].criterion.contains("off course"))
    XCTAssertTrue(choices[2].criterion.contains("newer decisions"))
    for choice in choices {
      XCTAssertFalse(choice.criterion.isEmpty)
      XCTAssertFalse(["related", "unrelated"].contains(choice.value))
      XCTAssertLessThan(choice.criterion.count, 130)
    }
  }

  func testFeedbackBarValueBoundaryExcludesFreshActionClosures() throws {
    let prompt = try XCTUnwrap(
      MatrixBridgeFeedback.prompt(
        deliveryJSON: receipt, expectedTransitionID: "transition:exact", commandemPath: nil))
    XCTAssertEqual(
      MatrixBridgeFeedbackBar(prompt: prompt, onRate: { _ in }, onDismiss: {}),
      MatrixBridgeFeedbackBar(prompt: prompt, onRate: { _ in _ = 1 }, onDismiss: { _ = 2 }))
    var saving = prompt
    saving.submitting = true
    XCTAssertNotEqual(
      MatrixBridgeFeedbackBar(prompt: prompt, onRate: { _ in }, onDismiss: {}),
      MatrixBridgeFeedbackBar(prompt: saving, onRate: { _ in }, onDismiss: {}))
    var failed = prompt
    failed.error = "Could not save this rating. Try again."
    XCTAssertNotEqual(
      MatrixBridgeFeedbackBar(prompt: prompt, onRate: { _ in }, onDismiss: {}),
      MatrixBridgeFeedbackBar(prompt: failed, onRate: { _ in }, onDismiss: {}))
    XCTAssertNotEqual(
      MatrixBridgeFeedbackBar(prompt: prompt, onRate: { _ in }, onDismiss: {}),
      MatrixBridgeFeedbackBar(
        prompt: prompt, onRate: { _ in }, onDismiss: {}, guideInitiallyExpanded: true))
  }

  func testGuideAndNarrowFeedbackStayContentHeightRatherThanTakingTranscriptSpace() throws {
    let prompt = try XCTUnwrap(
      MatrixBridgeFeedback.prompt(
        deliveryJSON: receipt, expectedTransitionID: "transition:exact", commandemPath: nil))
    for width: CGFloat in [320, 600] {
      for expanded in [false, true] {
        let bar = MatrixBridgeFeedbackBar(
          prompt: prompt, onRate: { _ in }, onDismiss: {}, guideInitiallyExpanded: expanded)
        let host = NSHostingController(rootView: bar)
        let tall = host.sizeThatFits(in: CGSize(width: width, height: 1000)).height
        let short = host.sizeThatFits(in: CGSize(width: width, height: 60)).height
        XCTAssertEqual(tall, short, accuracy: 1, "Feedback must not grow with offered height")
        XCTAssertLessThan(tall, expanded ? 360 : 120)
        XCTAssertGreaterThan(tall, 30)
      }
    }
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
