import SwiftUI

/// Credentials and authorization codes stay in the native interactive process.
/// Commandem only opens that process and reads the subsequent model catalog.
struct ProviderAccountView: View {
    typealias CheckRunner = @MainActor (String?, [String]) async -> CommandemExec.Result
    var provider: String
    var account: String
    var model: CommandemModel?
    var projects: [String]
    let commandemPath: String?
    private let checkRunner: CheckRunner
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var colorScheme
    @State private var busy = false
    @State private var status = ""
    @State private var catalog = ""
    @State private var connected = false
    @State private var checkRevision: UInt64 = 0
    @State private var terminalExpanded = true
    @State private var showUsage = false
    @State private var terminalID: Int?
    @State private var selectedAccount: String
    @State private var accounts: [AgentAccountProfiles.Account] = [.init(name: "default", managed: false)]
    @State private var newAccount = ""
    /// Snapshot-only: a fixed Codex service tier, so the control never runs the CLI.
    private var codexTierFixture: CodexServiceTierControl.Fixture?
    @State private var copilotToken = ""
    @State private var accountError = ""
    @State private var showLoadouts = false
    @State private var confirmRemove = false
    @State private var privacyProductFamily = ""
    @State private var privacyAttestation = "unknown"
    @State private var privacyValidityDays = 90
    @State private var privacyBusy = false
    /// Claude only: sign in with an Anthropic Console account (API credits)
    /// instead of a claude.ai subscription.
    @State private var consoleSignIn = false
    /// account -> billing kind from background checks (AccountBillingStore).
    @State private var billing: [String: AccountBillingKindVocab] = [:]
    private var isCopilot: Bool { provider == "acp:copilot" }
    private var terminalKey: String { "commandem-account:" + provider + ":" + selectedAccount }
#if DEBUG
    private var isCatalogFixture = false
#endif

    init(provider: String = "antigravity", account: String = "default",
         model: CommandemModel? = nil, projects: [String] = [], commandemPath: String?,
         checkRunner: CheckRunner? = nil) {
        self.provider = provider
        self.account = account
        self.model = model
        self.projects = projects
        self.commandemPath = commandemPath
        self.checkRunner = checkRunner ?? { path, arguments in
            await CommandemExec.capture(commandemPath: path, arguments,
                                        timeout: provider == "antigravity" ? 35 : nil)
        }
        _selectedAccount = State(initialValue: account)
        _privacyProductFamily = State(
            initialValue: AgentAccountProfiles.productFamilies(for: provider).first ?? "")
    }

#if DEBUG
    /// Inert account-profile rendering for snapshots: a named profile selected.
    init(accountFixtureProvider provider: String, accounts: [String], selected: String,
         billing: [String: AccountBillingKindVocab] = [:], consoleSignIn: Bool = false,
         codexTier: CodexServiceTierControl.Fixture? = nil) {
        self.init(provider: provider, account: selected, commandemPath: nil)
        codexTierFixture = codexTier
        _accounts = State(initialValue: accounts.map { .init(name: $0, managed: $0 != "default") })
        _billing = State(initialValue: billing)
        _consoleSignIn = State(initialValue: consoleSignIn)
        if provider == "acp:copilot" { _copilotToken = State(initialValue: "fixture-token") }
        isCatalogFixture = true
    }
    /// Inert ready-state rendering only. It never starts a terminal, looks up
    /// an owner session or publishes the fixture into the shared model store.
    init(antigravityCatalogFixture catalogText: String) {
        self.init(provider: "antigravity", commandemPath: nil)
        _catalog = State(initialValue: catalogText)
        _status = State(initialValue: "Antigravity models available · synthetic ready-state fixture")
        _connected = State(initialValue: true)
        isCatalogFixture = true
    }
#endif

    static func launchArguments(_ provider: String, account: String = "default",
                                console: Bool = false) -> [String] {
        var args = ["model", "--agent", provider, "--sign-in", "--embedded"]
        if AgentAccountProfiles.supports(provider), account != "default", !account.isEmpty {
            args += ["--account", account]
        }
        // Only Claude has a Console (API-credit) sign-in; never pass the flag
        // to a provider whose CLI would refuse it.
        if console, offersConsoleSignIn(provider) { args.append("--console") }
        return args
    }
    static func offersConsoleSignIn(_ provider: String) -> Bool { provider == "claude" }
    static let excludeFromSwitchLabel = "Do not switch to this account automatically"
    /// Profile button title: the name, plus what it bills once a check said so.
    static func profileTitle(_ name: String, billing: AccountBillingKindVocab?) -> String {
        guard let label = billing?.label else { return name }
        return "\(name) · \(label)"
    }
    static func checkArguments(_ provider: String, account: String = "default") -> [String] {
        var args = ["model", "--agent", provider] + (provider == "antigravity" ? ["--json"] : ["--check-account"])
        if AgentAccountProfiles.supports(provider), account != "default", !account.isEmpty {
            args += ["--account", account]
        }
        return args
    }
    /// Honest caveat shown beside the add control; nil when there is none.
    static func addCaveat(_ provider: String) -> String? {
        provider == "antigravity" ? "Sign-in separation between Antigravity accounts is unverified." : nil
    }
    /// Whether the privacy-posture editor applies to this provider's profiles.
    static func tracksPrivacy(_ provider: String) -> Bool {
        !AgentAccountProfiles.productFamilies(for: provider).isEmpty
    }
    static func instructions(_ provider: String) -> String {
        if provider == "antigravity" {
            return "Complete Google sign-in in your browser. When the terminal asks for an authorization code, click inside that prompt, paste the code, then press Enter. On the consent screen, leave the optional data-sharing box clear to opt out or press Space to toggle it. Then use Down Arrow or Tab to highlight “Select & Continue” and press Enter. Use the same waiting sign-in flow. If it ended, start a new sign-in and use its new code."
        }
        return "Complete sign-in using the browser and the instructions in the terminal below. If a code is shown, follow the provider’s instructions for where to enter it."
    }
    static func connectionCaption(_ provider: String) -> String {
        switch provider {
        case "gemini":
            return "Gemini owns sign-in inside this isolated terminal. The CLI does not expose a noninteractive account-status command. Codes never belong in the chat composer."
        case "grok":
            return "EXPERIMENTAL: Grok Build has no status command, so \u{201c}check connection\u{201d} can only see whether this account\u{2019}s sign-in file exists and says \u{201c}signed in (not verified)\u{201d}. It never reads your codes or tokens, which never belong in the chat composer."
        default:
            return "After signing in, check the connection to fetch model information. This terminal stays available if you close and reopen the dialog. Codes never belong in the chat composer."
        }
    }
    static func connectionFailure(_ diagnostic: String) -> String {
        let detail = diagnostic.trimmingCharacters(in: .whitespacesAndNewlines)
        return detail.isEmpty ? "Could not confirm sign-in. Complete it in the terminal below and try again." : String(detail.prefix(2000))
    }
    static func accountSummary(_ text: String) -> String? {
        struct Report: Decodable { let logged_in: Bool; let method: String?; let plan: String?; let summary: String? }
        guard let report = try? JSONDecoder().decode(Report.self, from: Data(text.utf8)), report.logged_in else { return nil }
        // Grok has no status command: its own wording says what is NOT proven.
        if let summary = report.summary, !summary.isEmpty {
            return summary.prefix(1).uppercased() + summary.dropFirst()
        }
        let billing = AccountBillingKindVocab.from(checkAccountOutput: text)?.label
        return (["Signed in", billing, report.method, report.plan].compactMap { $0 }.filter { !$0.isEmpty }).joined(separator: " · ")
    }
    static func decodeCatalog(_ text: String) -> String? {
        struct Report: Decodable { let catalog_text: String }
        return (try? JSONDecoder().decode(Report.self, from: Data(text.utf8)))?.catalog_text
    }
    static func removalMessage(account: String, isProviderDefault: Bool,
                               loadoutCount: Int, projectCount: Int) -> String {
        var effects: [String] = []
        if isProviderDefault {
            effects.append("the provider default will return to the inherited account")
        }
        if loadoutCount > 0 {
            effects.append("\(loadoutCount) linked Loadout\(loadoutCount == 1 ? "" : "s") will use the inherited default account")
        }
        if projectCount > 0 {
            effects.append("\(projectCount) project override\(projectCount == 1 ? "" : "s") will be cleared")
        }
        let reset = effects.isEmpty ? "No routing references need to be reset." : effects.joined(separator: ", ") + "."
        return "Commandem will forget the \(account) account. \(reset) The provider-owned account directory and credentials remain on disk."
    }

    private var linkedLoadouts: [WorkMode] {
        WorkModeStore.loadouts(provider: provider, account: selectedAccount)
    }
    private var explicitProjects: [String] {
        projects.filter {
            AgentAccountPrefs.hasOverride(agent: provider, for: $0)
                && AgentAccountPrefs.account(agent: provider, for: $0) == selectedAccount
        }.sorted()
    }
    private var isProviderDefault: Bool {
        AgentAccountPrefs.global(agent: provider) == selectedAccount
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text("\(ChatAgentPrefs.label(provider)) account & sign-in").font(.headline)
                Spacer()
                Button("Done") { dismiss() }
            }
            catalogViewport {
            VStack(alignment: .leading, spacing: 14) {
            if isCopilot {
                Text("Default uses the sign-in from Copilot CLI. Named accounts use a token you save here.")
            } else {
                Text(Self.instructions(provider))
                Text(Self.connectionCaption(provider))
                    .font(.caption).foregroundStyle(.secondary)
            }
            if AgentAccountProfiles.supports(provider) {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Accounts").font(.headline)
                    HStack {
                        ForEach(accounts) { profile in
                            Button(Self.profileTitle(profile.name, billing: billing[profile.name])) { selectAccount(profile.name) }
                                .buttonStyle(.bordered)
                                .tint(profile.name == selectedAccount ? .accentColor : .secondary)
                                .accessibilityIdentifier("provider.account.profile." + profile.name)
                        }
                    }
                    HStack {
                        TextField("New account name", text: $newAccount)
                            .textFieldStyle(.roundedBorder)
                        Button("Add") { Task { await addAccount() } }
                            .disabled(newAccount.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        if selectedAccount != "default" {
                            Button("Forget \(selectedAccount)", role: .destructive) {
                                confirmRemove = true
                            }
                        }
                    }
                    if let caveat = Self.addCaveat(provider) {
                        Text(caveat).font(.caption).foregroundStyle(.orange)
                            .accessibilityIdentifier("provider.account.caveat")
                    }
                    Text(selectedProfileCaption)
                        .font(.caption).foregroundStyle(.secondary)
                        .accessibilityIdentifier("provider.account.selected")
                    if let notice = AccountUsageStore.shared.sameAccountNotice(provider: provider, account: selectedAccount) {
                        SameAccountNoticeView(text: notice)
                    }
                    if !accountError.isEmpty { Text(accountError).font(.caption).foregroundStyle(.red) }
                }
                profileRoutingSection
                if provider == "codex" {
                    CodexServiceTierControl(account: selectedAccount, commandemPath: commandemPath, fixture: codexTierFixture)
                }
                promptReviewSection
                if Self.tracksPrivacy(provider) { privacySection }
                else {
                    Text("Data-use posture is not tracked for \(ChatAgentPrefs.label(provider)) accounts.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            if Self.offersConsoleSignIn(provider) {
                Picker("Sign in with", selection: $consoleSignIn) {
                    Text("Claude subscription").tag(false)
                    Text("API credits (Console)").tag(true)
                }
                .pickerStyle(.segmented)
                .fixedSize()
                .disabled(busy || commandemPath == nil)
                .accessibilityIdentifier("provider.account.sign-in-method")
                Text(consoleSignIn
                     ? "Uses an Anthropic Console account. Usage is billed to its API credits, with no subscription limit."
                     : "Uses a claude.ai Pro or Max plan. Usage counts against the plan's limits.")
                    .font(.caption).foregroundStyle(.secondary)
                    .accessibilityIdentifier("provider.account.sign-in-method-note")
            }
            if isCopilot {
                if selectedAccount != "default" { copilotTokenEditor }
            } else {
            HStack {
                Button(terminalID == nil ? "Start sign-in" : "Start new sign-in") { launch() }
                if provider != "gemini" {
                    Button(provider == "grok" ? "Check connection" : "Check connection & refresh models") { Task { await check() } }
                        .accessibilityIdentifier("provider.account.check-connection")
                }
                if busy { ProgressView().controlSize(.small) }
            }.disabled(busy || commandemPath == nil)
            if let terminalID {
                DisclosureGroup("Sign-in terminal", isExpanded: $terminalExpanded) {
                CommandemTerminal(project: terminalKey, sessionID: terminalID, isDark: colorScheme == .dark,
                                  accent: .controlAccentColor, cbSafe: false, fontSize: 13)
                    // Antigravity's first-run consent form places Select & Continue
                    // below a long security notice. Keep the whole native control in
                    // view so its alternate-screen buffer cannot hide the only exit.
                    .id(terminalID).frame(height: provider == "antigravity" ? 520 : 300)
                Button("Close sign-in terminal") {
                    TerminalRegistry.shared.close(project: terminalKey, session: terminalID)
                    self.terminalID = nil
                }
                }
                .accessibilityIdentifier("provider.account.sign-in-terminal")
            }
            }
            if !status.isEmpty {
                Text(status).font(.caption).textSelection(.enabled)
                    .accessibilityIdentifier("provider.account.status")
            }
            if !catalog.isEmpty {
                Text(provider == "codex" ? "Cached Codex models" : (provider == "claude" ? "Chat model choices" : "Available models")).font(.headline)
                ScrollView { Text(catalog).font(.system(.caption, design: .monospaced)).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading) }
                    .frame(maxHeight: 230) // bounded-scroller: a provider model catalog is tens of short IDs (one Text, no rows); cheapest display-bounded content
                    .accessibilityIdentifier("provider.account.model-catalog")
                Text("Use a listed model ID in the chat model picker, or keep the provider default.").font(.caption).foregroundStyle(.secondary)
            }
            if connected, let model {
                if provider == "codex" {
                    CodexQuotaIndicator(commandemPath: commandemPath, inputTokens: 0,
                                        outputTokens: 0, tokensReported: false,
                                        account: selectedAccount)
                } else if provider == "claude" {
                    Button("View Claude usage…") { showUsage = true }
                        .sheet(isPresented: $showUsage) {
                            UsageView(model: model, initialProvider: "claude",
                                      initialAccount: selectedAccount)
                        }
                }
            }
            }.frame(maxWidth: .infinity, alignment: .leading)
            }
        }.padding(20).frame(width: terminalID == nil ? 600 : (provider == "antigravity" ? 900 : 760))
        .onAppear {
#if DEBUG
            guard !isCatalogFixture else { return }
#endif
            terminalID = TerminalRegistry.shared.selectedSession(for: terminalKey)
        }
        .onDisappear {
            // A delayed check from a retired dialog cannot publish a catalog
            // or replace the status of a later presentation.
            checkRevision &+= 1
            busy = false
            copilotToken = ""
        }
        .task {
#if DEBUG
            guard !isCatalogFixture else { return }
#endif
            guard AgentAccountProfiles.supports(provider) else { return }
            await AgentAccountProfiles.refresh(provider, commandemPath: commandemPath)
            accounts = AgentAccountProfiles.accounts(for: provider)
            syncPrivacyEditor()
            // Opening the dialog stays inert (no account check): labels come
            // from the app-launch billing refresh and from Check connection.
            syncBilling()
        }
        .sheet(isPresented: $showLoadouts) {
            WorkModesManagerView(projects: projects, commandemPath: commandemPath)
        }
        .confirmationDialog("Forget \(selectedAccount)?", isPresented: $confirmRemove,
                            titleVisibility: .visible) {
            Button("Forget account", role: .destructive) { Task { await removeAccount() } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(Self.removalMessage(account: selectedAccount,
                                     isProviderDefault: isProviderDefault,
                                     loadoutCount: linkedLoadouts.count,
                                     projectCount: explicitProjects.count))
        }
    }

    private var selectedProfileCaption: String {
        switch provider {
        case "acp:copilot":
            return "Selected: \(selectedAccount). Forgetting an account preserves its files."
        case "antigravity":
            return "Selected: \(selectedAccount). Conversations, settings, and logs stay in the account's own home. Forgetting an account preserves its directory."
        default:
            return "Selected: \(selectedAccount). Authentication, sessions, settings, and provider metadata stay isolated. Forgetting an account preserves its vendor-owned directory."
        }
    }

    private var copilotTokenEditor: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("GitHub token").font(.headline)
            Text("Use a fine-grained token with Copilot Requests permission. Commandem saves it in Keychain.")
                .font(.caption).foregroundStyle(.secondary)
            HStack {
                SecureField("Paste token", text: $copilotToken)
                    .textFieldStyle(.roundedBorder)
                    .accessibilityIdentifier("provider.account.copilot-token")
                Button("Save token") { saveCopilotToken() }
                    .disabled(copilotToken.isEmpty || commandemPath == nil)
            }
        }
    }

    private func saveCopilotToken() {
        guard isCopilot, selectedAccount != "default" else { return }
        let value = copilotToken.trimmingCharacters(in: .whitespacesAndNewlines)
        guard value.range(of: #"^github_pat_[A-Za-z0-9_]{1,512}$"#, options: .regularExpression) != nil else {
            accountError = "Paste a GitHub fine-grained token."
            return
        }
        let item = "copilot-account." + selectedAccount.lowercased()
        accountError = ProviderProfileKeychain.store(value, item: item) ?? ""
        copilotToken = ""
        if accountError.isEmpty { status = "Token saved for \(selectedAccount)." }
    }

#if DEBUG
    /// Snapshots raise this to show the whole sheet in one off-screen image.
    static var viewportCap: CGFloat = 560
    /// In-process accessibility walks cannot see ids inside SwiftUI's hosting
    /// scroll view, so the check-isolation test turns the wrapper off.
    static var scrollsContent = true
#else
    static let viewportCap: CGFloat = 560
#endif

#if DEBUG
    private static var contentScrolls: Bool { scrollsContent }
#else
    private static let contentScrolls = true
#endif

    @ViewBuilder
    private func catalogViewport<Content: View>(@ViewBuilder content: () -> Content) -> some View {
        // Every provider's account controls scroll in one capped viewport. Without
        // it a sheet shorter than its content squeezed each Text to one line with an
        // ellipsis (the sign-in instructions, the selected-account caption, the
        // prompt review note). Antigravity keeps its fixed catalog height.
        if provider == "antigravity" {
            ScrollView { content() }.frame(height: 560)
        } else if Self.contentScrolls {
            ScrollView { content() }.frame(maxHeight: Self.viewportCap)
        } else {
            content()
        }
    }

    private var profileRoutingSection: some View {
        GroupBox("Routing and Loadouts") {
            VStack(alignment: .leading, spacing: 9) {
                HStack {
                    Label(isProviderDefault ? "Provider default" : "Not the provider default",
                          systemImage: isProviderDefault ? "checkmark.circle.fill" : "circle")
                        .foregroundStyle(isProviderDefault ? Color.green : Color.secondary)
                    Spacer()
                    if !isProviderDefault {
                        Button("Use as default") {
                            AgentAccountPrefs.setGlobal(selectedAccount, agent: provider)
                            status = "\(selectedAccount) is now the default \(ChatAgentPrefs.label(provider)) account."
                        }
                    }
                }
                Toggle(Self.excludeFromSwitchLabel, isOn: Binding(
                    get: { AccountSwitchExclusion.isExcluded(provider: provider, account: selectedAccount) },
                    set: { excluded in
                        AccountSwitchExclusion.set(excluded, provider: provider, account: selectedAccount)
                        status = excluded
                            ? "\(selectedAccount) will not be offered or used when another account hits its limit."
                            : "\(selectedAccount) can be used when another account hits its limit."
                    }))
                    .accessibilityIdentifier("provider.account.exclude-from-switch")
                if explicitProjects.isEmpty {
                    Text("No project-specific overrides use this account.")
                        .font(.caption).foregroundStyle(.secondary)
                } else {
                    Text("Project overrides: \(explicitProjects.joined(separator: ", "))")
                        .font(.caption).foregroundStyle(.secondary).lineLimit(2)
                }
                Divider()
                HStack {
                    Text("Loadouts").font(.subheadline.weight(.semibold))
                    Text("\(linkedLoadouts.count)").font(.caption).foregroundStyle(.secondary)
                    Spacer()
                    Button("Manage Loadouts…") { showLoadouts = true }
                }
                if linkedLoadouts.isEmpty {
                    Text("No Loadout currently routes through this account.")
                        .font(.caption).foregroundStyle(.secondary)
                } else {
                    ForEach(linkedLoadouts.prefix(4)) { loadout in
                        HStack(spacing: 8) {
                            Image(systemName: loadout.symbol).foregroundStyle(.secondary)
                            Text(loadout.name)
                            Spacer()
                            Text([loadout.model, WorkMode.effortDisplayLabel(loadout.effort)]
                                .filter { !$0.isEmpty && $0 != "default" }.joined(separator: " · "))
                                .font(.caption).foregroundStyle(.secondary).lineLimit(1)
                        }
                    }
                    if linkedLoadouts.count > 4 {
                        Text("\(linkedLoadouts.count - 4) more in Loadouts")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                }
            }.padding(8)
        }
    }

    private var promptReviewSelection: String {
        switch ChatPromptQualityPrefs.profileOverride(agent: provider, account: selectedAccount) {
        case true: "on"
        case false: "off"
        case nil: "inherit"
        }
    }

    private var promptReviewSection: some View {
        GroupBox("Composer assistance") {
            VStack(alignment: .leading, spacing: 8) {
                Picker("Prompt review", selection: Binding(
                    get: { promptReviewSelection },
                    set: { value in
                        let override: Bool? = value == "inherit" ? nil : value == "on"
                        ChatPromptQualityPrefs.setProfile(
                            override, agent: provider, account: selectedAccount)
                        status = "Prompt review for \(selectedAccount) is \(value == "inherit" ? "using the app default" : value)."
                    })) {
                        Text("Use app default (\(ChatPromptQualityPrefs.global() ? "On" : "Off"))")
                            .tag("inherit")
                        Text("On").tag("on")
                        Text("Off").tag("off")
                    }
                    .pickerStyle(.menu)
                    .frame(maxWidth: 330)
                Text("Locally reviews under-specified drafts before Send. It never sends a draft, spends a model turn, or blocks sending. A project override can still take priority.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            .padding(8)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private var selectedProfile: AgentAccountProfiles.Account? {
        accounts.first { $0.name == selectedAccount }
    }

    private var effectiveDataUse: AgentAccountProfiles.DataUse {
        selectedProfile?.dataUse ?? .init(
            status: "unknown", reason: "account_not_loaded")
    }

    private var privacyColor: Color {
        switch effectiveDataUse.status {
        case "local", "verified_no_training": .green
        case "attested_no_training": .blue
        case "training_eligible": .orange
        default: .secondary
        }
    }

    private var privacyIcon: String {
        switch effectiveDataUse.status {
        case "local", "verified_no_training": "checkmark.shield.fill"
        case "attested_no_training": "person.badge.shield.checkmark.fill"
        case "training_eligible": "exclamationmark.triangle.fill"
        default: "questionmark.diamond.fill"
        }
    }

    private var privacyStatusLabel: String {
        switch effectiveDataUse.status {
        case "local": "Local"
        case "verified_no_training": "No training · provider verified"
        case "attested_no_training": "No training · you attested"
        case "training_eligible": "Training eligible"
        default: "Unknown data use"
        }
    }

    private var privacyReason: String {
        switch effectiveDataUse.reason {
        case "current_policy_evidence": "Derived from current provider policy evidence."
        case "current_account_attestation": "Derived from your bounded account attestation and current provider policy."
        case "account_attestation_missing": "Commandem cannot read this provider-owned account setting. Confirm it below or leave the Account unknown."
        case "account_attestation_expired": "The account attestation expired. Reconfirm it before using this Account for sensitive work."
        case "policy_evidence_expired": "The bundled provider-policy evidence expired. Commandem has failed closed to unknown."
        default: "Commandem does not have enough current evidence to claim a data-use posture."
        }
    }

    private var privacySection: some View {
        GroupBox("Privacy") {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 8) {
                    Image(systemName: privacyIcon).foregroundStyle(privacyColor)
                    Text(privacyStatusLabel).font(.subheadline.weight(.semibold))
                    Spacer()
                    if !effectiveDataUse.registryRevision.isEmpty {
                        Text("Registry \(effectiveDataUse.registryRevision)")
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                }
                Text(privacyReason).font(.caption).foregroundStyle(.secondary)

                Picker("Product family", selection: $privacyProductFamily) {
                    ForEach(AgentAccountProfiles.productFamilies(for: provider), id: \.self) { family in
                        Text(AgentAccountProfiles.productFamilyLabel(family)).tag(family)
                    }
                }
                .onChange(of: privacyProductFamily) { _, family in
                    if !AgentAccountProfiles.permitsAttestation(provider: provider, productFamily: family) {
                        privacyAttestation = "unknown"
                    }
                }

                if AgentAccountProfiles.permitsAttestation(
                    provider: provider, productFamily: privacyProductFamily) {
                    Picker("Account setting", selection: $privacyAttestation) {
                        Text("Not confirmed").tag("unknown")
                        Text("Attest that model improvement is off").tag("no_training")
                        Text("Model improvement allowed").tag("training_eligible")
                    }
                    if privacyAttestation != "unknown" {
                        Stepper("Reconfirm in \(privacyValidityDays) days",
                                value: $privacyValidityDays, in: 1...365, step: 30)
                            .font(.caption)
                    }
                } else {
                    Text("This product family uses provider-policy evidence; an account attestation cannot override it.")
                        .font(.caption).foregroundStyle(.secondary)
                }

                HStack {
                    Button(privacyBusy ? "Saving…" : "Save privacy posture") {
                        Task { await savePrivacy() }
                    }
                    .disabled(privacyBusy || privacyProductFamily.isEmpty || commandemPath == nil)
                    Spacer()
                    if let evidence = effectiveDataUse.evidence.first,
                       let url = URL(string: evidence.sourceURL) {
                        LinkOpenWebLink(url: url) { Text("Provider evidence · \(evidence.sourceRevision)") }
                            .buttonStyle(.link)
                            .font(.caption)
                    }
                    if !effectiveDataUse.settingsURL.isEmpty,
                       let url = URL(string: effectiveDataUse.settingsURL) {
                        LinkOpenWebLink(url: url) { Text("Open provider setting") }.buttonStyle(.link).font(.caption)
                    }
                }
                if !effectiveDataUse.validUntil.isEmpty {
                    Text("Attestation valid until \(Self.shortPrivacyDate(effectiveDataUse.validUntil)).")
                        .font(.caption2).foregroundStyle(.secondary)
                }
                if let caveat = effectiveDataUse.retentionCaveats.first, !caveat.isEmpty {
                    Text(caveat).font(.caption2).foregroundStyle(.secondary).lineLimit(3)
                }
            }.padding(8)
        }
    }

    static func shortPrivacyDate(_ value: String) -> String {
        guard let date = ISO8601DateFormatter().date(from: value) else { return value }
        return date.formatted(date: .abbreviated, time: .omitted)
    }

    private func launch() {
        guard let commandemPath else { return }
        checkRevision &+= 1
        terminalExpanded = true
        connected = false
        catalog = ""
        // This registry key is separate from project terminals and chat PTYs.
        if let terminalID { TerminalRegistry.shared.close(project: terminalKey, session: terminalID) }
        terminalID = TerminalRegistry.shared.newSession(for: terminalKey, workingDir: "",
            executable: commandemPath, arguments: Self.launchArguments(provider, account: selectedAccount,
                                                                       console: consoleSignIn))
        status = "Follow the native sign-in instructions below and in your browser."
    }
    private func check() async {
        guard !busy else { return }
        checkRevision &+= 1
        let ticket = checkRevision
        let requestedAccount = selectedAccount
        let catalogTicket = provider == "antigravity" ? ChatProviderModels.beginAntigravityCatalogObservation(account: requestedAccount) : nil
        busy = true
        defer { if ticket == checkRevision { busy = false } }
        let result = await checkRunner(commandemPath, Self.checkArguments(provider, account: requestedAccount))
        guard !Task.isCancelled, ticket == checkRevision, selectedAccount == requestedAccount else { return }
        if let catalogTicket,
           !ChatProviderModels.isCurrentAntigravityCatalogObservation(catalogTicket, account: requestedAccount) { return }
        connected = false
        catalog = ""
        if AccountBillingStore.providers.contains(provider) {
            AccountBillingStore.record(result, provider: provider, account: requestedAccount)
            syncBilling()
        }
        guard result.ok else {
            if provider == "antigravity" { ChatProviderModels.markAntigravityCatalogUnavailable(ticket: catalogTicket, account: requestedAccount) }
            status = Self.connectionFailure(result.combined)
            return
        }
        if provider == "antigravity" {
            guard let catalogTicket, ChatProviderModels.acceptAntigravityCatalog(Data(result.output.utf8), ticket: catalogTicket, account: requestedAccount) else {
                status = "Antigravity returned an invalid catalog response. Account status is unconfirmed."
                return
            }
            let accepted = ChatProviderModels.antigravityCatalog
            catalog = accepted.catalogText(for: requestedAccount)
            switch accepted.state(for: requestedAccount) {
            case .available:
                status = "Antigravity returned \(accepted.models(for: requestedAccount).count) models. They are now available in the chat model picker."
                terminalExpanded = false
            case .empty:
                status = "Antigravity returned an empty model catalog. Keep the provider default or check again."
                terminalExpanded = false
            case .unrecognized:
                status = "Antigravity returned catalog text, but its model IDs could not be verified. Use the provider default or enter an explicit model ID."
            case .notChecked, .unavailable:
                status = "Antigravity model information is unavailable. This does not establish an authentication failure."
                return
            }
        } else {
            guard let summary = Self.accountSummary(result.output) else {
                status = "The provider did not confirm sign-in."; return
            }
            status = summary
            if provider == "codex" {
                await ChatProviderModels.refreshCodex(commandemPath: commandemPath,
                                                      account: selectedAccount, force: true)
                catalog = ChatProviderModels.codexModels(for: selectedAccount).joined(separator: "\n")
                if catalog.isEmpty { status += ". Model catalog unavailable; open Codex once to fetch it." }
            } else {
                await ClaudeModelCatalog.shared.refresh(commandemPath: commandemPath, force: true)
                catalog = ChatModelPrefs.all.map { ChatModelPrefs.label($0) }.joined(separator: "\n")
            }
        }
        connected = true
    }

    private func syncBilling() {
        var next: [String: AccountBillingKindVocab] = [:]
        for profile in accounts {
            if let kind = AccountBillingStore.kind(provider: provider, account: profile.name) {
                next[profile.name] = kind
            }
        }
        billing = next
    }

    private func selectAccount(_ name: String) {
        guard name != selectedAccount else { return }
        checkRevision &+= 1
        busy = false
        if let terminalID { TerminalRegistry.shared.close(project: terminalKey, session: terminalID) }
        terminalID = nil
        selectedAccount = name
        copilotToken = ""
        connected = false
        catalog = ""
        status = isCopilot ? "Selected \(name)." : "Selected \(name). Sign in or check its connection."
        accountError = ""
        syncPrivacyEditor()
    }

    private func syncPrivacyEditor() {
        guard let profile = accounts.first(where: { $0.name == selectedAccount }) else {
            privacyProductFamily = AgentAccountProfiles.productFamilies(for: provider).first ?? ""
            privacyAttestation = "unknown"
            return
        }
        privacyProductFamily = profile.productFamily.isEmpty
            ? (AgentAccountProfiles.productFamilies(for: provider).first ?? "")
            : profile.productFamily
        switch profile.attestation {
        case "attested_no_training": privacyAttestation = "no_training"
        case "training_eligible": privacyAttestation = "training_eligible"
        default: privacyAttestation = "unknown"
        }
    }

    @MainActor private func savePrivacy() async {
        privacyBusy = true
        defer { privacyBusy = false }
        accountError = await AgentAccountProfiles.updatePrivacy(
            account: selectedAccount, provider: provider,
            productFamily: privacyProductFamily, attestation: privacyAttestation,
            validityDays: privacyValidityDays, commandemPath: commandemPath) ?? ""
        guard accountError.isEmpty else { return }
        accounts = AgentAccountProfiles.accounts(for: provider)
        syncPrivacyEditor()
        status = "Saved privacy posture for \(selectedAccount)."
    }

    @MainActor private func addAccount() async {
        let name = newAccount.trimmingCharacters(in: .whitespacesAndNewlines)
        accountError = await AgentAccountProfiles.add(name, provider: provider,
                                                       commandemPath: commandemPath) ?? ""
        guard accountError.isEmpty else { return }
        accounts = AgentAccountProfiles.accounts(for: provider)
        newAccount = ""
        selectAccount(name)
    }

    @MainActor private func removeAccount() async {
        let old = selectedAccount
        let oldLoadoutCount = linkedLoadouts.count
        accountError = await AgentAccountProfiles.remove(old, provider: provider,
                                                          commandemPath: commandemPath) ?? ""
        guard accountError.isEmpty else { return }
        accounts = AgentAccountProfiles.accounts(for: provider)
        selectAccount("default")
        status = oldLoadoutCount == 0
            ? "Forgot \(old). Provider-owned files were preserved."
            : "Forgot \(old). Reset \(oldLoadoutCount) linked Loadout\(oldLoadoutCount == 1 ? "" : "s") to the inherited account."
    }
}
