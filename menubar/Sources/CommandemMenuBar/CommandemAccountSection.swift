import SwiftUI

/// The "Commandem account" band at the top of Profiles. It is optional and
/// says so, and it is visibly apart from the agent accounts listed under it:
/// those are sign-ins to the agents and never move here.
///
/// Renders nothing when no account service is configured.
struct CommandemAccountSection: View {
    @ObservedObject var model: CommandemAccountModel
    /// Device linking, offered once signed in. Nil hides it.
    var link: DeviceLinkModel?
    @State private var confirmDelete = false

    static let title = "Commandem account"
    static let pitch = "Optional. One identity for your Mac, phone and team servers. Commandem works the same without it."
    static let privacy = "Sign-in opens your browser. This Mac keeps only a session token, in the Keychain. Your prompts, code and approvals never go to the account service."
    static let separation = "Agent sign-ins below are separate and stay on this Mac."

    var body: some View {
        if model.isAvailable {
            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 8) {
                    Label(Self.title, systemImage: "person.crop.circle.badge.checkmark").font(.headline)
                    Text("Optional").font(.caption2.weight(.semibold))
                        .padding(.horizontal, 6).padding(.vertical, 2)
                        .background(Capsule().fill(Color.secondary.opacity(0.15)))
                    Spacer()
                }
                content
                if let confirmation = model.confirmation {
                    Label(confirmation, systemImage: "checkmark.circle.fill")
                        .font(.caption).foregroundStyle(.green)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityIdentifier("commandem.account.confirmation")
                }
                if let problem = model.problem {
                    Label(problem, systemImage: "exclamationmark.triangle")
                        .font(.caption).foregroundStyle(.orange)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Text(Self.separation).font(.caption).foregroundStyle(.secondary)
            }
            .padding(.horizontal).padding(.vertical, 12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.accentColor.opacity(0.06))
            .task { await model.restore() }
            Divider()
        }
    }

    @ViewBuilder private var content: some View {
        switch model.state {
        case .signedOut:
            Text(Self.pitch).font(.callout).fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 8) {
                ForEach(CommandemAccountProvider.allCases) { provider in
                    Button("Sign in with \(provider.label)") { Task { await model.signIn(with: provider) } }
                }
            }
            Text(Self.privacy).font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        case .working(let message):
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text(message).font(.callout)
            }
        case .signedIn(let identity):
            HStack(spacing: 8) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(identity.email).font(.callout.weight(.medium)).textSelection(.enabled)
                    Text("Signed in").font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                Button("Sign out") { Task { await model.signOut() } }
                Button("Delete account…", role: .destructive) { confirmDelete = true }
            }
            .confirmationDialog("Delete the Commandem account \(identity.email)?", isPresented: $confirmDelete, titleVisibility: .visible) {
                Button("Delete \(identity.email)", role: .destructive) { Task { await model.deleteAccount(confirmed: true) } }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text("This removes the account, its verified email and its sign-in links at once. It cannot be undone. Nothing on this Mac is deleted.")
            }
            if let link { DeviceLinkSettingsRow(model: link) }
        }
    }
}
