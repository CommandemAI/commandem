import AppKit
import SwiftUI

// Agent Builder validation banner (Mission m-ad137ec2, round 1). Renders an
// `AgentValidationStatus` (AgentBuilderModel.swift): checks passed, INVALID
// with the CLI's plain reason, or the distinct "outcome check not set up yet"
// state that carries the next step instead of a red failure. Shared by the
// post-create summary and the round-2 editor so the two can never disagree
// about what a validation means.
struct AgentValidationStatusView: View {
    let status: AgentValidationStatus
    /// The declared gate path, for the not-set-up explanation.
    var gatePath: String = ""
    /// Draft text already loaded for this agent ("" until requested).
    var draft: String = ""
    var drafting: Bool = false
    var draftError: String = ""
    var onDraft: () -> Void = {}

    /// Plain-words headline per state. Pure for unit tests.
    static func headline(_ status: AgentValidationStatus) -> String {
        switch status {
        case .ready(let checks): return "Checks passed: \(checks.joined(separator: ", "))."
        case .outcomeNotSetUp: return "Outcome check not set up yet."
        case .invalid(let detail): return "Checks failed: \(detail)"
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            switch status {
            case .ready:
                Text(Self.headline(status)).font(.caption2).foregroundStyle(.secondary)
            case .invalid:
                Text(Self.headline(status)).font(.caption2).foregroundStyle(.red)
            case .outcomeNotSetUp:
                Text(Self.headline(status)).font(.caption).foregroundStyle(StatusPalette.warn)
                Text("The agent itself is valid. It points at an outcome check"
                    + (gatePath.isEmpty ? "" : " (\(gatePath))")
                    + " that does not exist yet, so nothing will verify its results until you set one up.")
                    .font(.caption2).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                HStack(spacing: 8) {
                    Button("Draft the outcome check") { onDraft() }
                        .disabled(drafting)
                    if drafting { ProgressView().controlSize(.small) }
                }
                if !draftError.isEmpty {
                    Text(draftError).font(.caption2).foregroundStyle(.red)
                }
                if !draft.isEmpty {
                    Text("Draft only. Nothing was written. Review it, then save it"
                        + (gatePath.isEmpty ? "." : " at \(gatePath)."))
                        .font(.caption2).foregroundStyle(.secondary)
                    CommandemSourceEditor(text: .constant(draft), languageHint: "json")
                        .frame(height: 140)
                        .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
                    Button("Copy draft") {
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setString(draft, forType: .string)
                    }
                }
            }
        }
    }
}
