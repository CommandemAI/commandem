import AppKit
import CryptoKit
import Foundation
import ImageIO

// Design persistence: a per-project draft and a shared reference library, both
// under the support directory (`design/`). Pure file logic with an injected
// root, so tests run in a temp directory and never touch the real support dir.
//
// Rules: directories 0700, files 0600, every write atomic, the JSON indexes
// versioned and additive, a corrupt index moved to `<name>.corrupt` and read as
// empty, an index stamped with a newer schema is read but never rewritten.
// Nothing here runs in a render path: callers use these from a detached task.

enum DesignFiles {
    static func ensureDir(_ url: URL) throws {
        try FileManager.default.createDirectory(
            at: url, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        try? FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: url.path)
    }

    /// Temp file in the same directory (0600), then an atomic rename.
    static func writeAtomic(_ data: Data, to url: URL) throws {
        try ensureDir(url.deletingLastPathComponent())
        let temp = url.deletingLastPathComponent().appendingPathComponent(".\(UUID().uuidString).tmp")
        guard FileManager.default.createFile(atPath: temp.path, contents: data,
                                             attributes: [.posixPermissions: 0o600]) else {
            throw CocoaError(.fileWriteUnknown)
        }
        do {
            _ = try FileManager.default.replaceItemAt(url, withItemAt: temp)
        } catch {
            try? FileManager.default.removeItem(at: temp)
            throw error
        }
        try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }

    static func quarantine(_ url: URL) {
        let target = url.appendingPathExtension("corrupt")
        try? FileManager.default.removeItem(at: target)
        try? FileManager.default.moveItem(at: url, to: target)
    }

    /// Reads and decodes an index. nil when absent. A file that does not decode
    /// is quarantined and reads as empty (nil), never overwritten in place.
    static func readIndex<T: Decodable>(_ type: T.Type, at url: URL) -> T? {
        guard let data = try? Data(contentsOf: url) else { return nil }
        guard let value = try? JSONDecoder().decode(T.self, from: data) else {
            quarantine(url)
            return nil
        }
        return value
    }

    static func fileSize(_ url: URL) -> Int {
        ((try? url.resourceValues(forKeys: [.fileSizeKey]))?.fileSize) ?? 0
    }

    static func slug(_ name: String) -> String {
        let safe = String(name.unicodeScalars.map {
            CharacterSet.alphanumerics.contains($0) ? Character($0) : "-"
        }.prefix(40))
        let digest = SHA256.hash(data: Data(name.utf8)).prefix(5).map { String(format: "%02x", $0) }.joined()
        return safe + "-" + digest
    }

    static func pngData(_ image: CGImage) -> Data? {
        NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:])
    }

    static func decode(_ url: URL, maxPixel: Int = DesignImage.maxPixel) -> CGImage? {
        guard let source = CGImageSourceCreateWithURL(url as CFURL, nil) else { return nil }
        return CGImageSourceCreateThumbnailAtIndex(source, 0, [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: maxPixel,
        ] as CFDictionary)
    }
}

struct DesignCaps: Equatable {
    var maxFiles: Int
    var maxBytes: Int
    /// One stored image; larger ones are scaled out of the draft, not stored.
    var maxImageBytes: Int

    static let project = DesignCaps(maxFiles: 3, maxBytes: 36 * 1024 * 1024, maxImageBytes: 12 * 1024 * 1024)
    static let library = DesignCaps(maxFiles: 40, maxBytes: 120 * 1024 * 1024, maxImageBytes: 12 * 1024 * 1024)
    /// A tokens file is text kept whole; this bounds it.
    static let tokensBytes = 64 * 1024
}

// MARK: Per-project draft

/// The saved draft. Additive: every field has a default, unknown keys are
/// ignored, and `v` only ever grows.
struct DesignDraftRecord: Codable, Equatable {
    static let schema = 1

    struct Region: Codable, Equatable {
        var id: String
        var slot: String
        var x: Double, y: Double, w: Double, h: Double
        var note: String
    }

    struct StoredImage: Codable, Equatable {
        var file: String
        var name: String
    }

    var v = DesignDraftRecord.schema
    /// The project's name, so Settings can list drafts by name (the folder name is a slug).
    var project = ""
    var note = ""
    var diffBase = DesignDiffBase.reference.rawValue
    var includeTokens = false
    var regions: [Region] = []
    /// Keyed `reference`, `evidence`, `previous`.
    var images: [String: StoredImage] = [:]
    var savedAt: Double = 0

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        v = try c.decodeIfPresent(Int.self, forKey: .v) ?? 1
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        diffBase = try c.decodeIfPresent(String.self, forKey: .diffBase) ?? DesignDiffBase.reference.rawValue
        includeTokens = try c.decodeIfPresent(Bool.self, forKey: .includeTokens) ?? false
        regions = try c.decodeIfPresent([Region].self, forKey: .regions) ?? []
        images = try c.decodeIfPresent([String: StoredImage].self, forKey: .images) ?? [:]
        savedAt = try c.decodeIfPresent(Double.self, forKey: .savedAt) ?? 0
    }

    private enum Keys: String, CodingKey { case v, project, note, diffBase, includeTokens, regions, images, savedAt }
}

/// A value copy of a draft, taken on the main actor and written off it.
struct DesignDraftSnapshot: @unchecked Sendable {
    var note: String
    var diffBase: DesignDiffBase
    var includeTokens: Bool
    var annotations: [DesignAnnotation]
    var reference: DesignImage?
    var evidence: DesignImage?
    var previous: DesignImage?

    var isEmpty: Bool {
        note.isEmpty && annotations.isEmpty && reference == nil && evidence == nil && previous == nil
    }
}

struct DesignDraftContents: @unchecked Sendable {
    var snapshot: DesignDraftSnapshot
}

struct DesignProjectStore: Sendable {
    let root: URL
    let project: String
    var caps = DesignCaps.project

    var dir: URL { root.appendingPathComponent("projects", isDirectory: true)
        .appendingPathComponent(DesignFiles.slug(project), isDirectory: true) }
    var indexURL: URL { dir.appendingPathComponent("draft.json") }

    /// nil when nothing is saved (or the index was corrupt and is now quarantined).
    func load() -> DesignDraftContents? {
        guard let record = DesignFiles.readIndex(DesignDraftRecord.self, at: indexURL) else { return nil }
        func image(_ key: String) -> DesignImage? {
            guard let stored = record.images[key], !stored.file.contains("/"),
                  let cg = DesignFiles.decode(dir.appendingPathComponent(stored.file)) else { return nil }
            return DesignImage(name: stored.name, thumbnail: cg,
                               fileID: (stored.file as NSString).deletingPathExtension)
        }
        let annotations: [DesignAnnotation] = record.regions.prefix(DesignRegion.limit).compactMap { r in
            guard let slot = DesignImageSlot(rawValue: r.slot) else { return nil }
            return DesignAnnotation(id: UUID(uuidString: r.id) ?? UUID(), slot: slot,
                                    rect: CGRect(x: r.x, y: r.y, width: r.w, height: r.h),
                                    note: String(r.note.prefix(DesignRegion.noteLimit)))
        }
        return DesignDraftContents(snapshot: DesignDraftSnapshot(
            note: record.note, diffBase: DesignDiffBase(rawValue: record.diffBase) ?? .reference,
            includeTokens: record.includeTokens, annotations: annotations,
            reference: image("reference"), evidence: image("evidence"), previous: image("previous")))
    }

    /// True when a newer build wrote the index: this writer must leave it be.
    private func indexIsNewer() -> Bool {
        guard let data = try? Data(contentsOf: indexURL),
              let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let v = object["v"] as? Int else { return false }
        return v > DesignDraftRecord.schema
    }

    @discardableResult
    func save(_ snapshot: DesignDraftSnapshot, now: Date = Date()) -> Bool {
        if indexIsNewer() { return false }
        if snapshot.isEmpty { clear(); return true }
        var record = DesignDraftRecord()
        record.project = project
        record.note = snapshot.note
        record.diffBase = snapshot.diffBase.rawValue
        record.includeTokens = snapshot.includeTokens
        record.savedAt = now.timeIntervalSince1970
        record.regions = snapshot.annotations.prefix(DesignRegion.limit).map {
            .init(id: $0.id.uuidString, slot: $0.slot.rawValue, x: $0.rect.minX, y: $0.rect.minY,
                  w: $0.rect.width, h: $0.rect.height, note: $0.note)
        }
        // Priority when the cap bites: reference, build capture, previous capture.
        var used = 0
        for (key, image) in [("reference", snapshot.reference), ("evidence", snapshot.evidence),
                             ("previous", snapshot.previous)] {
            guard let image else { continue }
            let file = image.fileID + ".png"
            let url = dir.appendingPathComponent(file)
            var size = DesignFiles.fileSize(url)
            if !FileManager.default.fileExists(atPath: url.path) {
                guard let png = DesignFiles.pngData(image.thumbnail), png.count <= caps.maxImageBytes,
                      used + png.count <= caps.maxBytes,
                      (try? DesignFiles.writeAtomic(png, to: url)) != nil else { continue }
                size = png.count
            } else if used + size > caps.maxBytes { continue }
            guard record.images.count < caps.maxFiles else { continue }
            used += size
            record.images[key] = .init(file: file, name: image.name)
        }
        guard let data = try? JSONEncoder().encode(record),
              (try? DesignFiles.writeAtomic(data, to: indexURL)) != nil else { return false }
        pruneOrphans(keeping: Set(record.images.values.map(\.file)))
        return true
    }

    /// Anything in the folder the index no longer names is dropped.
    private func pruneOrphans(keeping: Set<String>) {
        guard let names = try? FileManager.default.contentsOfDirectory(atPath: dir.path) else { return }
        for name in names where name.hasSuffix(".png") && !keeping.contains(name) {
            try? FileManager.default.removeItem(at: dir.appendingPathComponent(name))
        }
    }

    func clear() {
        try? FileManager.default.removeItem(at: dir)
    }
}

// MARK: Shared reference library

struct DesignLibraryIndex: Codable, Equatable {
    static let schema = 1

    struct Item: Codable, Equatable, Identifiable {
        var id: String
        var name: String
        var file: String
        var bytes: Int
        var added: Double
    }

    struct Tokens: Codable, Equatable {
        var name: String
        var file: String
        var bytes: Int
    }

    var v = DesignLibraryIndex.schema
    var items: [Item] = []
    var tokens: Tokens?

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        v = try c.decodeIfPresent(Int.self, forKey: .v) ?? 1
        items = try c.decodeIfPresent([Item].self, forKey: .items) ?? []
        tokens = try c.decodeIfPresent(Tokens.self, forKey: .tokens)
    }

    private enum Keys: String, CodingKey { case v, items, tokens }
}

struct DesignLibraryStore: Sendable {
    let root: URL
    var caps = DesignCaps.library

    var dir: URL { root.appendingPathComponent("library", isDirectory: true) }
    var indexURL: URL { dir.appendingPathComponent("index.json") }

    func index() -> DesignLibraryIndex {
        DesignFiles.readIndex(DesignLibraryIndex.self, at: indexURL) ?? DesignLibraryIndex()
    }

    private func isNewer() -> Bool {
        guard let data = try? Data(contentsOf: indexURL),
              let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let v = object["v"] as? Int else { return false }
        return v > DesignLibraryIndex.schema
    }

    private func write(_ index: DesignLibraryIndex) -> Bool {
        guard !isNewer(), let data = try? JSONEncoder().encode(index),
              (try? DesignFiles.writeAtomic(data, to: indexURL)) != nil else { return false }
        return true
    }

    enum AddError: Error, Equatable { case tooLarge, unreadable, locked }

    /// Stores an image and then evicts the OLDEST items until the file-count and
    /// byte caps hold. The item just added is never the one evicted.
    func add(_ image: DesignImage, now: Date = Date()) -> Result<DesignLibraryIndex.Item, AddError> {
        guard let png = DesignFiles.pngData(image.thumbnail) else { return .failure(.unreadable) }
        guard png.count <= caps.maxImageBytes else { return .failure(.tooLarge) }
        var index = self.index()
        let id = UUID().uuidString
        let item = DesignLibraryIndex.Item(id: id, name: image.name, file: id + ".png",
                                           bytes: png.count, added: now.timeIntervalSince1970)
        guard (try? DesignFiles.writeAtomic(png, to: dir.appendingPathComponent(item.file))) != nil else {
            return .failure(.unreadable)
        }
        index.items.append(item)
        let evicted = Self.evict(&index, protecting: id, caps: caps)
        guard write(index) else {
            try? FileManager.default.removeItem(at: dir.appendingPathComponent(item.file))
            return .failure(.locked)
        }
        for old in evicted { try? FileManager.default.removeItem(at: dir.appendingPathComponent(old.file)) }
        return .success(item)
    }

    /// Oldest first, never the protected item.
    static func evict(_ index: inout DesignLibraryIndex, protecting id: String,
                      caps: DesignCaps) -> [DesignLibraryIndex.Item] {
        var gone: [DesignLibraryIndex.Item] = []
        func total() -> Int { index.items.reduce(0) { $0 + $1.bytes } + (index.tokens?.bytes ?? 0) }
        while index.items.count > caps.maxFiles || total() > caps.maxBytes {
            guard let oldest = index.items.filter({ $0.id != id }).min(by: { $0.added < $1.added }) else { break }
            index.items.removeAll { $0.id == oldest.id }
            gone.append(oldest)
        }
        return gone
    }

    @discardableResult
    func remove(id: String) -> Bool {
        var index = self.index()
        guard let item = index.items.first(where: { $0.id == id }) else { return false }
        index.items.removeAll { $0.id == id }
        guard write(index) else { return false }
        try? FileManager.default.removeItem(at: dir.appendingPathComponent(item.file))
        return true
    }

    func image(for item: DesignLibraryIndex.Item) -> DesignImage? {
        guard !item.file.contains("/"),
              let cg = DesignFiles.decode(dir.appendingPathComponent(item.file)) else { return nil }
        return DesignImage(name: item.name, thumbnail: cg)
    }

    func thumbnail(for item: DesignLibraryIndex.Item, maxPixel: Int = 160) -> CGImage? {
        guard !item.file.contains("/") else { return nil }
        return DesignFiles.decode(dir.appendingPathComponent(item.file), maxPixel: maxPixel)
    }

    // Design tokens: one text file (JSON or CSS custom properties), kept as text.

    func setTokens(name: String, text: String) -> Bool {
        let data = Data(text.utf8)
        guard !data.isEmpty, data.count <= DesignCaps.tokensBytes else { return false }
        var index = self.index()
        let file = "tokens-" + UUID().uuidString + ".txt"
        guard (try? DesignFiles.writeAtomic(data, to: dir.appendingPathComponent(file))) != nil else { return false }
        let previous = index.tokens
        index.tokens = .init(name: name, file: file, bytes: data.count)
        let evicted = Self.evict(&index, protecting: "", caps: caps)
        guard write(index) else {
            try? FileManager.default.removeItem(at: dir.appendingPathComponent(file))
            return false
        }
        if let previous { try? FileManager.default.removeItem(at: dir.appendingPathComponent(previous.file)) }
        for old in evicted { try? FileManager.default.removeItem(at: dir.appendingPathComponent(old.file)) }
        return true
    }

    func removeTokens() {
        var index = self.index()
        guard let tokens = index.tokens else { return }
        index.tokens = nil
        guard write(index) else { return }
        try? FileManager.default.removeItem(at: dir.appendingPathComponent(tokens.file))
    }

    func tokensText() -> (name: String, text: String)? {
        guard let tokens = index().tokens, !tokens.file.contains("/"),
              let data = try? Data(contentsOf: dir.appendingPathComponent(tokens.file)),
              let text = String(data: data, encoding: .utf8) else { return nil }
        return (tokens.name, text)
    }
}

enum DesignStorage {
    /// The real location. Tests and fixtures pass their own root instead.
    static var defaultRoot: URL { CommandemSupportDir.resolved.appendingPathComponent("design", isDirectory: true) }
    static func projectStore(_ project: String, root: URL = defaultRoot) -> DesignProjectStore {
        DesignProjectStore(root: root, project: project)
    }
    static func library(root: URL = defaultRoot) -> DesignLibraryStore { DesignLibraryStore(root: root) }

    /// A project under incognito or strict privacy keeps nothing on disk.
    static func mayPersist(project: String, defaults: UserDefaults = TestPrefsOverride.defaults) -> Bool {
        !PrivacyModePrefs.effective(project: project, defaults: defaults).usesEphemeralRetention
    }
}
