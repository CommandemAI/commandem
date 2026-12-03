import AppKit
import SwiftUI

// CommandemFiles is the backing model for the Files tab: a git-aware
// file tree rooted at a project's working_dir. Uses `git ls-files`
// (tracked) + `git ls-files --others --exclude-standard` (untracked
// but not ignored) to build the tree, and `git status --porcelain`
// for per-file modification indicators. Non-git projects fall back
// to a raw filesystem walk with standard exclusions.
@MainActor
final class CommandemFiles: ObservableObject {
    @Published var root: FileNode?
    @Published var loading = false
    @Published var lastError: String?

    // The active sort. Persisted by the pane via @AppStorage and passed into
    // load(); setSort re-sorts the already-built tree in place (no re-stat).
    private(set) var sortMode: FileSortMode = .name

    func load(workingDir: String, showIgnored: Bool = false,
              sort: FileSortMode = .name) async {
        loading = true
        lastError = nil
        sortMode = sort
        defer { loading = false }

        let isGit = FileManager.default.fileExists(
            atPath: "\(workingDir)/.git") ||
            FileManager.default.fileExists(
                atPath: "\(workingDir)/.git.nosync")

        do {
            let (files, statusMap) = isGit
                ? try await gitFiles(workingDir, showIgnored: showIgnored)
                : (try fsFiles(workingDir, showIgnored: showIgnored), [:])
            // Gather sizes ONLY when a size/date sort needs them: a plain
            // name-sorted browse pays no stat cost, so the common case stays as
            // fast as before. When needed, the stats run off the main thread in
            // one batched pass and are cached on the nodes (rows never re-stat).
            let meta = sort == .name
                ? [:]
                : await fileMeta(workingDir, files)
            root = buildTree(name: (workingDir as NSString).lastPathComponent,
                             files: files, status: statusMap, meta: meta, sort: sort)
        } catch {
            lastError = UserErrorText.describe(error, fallback: "Could not read the folder.")
        }
    }

    /// Re-sort the already-loaded tree without re-reading the filesystem. If a
    /// size/date sort is requested but sizes were never gathered (the tree was
    /// loaded name-sorted), the caller reloads instead; this handles the cheap
    /// in-memory case. Returns false when a reload is required.
    @discardableResult
    func setSort(_ mode: FileSortMode) -> Bool {
        guard mode != sortMode else { return true }
        // A size/date sort needs metadata the name-sorted load skipped.
        if mode != .name, let r = root, !r.hasGatheredSizes { return false }
        sortMode = mode
        if var r = root { sortTree(&r, by: mode); root = r }
        return true
    }

    /// Gather (size, mtime) for each relative path, off the main thread in one
    /// pass via URL resource values (one lightweight syscall each, batched).
    private func fileMeta(_ wd: String, _ paths: [String])
        async -> [String: (size: Int, modified: Date?)] {
        await withCheckedContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                let base = URL(fileURLWithPath: wd)
                var out: [String: (size: Int, modified: Date?)] = [:]
                out.reserveCapacity(paths.count)
                for p in paths {
                    let url = base.appendingPathComponent(p)
                    if let v = try? url.resourceValues(
                        forKeys: [.fileSizeKey, .contentModificationDateKey]) {
                        out[p] = (v.fileSize ?? 0, v.contentModificationDate)
                    }
                }
                cont.resume(returning: out)
            }
        }
    }

    // Heavy/regenerable directories never worth surfacing even when showing
    // ignored files -- a `git ls-files --ignored` without this floods the tree
    // with node_modules/.build contents. Used as a belt-and-suspenders filter
    // alongside git's own `--directory` collapsing.
    private static let heavyDirs: Set<String> = [
        ".git", ".git.nosync", ".build", ".build.nosync",
        "node_modules", "__pycache__", ".venv", "venv",
        ".mypy_cache", ".pytest_cache", ".ruff_cache",
        "DerivedData", ".swiftpm", ".next", ".turbo", "coverage",
    ]

    private func gitFiles(_ wd: String, showIgnored: Bool)
        async throws -> ([String], [String: String]) {
        async let tracked = run("git", args: ["ls-files"], in: wd)
        async let untracked = run("git", args: [
            "ls-files", "--others", "--exclude-standard"], in: wd)
        async let porcelain = run("git", args: [
            "status", "--porcelain", "--untracked-files=normal"], in: wd)

        let t = try await tracked.split(separator: "\n").map(String.init)
        let u = try await untracked.split(separator: "\n").map(String.init)
        var all = Set(t + u)

        // Show ignored files (.env, other gitignored config the tracked/
        // untracked-not-ignored lists both omit). `--directory` collapses a
        // fully-ignored dir (node_modules/) to one trailing-slash entry, which
        // we then drop -- so individual ignored FILES surface without the
        // dependency-dir flood. heavyDirs is the second line of defense.
        if showIgnored {
            let ignored = try await run("git", args: [
                "ls-files", "--others", "--ignored", "--exclude-standard",
                "--directory"], in: wd)
            let extra = ignored.split(separator: "\n").map(String.init)
                .filter { !$0.hasSuffix("/") }
                .filter { path in
                    !path.split(separator: "/")
                        .contains { Self.heavyDirs.contains(String($0)) }
                }
                .prefix(3000)   // cap: a pathological repo can't wedge the tree
            all.formUnion(extra)
        }

        var status: [String: String] = [:]
        for line in try await porcelain.split(separator: "\n") {
            let s = String(line)
            guard s.count > 3 else { continue }
            let flag = String(s.prefix(2)).trimmingCharacters(in: .whitespaces)
            let path = String(s.dropFirst(3))
            status[path] = flag
        }
        return (all.sorted(), status)
    }

    private func fsFiles(_ wd: String, showIgnored: Bool) throws -> [String] {
        let skip: Set<String> = [
            ".git", ".git.nosync", ".build", ".build.nosync",
            "node_modules", "__pycache__", ".venv", "venv",
            ".DS_Store", "Thumbs.db",
        ]
        var result: [String] = []
        let base = URL(fileURLWithPath: wd)
        let fm = FileManager.default
        guard let enumerator = fm.enumerator(
            at: base,
            includingPropertiesForKeys: [.isDirectoryKey, .isHiddenKey],
            options: [.skipsPackageDescendants]) else {
            return result
        }
        for case let url as URL in enumerator {
            let name = url.lastPathComponent
            if skip.contains(name) {
                enumerator.skipDescendants()
                continue
            }
            let isDir = (try? url.resourceValues(
                forKeys: [.isDirectoryKey]))?.isDirectory ?? false
            // Hide dotfiles/dirs unless the user opted into showing them, so the
            // toggle behaves consistently across git and non-git projects.
            if !showIgnored && name.hasPrefix(".") {
                if isDir { enumerator.skipDescendants() }
                continue
            }
            if !isDir {
                let rel = url.path.replacingOccurrences(
                    of: base.path + "/", with: "")
                result.append(rel)
            }
        }
        return result.sorted()
    }

    private func run(_ cmd: String, args: [String],
                     in wd: String) async throws -> String {
        try await withCheckedThrowingContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                let p = Process()
                p.executableURL = URL(fileURLWithPath: "/usr/bin/env")
                p.arguments = [cmd] + args
                p.currentDirectoryURL = URL(fileURLWithPath: wd)
                let pipe = Pipe()
                p.standardOutput = pipe
                // Discard stderr: an unread Pipe() can deadlock the child
                // if git writes >64KB of warnings (we only drain stdout).
                p.standardError = FileHandle.nullDevice
                do {
                    try p.run()
                    // Read ALL pipe data BEFORE waitUntilExit: if the
                    // child writes enough to fill the pipe buffer,
                    // waitUntilExit blocks forever (child blocks on
                    // write, parent blocks waiting for exit -- deadlock).
                    let data = pipe.fileHandleForReading.readDataToEndOfFile()
                    p.waitUntilExit()
                    cont.resume(returning: String(data: data, encoding: .utf8) ?? "")
                } catch {
                    cont.resume(throwing: error)
                }
            }
        }
    }
}

extension Color {
    /// Hidden dotfiles use the STANDARD dimmed look (.secondary), the default a
    /// file browser gives hidden/config files -- NOT a distinct hue. (An earlier
    /// hardcoded violet was disliked.) `.secondary` derives from the active
    /// theme's foreground, so a theme that recolors text carries through here
    /// automatically -- "the default hidden-files color unless the theme changes
    /// that."
    static let hiddenFile = Color.secondary
}

// How the file tree is ordered. Folders always sort before files; this picks
// the ordering WITHIN each group (and, for size/modified, needs metadata
// gathered at load time).
enum FileSortMode: String, CaseIterable {
    case name, size, modified
    var label: String {
        switch self {
        case .name: return "Name"
        case .size: return "Size"
        case .modified: return "Date modified"
        }
    }
}

struct FileNode: Identifiable {
    // id is the STABLE relativePath, not a per-build UUID: the tree is rebuilt
    // on every FSEvents change (constant during a live chat, as claude touches
    // files), and a fresh UUID each rebuild made expandedDirs -- which keyed on
    // the id -- stop matching, so every expanded directory silently collapsed.
    // relativePath is unique per node and stable across rebuilds, so expansion
    // (and ForEach identity) now survive a reload.
    var id: String { relativePath }
    let name: String
    let isDirectory: Bool
    let relativePath: String
    var children: [FileNode]?
    var gitStatus: String?

    // Size in bytes: a file's own size; a directory's is the SUM of its
    // descendants (filled bottom-up after the tree is built). Gathered once,
    // off the main thread, during load -- rows read this, they never stat. 0
    // when metadata wasn't gathered (a name-sorted default load can skip it).
    var byteSize: Int = 0
    // Content-modification time, same one-shot gathering as byteSize.
    var modified: Date?

    // A dotfile / dot-directory (.git, .env, .claude). Shown in a distinct
    // color when the tree includes hidden entries, so they read as "hidden"
    // at a glance.
    var isHidden: Bool { name.hasPrefix(".") }

    var icon: String {
        if isDirectory { return "folder.fill" }
        return fileIconForExtension(name)
    }

    var iconColor: Color {
        if isDirectory { return .accentColor }
        return fileColorForExtension(name)
    }

    // True once size metadata has been gathered (root's summed size is > 0).
    // A name-sorted load skips the stat pass, so this is false then -- the pane
    // uses it to decide re-sort-in-place vs reload when the sort changes.
    var hasGatheredSizes: Bool { byteSize > 0 }

    var statusColor: Color? {
        guard let s = gitStatus else { return nil }
        if s.contains("M") { return StatusPalette.warn }
        if s.contains("A") || s.contains("?") { return StatusPalette.good }
        if s.contains("D") { return StatusPalette.bad }
        if s.contains("R") { return StatusPalette.info }
        return nil
    }
}

func buildTree(name: String, files: [String],
               status: [String: String],
               meta: [String: (size: Int, modified: Date?)] = [:],
               sort: FileSortMode = .name) -> FileNode {
    var root = FileNode(name: name, isDirectory: true,
                        relativePath: "", children: [])

    for path in files {
        let parts = path.split(separator: "/").map(String.init)
        insertPath(into: &root, parts: parts, fullPath: path,
                   status: status[path], meta: meta)
    }

    // Roll leaf sizes up into their directories BEFORE sorting, so a
    // size-sorted tree can order folders by their total footprint.
    computeDirSize(&root)
    sortTree(&root, by: sort)
    return root
}

/// Bottom-up: a directory's byteSize becomes the sum of its descendants.
/// Returns the node's size so parents can accumulate. Files pass through.
@discardableResult
func computeDirSize(_ node: inout FileNode) -> Int {
    guard var children = node.children else { return node.byteSize }
    var total = 0
    for i in children.indices { total += computeDirSize(&children[i]) }
    node.children = children
    node.byteSize = total
    return total
}

func insertPath(into node: inout FileNode, parts: [String],
                fullPath: String, status: String?,
                meta: [String: (size: Int, modified: Date?)] = [:]) {
    guard !parts.isEmpty else { return }
    let name = parts[0]
    let isLeaf = parts.count == 1

    var children = node.children ?? []

    if isLeaf {
        let m = meta[fullPath]
        let leaf = FileNode(name: name, isDirectory: false,
                            relativePath: fullPath, children: nil,
                            gitStatus: status,
                            byteSize: m?.size ?? 0, modified: m?.modified)
        children.append(leaf)
    } else {
        // The directory's FULL relative path (the prefix of fullPath up to and
        // including this segment), not just its local name -- otherwise two
        // same-named dirs under different parents would share a relativePath,
        // and now that relativePath is the FileNode id, that collision would
        // expand/collapse them together. (e.g. "a/b/x" and "c/b/y" both had
        // dir "b" -> relativePath "b" before this fix.)
        let fullParts = fullPath.split(separator: "/")
        let dirPath = fullParts.prefix(fullParts.count - parts.count + 1)
            .joined(separator: "/")
        if let idx = children.firstIndex(where: {
            $0.name == name && $0.isDirectory
        }) {
            children[idx].children = children[idx].children ?? []
            insertPath(into: &children[idx],
                       parts: Array(parts.dropFirst()),
                       fullPath: fullPath, status: status, meta: meta)
        } else {
            var dir = FileNode(name: name, isDirectory: true,
                               relativePath: dirPath, children: [])
            insertPath(into: &dir, parts: Array(parts.dropFirst()),
                       fullPath: fullPath, status: status, meta: meta)
            children.append(dir)
        }
    }

    node.children = children
}

func sortTree(_ node: inout FileNode, by mode: FileSortMode = .name) {
    guard var children = node.children else { return }
    for i in children.indices {
        sortTree(&children[i], by: mode)
    }
    let byName: (FileNode, FileNode) -> Bool = { a, b in
        a.name.localizedCaseInsensitiveCompare(b.name) == .orderedAscending
    }
    children.sort { a, b in
        // Folders always precede files, whatever the metric -- a tree stays
        // readable that way; the metric orders WITHIN each group.
        if a.isDirectory != b.isDirectory { return a.isDirectory }
        switch mode {
        case .name:
            return byName(a, b)
        case .size:
            if a.byteSize != b.byteSize { return a.byteSize > b.byteSize } // largest first
            return byName(a, b)
        case .modified:
            let am = a.modified ?? .distantPast, bm = b.modified ?? .distantPast
            if am != bm { return am > bm } // newest first
            return byName(a, b)
        }
    }
    node.children = children
}

// FilesPaneView is the project Files tab: a git-aware file tree
// with modification indicators, click-to-open, and search filtering.
struct FilesPaneView: View {
    let project: String
    let workingDir: String
    let model: CommandemModel
    var findPaneKey: String? = nil
    @StateObject private var files = CommandemFiles()
    @State private var searchText = ""
    @FocusState private var searchFocused: Bool
    // Show gitignored + hidden dotfiles (.env and config the tracked/untracked
    // lists omit) by DEFAULT -- power devs need these visible. Controlled from
    // Settings > Layout, not a per-pane toggle. See CommandemFiles.gitFiles.
    @AppStorage("commandem.files.showIgnored") private var showIgnored = true
    // File sort order (Name / Size / Date modified), persisted globally. A
    // size/date sort gathers file metadata at load; Name skips it (fast path).
    @AppStorage("commandem.files.sortMode") private var sortRaw = "name"
    private var sortMode: FileSortMode { FileSortMode(rawValue: sortRaw) ?? .name }
    @State private var expandedDirs: Set<String> = []
    @State private var watcher: FSEventsWatcher?
    @State private var previewNode: FileNode?
    @State private var previewContent: String?
    // For markdown files: render formatted (default) vs view raw source.
    @State private var showMarkdownSource = false
    @State private var previewLoading = false
    // Edit mode: the full file (NOT the 256KB-truncated preview -- saving a
    // truncated buffer would destroy the file) loaded into an editable buffer.
    @State private var editing = false
    // Phase 153: last-check findings for the file being edited + the pending
    // external jump the editor consumes (set by the findings bar).
    @State private var fileFindings: [CheckFindings.Finding] = []
    @State private var findingsJump: Int?
    @State private var editBuffer = ""
    @State private var editOriginal = ""
    // Transient "Saved ✓" confirmation after a successful write, so a save is
    // VISIBLE (the reported "no indicator of whether changes are saved"). Cleared
    // after a short delay or on the next edit.
    @State private var savedFlash = false
    // The file is text but too large to edit inline (see inlineEditCap); shown
    // read-only with a nudge to open it in VS Code.
    @State private var oversize = false
    @State private var editError = ""
    // Syntax highlighting is computed OFF the main thread into this buffer
    // (SyntaxHighlight.highlight is O(file) regex work; running it inline in body
    // hitched the main thread on the first paint of a large file). nil = render
    // plain text until the highlight is ready.
    @State private var highlighted: AttributedString?
    @Environment(\.colorScheme) private var colorScheme

    init(project: String, workingDir: String, model: CommandemModel, findPaneKey: String? = nil) {
        self.project = project
        self.workingDir = workingDir
        self.model = model
        self.findPaneKey = findPaneKey
    }

    /// Test-only seam (FilesPaneFindTests, audit 2026-10-12 regression): seed
    /// the pane already showing `node` open in the inline editor, so the
    /// Cmd+F-declines-while-`editing` wiring is testable deterministically.
    /// A real click through the file tree can't be driven here: the tree is
    /// a `ScrollView { LazyVStack { ForEach(...) } }`, and a full
    /// accessibility-tree dump of a mounted pane (off-screen NSHostingView)
    /// turned up nothing at all below the toolbar -- not even the "Loading
    /// files…" / "No files" placeholder text -- so this harness cannot
    /// reliably materialize (or press) that lazily virtualized content.
    /// Production call sites are untouched by this additional initializer.
    init(project: String, workingDir: String, model: CommandemModel,
         findPaneKey: String? = nil, openEditingForTesting node: FileNode) {
        self.project = project
        self.workingDir = workingDir
        self.model = model
        self.findPaneKey = findPaneKey
        _previewNode = State(initialValue: node)
        _editing = State(initialValue: true)
    }

    var body: some View {
        HSplitView {
            // The tree is a NAVIGATOR, not the content: keep it narrow so the
            // file being read gets the width (user feedback 2026-07-25 -- the
            // 280pt ideal was crowding the preview). Long names truncate with
            // the row's help tooltip carrying the full name; the divider still
            // drags wider when someone wants it.
            treePanel
                .frame(minWidth: 150, idealWidth: 200)
            if previewNode != nil {
                previewPanel
                    .frame(minWidth: 260, idealWidth: 560)
                    .layoutPriority(1)
            }
        }
        // Regression fix (Mission 742, audit 2026-10-12): while the inline
        // source editor is showing (`editing`), decline the request so
        // FindShortcutController passes Cmd+F through to CodeEditSourceEditor's
        // own native find instead of stealing focus to the tree filter.
        .onPaneFind(paneKey: findPaneKey, tab: .files, canHandle: { !editing }) { searchFocused = true }
        .task {
            await files.load(workingDir: workingDir, showIgnored: showIgnored, sort: sortMode)
            watcher = FSEventsWatcher(paths: [workingDir], debounce: 1.0) {
                Task { @MainActor in
                    await files.load(workingDir: workingDir, showIgnored: showIgnored, sort: sortMode)
                }
            }
            watcher?.start()
        }
        .onChange(of: showIgnored) {
            Task { await files.load(workingDir: workingDir, showIgnored: showIgnored, sort: sortMode) }
        }
        .onChange(of: sortRaw) {
            // Re-sort in place when possible (no filesystem re-read); reload
            // only when switching INTO a size/date sort that needs metadata the
            // name-sorted tree never gathered.
            if !files.setSort(sortMode) {
                Task { await files.load(workingDir: workingDir, showIgnored: showIgnored, sort: sortMode) }
            }
        }
        .onDisappear { watcher?.stop(); watcher = nil }
    }

    private var treePanel: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: Space.sm) {
                Image(systemName: "magnifyingglass")
                    .foregroundStyle(.secondary)
                TextField("Filter files…", text: $searchText)
                    .textFieldStyle(.plain)
                    .focused($searchFocused)
                    .accessibilityIdentifier("files.find.query")
                    .onExitCommand { searchText = ""; searchFocused = false }
                if !searchText.isEmpty {
                    Button { searchText = "" } label: {
                        Image(systemName: "xmark.circle.fill")
                            .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.borderless)
                    .accessibilityLabel("Clear filter")
                }
                Spacer()
                if files.loading {
                    ProgressView().controlSize(.small)
                }
                Menu {
                    // Button + menuCheck rows, NOT a Picker: a Picker inside menu
                    // content is an AppKit pop-up adaptor that re-syncs (with
                    // per-item AX-label resolution) on every eager menu build --
                    // the render-storm class RenderStormGuardTests bans.
                    Section("Sort by") {
                        ForEach(FileSortMode.allCases, id: \.rawValue) { m in
                            Button { sortRaw = m.rawValue } label: {
                                menuCheck(m.label, selected: sortMode == m)
                            }
                        }
                    }
                } label: {
                    Image(systemName: "arrow.up.arrow.down")
                }
                .menuStyle(.borderlessButton)
                .fixedSize()
                .help("Sort files by name, size, or date modified")
                .accessibilityLabel("Sort files: \(sortMode.label)")

                Button {
                    Task { await files.load(workingDir: workingDir, showIgnored: showIgnored, sort: sortMode) }
                } label: {
                    Image(systemName: "arrow.clockwise")
                }
                .buttonStyle(.borderless)
                .help("Refresh")
                .accessibilityLabel("Refresh file tree")
                .keyboardShortcut("r", modifiers: .command)

                Menu {
                    Button("Open in VS Code") {
                        CommandemDispatch.openCode(
                            commandemPath: model.commandemPath,
                            project: project)
                    }
                    Button("Open in Finder") {
                        NSWorkspace.shared.open(
                            URL(fileURLWithPath: workingDir))
                    }
                    Button("Open in Terminal") {
                        CommandemDispatch.openTerminal(
                            commandemPath: model.commandemPath,
                            project: project)
                    }
                } label: {
                    Image(systemName: "ellipsis.circle")
                }
                .menuStyle(.borderlessButton)
                .fixedSize()
                .accessibilityLabel("More actions")
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.sm)

            Divider()

            if let err = files.lastError {
                Text(err).font(.caption).foregroundStyle(.red)
                    .padding(Space.sm)
            }

            if let root = files.root {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        if searchText.isEmpty {
                            // FLATTENED rows, not a recursive AnyView(ForEach) tree.
                            // A LazyVStack only virtualizes a DIRECT ForEach; the old
                            // treeRows nested a ForEach per expanded folder inside an
                            // AnyView, which SwiftUI can't virtualize into -- so
                            // expanding a big/deep dir laid out every descendant up
                            // front (a measured 6.4s hang, pane=detail:Files, 491 List
                            // / 320 sizeThatFits frames). A flat ForEach lets the
                            // LazyVStack build only the on-screen rows.
                            ForEach(flatVisibleRows(root.children ?? [], depth: 0)) { row in
                                if row.node.isDirectory {
                                    dirRow(row.node, depth: row.depth)
                                } else {
                                    fileRow(row.node, depth: row.depth)
                                }
                            }
                        } else {
                            filteredRows(root)
                        }
                    }
                    .padding(.vertical, Space.xs)
                }
            } else if files.loading {
                // Loading with no tree yet: a centered placeholder, not a black
                // void (previously neither branch rendered while loading).
                VStack(spacing: Space.sm) {
                    ProgressView().controlSize(.small)
                    Text("Loading files…").font(.caption).foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ContentUnavailableCompat(
                    title: "No files",
                    systemImage: "folder",
                    description: "Press refresh or open the project.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
    }

    @ViewBuilder
    private var previewPanel: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let node = previewNode {
                HStack(spacing: 6) {
                    Image(systemName: node.icon)
                        .font(.caption)
                        .foregroundStyle(node.iconColor)
                    Text(node.relativePath)
                        .font(.callout)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Spacer()
                    if editing {
                        // Explicit save-state: "Unsaved changes" when the buffer
                        // differs from disk, a transient "Saved" right after a
                        // write, so the state is never ambiguous before closing.
                        if editBuffer != editOriginal {
                            HStack(spacing: 4) {
                                Circle().fill(StatusPalette.warn).frame(width: 7, height: 7)
                                Text("Unsaved changes").font(.caption2)
                                    .foregroundStyle(StatusPalette.warn)
                            }
                            .help("Unsaved changes. Use Cmd-S to save, or Revert to discard")
                        } else if savedFlash {
                            HStack(spacing: 4) {
                                Image(systemName: "checkmark.circle.fill")
                                    .font(.caption2).foregroundStyle(.green)
                                Text("Saved").font(.caption2).foregroundStyle(.secondary)
                            }
                        }
                        Button { saveEdit(node) } label: {
                            Label("Save", systemImage: "checkmark")  // menucheck-exempt: a button, not a menu selection marker
                        }
                        .buttonStyle(.borderless)
                        .keyboardShortcut("s", modifiers: .command)
                        .disabled(editBuffer == editOriginal)
                        .help(editBuffer == editOriginal ? "No changes to save" : "Save (Cmd-S)")
                        if editBuffer != editOriginal {
                            Button { cancelEdit() } label: { Text("Revert") }
                                .buttonStyle(.borderless)
                                .help("Discard unsaved changes")
                        }
                    } else {
                        // Markdown renders by default; this toggle opens the raw
                        // source (which loads editable via loadPreview).
                        if isMarkdownFile(node.name) {
                            Button {
                                showMarkdownSource.toggle()
                                loadPreview(node)
                            } label: {
                                Image(systemName: showMarkdownSource ? "doc.richtext" : "pencil")
                            }
                            .buttonStyle(.borderless)
                            .help(showMarkdownSource ? "Show rendered markdown" : "Edit source")
                        }
                        // A text file too large to edit inline: point at VS Code
                        // (normal text files are already editing, not here).
                        if oversize {
                            Text("large file - read only")
                                .font(.caption2).foregroundStyle(.secondary)
                        }
                        Button {
                            openInVSCode(node)
                        } label: {
                            Image(systemName: "arrow.up.right.square")
                        }
                        .buttonStyle(.borderless)
                        .help("Open in VS Code")
                        .accessibilityLabel("Open in VS Code")
                        Button {
                            previewNode = nil
                            previewContent = nil
                        } label: {
                            Image(systemName: "xmark")
                        }
                        .buttonStyle(.borderless)
                        .help("Close preview")
                        .accessibilityLabel("Close preview")
                    }
                }
                .padding(.horizontal, Space.md).padding(.vertical, Space.sm)

                Divider()

                if editing {
                    if !editError.isEmpty {
                        Text(editError).font(.caption).foregroundStyle(.red)
                            .padding(.horizontal, Space.md).padding(.top, 6)
                    }
                    // Phase 153: last-check failures for THIS file, one click
                    // from their line. Loaded from the stored report (a read,
                    // never a re-run); empty when the check passed.
                    CheckFindingsBar(findings: fileFindings) { line in
                        findingsJump = line
                    }
                    CommandemSourceEditor(
                        text: $editBuffer,
                        fileURL: URL(fileURLWithPath: "\(workingDir)/\(node.relativePath)"),
                        jumpLine: $findingsJump)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .task(id: node.relativePath) { await loadFindings(for: node.relativePath) }
                } else if previewLoading {
                    Spacer()
                    HStack { Spacer(); ProgressView().controlSize(.small); Spacer() }
                    Spacer()
                } else if let content = previewContent {
                    if isPDFFile(node.name) {
                        PDFPreview(url: URL(fileURLWithPath: "\(workingDir)/\(node.relativePath)"),
                                   isDark: colorScheme == .dark)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    } else if isImageFile(node.name) {
                        imagePreview(node)
                    } else if isMarkdownFile(node.name) && !showMarkdownSource {
                        // Render docs (ROADMAP/README/CLAUDE.md/...) as
                        // formatted markdown - tables, code, lists, images -
                        // instead of raw source. Toggle in the header for
                        // source. Local images resolve against the file's dir.
                        // DISPLAY-SLICED like the code branch: a full CLAUDE.md
                        // (~120KB) as one MarkdownText re-measures per layout
                        // proposal -- the same wedge class.
                        let slice = FilesPaneView.previewSlice(content)
                        ScrollView {
                            VStack(alignment: .leading, spacing: 0) {
                                if slice.truncated {
                                    previewCapBanner(shown: slice.shown.count, total: content.count)
                                }
                                MarkdownText(text: slice.shown,
                                             baseURL: URL(fileURLWithPath: "\(workingDir)/\(node.relativePath)").deletingLastPathComponent())
                                    .linkOpenRouted(flash: { model.flash($0) })
                                    // Local images in the previewed document: only from inside this project.
                                    .environment(\.transcriptMediaRoot, (workingDir as NSString).expandingTildeInPath)
                                    .padding(Space.md)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    } else {
                        let lang = languageForFile(node.name)
                        // DISPLAY SLICE, the hang fix (2026-07-25 auto-samples,
                        // 4/5 pane=detail:Files): the read cap (256KB) bounds IO,
                        // but a 256KB monospaced Text is ~5k lines whose layout
                        // is re-run on EVERY width proposal -- and this subtree
                        // sits under DraggableSplit's GeometryReader + HSplitView
                        // + flexible frames, whose proposal fan-out multiplies
                        // that cost into a multi-second main-thread wedge
                        // (GeometryReaderLayout.placeSubviews -> nested
                        // _FlexFrameLayout sizeThatFits in the samples). Bound
                        // the RENDERED text and every re-proposal is cheap; the
                        // editor path (TextKit-hosted, cheap sizeThatFits) still
                        // opens the full file.
                        let slice = FilesPaneView.previewSlice(content)
                        ScrollView([.horizontal, .vertical]) {
                            VStack(alignment: .leading, spacing: 0) {
                                if slice.truncated {
                                    previewCapBanner(shown: slice.shown.count, total: content.count)
                                }
                                Text(highlighted ?? AttributedString(slice.shown))
                                    .font(.system(.caption, design: .monospaced))
                                    .textSelection(.enabled)
                                    .padding(Space.sm)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        // Highlight off-main; paint plain text until it's ready.
                        // Re-keyed on file + size + appearance so a file switch or
                        // a dark/light toggle recolors. Highlights the SLICE (the
                        // rendered text), not the full buffer -- the O(file)
                        // regex work should match what's on screen.
                        .task(id: "\(node.relativePath)|\(content.count)|\(colorScheme == .dark)") {
                            highlighted = nil
                            guard let lang else { return }
                            let dark = colorScheme == .dark
                            let code = slice.shown
                            let result = await Task.detached(priority: .userInitiated) {
                                SyntaxHighlight.highlight(code: code, language: lang, isDark: dark)
                            }.value
                            if !Task.isCancelled { highlighted = result }
                        }
                    }
                } else {
                    Spacer()
                    HStack {
                        Spacer()
                        Text("Unable to read file")
                            .font(.callout).foregroundStyle(.secondary)
                        Spacer()
                    }
                    Spacer()
                }
            }
        }
    }

    @ViewBuilder
    private func imagePreview(_ node: FileNode) -> some View {
        let path = "\(workingDir)/\(node.relativePath)"
        if let img = NSImage(contentsOfFile: path) {
            ScrollView([.horizontal, .vertical]) {
                Image(nsImage: img)
                    .resizable()
                    .aspectRatio(contentMode: .fit)
                    .frame(maxWidth: 600, maxHeight: 600)  // bounded-scroller: caps ONE Image inside the scroller, cheap to measure
                    .padding(Space.sm)
            }
        } else {
            Text("Cannot render image")
                .font(.callout).foregroundStyle(.secondary)
                .padding(Space.sm)
        }
    }

    private func isPDFFile(_ name: String) -> Bool {
        (name as NSString).pathExtension.lowercased() == "pdf"
    }

    private func isImageFile(_ name: String) -> Bool {
        let ext = (name as NSString).pathExtension.lowercased()
        return ["png", "jpg", "jpeg", "gif", "svg", "webp", "tiff", "bmp",
                "ico", "heic"].contains(ext)
    }

    private func isMarkdownFile(_ name: String) -> Bool {
        let ext = (name as NSString).pathExtension.lowercased()
        return ["md", "markdown", "mdx"].contains(ext)
    }

    private func isBinaryFile(_ name: String) -> Bool {
        let ext = (name as NSString).pathExtension.lowercased()
        return ["png", "jpg", "jpeg", "gif", "webp", "tiff", "bmp", "ico",
                "heic", "pdf", "zip", "gz", "tar", "dmg", "exe", "dylib",
                "so", "a", "o", "class", "jar", "woff", "woff2", "ttf",
                "otf", "mp3", "mp4", "mov", "avi", "wav"].contains(ext)
    }


    // saveEdit atomically writes the buffer back and refreshes the read-only view.
    /// loadFindings shells `check <project> --last --json` (a stored-report
    /// READ, never a re-run) and keeps the findings matching the open file.
    /// Empty on a passing check, a missing report, or no matches -- the bar
    /// renders nothing then.
    private func loadFindings(for relativePath: String) async {
        fileFindings = []
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["check", project, "--last", "--json"])
        let all = CheckFindings.parse(reportJSON: Data(r.output.utf8))
        fileFindings = CheckFindings.matching(all, openRelativePath: relativePath)
    }

    private func saveEdit(_ node: FileNode) {
        let path = "\(workingDir)/\(node.relativePath)"
        do {
            try editBuffer.write(toFile: path, atomically: true, encoding: .utf8)
            editing = false
            editError = ""
            loadPreview(node)
            // Flash "Saved" (loadPreview re-enters editing for a text file, so
            // the buffer is now clean == disk and the flash shows there).
            savedFlash = true
            Task {
                try? await Task.sleep(for: .seconds(2.5))
                await MainActor.run { savedFlash = false }
            }
        } catch {
            editError = UserErrorText.describe(error, fallback: "Could not save the file.")
        }
    }

    // "Revert" now, not "Cancel": text files ARE the editor (no read-only mode
    // to fall back to), so discarding just restores the buffer to disk state
    // and stays in the editor. Markdown source reverts to the rendered view.
    private func cancelEdit() {
        editError = ""
        if let node = previewNode, isMarkdownFile(node.name) {
            showMarkdownSource = false
            loadPreview(node)
            return
        }
        editBuffer = editOriginal
    }

    // A text/code file opens EDITABLE by default -- an editor that makes you
    // hunt for a pencil to type is backwards. Files larger than this open
    // read-only (a multi-MB buffer in a TextKit editor is its own perf
    // problem; "Open in VS Code" is the escape hatch), and markdown opens
    // rendered with a source-edit toggle. Binary/image/PDF get their viewers.
    private static let inlineEditCap = 2 * 1024 * 1024

    // previewDisplayCap bounds what the READ-ONLY preview *renders* as a single
    // SwiftUI Text/MarkdownText. Distinct from the read cap (256KB, bounds IO)
    // and the edit cap above (bounds the TextKit buffer): SwiftUI can't
    // virtualize within one Text, and this subtree is re-measured per layout
    // proposal under two nested splits, so the RENDERED size is the hang
    // budget (same doctrine as the chat pane's contentFoldThreshold). 48KB of
    // monospaced code is ~1k lines -- plenty for a preview; the editor opens
    // the whole file.
    static let previewDisplayCap = 48 * 1024

    // previewSlice caps content for display, cutting on a line boundary so the
    // slice never ends mid-line (and never splits a UTF-8 rune -- String
    // indices guarantee that). Pure; unit-tested.
    static func previewSlice(_ content: String) -> (shown: String, truncated: Bool) {
        guard content.count > previewDisplayCap else { return (content, false) }
        let cut = String(content.prefix(previewDisplayCap))
        if let nl = cut.lastIndex(of: "\n"), nl > cut.startIndex {
            return (String(cut[..<nl]), true)
        }
        return (cut, true)
    }

    @ViewBuilder
    private func previewCapBanner(shown: Int, total: Int) -> some View {
        HStack(spacing: 6) {
            Image(systemName: "scissors")
            Text("Preview shows the first \(ByteCountFormatter.string(fromByteCount: Int64(shown), countStyle: .file)) of \(ByteCountFormatter.string(fromByteCount: Int64(total), countStyle: .file)). Open in the editor or VS Code for the full file.")
        }
        .font(.caption)
        .foregroundStyle(.secondary)
        .padding(.horizontal, Space.md).padding(.vertical, 4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .themedSurface(.surface, fallback: Color.secondary.opacity(0.08))
    }

    private func loadPreview(_ node: FileNode) {
        // Selecting another file leaves edit mode (unsaved edits are discarded --
        // the dirty dot + Save button flag that before a switch).
        editing = false
        editError = ""
        oversize = false
        previewNode = node
        previewLoading = true
        previewContent = nil
        editBuffer = ""
        editOriginal = ""
        highlighted = nil

        if isImageFile(node.name) {
            previewLoading = false
            previewContent = "(image)"
            return
        }

        if isPDFFile(node.name) {
            previewLoading = false
            previewContent = "(pdf)"
            return
        }

        if isBinaryFile(node.name) {
            previewLoading = false
            previewContent = nil
            return
        }

        let path = "\(workingDir)/\(node.relativePath)"
        // Markdown defaults to the rendered view (not the editor); the source
        // toggle enters editing. Everything else text opens editable.
        let wantsEditor = !(isMarkdownFile(node.name) && !showMarkdownSource)
        Task.detached(priority: .userInitiated) {
            let size = (try? FileManager.default
                .attributesOfItem(atPath: path)[.size] as? Int) ?? nil ?? 0
            let cap = FilesPaneView.inlineEditCap
            // Editable path: load the WHOLE file (a truncated edit buffer would
            // delete everything past the cap on save). Read-only path: 256KB is
            // plenty to preview.
            let readCap = (wantsEditor && size <= cap) ? cap : 256 * 1024
            guard let fh = FileHandle(forReadingAtPath: path) else {
                await MainActor.run { previewLoading = false; previewContent = nil }
                return
            }
            defer { try? fh.close() }
            let data = fh.readData(ofLength: readCap + 1)
            let text = String(data: data, encoding: .utf8)
            await MainActor.run {
                previewLoading = false
                if let text, wantsEditor, size <= cap {
                    editBuffer = text
                    editOriginal = text
                    editing = true
                } else {
                    // Rendered markdown, an oversize file, or undecodable bytes:
                    // read-only. Flag oversize so the header can nudge VS Code.
                    oversize = wantsEditor && size > cap
                    previewContent = text
                }
            }
        }
    }

    // FlatFileRow is one visible tree node tagged with its indentation depth.
    private struct FlatFileRow: Identifiable {
        let node: FileNode
        let depth: Int
        var id: String { node.id }
    }

    // flatVisibleRows walks the tree in display order and returns the CURRENTLY
    // VISIBLE nodes as a flat array -- a folder contributes its children only
    // when expanded. Building the array is cheap (structs, no views); the
    // LazyVStack then materializes views for on-screen rows only, so a huge
    // expanded tree no longer lays out every descendant at once. Replaces the
    // recursive AnyView(ForEach) treeRows that defeated LazyVStack virtualization.
    private func flatVisibleRows(_ nodes: [FileNode], depth: Int) -> [FlatFileRow] {
        var out: [FlatFileRow] = []
        for node in nodes {
            out.append(FlatFileRow(node: node, depth: depth))
            if node.isDirectory, expandedDirs.contains(node.id) {
                out.append(contentsOf: flatVisibleRows(node.children ?? [], depth: depth + 1))
            }
        }
        return out
    }

    private func dirRow(_ node: FileNode, depth: Int) -> some View {
        let expanded = expandedDirs.contains(node.id)
        return Button {
            withAnimation(Motion.animation(.easeInOut(duration: 0.15))) {
                if expanded {
                    expandedDirs.remove(node.id)
                } else {
                    expandedDirs.insert(node.id)
                }
            }
        } label: {
            HStack(spacing: Space.xs) {
                Image(systemName: expanded ? "chevron.down" : "chevron.right")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .frame(width: 12)
                Image(systemName: expanded ? "folder.fill" : "folder")
                    .font(.caption)
                    .foregroundStyle(node.isHidden ? Color.hiddenFile : Color.accentColor)
                Text(node.name)
                    .font(.callout)
                    .foregroundStyle(node.isHidden ? Color.hiddenFile : .primary)
                    .lineLimit(1)
                if let children = node.children {
                    Text("\(children.count)")
                        .font(.caption2)
                        .foregroundStyle(.tertiary)
                }
                Spacer()
                if let s = sizeLabel(node) {
                    Text(s)
                        .font(.caption2).monospacedDigit()
                        .foregroundStyle(.tertiary)
                }
            }
            .padding(.leading, CGFloat(depth) * 16 + 8)
            .padding(.vertical, 3)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private static let sizeFormatter: ByteCountFormatter = {
        let f = ByteCountFormatter()
        f.countStyle = .file
        return f
    }()

    /// A human file size for a row, or nil when sizes weren't gathered (the
    /// name-sorted fast path never stats, so nothing shows then -- sizes appear
    /// once you sort by Size or Date modified).
    private func sizeLabel(_ node: FileNode) -> String? {
        guard node.byteSize > 0 else { return nil }
        return FilesPaneView.sizeFormatter.string(fromByteCount: Int64(node.byteSize))
    }

    private func gitStatusDescription(_ node: FileNode) -> String? {
        guard let s = node.gitStatus else { return nil }
        if s.contains("M") { return "modified" }
        if s.contains("A") || s.contains("?") { return "untracked" }
        if s.contains("D") { return "deleted" }
        if s.contains("R") { return "renamed" }
        return nil
    }

    private func fileRow(_ node: FileNode, depth: Int) -> some View {
        let statusDesc = gitStatusDescription(node)
        return Button {
            openFile(node)
        } label: {
            HStack(spacing: Space.xs) {
                Color.clear.frame(width: 12)
                Image(systemName: node.icon)
                    .font(.caption)
                    .foregroundStyle(node.isHidden ? Color.hiddenFile : node.iconColor)
                    .accessibilityHidden(true)
                Text(node.name)
                    .font(.callout)
                    .foregroundStyle(node.isHidden ? Color.hiddenFile : .primary)
                    .lineLimit(1)
                if let sc = node.statusColor {
                    Circle().fill(sc).frame(width: 6, height: 6)
                        .accessibilityHidden(true)
                }
                Spacer()
                if let s = sizeLabel(node) {
                    Text(s)
                        .font(.caption2).monospacedDigit()
                        .foregroundStyle(.tertiary)
                }
            }
            .padding(.leading, CGFloat(depth) * 16 + 8)
            .padding(.vertical, 2)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(statusDesc != nil ? "\(node.name), \(statusDesc!)" : node.name)
        .contextMenu { fileContextMenu(node) }
    }

    // Tree and filtered rows share the same captured node/owner operations.
    private func fileContextMenu(_ node: FileNode) -> some View {
        Group {
            fileContextMenuItems(node)
            if !node.isDirectory {
                Divider()
                LinkOpenFileMenu(path: "\(workingDir)/\(node.relativePath)", route: filesLinkRoute,
                                 omitsRevealAndCopyPath: true)
            }
        }
    }

    /// Open With for a file row. Opening follows the same per-extension and
    /// global preferences as a chat file link; the Files pane's own row click
    /// (a preview in this pane) is unchanged.
    private var filesLinkRoute: LinkOpen.Route {
        LinkOpen.Route(
            openFile: { path, choice in
                FileLinkOpen.open(absPath: path, project: project, model: model, choice: choice, modifiers: [])
            },
            projectRoots: { LinkOpen.projectRoots(model: model, first: project) },
            flash: { model.flash($0) })
    }

    private func fileContextMenuItems(_ node: FileNode) -> some View {
        ContextMenuItems(entries: FileContextMenu.entries(for: .files) { action in
            switch action {
            case .openInVSCode:
                openInVSCode(node)
            case .revealInFinder:
                revealInFinder(node)
            case .copyPath:
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(
                    "\(workingDir)/\(node.relativePath)", forType: .string)
            case .copyPathLine, .copyMatchText, .newFile, .newFolder, .rename, .moveToTrash:
                break // Search-only and sidebar-only operations are not emitted here.
            }
        })
    }

    @ViewBuilder
    private func filteredRows(_ root: FileNode) -> some View {
        // Fuzzy-rank by relative path (fzf-style), best match first, so a
        // partial like "polfil" surfaces CommandemFiles.swift ahead of noise --
        // not an unordered substring filter.
        let all = flatFiles(root)
        let ranked = Fuzzy.rank(searchText, all.map { $0.relativePath }, limit: 200)
        let order = Dictionary(ranked.enumerated().map { ($0.element, $0.offset) },
                               uniquingKeysWith: { first, _ in first })
        let matches = all
            .filter { order[$0.relativePath] != nil }
            .sorted { (order[$0.relativePath] ?? 0) < (order[$1.relativePath] ?? 0) }
        if matches.isEmpty {
            Text("No matches for \"\(searchText)\"")
                .font(.callout).foregroundStyle(.secondary)
                .padding(Space.md)
        } else {
            ForEach(matches) { node in
                let filteredStatusDesc = gitStatusDescription(node)
                Button { openFile(node) } label: {
                    HStack(spacing: 6) {
                        Image(systemName: node.icon)
                            .font(.caption)
                            .foregroundStyle(node.iconColor)
                            .accessibilityHidden(true)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(node.name).font(.callout).lineLimit(1)
                            Text(node.relativePath)
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                        if let sc = node.statusColor {
                            Circle().fill(sc).frame(width: 6, height: 6)
                                .accessibilityHidden(true)
                        }
                        Spacer()
                    }
                    .padding(.horizontal, Space.sm).padding(.vertical, 3)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(filteredStatusDesc != nil
                    ? "\(node.name), \(filteredStatusDesc!)" : node.name)
                .contextMenu { fileContextMenu(node) }
            }
        }
    }

    private func flatFiles(_ node: FileNode) -> [FileNode] {
        var result: [FileNode] = []
        if !node.isDirectory { result.append(node) }
        for child in node.children ?? [] {
            result.append(contentsOf: flatFiles(child))
        }
        return result
    }

    private func openFile(_ node: FileNode) {
        loadPreview(node)
    }

    private func openInVSCode(_ node: FileNode) {
        openFileInVSCode("\(workingDir)/\(node.relativePath)") { model.flash($0) }
    }

    private func revealInFinder(_ node: FileNode) {
        let path = "\(workingDir)/\(node.relativePath)"
        NSWorkspace.shared.activateFileViewerSelecting(
            [URL(fileURLWithPath: path)])
    }

    private func languageForFile(_ name: String) -> String? {
        let ext = (name as NSString).pathExtension.lowercased()
        switch ext {
        case "swift": return "swift"
        case "go": return "go"
        case "py": return "python"
        case "js", "jsx": return "js"
        case "ts", "tsx": return "ts"
        case "sh", "bash", "zsh": return "bash"
        case "json": return "json"
        case "toml": return "toml"
        case "yaml", "yml": return "yaml"
        case "sql": return "sql"
        default: return nil
        }
    }
}

// Shared file-extension -> SF Symbol / Color mappings used by both
// FileNode (Files tab) and SearchPaneView (Search tab). Consolidated
// here so the two surfaces stay in lockstep.

func fileIconForExtension(_ path: String) -> String {
    let ext = (path as NSString).pathExtension.lowercased()
    switch ext {
    case "swift": return "swift"
    case "go": return "chevron.left.forwardslash.chevron.right"
    case "py": return "chevron.left.forwardslash.chevron.right"
    case "js", "ts", "jsx", "tsx": return "j.square"
    case "json", "toml", "yaml", "yml": return "gearshape"
    case "md", "txt", "rst": return "doc.text"
    case "png", "jpg", "jpeg", "gif", "svg", "webp": return "photo"
    case "sh", "bash", "zsh": return "terminal"
    case "html", "css": return "globe"
    case "lock": return "lock"
    default: return "doc"
    }
}

func fileColorForExtension(_ path: String) -> Color {
    let ext = (path as NSString).pathExtension.lowercased()
    switch ext {
    case "swift": return .orange
    case "go": return .cyan
    case "py": return .yellow
    case "js", "jsx": return .yellow
    case "ts", "tsx": return .blue
    case "md", "txt": return .secondary
    case "json", "toml", "yaml", "yml": return .purple
    default: return .secondary
    }
}

// openFileInVSCode opens a path in VS Code (`code --goto`). It surfaces a clear
// message when `code` isn't installed/on PATH instead of leaving the click a
// silent no-op: it always NSLogs (diagnosable in Console), and calls onError on
// the main thread for callers that can show it (model.flash). `/usr/bin/env`
// launches fine even when `code` is missing, so the failure shows up as a
// non-zero exit in the termination handler.
// openDirsInVSCode opens several project folders in ONE VS Code window -- a
// multi-root workspace -- so you can edit files across projects in the tool
// built for it. `code -n dir1 dir2 ...` adds every folder to a new window.
func openDirsInVSCode(_ dirs: [String], onError: ((String) -> Void)? = nil) {
    let real = dirs.filter { !$0.isEmpty }
    guard !real.isEmpty else { return }
    let p = Process()
    p.executableURL = URL(fileURLWithPath: "/usr/bin/env")
    p.arguments = ["code", "-n"] + real
    p.standardOutput = FileHandle.nullDevice
    p.standardError = FileHandle.nullDevice
    p.terminationHandler = { proc in
        guard proc.terminationStatus != 0 else { return }
        NSLog("commandem: 'Open in VS Code' (multi-root) failed (status %d)", proc.terminationStatus)
        if let onError {
            DispatchQueue.main.async {
                onError("Couldn't open in VS Code. Install the `code` command (VS Code → Shell Command: Install 'code' in PATH).")
            }
        }
    }
    do {
        try p.run()
    } catch {
        onError?("Couldn't launch VS Code (`code` not on PATH).")
    }
}

func openFileInVSCode(_ path: String, onError: ((String) -> Void)? = nil) {
    let p = Process()
    p.executableURL = URL(fileURLWithPath: "/usr/bin/env")
    p.arguments = ["code", "--goto", path]
    p.standardOutput = FileHandle.nullDevice
    p.standardError = FileHandle.nullDevice
    p.terminationHandler = { proc in
        guard proc.terminationStatus != 0 else { return }
        NSLog("commandem: 'Open in VS Code' failed (status %d) for %@", proc.terminationStatus, path)
        if let onError {
            DispatchQueue.main.async {
                onError("Couldn't open in VS Code. Install the `code` command (VS Code → Shell Command: Install 'code' in PATH).")
            }
        }
    }
    do {
        try p.run()
    } catch {
        NSLog("commandem: 'Open in VS Code' couldn't launch: %@", error.localizedDescription)
        onError?("Couldn't launch VS Code (`code` not on PATH).")
    }
}
