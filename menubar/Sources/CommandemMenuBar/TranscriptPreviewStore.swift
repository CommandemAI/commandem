import AppKit
import ImageIO
import UniformTypeIdentifiers

// Kept previews of tool result images (owner report 2026-11-24).
//
// The Go proxy writes each image a tool returned into a transient folder under
// the system temporary directory. That folder is cleaned by the system, so a
// chat reopened days later had a reference and no file. This store keeps a
// bounded thumbnail of each image (and the image itself when it is small) in
// the support directory, written when the tool result arrives, so the preview
// outlives the transient file.
//
// Rules this file holds:
// - Every function that touches a file runs off the main thread. Callers reach
//   them through `queue` or a media load; the document build calls none.
// - The folder is 0700 and every file 0600. Names are derived from the
//   reference id only after it passed `validID`, so an id cannot leave the
//   folder.
// - Size is bounded by bytes and by file count; the oldest files go first.
// - Tests and the snapshot harness never reach the owner's support directory:
//   with no explicit test directory the store is off in those processes.
enum TranscriptPreviewStore {
    static let folderName = "chat-image-previews"
    /// An image at or under this size is kept whole, so a double-click still
    /// opens it after the transient file is gone.
    static let maximumOriginalBytes = 2 << 20
    static let defaultByteLimit = 64 << 20
    static let defaultFileLimit = 600
    /// Variable for tests.
    nonisolated(unsafe) static var byteLimit = defaultByteLimit
    nonisolated(unsafe) static var fileLimit = defaultFileLimit
    /// Tests point the store at a throwaway folder. nil in a test or snapshot
    /// process means the store is off.
    nonisolated(unsafe) static var directoryForTesting: URL?

    /// All capture work runs here. A private serial queue, not a global one:
    /// see `TranscriptMedia.offPool` for why the global queues are not used.
    static let queue = DispatchQueue(label: "commandem.transcript-media.previews", qos: .utility)

    private static let isTestProcess: Bool = {
        let env = ProcessInfo.processInfo.environment
        return env["XCTestConfigurationFilePath"] != nil || env["XCTestBundlePath"] != nil
            || NSClassFromString("XCTestCase") != nil
    }()

    static var directory: URL? {
        if let directoryForTesting { return directoryForTesting }
        if isTestProcess || isSnapshotting { return nil }
        return CommandemSupportDir.resolved.appendingPathComponent(folderName, isDirectory: true)
    }

    /// The Go proxy's ids are 24 lowercase hex characters. Anything that could
    /// name another folder is refused.
    static func validID(_ id: String) -> Bool {
        !id.isEmpty && id.utf8.count <= 64 && id.utf8.allSatisfy {
            (48...57).contains($0) || (65...90).contains($0) || (97...122).contains($0) || $0 == 45 || $0 == 95
        }
    }

    static func thumbnailURL(id: String) -> URL? {
        guard validID(id), let directory else { return nil }
        return directory.appendingPathComponent(id + ".thumb.png")
    }

    private static let originalExtensions = ["png", "jpg", "gif"]

    private static func originalURL(id: String, ext: String) -> URL? {
        guard validID(id), originalExtensions.contains(ext), let directory else { return nil }
        return directory.appendingPathComponent(id + ".orig." + ext)
    }

    private static func exists(_ url: URL) -> Bool {
        TranscriptMedia.fileSystemProbe?(url.path)
        var st = stat()
        return lstat(url.path, &st) == 0 && (st.st_mode & S_IFMT) == S_IFREG
    }

    /// The kept thumbnail, decoded. Background callers only.
    static func thumbnail(id: String) -> NSImage? {
        guard let url = thumbnailURL(id: id), exists(url) else { return nil }
        return TranscriptImage.decode(url)
    }

    static func hasThumbnail(id: String) -> Bool {
        guard let url = thumbnailURL(id: id) else { return false }
        return exists(url)
    }

    /// The kept copy of the image itself, if one was small enough to keep.
    static func original(id: String) -> URL? {
        for ext in originalExtensions {
            if let url = originalURL(id: id, ext: ext), exists(url) { return url }
        }
        return nil
    }

    /// What a double-click opens: the file the reference names while it
    /// exists, otherwise the kept copy. Called for a click, never for a render.
    static func openableURL(for url: URL) -> URL {
        TranscriptMedia.fileSystemProbe?(url.path)
        if FileManager.default.fileExists(atPath: url.path) { return url }
        return original(id: url.deletingPathExtension().lastPathComponent) ?? url
    }

    private static func prepareDirectory() -> URL? {
        guard let directory else { return nil }
        TranscriptMedia.fileSystemProbe?(directory.path)
        do {
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true,
                                                    attributes: [.posixPermissions: 0o700])
        } catch { return nil }
        // An existing folder keeps its old mode unless it is set again.
        guard chmod(directory.path, 0o700) == 0 else { return nil }
        return directory
    }

    /// Write through a private temporary name, then rename: a reader never
    /// sees a partial file, and the file is 0600 from its first byte.
    private static func writePrivately(_ data: Data, to url: URL) -> Bool {
        TranscriptMedia.fileSystemProbe?(url.path)
        let temporary = url.deletingLastPathComponent()
            .appendingPathComponent(".write-" + UUID().uuidString)
        let fd = open(temporary.path, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
        guard fd >= 0 else { return false }
        var ok = data.withUnsafeBytes { buffer -> Bool in
            var written = 0
            while written < buffer.count {
                let n = write(fd, buffer.baseAddress!.advanced(by: written), buffer.count - written)
                if n < 0 && errno == EINTR { continue }
                guard n > 0 else { return false }
                written += n
            }
            return true
        }
        ok = close(fd) == 0 && ok
        if ok { ok = rename(temporary.path, url.path) == 0 }
        if !ok { unlink(temporary.path) }
        return ok
    }

    /// Keep `picture` (already a bounded thumbnail) for `id`.
    @discardableResult
    static func save(thumbnail picture: NSImage, id: String) -> Bool {
        guard validID(id), prepareDirectory() != nil, let url = thumbnailURL(id: id),
              let cg = picture.cgImage(forProposedRect: nil, context: nil, hints: nil) else { return false }
        let data = NSMutableData()
        guard let destination = CGImageDestinationCreateWithData(data, UTType.png.identifier as CFString, 1, nil) else {
            return false
        }
        CGImageDestinationAddImage(destination, cg, nil)
        guard CGImageDestinationFinalize(destination), writePrivately(data as Data, to: url) else { return false }
        prune()
        return true
    }

    /// Keep the image itself when it is small. `source` is read whole here,
    /// off the main thread, and only after its size was checked.
    @discardableResult
    static func keepOriginal(from source: URL, id: String) -> Bool {
        let ext = source.pathExtension.lowercased() == "jpeg" ? "jpg" : source.pathExtension.lowercased()
        guard prepareDirectory() != nil, let url = originalURL(id: id, ext: ext), !exists(url) else { return false }
        TranscriptMedia.fileSystemProbe?(source.path)
        guard let st = TranscriptMedia.regularFileStat(source.path), Int(st.st_size) <= maximumOriginalBytes,
              let data = try? Data(contentsOf: source), data.count <= maximumOriginalBytes,
              writePrivately(data, to: url) else { return false }
        prune()
        return true
    }

    /// Keep a decoded thumbnail and, when small, the image itself. Does
    /// nothing for a picture already kept.
    static func keep(_ picture: NSImage, source: URL, id: String) {
        guard directory != nil, validID(id) else { return }
        if !hasThumbnail(id: id) { save(thumbnail: picture, id: id) }
        keepOriginal(from: source, id: id)
    }

    /// Remove the oldest files until the folder is within both limits.
    static func prune() {
        guard let directory else { return }
        TranscriptMedia.fileSystemProbe?(directory.path)
        let keys: Set<URLResourceKey> = [.fileSizeKey, .contentModificationDateKey, .isRegularFileKey]
        guard let listed = try? FileManager.default.contentsOfDirectory(
            at: directory, includingPropertiesForKeys: Array(keys), options: []) else { return }
        var files: [(url: URL, size: Int, date: Date)] = []
        for url in listed {
            guard let values = try? url.resourceValues(forKeys: keys), values.isRegularFile == true else { continue }
            files.append((url, values.fileSize ?? 0, values.contentModificationDate ?? .distantPast))
        }
        var total = files.reduce(0) { $0 + $1.size }
        var count = files.count
        guard total > byteLimit || count > fileLimit else { return }
        for file in files.sorted(by: { $0.date < $1.date }) {
            if total <= byteLimit && count <= fileLimit { break }
            if unlink(file.url.path) == 0 { total -= file.size; count -= 1 }
        }
    }

    /// Wait for queued capture work. Tests only.
    static func drainForTesting() { queue.sync {} }
}
