import Combine
import Foundation

/// File references in a note ("AppUpdateWatch.swift:140", "docs/testing.md"): which ones are links, and
/// what a click opens.
///
/// TRIGGER: re-audit 2026-11-13. A note is written by another agent, so its text is untrusted, and the
/// opener took any absolute or `~` path and accepted `../`: a note could name a file anywhere on the Mac
/// and the click opened it.
/// RULE NOW: a reference resolves ONLY to an existing file inside the chat's project directory.
///   - `~` paths, absolute paths outside the project and any `..` that climbs out are rejected lexically;
///   - what is left must be a file the project's index knows (tracked, or untracked and not ignored);
///   - at click time the target is resolved through symlinks and must still sit inside the project.
/// A reference that does not resolve is drawn as plain code text, not a link (TranscriptDoc.linkFileRefs).
///
/// A render path must not search a tree, so the builder asks an in-memory INDEX (one bounded
/// `git ls-files` per project, off the main thread, refreshed at most once a minute when a reference
/// misses). Until the index lands a reference is plain text; when it lands `Epoch` changes, which re-keys
/// the note fragments so the links appear. A folder that is not a git work tree has no index and no links.
enum NoteFileRefs {
    /// The files of one project, as project-relative paths.
    struct Index: Equatable {
        let paths: Set<String>
        let byName: [String: [String]]

        init(_ files: [String]) {
            paths = Set(files)
            var names: [String: [String]] = [:]
            for f in files { names[(f as NSString).lastPathComponent, default: []].append(f) }
            byName = names
        }
    }

    /// Changes when an index lands or changes. The transcript views observe it and carry the value in
    /// their style, so a landed index rebuilds the notes once.
    final class Epoch: ObservableObject {
        static let shared = Epoch()
        @Published fileprivate(set) var value = 0
    }

    static let refreshAfter: TimeInterval = 60
    static let indexLimit = 60_000

    private static let lock = NSLock()
    nonisolated(unsafe) private static var indexes: [String: (index: Index, at: Date)] = [:]
    nonisolated(unsafe) private static var loading: Set<String> = []
    nonisolated(unsafe) private static var epochValue = 0

    /// The current epoch, readable from any thread (the style constructor reads it).
    static var epoch: Int { lock.lock(); defer { lock.unlock() }; return epochValue }

    // MARK: Pure resolution

    /// "a/./b/../c" as components, or nil when a `..` climbs above the start.
    static func normalized(_ path: String) -> [String]? {
        var out: [String] = []
        for part in path.split(separator: "/", omittingEmptySubsequences: true) {
            if part == "." { continue }
            if part == ".." {
                guard !out.isEmpty else { return nil }
                out.removeLast()
            } else {
                out.append(String(part))
            }
        }
        return out
    }

    /// The project directory as an absolute path with no trailing slash.
    static func canonicalRoot(_ root: String) -> String? {
        let expanded = (root as NSString).expandingTildeInPath
        guard expanded.hasPrefix("/"), let parts = normalized(expanded), !parts.isEmpty else { return nil }
        return "/" + parts.joined(separator: "/")
    }

    /// The project-relative path a reference names, by text alone: nil for `~`, for an absolute path outside
    /// `root`, and for any `..` that leaves the project.
    static func relativePath(_ ref: String, root: String) -> String? {
        let raw = TranscriptDoc.fileRefPath(ref)
        guard !raw.isEmpty, !raw.hasPrefix("~"), !raw.contains("\0"), let base = canonicalRoot(root) else { return nil }
        guard let parts = normalized(raw), !parts.isEmpty else { return nil }
        if raw.hasPrefix("/") {
            let rootParts = base.split(separator: "/").map(String.init)
            guard parts.count > rootParts.count, Array(parts.prefix(rootParts.count)) == rootParts else { return nil }
            return parts.dropFirst(rootParts.count).joined(separator: "/")
        }
        return parts.joined(separator: "/")
    }

    /// The indexed file a reference names, or nil. A reference with a directory part must match a whole
    /// path or a whole path suffix; a bare file name matches the closest file of that name.
    static func resolve(_ ref: String, root: String, index: Index) -> String? {
        guard let rel = relativePath(ref, root: root) else { return nil }
        if index.paths.contains(rel) { return rel }
        // An absolute path names one exact file: no search.
        if TranscriptDoc.fileRefPath(ref).hasPrefix("/") { return nil }
        let name = (rel as NSString).lastPathComponent
        guard let candidates = index.byName[name] else { return nil }
        let ranked = rank(candidates, for: rel)
        guard let best = ranked.first else { return nil }
        if rel.contains("/"), !best.hasSuffix("/" + rel) { return nil }
        return best
    }

    /// Pure ranking, for tests: a candidate that ends with the whole reference outranks one that only
    /// shares the file name; ties go to the shorter path.
    nonisolated static func rank(_ files: [String], for path: String) -> [String] {
        let name = (path as NSString).lastPathComponent
        func score(_ f: String) -> Int {
            if f == path { return 3 }
            if f.hasSuffix("/" + path) { return 2 }
            return (f as NSString).lastPathComponent == name ? 1 : 0
        }
        return files.filter { score($0) > 0 }.sorted {
            let a = score($0), b = score($1)
            if a != b { return a > b }
            if $0.count != $1.count { return $0.count < $1.count }
            return $0 < $1
        }
    }

    // MARK: Render time (no file system access)

    /// The project-relative file `ref` links to, or nil for plain text. A dictionary lookup; a missing or
    /// old index is requested in the background and answers on a later build.
    static func resolveForRender(_ ref: String, root: String?) -> String? {
        guard let root, let base = canonicalRoot(root) else { return nil }
        lock.lock()
        let entry = indexes[base]
        lock.unlock()
        let hit = entry.flatMap { resolve(ref, root: base, index: $0.index) }
        if entry == nil || (hit == nil && Date().timeIntervalSince(entry!.at) > refreshAfter) {
            requestIndex(base)
        }
        return hit
    }

    private static func requestIndex(_ base: String) {
        lock.lock()
        let fresh = loading.insert(base).inserted
        lock.unlock()
        guard fresh else { return }
        DispatchQueue.global(qos: .utility).async {
            let built = buildIndex(root: base)
            store(built ?? Index([]), root: base)
            lock.lock(); loading.remove(base); lock.unlock()
        }
    }

    /// Installs an index and bumps the epoch when it changed what is known.
    static func store(_ index: Index, root: String) {
        guard let base = canonicalRoot(root) else { return }
        lock.lock()
        let changed = indexes[base]?.index != index
        indexes[base] = (index, Date())
        if changed { epochValue &+= 1 }
        let value = epochValue
        lock.unlock()
        guard changed else { return }
        if Thread.isMainThread { Epoch.shared.value = value } else {
            DispatchQueue.main.async { Epoch.shared.value = value }
        }
    }

    #if DEBUG
    static func resetForTesting() {
        lock.lock(); indexes = [:]; loading = []; lock.unlock()
    }
    #endif

    /// The project's files: tracked, plus untracked files git does not ignore. One bounded `git ls-files`;
    /// nil when the folder is not a work tree or git is missing. A symlink whose target leaves the project
    /// is left out, so it is never a link. Never call this on the main thread.
    nonisolated static func buildIndex(root: String, limit: Int = indexLimit) -> Index? {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/git")
        process.arguments = ["-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard"]
        let out = Pipe()
        process.standardOutput = out
        process.standardError = FileHandle.nullDevice
        do { try process.run() } catch { return nil }
        let killer = DispatchWorkItem { if process.isRunning { process.terminate() } }
        DispatchQueue.global().asyncAfter(deadline: .now() + 10, execute: killer)
        let data = out.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        killer.cancel()
        guard process.terminationStatus == 0 else { return nil }
        let rootReal = URL(fileURLWithPath: root).resolvingSymlinksInPath().path
        var files: [String] = []
        for piece in String(decoding: data.prefix(16 << 20), as: UTF8.self).split(separator: "\0") {
            if files.count >= limit { break }
            let rel = String(piece)
            var info = stat()
            let full = root + "/" + rel
            guard lstat(full, &info) == 0 else { continue }
            if (info.st_mode & S_IFMT) == S_IFLNK {
                let target = URL(fileURLWithPath: full).resolvingSymlinksInPath().path
                guard target.hasPrefix(rootReal + "/") else { continue }
            }
            files.append(rel)
        }
        return Index(files)
    }

    // MARK: Click time

    enum OpenTarget: Equatable {
        /// The absolute path to open (symlinks resolved, inside the project, an existing file).
        case file(String)
        case refused(String)
    }

    /// What a click on `ref` may open. `index` nil means the project's index has not landed.
    static func openTarget(_ ref: String, root: String, index: Index?) -> OpenTarget {
        let name = (TranscriptDoc.fileRefPath(ref) as NSString).lastPathComponent
        guard let base = canonicalRoot(root) else { return .refused("Couldn\u{2019}t find \(name): this project has no folder.") }
        guard relativePath(ref, root: base) != nil else {
            return .refused("\(name) is outside this project, so the note cannot open it.")
        }
        guard let index else { return .refused("Still reading this project\u{2019}s files. Try \(name) again in a moment.") }
        guard let rel = resolve(ref, root: base, index: index) else {
            return .refused("Couldn\u{2019}t find \(name) in this project.")
        }
        let rootReal = URL(fileURLWithPath: base).resolvingSymlinksInPath().path
        let target = URL(fileURLWithPath: base + "/" + rel).resolvingSymlinksInPath().path
        guard target.hasPrefix(rootReal + "/") else {
            return .refused("\(name) points outside this project, so the note cannot open it.")
        }
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: target, isDirectory: &isDir), !isDir.boolValue else {
            return .refused("\(name) is no longer in this project.")
        }
        return .file(target)
    }

    /// Opens a note's file reference. The path goes through `TranscriptLinkRouter.activate`, the same
    /// choke point as every other link in the transcript.
    @MainActor
    static func open(_ ref: String, project: String, model: CommandemModel, paneKey: String?) {
        let root = model.projects.first(where: { $0.name == project })?.workingDir ?? ""
        let base = canonicalRoot(root)
        lock.lock()
        let index = base.flatMap { indexes[$0]?.index }
        lock.unlock()
        if index == nil, let base { requestIndex(base) }
        switch openTarget(ref, root: root, index: index) {
        case .refused(let reason):
            model.flash(reason)
        case .file(let path):
            TranscriptLinkRouter.activate(URL(fileURLWithPath: path), openPath: { resolved in
                FileLinkOpen.open(absPath: resolved, project: project, model: model, paneKey: paneKey)
            }, flash: { model.flash($0) })
        }
    }
}
