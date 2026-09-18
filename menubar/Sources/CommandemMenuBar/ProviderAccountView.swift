import SwiftUI

/// Credentials and authorization codes stay in the native interactive process.
/// Commandem only opens that process and reads the subsequent model catalog.
struct ProviderAccountView: View {
    var provider: String
    var account: String
    var model: CommandemModel?
    let commandemPath: String?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var colorScheme
    @State private var busy = false
    @State private var status = ""
    @State private var catalog = ""
    @State private var connected = false
    @State private var showUsage = false
    @State private var terminalID: Int?
    @State private var selectedAccount: String
    @State private var accounts: [AgentAccountProfiles.Account] = [.init(name: "default", managed: false)]
    @State private var newAccount = ""
    @State private var accountError = ""
    private var terminalKey: String { "commandem-account:" + provider + ":" + selectedAccount }

    init(provider: String = "antigravity", account: String = "default",
         model: CommandemModel? = nil, commandemPath: String?) {
        self.provider = provider
        self.account = account
        self.model = model
        self.commandemPath = commandemPath
        _selectedAccount = State(initialValue: account)
    }

    static func launchArguments(_ provider: String, account: String = "default") -> [String] {
        var args = ["model", "--agent", provider, "--sign-in", "--embedded"]
        if AgentAccountProfiles.supports(provider), account != "default", !account.isEmpty {
            args += ["--account", account]
        }
        return args
    }
    static func checkArguments(_ provider: String, account: String = "default") -> [String] {
        var args = ["model", "--agent", provider] + (provider == "antigravity" ? ["--json"] : ["--check-account"])
        if AgentAccountProfiles.supports(provider), account != "default", !account.isEmpty {
            args += ["--account", account]
        }
        return args
    }
    static func instructions(_ provider: String) -> String {
        if provider == "antigravity" {
            return "Complete Google sign-in in your browser. When the terminal asks for an authorization code, click inside that prompt, paste the code, then press Enter. On the consent screen, leave the optional data-sharing box clear to opt out or press Space to toggle it. Then use Down Arrow or Tab to highlight “Select & Continue” and press Enter. Use the same waiting sign-in flow. If it ended, start a new sign-in and use its new code."
        }
        return "Complete sign-in using the browser and the instructions in the terminal below. If a code is shown, follow the provider’s instructions for where to enter it."
    }
    static func connectionFailure(_ diagnostic: String) -> String {
        let detail = diagnostic.trimmingCharacters(in: .whitespacesAndNewlines)
        return detail.isEmpty ? "Could not confirm sign-in. Complete it in the terminal below and try again." : String(detail.prefix(2000))
    }
    static func accountSummary(_ text: String) -> String? {
        struct Report: Decodable { let logged_in: Bool; let method: String?; let plan: String? }
        guard let report = try? JSONDecoder().decode(Report.self, from: Data(text.utf8)), report.logged_in else { return nil }
        return (["Signed in"] + [report.method, report.plan].compactMap { $0 }.filter { !$0.isEmpty }).joined(separator: " · ")
    }
    static func decodeCatalog(_ text: String) -> String? {
        struct Report: Decodable { let catalog_text: String }
        return (try? JSONDecoder().decode(Report.self, from: Data(text.utf8)))?.catalog_text
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text("\(ChatAgentPrefs.label(provider)) account & sign-in").font(.headline)
                Spacer()
                Button("Done") { dismiss() }
            }
            Text(Self.instructions(provider))
            Text(provider == "gemini"
                 ? "Gemini owns sign-in inside this isolated terminal. The CLI does not expose a noninteractive account-status command. Codes never belong in the chat composer."
                 : "After signing in, check the connection to fetch model information. This terminal stays available if you close and reopen the dialog. Codes never belong in the chat composer.")
                .font(.caption).foregroundStyle(.secondary)
            if AgentAccountProfiles.supports(provider) {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Account profiles").font(.headline)
                    HStack {
                        ForEach(accounts) { profile in
                            Button(profile.name) { selectAccount(profile.name) }
                                .buttonStyle(.bordered)
                                .tint(profile.name == selectedAccount ? .accentColor : .secondary)
                        }
                    }
                    HStack {
                        TextField("New account name", text: $newAccount)
                            .textFieldStyle(.roundedBorder)
                        Button("Add") { Task { await addAccount() } }
                            .disabled(newAccount.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        if selectedAccount != "default" {
                            Button("Forget \(selectedAccount)", role: .destructive) {
                                Task { await removeAccount() }
                            }
                        }
                    }
                    Text("Selected: \(selectedAccount). Authentication, sessions, settings, and provider metadata stay isolated. Forgetting a profile preserves its vendor-owned directory.")
                        .font(.caption).foregroundStyle(.secondary)
                    if !accountError.isEmpty { Text(accountError).font(.caption).foregroundStyle(.red) }
                }
            }
            HStack {
                Button(terminalID == nil ? "Start sign-in" : "Start new sign-in") { launch() }
                if provider != "gemini" {
                    Button("Check connection & refresh models") { Task { await check() } }
                }
                if busy { ProgressView().controlSize(.small) }
            }.disabled(busy || commandemPath == nil)
            if let terminalID {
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
            if !status.isEmpty { Text(status).font(.caption).textSelection(.enabled) }
            if !catalog.isEmpty {
                Text(provider == "codex" ? "Cached Codex models" : (provider == "claude" ? "Chat model choices" : "Available models")).font(.headline)
                ScrollView { Text(catalog).font(.system(.caption, design: .monospaced)).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading) }
                    .frame(maxHeight: 230) // bounded-scroller: a provider model catalog is tens of short IDs (one Text, no rows); cheapest display-bounded content
                Text("Use a listed model ID in the chat model picker, or keep the provider default.").font(.caption).foregroundStyle(.secondary)
            }
            if connected, let model {
                if provider == "codex" {
                    CodexQuotaIndicator(commandemPath: commandemPath, inputTokens: 0,
                                        outputTokens: 0, tokensReported: false,
                                        account: selectedAccount)
                } else if provider == "claude", selectedAccount == "default" {
                    Button("View Claude usage…") { showUsage = true }
                        .sheet(isPresented: $showUsage) { UsageView(model: model) }
                } else if provider == "claude" {
                    Text("Claude quota percentages are unavailable per named profile; live limit status appears after that profile runs a turn.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
        }.padding(20).frame(width: terminalID == nil ? 560 : (provider == "antigravity" ? 900 : 760))
        .onAppear { terminalID = TerminalRegistry.shared.selectedSession(for: terminalKey) }
        .task {
            guard AgentAccountProfiles.supports(provider) else { return }
            await AgentAccountProfiles.refresh(provider, commandemPath: commandemPath)
            accounts = AgentAccountProfiles.accounts(for: provider)
        }
    }

    private func launch() {
        guard let commandemPath else { return }
        connected = false
        catalog = ""
        // This registry key is separate from project terminals and chat PTYs.
        if let terminalID { TerminalRegistry.shared.close(project: terminalKey, session: terminalID) }
        terminalID = TerminalRegistry.shared.newSession(for: terminalKey, workingDir: "",
            executable: commandemPath, arguments: Self.launchArguments(provider, account: selectedAccount))
        status = "Follow the native sign-in instructions below and in your browser."
    }
    private func check() async {
        busy = true; defer { busy = false }
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                 Self.checkArguments(provider, account: selectedAccount))
        connected = false
        catalog = ""
        guard result.ok else {
            status = Self.connectionFailure(result.combined)
            return
        }
        if provider == "antigravity" {
            guard let text = Self.decodeCatalog(result.output), !text.isEmpty else {
                status = "Antigravity did not return a model catalog."; return
            }
            catalog = text
            status = "Connected. Antigravity returned the account’s model catalog."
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
                catalog = ChatModelPrefs.all.map { ChatModelPrefs.label($0) }.joined(separator: "\n")
            }
        }
        connected = true
    }

    private func selectAccount(_ name: String) {
        guard name != selectedAccount else { return }
        if let terminalID { TerminalRegistry.shared.close(project: terminalKey, session: terminalID) }
        terminalID = nil
        selectedAccount = name
        connected = false
        catalog = ""
        status = "Selected \(name). Sign in or check its connection."
        accountError = ""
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
        accountError = await AgentAccountProfiles.remove(old, provider: provider,
                                                          commandemPath: commandemPath) ?? ""
        guard accountError.isEmpty else { return }
        accounts = AgentAccountProfiles.accounts(for: provider)
        selectAccount("default")
    }
}
