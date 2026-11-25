import SwiftUI

struct TerminalCommandChoice: Decodable {
    let name: String
    let command: String
    let source: String
}

/// Fetches only on opening. Actual terminal input comes from an owner click
/// and uses the CLI's latest prompt/policy judgement for the exact holder.
struct TerminalCommandsMenu: View {
    let project: String
    let tab: String
    let commandemPath: String
    let insert: (String, Bool) -> Bool
    @State private var showing = false
    @State private var commands: [TerminalCommandChoice] = []
    @State private var status = ""
    @State private var lastCommand: String?
    @State private var name = ""
    @State private var preview: String?
    @State private var busy = false

    private struct Catalog: Decodable { let terminal_commands: [TerminalCommandChoice] }
    private struct Last: Decodable { let terminal_command: String }
    private struct Checked: Decodable {
        struct Verdict: Decodable { let action: String; let normalized: String }
        let terminal_check: Verdict
    }

    var body: some View {
        Button("Commands", systemImage: "list.bullet") { showing.toggle() }
            .controlSize(.small)
            .popover(isPresented: $showing) {
                VStack(alignment: .leading, spacing: 10) {
                    TerminalCommandsList(commands: commands, selected: use)
                    if !status.isEmpty { Text(status).font(.caption).foregroundStyle(.secondary) }
                    if let lastCommand {
                        Text(lastCommand).font(.system(.caption, design: .monospaced)).textSelection(.enabled)
                        TextField("Command name", text: $name).disabled(preview != nil)
                        if let preview {
                            Text(preview).font(.system(.caption, design: .monospaced)).textSelection(.enabled)
                            Button("Write to commandem.toml") { Task { await save(lastCommand, toProject: true, apply: true) } }
                        } else {
                            HStack {
                                Button("Save personally") { Task { await save(lastCommand, toProject: false) } }
                                Button("Save to Project…") { Task { await save(lastCommand, toProject: true) } }
                            }
                        }
                        Button("Cancel") { self.lastCommand = nil; preview = nil }
                    } else {
                        Button("Save Last Command…") { Task { await fetchLast() } }
                    }
                }
                .disabled(busy)
                .padding(12).frame(width: 360)
                .task { status = ""; lastCommand = nil; preview = nil; await load() }
            }
    }

    private func invoke(_ args: [String]) async -> CommandemExec.Result {
        await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 6)
    }

    @MainActor private func load() async {
        let result = await invoke(["terminal", "commands", project, "--json"])
        if result.ok, let catalog = try? JSONDecoder().decode(Catalog.self, from: Data(result.output.utf8)) {
            commands = catalog.terminal_commands
        } else { status = "Saved commands unavailable." }
    }

    private func use(_ item: TerminalCommandChoice) {
        Task { @MainActor in
            guard !busy else { return }
            busy = true; defer { busy = false }
            let result = await invoke(["terminal", "check", project, "--tab", tab, "--source", item.source, "--json", "--", item.command])
            guard showing, result.ok, let checked = try? JSONDecoder().decode(Checked.self, from: Data(result.output.utf8)),
                  ["run", "paste"].contains(checked.terminal_check.action),
                  !checked.terminal_check.normalized.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) })
            else { status = "This command cannot be inserted in the current tab."; return }
            guard insert(checked.terminal_check.normalized, item.source == "saved" && checked.terminal_check.action == "run")
            else { status = "The selected terminal changed."; return }
            showing = false
            if item.source == "saved" { _ = await invoke(["terminal", "commands", project, "--mark-used", item.name]) }
        }
    }

    @MainActor private func fetchLast() async {
        guard PrivacyModePrefs.effective(project: project) == .standard else {
            status = "Terminal commands cannot be saved in this privacy mode."
            return
        }
        busy = true; defer { busy = false }
        let result = await invoke(["terminal", "commands", project, "--last-command", "--tab", tab, "--json"])
        guard result.ok, let last = try? JSONDecoder().decode(Last.self, from: Data(result.output.utf8)) else {
            status = String(result.combined.prefix(240)); return
        }
        lastCommand = last.terminal_command
        name = ""
    }

    @MainActor private func save(_ command: String, toProject: Bool, apply: Bool = false) async {
        guard PrivacyModePrefs.effective(project: project) == .standard else {
            status = "Terminal commands cannot be saved in this privacy mode."; return
        }
        let savedName = name
        var args = ["terminal", "commands", project, "--add", savedName]
        if toProject { args.append("--to-project") }
        if apply { args.append("--apply") }
        busy = true; defer { busy = false }
        let result = await invoke(args + ["--", command])
        guard result.ok else { status = String(result.combined.prefix(240)); return }
        if toProject && !apply { preview = result.output; return }
        lastCommand = nil; preview = nil
        status = toProject ? "Added to commandem.toml. Review the uncommitted change." : "Saved."
        await load()
    }
}

struct TerminalCommandsList: View {
    let commands: [TerminalCommandChoice]
    let selected: (TerminalCommandChoice) -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 8) {
                rows("Saved", source: "saved")
                rows("From this repo", source: "repo")
            }.frame(maxWidth: .infinity, alignment: .leading)
        }.frame(height: 260)
    }

    @ViewBuilder private func rows(_ title: String, source: String) -> some View {
        Text(title).font(.headline)
        let items = commands.filter { $0.source == source }
        if items.isEmpty { Text("No commands").font(.caption).foregroundStyle(.secondary) }
        ForEach(Array(items.enumerated()), id: \.offset) { _, item in
            Button { selected(item) } label: {
                VStack(alignment: .leading) {
                    HStack {
                        Text(item.name)
                        if source == "repo" { Text("repo").font(.caption2).foregroundStyle(.secondary) }
                    }
                    Text(item.command).font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary)
                }.frame(maxWidth: .infinity, alignment: .leading)
            }.buttonStyle(.plain)
        }
    }
}
