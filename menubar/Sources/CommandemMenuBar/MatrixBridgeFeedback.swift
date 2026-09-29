import Foundation
import SwiftUI

/// Content-free identity for one Matrix bridge that the Go delivery seal proved
/// crossed a provider request boundary. The app never derives this from the
/// prospective review: only `transition deliver` can create it.
enum MatrixBridgeFeedback {
  struct Receipt: Decodable, Equatable {
    let schemaVersion: Int
    let transitionID: String
    let manifestID: String
    let ownerID: String
    let sessionID: String
    let turnID: String
    let turnSequence: Int

    enum CodingKeys: String, CodingKey {
      case schemaVersion = "schema_version"
      case transitionID = "transition_id"
      case manifestID = "manifest_id"
      case ownerID = "owner_id"
      case sessionID = "session_id"
      case turnID = "turn_id"
      case turnSequence = "turn_sequence"
    }

    var identity: String {
      [transitionID, manifestID, ownerID, String(turnSequence)].joined(separator: "\u{0}")
    }
  }

  struct Prompt: Equatable {
    let receipt: Receipt
    let commandemPath: String?
    var submitting = false
    var error: String?
  }

  private struct FeedbackEnvelope: Decodable {
    let recorded: Bool
    let feedback: RecordedFeedback
  }

  private struct RecordedFeedback: Decodable {
    let transitionID: String
    let outcome: String

    enum CodingKeys: String, CodingKey {
      case transitionID = "transition_id"
      case outcome
    }
  }

  private struct ErrorEnvelope: Decodable {
    struct Detail: Decodable { let message: String }
    let error: Detail
  }

  static let ratings = ["useful", "distracting", "stale"]

  static func prompt(
    deliveryJSON: String, expectedTransitionID: String,
    commandemPath: String?
  ) -> Prompt? {
    guard let data = deliveryJSON.data(using: .utf8),
      let receipt = try? JSONDecoder().decode(Receipt.self, from: data),
      receipt.schemaVersion == 1,
      receipt.transitionID == expectedTransitionID,
      !receipt.transitionID.isEmpty, !receipt.manifestID.isEmpty,
      !receipt.ownerID.isEmpty, !receipt.sessionID.isEmpty,
      !receipt.turnID.isEmpty, receipt.turnSequence > 0
    else { return nil }
    return Prompt(receipt: receipt, commandemPath: commandemPath)
  }

  static func arguments(prompt: Prompt, rating: String) -> [String]? {
    guard ratings.contains(rating) else { return nil }
    return [
      "transition", "feedback", "--json",
      "--manifest-owner", prompt.receipt.ownerID,
      "--manifest-turn", String(prompt.receipt.turnSequence),
      "--rating", rating,
    ]
  }

  static func accepted(output: String, prompt: Prompt, rating: String) -> Bool {
    guard let data = output.data(using: .utf8),
      let envelope = try? JSONDecoder().decode(FeedbackEnvelope.self, from: data)
    else { return false }
    return envelope.recorded
      && envelope.feedback.transitionID == prompt.receipt.transitionID
      && envelope.feedback.outcome == rating
  }

  static func failureMessage(output: String) -> String {
    if let data = output.data(using: .utf8),
      let envelope = try? JSONDecoder().decode(ErrorEnvelope.self, from: data),
      !envelope.error.message.isEmpty
    {
      return envelope.error.message
    }
    return "Could not save this rating. Try again."
  }
}

/// Low-noise post-delivery prompt. Dismissal is deliberately separate from the
/// three outcome buttons and never writes a negative event.
struct MatrixBridgeFeedbackBar: View {
  let prompt: MatrixBridgeFeedback.Prompt
  let onRate: (String) -> Void
  let onDismiss: () -> Void

  var body: some View {
    VStack(alignment: .leading, spacing: 3) {
      HStack(spacing: 8) {
        Image(systemName: "point.3.connected.trianglepath.dotted")
          .font(.caption2)
          .foregroundStyle(.secondary)
        Text("Rate the Matrix context:")
          .font(.caption)
          .foregroundStyle(.secondary)
        ratingButton("Useful", icon: "hand.thumbsup", value: "useful")
        ratingButton("Distracting", icon: "hand.thumbsdown", value: "distracting")
        ratingButton("Stale", icon: "clock.arrow.circlepath", value: "stale")
        if prompt.submitting { ProgressView().controlSize(.mini) }
        Button(action: onDismiss) {
          Image(systemName: "xmark")
            .font(.caption2)
            .foregroundStyle(.secondary)
        }
        .buttonStyle(.borderless)
        .disabled(prompt.submitting)
        .help("Dismiss without rating")
        Spacer(minLength: 0)
      }
      if let error = prompt.error {
        Label(error, systemImage: "exclamationmark.triangle")
          .font(.caption2)
          .foregroundStyle(.orange)
          .fixedSize(horizontal: false, vertical: true)
      }
    }
    .padding(.horizontal, Space.md)
    .padding(.bottom, 3)
    .accessibilityElement(children: .contain)
    .accessibilityLabel("Rate delivered Matrix context")
  }

  private func ratingButton(_ label: String, icon: String, value: String) -> some View {
    Button {
      onRate(value)
    } label: {
      Label(label, systemImage: icon).font(.caption)
    }
    .buttonStyle(.borderless)
    .disabled(prompt.submitting)
    .help("Rate the delivered context as \(label.lowercased())")
  }
}
