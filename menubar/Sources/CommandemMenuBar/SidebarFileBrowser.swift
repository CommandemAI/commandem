import AppKit
import SwiftUI

// SidebarFileBrowser turns the project sidebar into a file browser for the
// selected project: the same git-aware tree the Files tab uses (CommandemFiles +
// buildTree), rendered compactly in the sidebar column. Clicking a file asks
// the window to preview it in a pane (onOpenFile -> PaneContent.file). It's a
// MODE the sidebar swaps into (the toolbar's folder toggle), not a new surface,
// so the project list and the file browser share one column.
struct SidebarFileBrowser: View {
    let project: String
    let workingDir: String
    var onOpenFile: (_ relativePath: String) -> Void
    var onBack: () -> Void

    @StateObject private var files = CommandemFiles()
    @State private var searchText = ""
    // Shared preference (Settings > Layout), default on: hidden/ignored files
    // visible across both browsers. Same key as the Files tab -> one setting.
    @AppStorage("commandem.files.showIgnored") private var showIgnored = true
    @State private var expandedDirs: Set<String> = []
    @State private var watcher: FSEventsWatcher?
    @StateObject private var edits = FileTreeActionModel()

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            searchField
            Divider()
            if let pending = edits.nameFieldPending {
                FileTreeNameBar(
                    pending: pending, error: edits.error,
                    initialName: pending.kind == .rename
                        ? (pending.target.relativePath as NSString).lastPathComponent : "",
                    onCommit: { edits.commit(name: $0) },
                    onCancel: { edits.cancel() })
                    .id(pending)
                Divider()
            }
            if let err = files.lastError {
                Text(err).font(.caption).foregroundStyle(.red).padding(Space.sm)
            }
            if let root = files.root {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        if searchText.isEmpty {
                            treeRows(root.children ?? [], depth: 0)
                        } else {
                            filteredRows(root)
                        }
                    }
                    .padding(.vertical, Space.xs)
                }
            } else if files.loading {
                ProgressView().controlSize(.small)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ContentUnavailableCompat(
                    title: "No files",
                    systemImage: "folder",
                    description: "Press refresh or open the project.")
            }
        }
        .task(id: workingDir) {
            await files.load(workingDir: workingDir, showIgnored: showIgnored)
            watcher?.stop()
            watcher = FSEventsWatcher(paths: [workingDir], debounce: 1.0) {
                Task { @MainActor in await files.load(workingDir: workingDir, showIgnored: showIgnored) }
            }
            watcher?.start()
        }
        .onChange(of: showIgnored) {
            Task { await files.load(workingDir: workingDir, showIgnored: showIgnored) }
        }
        .onDisappear { watcher?.stop(); watcher = nil }
        .onAppear { wireEdits() }
        .alert("Move to Trash?", isPresented: Binding(
            get: { edits.trashPrompt != nil },
            set: { if !$0 { edits.cancel() } })) {
            Button("Move to Trash", role: .destructive) { edits.confirmTrash() }
            Button("Cancel", role: .cancel) { edits.cancel() }
        } message: {
            Text(edits.trashPrompt ?? "")
        }
    }

    /// Outcome handling: refresh the tree, open a new file, keep expansion on a renamed folder.
    private func wireEdits() {
        edits.onOutcome = { outcome in
            switch outcome {
            case .created(let rel, let isDir):
                let parent = (rel as NSString).deletingLastPathComponent
                if !parent.isEmpty { expandedDirs.insert(parent) }
                if isDir { expandedDirs.insert(rel) }
                edits.selection = rel
                if !isDir { onOpenFile(rel) }
            case .renamed(let old, let new):
                expandedDirs = Set(expandedDirs.map { dir in
                    dir == old ? new : (dir.hasPrefix(old + "/") ? new + dir.dropFirst(old.count) : dir)
                })
            case .trashed(let rel):
                expandedDirs = expandedDirs.filter { $0 != rel && !$0.hasPrefix(rel + "/") }
            }
            Task { await files.load(workingDir: workingDir, showIgnored: showIgnored) }
        }
    }

    private var header: some View {
        HStack(spacing: 6) {
            Button(action: onBack) {
                Image(systemName: "chevron.left")
            }
            .buttonStyle(.borderless)
            .help("Back to projects")
            .accessibilityLabel("Back to projects")
            Image(systemName: "folder")
                .foregroundStyle(Color.accentColor)
            Text(project).font(.headline).lineLimit(1).truncationMode(.middle)
            Spacer()
            if files.loading { ProgressView().controlSize(.small) }
            Button {
                Task { await files.load(workingDir: workingDir, showIgnored: showIgnored) }
            } label: {
                Image(systemName: "arrow.clockwise")
            }
            .buttonStyle(.borderless)
            .help("Refresh")
            .accessibilityLabel("Refresh file tree")
            .keyboardShortcut("r", modifiers: .command)
        }
        .padding(.horizontal, 10).padding(.vertical, 7)
        .themedSurface(.surface, fallback: .bar)
    }

    private var searchField: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "magnifyingglass").foregroundStyle(.secondary).font(.caption)
            TextField("Filter files…", text: $searchText)
                .textFieldStyle(.plain).font(.callout)
            if !searchText.isEmpty {
                Button { searchText = "" } label: {
                    Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                }
                .buttonStyle(.borderless).accessibilityLabel("Clear filter")
            }
        }
        .padding(.horizontal, 10).padding(.vertical, 6)
    }

    private func treeRows(_ nodes: [FileNode], depth: Int) -> AnyView {
        AnyView(ForEach(nodes) { node in
            if node.isDirectory {
                dirRow(node, depth: depth)
                if expandedDirs.contains(node.id) {
                    treeRows(node.children ?? [], depth: depth + 1)
                }
            } else {
                fileRow(node, depth: depth)
            }
        })
    }

    private func dirRow(_ node: FileNode, depth: Int) -> some View {
        let expanded = expandedDirs.contains(node.id)
        return Button {
            edits.selection = node.relativePath
            withAnimation(Motion.animation(.easeInOut(duration: 0.15))) {
                if expanded { expandedDirs.remove(node.id) } else { expandedDirs.insert(node.id) }
            }
        } label: {
            HStack(spacing: Space.xs) {
                Image(systemName: expanded ? "chevron.down" : "chevron.right")
                    .font(.caption2).foregroundStyle(.secondary).frame(width: 11)
                Image(systemName: expanded ? "folder.fill" : "folder")
                    .font(.caption).foregroundStyle(Color.accentColor)
                Text(node.name).font(.callout).lineLimit(1)
                Spacer()
            }
            // Dot-folders (.git, .claude, ...) are hidden -- dim like dotfiles.
            .opacity(node.name.hasPrefix(".") ? 0.5 : 1)
            .padding(.leading, CGFloat(depth) * 14 + 8).padding(.vertical, 3)
            .background(edits.selection == node.relativePath ? Color.accentColor.opacity(0.15) : .clear)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .contextMenu { fileContextMenu(node) }
    }

    private func fileRow(_ node: FileNode, depth: Int) -> some View {
        Button { edits.selection = node.relativePath; onOpenFile(node.relativePath) } label: {
            HStack(spacing: Space.xs) {
                Color.clear.frame(width: 11)
                Image(systemName: node.icon).font(.caption).foregroundStyle(node.iconColor)
                    .accessibilityHidden(true)
                Text(node.name).font(.callout).lineLimit(1)
                if let sc = node.statusColor {
                    Circle().fill(sc).frame(width: 6, height: 6).accessibilityHidden(true)
                }
                Spacer()
            }
            // Dotfiles (.env, .gitignore, ...) are HIDDEN files -- dim them so
            // they read as background, not primary content (owner report).
            .opacity(node.name.hasPrefix(".") ? 0.5 : 1)
            .padding(.leading, CGFloat(depth) * 14 + 8).padding(.vertical, 2)
            .background(edits.selection == node.relativePath ? Color.accentColor.opacity(0.15) : .clear)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(node.name)
        .contextMenu { fileContextMenu(node) }
    }

    // Tree and filtered rows share the same captured node/owner operations.
    private func fileContextMenu(_ node: FileNode) -> some View {
        // The target is frozen here, from the row's own node, never from the selection.
        let target = FileTreeTarget(root: workingDir, relativePath: node.relativePath,
                                    isDirectory: node.isDirectory)
        return ContextMenuItems(entries: FileContextMenu.entries(for: .sidebar) { action in
            switch action {
            case .openInVSCode:
                openFileInVSCode("\(workingDir)/\(node.relativePath)")
            case .revealInFinder:
                NSWorkspace.shared.activateFileViewerSelecting(
                    [URL(fileURLWithPath: "\(workingDir)/\(node.relativePath)")])
            case .copyPath:
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString("\(workingDir)/\(node.relativePath)", forType: .string)
            case .newFile: edits.begin(.newFile, target: target)
            case .newFolder: edits.begin(.newFolder, target: target)
            case .rename: edits.begin(.rename, target: target)
            case .moveToTrash: edits.begin(.trash, target: target)
            case .copyPathLine, .copyMatchText:
                break // Search-only operations are not emitted for file rows.
            }
        })
    }

    @ViewBuilder
    private func filteredRows(_ root: FileNode) -> some View {
        let matches = flatFiles(root).filter {
            $0.name.localizedCaseInsensitiveContains(searchText) ||
            $0.relativePath.localizedCaseInsensitiveContains(searchText)
        }
        if matches.isEmpty {
            Text("No matches for \"\(searchText)\"")
                .font(.callout).foregroundStyle(.secondary).padding(Space.md)
        } else {
            ForEach(matches) { node in
                Button { onOpenFile(node.relativePath) } label: {
                    HStack(spacing: 6) {
                        Image(systemName: node.icon).font(.caption).foregroundStyle(node.iconColor)
                            .accessibilityHidden(true)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(node.name).font(.callout).lineLimit(1)
                            Text(node.relativePath).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                        }
                        Spacer()
                    }
                    .padding(.horizontal, Space.sm).padding(.vertical, 3).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(node.name)
                .contextMenu { fileContextMenu(node) }
            }
        }
    }

    private func flatFiles(_ node: FileNode) -> [FileNode] {
        var result: [FileNode] = []
        if !node.isDirectory { result.append(node) }
        for child in node.children ?? [] { result.append(contentsOf: flatFiles(child)) }
        return result
    }
}

// FilePaneView shows a single file inside a pane (PaneContent.file) so you can
// view -- and EDIT -- a file next to a chat or diff, or edit two files from two
// projects side by side (one per split pane). A text file opens in the same
// editable editor + Save (Cmd-S) as the Files tab; markdown renders by default
// with an "edit source" toggle; images render; binary/oversize stay read-only
// with a VS Code handoff. Static (no streaming), so it adds no layout-cascade
// pressure to the split.
struct FilePaneView: View {
    let project: String
    let workingDir: String
    let relativePath: String
    // Set by the window so a strip tap can re-target the pane (minor-edit
    // parity 2/5). nil in previews/fixtures -- the strip just won't switch.
    var onOpenBuffer: ((OpenBuffers.Buffer) -> Void)? = nil
    var commandemPath: String?
    var onClose: () -> Void
    /// Line to open at (1-based), for callers that have one. nil keeps the top.
    var initialLine: Int? = nil

    @State private var editBuffer = ""
    @State private var editOriginal = ""
    @State private var loading = true
    // The file loaded into an EDITABLE buffer (whole file, not truncated).
    @State private var editable = false
    // Text but too large to edit inline -> read-only preview + VS Code.
    @State private var oversize = false
    @State private var isBinary = false
    @State private var showMarkdownSource = false
    @State private var editError = ""
    @Environment(\.colorScheme) private var sidebarColorScheme
    // Change-highlighting (owner report 2026-07-28): the file's uncommitted
    // git diff, loaded alongside content; a Changes toggle in the header
    // swaps the view to a colored DiffText when the file has changes.
    // In-file find & replace (minor-edit parity 4/5): the editor ships find;
    // replace was the missing half for mechanical touch-ups, and a rename
    // shouldn't cost agent tokens.
    @State private var showReplace = false
    @State private var findText = ""
    @State private var replaceText = ""
    @State private var replaceNote = ""
    // Check-failure annotations (minor-edit parity 5/5): after `commandem
    // check`, failures that name THIS file are surfaced in the pane so the
    // did-my-edit-break-it loop closes without leaving the window.
    @State private var checkFindings: [CheckFinding] = []
    // A tapped finding (or the optional initialLine) asks the editor to jump
    // there; the editor consumes and clears it.
    @State private var findingsJump: Int?
    @State private var gitDiff = ""
    @State private var showChanges = false

    // The whole file is loaded when editing (a truncated buffer would DELETE
    // everything past the cap on save); mirrors the Files tab's inlineEditCap.
    private static let inlineEditCap = 2 * 1024 * 1024

    private var fullPath: String { "\(workingDir)/\(relativePath)" }
    private var fileName: String { (relativePath as NSString).lastPathComponent }
    private var dirty: Bool { editable && editBuffer != editOriginal }
    // Markdown shows rendered unless the source toggle is on.
    private var showingEditor: Bool { editable && !(fileIsMarkdown(fileName) && !showMarkdownSource) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            if !checkFindings.isEmpty {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(checkFindings) { f in
                        // Only an editor can jump; with none mounted a stored request would fire later.
                        Button { if showingEditor { findingsJump = f.line } } label: {
                            HStack(spacing: 5) {
                                Image(systemName: "exclamationmark.triangle.fill")
                                    .font(.caption2).foregroundStyle(StatusPalette.warn)
                                Text("line \(f.line)").font(.caption2.monospaced())
                                    .foregroundStyle(.secondary)
                                Text(f.message).font(.caption2).lineLimit(1)
                                Spacer()
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, Space.sm).padding(.vertical, 3)
                .background(StatusPalette.warn.opacity(0.08))
            }
            if showReplace, editable {
                HStack(spacing: 6) {
                    TextField("Find", text: $findText)
                    TextField("Replace with", text: $replaceText)
                    Button("Replace all") { replaceAll() }
                        .disabled(findText.isEmpty)
                    Button { showReplace = false; replaceNote = "" } label: {
                        Image(systemName: "xmark")
                    }
                    .buttonStyle(.borderless)
                }
                .textFieldStyle(.roundedBorder)
                .controlSize(.small)
                .padding(.horizontal, Space.sm).padding(.vertical, 4)
                if !replaceNote.isEmpty {
                    Text(replaceNote).font(.caption2).foregroundStyle(.secondary)
                        .padding(.horizontal, Space.sm)
                }
            }
            Color.clear.frame(height: 0)
                .onChange(of: editBuffer) { _ in
                    // Sweep found the original attached INSIDE the `if
                    // loading` branch, so the strip's dirty dot could only
                    // update while the file was still loading -- never for
                    // a real edit. Zero-size, always in the hierarchy.
                    OpenBuffers.shared.setDirty(project: project,
                                                path: relativePath, dirty)
                }
            OpenBuffersStrip(
                current: OpenBuffers.Buffer(project: project, path: relativePath),
                onOpen: { b in onOpenBuffer?(b) })
            Divider()
            if showChanges, !gitDiff.isEmpty {
                ScrollView { DiffText(raw: gitDiff).padding(Space.sm) }
            } else {
                content
            }
        }
    }

    private var header: some View {
        HStack(spacing: 6) {
            Image(systemName: fileIconForExtension(fileName))
                .font(.caption).foregroundStyle(fileColorForExtension(fileName))
            Text(relativePath).font(.callout).lineLimit(1).truncationMode(.middle)
            if dirty {
                Circle().fill(StatusPalette.warn).frame(width: 7, height: 7)
                    .help("Unsaved changes")
            }
            Spacer()
            Button {
                Task { await runCheckAnnotations() }
            } label: {
                Image(systemName: "checkmark.seal").font(.caption)
            }
            .buttonStyle(.borderless)
            .help("Run this project's checks and show failures for this file")
            if editable {
                Button {
                    showReplace.toggle()
                } label: {
                    Label("Replace", systemImage: "text.magnifyingglass")
                        .labelStyle(.titleAndIcon).font(.caption)
                }
                .buttonStyle(.borderless)
                .foregroundStyle(showReplace ? Color.accentColor : .secondary)
                .help("Find and replace in this file")
            }
            if !gitDiff.isEmpty {
                Button {
                    showChanges.toggle()
                } label: {
                    Label("Changes", systemImage: "plus.forwardslash.minus")
                        .labelStyle(.titleAndIcon).font(.caption)
                }
                .buttonStyle(.borderless)
                .foregroundStyle(showChanges ? Color.accentColor : .secondary)
                .help("Toggle this file's uncommitted changes (git diff)")
            }
            if showingEditor {
                Button { save() } label: { Image(systemName: "checkmark") }
                    .buttonStyle(.borderless)
                    .keyboardShortcut("s", modifiers: .command)
                    .help("Save (Cmd-S)").accessibilityLabel("Save")
                if dirty {
                    Button { editBuffer = editOriginal; editError = "" } label: { Text("Revert") }
                        .buttonStyle(.borderless).help("Discard unsaved changes")
                }
            }
            if fileIsMarkdown(fileName) && editable {
                Button { showMarkdownSource.toggle() } label: {
                    Image(systemName: showMarkdownSource ? "doc.richtext" : "pencil")
                }
                .buttonStyle(.borderless)
                .help(showMarkdownSource ? "Show rendered markdown" : "Edit source")
            }
            Button { openFileInVSCode(fullPath) } label: {
                Image(systemName: "arrow.up.right.square")
            }
            .buttonStyle(.borderless).help("Open in VS Code").accessibilityLabel("Open in VS Code")
            Button {
                NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: fullPath)])
            } label: {
                Image(systemName: "folder")
            }
            .buttonStyle(.borderless).help("Reveal in Finder").accessibilityLabel("Reveal in Finder")
            Button(action: onClose) { Image(systemName: "xmark.circle.fill") }
                .buttonStyle(.borderless).help("Close file pane").accessibilityLabel("Close file pane")
                .background {
                    if PreviewReturnVerification.enabled {
                        PreviewReturnCloseButtonProbe().allowsHitTesting(false)
                    }
                }
        }
        .padding(.horizontal, Space.sm).padding(.vertical, 5).themedSurface(.surface, fallback: .bar)
    }

    @ViewBuilder
    private var content: some View {
        if loading {
            ProgressView().controlSize(.small)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .task(id: relativePath) { await load() }
        } else if fileIsImage(fileName) {
            imagePreview
        } else if fileIsPDF(fileName) {
            // BEFORE the isBinary check: a PDF is binary, but it is also the
            // one binary format the app can genuinely display.
            //
            // The Files pane has rendered PDFs since dd32eed; this sidebar
            // browser did not, so the same file opened here dead-ended at
            // "Binary file (not editable)" -- including PDFs Commandem's own
            // agents produce. Two file viewers, one feature: the fix is to
            // reuse PDFPreview, not to add a second implementation.
            PDFPreview(url: URL(fileURLWithPath: fullPath),
                       isDark: sidebarColorScheme == .dark)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if isBinary {
            unreadable("Binary file (not editable)")
        } else if showingEditor {
            if !editError.isEmpty {
                Text(editError).font(.caption).foregroundStyle(.red)
                    .padding(.horizontal, Space.md).padding(.top, 6)
            }
            CommandemSourceEditor(text: $editBuffer,
                                  fileURL: URL(fileURLWithPath: fullPath),
                                  jumpLine: $findingsJump)
                .onAppear { if let l = initialLine { findingsJump = l } }
                .onDisappear { findingsJump = nil }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if fileIsMarkdown(fileName), !showMarkdownSource {
            ScrollView {
                MarkdownText(text: editBuffer,
                             baseURL: URL(fileURLWithPath: fullPath).deletingLastPathComponent())
                    .linkOpenRouted()
                    // Local images in the previewed document: only from inside this project.
                    .environment(\.transcriptMediaRoot, (workingDir as NSString).expandingTildeInPath)
                    .padding(Space.md).frame(maxWidth: .infinity, alignment: .leading)
            }
        } else if !editBuffer.isEmpty || oversize {
            VStack(spacing: 0) {
                if oversize {
                    Text("Large file - read only. Open in VS Code to edit.")
                        .font(.caption2).foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, Space.sm).padding(.top, 4)
                }
                // Audit #1: this rendered up to the FULL 2MB read buffer as
                // one highlighted Text -- 8x the original Files freeze. The
                // layout budget is what one Text lays out; slice first,
                // highlight the slice.
                let sl = DisplaySlice.head(editBuffer)
                if sl.hidden > 0 {
                    Text("Showing the first \(sl.shown.count) of \(editBuffer.count) chars. Open in VS Code for the rest.")
                        .font(.caption2).foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, Space.sm).padding(.top, 2)
                }
                ScrollView([.horizontal, .vertical]) {
                    Text(SyntaxHighlight.highlight(code: String(sl.shown), language: fileLanguage(fileName)))
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .padding(Space.sm).frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        } else {
            unreadable("Unable to read file")
        }
    }

    private func unreadable(_ msg: String) -> some View {
        VStack(spacing: 6) {
            Image(systemName: "doc.questionmark").font(.largeTitle).foregroundStyle(.tertiary)
            Text(msg).font(.callout).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    @ViewBuilder
    private var imagePreview: some View {
        if let img = NSImage(contentsOfFile: fullPath) {
            ScrollView([.horizontal, .vertical]) {
                Image(nsImage: img).resizable().aspectRatio(contentMode: .fit)
                    .frame(maxWidth: 700, maxHeight: 700).padding(Space.sm)  // bounded-scroller: caps ONE Image inside the scroller, cheap to measure
            }
        } else {
            Text("Cannot render image").font(.callout).foregroundStyle(.secondary).padding(Space.sm)
        }
    }

    private func load() async {
        OpenBuffers.shared.touch(project: project, path: relativePath)
        // Fetch the file's uncommitted diff in parallel with content (the
        // sanctioned read-only git side-channel). Empty when clean/untracked
        // -- the Changes toggle only appears when there is something to show.
        Task {
            let r = await CommandemExec.captureRaw(
                binary: "/usr/bin/git",
                args: ["--no-optional-locks", "diff", "--", relativePath], cwd: workingDir)
            gitDiff = r.output
            if gitDiff.isEmpty { showChanges = false }
        }
        loading = true
        editable = false; oversize = false; isBinary = false; editError = ""
        if fileIsImage(fileName) { loading = false; return }
        if fileIsBinary(fileName) { isBinary = true; loading = false; return }
        let path = fullPath
        let cap = Self.inlineEditCap
        // Load the WHOLE file (up to the cap) so an edit+save can't truncate it.
        let result: (text: String?, size: Int) = await Task.detached(priority: .userInitiated) {
            let size = ((try? FileManager.default.attributesOfItem(atPath: path)[.size]) as? Int) ?? 0
            guard let fh = FileHandle(forReadingAtPath: path) else { return (nil, size) }
            defer { try? fh.close() }
            let data = fh.readData(ofLength: cap + 1)
            return (String(data: data, encoding: .utf8), size)
        }.value
        if let text = result.text {
            editBuffer = text
            editOriginal = text
            // Editable only if it fits the cap; otherwise read-only preview.
            editable = result.size <= cap
            oversize = result.size > cap
        }
        loading = false
    }

    // replaceAll edits the BUFFER only -- the existing Save/Revert controls
    // stay the commit point, so a bad replace is one Revert away and never
    // touches disk on its own.
    /// runCheckAnnotations runs the project's check and keeps the failures
    /// that name THIS file. Parsed with the near-universal `path:line:col:
    /// message` shape (go vet/test, eslint, ruff, tsc, swiftc all emit it);
    /// anything else is ignored rather than guessed at.
    private func runCheckAnnotations() async {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["check", project])
        checkFindings = CheckFinding.parse(r.combined, forFile: relativePath)
    }

    private func replaceAll() {
        guard !findText.isEmpty else { return }
        let before = editBuffer
        let after = before.replacingOccurrences(of: findText, with: replaceText)
        if before == after {
            replaceNote = "No matches for \(findText)."
            return
        }
        let n = before.components(separatedBy: findText).count - 1
        editBuffer = after
        replaceNote = "Replaced \(n) occurrence\(n == 1 ? "" : "s") -- Save to write, Revert to undo."
    }

    private func save() {
        do {
            try editBuffer.write(toFile: fullPath, atomically: true, encoding: .utf8)
            editOriginal = editBuffer
            editError = ""
        } catch {
            editError = "Save failed: \(error.localizedDescription)"
        }
    }
}

// File-kind helpers shared by FilePaneView (the Files tab keeps its own private
// copies). Distinct names so they don't collide with those.
func fileIsPDF(_ name: String) -> Bool {
    (name as NSString).pathExtension.lowercased() == "pdf"
}

func fileIsImage(_ name: String) -> Bool {
    let ext = (name as NSString).pathExtension.lowercased()
    return ["png", "jpg", "jpeg", "gif", "svg", "webp", "tiff", "bmp", "ico", "heic"].contains(ext)
}

func fileIsMarkdown(_ name: String) -> Bool {
    let ext = (name as NSString).pathExtension.lowercased()
    return ["md", "markdown", "mdx"].contains(ext)
}

func fileIsBinary(_ name: String) -> Bool {
    let ext = (name as NSString).pathExtension.lowercased()
    return ["png", "jpg", "jpeg", "gif", "webp", "tiff", "bmp", "ico", "heic", "pdf",
            "zip", "gz", "tar", "dmg", "exe", "dylib", "so", "a", "o", "class", "jar",
            "woff", "woff2", "ttf", "otf", "mp3", "mp4", "mov", "avi", "wav"].contains(ext)
}

func fileLanguage(_ name: String) -> String? {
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


// CheckFinding: one `path:line[:col]: message` failure from a check run,
// filtered to a single file. Pure parser so the shape is unit-testable
// (the formats agree across go/eslint/ruff/tsc/swiftc, which is why this
// needs no per-tool plugin).
struct CheckFinding: Identifiable, Equatable {
    let line: Int
    let message: String
    var id: String { "\(line):\(message)" }

    static func parse(_ output: String, forFile rel: String) -> [CheckFinding] {
        let base = (rel as NSString).lastPathComponent
        var out: [CheckFinding] = []
        for raw in output.split(separator: "\n") {
            let l = String(raw)
            guard l.contains(rel) || l.contains(base) else { continue }
            // Split on ':' and find the first numeric field after the path.
            let parts = l.split(separator: ":", maxSplits: 4, omittingEmptySubsequences: false)
            guard parts.count >= 3 else { continue }
            var lineNo: Int?
            var msgIdx = 0
            for (i, p) in parts.enumerated() where i > 0 {
                if let n = Int(p.trimmingCharacters(in: .whitespaces)) {
                    lineNo = n
                    msgIdx = i + 1
                    break
                }
            }
            guard let ln = lineNo, msgIdx < parts.count else { continue }
            var msg = parts[msgIdx...].joined(separator: ":").trimmingCharacters(in: .whitespaces)
            if let n = Int(msg.prefix(while: { $0.isNumber })), n > 0,
               msg.first?.isNumber == true {
                // The numeric field was the column; the message follows.
                msg = msg.drop(while: { $0.isNumber || $0 == ":" })
                    .trimmingCharacters(in: .whitespaces)
            }
            if !msg.isEmpty {
                out.append(CheckFinding(line: ln, message: msg))
            }
        }
        return out
    }
}
