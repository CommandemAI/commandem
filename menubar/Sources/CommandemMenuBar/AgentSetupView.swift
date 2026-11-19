import SwiftUI

/// Setup inspects one immutable selection. Opening the view performs no check,
/// signs in to no provider, and does not apply the selection to a chat.
@MainActor
struct AgentSetupView: View {
    let identity: AgentSetupIdentity
    let commandemModel: CommandemModel
    private let makeController: (AgentSetupIdentity) -> AgentSetupController
    @State private var controller: AgentSetupController
    @State private var signInTarget: SignInTarget?
    @State private var checkedDependencies = false
    @State private var returnedFromSignIn = false
    @ObservedObject private var antigravityCatalog: AntigravityCatalogState
    @Environment(\.dismiss) private var dismiss

    private struct SignInTarget: Identifiable {
        let id = UUID()
        let identity: AgentSetupIdentity
    }

    init(identity: AgentSetupIdentity, commandemModel: CommandemModel,
         catalogState: AntigravityCatalogState? = nil,
         makeController: ((AgentSetupIdentity) -> AgentSetupController)? = nil) {
        let factory = makeController ?? { AgentSetupController(identity: $0) }
        self.identity = identity
        self.commandemModel = commandemModel
        self.makeController = factory
        _controller = State(initialValue: factory(identity))
        _antigravityCatalog = ObservedObject(wrappedValue: catalogState ?? .shared)
    }

    private var providerLabel: String { ChatAgentPrefs.label(identity.provider) }
    private var hasNativeSignIn: Bool {
        AgentAccountProfiles.supports(identity.provider) || identity.provider == "antigravity"
    }
    private var supportsProfileCheck: Bool { AgentAccountProfiles.supports(identity.provider) }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            HStack {
                Text("Set up \(providerLabel)").font(.title2).bold()
                Spacer()
                Button("Done") {
                    controller.invalidate()
                    dismiss()
                }
                .keyboardShortcut(.cancelAction)
                .accessibilityIdentifier("agent.setup.done")
            }
            Text("Review this selection, then choose each action. Nothing is sent or retried when setup opens or closes.")
                .font(.callout).foregroundStyle(.secondary)
            if let issue = Self.commandemPathIssue(identity.commandemPath) {
                VStack(alignment: .leading, spacing: Space.xs) {
                    Text(issue).fixedSize(horizontal: false, vertical: true)
                    Button("Open Agents & Models…", action: openAgentSettings)
                }
                .font(.callout)
                .accessibilityIdentifier("agent.setup.commandem-unavailable")
            }
            ScrollView {
                VStack(alignment: .leading, spacing: Space.md) {
                    selectionStep
                    if hasNativeSignIn { installationStep }
                    accountStep
                    modelStep
                    autonomyStep
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            if let error = controller.errorMessage, !error.isEmpty {
                Text(error).font(.callout).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("agent.setup.issue")
            }
            if controller.busy {
                HStack {
                    ProgressView().controlSize(.small)
                    Text("Checking setup…").font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .padding(Space.lg)
        .frame(minWidth: 540, idealWidth: 640, minHeight: 460, idealHeight: 620)
        .sheet(item: $signInTarget, onDismiss: signInDismissed) { target in
            ProviderAccountView(provider: target.identity.provider,
                account: target.identity.profile, model: commandemModel,
                projects: commandemModel.projects.map(\.name),
                commandemPath: target.identity.commandemPath)
                .id(target.id)
        }
        .onDisappear { controller.invalidate() }
    }

    private var selectionStep: some View {
        step(1, "Agent and account") {
            Text(providerLabel).fontWeight(.medium)
            if AgentAccountProfiles.supports(identity.provider) {
                Text("Selected Profile: \(identity.profile)")
                    .accessibilityIdentifier("agent.setup.profile")
                Text("Account checks here apply to this Profile. Managing another Profile does not switch this chat.")
                    .foregroundStyle(.secondary)
            }
            Button("Choose agent…", action: openAgentSettings)
                .accessibilityIdentifier("agent.setup.choose-agent")
        }
    }

    private var installationStep: some View {
        step(2, "Command-line installation") {
            Text(Self.cliSummary(controller.cliAvailability, checked: checkedDependencies))
                .accessibilityIdentifier("agent.setup.cli-state")
            HStack {
                if let url = Self.installationURL(provider: identity.provider) {
                    LinkOpenWebLink(url: url) { Text("Official installation guide") }.buttonStyle(.link)
                }
                Button(checkedDependencies ? "Check CLI again" : "Check CLI") {
                    checkedDependencies = true
                    Task { await controller.checkDependencies() }
                }
                .disabled(controller.busy || identity.commandemPath == nil)
                .accessibilityIdentifier("agent.setup.check-cli")
            }
            Text("Checks installed tools and registered agent Profiles. No sign-in or model request.")
                .foregroundStyle(.secondary)
                .accessibilityIdentifier("agent.setup.cli-scope")
            Text("Follow the provider’s guide, then check again. Setup does not install software automatically.")
                .foregroundStyle(.secondary)
        }
    }

    private var accountStep: some View {
        step(hasNativeSignIn ? 3 : 2, "Account and connection") {
            if hasNativeSignIn {
                Button("Account & sign-in…") {
                    controller.invalidate()
                    signInTarget = SignInTarget(identity: identity)
                }
                .disabled(controller.busy)
                .accessibilityIdentifier("agent.setup.sign-in")
            } else {
                Button("Configure provider…", action: openAgentSettings)
                    .accessibilityIdentifier("agent.setup.configure-provider")
            }
            if supportsProfileCheck {
                Text(Self.accountSummary(controller.snapshot.account))
                    .accessibilityIdentifier("agent.setup.account-state")
                Button(returnedFromSignIn ? "Check Profile again" : "Check selected Profile") {
                    Task { await controller.checkProfile() }
                }
                .disabled(controller.busy || identity.commandemPath == nil)
                .accessibilityIdentifier("agent.setup.check-profile")
                Text("An account check does not send a model request or guarantee the next request will succeed.")
                    .foregroundStyle(.secondary)
            }
            if returnedFromSignIn, identity.provider == "antigravity" {
                Text("Sign-in closing does not check the connection. Use Check connection & refresh models below when you are ready.")
                    .foregroundStyle(.secondary)
            } else if returnedFromSignIn, controller.snapshot.account != .checkPassed {
                Text("Sign-in has not been confirmed here. Check this selection again when you are ready.")
                    .foregroundStyle(.secondary)
            }
            Text(Self.providerNote(provider: identity.provider))
                .foregroundStyle(.secondary)
                .accessibilityIdentifier("agent.setup.provider-note")
        }
    }

    private var modelStep: some View {
        step(hasNativeSignIn ? 4 : 3, "Model choice") {
            if supportsProfileCheck {
                Text(Self.catalogSummary(controller.snapshot.catalog))
                    .accessibilityIdentifier("agent.setup.catalog-state")
            }
            if identity.provider == "antigravity" {
                Text(antigravityCatalogCaption)
                    .accessibilityIdentifier("agent.setup.catalog-state")
                Button("Check connection & refresh models") {
                    Task { await controller.checkCatalog() }
                }
                .disabled(controller.busy || identity.commandemPath == nil)
                .accessibilityIdentifier("agent.setup.check-catalog")
                Text("This explicitly reads Antigravity's model catalog. It does not send a model completion or certify account status.")
                    .font(.caption).foregroundStyle(.secondary)
                if antigravityCatalog.state(for: catalogAccount) == .available {
                    ScrollView {
                        Text(antigravityModelText)
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(height: 150)
                    .accessibilityIdentifier("agent.setup.catalog-models")
                    Text("Remembered from the latest catalog check in this app session. This is not an account-status check; closing sign-in does not erase the model list.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            Text("Choose a model or keep the provider default in Agents & Models.")
                .foregroundStyle(.secondary)
            Button("Models & settings…", action: openAgentSettings)
                .accessibilityIdentifier("agent.setup.models")
        }
    }

    private var autonomyStep: some View {
        step(hasNativeSignIn ? 5 : 4, "How much agents may do on their own") {
            AgentAutonomyStepContent(agent: identity.provider)
        }
    }

    private var catalogAccount: String { identity.profile.isEmpty ? "default" : identity.profile }

    private var antigravityCatalogCaption: String {
        switch antigravityCatalog.state(for: catalogAccount) {
        case .available: return "\(antigravityCatalog.models(for: catalogAccount).count) models from the latest completed catalog check are available in the model picker."
        case .empty: return "Antigravity returned an empty model catalog. Keep the provider default or check again."
        case .unrecognized: return "Catalog text was received, but model IDs could not be verified. Keep the provider default or enter an explicit model ID."
        case .unavailable: return "The latest catalog check could not complete. This does not establish an authentication failure."
        case .notChecked: return controller.catalogNotice ?? Self.catalogSummary(.notChecked)
        }
    }

    /// The bounded list's actual text model. Rendering/visibility is checked
    /// with the snapshot; native AX traversal inside this scroll host is not
    /// an admission oracle for model delivery.
    var antigravityModelText: String {
        Self.antigravityCatalogRows(models: antigravityCatalog.models(for: catalogAccount),
                                    labels: antigravityCatalog.labels(for: catalogAccount))
    }

    static func antigravityCatalogRows(models: [String], labels: [String: String]) -> String {
        models.map { model in
            if let label = labels[model], !label.isEmpty, label != model { return "\(label) · \(model)" }
            return model
        }.joined(separator: "\n")
    }

    private func step<Content: View>(_ number: Int, _ title: String,
                                    @ViewBuilder content: () -> Content) -> some View {
        GroupBox {
            VStack(alignment: .leading, spacing: Space.sm, content: content)
                .font(.callout)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(Space.xs)
        } label: {
            Text("\(number). \(title)").font(.headline)
        }
    }

    private func signInDismissed() {
        controller.invalidate()
        controller = makeController(identity)
        checkedDependencies = false
        returnedFromSignIn = true
    }

    private func openAgentSettings() {
        // Settings may own this sheet. Retire it before navigating so the
        // existing agent controls are reachable in that parent window.
        controller.invalidate()
        dismiss()
        commandemModel.openSettings(.agents)
    }

    static func cliSummary(_ value: AgentSetupObservation.CLIAvailability, checked: Bool) -> String {
        switch value {
        case .available: return "CLI availability confirmed."
        case .missing: return "CLI not found. Follow the official installation guide, then check again."
        case .unknown: return checked ? "The check could not confirm this CLI. Review the official guide."
            : "CLI installation has not been checked."
        }
    }

    static func commandemPathIssue(_ path: String?) -> String? {
        guard path == nil else { return nil }
        return "Commandem CLI cannot be located. Open Agents & Models in Settings and recheck app setup. Checks and sign-in are unavailable until Commandem can be located."
    }

    static func accountSummary(_ value: AgentSetupObservation.AccountState) -> String {
        switch value {
        case .notChecked: return "Account not checked."
        case .checkPassed: return "Account check passed."
        case .signedOut: return "Sign-in is required for this Profile."
        case .authenticationFailed: return "The last recorded use of this Profile failed authentication."
        case .configurationOnly: return "Configuration found. The connection remains unverified."
        case .unavailable: return "Account check unavailable. Sign-in state is unconfirmed."
        }
    }

    static func catalogSummary(_ value: AgentSetupObservation.CatalogState) -> String {
        switch value {
        case .notChecked: return "Model information has not been checked."
        case .available: return "Model information is available."
        case .unavailable: return "Model information is unavailable. This does not establish a sign-in failure."
        }
    }

    static func providerNote(provider: String) -> String {
        let label = ChatAgentPrefs.label(provider)
        switch provider {
        case "gemini":
            return "\(label) exposes configuration, not a noninteractive account-status check. Configuration does not prove a working connection."
        case "claude":
            return "\(label)’s built-in model choices do not establish your account’s model entitlements."
        case "antigravity":
            return "Use the existing native sign-in flow and its explicit connection check. This provider does not use isolated CLI Profiles here."
        case "local", "apple":
            return "Configure the local model runtime in Agents & Models. Subscription sign-in is not used."
        case "codex":
            return "Use the provider’s native sign-in flow, then explicitly check the selected Profile."
        default:
            if provider.hasPrefix("api:") {
                return "Configure this API provider in Agents & Models. A test completion may spend provider quota and requires its own explicit action."
            }
            return "Review this provider’s configuration in Agents & Models."
        }
    }

    static func installationURL(provider: String) -> URL? {
        switch provider {
        case "claude": return URL(string: "https://code.claude.com/docs/en/setup")
        case "codex": return URL(string: "https://developers.openai.com/codex/cli")
        case "gemini": return URL(string: "https://geminicli.com/docs/get-started/installation/")
        case "antigravity": return URL(string: "https://antigravity.google/download")
        default: return nil
        }
    }
}
