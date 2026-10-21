import Foundation
import Darwin

/// Read-only Markdown inspection. The caller supplies the retained registered
/// project's root; this reader never looks up a current project or resolves a
/// symlink to make a refused path eligible. This IO cap is not a render cap.
enum PassiveMarkdownFile {
    static let readByteLimit = 256 * 1024

    struct Result: Equatable, Sendable {
        let text: String
        let readTruncated: Bool
    }

    private struct DirectoryBinding {
        let parent: Int32
        let name: String
        let descriptor: Int32
        let identity: stat
    }

    enum ReadError: String, Error, LocalizedError, Equatable, Sendable {
        case invalidPath
        case unsupportedExtension
        case unavailable
        case notRegularFile
        case changedDuringRead
        case invalidText

        var errorDescription: String? {
            switch self {
            case .invalidPath: return "The Markdown path is not an eligible project-relative path."
            case .unsupportedExtension: return "Only .md and .markdown files can be previewed."
            case .unavailable: return "The Markdown file could not be inspected safely."
            case .notRegularFile: return "The Markdown preview requires a regular file."
            case .changedDuringRead: return "The Markdown file changed during inspection. Try opening it again."
            case .invalidText: return "The Markdown file is not NUL-free UTF-8 text."
            }
        }
    }

    static func read(root: String, relativePath: String) throws -> Result {
        let rootParts = root.split(separator: "/", omittingEmptySubsequences: false)
        let relativeParts = relativePath.split(separator: "/", omittingEmptySubsequences: false)
        guard root.hasPrefix("/"), root != "/", !root.utf8.contains(0),
              root.utf8.count < Int(PATH_MAX),
              validComponents(rootParts.dropFirst()),
              !relativePath.hasPrefix("/"), !relativePath.utf8.contains(0),
              relativePath.utf8.count < Int(PATH_MAX), validComponents(relativeParts) else {
            throw ReadError.invalidPath
        }
        let suffix = (relativePath as NSString).pathExtension.lowercased()
        guard suffix == "md" || suffix == "markdown" else { throw ReadError.unsupportedExtension }

        let directoryFlags = O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC
        let rootDescriptor = Darwin.open("/", directoryFlags)
        guard rootDescriptor >= 0 else { throw ReadError.unavailable }
        var owned = [rootDescriptor]
        defer {
            // Never retry close after an ambiguous failure: the number may
            // already have been reused by another thread.
            for descriptor in owned.reversed() { _ = Darwin.close(descriptor) }
        }
        var directory = rootDescriptor
        var bindings: [DirectoryBinding] = []
        try requireDirectory(directory)
        for component in Array(rootParts.dropFirst()) + Array(relativeParts.dropLast()) {
            let child = openat(directory, String(component), directoryFlags)
            guard child >= 0 else { throw ReadError.unavailable }
            owned.append(child)
            try requireDirectory(child)
            bindings.append(DirectoryBinding(parent: directory, name: String(component),
                                              descriptor: child, identity: try attributes(child)))
            directory = child
        }
        guard let name = relativeParts.last else { throw ReadError.invalidPath }
        let descriptor = openat(directory, String(name), O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC)
        guard descriptor >= 0 else { throw ReadError.unavailable }
        owned.append(descriptor)
        let before = try attributes(descriptor)
        guard before.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG) else { throw ReadError.notRegularFile }
        guard before.st_size >= 0 else { throw ReadError.unavailable }

        // Snapshot the extent before IO. A large or growing file cannot force
        // an unbounded allocation or read; the final metadata check rejects
        // observable changes instead of presenting a mixed snapshot.
        let byteCount = Int(min(before.st_size, off_t(readByteLimit)))
        var bytes = [UInt8](repeating: 0, count: byteCount)
        var offset = 0
        while offset < byteCount {
            let count = bytes.withUnsafeMutableBytes { buffer in
                Darwin.read(descriptor, buffer.baseAddress!.advanced(by: offset), byteCount - offset)
            }
            if count < 0 {
                if errno == EINTR { continue }
                throw ReadError.unavailable
            }
            guard count > 0 else { throw ReadError.changedDuringRead }
            offset += count
        }
        let after = try attributes(descriptor)
        guard sameSnapshot(before, after) else { throw ReadError.changedDuringRead }
        // Confirm the directory entry still names the descriptor we inspected.
        var named = stat()
        guard fstatat(directory, String(name), &named, AT_SYMLINK_NOFOLLOW) == 0,
              sameSnapshot(after, named) else { throw ReadError.changedDuringRead }
        // An open descriptor survives rename. Recheck every named binding,
        // including root ancestors, so an observed replacement cannot return
        // content from an old tree under the retained root's current spelling.
        // This is an end-of-read observation, not an atomic filesystem snapshot.
        for binding in bindings {
            let held = try attributes(binding.descriptor)
            var current = stat()
            guard fstatat(binding.parent, binding.name, &current, AT_SYMLINK_NOFOLLOW) == 0,
                  sameDirectory(binding.identity, held), sameDirectory(binding.identity, current) else {
                throw ReadError.changedDuringRead
            }
        }
        guard !bytes.contains(0) else { throw ReadError.invalidText }
        let truncated = before.st_size > off_t(readByteLimit)
        if truncated { try removeIncompleteScalarSuffix(&bytes) }
        guard let text = String(bytes: bytes, encoding: .utf8) else { throw ReadError.invalidText }
        return Result(text: text, readTruncated: truncated)
    }

    private static func validComponents<C: Collection>(_ components: C) -> Bool where C.Element == Substring {
        !components.isEmpty && components.allSatisfy {
            !$0.isEmpty && $0 != "." && $0 != ".." && $0.utf8.count <= Int(NAME_MAX)
        }
    }

    private static func attributes(_ descriptor: Int32) throws -> stat {
        var value = stat()
        guard fstat(descriptor, &value) == 0 else { throw ReadError.unavailable }
        return value
    }

    private static func requireDirectory(_ descriptor: Int32) throws {
        guard try attributes(descriptor).st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR) else {
            throw ReadError.unavailable
        }
    }

    private static func sameSnapshot(_ lhs: stat, _ rhs: stat) -> Bool {
        lhs.st_dev == rhs.st_dev && lhs.st_ino == rhs.st_ino && lhs.st_mode == rhs.st_mode &&
        lhs.st_size == rhs.st_size && lhs.st_mtimespec.tv_sec == rhs.st_mtimespec.tv_sec &&
        lhs.st_mtimespec.tv_nsec == rhs.st_mtimespec.tv_nsec &&
        lhs.st_ctimespec.tv_sec == rhs.st_ctimespec.tv_sec &&
        lhs.st_ctimespec.tv_nsec == rhs.st_ctimespec.tv_nsec
    }

    private static func sameDirectory(_ lhs: stat, _ rhs: stat) -> Bool {
        lhs.st_dev == rhs.st_dev && lhs.st_ino == rhs.st_ino &&
        lhs.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR) &&
        rhs.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR)
    }

    /// A byte cap can split one valid scalar. Drop only that incomplete
    /// suffix; invalid UTF-8 anywhere else must still fail strict decoding.
    private static func removeIncompleteScalarSuffix(_ bytes: inout [UInt8]) throws {
        guard !bytes.isEmpty else { return }
        var start = bytes.count - 1
        while start > 0 && bytes[start] & 0xC0 == 0x80 { start -= 1 }
        let lead = bytes[start]
        let expected: Int
        switch lead {
        case 0xC2...0xDF: expected = 2
        case 0xE0...0xEF: expected = 3
        case 0xF0...0xF4: expected = 4
        default: return // Complete ASCII or malformed bytes: strict decode decides.
        }
        let available = bytes.count - start
        guard available < expected else { return }
        guard bytes[(start + 1)...].allSatisfy({ $0 & 0xC0 == 0x80 }) else { throw ReadError.invalidText }
        if available > 1 {
            let second = bytes[start + 1]
            guard !(lead == 0xE0 && second < 0xA0), !(lead == 0xED && second > 0x9F),
                  !(lead == 0xF0 && second < 0x90), !(lead == 0xF4 && second > 0x8F) else {
                throw ReadError.invalidText
            }
        }
        bytes.removeLast(available)
    }
}
