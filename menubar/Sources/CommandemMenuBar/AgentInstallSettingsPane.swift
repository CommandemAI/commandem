import SwiftUI

/// Settings > Agents > "Agent setup": one row per catalog agent. Short and
/// shallow by design (nine flat rows), rows are Equatable value structs so a
/// poll or a notice on one row does not re-render the others, and every
/// subprocess call runs in a Task owned by AgentInstallModel.
struct AgentInstallSettingsSection: View {
    let commandemPath: String?
    @State private var wizard: AgentInstallModel

    init(commandemPath: String?) {
        self.commandemPath = commandemPath
        _wizard = State(initialValue: AgentInstallModel(commandemPath: commandemPath))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                Text("Which coding agents are installed, signed in and how far Commandem supports each. Installing shows the exact command and source first and asks you to confirm.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer()
                if wizard.loading { ProgressView().controlSize(.small) }
                Button { Task { await wizard.refresh() } } label: { Image(systemName: "arrow.clockwise") }
                    .buttonStyle(.borderless).help("Re-check every agent")
                    .accessibilityLabel("Re-check every agent")
            }
            if let err = wizard.lastError {
                Text(err).font(.caption).foregroundStyle(StatusPalette.bad)
            }
            VStack(alignment: .leading, spacing: 0) {
                ForEach(wizard.rows) { row in
                    AgentInstallRow(row: row, busy: wizard.busy.contains(row.id), notice: wizard.notices[row.id],
                                    nodeInstaller: wizard.nodeInstallers[row.id],
                                    install: { Task { await wizard.requestInstall(row.id) } },
                                    signIn: { Task { await wizard.signIn(row.id) } },
                                    recheck: { Task { await wizard.recheck(row.id) } })
                        .equatable()
                    if row.id != wizard.rows.last?.id { Divider() }
                }
            }
        }
        .task { await wizard.refresh() }
        .sheet(item: $wizard.plan) { plan in
            AgentInstallPlanSheet(plan: plan, confirming: wizard.confirming,
                                  cancel: { wizard.cancelPlan() },
                                  confirm: { Task { await wizard.confirmInstall() } })
        }
    }
}

struct AgentInstallRow: View, Equatable {
    let row: AgentInstallWire.Row
    let busy: Bool
    let notice: String?
    var nodeInstaller: URL? = nil
    let install: () -> Void
    let signIn: () -> Void
    let recheck: () -> Void

    // Closures are excluded on purpose (render doctrine).
    static func == (a: Self, b: Self) -> Bool {
        a.row == b.row && a.busy == b.busy && a.notice == b.notice && a.nodeInstaller == b.nodeInstaller
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 6) {
                Image(systemName: row.installed ? "checkmark.circle.fill" : "circle.dashed")
                    .font(.caption).foregroundStyle(row.installed ? StatusPalette.good : .secondary)
                    .accessibilityHidden(true)
                Text(row.label).font(.callout)
                Text(Self.supportLabel(row.support)).font(.caption2).foregroundStyle(.secondary)
                Spacer()
                if busy { ProgressView().controlSize(.small) }
                if !row.installed { installControl }
                if row.installed, row.signInCommand != nil {
                    Button(row.id == "goose" ? "Configure..." : "Sign in", action: signIn).disabled(busy)
                }
                Button("Re-check", action: recheck).disabled(busy)
            }
            Text(row.supportNote).font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true).padding(.leading, 20)
            Text(Self.statusLine(row)).font(.caption2).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true).padding(.leading, 20)
            if let notice {
                Text(notice).font(.caption2).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true).padding(.leading, 20)
            }
            if let nodeInstaller {
                LinkOpenWebLink(url: nodeInstaller) { Text("Download Node.js").font(.caption) }
                    .buttonStyle(.link).padding(.leading, 20)
            }
        }
        .padding(.vertical, Space.xs)
        .accessibilityElement(children: .contain)
    }

    @ViewBuilder private var installControl: some View {
        if row.installMethod == "manual" {
            if let s = row.docsURL, let url = URL(string: s) {
                LinkOpenWebLink(url: url) { Text("Install guide") }.buttonStyle(.link)
            }
        } else {
            Button("Install...", action: install).disabled(busy)
        }
    }

    static func supportLabel(_ support: String) -> String {
        switch support {
        case "full": return "full support"
        case "experimental": return "experimental"
        case "open-only": return "open only"
        case "not-supported": return "not supported"
        default: return support
        }
    }

    static func statusLine(_ r: AgentInstallWire.Row) -> String {
        guard r.installed else { return "Not installed." }
        var parts = ["Installed" + (r.version.map { " " + $0 } ?? "")]
        if !r.onPath { parts.append("not on PATH (Commandem finds it itself)") }
        switch r.accountState {
        case "ok", "configured": parts.append("signed in")
        case "credential_cache_present": parts.append("sign-in cache present")
        case "unknown": parts.append("sign-in unknown")
        case "unverified": parts.append("sign-in not verified (no status command)")
        case "not_applicable": break
        default: parts.append("account: " + r.accountState)
        }
        return parts.joined(separator: ", ") + "."
    }
}

/// The confirm sheet. Shows the plan the CLI produced; nothing has run yet.
struct AgentInstallPlanSheet: View {
    let plan: AgentInstallPlan
    let confirming: Bool
    let cancel: () -> Void
    let confirm: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("Install \(plan.label)").font(.headline)
            Text("Nothing has been installed yet. Review exactly what will run.")
                .font(.caption).foregroundStyle(.secondary)
            field("Method", plan.install.method)
            field("Source", plan.install.source)
            if let v = plan.install.version { field("Version", v) }
            if let note = plan.install.publisherNote {
                field("Publisher", note, tint: plan.publisherWarning ? StatusPalette.bad : nil)
            }
            if let sha = plan.install.sha256 {
                field("Downloaded installer", "\((plan.install.sizeBytes ?? 0)) bytes, sha256 \(sha)")
            }
            field("Command", plan.commandLine.isEmpty ? "(none)" : plan.commandLine, mono: true)
            if let p = plan.install.pathNote { field("Location", p) }
            if let rb = plan.install.rollback, !rb.isEmpty { field("To undo", rb.joined(separator: " "), mono: true) }
            HStack {
                Spacer()
                if confirming { ProgressView().controlSize(.small) }
                Button("Cancel", action: cancel).keyboardShortcut(.cancelAction).disabled(confirming)
                Button("Install", action: confirm).keyboardShortcut(.defaultAction)
                    .buttonStyle(.borderedProminent).disabled(confirming)
            }
        }
        .padding(Space.lg)
        .frame(width: 520)
    }

    private func field(_ name: String, _ value: String, mono: Bool = false, tint: Color? = nil) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(name).font(.caption2).foregroundStyle(.secondary)
            Text(value).font(mono ? .system(.caption, design: .monospaced) : .caption)
                .foregroundStyle(tint ?? .primary)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}
