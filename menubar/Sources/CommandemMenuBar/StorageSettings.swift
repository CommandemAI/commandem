import Foundation
import SwiftUI

// Settings > Storage: what Commandem keeps on disk, how big it is, and a way to
// clean it up. The logic is pure and root-injected so tests use a fixture
// directory. Sizes are measured and folders cleared off the main actor; the
// view only renders a finished report.
//
// Deletion is fenced: a target must resolve to a folder inside the support
// subfolder it belongs to, a symlink is never followed (neither when measuring
// nor when clearing), and anything outside is refused.

struct StorageEntry: Identifiable, Equatable, Sendable {
    /// Folder name under its category (a slug for Design drafts).
    let key: String
    let title: String
    let bytes: Int
    let files: Int
    var id: String { key }
}

struct StorageCategory: Identifiable, Equatable, Sendable {
    enum Kind: String, Sendable { case designDrafts, library, chatPreviews }
    let kind: Kind
    let title: String
    let bytes: Int
    let files: Int
    /// The caps currently enforced, in plain words.
    let limits: String
    /// Design drafts only: one row per project.
    let children: [StorageEntry]
    var id: String { kind.rawValue }
}

struct StorageReport: Equatable, Sendable {
    let categories: [StorageCategory]
    var totalBytes: Int { categories.reduce(0) { $0 + $1.bytes } }
}

enum StorageInventory {
    /// The three folders, relative to a support directory.
    struct Layout: Sendable {
        let supportDir: URL
        var designRoot: URL { supportDir.appendingPathComponent("design", isDirectory: true) }
        var draftsRoot: URL { designRoot.appendingPathComponent("projects", isDirectory: true) }
        var libraryRoot: URL { designRoot.appendingPathComponent("library", isDirectory: true) }
        var previewsRoot: URL { supportDir.appendingPathComponent(TranscriptPreviewStore.folderName, isDirectory: true) }

        static var live: Layout { Layout(supportDir: CommandemSupportDir.resolved) }
    }

    enum Target: Equatable, Sendable {
        case designProject(key: String)
        case allDesignDrafts
        case library
        case chatPreviews
    }

    static func megabytes(_ bytes: Int) -> String { "\(bytes / (1024 * 1024)) MB" }

    static func limitsText(_ kind: StorageCategory.Kind) -> String {
        switch kind {
        case .designDrafts:
            let c = DesignCaps.project
            return "Each project keeps up to \(c.maxFiles) images and \(megabytes(c.maxBytes))."
        case .library:
            let c = DesignCaps.library
            return "Up to \(c.maxFiles) images and \(megabytes(c.maxBytes)); the oldest go first."
        case .chatPreviews:
            return "Up to \(TranscriptPreviewStore.defaultFileLimit) files and "
                + "\(megabytes(TranscriptPreviewStore.defaultByteLimit)); the oldest go first."
        }
    }

    // MARK: Measuring (never follows a symlink)

    /// Regular files under `url`, counted by lstat. A symlink contributes
    /// nothing and is not entered.
    static func measure(_ url: URL) -> (bytes: Int, files: Int) {
        var bytes = 0, files = 0
        guard let names = try? FileManager.default.contentsOfDirectory(atPath: url.path) else { return (0, 0) }
        for name in names {
            let child = url.appendingPathComponent(name)
            var st = stat()
            guard lstat(child.path, &st) == 0 else { continue }
            switch st.st_mode & S_IFMT {
            case S_IFREG: bytes += Int(st.st_size); files += 1
            case S_IFDIR:
                let inner = measure(child)
                bytes += inner.bytes; files += inner.files
            default: break
            }
        }
        return (bytes, files)
    }

    static func report(_ layout: Layout) -> StorageReport {
        var projects: [StorageEntry] = []
        if let dirs = try? FileManager.default.contentsOfDirectory(atPath: layout.draftsRoot.path) {
            for dir in dirs.sorted() {
                let url = layout.draftsRoot.appendingPathComponent(dir, isDirectory: true)
                var st = stat()
                guard lstat(url.path, &st) == 0, (st.st_mode & S_IFMT) == S_IFDIR else { continue }
                let size = measure(url)
                let name = DesignFiles.readIndexName(at: url.appendingPathComponent("draft.json")) ?? dir
                projects.append(StorageEntry(key: dir, title: name, bytes: size.bytes, files: size.files))
            }
        }
        let drafts = StorageCategory(
            kind: .designDrafts, title: "Design drafts",
            bytes: projects.reduce(0) { $0 + $1.bytes }, files: projects.reduce(0) { $0 + $1.files },
            limits: limitsText(.designDrafts), children: projects)
        let lib = measure(layout.libraryRoot)
        let library = StorageCategory(kind: .library, title: "Design reference library", bytes: lib.bytes,
                                      files: lib.files, limits: limitsText(.library), children: [])
        let prev = measure(layout.previewsRoot)
        let previews = StorageCategory(kind: .chatPreviews, title: "Chat image previews", bytes: prev.bytes,
                                       files: prev.files, limits: limitsText(.chatPreviews), children: [])
        return StorageReport(categories: [drafts, library, previews])
    }

    // MARK: Clearing (fenced)

    /// Resolves `url` and requires it to sit strictly inside `base`. A symlink
    /// at `url` itself, or a base that does not resolve, refuses.
    static func isInside(_ url: URL, base: URL) -> Bool {
        var st = stat()
        guard lstat(url.path, &st) == 0, (st.st_mode & S_IFMT) == S_IFDIR else { return false }
        let resolvedBase = base.resolvingSymlinksInPath().standardizedFileURL.path
        let resolved = url.resolvingSymlinksInPath().standardizedFileURL.path
        return resolved.hasPrefix(resolvedBase + "/")
    }

    /// Deletes one folder, but only if it is inside `base`. Returns false on refusal.
    @discardableResult
    static func removeFolder(_ url: URL, within base: URL) -> Bool {
        guard isInside(url, base: base) else { return false }
        do { try FileManager.default.removeItem(at: url); return true } catch { return false }
    }

    /// Empties a category folder, keeping the folder. Each child is removed on
    /// its own; a symlink child is unlinked, never followed.
    static func removeContents(of folder: URL, within base: URL) -> Bool {
        let resolvedBase = base.resolvingSymlinksInPath().standardizedFileURL.path
        guard folder.resolvingSymlinksInPath().standardizedFileURL.path.hasPrefix(resolvedBase) else { return false }
        var st = stat()
        guard lstat(folder.path, &st) == 0, (st.st_mode & S_IFMT) == S_IFDIR else { return true }
        for name in (try? FileManager.default.contentsOfDirectory(atPath: folder.path)) ?? [] {
            try? FileManager.default.removeItem(at: folder.appendingPathComponent(name))
        }
        return true
    }

    @discardableResult
    static func clear(_ target: Target, layout: Layout) -> Bool {
        switch target {
        case .designProject(let key):
            guard !key.isEmpty, !key.contains("/"), key != "..", key != "." else { return false }
            return removeFolder(layout.draftsRoot.appendingPathComponent(key, isDirectory: true), within: layout.draftsRoot)
        case .allDesignDrafts:
            return removeContents(of: layout.draftsRoot, within: layout.designRoot)
        case .library:
            return removeContents(of: layout.libraryRoot, within: layout.designRoot)
        case .chatPreviews:
            return removeContents(of: layout.previewsRoot, within: layout.supportDir)
        }
    }
}

extension DesignFiles {
    /// The project name saved in a draft index, without quarantining on a bad read.
    static func readIndexName(at url: URL) -> String? {
        guard let data = try? Data(contentsOf: url),
              let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let name = object["project"] as? String, !name.isEmpty else { return nil }
        return name
    }
}

// MARK: View model and view

@MainActor
final class StorageModel: ObservableObject {
    struct Request: Identifiable {
        let id = UUID()
        let target: StorageInventory.Target
        let title: String
        let detail: String
        let projectName: String?
    }

    @Published private(set) var report: StorageReport?
    @Published var pending: Request?
    private let layout: StorageInventory.Layout?

    init(layout: StorageInventory.Layout? = .live) { self.layout = layout }

    /// Fixture-only: a fixed report, no disk.
    init(previewReport: StorageReport) {
        layout = nil
        report = previewReport
    }

    func refresh() async {
        guard let layout else { return }
        report = await Task.detached { StorageInventory.report(layout) }.value
    }

    func confirm(_ target: StorageInventory.Target) {
        guard let report else { return }
        func size(_ bytes: Int, _ files: Int) -> String {
            "\(ByteCountFormatter.string(fromByteCount: Int64(bytes), countStyle: .file)), \(files) file\(files == 1 ? "" : "s")"
        }
        switch target {
        case .designProject(let key):
            guard let entry = report.categories.first(where: { $0.kind == .designDrafts })?
                .children.first(where: { $0.key == key }) else { return }
            pending = Request(target: target, title: "Clear the Design draft for \(entry.title)?",
                              detail: "This deletes its saved images, regions and notes (\(size(entry.bytes, entry.files))). It cannot be undone.",
                              projectName: entry.title)
        case .allDesignDrafts:
            let c = report.categories.first { $0.kind == .designDrafts }
            pending = Request(target: target, title: "Clear all Design drafts?",
                              detail: "This deletes the saved drafts of every project (\(size(c?.bytes ?? 0, c?.files ?? 0))). It cannot be undone.",
                              projectName: nil)
        case .library:
            let c = report.categories.first { $0.kind == .library }
            pending = Request(target: target, title: "Clear the Design reference library?",
                              detail: "This deletes every shared reference image and the design tokens file (\(size(c?.bytes ?? 0, c?.files ?? 0))). Projects that already used one keep their own copy.",
                              projectName: nil)
        case .chatPreviews:
            let c = report.categories.first { $0.kind == .chatPreviews }
            pending = Request(target: target, title: "Clear chat image previews?",
                              detail: "This deletes the kept previews of tool result images (\(size(c?.bytes ?? 0, c?.files ?? 0))). Old chats then show a placeholder for those images.",
                              projectName: nil)
        }
    }

    func perform(_ request: Request) async {
        pending = nil
        if let layout {
            let target = request.target
            _ = await Task.detached { StorageInventory.clear(target, layout: layout) }.value
        }
        switch request.target {
        case .designProject: if let name = request.projectName { DesignDraftRegistry.shared.forget(name) }
        case .allDesignDrafts: DesignDraftRegistry.shared.forgetAll()
        case .library: await DesignLibraryModel.shared.reload()
        case .chatPreviews: break
        }
        await refresh()
    }
}

struct StorageSettingsSection: View {
    @StateObject private var model: StorageModel
    @State private var expanded = false

    /// `startExpanded` is for the snapshot fixture.
    @MainActor
    init(model: StorageModel? = nil, startExpanded: Bool = false) {
        _model = StateObject(wrappedValue: model ?? StorageModel())
        _expanded = State(initialValue: startExpanded)
    }

    private func sizeText(_ bytes: Int) -> String { ByteCountFormatter.string(fromByteCount: Int64(bytes), countStyle: .file) }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let report = model.report {
                ForEach(report.categories) { category in
                    categoryView(category)
                    Divider()
                }
                HStack {
                    Text("Total").bold()
                    Spacer()
                    Text(sizeText(report.totalBytes)).monospacedDigit()
                        .accessibilityIdentifier("storage.total")
                }
            } else {
                Text("Calculating…").foregroundStyle(.secondary)
            }
        }
        .task { await model.refresh() }
        .confirmationDialog(model.pending?.title ?? "", isPresented: Binding(
            get: { model.pending != nil }, set: { if !$0 { model.pending = nil } }), presenting: model.pending) { request in
            Button("Delete", role: .destructive) { Task { await model.perform(request) } }
            Button("Cancel", role: .cancel) { model.pending = nil }
        } message: { Text($0.detail) }
    }

    @ViewBuilder private func categoryView(_ category: StorageCategory) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(category.title).bold()
                Spacer()
                Text(sizeText(category.bytes)).monospacedDigit().foregroundStyle(.secondary)
                Button("Clear all") { model.confirm(target(for: category.kind)) }
                    .disabled(category.bytes == 0 && category.files == 0)
                    .accessibilityLabel("Clear all \(category.title)")
            }
            Text(category.limits).font(.caption).foregroundStyle(.secondary)
            if !category.children.isEmpty {
                DisclosureGroup("By project (\(category.children.count))", isExpanded: $expanded) {
                    ForEach(category.children) { child in
                        HStack {
                            Text(child.title).lineLimit(1)
                            Spacer()
                            Text(sizeText(child.bytes)).monospacedDigit().foregroundStyle(.secondary)
                            Button("Clear") { model.confirm(.designProject(key: child.key)) }
                                .accessibilityLabel("Clear the Design draft for \(child.title)")
                        }
                    }
                }
            }
        }
    }

    private func target(for kind: StorageCategory.Kind) -> StorageInventory.Target {
        switch kind {
        case .designDrafts: return .allDesignDrafts
        case .library: return .library
        case .chatPreviews: return .chatPreviews
        }
    }
}
