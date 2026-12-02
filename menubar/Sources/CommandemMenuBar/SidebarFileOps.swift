import AppKit
import SwiftUI

// The sidebar file tree's edit operations: New File, New Folder, Rename and
// Move to Trash. Three layers, each small:
//   FileTreeTarget      what the owner right-clicked, captured at that moment
//   FileTreeOps         pure disk operations with name and root-escape checks
//   FileTreeActionModel the pending action; it holds the captured target and
//                       never re-reads the selection, so a selection that moves
//                       between the click and the action cannot redirect it
// File work runs off the main thread (Task.detached); a view body never touches disk.

/// The right-clicked row, frozen when the menu item is chosen. `root` is the
/// project working directory, `relativePath` is relative to it ("" is the root).
struct FileTreeTarget: Hashable {
    let root: String
    let relativePath: String
    let isDirectory: Bool

    var absolutePath: String {
        relativePath.isEmpty ? root : root + "/" + relativePath
    }

    /// Where a new item goes: the folder itself, or a file's parent.
    var containerRelativePath: String {
        isDirectory ? relativePath : (relativePath as NSString).deletingLastPathComponent
    }
}

enum FileTreeOps {
    enum Failure: Error, Equatable, LocalizedError {
        case invalidName(String)
        case exists(String)
        case outsideRoot
        case isRoot
        case missing
        case failed(String)

        var errorDescription: String? {
            switch self {
            case .invalidName(let why): return why
            case .exists(let name): return "\"\(name)\" already exists here."
            case .outsideRoot: return "That path is outside the project."
            case .isRoot: return "The project folder itself cannot be changed here."
            case .missing: return "That item no longer exists."
            case .failed(let why): return why
            }
        }
    }

    /// nil when the name is acceptable, else the reason it is not.
    static func validateName(_ raw: String) -> String? {
        let name = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if name.isEmpty { return "Enter a name." }
        if name.allSatisfy({ $0 == "." }) { return "A name cannot be only dots." }
        if name.contains("/") { return "A name cannot contain a slash." }
        if name.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) {
            return "A name cannot contain control characters."
        }
        if name.utf8.count > 255 { return "That name is too long." }
        return nil
    }

    private static func cleaned(_ raw: String) throws -> String {
        if let why = validateName(raw) { throw Failure.invalidName(why) }
        return raw.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// The project root with symlinks resolved.
    private static func resolvedRoot(_ target: FileTreeTarget) -> String {
        URL(fileURLWithPath: target.root).resolvingSymlinksInPath().standardizedFileURL.path
    }

    private static func inside(_ path: String, root: String) -> Bool {
        path == root || path.hasPrefix(root == "/" ? "/" : root + "/")
    }

    /// Resolves a relative folder to a real path and refuses anything that lands
    /// outside the project root once ".." and symlinks are followed.
    private static func resolveFolder(_ relative: String, in target: FileTreeTarget) throws -> URL {
        let root = resolvedRoot(target)
        let joined = relative.isEmpty ? root : root + "/" + relative
        let resolved = URL(fileURLWithPath: joined).resolvingSymlinksInPath().standardizedFileURL
        guard inside(resolved.path, root: root) else { throw Failure.outsideRoot }
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: resolved.path, isDirectory: &isDir), isDir.boolValue else {
            throw Failure.missing
        }
        return resolved
    }

    /// The item itself, located through its resolved parent so a symlink is
    /// acted on as a link and never followed out of the project.
    private static func resolveItem(_ target: FileTreeTarget) throws -> (parent: URL, url: URL) {
        guard !target.relativePath.isEmpty else { throw Failure.isRoot }
        let parentRel = (target.relativePath as NSString).deletingLastPathComponent
        let leaf = (target.relativePath as NSString).lastPathComponent
        guard leaf != "..", leaf != "." else { throw Failure.outsideRoot }
        let parent = try resolveFolder(parentRel, in: target)
        let url = parent.appendingPathComponent(leaf)
        guard itemExists(url) else { throw Failure.missing }
        return (parent, url)
    }

    private static func itemExists(_ url: URL) -> Bool {
        var st = stat()
        return lstat(url.path, &st) == 0   // also true for a dangling symlink
    }

    private static func relative(_ url: URL, root: String) -> String {
        String(url.path.dropFirst(root.count)).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
    }

    /// Creates a file or folder in `target`'s folder (or a file's parent).
    /// Returns the new item's path relative to the project root.
    static func create(in target: FileTreeTarget, name rawName: String, directory: Bool) throws -> String {
        let name = try cleaned(rawName)
        let folder = try resolveFolder(target.containerRelativePath, in: target)
        let url = folder.appendingPathComponent(name)
        guard !itemExists(url) else { throw Failure.exists(name) }
        if directory {
            do { try FileManager.default.createDirectory(at: url, withIntermediateDirectories: false) }
            catch { throw Failure.failed(error.localizedDescription) }
        } else {
            // O_EXCL: never overwrite, even if the name appears between the check and the create.
            let fd = open(url.path, O_WRONLY | O_CREAT | O_EXCL, 0o644)
            if fd < 0 { throw errno == EEXIST ? Failure.exists(name) : Failure.failed(String(cString: strerror(errno))) }
            close(fd)
        }
        return relative(url, root: resolvedRoot(target))
    }

    /// Renames in place. Returns the new path relative to the project root.
    static func rename(_ target: FileTreeTarget, to rawName: String) throws -> String {
        let name = try cleaned(rawName)
        let (parent, url) = try resolveItem(target)
        let old = url.lastPathComponent
        guard name != old else { throw Failure.invalidName("That is already its name.") }
        let dest = parent.appendingPathComponent(name)
        // A case-only change names the same file on a case-insensitive volume; that is allowed.
        if itemExists(dest), name.lowercased() != old.lowercased() { throw Failure.exists(name) }
        do { try FileManager.default.moveItem(at: url, to: dest) }
        catch { throw Failure.failed(error.localizedDescription) }
        return relative(dest, root: resolvedRoot(target))
    }

    /// Moves to the Trash through `trash` (FileManager.trashItem in production).
    /// There is no permanent-removal path.
    static func trash(_ target: FileTreeTarget, using trash: (URL) throws -> Void) throws {
        let (_, url) = try resolveItem(target)
        do { try trash(url) } catch { throw Failure.failed(error.localizedDescription) }
    }

    static func systemTrash(_ url: URL) throws {
        try FileManager.default.trashItem(at: url, resultingItemURL: nil)
    }
}

@MainActor
final class FileTreeActionModel: ObservableObject {
    enum Kind: Hashable { case newFile, newFolder, rename, trash }

    struct Pending: Hashable {
        let kind: Kind
        let target: FileTreeTarget
    }

    enum Outcome: Equatable {
        case created(String, isDirectory: Bool)
        case renamed(old: String, new: String)
        case trashed(String)
    }

    /// The highlighted row (relative path). Set by row clicks; never consulted by an action.
    @Published var selection: String?
    @Published private(set) var pending: Pending?
    @Published private(set) var error: String?

    var trasher: (URL) throws -> Void = FileTreeOps.systemTrash
    var onOutcome: (Outcome) -> Void = { _ in }

    /// The exact absolute path the Trash confirmation names, or nil.
    var trashPrompt: String? {
        guard let pending, pending.kind == .trash else { return nil }
        return pending.target.absolutePath
    }

    var nameFieldPending: Pending? {
        guard let pending, pending.kind != .trash else { return nil }
        return pending
    }

    func begin(_ kind: Kind, target: FileTreeTarget) {
        error = nil
        pending = Pending(kind: kind, target: target)
    }

    func cancel() {
        pending = nil
        error = nil
    }

    /// Commits the open name field against the target captured by `begin`.
    @discardableResult
    func commit(name: String) -> Task<Outcome?, Never> {
        guard let current = pending, current.kind != .trash else { return Task { nil } }
        if let why = FileTreeOps.validateName(name) {
            error = why
            return Task { nil }
        }
        let target = current.target
        let kind = current.kind
        return Task { [weak self] in
            let result: Result<Outcome, Error> = await Task.detached(priority: .userInitiated) {
                Result {
                    switch kind {
                    case .newFile:
                        return .created(try FileTreeOps.create(in: target, name: name, directory: false), isDirectory: false)
                    case .newFolder:
                        return .created(try FileTreeOps.create(in: target, name: name, directory: true), isDirectory: true)
                    case .rename:
                        return .renamed(old: target.relativePath, new: try FileTreeOps.rename(target, to: name))
                    case .trash:
                        throw FileTreeOps.Failure.failed("Not a name action.")
                    }
                }
            }.value
            return self?.finish(result, ifStill: current)
        }
    }

    /// Confirms the Trash prompt. The target is read here, synchronously, so a
    /// dismissal racing the button cannot swap it.
    @discardableResult
    func confirmTrash() -> Task<Outcome?, Never> {
        guard let current = pending, current.kind == .trash else { return Task { nil } }
        let target = current.target
        let trash = trasher
        return Task { [weak self] in
            let result: Result<Outcome, Error> = await Task.detached(priority: .userInitiated) {
                Result {
                    try FileTreeOps.trash(target, using: trash)
                    return .trashed(target.relativePath)
                }
            }.value
            return self?.finish(result, ifStill: current)
        }
    }

    private func finish(_ result: Result<Outcome, Error>, ifStill current: Pending) -> Outcome? {
        switch result {
        case .success(let outcome):
            if pending == current { pending = nil }
            error = nil
            if case .renamed(let old, let new) = outcome, selection == old { selection = new }
            if case .trashed(let rel) = outcome, selection == rel { selection = nil }
            onOutcome(outcome)
            return outcome
        case .failure(let failure):
            error = (failure as? LocalizedError)?.errorDescription ?? failure.localizedDescription
            return nil
        }
    }
}

/// The inline name field shown under the sidebar header while New File, New
/// Folder or Rename is open. Enter commits, Escape or Cancel closes it.
struct FileTreeNameBar: View {
    let pending: FileTreeActionModel.Pending
    let error: String?
    @State var name: String
    var onCommit: (String) -> Void
    var onCancel: () -> Void
    @FocusState private var focused: Bool

    init(pending: FileTreeActionModel.Pending, error: String?, initialName: String = "",
         onCommit: @escaping (String) -> Void, onCancel: @escaping () -> Void) {
        self.pending = pending
        self.error = error
        self._name = State(initialValue: initialName)
        self.onCommit = onCommit
        self.onCancel = onCancel
    }

    private var title: String {
        switch pending.kind {
        case .newFile: return "New file in \(folderLabel)"
        case .newFolder: return "New folder in \(folderLabel)"
        case .rename: return "Rename \((pending.target.relativePath as NSString).lastPathComponent)"
        case .trash: return ""
        }
    }

    private var folderLabel: String {
        let rel = pending.target.containerRelativePath
        return rel.isEmpty ? "project root" : rel
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.caption).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
            HStack(spacing: 6) {
                TextField("Name", text: $name)
                    .textFieldStyle(.roundedBorder).controlSize(.small)
                    .focused($focused)
                    .onSubmit { onCommit(name) }
                    .onExitCommand(perform: onCancel)
                    .accessibilityLabel("Name")
                Button("Cancel", action: onCancel).controlSize(.small)
                Button(pending.kind == .rename ? "Rename" : "Create") { onCommit(name) }
                    .controlSize(.small).keyboardShortcut(.defaultAction)
            }
            if let error {
                Text(error).font(.caption2).foregroundStyle(.red).lineLimit(2)
            }
        }
        .padding(.horizontal, 10).padding(.vertical, 6)
        .onAppear { focused = true }
    }
}
