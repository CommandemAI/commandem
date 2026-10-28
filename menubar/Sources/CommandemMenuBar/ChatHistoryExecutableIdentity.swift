import Darwin
import Foundation

/// Metadata identity, not a content hash or an immutable executable seal.
/// Resolved only on lifecycle/reading intents, never by a render body.
enum ChatHistoryExecutableIdentity {
    struct Snapshot: Equatable {
        let path: String
        let identity: String
    }
    static func inspect(_ path: String) -> Snapshot? {
        guard path.hasPrefix("/"), !path.contains("\0") else { return nil }
        var value = stat()
        guard fstatat(AT_FDCWD, path, &value, 0) == 0,
              value.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG),
              value.st_mode & 0o111 != 0 else { return nil }
        let identity = [path, String(value.st_dev), String(value.st_ino), String(value.st_size),
            String(value.st_birthtimespec.tv_sec), String(value.st_birthtimespec.tv_nsec),
            String(value.st_mtimespec.tv_sec), String(value.st_mtimespec.tv_nsec)].joined(separator: "|")
        return Snapshot(path: path, identity: identity)
    }
}
