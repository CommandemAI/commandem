import CryptoKit
import Foundation
import SwiftUI

/// Local-only review state for a fresh-provider Matrix bridge.
///
/// The Go transition contract owns identity, retrieval, privacy, redaction,
/// budgets, and review sealing. Swift decodes only the fields it presents and
/// keeps the exact preview JSON in memory so `transition review` can revalidate
/// it over stdin. Preview text is never written to defaults, logs, or a journal.
enum MatrixBridgePreview {
  struct Request: Equatable {
    let project: String
    let sourceProvider: String
    let sourceAccount: String
    let sourceModel: String
    let sourceEffort: String
    let sourceSession: String
    let targetProvider: String
    let targetAccount: String
    let targetModel: String
    let targetEffort: String
    let workbench: Bool
    let privacy: PrivacyMode

    var sourceNodeID: String {
      let material = sourceProvider + "\0" + normalizedAccount(sourceAccount) + "\0" + sourceSession
      let digest = SHA256.hash(data: Data(material.utf8))
      return "matrix-" + digest.prefix(12).map { String(format: "%02x", $0) }.joined()
    }

    var previewArguments: [String] {
      var arguments = [
        "transition", "preview", "--json",
        "--from-project", project,
        "--from-provider", sourceProvider,
        "--from-account", normalizedAccount(sourceAccount),
        "--from-session", sourceSession,
        "--from-node", sourceNodeID,
        "--to-project", project,
        "--to-provider", targetProvider,
        "--to-account", normalizedAccount(targetAccount),
        "--reason", "agent_change",
        "--intent", "continue",
        "--policy", "matrix_bridge",
        "--privacy", privacy.rawValue,
      ]
      appendRequested(sourceModel, flag: "--from-model", to: &arguments)
      appendRequested(sourceEffort, flag: "--from-effort", to: &arguments)
      appendRequested(targetModel, flag: "--to-model", to: &arguments)
      appendRequested(targetEffort, flag: "--to-effort", to: &arguments)
      if workbench {
        arguments += [
          "--from-workbench", sourceProvider,
          "--to-workbench", targetProvider,
        ]
      }
      return arguments
    }

    func handoff(capsule: String, delivery: MatrixBridgeDelivery.Pending? = nil) -> CrossAgentHandoff.Pending {
      CrossAgentHandoff.Pending(
        sourceAgent: sourceProvider,
        sourceSession: sourceSession,
        targetAgent: targetProvider,
        capsule: capsule,
        targetAccount: targetAccount,
        targetModel: targetModel,
        targetEffort: targetEffort,
        targetWorkbench: workbench,
        matrixBridgeDelivery: delivery)
    }

    private func normalizedAccount(_ value: String) -> String {
      value.isEmpty ? "default" : value
    }

    private func appendRequested(_ value: String, flag: String, to arguments: inout [String]) {
      guard !value.isEmpty, value != "default" else { return }
      arguments += [flag, value]
    }
  }

  struct Identity: Decodable, Equatable {
    struct Session: Decodable, Equatable {
      let nativeSessionID: String?

      enum CodingKeys: String, CodingKey {
        case nativeSessionID = "native_session_id"
      }
    }

    let projectID: String
    let provider: String
    let account: String
    let session: Session

    enum CodingKeys: String, CodingKey {
      case projectID = "project_id"
      case provider, account, session
    }
  }

  struct Item: Decodable, Equatable, Identifiable {
    let id: String
    let kind: String
    let source: Identity
    let title: String?
    let displayText: String?
    let rank: Int
    let reasonCodes: [String]
    let state: String
    let exclusion: String?

    enum CodingKeys: String, CodingKey {
      case id = "candidate_id"
      case kind, source, title, rank, state, exclusion
      case displayText = "display_text"
      case reasonCodes = "reason_codes"
    }

    var selectable: Bool {
      state != "excluded" && exclusion?.isEmpty != false && displayText?.isEmpty == false
    }

    var sourceLabel: String {
      let provider = ChatAgentPrefs.label(source.provider)
      let account = source.account.isEmpty ? "default" : source.account
      return account == "default" ? provider : "\(provider) · \(account)"
    }

    var reasonLabel: String {
      reasonCodes.prefix(2).map { $0.replacingOccurrences(of: "_", with: " ") }
        .joined(separator: " · ")
    }
  }

  struct Preview: Decodable, Equatable {
    let transitionID: String
    let previewRevision: String
    let items: [Item]

    enum CodingKeys: String, CodingKey {
      case transitionID = "transition_id"
      case previewRevision = "preview_revision"
      case items
    }
  }

  struct Plan: Decodable, Equatable {
    struct Problem: Decodable, Equatable {
      let code: String
      let detail: String
    }

    let transitionID: String
    let status: String
    let errors: [Problem]

    enum CodingKeys: String, CodingKey {
      case transitionID = "transition_id"
      case status, errors
    }
  }

  struct PreviewEnvelope: Decodable, Equatable {
    let schemaVersion: Int
    let plan: Plan
    let preview: Preview?

    enum CodingKeys: String, CodingKey {
      case schemaVersion = "schema_version"
      case plan, preview
    }
  }

  private struct ReviewEnvelope: Decodable {
    struct Reviewed: Decodable {
      let status: String
      let payload: String?
      let payloadRevision: String?
      let error: Plan.Problem?

      enum CodingKeys: String, CodingKey {
        case status, payload, error
        case payloadRevision = "payload_revision"
      }
    }

    let reviewed: Reviewed
  }

  private struct ErrorEnvelope: Decodable {
    struct Failure: Decodable {
      let code: String?
      let message: String?
    }
    let error: Failure
  }

  enum Phase: Equatable {
    case loading
    case ready
    case sealing
    case blocked(String)
  }

  struct Pending: Equatable {
    let request: Request
    var phase: Phase
    var preview: Preview?
    var rawPreview = ""
    var selectedIDs: Set<String> = []
    var expandedIDs: Set<String> = []

    static func loading(_ request: Request) -> Pending {
      Pending(request: request, phase: .loading)
    }

    static func blocked(_ request: Request, message: String) -> Pending {
      Pending(request: request, phase: .blocked(message))
    }

    mutating func install(_ envelope: PreviewEnvelope, raw: String) {
      guard envelope.schemaVersion == 1,
        envelope.plan.status == "needs_review",
        let preview = envelope.preview,
        preview.transitionID == envelope.plan.transitionID,
        !preview.previewRevision.isEmpty,
        !preview.items.isEmpty
      else {
        let message =
          envelope.plan.errors.first?.detail
          ?? "\(ProductWorkspace.matrix.title) has no reviewable context for this transition."
        phase = .blocked(message)
        return
      }
      self.preview = preview
      rawPreview = raw
      selectedIDs = Set(preview.items.filter(\.selectable).map(\.id))
      phase = .ready
    }

    mutating func toggleSelection(_ id: String) {
      guard preview?.items.first(where: { $0.id == id })?.selectable == true else { return }
      if selectedIDs.contains(id) { selectedIDs.remove(id) } else { selectedIDs.insert(id) }
    }

    mutating func toggleExpanded(_ id: String) {
      if expandedIDs.contains(id) { expandedIDs.remove(id) } else { expandedIDs.insert(id) }
    }

    var selectedCount: Int { selectedIDs.count }
  }

  struct Sealed: Equatable {
    let payload: String
    let payloadRevision: String
    /// Exact versioned review output. Local-memory only; Task 5 passes it to
    /// the Go seal after the request write and never stores it in defaults.
    let reviewArtifact: String
  }

  struct Failure: Error, Equatable {
    let message: String
  }

  static func load(commandemPath: String?, request: Request) async -> Result<Pending, Failure> {
    let result = await CommandemExec.capture(
      commandemPath: commandemPath, request.previewArguments, timeout: 20)
    guard result.ok else {
      return .failure(
        Failure(
          message: errorMessage(
            output: result.output, stderr: result.stderr,
            fallback: "\(ProductWorkspace.matrix.title) could not build this preview.")))
    }
    guard let data = result.output.data(using: .utf8),
      let envelope = try? JSONDecoder().decode(PreviewEnvelope.self, from: data)
    else {
      return .failure(
        Failure(
          message:
            "\(ProductWorkspace.matrix.title) returned an unreadable preview."))
    }
    var pending = Pending.loading(request)
    pending.install(envelope, raw: result.output)
    return .success(pending)
  }

  static func seal(commandemPath: String?, pending: Pending) async -> Result<Sealed, Failure> {
    guard case .ready = pending.phase, !pending.rawPreview.isEmpty,
      !pending.selectedIDs.isEmpty
    else {
      return .failure(
        Failure(message: "Select at least one context source, or choose Start clean."))
    }
    var arguments = ["transition", "review", "--json", "--preview-file", "-"]
    for id in pending.selectedIDs.sorted() { arguments += ["--select", id] }
    let result = await CommandemExec.capture(
      commandemPath: commandemPath, arguments,
      stdin: pending.rawPreview, timeout: 20)
    guard result.ok else {
      return .failure(
        Failure(
          message: errorMessage(
            output: result.output, stderr: result.stderr,
            fallback: "\(ProductWorkspace.matrix.title) context changed; refresh the preview.")))
    }
    guard let data = result.output.data(using: .utf8),
      let envelope = try? JSONDecoder().decode(ReviewEnvelope.self, from: data),
      envelope.reviewed.status == "ready",
      let payload = envelope.reviewed.payload, !payload.isEmpty,
      let revision = envelope.reviewed.payloadRevision, !revision.isEmpty
    else {
      return .failure(
        Failure(
          message:
            "\(ProductWorkspace.matrix.title) did not seal a reviewable context payload."))
    }
    return .success(
      Sealed(payload: payload, payloadRevision: revision, reviewArtifact: result.output))
  }

  private static func errorMessage(output: String, stderr: String, fallback: String) -> String {
    if let data = output.data(using: .utf8),
      let envelope = try? JSONDecoder().decode(ErrorEnvelope.self, from: data),
      let message = envelope.error.message, !message.isEmpty
    {
      return message
    }
    let detail = stderr.trimmingCharacters(in: .whitespacesAndNewlines)
    return detail.isEmpty ? fallback : detail
  }
}

/// One exact reviewed Matrix payload waiting for the fresh destination's first
/// request boundary. Content stays in memory and is never journaled.
enum MatrixBridgeDelivery {
  struct Pending: Equatable {
    let transitionID: String
    let payload: String
    let payloadRevision: String
    let reviewArtifact: String
    let project: String
    let provider: String
    let account: String
    let model: String
    let effort: String
  }

  struct Acceptance: Equatable {
    let project: String
    let provider: String
    let account: String
    let model: String
    let effort: String
    let ownerID: String
    let sessionID: String
    let turnID: String
    let requestText: String
    let writtenAt: Date
  }

  /// Preserve all user edits while ensuring the canonical reviewed envelope
  /// appears exactly once, at the end of the provider request. If the user
  /// edited inside the envelope, the changed text remains their task text and
  /// the exact sealed reference is appended separately.
  static func requestText(draft: String, payload: String) -> String {
    guard !payload.isEmpty else { return draft }
    let withoutExact = draft.replacingOccurrences(of: payload, with: "")
      .trimmingCharacters(in: .whitespacesAndNewlines)
    return withoutExact.isEmpty ? payload : withoutExact + "\n\n" + payload
  }

  static func input(reviewArtifact: String, acceptance: Acceptance) -> String? {
    guard let reviewData = reviewArtifact.data(using: .utf8),
      let review = try? JSONSerialization.jsonObject(with: reviewData),
      JSONSerialization.isValidJSONObject(review)
    else { return nil }
    let formatter = ISO8601DateFormatter()
    formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
    let object: [String: Any] = [
      "schema_version": 1,
      "review": review,
      "acceptance": [
        "schema_version": 1,
        "project_id": acceptance.project,
        "provider": acceptance.provider,
        "account": acceptance.account.isEmpty ? "default" : acceptance.account,
        "model": acceptance.model,
        "effort": acceptance.effort,
        "owner_id": acceptance.ownerID,
        "session_id": acceptance.sessionID,
        "turn_id": acceptance.turnID,
        "request_text": acceptance.requestText,
        "written_at": formatter.string(from: acceptance.writtenAt),
      ],
    ]
    guard let data = try? JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
    else { return nil }
    return String(data: data, encoding: .utf8)
  }
}

struct MatrixBridgeReviewCard: View {
  let pending: MatrixBridgePreview.Pending
  var matrixEvidence: SuggestionProducerEvidence? = nil
  var transitionEvidence: SuggestionProducerEvidence? = nil
  let onToggleSelection: (String) -> Void
  let onToggleExpanded: (String) -> Void
  let onContinue: () -> Void
  let onStartClean: () -> Void
  let onCancel: () -> Void

  var body: some View {
    VStack(alignment: .leading, spacing: Space.sm) {
      HStack(spacing: Space.sm) {
        Image(systemName: "point.3.connected.trianglepath.dotted")
          .foregroundStyle(Color.accentColor)
        VStack(alignment: .leading, spacing: 1) {
          Text("Continue with \(ProductWorkspace.matrix.title) context?").font(.callout.bold())
          Text(
            "Review what enters the fresh \(ChatAgentPrefs.label(pending.request.targetProvider)) chat."
          )
          .font(.caption).foregroundStyle(.secondary)
        }
        Spacer()
        Button(action: onCancel) { Image(systemName: "xmark") }
          .buttonStyle(.borderless)
          .help("Cancel this transition")
      }

      switch pending.phase {
      case .loading:
        HStack(spacing: Space.sm) {
          ProgressView().controlSize(.small)
          Text("Finding bounded, source-linked context…")
            .font(.caption).foregroundStyle(.secondary)
        }
      case .sealing:
        HStack(spacing: Space.sm) {
          ProgressView().controlSize(.small)
          Text("Rechecking the selected sources…")
            .font(.caption).foregroundStyle(.secondary)
        }
      case .blocked(let message):
        Label(message, systemImage: "exclamationmark.triangle")
          .font(.caption).foregroundStyle(.orange)
          .fixedSize(horizontal: false, vertical: true)
      case .ready:
        items
          .suggestionImpression(matrixEvidence, linked: transitionEvidence)
      }

      HStack {
        Button("Start clean", action: onStartClean)
          .buttonStyle(.bordered)
          .help("Open a fresh target chat with no prior-session context")
        Spacer()
        if case .ready = pending.phase {
          Text("\(pending.selectedCount) selected")
            .font(.caption).foregroundStyle(.secondary)
          Button("Continue", action: onContinue)
            .buttonStyle(.borderedProminent)
            .disabled(pending.selectedCount == 0)
        }
      }
    }
    .padding(Space.md)
    .background(Color.accentColor.opacity(0.07), in: RoundedRectangle(cornerRadius: Radius.md))
    .overlay(
      RoundedRectangle(cornerRadius: Radius.md)
        .strokeBorder(Color.accentColor.opacity(0.24))
    )
    .padding(.horizontal, 8)
    .padding(.vertical, 4)
    .accessibilityElement(children: .contain)
    .accessibilityLabel("\(ProductWorkspace.matrix.title) context review")
  }

  @ViewBuilder private var items: some View {
    if let preview = pending.preview {
      ForEach(preview.items) { item in
        VStack(alignment: .leading, spacing: Space.xs) {
          HStack(alignment: .top, spacing: Space.sm) {
            Button {
              onToggleSelection(item.id)
            } label: {
              Image(
                systemName: pending.selectedIDs.contains(item.id)
                  ? "checkmark.circle.fill" : "circle")
            }
            .buttonStyle(.borderless)
            .disabled(!item.selectable)
            .accessibilityLabel(
              pending.selectedIDs.contains(item.id)
                ? "Remove \(item.title ?? "context source")"
                : "Include \(item.title ?? "context source")")
            VStack(alignment: .leading, spacing: 1) {
              Text(item.title?.isEmpty == false ? item.title! : "Conversation context")
                .font(.caption.bold()).lineLimit(1)
              Text(
                [item.sourceLabel, item.reasonLabel].filter { !$0.isEmpty }
                  .joined(separator: " · ")
              )
              .font(.caption2).foregroundStyle(.secondary).lineLimit(1)
              if let exclusion = item.exclusion, !exclusion.isEmpty {
                Text(exclusion.replacingOccurrences(of: "_", with: " "))
                  .font(.caption2).foregroundStyle(.orange)
              }
            }
            Spacer()
            if item.displayText?.isEmpty == false {
              Button(pending.expandedIDs.contains(item.id) ? "Close" : "Open") {
                onToggleExpanded(item.id)
              }
              .buttonStyle(.borderless)
              .font(.caption)
            }
          }
          if pending.expandedIDs.contains(item.id), let text = item.displayText {
            ScrollView {
              Text(text)
                .font(.caption.monospaced())
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(Space.sm)
            }
            .frame(maxHeight: 120)  // bounded-scroller: preview text is capped by the Go bridge budget.
            .background(.black.opacity(0.04), in: RoundedRectangle(cornerRadius: Radius.sm))
          }
        }
        if item.id != preview.items.last?.id { Divider().opacity(0.5) }
      }
    }
  }
}
