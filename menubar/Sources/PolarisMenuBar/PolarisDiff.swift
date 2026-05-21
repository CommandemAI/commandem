import Foundation
import SwiftUI

// PolarisDiff feeds the desktop window's Diff tab: runs `git diff`
// (and optionally `git diff --staged`) in the project's working_dir
// and renders the unified diff with the standard +/-/context coloring.
// One of three new panes (Diff / Shell / split-view) that absorb more
// of the per-project surface the desktop window previously bounced to
// VS Code for; this one is the smallest -- read-only, one git command,
// no PTY.
//
// Pure transport-shaped wrapper around git: the heavy lifting is in
// `git diff` itself; this class just owns the loading state, mode
// toggles (worktree / staged / both), and a recent-untracked-files
// listing the worktree-diff would otherwise miss.
@MainActor
final class PolarisDiff: ObservableObject {
    enum Mode: String, CaseIterable {
        case worktree = "Worktree", staged = "Staged", both = "Both"
    }

    @Published var output: String = ""
    @Published var untracked: [String] = []
    @Published var loading: Bool = false
    @Published var lastError: String?
    @Published var mode: Mode = .worktree {
        didSet {
            // Mode change is a refresh trigger; the view also calls
            // refresh explicitly on appear / project change, but
            // setting mode shouldn't require the view to know that.
            if mode != oldValue, let dir = lastDir {
                Task { await refresh(workingDir: dir) }
            }
        }
    }

    private var lastDir: String?

    func refresh(workingDir: String) async {
        lastDir = workingDir
        guard !workingDir.isEmpty else {
            output = "(no working directory)"
            untracked = []
            return
        }
        loading = true
        lastError = nil

        var combined = ""
        switch mode {
        case .worktree:
            combined = await runDiff(workingDir: workingDir, staged: false)
        case .staged:
            combined = await runDiff(workingDir: workingDir, staged: true)
        case .both:
            let staged = await runDiff(workingDir: workingDir, staged: true)
            let worktree = await runDiff(workingDir: workingDir, staged: false)
            if !staged.isEmpty {
                combined += "==== STAGED ====\n" + staged
            }
            if !worktree.isEmpty {
                if !combined.isEmpty { combined += "\n" }
                combined += "==== UNSTAGED ====\n" + worktree
            }
        }
        output = combined

        // Untracked files would never show in a diff (git diff only
        // sees tracked content). Surface them so the user has the
        // full picture of "what's not in HEAD yet". On a non-git
        // workingDir, ls-files fails (exit 128) with a "not a git
        // repository" message on stderr; check ok before consuming
        // output or that error text would become a fake untracked
        // file in the listing.
        let utr = await PolarisExec.captureRaw(
            binary: "/usr/bin/git",
            args: ["ls-files", "--others", "--exclude-standard"],
            cwd: workingDir)
        if utr.ok {
            untracked = utr.output
                .split(separator: "\n", omittingEmptySubsequences: true)
                .map(String.init)
        } else {
            untracked = []
        }

        loading = false
    }

    private func runDiff(workingDir: String, staged: Bool) async -> String {
        var args = ["diff", "--no-color"]
        if staged { args.append("--staged") }
        let r = await PolarisExec.captureRaw(
            binary: "/usr/bin/git", args: args, cwd: workingDir)
        if !r.ok && r.exitCode != 0 && r.output.isEmpty {
            lastError = "git diff exited \(r.exitCode)"
        }
        return r.output
    }
}

// DiffPaneView renders the unified diff with the standard colors so
// the user can see what's about to commit without opening VS Code.
// Pure renderer; the PolarisDiff class owns the I/O.
struct DiffPaneView: View {
    let project: String
    let workingDir: String
    @ObservedObject var model: PolarisModel
    @StateObject private var diff = PolarisDiff()
    // Filesystem watcher: any change under the project's working_dir
    // (debounced 400ms to coalesce atomic-save flurries) triggers an
    // auto-refresh so the Diff tab tracks edits live -- the "is this
    // ready to commit?" surface only works if it reflects reality.
    @State private var watcher: FSEventsWatcher?

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Picker("", selection: $diff.mode) {
                    ForEach(PolarisDiff.Mode.allCases, id: \.self) {
                        Text($0.rawValue).tag($0)
                    }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(maxWidth: 280)

                Spacer()

                if diff.loading {
                    ProgressView().controlSize(.small)
                }
                Button {
                    Task { await diff.refresh(workingDir: workingDir) }
                } label: {
                    Image(systemName: "arrow.clockwise")
                }
                .buttonStyle(.borderless)
                .help("Refresh")
                .keyboardShortcut("r", modifiers: .command)
            }
            .padding(.horizontal)
            .padding(.top, 8)

            if let err = diff.lastError {
                Text(err)
                    .font(.caption)
                    .foregroundStyle(.red)
                    .padding(.horizontal)
            }

            ScrollView {
                if diff.output.isEmpty && diff.untracked.isEmpty {
                    VStack(spacing: 6) {
                        Image(systemName: "checkmark.circle")
                            .font(.title)
                            .foregroundStyle(.green)
                        Text("Clean")
                            .font(.headline)
                        Text("No changes vs HEAD in this mode.")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    .frame(maxWidth: .infinity, minHeight: 120)
                    .padding()
                } else {
                    VStack(alignment: .leading, spacing: 0) {
                        if !diff.output.isEmpty {
                            DiffText(raw: diff.output)
                                .padding(.horizontal)
                        }
                        if !diff.untracked.isEmpty {
                            Divider().padding(.vertical, 6)
                            VStack(alignment: .leading, spacing: 2) {
                                Text("Untracked (\(diff.untracked.count))")
                                    .font(.caption).bold()
                                    .foregroundStyle(.secondary)
                                ForEach(diff.untracked, id: \.self) { f in
                                    Text(f)
                                        .font(.system(.body, design: .monospaced))
                                        .foregroundStyle(.green)
                                        .textSelection(.enabled)
                                }
                            }
                            .padding(.horizontal)
                            .padding(.bottom, 8)
                        }
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .task(id: project) { await diff.refresh(workingDir: workingDir) }
        .onAppear {
            // Stop any prior watcher (project switch) then start a new
            // one for the current working_dir. Refresh on every
            // debounced change. .git/ is hidden in macOS by default
            // and FSEvents flags include kFSEventStreamCreateFlagIgnoreSelf,
            // but a heavy `git gc` could still trigger events -- the
            // refresh is itself cheap (`git diff` is fast).
            watcher?.stop()
            let w = FSEventsWatcher(paths: [workingDir]) {
                Task { await diff.refresh(workingDir: workingDir) }
            }
            w.start()
            watcher = w
        }
        .onDisappear {
            watcher?.stop()
            watcher = nil
        }
    }
}

// DiffText renders a unified diff line-by-line with the conventional
// red/green/gray coloring. SwiftUI's Text doesn't easily wrap colored
// runs across newlines, so each line is its own Text in a VStack --
// trivial for any diff that fits in memory (which any code diff
// does; this isn't a 10M-line file viewer).
private struct DiffText: View {
    let raw: String
    var body: some View {
        let lines = raw.split(separator: "\n", omittingEmptySubsequences: false)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                let s = String(line)
                Text(s.isEmpty ? " " : s)
                    .font(.system(.body, design: .monospaced))
                    .foregroundStyle(color(for: s))
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .textSelection(.enabled)
            }
        }
    }

    private func color(for line: String) -> Color {
        // Header markers (---, +++, ====, diff --git, @@) read as
        // structure, not addition/deletion. Match them before the
        // single-char prefix so they don't get colored green/red.
        if line.hasPrefix("diff --git") || line.hasPrefix("@@") ||
           line.hasPrefix("====") || line.hasPrefix("index ") {
            return .blue
        }
        if line.hasPrefix("---") || line.hasPrefix("+++") {
            return .secondary
        }
        if line.hasPrefix("+") { return .green }
        if line.hasPrefix("-") { return .red }
        return .primary
    }
}
