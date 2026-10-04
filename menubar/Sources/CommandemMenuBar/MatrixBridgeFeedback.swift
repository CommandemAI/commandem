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

/// Display-only guidance. Bridge outcome values stay distinct from the
/// related/unrelated judgments used by the relationship labeling queue.
enum MatrixBridgeFeedbackPresentation {
  struct Choice: Equatable, Identifiable {
    let value: String
    let title: String
    let icon: String
    let criterion: String
    var id: String { value }
  }

  static let question = "Did the transferred context help?"
  static let separation =
    "Rate what the transferred context contributed to this turn, not whether the sessions are related."
  static let choices = [
    Choice(
      value: "useful", title: "Useful", icon: "hand.thumbsup",
      criterion: "Relevant context helped continue the task or avoided repeating prior work."),
    Choice(
      value: "distracting", title: "Distracting", icon: "hand.thumbsdown",
      criterion: "Irrelevant context distracted from the task or led the response off course."),
    Choice(
      value: "stale", title: "Stale", icon: "clock.arrow.circlepath",
      criterion: "Context was outdated or contradicted newer decisions, even if the topic was related."),
  ]
}

/// Low-noise post-delivery prompt. Dismissal is deliberately separate from the
/// three outcome buttons and never writes a negative event.
struct MatrixBridgeFeedbackBar: View, Equatable {
  let prompt: MatrixBridgeFeedback.Prompt
  let onRate: (String) -> Void
  let onDismiss: () -> Void
  private let guideInitiallyExpanded: Bool
  @State private var showsGuide: Bool

  init(
    prompt: MatrixBridgeFeedback.Prompt,
    onRate: @escaping (String) -> Void,
    onDismiss: @escaping () -> Void,
    guideInitiallyExpanded: Bool = false
  ) {
    self.prompt = prompt
    self.onRate = onRate
    self.onDismiss = onDismiss
    self.guideInitiallyExpanded = guideInitiallyExpanded
    _showsGuide = State(initialValue: guideInitiallyExpanded)
  }

  static func == (lhs: Self, rhs: Self) -> Bool {
    lhs.prompt == rhs.prompt && lhs.guideInitiallyExpanded == rhs.guideInitiallyExpanded
  }

  var body: some View {
    VStack(alignment: .leading, spacing: Space.sm) {
      HStack(spacing: 8) {
        Image(systemName: "point.3.connected.trianglepath.dotted")
          .font(.caption2)
          .foregroundStyle(.secondary)
        Text(MatrixBridgeFeedbackPresentation.question)
          .font(.caption)
          .fixedSize(horizontal: false, vertical: true)
        Spacer(minLength: 0)
        Button(action: onDismiss) {
          Image(systemName: "xmark")
            .font(.caption2)
            .foregroundStyle(.secondary)
        }
        .buttonStyle(.borderless)
        .disabled(prompt.submitting)
        .help("Dismiss without rating")
        .accessibilityLabel("Dismiss without rating")
      }
      ViewThatFits(in: .horizontal) {
        HStack(spacing: Space.md) {
          ratingChoices
          Spacer(minLength: 0)
          guideButton
        }
        VStack(alignment: .leading, spacing: Space.sm) {
          HStack(spacing: Space.md) { ratingChoices }
          guideButton
        }
      }
      if prompt.submitting {
        HStack(spacing: Space.sm) {
          ProgressView().controlSize(.mini)
          Text("Saving rating...").font(.caption2).foregroundStyle(.secondary)
        }
      }
      if showsGuide {
        VStack(alignment: .leading, spacing: Space.sm) {
          Text(MatrixBridgeFeedbackPresentation.separation)
            .font(.caption2)
            .foregroundStyle(.secondary)
          ForEach(MatrixBridgeFeedbackPresentation.choices) { choice in
            Text("\(choice.title): \(choice.criterion)")
              .font(.caption2)
          }
          Text("Dismiss if you cannot judge yet. Dismissal saves no rating.")
            .font(.caption2)
            .foregroundStyle(.secondary)
        }
        .fixedSize(horizontal: false, vertical: true)
      }
      if let error = prompt.error {
        Label(error, systemImage: "exclamationmark.triangle")
          .font(.caption2)
          .foregroundStyle(.orange)
          .fixedSize(horizontal: false, vertical: true)
      }
    }
    .padding(.horizontal, Space.md)
    .padding(.vertical, Space.sm)
    .fixedSize(horizontal: false, vertical: true)
    .accessibilityElement(children: .contain)
    .accessibilityLabel("Rate delivered Matrix context")
  }

  @ViewBuilder
  private var ratingChoices: some View {
    ForEach(MatrixBridgeFeedbackPresentation.choices) { choice in
      Button {
        onRate(choice.value)
      } label: {
        Label(choice.title, systemImage: choice.icon).font(.caption)
      }
      .buttonStyle(.borderless)
      .disabled(prompt.submitting)
      .help(choice.criterion)
      .accessibilityLabel("Rate transferred context as \(choice.title.lowercased())")
      .accessibilityHint(choice.criterion)
    }
  }

  private var guideButton: some View {
    Button {
      showsGuide.toggle()
    } label: {
      Label(showsGuide ? "Hide guide" : "Rating guide", systemImage: "questionmark.circle")
        .font(.caption2)
    }
    .buttonStyle(.borderless)
    .help("Explain usefulness ratings and how they differ from relationship labels")
  }
}
