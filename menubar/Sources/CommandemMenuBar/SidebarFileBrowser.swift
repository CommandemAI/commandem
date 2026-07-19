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
    // Shares the Files-tab toggle key, so hidden/ignored visibility is one
    // consistent setting across both browsers.
    @AppStorage("commandem.files.showIgnored") private var showIgnored = false
    @State private var expandedDirs: Set<String> = []
    @State private var watcher: FSEventsWatcher?

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            searchField
            Divider()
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
                showIgnored.toggle()
            } label: {
                Image(systemName: showIgnored ? "eye.fill" : "eye.slash")
                    .foregroundStyle(showIgnored ? Color.accentColor : .secondary)
            }
            .buttonStyle(.borderless)
            .help(showIgnored
                  ? "Hiding disabled: showing .env, dotfiles, and ignored config"
                  : "Show hidden + ignored files (.env, dotfiles, gitignored config)")
            .accessibilityLabel("Toggle hidden and ignored files")
            .keyboardShortcut(".", modifiers: [.command, .shift])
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
        .background(.bar)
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
            .padding(.leading, CGFloat(depth) * 14 + 8).padding(.vertical, 3)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func fileRow(_ node: FileNode, depth: Int) -> some View {
        Button { onOpenFile(node.relativePath) } label: {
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
            .padding(.leading, CGFloat(depth) * 14 + 8).padding(.vertical, 2)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(node.name)
        .contextMenu {
            Button("Open in VS Code") {
                openFileInVSCode("\(workingDir)/\(node.relativePath)")
            }
            Button("Reveal in Finder") {
                NSWorkspace.shared.activateFileViewerSelecting(
                    [URL(fileURLWithPath: "\(workingDir)/\(node.relativePath)")])
            }
            Button("Copy Path") {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString("\(workingDir)/\(node.relativePath)", forType: .string)
            }
        }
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

// FilePaneView previews a single file inside a pane (PaneContent.file), so the
// sidebar file browser can show code/docs/images next to a chat or diff. It's a
// trimmed, standalone version of the Files tab's preview panel: image, rendered
// markdown (with a raw-source toggle), or syntax-highlighted text. Static (no
// streaming), so it adds no layout-cascade pressure to the split.
struct FilePaneView: View {
    let project: String
    let workingDir: String
    let relativePath: String
    var commandemPath: String?
    var onClose: () -> Void

    @State private var content: String?
    @State private var loading = true
    @State private var showMarkdownSource = false

    private var fullPath: String { "\(workingDir)/\(relativePath)" }
    private var fileName: String { (relativePath as NSString).lastPathComponent }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            body(for: relativePath)
        }
    }

    private var header: some View {
        HStack(spacing: 6) {
            Image(systemName: fileIconForExtension(fileName))
                .font(.caption).foregroundStyle(fileColorForExtension(fileName))
            Text(relativePath).font(.callout).lineLimit(1).truncationMode(.middle)
            Spacer()
            if fileIsMarkdown(fileName) {
                Button { showMarkdownSource.toggle() } label: {
                    Image(systemName: showMarkdownSource ? "doc.richtext" : "chevron.left.forwardslash.chevron.right")
                }
                .buttonStyle(.borderless)
                .help(showMarkdownSource ? "Show rendered markdown" : "Show raw source")
            }
            Button {
                openFileInVSCode(fullPath)
            } label: {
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
        }
        .padding(.horizontal, Space.sm).padding(.vertical, 5).background(.bar)
    }

    @ViewBuilder
    private func body(for _: String) -> some View {
        if loading {
            ProgressView().controlSize(.small)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .task(id: relativePath) { await load() }
        } else if fileIsImage(fileName) {
            imagePreview
        } else if let content {
            if fileIsMarkdown(fileName) && !showMarkdownSource {
                ScrollView {
                    MarkdownText(text: content,
                                 baseURL: URL(fileURLWithPath: fullPath).deletingLastPathComponent())
                        .padding(Space.md).frame(maxWidth: .infinity, alignment: .leading)
                }
            } else {
                ScrollView([.horizontal, .vertical]) {
                    Text(SyntaxHighlight.highlight(code: content, language: fileLanguage(fileName)))
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .padding(Space.sm).frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        } else {
            VStack(spacing: 6) {
                Image(systemName: "doc.questionmark").font(.largeTitle).foregroundStyle(.tertiary)
                Text(fileIsBinary(fileName) ? "Binary file (not previewable)" : "Unable to read file")
                    .font(.callout).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    @ViewBuilder
    private var imagePreview: some View {
        if let img = NSImage(contentsOfFile: fullPath) {
            ScrollView([.horizontal, .vertical]) {
                Image(nsImage: img).resizable().aspectRatio(contentMode: .fit)
                    .frame(maxWidth: 700, maxHeight: 700).padding(Space.sm)
            }
        } else {
            Text("Cannot render image").font(.callout).foregroundStyle(.secondary).padding(Space.sm)
        }
    }

    private func load() async {
        loading = true
        if fileIsImage(fileName) { content = "(image)"; loading = false; return }
        if fileIsBinary(fileName) { content = nil; loading = false; return }
        let path = fullPath
        let text: String? = await Task.detached(priority: .userInitiated) {
            guard let fh = FileHandle(forReadingAtPath: path) else { return nil }
            defer { try? fh.close() }
            let data = fh.readData(ofLength: 256 * 1024)
            return String(data: data, encoding: .utf8)
        }.value
        content = text
        loading = false
    }
}

// File-kind helpers shared by FilePaneView (the Files tab keeps its own private
// copies). Distinct names so they don't collide with those.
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
