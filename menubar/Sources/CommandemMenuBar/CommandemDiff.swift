import AppKit
import Foundation
import SwiftUI

// CommandemDiff feeds the desktop window's Diff tab: runs `git diff`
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
final class CommandemDiff: ObservableObject {
    enum Mode: String, CaseIterable {
        case worktree = "Worktree", staged = "Staged", both = "Both", lastTurn = "Last turn"
        /// Hunks of these modes can be staged or discarded. A last-turn diff is
        /// history (it spans commits), so it is read-only here.
        var allowsHunkActions: Bool { self == .worktree || self == .staged }
        /// Modes whose new side is the worktree file, so a line number from the
        /// diff names the same line in the file a comment is anchored against.
        var allowsLineComments: Bool { self == .worktree || self == .lastTurn }
    }

    enum DisplayMode: String, CaseIterable {
        case unified = "Unified", split = "Split"
    }

    @Published var output: String = ""
    // rawOutput is the UNREDACTED diff, kept only for building per-hunk patches
    // (a patch must match the real file bytes; the redacted `output` would fail
    // `git apply`). Never displayed.
    @Published var rawOutput: String = ""
    // Read provenance for the exact displayed/raw observation. A picker
    // transition cannot relabel old Worktree bytes as a Staged patch.
    @Published private(set) var loadedMode: Mode?
    @Published var untracked: [String] = []
    @Published var loading: Bool = false
    @Published var lastError: String?

    // Error strings render as ONE caption Text in the pane. The third `make
    // soak` run (2026-08-09) caught "git diff failed: <combined>" embedding
    // an entire PARTIAL DIFF -- a repo with an unreadable file (iCloud-evicted
    // Scene.tsx, read timeout) emits 3k+ diff lines on stdout before dying,
    // and the error branch then TYPESET all of it: 1574 samples in CTLine
    // creation, glyph storage in large-huge mallocs, a 5.5s HANG. An error
    // detail is for reading, not archiving: cap what reaches the Text.
    static let errorDetailCap = 600
    static func errorSummary(_ raw: String) -> String {
        let t = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard t.count > errorDetailCap else { return t }
        return String(t.prefix(errorDetailCap)) + "\u{2026} (+\(t.count - errorDetailCap) more chars)"
    }
    // The soak seam (COMMANDEM_SOAK_DIFF_DISPLAY=split): displayMode is not
    // persisted, so split mode is otherwise unreachable by a harness -- and
    // an unreachable mode is an ungated one (the recurring lesson).
    @Published var displayMode: DisplayMode =
        ProcessInfo.processInfo.commandemEnv("SOAK_DIFF_DISPLAY") == "split" ? .split : .unified
    @Published var mode: Mode = .worktree {
        didSet {
            // Mode change is a refresh trigger; the view also calls
            // refresh explicitly on appear / project change, but
            // setting mode shouldn't require the view to know that.
            if mode != oldValue, let dir = lastDir {
                Task { await refresh(workingDir: dir, commandemPath: lastCommandemPath) }
            }
        }
    }

    private var lastDir: String?
    private var lastCommandemPath: String?
    /// When the chat's most recent turn began (set by the pane from the chat).
    /// The "Last turn" scope diffs the worktree against the commit that was
    /// HEAD at that moment (see `lastTurnBase`).
    var turnStartProvider: (() -> Date?)?
#if DEBUG
    /// Per-instance, explicit fixture seam. Never installed by production callers.
    struct OwnerTestObservation {
        let mode: Mode
        let loadedMode: Mode?
        let loading: Bool
        let display: String
        let raw: String
        let untracked: [String]
    }
    @MainActor final class OwnerTestHarness {
        struct Operation {
            enum Kind: Equatable { case apply, discard }
            let kind: Kind
            let hunk: Hunk
            let reverse: Bool?
            let workingDir: String
            let commandemPath: String?
        }
        private(set) var operations: [Operation] = []
        fileprivate func record(_ operation: Operation) { operations.append(operation) }
    }
    private var ownerTestHarness: OwnerTestHarness?
    fileprivate var isOwnerTestHermetic: Bool {
        ownerTestHarness != nil && lastDir == nil && lastCommandemPath == nil
    }
    @discardableResult
    func installOwnerTestHarness(_ harness: OwnerTestHarness, observation: OwnerTestObservation) -> Bool {
        guard ownerTestHarness == nil, lastDir == nil, lastCommandemPath == nil,
              loadedMode == nil, output.isEmpty, rawOutput.isEmpty, untracked.isEmpty,
              !loading else { return false }
        ownerTestHarness = harness
        return replaceOwnerTestObservation(observation)
    }
    @discardableResult
    func replaceOwnerTestObservation(_ observation: OwnerTestObservation) -> Bool {
        guard ownerTestHarness != nil, lastDir == nil, lastCommandemPath == nil else { return false }
        // lastDir remains nil, so the unchanged mode observer cannot refresh.
        mode = observation.mode
        loadedMode = observation.loadedMode
        loading = observation.loading
        output = observation.display
        rawOutput = observation.raw
        untracked = observation.untracked
        lastError = nil
        return true
    }
#endif

    // FSEvents-refresh throttle. A busy working dir (an agent writing files, a
    // build) fires FSEvents continuously; without a floor the diff re-ran
    // `git diff` + `git ls-files` every ~3s forever (the measured churn). This
    // coalesces bursts to at most one refresh per minRefreshInterval, always
    // running a TRAILING refresh so the final state still lands. Explicit
    // refreshes (project open, mode change, the refresh button) bypass it.
    private var lastRefreshAt: Date = .distantPast
    private var coalesceTask: Task<Void, Never>?
    private let minRefreshInterval: TimeInterval = 4.0

    func refreshFromWatcher(workingDir: String, commandemPath: String?) {
        coalesceTask?.cancel()
        let elapsed = Date().timeIntervalSince(lastRefreshAt)
        if elapsed >= minRefreshInterval {
            coalesceTask = Task { [weak self] in
                await self?.refresh(workingDir: workingDir, commandemPath: commandemPath)
            }
        } else {
            let wait = minRefreshInterval - elapsed
            coalesceTask = Task { [weak self] in
                try? await Task.sleep(nanoseconds: UInt64(wait * 1_000_000_000))
                if Task.isCancelled { return }
                await self?.refresh(workingDir: workingDir, commandemPath: commandemPath)
            }
        }
    }

    func refresh(workingDir: String, commandemPath: String? = nil) async {
        let requestedMode = mode
        lastRefreshAt = Date()
        lastDir = workingDir
        if let commandemPath { lastCommandemPath = commandemPath }
        guard !workingDir.isEmpty else {
            loadedMode = nil
            output = "(no working directory)"
            untracked = []
            return
        }
        loading = true
        lastError = nil

        var combined = ""
        switch requestedMode {
        case .worktree:
            combined = await runDiff(workingDir: workingDir, staged: false)
        case .staged:
            combined = await runDiff(workingDir: workingDir, staged: true)
        case .lastTurn:
            combined = await runLastTurnDiff(workingDir: workingDir)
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
        // Keep the raw diff for per-hunk patch construction (before masking).
        rawOutput = combined
        // Mask likely secrets (an added .env line, a pasted key) before the
        // diff is shown. Done IN-PROCESS (SecretRedact, a byte-identical Swift
        // port of the Go internal/secrets rules) instead of shelling `commandem
        // redact` -- the perf trace showed that fork+exec firing every few
        // seconds on the FSEvents-driven refresh. Zero subprocess now.
        if !combined.isEmpty {
            combined = SecretRedact.apply(combined)
        }
        output = combined
        loadedMode = requestedMode

        // Untracked files would never show in a diff (git diff only
        // sees tracked content). Surface them so the user has the
        // full picture of "what's not in HEAD yet". On a non-git
        // workingDir the status read fails; a fixed diagnostic prevents a
        // failed/malformed observation from being presented as Clean. V2's
        // record prefix also protects leading filename/status whitespace
        // from the generic capture's trim. Stderr is never parsed as a path.
        let utr = await CommandemExec.captureRaw(
            binary: "/usr/bin/git",
            args: ["--no-optional-locks", "status", "--porcelain=v2", "--untracked-files=all", "-z"],
            cwd: workingDir)
        if utr.ok, let files = DiffPaneFind.statusFiles(utr.output) {
            untracked = files.filter { $0.status == "?" }.map(\.path)
        } else {
            untracked = []
            lastError = lastError ?? "Couldn't read changed file paths from Git status."
        }

        loading = false
    }

    @Published var changedFiles: [DiffFile] = []
    @Published var fileListError: String?
    @Published var fileListLoading = false

    struct DiffFile: Identifiable, Hashable {
        let id: String
        let path: String
        let staged: Bool
        let status: String
    }

    func loadFileList(workingDir: String) async {
        fileListLoading = true
        defer { fileListLoading = false }
        let r = await CommandemExec.captureRaw(
            binary: "/usr/bin/git",
            args: ["--no-optional-locks", "status", "--porcelain=v2", "--untracked-files=normal", "-z"],
            cwd: workingDir, timeout: 30)
        guard r.ok, let files = DiffPaneFind.statusFiles(r.output) else {
            let detail = r.combined.isEmpty ? "Git status failed or returned invalid paths." : String(r.combined.prefix(300))
            let error = "Couldn't read changed file paths: " + detail
            if fileListError != error { fileListError = error }
            if lastError != error { lastError = error }
            return // Retain the last successful list, with an explicit warning.
        }
        if let previous = fileListError, lastError == previous { lastError = nil }
        if fileListError != nil { fileListError = nil }
        if changedFiles != files { changedFiles = files }
    }

    // runGit runs a staging command and surfaces failures. Previously
    // the four staging methods discarded the result (`let _ = ...`), so a
    // failed `git add`/`restore`/`reset` (lock held, permissions, merge
    // state) silently refreshed to stale state and the user thought it
    // worked. We set lastError AFTER the refresh because refresh() resets
    // lastError, so the staging failure must have the last word.
    private func runGit(_ args: [String], action: String, workingDir: String) async {
        let r = await CommandemExec.captureRaw(
            binary: "/usr/bin/git", args: args, cwd: workingDir)
        await refresh(workingDir: workingDir)
        await loadFileList(workingDir: workingDir)
        if !r.ok {
            let detail = r.combined.isEmpty ? "exit \(r.exitCode)" : Self.errorSummary(r.combined)
            lastError = "git \(action) failed: \(detail)"
        }
    }

    // A single hunk of a single file, carrying enough header to be a valid
    // standalone patch (git accepts a subset of a file's hunks).
    struct Hunk: Identifiable {
        let id = UUID()
        let filePath: String   // display path (b-side)
        let fileHeader: String // "diff --git ...\n...\n+++ b/..."
        let header: String     // "@@ -a,b +c,d @@ ..."
        let body: String       // the +/-/context lines (no trailing newline)
        // patch reassembles a minimal, apply-able patch for just this hunk.
        var patch: String { fileHeader + "\n" + header + "\n" + body + "\n" }
        // A compact one-line summary for the stage button row.
        var summary: String {
            let adds = body.split(separator: "\n").filter { $0.hasPrefix("+") }.count
            let dels = body.split(separator: "\n").filter { $0.hasPrefix("-") }.count
            return "+\(adds) -\(dels)"
        }
    }

    // parseHunks splits a unified diff into per-file, per-hunk patches. Pass
    // rawOutput to build apply-able patches (matches the real bytes) or the
    // redacted `output` to render (secrets hidden) -- redaction preserves line
    // and hunk structure, so the two parse to index-aligned lists. Only
    // meaningful for a single-mode diff; "both" interleaves markers.
    func parseHunks(from source: String) -> [Hunk] {
        guard mode != .both else { return [] }
        let lines = source.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
        var hunks: [Hunk] = []
        var fileHeader: [String] = []
        var filePath = ""
        var curHeader = ""
        var curBody: [String] = []

        func flush() {
            if !curHeader.isEmpty {
                hunks.append(Hunk(filePath: filePath,
                                  fileHeader: fileHeader.joined(separator: "\n"),
                                  header: curHeader,
                                  body: curBody.joined(separator: "\n")))
            }
            curHeader = ""; curBody = []
        }

        for line in lines {
            if line.hasPrefix("diff --git") {
                flush()
                fileHeader = [line]
                filePath = GitDiffPath.headerPath(line) ?? ""
            } else if line.hasPrefix("@@") {
                flush()
                curHeader = line
            } else if curHeader.isEmpty {
                // Still in the file header (---, +++, index, mode lines).
                if !fileHeader.isEmpty {
                    fileHeader.append(line)
                    if line.hasPrefix("+++ "), let path = GitDiffPath.metadataPath(line) { filePath = path }
                    else if line.hasPrefix("--- "), filePath.isEmpty, let path = GitDiffPath.metadataPath(line) { filePath = path }
                }
            } else {
                curBody.append(line)
            }
        }
        flush()
        return hunks
    }

    // applyHunk stages (or, reverse=true, unstages) a single hunk by piping its
    // patch to `git apply --cached [--reverse] --recount`. --recount tolerates
    // line-number drift from other already-applied hunks. Refreshes after.
    func applyHunk(_ hunk: Hunk, reverse: Bool, workingDir: String, commandemPath: String?) async {
#if DEBUG
        if let ownerTestHarness {
            ownerTestHarness.record(.init(kind: .apply, hunk: hunk, reverse: reverse,
                workingDir: workingDir, commandemPath: commandemPath))
            return
        }
#endif
        // --recount tolerates line-number drift from sibling hunks already
        // applied. NOT --unidiff-zero: these are normal context diffs, and
        // that flag disables context matching (verified: plain --recount
        // stages exactly one hunk and leaves the rest).
        var args = ["-C", workingDir, "apply", "--cached", "--recount"]
        if reverse { args.append("--reverse") }
        let r = await CommandemExec.captureRaw(binary: "/usr/bin/git", args: args, cwd: workingDir,
                                             stdin: hunk.patch)
        await refresh(workingDir: workingDir, commandemPath: commandemPath)
        await loadFileList(workingDir: workingDir)
        if !r.ok {
            lastError = "git apply (\(reverse ? "unstage" : "stage") hunk) failed: "
                + (r.combined.isEmpty ? "exit \(r.exitCode)" : Self.errorSummary(r.combined))
        }
    }

    func stageFile(_ path: String, workingDir: String) async {
        await runGit(["add", "--", path], action: "stage", workingDir: workingDir)
    }

    func unstageFile(_ path: String, workingDir: String) async {
        await runGit(["restore", "--staged", "--", path], action: "unstage", workingDir: workingDir)
    }

    func stageAll(workingDir: String) async {
        await runGit(["add", "-A"], action: "stage all", workingDir: workingDir)
    }

    // commit runs `git commit -m` on the staged changes (the review loop's last
    // step -- no need to drop to the terminal). No-op on an empty message.
    func commit(message: String, workingDir: String) async {
        let m = message.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !m.isEmpty else { return }
        await runGit(["commit", "-m", m], action: "commit", workingDir: workingDir)
    }

    // discardHunk reverse-applies a hunk to the WORKTREE (no --cached), throwing
    // the change away. Destructive -- the caller confirms first.
    func discardHunk(_ hunk: Hunk, workingDir: String, commandemPath: String?) async {
#if DEBUG
        if let ownerTestHarness {
            ownerTestHarness.record(.init(kind: .discard, hunk: hunk, reverse: nil,
                workingDir: workingDir, commandemPath: commandemPath))
            return
        }
#endif
        let r = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["-C", workingDir, "apply", "--reverse", "--recount"],
            cwd: workingDir, stdin: hunk.patch)
        await refresh(workingDir: workingDir, commandemPath: commandemPath)
        await loadFileList(workingDir: workingDir)
        if !r.ok {
            lastError = "discard hunk failed: " + (r.combined.isEmpty ? "exit \(r.exitCode)" : Self.errorSummary(r.combined))
        }
    }

    // draftCommitMessage shells `commandem commit <project>` (local-first LLM) to
    // draft a Conventional Commit message from the staged diff. Returns "" on
    // failure so the caller keeps whatever's typed.
    func draftCommitMessage(commandemPath: String?, project: String) async -> String {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["commit", project])
        return r.ok ? r.output.trimmingCharacters(in: .whitespacesAndNewlines) : ""
    }

    func unstageAll(workingDir: String) async {
        await runGit(["reset", "HEAD"], action: "unstage all", workingDir: workingDir)
    }

    /// "Last turn" scope. Commandem records no per-turn start commit, so the
    /// base comes from git: `commandem review turn-base` returns the newest
    /// commit at or before the turn's start (the Go rule in
    /// internal/diffcomments.TurnBase), and `git diff <base>` shows what the
    /// turn committed plus what is still uncommitted.
    private func runLastTurnDiff(workingDir: String) async -> String {
        guard let start = turnStartProvider?() else {
            lastError = "No chat turn has run in this session yet, so there is no last turn to show."
            return ""
        }
        guard let bin = lastCommandemPath, let project = lastProject else {
            lastError = "Last turn needs the commandem binary, which was not found."
            return ""
        }
        let stamp = ISO8601DateFormatter().string(from: start)
        let base = await CommandemExec.captureRaw(
            binary: bin, args: ["review", "turn-base", project, "--since", stamp, "--json"],
            cwd: nil, timeout: 30)
        guard base.ok, let data = base.output.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let tb = obj["turn_base"] as? [String: Any], let sha = tb["sha"] as? String,
              sha.range(of: "^[0-9a-f]{40}$", options: .regularExpression) != nil else {
            lastError = "Couldn't find where the last turn began: \(Self.errorSummary(base.combined))"
            return ""
        }
        let r = await CommandemExec.captureRaw(
            binary: "/usr/bin/git",
            args: ["--no-optional-locks", "diff", "--no-color", sha],
            cwd: workingDir)
        if !r.ok {
            lastError = "git diff failed: \(r.combined.isEmpty ? "exit \(r.exitCode)" : Self.errorSummary(r.combined))"
            return ""
        }
        return r.output
    }

    var lastProject: String?

    private func runDiff(workingDir: String, staged: Bool) async -> String {
        // Read-only poll: --no-optional-locks keeps git from rewriting the index
        // (index.lock) under the agent's own commits.
        var args = ["--no-optional-locks", "diff", "--no-color"]
        if staged { args.append("--staged") }
        let r = await CommandemExec.captureRaw(
            binary: "/usr/bin/git", args: args, cwd: workingDir)
        if !r.ok {
            // Surface the failure (`fatal: not a git repository`, a spawn
            // failure) as an error and show no diff (matching the runGit
            // sibling). stderr is separated from stdout now, so the error
            // text could never render AS diff content anyway; combined
            // carries the git diagnostic for the message.
            lastError = "git diff failed: \(r.combined.isEmpty ? "exit \(r.exitCode)" : Self.errorSummary(r.combined))"
            return ""
        }
        return r.output
    }
}

// DiffPaneView renders the unified diff with the standard colors so
// the user can see what's about to commit without opening VS Code.
// Pure renderer; the CommandemDiff class owns the I/O.
struct DiffPaneView: View {
    @Environment(\.renderContext) private var renderContext
    let project: String
    let workingDir: String
    let model: CommandemModel
    var findPaneKey: String? = nil
    @State private var showsFind = false
    @State private var findQuery = ""
    @State private var findRequest = 0
    @State private var findMemo = DiffPaneFind.Memo()
    @StateObject private var diff = CommandemDiff()
    @StateObject private var commentStore = DiffLineCommentStore()
    @State private var composing: DiffCommentAnchor?
    // Filesystem watcher: any change under the project's working_dir
    // (debounced 400ms to coalesce atomic-save flurries) triggers an
    // auto-refresh so the Diff tab tracks edits live -- the "is this
    // ready to commit?" surface only works if it reflects reality.
    @State private var watcher: FSEventsWatcher?

    // The change surface LEADS with the review card (phase 167, owner
    // decision); the raw hunk list is one drill-down away. Under the soak the
    // raw composition mounts directly so the diff gate keeps stressing the
    // layout it was built to gate (the harness's explicit choice, like the
    // explicit Diff tab it already sets).
    @State private var showRaw = LiveSoak.enabled
    // The intent-group LENS: which files the raw diff is filtered to, and the
    // intent that asked for it. Empty = no lens (the plain "Show raw diff"
    // path), so both entries into rawDiffBody are the same code path.
    @State private var lensFiles: [String] = []
    @State private var lensIntent = ""

    var body: some View {
        let _ = RenderWatch.tick("DiffPaneView", context: renderContext)
        Group {
            if showRaw {
                rawDiffBody
            } else {
                ChangeReviewCard(project: project, workingDir: workingDir, model: model,
                                 onShowDiff: { intent, files in
                                     lensIntent = intent
                                     lensFiles = files
                                     showRaw = true
                                 })
            }
        }
        .onPaneFind(paneKey: findPaneKey, tab: .diff, perform: showPathFilter)
    }

    /// The start of the newest turn of any chat this project has open, in
    /// this session. nil when no turn has run since launch.
    @MainActor static func lastTurnStart(project: String) -> Date? {
        [false, true].compactMap {
            ChatRegistry.shared.existingChat(for: project, secondary: $0)?.lastTurnStartedAt
        }.max()
    }

    private func showPathFilter() {
        showRaw = true
        showsFind = true
        findRequest &+= 1
    }

    private var diffMenuEntries: [ContextMenuEntry<DiffMenuActionID>] {
        DiffMenuActions.entries(mode: diff.mode, display: diff.displayMode,
                                setMode: { diff.mode = $0 },
                                setDisplay: { diff.displayMode = $0 },
                                filterPaths: showPathFilter,
                                review: { ReviewAction.open(project: project) })
    }

    private func diffMenuItems() -> [DeferredMenu.Item] {
        ContextMenuPresentation.deferredItems(diffMenuEntries)
    }

    private var filtered: DiffPaneFind.Projection {
        findMemo.project(display: diff.output, untracked: diff.untracked,
                             files: diff.changedFiles, query: findQuery, lens: lensFiles)
    }

    /// The diff actually rendered: sliced to the active intent group, or whole.
    /// Computed rather than stored so a live `git diff` refresh (the FSEvents
    /// watcher fires while you read) re-slices instead of showing a stale cut.
    private var lensed: DiffLens.Slice {
        DiffLens.slice(diff.output, toFiles: lensFiles)
    }

    @ViewBuilder private var lensBanner: some View {
        if !lensFiles.isEmpty {
            DiffLensBanner(intent: lensIntent, slice: lensed) {
                lensFiles = []; lensIntent = ""
            }
        }
    }

    private var rawDiffBody: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            lensBanner
            if showsFind {
                PaneFilterBar(placeholder: "Filter changed file paths…", query: $findQuery,
                              request: findRequest) { showsFind = false }
                    .padding(.horizontal)
            }
            if filtered.filtering, filtered.unknownSections > 0 {
                Text("Some loaded diff paths could not be verified and are excluded from this filter.")
                    .font(.caption).foregroundStyle(.secondary).padding(.horizontal)
            }
            HStack {
                Button {
                    showRaw = false
                    lensFiles = []; lensIntent = ""
                    showsFind = false; findQuery = ""
                } label: { Image(systemName: "chevron.left") }
                    .buttonStyle(.borderless)
                    .help("Back to the review card")
                    .accessibilityLabel("Back to change review card")
                Picker("", selection: $diff.mode) {
                    ForEach(CommandemDiff.Mode.allCases, id: \.self) {
                        Text($0.rawValue).tag($0)
                    }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(maxWidth: 280)

                Picker("", selection: $diff.displayMode) {
                    ForEach(CommandemDiff.DisplayMode.allCases, id: \.self) {
                        Text($0.rawValue).tag($0)
                    }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(maxWidth: 160)

                Spacer()

                if diff.loading {
                    ProgressView().controlSize(.small)
                }
                DeferredMenu(symbolName: "ellipsis", accessibilityLabel: "Diff display and path filter actions",
                             contextItems: { diffMenuItems() }, items: { diffMenuItems() })
                    .frame(width: 22, height: 22)
                Button {
                    Task { await diff.refresh(workingDir: workingDir, commandemPath: model.commandemPath) }
                } label: {
                    Image(systemName: "arrow.clockwise")
                }
                .buttonStyle(.borderless)
                .help("Refresh")
                .accessibilityLabel("Refresh diff")
                .keyboardShortcut("r", modifiers: .command)
            }
            .padding(.horizontal)
            .padding(.top, Space.sm)
            .contextMenu { ContextMenuItems(entries: diffMenuEntries) }

            DiffCommentsBar(store: commentStore)
            if !diff.changedFiles.isEmpty {
                DiffStagingBar(diff: diff, workingDir: workingDir, query: findQuery, lens: lensFiles)
                    .padding(.horizontal)
                if diff.changedFiles.contains(where: { $0.staged }) {
                    CommitBar(diff: diff, project: project, workingDir: workingDir,
                              commandemPath: model.commandemPath)
                        .padding(.horizontal)
                }
            }

            // Inline error when a diff is still present (e.g. a failed
            // hunk-stage) -- you want to see both. A load failure (no diff at
            // all) becomes a centered state below instead of red text + a void.
            if let err = diff.lastError, !(diff.output.isEmpty && diff.untracked.isEmpty) {
                // Defense in depth alongside errorSummary: lineLimit bounds
                // what a future uncapped error path could make this typeset.
                Text(err)
                    .font(.caption).foregroundStyle(StatusPalette.bad)
                    .lineLimit(8)
                    .padding(.horizontal)
            }

            if let err = diff.lastError, diff.output.isEmpty, diff.untracked.isEmpty {
                ContentUnavailableCompat(
                    title: "Couldn't load the diff",
                    systemImage: "exclamationmark.triangle",
                    description: err) {
                    Button("Retry") {
                        Task { await diff.refresh(workingDir: workingDir, commandemPath: model.commandemPath) }
                    }
                    .buttonStyle(.borderedProminent)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if diff.lastError == nil && !findQuery.isEmpty && !filtered.hasContent {
                ContentUnavailableView("No changed paths match this filter",
                    systemImage: "magnifyingglass",
                    description: Text("Clear the filter to show the loaded change set."))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if diff.lastError == nil && !lensFiles.isEmpty && !filtered.hasContent {
                // A lens that matched nothing is NOT a clean tree -- the banner
                // above already names the misses; this says so in the body
                // rather than letting the "Clean / checkmark" state lie.
                ContentUnavailableView(
                    "Nothing in this diff for that intent",
                    systemImage: "line.3.horizontal.decrease.circle",
                    description: Text("The group named files that are not in the current diff."))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if diff.lastError == nil && diff.output.isEmpty && diff.untracked.isEmpty {
                VStack(spacing: 6) {
                    Image(systemName: "checkmark.circle")
                        .font(.title)
                        .foregroundStyle(StatusPalette.good)
                        .accessibilityHidden(true)
                    Text("Clean")
                        .font(.headline)
                    Text("No changes vs HEAD in this mode.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, minHeight: 120)
                .padding()
                .accessibilityElement(children: .combine)
                .accessibilityLabel("Working tree is clean. No changes vs HEAD in this mode.")
            } else if diff.displayMode == .split {
                SplitDiffView(raw: filtered.diff, untracked: filtered.untracked)
            } else if diff.mode != .both && !diff.output.isEmpty {
                // Single-mode unified view: render per hunk with an inline
                // Stage/Unstage button (the Cursor accept-hunk affordance).
                HunkStagingView(diff: diff, workingDir: workingDir,
                                commandemPath: model.commandemPath,
                                query: findQuery, lens: lensFiles,
                                comments: commentStore.comments,
                                onComment: { composing = $0 })
            } else if AppKitPane.enabled {
                // SPIKE: the same content (DiffText's colorized attributed
                // string) hosted in an NSScrollView, so NO SwiftUI scroll /
                // stack / height negotiation participates. Covers the branch
                // the gate actually renders -- the census could not
                // distinguish which diff branch mounts, so both are swapped
                // rather than guessing (the knob must move the variable).
                RawDiffScrollView(raw: filtered.diff + "\n" + DiffPaneFind.untrackedDocument(filtered.untracked))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        if !filtered.diff.isEmpty {
                            DiffText(raw: filtered.diff)
                                .padding(.horizontal)
                        }
                        if !filtered.untracked.isEmpty {
                            Divider().padding(.vertical, 6)
                            UntrackedFilesView(files: filtered.untracked)
                                .padding(.horizontal)
                                .padding(.bottom, Space.sm)
                        }
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .task(id: project) {
            diff.lastProject = project
            diff.turnStartProvider = { [project] in Self.lastTurnStart(project: project) }
            commentStore.configure(project: project, commandemPath: model.commandemPath)
            await diff.refresh(workingDir: workingDir, commandemPath: model.commandemPath)
            await diff.loadFileList(workingDir: workingDir)
            await commentStore.reload()
        }
        .sheet(isPresented: Binding(get: { composing != nil }, set: { if !$0 { composing = nil } })) {
            if let anchor = composing {
                DiffCommentComposer(anchor: anchor, onQueue: { text in
                    composing = nil
                    Task { await commentStore.add(file: anchor.file, line: anchor.line, text: text) }
                }, onCancel: { composing = nil })
            }
        }
        .onAppear {
            // Stop any prior watcher (project switch) then start a new
            // one for the current working_dir. Refresh on every
            // debounced change. .git/ is hidden in macOS by default
            // and FSEvents flags include kFSEventStreamCreateFlagIgnoreSelf,
            // but a heavy `git gc` could still trigger events -- the
            // refresh is itself cheap (`git diff` is fast).
            watcher?.stop()
            let w = FSEventsWatcher(paths: [workingDir]) {
                Task { @MainActor in
                    diff.refreshFromWatcher(workingDir: workingDir, commandemPath: model.commandemPath)
                    // The agent just edited files: re-judge pending comments so
                    // a changed anchor shows as outdated.
                    await commentStore.reload()
                }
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

// MARK: - Shared helpers

/// Small reusable block for the untracked-files listing, used by both
/// unified and split views.
private struct UntrackedFilesView: View {
    let files: [String]
    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text("Untracked (\(files.count))")
                .font(.caption).bold()
                .foregroundStyle(.secondary)
            let slice = DisplaySlice.head(files.joined(separator: "\n"))
            if slice.hidden > 0 {
                Text("Untracked path list truncated. Narrow the path filter to see more.")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            Text(String(slice.shown))
                .font(.system(.body, design: .monospaced))
                .foregroundStyle(StatusPalette.good)
                .textSelection(.enabled)
        }
    }
}

// HunkStagingView renders a single-mode diff hunk-by-hunk with an inline
// Stage/Unstage button per hunk (the Cursor accept-hunk affordance). It shows
// the REDACTED hunk (from diff.output) but stages the index-aligned RAW hunk
// (from rawOutput), so secrets stay hidden while the patch still applies.
// internal (was private) so DiffRenderCapTests can pin the global line
// budget -- the render-cap contract is test-guarded like DiffText's.
struct HunkStagingView: View {
    @Environment(\.renderContext) private var renderContext
    @ObservedObject var diff: CommandemDiff
    let workingDir: String
    let commandemPath: String?
    var query = ""
    var lens: [String] = []
    /// Pending line comments to draw inline, and the hover "+" handler. nil
    /// handler = no comment gutter (staged mode, tests, the soak).
    var comments: [DiffLineComment] = []
    var onComment: ((DiffCommentAnchor) -> Void)? = nil
#if DEBUG
    /// Reports the actual pending value only after canonical proposeDiscard admits it.
    var ownerTestPendingObserver: ((CommandemDiff.Hunk, CommandemDiff.Mode) -> Void)? = nil
    @MainActor
    static func ownerTesting(diff: CommandemDiff, workingDir: String, commandemPath: String?,
                             query: String, lens: [String] = [],
                             pendingObserver: @escaping (CommandemDiff.Hunk, CommandemDiff.Mode) -> Void) -> Self? {
        guard diff.isOwnerTestHermetic else { return nil }
        var owner = Self(diff: diff, workingDir: workingDir, commandemPath: commandemPath)
        owner.query = query; owner.lens = lens
        owner.ownerTestPendingObserver = pendingObserver
        return owner
    }
#endif
    @State private var confirmDiscard: PendingDiscard? // immutable pending patch/mode
    // Parsed once per diff change, not per body eval: `diff` is @ObservedObject,
    // so body re-runs on every publish (mode toggle, staging in flight), and
    // re-parsing BOTH hunk lists each time was needless work on a large diff.
    @State private var presentation = Presentation()
    private struct Presentation {
        var identity: DiffPaneFind.PresentationIdentity?
        var selection = DiffPaneFind.HunkSelection(display: [], raw: [], aligned: false)
        var document = DiffPaneFind.HunkDocument(text: NSAttributedString(string: ""), truncated: false, shownHunks: 0)
    }
    private struct PendingDiscard {
        let hunk: CommandemDiff.Hunk
        let mode: CommandemDiff.Mode
    }
    /// Native installation identity, prepared in body, with exact scope bytes.
    private struct HunkContextIdentity: Hashable {
        let model: ObjectIdentifier
        let document: ObjectIdentifier
        let workingDir: [UInt16]
        let commandemPath: [UInt16]?
    }
    private func hunkContextConfiguration(captured: Presentation, ready: Bool)
        -> PaneTextDocument.ContextMenuConfiguration {
        .init(identity: AnyHashable(HunkContextIdentity(model: ObjectIdentifier(diff),
                document: ObjectIdentifier(captured.document.text),
                workingDir: Array(workingDir.utf16), commandemPath: commandemPath.map { Array($0.utf16) })),
              attribute: DiffDoc.hunkContextAttribute) { value in
            guard let target = value as? DiffDoc.HunkContextTarget,
                  target.index >= 0, target.index < captured.document.shownHunks,
                  target.staged == (captured.identity?.mode == .staged),
                  captured.selection.patch(at: target.index) != nil else { return nil }
            // Opening adapts prepared metadata only. The SAME canonical
            // stage callback below still reads live provenance on selection.
            return DiffDoc.hunkContextMenu(target, available: ready) { action in
                switch action {
                case .stage, .unstage: stage(target.index, captured: captured)
                case .discard: proposeDiscard(target.index, captured: captured)
                }
            }
        }
    }
    static let hunkDisplayCap = 60
    // GLOBAL line budget across ALL rendered hunk cards (caught by the
    // second `make soak` run, 2026-08-09): each card holds its own DiffText,
    // so the per-DiffText row cap TIMES the hunk cap still allowed ~24k
    // monospaced Texts in one pass -- independent caps COMPOSE
    // MULTIPLICATIVELY unless one axis is bounded globally. A big diff
    // (soak trigger: a 5k-deletion working tree) saturated it and wedged
    // main for 8.5s at pane mount. 600 total lines matches the unified
    // view's single-pass budget; the banner + `git add -p` stay the
    // full-diff path.
    static let lineBudget = 600
    private var parseKey: DiffPaneFind.PresentationIdentity {
        .init(mode: diff.mode, loadedMode: diff.loadedMode, loading: diff.loading,
              display: diff.output, raw: diff.rawOutput, query: query, lens: lens, untracked: diff.untracked)
    }

    // Pure, unit-pinned (DiffRenderCapTests): how many leading hunks fit the
    // global line budget. Always at least one (a pane that renders NOTHING
    // of a huge diff would read as broken); each hunk's cost is clamped to
    // what DiffText can actually render for it.
    static func budgetedHunkCount(lineCounts: [Int],
                                  budget: Int = lineBudget,
                                  cap: Int = hunkDisplayCap) -> Int {
        var used = 0
        var n = 0
        for c in lineCounts.prefix(cap) {
            let cost = min(max(c, 1), DiffText.maxLines)
            if n > 0, used + cost > budget { break }
            used += cost
            n += 1
        }
        return n
    }

    var body: some View {
        let _ = RenderWatch.tick("HunkStagingView", context: renderContext)
        let captured = presentation
        let ready = captured.identity?.reverse(current: parseKey) != nil
        VStack(alignment: .leading, spacing: Space.xs) {
            if presentation.document.truncated {
                Text("Showing a bounded excerpt of matching hunks and paths. Narrow the path filter for more. Hunk actions apply to the full hunk.")
                    .font(.caption).foregroundStyle(.secondary).padding(.horizontal)
            }
            PaneTextDocument(text: ready ? captured.document.text : NSAttributedString(string:
                "Hunk actions unavailable: waiting for a diff from the selected mode."), identifier: "diff.find.document",
                contextMenuConfiguration: hunkContextConfiguration(captured: captured, ready: ready),
                onLink: { url in
                    guard let hit = DiffDoc.parseLink(url) else { return }
                    if hit.action == "stage" { stage(hit.index, captured: captured) }
                    else if hit.action == "discard" { proposeDiscard(hit.index, captured: captured) }
                },
                onComment: onComment.flatMap { cb in
                    diff.mode.allowsLineComments ? { value in
                        if let anchor = value as? DiffCommentAnchor { cb(anchor) }
                    } : nil
                })
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .task(id: parseKey) { reparse() }
        .onChange(of: comments) { _ in reparse() }
        .confirmationDialog("Discard this hunk?",
                            isPresented: Binding(get: { confirmDiscard != nil },
                                                 set: { if !$0 { confirmDiscard = nil } }),
                            titleVisibility: .visible) {
            Button("Discard hunk", role: .destructive) {
                if let pending = confirmDiscard, !diff.loading,
                   diff.mode == pending.mode, diff.loadedMode == pending.mode {
                    Task { await diff.discardHunk(pending.hunk, workingDir: workingDir, commandemPath: commandemPath) }
                } else {
                    diff.lastError = "Hunk action unavailable: the selected diff mode changed. Review the hunk again."
                }
                confirmDiscard = nil
            }
            Button("Cancel", role: .cancel) { confirmDiscard = nil }
        } message: {
            Text("This reverts the change in your working tree. It can't be undone from here.")
        }
    }

    private func stage(_ index: Int, captured: Presentation) {
        guard diff.mode.allowsHunkActions,
              let reverse = captured.identity?.reverse(current: parseKey),
              let hunk = captured.selection.patch(at: index) else { return }
        Task {
            await diff.applyHunk(hunk, reverse: reverse,
                                workingDir: workingDir, commandemPath: commandemPath)
        }
    }

    private func proposeDiscard(_ index: Int, captured: Presentation) {
        guard diff.mode.allowsHunkActions,
              let reverse = captured.identity?.reverse(current: parseKey), !reverse,
              let hunk = captured.selection.patch(at: index), let identity = captured.identity else { return }
        confirmDiscard = PendingDiscard(hunk: hunk, mode: identity.mode)
#if DEBUG
        if let pending = confirmDiscard { ownerTestPendingObserver?(pending.hunk, pending.mode) }
#endif
    }

    private func reparse() {
        let identity = parseKey
        let selection = DiffPaneFind.select(display: diff.parseHunks(from: diff.output),
                                             raw: diff.parseHunks(from: diff.rawOutput),
                                             query: query, lens: lens)
        let untracked = diff.untracked.filter { DiffPaneFind.includes(path: $0, query: query, lens: lens) }
        let metadata = DiffPaneFind.nonHunkMetadata(display: diff.output, query: query, lens: lens)
        let document = DiffPaneFind.document(selection: selection, staged: identity.mode == .staged,
                                             untracked: untracked, metadata: metadata,
                                             actionable: identity.mode.allowsHunkActions,
                                             commentable: onComment != nil && identity.mode.allowsLineComments,
                                             comments: comments)
        presentation = Presentation(identity: identity, selection: selection, document: document)
    }

}

// MARK: - Staging controls

// CommitBar closes the review loop in-app: a message field + AI-draft + Commit,
// shown once something is staged. No more dropping to the terminal to `git
// commit` after reviewing + staging hunks.
private struct CommitBar: View {
    @ObservedObject var diff: CommandemDiff
    let project: String
    let workingDir: String
    let commandemPath: String?
    @State private var message = ""
    @State private var busy = false

    var body: some View {
        HStack(spacing: Space.sm) {
            TextField("Commit message…", text: $message)
                .textFieldStyle(.roundedBorder)
                .onSubmit { doCommit() }
            Button {
                Task {
                    busy = true
                    let m = await diff.draftCommitMessage(commandemPath: commandemPath, project: project)
                    if !m.isEmpty { message = m }
                    busy = false
                }
            } label: { Image(systemName: "sparkles") }
                .help("Draft a message from the staged diff (local model first)")
                .disabled(busy)
            if busy { ProgressView().controlSize(.small) }
            Button("Commit") { doCommit() }
                .buttonStyle(.borderedProminent)
                .disabled(message.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || busy)
        }
        .font(.caption)
    }

    private func doCommit() {
        let m = message.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !m.isEmpty else { return }
        Task {
            busy = true
            await diff.commit(message: m, workingDir: workingDir)
            if diff.lastError == nil { message = "" }
            busy = false
        }
    }
}

private struct DiffStagingBar: View {
    @ObservedObject var diff: CommandemDiff
    let workingDir: String
    var query = ""
    var lens: [String] = []
    @State private var expanded = false

    private var stagedFiles: [CommandemDiff.DiffFile] {
        diff.changedFiles.filter { $0.staged && DiffPaneFind.includes(path: $0.path, query: query, lens: lens) }
    }
    private var unstagedFiles: [CommandemDiff.DiffFile] {
        diff.changedFiles.filter { !$0.staged && DiffPaneFind.includes(path: $0.path, query: query, lens: lens) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: Space.sm) {
                Button {
                    withAnimation(Motion.animation(.easeInOut(duration: 0.15))) {
                        expanded.toggle()
                    }
                } label: {
                    HStack(spacing: Space.xs) {
                        Image(systemName: expanded ? "chevron.down" : "chevron.right")
                            .font(.caption2)
                            .accessibilityHidden(true)
                        Text("Files (\(stagedFiles.count + unstagedFiles.count) of \(diff.changedFiles.count))")
                            .font(.caption).bold()
                        if !stagedFiles.isEmpty {
                            Text("\(stagedFiles.count) staged")
                                .font(.caption2)
                                .foregroundStyle(StatusPalette.good)
                        }
                    }
                }
                .buttonStyle(.plain)
                .accessibilityLabel(expanded ? "Collapse file list" : "Expand file list")
                .accessibilityHint("\(diff.changedFiles.count) files changed")
                Spacer()
                Button("Stage all") {
                    Task { await diff.stageAll(workingDir: workingDir) }
                }
                .font(.caption)
                .disabled(!diff.changedFiles.contains(where: { !$0.staged }))
                Button("Unstage all") {
                    Task { await diff.unstageAll(workingDir: workingDir) }
                }
                .font(.caption)
                .disabled(!diff.changedFiles.contains(where: \.staged))
            }
            if !query.isEmpty || !lens.isEmpty {
                Text("Stage all and Unstage all affect the full change set.")
                    .font(.caption2).foregroundStyle(.secondary)
            }

            if expanded {
                if !stagedFiles.isEmpty {
                    Text("Staged").font(.caption2).foregroundStyle(StatusPalette.good)
                    ForEach(stagedFiles) { f in
                        fileRow(f, isStaged: true)
                    }
                }
                if !unstagedFiles.isEmpty {
                    Text("Unstaged").font(.caption2).foregroundStyle(StatusPalette.warn)
                        .padding(.top, stagedFiles.isEmpty ? 0 : 4)
                    ForEach(unstagedFiles) { f in
                        fileRow(f, isStaged: false)
                    }
                }
            }
        }
        .padding(Space.sm)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    private func statusDescription(_ s: String) -> String {
        switch s {
        case "M": return "modified"
        case "A": return "added"
        case "D": return "deleted"
        case "R": return "renamed"
        case "?": return "untracked"
        default: return s
        }
    }

    private func fileRow(_ f: CommandemDiff.DiffFile, isStaged: Bool) -> some View {
        HStack(spacing: 6) {
            Text(f.status)
                .font(.system(.caption2, design: .monospaced))
                .foregroundStyle(statusColor(f.status))
                .frame(width: 14)
                .accessibilityLabel(statusDescription(f.status))
            Text(f.path)
                .font(.system(.caption, design: .monospaced))
                .lineLimit(1)
                .truncationMode(.middle)
            Spacer()
            if isStaged {
                Button("Unstage") {
                    Task { await diff.unstageFile(f.path, workingDir: workingDir) }
                }
                .font(.caption2)
                .accessibilityHint("Remove \(f.path) from staging area")
            } else {
                Button("Stage") {
                    Task { await diff.stageFile(f.path, workingDir: workingDir) }
                }
                .font(.caption2)
                .accessibilityHint("Add \(f.path) to staging area")
            }
        }
        .accessibilityElement(children: .combine)
    }

    private func statusColor(_ s: String) -> Color {
        switch s {
        case "M": return StatusPalette.warn
        case "A", "?": return StatusPalette.good
        case "D": return StatusPalette.bad
        case "R": return StatusPalette.info
        default: return .secondary
        }
    }
}

// MARK: - Unified diff view

// DiffText renders a unified diff line-by-line with the conventional
// red/green/gray coloring. SwiftUI's Text doesn't easily wrap colored
// runs across newlines, so each line is its own Text in a VStack --
// trivial for any diff that fits in memory (which any code diff
// does; this isn't a 10M-line file viewer).
// DiffText is the +/-/context-colored unified-diff renderer, shared by the
// Diff tab and the peer-review inbox.
struct DiffText: View {
    @Environment(\.renderContext) private var renderContext
    let raw: String
    // Per-surface display budget for EMBEDDED contexts (a review card, a
    // conflict preview): clamped to maxLines, never above it. The 2026-08-10
    // 5.6s field wedge (hang_2026-08-10T15-53-26Z, pane=detail:Diff) was the
    // branch-review card asking a NESTED ScrollView for its ideal content
    // size: the probe defeated the row list this renderer used to build and
    // re-ran measureEstimates over all 400 rows per proposal pass. Embedded
    // surfaces now render FLAT (no nested scroller) under this tighter budget.
    var lineCap: Int = DiffText.maxLines
    // Colorized ONCE into state (keyed on raw), not per body eval: the split,
    // the per-line cap and the run coloring are all O(diff) work that must
    // never sit on a render path.
    @State private var attributed = AttributedString()
    @State private var shownLines = 0
    @State private var total = 0
    // 400, down from 600, itself down from 4000 (the 2026-07-27T08:32 freeze:
    // a Diff-pane wedge hit the 30s auto-restart bar; back then the rows were
    // a LazyVStack inside a plain VStack inside the ScrollView, which demanded
    // full intrinsic height and defeated the laziness. The row list is gone
    // now (see colorize), but the cap still bounds what ONE Text lays out --
    // the banner + open-in-editor remain the full-diff path).
    static let maxLines = 400
    // A render cap must bound BYTES laid out, not only ROWS -- the
    // FilesPaneView lesson, re-learned here from the first `make soak` run
    // (2026-08-09: two 5.5s HANGs in pane=detail:Diff, sample bottoming in
    // 1377 frames of CoreText typesetting under ~20 nested stack/flex-frame
    // levels). One minified/generated 20k-char line typesets for longer than
    // hundreds of short rows, and the pane's proposal fan-out re-measures it
    // repeatedly per pass. Data is untouched; this is display-only.
    static let maxLineChars = 500
    // The shared budget for EMBEDDED DiffText surfaces (branch-review card,
    // PR-review card, conflict preview): flat rows inside someone else's
    // scroller, so what ONE pass lays out must be a fraction of the pane
    // budget. Pinned by DiffRenderCapTests.
    static let embeddedLineCap = 160
    // Bound the SPLIT itself, not only the rows: displayLines runs on main
    // (.task), and splitting a pathological patch (a vendored-lockfile
    // `git show` measured in MB) builds hundreds of thousands of Substrings
    // before prefix() drops them. 256KB comfortably covers the worst display
    // (maxLines x maxLineChars); the banner still reports the TRUE total via
    // a no-alloc newline scan.
    static let rawSplitCap = 256 * 1024

    // The pure render-cap contract, unit-pinned by DiffRenderCapTests:
    // at most min(cap, maxLines) rows, each at most maxLineChars+1 chars
    // (the ellipsis). `total` is always the true line count of `raw`.
    static func displayLines(_ raw: String, cap: Int = maxLines) -> (lines: [String], total: Int) {
        let cap = min(max(cap, 1), maxLines)
        var head = raw
        var trueTotal: Int? = nil
        if raw.utf8.count > rawSplitCap {
            // Count lines cheaply (byte scan, no allocation), then split only
            // a prefix. On a monster-line patch (minified/vendored rows far
            // over maxLineChars) the byte cap can yield FEWER than `cap` rows
            // -- that is the FilesPane byte-cap doctrine on purpose (display
            // only, the banner stays honest via the true total).
            var n = 1
            for b in raw.utf8 where b == 0x0A { n += 1 }
            trueTotal = n
            let bytes = Array(raw.utf8.prefix(rawSplitCap))
            head = String(decoding: bytes, as: UTF8.self)
        }
        let all = head.split(separator: "\n", omittingEmptySubsequences: false)
        let capped = all.prefix(cap).map { line -> String in
            line.count > maxLineChars ? String(line.prefix(maxLineChars)) + "…" : String(line)
        }
        return (capped, trueTotal ?? all.count)
    }

    // colorize turns the capped lines into ONE attributed string with a
    // foreground run per line -- the structural fix for the recurring
    // detail:Diff wedge, and a correction to three earlier attempts of mine.
    //
    // WHAT THE CAPS COULD NOT REACH. Every prior fix bounded HOW MANY rows a
    // pass lays out (4000 -> 600 -> 400, plus a 600-line global hunk budget),
    // and the pane still wedged: the 2026-08-11 reproduction spends ~1s in ONE
    // layout pass under StackLayout.placeChildren1 -> prioritize ->
    // lengthThatFits -> ScrollView -> LazyStack.measureEstimates ->
    // ForEachList.applyNodes at TWO ForEach levels (hunk cards, then lines
    // inside each card). The cost is not the text; it is that N ROW VIEWS EACH
    // PARTICIPATE IN LAYOUT, and the pane's nested stack chain re-proposes
    // sizes down that whole tree.
    //
    // MEASURED, INCLUDING THE ATTEMPT THAT BACKFIRED. Giving each row
    // `lineLimit(1)` + a fixed height -- the DiffPreview "a fixed answer never
    // needs the child measured" idiom, applied per row -- made it 3x WORSE
    // (main-thread busy 16.7% -> 50.8% under the stress soak, StackLayout
    // samples 21k -> 165k). The reason is worth recording: wrapping had been
    // acting as an accidental throttle. Tall wrapped rows meant few logical
    // rows fit the viewport, so the lazy stack materialized few; short fixed
    // rows fit many more, and per-row layout cost dominates per-row text cost.
    // Cheaper rows, more of them, net loss.
    //
    // So the fix is not a cheaper row -- it is NO ROWS. One Text lays out in a
    // single CoreText pass with no SwiftUI stack, no lazy layout, no per-row
    // frames, and nothing for the proposal fan-out to recurse into. Selection
    // improves as a side effect (you can now drag across lines). This is the
    // FilesPaneView precedent: bound the BYTES one view lays out (there a 48KB
    // slice of a file), not the number of subviews.
    static func colorize(_ lines: [String]) -> (text: AttributedString, shown: Int) {
        var out = AttributedString()
        var budget = displayByteBudget
        var shown = 0
        for line in lines {
            if budget <= 0 { break }
            let text = line.isEmpty ? " " : line
            budget -= text.utf8.count + 1
            var run = AttributedString(text + "\n")
            run.foregroundColor = diffLineColor(for: text)
            out += run
            shown += 1
        }
        // `shown` (not lines.count) is what the banner reports: when the byte
        // budget bites before the line cap does, the banner must say what is
        // actually on screen.
        return (out, shown)
    }

    // The BYTE budget for one laid-out Text, the FilesPaneView lesson applied
    // here: a read/parse cap is not a render cap. The line cap alone allows
    // 400 x 500 chars = 200KB in one Text, and 256KB is the size that wedged
    // the file preview. A normal 400-line diff is ~25KB, so this only bites
    // pathological (minified, generated) content.
    static let displayByteBudget = 48 * 1024

    var body: some View {
        let _ = RenderWatch.tick("DiffText", context: renderContext)
        // ONE Text, not N row views. See `attributed` for why this shape --
        // the row list was the cost, and no per-row tuning reaches it.
        VStack(alignment: .leading, spacing: 0) {
            if total > shownLines {
                Text("Showing first \(shownLines) of \(total) lines. Open the file for the full diff.")
                    .font(.caption).foregroundStyle(.secondary)
                    .padding(.vertical, Space.xs)
            }
            Text(attributed)
                .font(.system(.body, design: .monospaced))
                .textSelection(.enabled)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .task(id: raw) {
            let d = Self.displayLines(raw, cap: lineCap)
            total = d.total
            let c = Self.colorize(d.lines)
            shownLines = c.shown
            attributed = c.text
        }
    }
}

// MARK: - Split diff parser

/// A single row in the side-by-side view. Both sides are always present
/// (one may be a blank placeholder to keep the panels aligned).
struct SplitDiffRow: Identifiable {
    let id: Int
    let left: SplitDiffCell
    let right: SplitDiffCell
}

struct SplitDiffCell {
    enum Kind { case context, added, removed, header, blank }
    let lineNumber: Int?   // nil for blanks / headers
    let text: String
    let kind: Kind

    init(lineNumber: Int?, text: String, kind: Kind) {
        self.lineNumber = lineNumber
        // The SAME per-line render cap as DiffText.displayLines, applied once
        // at parse: the split view is the same class (up to 1500 rows x 2
        // cell Texts under the pane's proposal fan-out), so an uncapped
        // minified line wedges it identically. Display-only; the underlying
        // diff is untouched.
        self.text = text.count > DiffText.maxLineChars
            ? String(text.prefix(DiffText.maxLineChars)) + "…" : text
        self.kind = kind
    }
}

/// Parse raw unified diff output into paired left/right rows suitable
/// for the side-by-side view. Context lines appear on both sides;
/// removals go left-only with a blank placeholder on the right;
/// additions go right-only with a blank placeholder on the left.
/// Hunk headers (`@@`) span both sides as section dividers.
/// File headers (`diff --git`, `---`, `+++`, `index`, `====`) are
/// also shown as spanning headers.
private func parseSplitDiff(_ raw: String) -> [SplitDiffRow] {
    let lines = raw.split(separator: "\n", omittingEmptySubsequences: false)
    var rows: [SplitDiffRow] = []
    var leftNum = 0
    var rightNum = 0

    // Accumulate contiguous removal/addition blocks so we can pair
    // them side-by-side (a changed line = one removal + one addition
    // on the same row) instead of showing all removals then all
    // additions with blank placeholders.
    var pendingRemoved: [String] = []
    var pendingAdded: [String] = []

    func flushPending() {
        let maxCount = max(pendingRemoved.count, pendingAdded.count)
        for i in 0..<maxCount {
            let left: SplitDiffCell
            let right: SplitDiffCell
            if i < pendingRemoved.count {
                leftNum += 1
                left = SplitDiffCell(lineNumber: leftNum, text: pendingRemoved[i], kind: .removed)
            } else {
                left = SplitDiffCell(lineNumber: nil, text: "", kind: .blank)
            }
            if i < pendingAdded.count {
                rightNum += 1
                right = SplitDiffCell(lineNumber: rightNum, text: pendingAdded[i], kind: .added)
            } else {
                right = SplitDiffCell(lineNumber: nil, text: "", kind: .blank)
            }
            rows.append(SplitDiffRow(id: rows.count, left: left, right: right))
        }
        pendingRemoved.removeAll()
        pendingAdded.removeAll()
    }

    for line in lines {
        let s = String(line)

        // Hunk header: extract starting line numbers for each side.
        if s.hasPrefix("@@") {
            flushPending()
            // Parse "@@ -L,N +L,N @@" to reset line counters.
            let nums = parseHunkHeader(s)
            leftNum = nums.leftStart - 1
            rightNum = nums.rightStart - 1
            let header = SplitDiffCell(lineNumber: nil, text: s, kind: .header)
            rows.append(SplitDiffRow(id: rows.count, left: header, right: header))
            continue
        }

        // File-level headers span both sides.
        if s.hasPrefix("diff --git") || s.hasPrefix("index ") ||
           s.hasPrefix("---") || s.hasPrefix("+++") || s.hasPrefix("====") {
            flushPending()
            let header = SplitDiffCell(lineNumber: nil, text: s, kind: .header)
            rows.append(SplitDiffRow(id: rows.count, left: header, right: header))
            continue
        }

        if s.hasPrefix("-") {
            pendingRemoved.append(String(s.dropFirst()))
            continue
        }
        if s.hasPrefix("+") {
            pendingAdded.append(String(s.dropFirst()))
            continue
        }

        // Context line (leading space) or any other line: flush any
        // pending changes, then emit the context on both sides.
        flushPending()
        let content = s.hasPrefix(" ") ? String(s.dropFirst()) : s
        leftNum += 1
        rightNum += 1
        let cell = SplitDiffCell(lineNumber: leftNum, text: content, kind: .context)
        let cellR = SplitDiffCell(lineNumber: rightNum, text: content, kind: .context)
        rows.append(SplitDiffRow(id: rows.count, left: cell, right: cellR))
    }
    flushPending()
    return rows
}

/// Extract left/right starting line numbers from a hunk header.
/// Input format: "@@ -L,N +L,N @@ optional context"
/// Falls back to 1 if parsing fails.
private func parseHunkHeader(_ header: String) -> (leftStart: Int, rightStart: Int) {
    // Strip the leading "@@ " and trailing " @@..." to isolate "-L,N +L,N".
    let stripped = header.drop(while: { $0 == "@" || $0 == " " })
    let parts = stripped.split(separator: " ", maxSplits: 3)
    var leftStart = 1
    var rightStart = 1
    for part in parts {
        if part.hasPrefix("-") {
            let nums = part.dropFirst().split(separator: ",")
            if let n = nums.first { leftStart = Int(n) ?? 1 }
        } else if part.hasPrefix("+") {
            let nums = part.dropFirst().split(separator: ",")
            if let n = nums.first { rightStart = Int(n) ?? 1 }
        }
    }
    return (leftStart, rightStart)
}

// MARK: - Split diff view

/// Side-by-side diff rendered as two panels in an HStack. Uses a
/// shared NSScrollView under the hood to get synchronized scrolling
/// (both panels scroll together). Each panel shows line numbers in
/// a narrow gutter and the diff content with the conventional
/// red/green/gray background coloring.
struct SplitDiffView: View {
    @Environment(\.renderContext) private var renderContext
    let raw: String
    let untracked: [String]

    // Parse ONCE into state (keyed on raw), never in body: body re-evaluates on
    // every scroll/hover/upstream change, and re-parsing the whole unified diff
    // each time was the render cost the perf audit flagged.
    @State private var rows: [SplitDiffRow] = []
    @State private var totalRows = 0        // pre-clamp count, for the banner
    @State private var didParse = false
    // The two columns as ONE AttributedString each (the DiffText.colorize
    // move, applied to split mode after the 2026-08-13 detail:Diff field
    // wedge): built once per raw change alongside the parse, never in body.
    @State private var leftText = AttributedString()
    @State private var rightText = AttributedString()

    // A giant diff (thousands of rows) is clamped: even a LazyVStack walks the
    // full ForEach on the first layout pass, so cap the rendered rows and
    // surface the truncation honestly.
    // 400 (was 1500), aligned with DiffText.maxLines after the first `make
    // soak` runs: the split view is TWO cell Texts + two line-number Texts +
    // flex frames per row under a dual-axis ScrollView (nil-width proposals
    // measure every cell at ideal width), so its per-row layout cost is a
    // multiple of the unified view's -- 1500 rows was ~8x the budget that
    // already wedged. Same doctrine as testTotalLayoutBudgetIsBounded.
    private static let maxRows = 400

    var body: some View {
        let _ = RenderWatch.tick("SplitDiffView", context: renderContext)
        Group {
            if !didParse {
                ProgressView().controlSize(.small)
                    .frame(maxWidth: .infinity, minHeight: 120)
            } else if rows.isEmpty && untracked.isEmpty {
                cleanState
            } else {
                ScrollView([.horizontal, .vertical]) {
                    VStack(alignment: .leading, spacing: 0) {
                        if totalRows > rows.count {
                            truncationBanner
                        }
                        if !rows.isEmpty {
                            splitDiffContent(rows: rows)
                        }
                        if !untracked.isEmpty {
                            Divider().padding(.vertical, 6)
                            UntrackedFilesView(files: untracked)
                                .padding(.horizontal)
                                .padding(.bottom, Space.sm)
                        }
                    }
                }
            }
        }
        .task(id: raw) {
            let all = parseSplitDiff(raw)
            totalRows = all.count
            rows = all.count > Self.maxRows ? Array(all.prefix(Self.maxRows)) : all
            leftText = Self.columnText(rows: rows, side: .left)
            rightText = Self.columnText(rows: rows, side: .right)
            didParse = true
        }
    }

    /// One side's whole column as a single AttributedString: a padded line
    /// number, the (char-capped) cell text, a color run per line. Both sides
    /// emit EXACTLY one text line per row, same font throughout, so the two
    /// columns stay row-aligned by construction -- the property the per-cell
    /// row grid bought with ~800 layout nodes. Pure + unit-pinned
    /// (SplitColumnTests). Consciously traded, stated plainly: the per-line
    /// background bands are gone (foreground +/- coloring only, matching the
    /// unified view); selection is per COLUMN (one native selectable Text a
    /// side), which is what a side-by-side reviewer copies anyway.
    static func columnText(rows: [SplitDiffRow], side: Side) -> AttributedString {
        var out = AttributedString()
        for (i, row) in rows.enumerated() {
            let cell = side == .left ? row.left : row.right
            let num = cell.lineNumber.map { String($0) } ?? ""
            var gutter = AttributedString(num.padding(toLength: 5, withPad: " ",
                                                      startingAt: 0) + " ")
            gutter.foregroundColor = .secondary
            out += gutter
            var text = cell.text
            if text.count > DiffText.maxLineChars {
                text = String(text.prefix(DiffText.maxLineChars)) + "\u{2026}"
            }
            var content = AttributedString(text.isEmpty ? " " : text)
            content.foregroundColor = Self.cellForeground(cell.kind)
            out += content
            if i < rows.count - 1 { out += AttributedString("\n") }
        }
        return out
    }

    /// The column's ideal width, in closed form.
    ///
    /// A monospaced, no-wrap column's width is just its longest line times one
    /// advance -- there is nothing CoreText can discover by typesetting all 400
    /// lines that counting characters does not already know. Asking the Text
    /// for its ideal width (`.fixedSize(horizontal: true)` under a nil-width
    /// proposal from the dual-axis ScrollView) makes it do that full pass on
    /// EVERY layout pass, for a number that only changes when the text does.
    ///
    /// So compute it once beside the parse and pin it with `.frame(width:)`:
    /// same layout, but the width becomes a fixed answer the child is never
    /// measured for. Measured by SplitPanelWidthProbeTests, which validates
    /// this against what CoreText actually reports before trusting a timing.
    static func monospacedIdealWidth(_ text: AttributedString) -> CGFloat {
        let s = String(text.characters)
        var longest = 0
        for line in s.split(separator: "\n", omittingEmptySubsequences: false) {
            longest = max(longest, line.count)
        }
        let advance = NSFont.monospacedSystemFont(ofSize: NSFont.systemFontSize,
                                                  weight: .regular)
            .advancement(forGlyph: NSGlyph(UInt32(("0" as UnicodeScalar).value))).width
        // A hair of slack: the advance query is per-glyph and a stray wide
        // glyph (a tab, a box-drawing char) must not clip the line.
        return ceil(CGFloat(longest) * advance) + 8
    }

    static func cellForeground(_ kind: SplitDiffCell.Kind) -> Color {
        switch kind {
        case .removed: return StatusPalette.bad
        case .added:   return StatusPalette.good
        case .header:  return StatusPalette.info
        case .context:  return .primary
        case .blank:   return .secondary
        }
    }

    private var cleanState: some View {
        VStack(spacing: 6) {
            Image(systemName: "checkmark.circle")
                .font(.title)
                .foregroundStyle(StatusPalette.good)
                .accessibilityHidden(true)
            Text("Clean")
                .font(.headline)
            Text("No changes vs HEAD in this mode.")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, minHeight: 120)
        .padding()
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Working tree is clean. No changes vs HEAD in this mode.")
    }

    private var truncationBanner: some View {
        Text("Showing first \(rows.count) of \(totalRows) rows. Open the file to see the full diff.")
            .font(.caption)
            .foregroundStyle(.secondary)
            .padding(.horizontal, Space.sm)
            .padding(.vertical, Space.xs)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(StatusPalette.warn.opacity(0.12))
    }

    @ViewBuilder
    private func splitDiffContent(rows: [SplitDiffRow]) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .top, spacing: 0) {
                columnHeader("Old")
                Divider()
                columnHeader("New")
            }
            // The columns as AppKit documents. A SwiftUI Text does not
            // virtualize -- it typesets every line it holds to answer ANY size
            // question, measured at ~520us per line, so the shipped 400-row cap
            // cost ~207ms PER PANEL PER PASS (SplitPanelWidthProbeTests) and
            // pinning the width did not help. An NSTextView lays out lazily in
            // its own scroll view and never joins SwiftUI's size negotiation.
            // See SplitDiffDoc.swift.
            SplitDiffDocView(rows: rows)
                .frame(maxWidth: .infinity, minHeight: 240)
        }
    }

    private func columnHeader(_ title: String) -> some View {
        Text(title)
            .font(.caption).bold()
            .foregroundStyle(.secondary)
            .padding(.horizontal, Space.sm)
            .padding(.vertical, Space.xs)
            .frame(maxWidth: .infinity, alignment: .leading)
            .themedSurface(.inset, fallback: Color.secondary.opacity(0.08))
    }

    enum Side { case left, right }

}

// MARK: - Shared coloring

/// Unified diff line coloring, shared between DiffText and any other
/// consumer that needs the standard +/-/header palette.
private func diffLineColor(for line: String) -> Color {
    // Header markers (---, +++, ====, diff --git, @@) read as
    // structure, not addition/deletion. Match them before the
    // single-char prefix so they don't get colored green/red.
    if line.hasPrefix("diff --git") || line.hasPrefix("@@") ||
       line.hasPrefix("====") || line.hasPrefix("index ") {
        return StatusPalette.info
    }
    if line.hasPrefix("---") || line.hasPrefix("+++") {
        return .secondary
    }
    if line.hasPrefix("+") { return StatusPalette.good }
    if line.hasPrefix("-") { return StatusPalette.bad }
    return .primary
}


/// The lens banner: shown above a filtered diff. It ALWAYS states the
/// denominator and any file claim it could not resolve, so a filtered pane can
/// never be mistaken for the whole change set -- the group's file list is model
/// output, so "showing less than you asked for" is a real outcome that has to
/// be visible rather than inferred from a short scrollbar.
///
/// A standalone Equatable view (not a computed var on the pane) so it renders
/// in the snapshot harness by itself and skips cleanly when unchanged.
struct DiffLensBanner: View {
    let intent: String
    let slice: DiffLens.Slice
    let onClear: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "line.3.horizontal.decrease.circle.fill")
                .foregroundStyle(.tint)
            Text(DiffLens.banner(intent: intent, slice: slice))
                .font(.caption)
                .lineLimit(2)
            Spacer()
            Button("Show all files", action: onClear)
                .buttonStyle(.borderless)
                .font(.caption)
        }
        .padding(.horizontal, Space.sm)
        .padding(.vertical, 4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .themedSurface(.inset, fallback: .quaternary.opacity(0.4),
                       in: RoundedRectangle(cornerRadius: 6))
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Showing \(slice.matchedFiles.count) of \(slice.totalFiles) files for \(intent)")
    }
}
