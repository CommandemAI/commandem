import AppKit
import SwiftUI

// "Install command-line tool": links the app's embedded CLI onto PATH, like an
// editor's "Install 'code' command in PATH". The shell owns no logic: every
// decision (target directory, conflicts, PATH shadowing) is made by
// `commandem setup cli`, which this file runs off the main thread. Never asks
// for administrator rights; the Go side only writes a directory the user owns.

struct CLIInstallState: Decodable, Equatable {
    var state: String          // installed | shadowed | not_installed
    var path: String?
    var shadow: String?
    var detail: String?
    var on_path: Bool?
    /// Decided in Go (`setup cli --status`): not_bundled | older_build | missing, else empty.
    var drift: String?
    var advice: String?

    static let unknown = CLIInstallState(state: "unknown", path: nil, shadow: nil,
                                         detail: "Checking...", on_path: nil)

    /// One line for the Settings row. No em-dashes.
    var summary: String {
        switch state {
        case "installed": return "Installed at \(path ?? "")"
        case "shadowed": return "Shadowed by another commandem at \(shadow ?? "")"
        case "not_installed": return "Not installed"
        default: return detail ?? "Checking..."
        }
    }
    var isInstalled: Bool { state == "installed" || state == "shadowed" }
    /// The commandem on PATH is not this app's, or is another build.
    var hasDrift: Bool { !(drift ?? "").isEmpty && !(advice ?? "").isEmpty }
}

@MainActor
final class CLIInstaller: ObservableObject {
    static let shared = CLIInstaller()
    @Published var state: CLIInstallState = .unknown
    @Published var busy = false
    @Published var message: String?

    /// The CLI inside this app bundle, or nil for a developer build.
    static var bundledCLI: String? {
        let p = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/commandem").path
        return FileManager.default.isExecutableFile(atPath: p) ? p : nil
    }

    private struct Envelope: Decodable { var cli: Payload }
    private struct Payload: Decodable {
        var state: String?
        var path: String?
        var shadow: String?
        var detail: String?
        var on_path: Bool?
        var drift: String?
        var advice: String?
        var action: String?
        var shell_line: String?
        var removed: Bool?
        var target: String?
    }

    private func run(_ args: [String]) async -> (Payload?, String) {
        guard let cli = Self.bundledCLI else {
            return (nil, "Available in the packaged app.")
        }
        let r = await CommandemExec.capture(commandemPath: cli, ["setup", "cli"] + args + ["--json"],
                                            timeout: 15)
        if r.ok, let d = r.output.data(using: .utf8),
           let env = try? JSONDecoder().decode(Envelope.self, from: d) {
            return (env.cli, "")
        }
        let err = r.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
        return (nil, err.isEmpty ? "Could not run the command-line check." : err)
    }

    func refresh() async {
        let (p, err) = await run(["--status"])
        if let p, let s = p.state {
            state = CLIInstallState(state: s, path: p.path, shadow: p.shadow,
                                    detail: p.detail, on_path: p.on_path,
                                    drift: p.drift, advice: p.advice)
        } else {
            state = CLIInstallState(state: "unavailable", path: nil, shadow: nil,
                                    detail: err, on_path: nil)
        }
    }

    func install() async {
        guard !busy else { return }
        busy = true; defer { busy = false }
        let (plan, perr) = await run(["--install", "--plan"])
        guard let plan, let link = plan.path else { message = perr; present(perr, title: "Cannot install"); return }
        let a = NSAlert()
        a.messageText = "Install command-line tool?"
        var info = "This links \(link) to the copy inside this app. No administrator rights are needed."
        if plan.on_path == false, let line = plan.shell_line, !line.isEmpty {
            info += "\n\nThat folder is not on your PATH. Add this line to ~/.zshrc:\n\(line)"
        }
        a.informativeText = info
        a.addButton(withTitle: "Install")
        a.addButton(withTitle: "Cancel")
        guard a.runModal() == .alertFirstButtonReturn else { return }
        let (done, err) = await run(["--install"])
        if let done, let p = done.path {
            message = "Installed at \(p)"
        } else {
            message = err
            present(err, title: "Could not install")
        }
        await refresh()
    }

    func uninstall() async {
        guard !busy else { return }
        busy = true; defer { busy = false }
        let (done, err) = await run(["--uninstall"])
        message = done != nil ? "Removed." : err
        if done == nil { present(err, title: "Could not uninstall") }
        await refresh()
    }

    private func present(_ text: String, title: String) {
        let a = NSAlert()
        a.messageText = title
        a.informativeText = text
        a.runModal()
    }
}

/// App-menu items. Read cached state only; the check runs once off the main thread.
struct CLIInstallMenuItems: View {
    @ObservedObject private var installer = CLIInstaller.shared

    var body: some View {
        Button("Install Command-Line Tool…") { Task { await installer.install() } }
            .disabled(installer.busy || CLIInstaller.bundledCLI == nil)
        Button("Uninstall Command-Line Tool") { Task { await installer.uninstall() } }
            .disabled(installer.busy || !installer.state.isInstalled)
            .task { await installer.refresh() }
    }
}

/// Settings row: current state plus the same two actions.
struct CLIInstallSettingsSection: View {
    @ObservedObject private var installer = CLIInstaller.shared
    var fixture: CLIInstallState?

    private var shown: CLIInstallState { fixture ?? installer.state }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: 6) {
                Image(systemName: shown.state == "installed" ? "checkmark.circle.fill"
                      : shown.state == "shadowed" ? "exclamationmark.triangle.fill" : "circle")
                    .foregroundStyle(shown.state == "installed" ? StatusPalette.good
                                     : shown.state == "shadowed" ? StatusPalette.warn : Color.secondary)
                    .accessibilityHidden(true)
                Text(shown.summary).font(.callout)
                    .textSelection(.enabled)
                Spacer()
                if shown.isInstalled {
                    Button("Uninstall") { Task { await installer.uninstall() } }
                        .disabled(installer.busy)
                } else {
                    Button("Install…") { Task { await installer.install() } }
                        .disabled(installer.busy || (fixture == nil && CLIInstaller.bundledCLI == nil))
                }
            }
            Text("Puts a `commandem` command on your PATH so Terminal can run it. It is a link to the copy inside this app, in a folder you own.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if shown.hasDrift, let advice = shown.advice {
                Label(advice, systemImage: "exclamationmark.triangle.fill")
                    .font(.caption).foregroundStyle(StatusPalette.warn)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if shown.state == "shadowed" {
                Text("Another commandem comes first on your PATH, so Terminal runs that one instead.")
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
        .task { if fixture == nil { await installer.refresh() } }
    }
}

/// First-run step: offers the same install flow as Settings. No logic here;
/// `commandem setup cli` decides everything. Hidden once installed, or when
/// this build carries no CLI (developer build).
struct FirstRunCLIInstallRow: View {
    @ObservedObject private var installer = CLIInstaller.shared
    var fixture: CLIInstallState?

    private var shown: CLIInstallState { fixture ?? installer.state }
    static func isOffered(state: CLIInstallState, hasBundledCLI: Bool) -> Bool {
        hasBundledCLI && (!state.isInstalled || state.hasDrift)
    }

    var body: some View {
        if Self.isOffered(state: shown, hasBundledCLI: fixture != nil || CLIInstaller.bundledCLI != nil) {
            VStack(alignment: .leading, spacing: Space.xs) {
                HStack(spacing: Space.sm) {
                    Image(systemName: "terminal").foregroundStyle(.secondary).accessibilityHidden(true)
                    Text("Install command-line tool").font(.callout)
                    Text("Recommended").font(.caption).foregroundStyle(.secondary)
                    Spacer()
                    Button("Install…") { Task { await installer.install() } }
                        .buttonStyle(.bordered)
                        .disabled(installer.busy || fixture != nil)
                }
                Text(shown.advice ?? "Lets Terminal run `commandem`. No administrator rights needed.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .task { if fixture == nil { await installer.refresh() } }
        }
    }
}

#if DEBUG
extension Snapshot {
    /// Synthetic states only; nothing runs the CLI or touches PATH.
    static func renderCLIInstallSamples(into dir: String) {
        let cases: [(String, CLIInstallState)] = [
            ("installed", .init(state: "installed", path: "/opt/homebrew/bin/commandem")),
            ("not-installed", .init(state: "not_installed")),
            ("shadowed", .init(state: "shadowed", path: "/Users/me/.local/bin/commandem",
                               shadow: "/Users/me/go/bin/commandem")),
            ("older-build", .init(state: "installed", path: "/Users/me/.local/bin/commandem",
                                  drift: "older_build",
                                  advice: "The commandem on PATH is build v1.2.0-3, not v1.2.0-9.")),
        ]
        for (name, value) in cases {
            for dark in [false, true] {
                shot("cli-install-\(name)-\(dark ? "dark" : "light")", into: dir,
                     size: CGSize(width: 560, height: 150)) {
                    Form {
                        Section("Command-line tool") { CLIInstallSettingsSection(fixture: value) }
                    }
                    .formStyle(.grouped)
                    .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }
}
#endif
