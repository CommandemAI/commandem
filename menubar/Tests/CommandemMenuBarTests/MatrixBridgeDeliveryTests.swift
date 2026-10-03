import Foundation
import XCTest

@testable import CommandemMenuBar

@MainActor
final class MatrixBridgeDeliveryTests: XCTestCase {
  private final class Probe: @unchecked Sendable {
    private let lock = NSLock()
    private var values: Set<String> = []
    func record(_ value: String) { lock.withLock { _ = values.insert(value) } }
    func contains(_ value: String) -> Bool { lock.withLock { values.contains(value) } }
  }

  func testRequestContainsCanonicalReviewedPayloadExactlyOnceAfterEdits() {
    let payload = "<commandem_matrix_bridge>sealed</commandem_matrix_bridge>"

    XCTAssertEqual(MatrixBridgeDelivery.requestText(draft: payload, payload: payload), payload)
    let edited = MatrixBridgeDelivery.requestText(
      draft: "Owner note\n\n" + payload + "\n\nPlease begin with tests.", payload: payload)
    XCTAssertEqual(edited.components(separatedBy: payload).count - 1, 1)
    XCTAssertTrue(edited.contains("Owner note"))
    XCTAssertTrue(edited.contains("Please begin with tests."))
    XCTAssertTrue(edited.hasSuffix(payload))

    let duplicated = MatrixBridgeDelivery.requestText(
      draft: payload + "\n\n" + payload, payload: payload)
    XCTAssertEqual(duplicated, payload)
  }

  func testDeliveryInputBindsContentWithoutLoggingOrFlatteningReview() throws {
    let review = #"{"schema_version":1,"reviewed":{"status":"ready","payload":"private bridge"}}"#
    let acceptance = MatrixBridgeDelivery.Acceptance(
      project: "Commandem", provider: "codex", account: "work", model: "gpt-6-sol",
      effort: "high", ownerID: "owner-1", sessionID: "session-1", turnID: "turn-1",
      requestText: "owner note\nprivate bridge",
      writtenAt: Date(timeIntervalSince1970: 1_800_000_000))
    let raw = try XCTUnwrap(
      MatrixBridgeDelivery.input(
        reviewArtifact: review, acceptance: acceptance))
    let object = try XCTUnwrap(
      JSONSerialization.jsonObject(with: Data(raw.utf8)) as? [String: Any])
    let nested = try XCTUnwrap(object["review"] as? [String: Any])
    let runtime = try XCTUnwrap(object["acceptance"] as? [String: Any])

    XCTAssertEqual((nested["reviewed"] as? [String: Any])?["payload"] as? String, "private bridge")
    XCTAssertEqual(runtime["session_id"] as? String, "session-1")
    XCTAssertEqual(runtime["turn_id"] as? String, "turn-1")
    XCTAssertEqual(runtime["request_text"] as? String, "owner note\nprivate bridge")
  }

  func testFreshChatSealsOnlyAfterRequestWriteAndProviderSessionJoin() async throws {
    let root = FileManager.default.temporaryDirectory
      .appendingPathComponent("matrix-delivery-" + UUID().uuidString)
    try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: root) }
    let requestPath = root.appendingPathComponent("request.json")
    let deliveryPath = root.appendingPathComponent("delivery.json")
    let fixture = root.appendingPathComponent("fixture-commandem")
    try """
    #!/bin/sh
    if [ "$1" = transition ] && [ "$2" = deliver ]; then
      cat > \(shellQuote(deliveryPath.path + ".tmp"))
      mv \(shellQuote(deliveryPath.path + ".tmp")) \(shellQuote(deliveryPath.path))
      printf '%s\n' '{"schema_version":1,"transition_id":"transition:test","manifest_id":"manifest:test","owner_id":"owner","session_id":"provider-session-new","turn_id":"turn","turn_sequence":1,"duplicate":false}'
      exit 0
    fi
    printf '%s\n' '{"event":"hello","provider":"claude","account":"default"}'
    printf '%s\n' '{"event":"session","session_id":"provider-session-new"}'
    printf '%s\n' '{"event":"ready"}'
    while IFS= read -r line; do
      printf '%s' "$line" > \(shellQuote(requestPath.path + ".tmp"))
      mv \(shellQuote(requestPath.path + ".tmp")) \(shellQuote(requestPath.path))
      printf '%s\n' '{"event":"result"}'
    done
    """.write(to: fixture, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes(
      [.posixPermissions: 0o700], ofItemAtPath: fixture.path)

    let payload = "<commandem_matrix_bridge>sealed evidence</commandem_matrix_bridge>"
    let review =
      #"{"schema_version":1,"evidence":{"plan":{"transition_id":"transition:test"}},"reviewed":{"status":"ready","payload":"sealed evidence"}}"#
    let chat = CommandemChat()
    let probe = Probe()
    chat.matrixBridgeWriteProbe = { probe.record($0) }
    chat.start(
      commandemPath: fixture.path, project: "Commandem", mode: "default",
      resume: nil, model: "opus", effort: "high", agent: "claude",
      account: "default")
    defer { chat.stop() }
    try await waitFor("fresh proxy ready") { chat.connected && !chat.loading }
    chat.armMatrixBridgeDelivery(
      .init(
        transitionID: "transition:test",
        payload: payload, payloadRevision: "sha256:payload", reviewArtifact: review,
        project: "Commandem", provider: "claude", account: "default",
        model: "opus", effort: "high"))
    chat.send("Owner-edited task", tierRouted: true)
    XCTAssertNil(chat.lastError)
    XCTAssertTrue(chat.busy)
    try await waitFor("request write attempted") { probe.contains("write_attempted") }
    try await waitFor("request write succeeded") { probe.contains("write_succeeded") }

    try await waitFor("delivery seal invoked") {
      FileManager.default.fileExists(atPath: deliveryPath.path)
    }
    let request =
      try JSONSerialization.jsonObject(
        with: Data(contentsOf: requestPath)) as? [String: Any]
    let sent = try XCTUnwrap(request?["text"] as? String)
    XCTAssertEqual(sent.components(separatedBy: payload).count - 1, 1)
    XCTAssertTrue(sent.hasPrefix("Owner-edited task"))

    let delivered =
      try JSONSerialization.jsonObject(
        with: Data(contentsOf: deliveryPath)) as? [String: Any]
    let acceptance = try XCTUnwrap(delivered?["acceptance"] as? [String: Any])
    XCTAssertEqual(acceptance["session_id"] as? String, "provider-session-new")
    XCTAssertEqual(acceptance["request_text"] as? String, sent)
    XCTAssertFalse((acceptance["turn_id"] as? String ?? "").isEmpty)
    try await waitFor("post-delivery feedback prompt after provider result") {
      !chat.busy && chat.matrixBridgeFeedbackPrompt != nil
    }
    XCTAssertEqual(chat.matrixBridgeFeedbackPrompt?.receipt.transitionID, "transition:test")
    XCTAssertEqual(chat.matrixBridgeFeedbackPrompt?.receipt.ownerID, "owner")
    XCTAssertEqual(chat.matrixBridgeFeedbackPrompt?.receipt.turnSequence, 1)
  }

  func testDelayedProviderSessionSealsTheAlreadyWrittenRequestInSameGeneration() async throws {
    let root = FileManager.default.temporaryDirectory
      .appendingPathComponent("matrix-delayed-session-" + UUID().uuidString)
    try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: root) }
    let requestPath = root.appendingPathComponent("request.json")
    let deliveryPath = root.appendingPathComponent("delivery.json")
    let fixture = root.appendingPathComponent("fixture-commandem")
    try writeFixture(
      at: fixture,
      body: """
        if [ "$1" = transition ] && [ "$2" = deliver ]; then
          cat > \(shellQuote(deliveryPath.path + ".tmp"))
          mv \(shellQuote(deliveryPath.path + ".tmp")) \(shellQuote(deliveryPath.path))
          printf '%s\n' '{"schema_version":1,"transition_id":"transition:delayed","manifest_id":"manifest:delayed","owner_id":"owner","session_id":"provider-session-delayed","turn_id":"turn","turn_sequence":1,"duplicate":false}'
          exit 0
        fi
        printf '%s\n' '{"event":"hello","provider":"claude"}'
        printf '%s\n' '{"event":"ready"}'
        while IFS= read -r line; do
          printf '%s' "$line" > \(shellQuote(requestPath.path))
          sleep 0.2
          printf '%s\n' '{"event":"session","session_id":"provider-session-delayed"}'
          printf '%s\n' '{"event":"result"}'
        done
        """)

    let payload = "<commandem_matrix_bridge>delayed session</commandem_matrix_bridge>"
    let chat = CommandemChat()
    chat.start(
      commandemPath: fixture.path, project: "Commandem", mode: "default",
      resume: nil, model: "opus", effort: "high", agent: "claude",
      account: "default")
    defer { chat.stop() }
    try await waitFor("fresh proxy ready without a session") { chat.connected && !chat.loading }
    XCTAssertNil(chat.sessionID)
    chat.armMatrixBridgeDelivery(
      .init(
        transitionID: "transition:delayed",
        payload: payload, payloadRevision: "sha256:delayed",
        reviewArtifact: reviewArtifact(
          transitionID: "transition:delayed", reviewedPayload: "delayed session"),
        project: "Commandem", provider: "claude", account: "default",
        model: "opus", effort: "high"))
    chat.send("Begin", tierRouted: true)
    XCTAssertNil(chat.lastError)
    XCTAssertTrue(chat.busy)

    try await waitFor("delivery after the delayed session event") {
      FileManager.default.fileExists(atPath: deliveryPath.path)
    }
    let delivered =
      try JSONSerialization.jsonObject(
        with: Data(contentsOf: deliveryPath)) as? [String: Any]
    let acceptance = try XCTUnwrap(delivered?["acceptance"] as? [String: Any])
    XCTAssertEqual(acceptance["session_id"] as? String, "provider-session-delayed")
  }

  func testStopAfterRequestWriteRecordsUnresolvedAndNeverResendsBridge() async throws {
    let root = FileManager.default.temporaryDirectory
      .appendingPathComponent("matrix-stop-after-write-" + UUID().uuidString)
    try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: root) }
    let requestsPath = root.appendingPathComponent("requests.jsonl")
    let deliveryPath = root.appendingPathComponent("delivery.json")
    let journalPath = root.appendingPathComponent("interaction_events.jsonl")
    let fixture = root.appendingPathComponent("fixture-commandem")
    try writeFixture(
      at: fixture,
      body: """
        if [ "$1" = transition ] && [ "$2" = deliver ]; then
          cat > \(shellQuote(deliveryPath.path))
          exit 0
        fi
        printf '%s\n' '{"event":"hello","provider":"claude"}'
        printf '%s\n' '{"event":"ready"}'
        while IFS= read -r line; do
          printf '%s\n' "$line" >> \(shellQuote(requestsPath.path))
          printf '%s\n' '{"event":"result"}'
        done
        """)
    InteractionEventJournal.pathOverride = journalPath
    InteractionEventJournal.resetForTesting()
    defer {
      InteractionEventJournal.flushForTesting()
      InteractionEventJournal.pathOverride = nil
      InteractionEventJournal.resetForTesting()
    }

    let payload = "<commandem_matrix_bridge>one boundary</commandem_matrix_bridge>"
    let chat = CommandemChat()
    chat.start(
      commandemPath: fixture.path, project: "Commandem", mode: "default",
      resume: nil, model: "opus", effort: "high", agent: "claude",
      account: "default")
    try await waitFor("first proxy ready") { chat.connected && !chat.loading }
    chat.armMatrixBridgeDelivery(
      .init(
        transitionID: "transition:stopped",
        payload: payload, payloadRevision: "sha256:stopped",
        reviewArtifact: reviewArtifact(
          transitionID: "transition:stopped", reviewedPayload: "one boundary"),
        project: "Commandem", provider: "claude", account: "default",
        model: "opus", effort: "high"))
    chat.send("First task", tierRouted: true)
    XCTAssertNil(chat.lastError)
    XCTAssertTrue(chat.busy)
    try await waitFor("first request write") { self.requestLineCount(at: requestsPath) == 1 }
    chat.stop()
    InteractionEventJournal.flushForTesting()

    XCTAssertFalse(FileManager.default.fileExists(atPath: deliveryPath.path))
    let evidence = (try? String(contentsOf: journalPath, encoding: .utf8)) ?? ""
    XCTAssertTrue(evidence.contains(#""stage":"delivery_unresolved""#))
    XCTAssertFalse(evidence.contains(payload))
    XCTAssertFalse(evidence.contains("one boundary"))

    chat.start(
      commandemPath: fixture.path, project: "Commandem", mode: "default",
      resume: nil, model: "opus", effort: "high", agent: "claude",
      account: "default")
    defer { chat.stop() }
    try await waitFor("replacement proxy ready") { chat.connected && !chat.loading }
    chat.send("Second task", tierRouted: true)
    try await waitFor("replacement request write") { self.requestLineCount(at: requestsPath) == 2 }
    let requests = try requestTexts(at: requestsPath)
    XCTAssertEqual(
      requests.reduce(0) { $0 + $1.components(separatedBy: payload).count - 1 }, 1)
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

  private func jsonLiteral(_ string: String) throws -> String {
    String(
      data: try JSONSerialization.data(
        withJSONObject: string, options: [.fragmentsAllowed]), encoding: .utf8)!
  }

  private func writeFixture(at url: URL, body: String) throws {
    try ("#!/bin/sh\n" + body).write(to: url, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: url.path)
  }

  private func shellQuote(_ string: String) -> String {
    "'" + string.replacingOccurrences(of: "'", with: "'\\''") + "'"
  }

  private func requestLineCount(at url: URL) -> Int {
    guard let text = try? String(contentsOf: url, encoding: .utf8) else { return 0 }
    return text.split(separator: "\n").count
  }

  private func requestTexts(at url: URL) throws -> [String] {
    try String(contentsOf: url, encoding: .utf8).split(separator: "\n").compactMap { line in
      let object = try? JSONSerialization.jsonObject(with: Data(line.utf8)) as? [String: Any]
      return object?["text"] as? String
    }
  }

  private func reviewArtifact(transitionID: String, reviewedPayload: String) -> String {
    """
    {"schema_version":1,"evidence":{"plan":{"transition_id":"\(transitionID)"}},\
    "reviewed":{"status":"ready","payload":"\(reviewedPayload)"}}
    """
  }
}
