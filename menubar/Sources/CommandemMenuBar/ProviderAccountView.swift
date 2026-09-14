import SwiftUI

/// Credentials and authorization codes stay in the native interactive process.
/// Commandem only opens that process and reads the subsequent model catalog.
struct ProviderAccountView: View {
    var provider: String = "antigravity"
    var model: CommandemModel? = nil
    let commandemPath: String?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var colorScheme
    @State private var busy = false
    @State private var status = ""
    @State private var catalog = ""
    @State private var connected = false
    @State private var showUsage = false
    @State private var terminalID: Int?
    private var terminalKey: String { "commandem-account:" + provider }

    static func launchArguments(_ provider: String) -> [String] { ["model", "--agent", provider, "--sign-in", "--embedded"] }
    static func checkArguments(_ provider: String) -> [String] {
        ["model", "--agent", provider] + (provider == "antigravity" ? ["--json"] : ["--check-account"])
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
            Text("After signing in, check the connection to fetch model information. This terminal stays available if you close and reopen the dialog. Codes never belong in the chat composer.")
                .font(.caption).foregroundStyle(.secondary)
            HStack {
                Button(terminalID == nil ? "Start sign-in" : "Start new sign-in") { launch() }
                Button("Check connection & refresh models") { Task { await check() } }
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
                    CodexQuotaIndicator(commandemPath: commandemPath, inputTokens: 0, outputTokens: 0, tokensReported: false)
                } else if provider == "claude" {
                    Button("View Claude usage…") { showUsage = true }
                        .sheet(isPresented: $showUsage) { UsageView(model: model) }
                }
            }
        }.padding(20).frame(width: terminalID == nil ? 560 : (provider == "antigravity" ? 900 : 760))
        .onAppear { terminalID = TerminalRegistry.shared.selectedSession(for: terminalKey) }
    }

    private func launch() {
        guard let commandemPath else { return }
        connected = false
        catalog = ""
        // This registry key is separate from project terminals and chat PTYs.
        if let terminalID { TerminalRegistry.shared.close(project: terminalKey, session: terminalID) }
        terminalID = TerminalRegistry.shared.newSession(for: terminalKey, workingDir: "",
            executable: commandemPath, arguments: Self.launchArguments(provider))
        status = "Follow the native sign-in instructions below and in your browser."
    }
    private func check() async {
        busy = true; defer { busy = false }
        let result = await CommandemExec.capture(commandemPath: commandemPath, Self.checkArguments(provider))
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
                await ChatProviderModels.refreshCodex(commandemPath: commandemPath, force: true)
                catalog = ChatProviderModels.codexModels.joined(separator: "\n")
                if catalog.isEmpty { status += ". Model catalog unavailable; open Codex once to fetch it." }
            } else {
                catalog = ChatModelPrefs.all.map { ChatModelPrefs.label($0) }.joined(separator: "\n")
            }
        }
        connected = true
    }
}
