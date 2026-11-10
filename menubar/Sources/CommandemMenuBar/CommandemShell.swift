import Foundation
import SwiftUI

// CommandemShell feeds the desktop window's Shell tab: each command
// the user types is run as a one-shot `/bin/zsh -i -c "<cmd>"` in
// the project's working_dir, with stdout + stderr captured and
// appended to a scrolling buffer. This is NOT a full PTY -- it
// won't run vim or interactive prompts -- but it covers the 90%
// case of "run a git/make/test command in this project's dir
// without leaving the window."
//
// Two design calls worth flagging:
//
//   - One-shot per command (no persistent shell process). The
//     simpler model: each `run` is a fresh process. cd into a
//     subdir between commands does NOT persist; the user gets a
//     consistent "working dir = project root" surface. A real PTY
//     would gain cd-persistence + vim-style interactives, at the
//     cost of significant complexity (forkpty + escape sequence
//     handling) -- a future build, not v1.
//
//   - `zsh -i` for the env. Login + interactive flags pull in
//     /etc/zshenv + the user's .zshrc, so $PATH and shell aliases
//     match what `Terminal.app` would do. Without -i the agent
//     would see a minimal GUI PATH and "command not found" on most
//     dev tools.
@MainActor
final class CommandemShell: ObservableObject {
    struct Line: Identifiable {
        enum Kind { case command, stdout, status }
        let id = UUID()
        let kind: Kind
        let text: String
    }

    @Published var lines: [Line] = []
    @Published var running: Bool = false

    // History of executed commands, navigable in the input field via
    // Up/Down arrows. Persisted per-project in UserDefaults so recall
    // survives app relaunches. Capped at 500 entries.
    @Published var history: [String] = []

    private var current: Process?
    private var readTask: Task<Void, Never>?
    private let historyKey: String
    private let interactiveShell: Bool
    private static let historyCapacity = 500

    init(project: String, interactiveShell: Bool = true) {
        historyKey = "commandem.shellHistory.\(project)"
        self.interactiveShell = interactiveShell
        let saved = UserDefaults.standard.stringArray(forKey: historyKey) ?? []
        history = Array(saved.suffix(Self.historyCapacity))
    }

    private func saveHistory() {
        let capped = Array(history.suffix(Self.historyCapacity))
        UserDefaults.standard.set(capped, forKey: historyKey)
    }

    func clearHistory() {
        history.removeAll()
        UserDefaults.standard.removeObject(forKey: historyKey)
    }

    func run(cmd: String, in workingDir: String) {
        if SeededDemoWorkspace.active {
            lines.append(Line(kind: .status, text: "Demo workspace: shell execution is disabled. Use the local planning, Files and Git views."))
            return
        }
        let trimmed = cmd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !running else { return }

        lines.append(Line(kind: .command, text: "$ " + trimmed))
        history.append(trimmed)
        if history.count > Self.historyCapacity {
            history.removeFirst(history.count - Self.historyCapacity)
        }
        saveHistory()
        running = true

        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/zsh")
        // -i (interactive) sources the user's .zshrc so $PATH /
        // aliases match Terminal.app behavior. -c runs the literal
        // command and exits. Together they give "Terminal.app
        // semantics, one command at a time".
        p.arguments = interactiveShell ? ["-i", "-c", trimmed] : ["-c", trimmed]
        if !workingDir.isEmpty {
            p.currentDirectoryURL = URL(fileURLWithPath: workingDir)
        }
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = pipe

        do {
            try p.run()
        } catch {
            lines.append(Line(kind: .status,
                              text: "spawn failed: \(error.localizedDescription)"))
            running = false
            return
        }
        current = p

        readTask = Task.detached { [weak self] in
            let handle = pipe.fileHandleForReading
            var buffer = Data()
            while !Task.isCancelled {
                let chunk = handle.availableData
                if chunk.isEmpty { break }
                buffer.append(chunk)
                // Cursor + one compaction per chunk (NOT removeSubrange per line,
                // which is an O(remaining) memmove per line -- quadratic; it pinned
                // a core grinding chat-resume replays. See CommandemChat's reader.)
                var cursor = buffer.startIndex
                while let nl = buffer[cursor...].firstIndex(of: 0x0A) {
                    let s = String(data: Data(buffer[cursor..<nl]), encoding: .utf8) ?? ""
                    cursor = buffer.index(after: nl)
                    await MainActor.run { [weak self] in
                        self?.lines.append(Line(kind: .stdout, text: s))
                        self?.boundLines()
                    }
                }
                if cursor > buffer.startIndex { buffer = Data(buffer[cursor...]) }
            }
            p.waitUntilExit()
            let code = p.terminationStatus
            await MainActor.run { [weak self] in
                if code != 0 {
                    self?.lines.append(Line(
                        kind: .status, text: "[exit \(code)]"))
                }
                self?.running = false
                self?.current = nil
                self?.boundLines()
            }
        }
    }

    func cancel() {
        readTask?.cancel()
        readTask = nil
        current?.terminate()
        current = nil
        running = false
    }

    func clear() {
        lines.removeAll()
    }

    private func boundLines() {
        // A chatty command (`yes`, `npm install`) is unbounded; keep
        // a generous cap so a single big command doesn't blow memory.
        if lines.count > 8000 {
            lines.removeFirst(lines.count - 8000)
        }
    }
}

struct ShellPaneView: View {
    let project: String
    let workingDir: String
    let model: CommandemModel
    @StateObject private var shell: CommandemShell

    @State private var input: String = ""
    @State private var historyIdx: Int = -1

    init(project: String, workingDir: String, model: CommandemModel) {
        self.project = project
        self.workingDir = workingDir
        self.model = model
        _shell = StateObject(wrappedValue: CommandemShell(project: project))
    }

        final class ScrollThrottleBox { var last = Date.distantPast }
    static let scrollThrottle = ScrollThrottleBox()

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: Space.sm) {
                Image(systemName: "folder")
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                Text(workingDir.isEmpty ? "(no working dir)" : workingDir)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .accessibilityLabel("Working directory: \(workingDir.isEmpty ? "none" : workingDir)")
                Spacer()
                if shell.running {
                    Button("Stop") { shell.cancel() }
                        .buttonStyle(.borderless)
                        .foregroundStyle(.red)
                        .accessibilityLabel("Stop running command")
                }
                Button { copyOutput() } label: {
                    Image(systemName: "doc.on.doc")
                }
                .buttonStyle(.borderless)
                .accessibilityLabel("Copy output to clipboard")
                .help("Copy output to clipboard")
                .disabled(shell.lines.isEmpty)
                Menu {
                    Button("Clear Output") { shell.clear() }
                    Button("Clear History") { shell.clearHistory(); historyIdx = -1 }
                } label: {
                    Text("Clear")
                }
                .buttonStyle(.borderless)
                .menuStyle(.borderlessButton)
                .fixedSize()
            }
            .padding(.horizontal)
            .padding(.top, Space.sm)

            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(shell.lines) { line in
                            Text(line.text.isEmpty ? " " : line.text)
                                .font(.system(.body, design: .monospaced))
                                .foregroundStyle(color(for: line.kind))
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .textSelection(.enabled)
                                .accessibilityLabel(lineAccessibilityLabel(line))
                                .id(line.id)
                        }
                    }
                    .padding(.horizontal)
                }
                .onChange(of: shell.lines.count) { _ in
                    // Auto-scroll to the latest line as commands run.
                    // Audit #11: throttled -- per-append scrollTo forced a
                    // full 8000-row lazy materialization per output line.
                    let now = Date()
                    guard now.timeIntervalSince(Self.scrollThrottle.last) >= 0.15 else { return }
                    Self.scrollThrottle.last = now
                    if let last = shell.lines.last?.id {
                        withAnimation(nil) { proxy.scrollTo(last, anchor: .bottom) }
                    }
                }
            }

            Divider()

            HStack(spacing: 6) {
                Text("$")
                    .font(.system(.body, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                ShellInputField(text: $input,
                                disabled: shell.running,
                                onSubmit: run,
                                onUp: historyBack,
                                onDown: historyForward)
                    .font(.system(.body, design: .monospaced))
                    .accessibilityLabel("Shell command input")
                if shell.running {
                    ProgressView().controlSize(.small)
                        .accessibilityLabel("Command running")
                } else {
                    Button("Run", action: run)
                        .buttonStyle(.borderedProminent)
                        .disabled(input.trimmingCharacters(in: .whitespaces).isEmpty)
                        .keyboardShortcut(.return, modifiers: [])
                }
            }
            .padding([.horizontal, .bottom], 8)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    private func run() {
        let cmd = input
        input = ""
        historyIdx = -1
        shell.run(cmd: cmd, in: workingDir)
    }

    // History navigation via Up/Down on the input field. SwiftUI's
    // .onKeyPress(.upArrow) is macOS 14+ and the package still targets
    // 13, so the input is an NSViewRepresentable wrapping an NSTextField
    // subclass that overrides keyDown -- works back to macOS 10.13.

    private func historyBack() {
        guard !shell.history.isEmpty else { return }
        if historyIdx == -1 {
            historyIdx = shell.history.count - 1
        } else if historyIdx > 0 {
            historyIdx -= 1
        }
        input = shell.history[historyIdx]
    }

    private func historyForward() {
        guard historyIdx >= 0 else { return }
        if historyIdx < shell.history.count - 1 {
            historyIdx += 1
            input = shell.history[historyIdx]
        } else {
            historyIdx = -1
            input = ""
        }
    }

    private func copyOutput() {
        let text = shell.lines.map(\.text).joined(separator: "\n")
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }

    private func lineAccessibilityLabel(_ line: CommandemShell.Line) -> String {
        switch line.kind {
        case .command: return "Command: \(line.text)"
        case .stdout: return "Output: \(line.text)"
        case .status: return "Status: \(line.text)"
        }
    }

    private func color(for kind: CommandemShell.Line.Kind) -> Color {
        switch kind {
        case .command: return .blue
        case .stdout: return .primary
        case .status: return .orange
        }
    }
}

// ShellInputField wraps an NSTextField subclass so the shell pane can
// intercept Up/Down for history navigation on macOS 13 (SwiftUI's
// .onKeyPress is macOS 14+). Keeps Enter routed to onSubmit so the
// existing run-on-Enter UX is preserved.
private struct ShellInputField: NSViewRepresentable {
    @Binding var text: String
    var disabled: Bool
    var onSubmit: () -> Void
    var onUp: () -> Void
    var onDown: () -> Void

    func makeNSView(context: Context) -> NSTextField {
        let tf = ArrowHookField()
        tf.isBordered = false
        tf.drawsBackground = false
        tf.bezelStyle = .roundedBezel
        tf.focusRingType = .none
        tf.placeholderString = "command"
        tf.delegate = context.coordinator
        tf.onUp = onUp
        tf.onDown = onDown
        tf.onSubmit = onSubmit
        return tf
    }

    func updateNSView(_ tf: NSTextField, context: Context) {
        // External text changes (history restoration, run() clear) push
        // into the field; avoid spurious re-issue when the user is the
        // one typing.
        if tf.stringValue != text { tf.stringValue = text }
        tf.isEnabled = !disabled
        if let hooked = tf as? ArrowHookField {
            hooked.onUp = onUp
            hooked.onDown = onDown
            hooked.onSubmit = onSubmit
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    final class Coordinator: NSObject, NSTextFieldDelegate {
        var parent: ShellInputField
        init(_ p: ShellInputField) { parent = p }
        func controlTextDidChange(_ obj: Notification) {
            if let tf = obj.object as? NSTextField {
                parent.text = tf.stringValue
            }
        }
    }
}

// ArrowHookField is an NSTextField that routes Up/Down keyDown events
// to closures instead of letting them bubble. Other keys pass through
// to default field editing.
private final class ArrowHookField: NSTextField {
    var onUp: (() -> Void)?
    var onDown: (() -> Void)?
    var onSubmit: (() -> Void)?

    override func keyDown(with event: NSEvent) {
        switch event.keyCode {
        case 126:  // Up arrow
            onUp?()
            return
        case 125:  // Down arrow
            onDown?()
            return
        case 36, 76:  // Return, numpad Enter
            onSubmit?()
            return
        default:
            super.keyDown(with: event)
        }
    }
}
