import SwiftUI

/// Presentation of one authoritative privacy failure, separate from the
/// composer preview and from the running reply's reconnect/quota status.
/// Every displayed string is selected locally from closed issue fields.
struct ChatPrivacyIssueBanner: View, Equatable {
    let issue: ChatPrivacyIssueOccurrence
    let onSettings: () -> Void
    let onDismiss: () -> Void
    var onStartOwnerSession: (() -> Void)? = nil
    var canStartOwnerSession = true
    var ownerSessionUnavailableReason: String? = nil

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.issue == rhs.issue && lhs.canStartOwnerSession == rhs.canStartOwnerSession &&
            lhs.ownerSessionUnavailableReason == rhs.ownerSessionUnavailableReason &&
            (lhs.onStartOwnerSession != nil) == (rhs.onStartOwnerSession != nil)
    }

    private var title: String {
        if issue.phase == .continuation { return "Privacy stopped the automatic continuation" }
        if issue.phase == .unknown { return "Privacy needs your attention" }
        switch issue.kind {
        case .blocked: return "Privacy blocked this request"
        case .reviewRequired: return "Privacy review is required"
        case .checkFailed: return "Privacy check could not complete"
        }
    }

    private var context: String {
        switch issue.phase {
        case .startup: return "When starting this chat. Review Privacy settings before trying again."
        case .turn: return "When sending this message. Review Privacy settings before trying again."
        case .steer: return "When updating the current reply. Review Privacy settings before trying again."
        case .continuation: return "The original request was already accepted. Its automatic continuation was not sent. Review Privacy settings before choosing how to continue."
        case .unknown: return "Privacy prevented an operation in this chat. Review Privacy settings before choosing what to do next."
        }
    }

    var body: some View {
        HStack(alignment: .top, spacing: Space.sm) {
            Image(systemName: "lock.shield")
                .foregroundStyle(.orange)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: Space.xs) {
                Text(title)
                    .fontWeight(.medium)
                    .accessibilityIdentifier("chat.privacy.title")
                Text(context).foregroundStyle(.secondary)
                if onStartOwnerSession != nil && !canStartOwnerSession {
                    Text(ownerSessionUnavailableReason ?? "This chat cannot start a project privacy override session.")
                        .accessibilityIdentifier("chat.privacy.overrideUnavailableReason")
                }
                if issue.auditFailed {
                    Text("The privacy audit could not complete.")
                        .foregroundStyle(.secondary)
                }
                if issue.imagesNotReattached {
                    Text("Images were not re-attached. Add them again before sending.")
                        .foregroundStyle(.secondary)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let onStartOwnerSession {
                Button("Start with project privacy override", action: onStartOwnerSession)
                    .disabled(!canStartOwnerSession)
                    .accessibilityIdentifier("chat.privacy.startOwnerSession")
                    .help("Start a local owner session using saved project privacy settings. Nothing is resent automatically. Requires a current Commandem CLI and local stdio chat.")
            }
            Button("Privacy settings", action: onSettings)
                .accessibilityIdentifier("chat.privacy.settings")
                .help("Open Privacy settings without retrying this request")
            Button("Dismiss", action: onDismiss)
                .accessibilityIdentifier("chat.privacy.dismiss")
                .help("Hide this privacy notice without changing your draft or settings")
        }
        .font(.caption)
        .padding(.horizontal, Space.sm)
        .padding(.vertical, Space.xs)
        .background(Color.orange.opacity(0.08))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("chat.privacy.banner")
    }
}
