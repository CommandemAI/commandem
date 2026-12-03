import Darwin
import Foundation

/// Descriptor-based file access for the staff launch intent and receipt. Every
/// directory is opened with O_NOFOLLOW and checked with fstat on the opened
/// descriptor, and files are opened relative to their directory descriptor, so
/// there is no check-then-use window and no symlink or hard-link redirection.
enum StaffLaunchFiles {
    enum DirectoryFailure: Error { case missing, unsafe }

    /// Opens `root` (the trusted anchor) and then each component. Every
    /// component must be a real directory owned by the user and not writable
    /// by group or others. With `create`, a missing component is made 0700.
    static func openDirectory(root: URL, components: [String], create: Bool) -> Result<Int32, DirectoryFailure> {
        if create { try? FileManager.default.createDirectory(at: root, withIntermediateDirectories: true) }
        var fd = open(root.path, O_RDONLY | O_DIRECTORY)
        guard fd >= 0 else { return .failure(errno == ENOENT ? .missing : .unsafe) }
        for component in components {
            var next = openat(fd, component, O_RDONLY | O_DIRECTORY | O_NOFOLLOW)
            if next < 0, create, errno == ENOENT {
                if mkdirat(fd, component, 0o700) == 0 || errno == EEXIST {
                    next = openat(fd, component, O_RDONLY | O_DIRECTORY | O_NOFOLLOW)
                }
            }
            let failure: DirectoryFailure = errno == ENOENT ? .missing : .unsafe
            close(fd)
            guard next >= 0 else { return .failure(failure) }
            fd = next
            var st = stat()
            guard fstat(fd, &st) == 0, st.st_uid == getuid(), st.st_mode & 0o022 == 0 else {
                close(fd)
                return .failure(.unsafe)
            }
        }
        return .success(fd)
    }

    /// Reads at most `limit` bytes from an already-opened descriptor.
    static func read(fd: Int32, limit: Int) -> Data? {
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 4096)
        while true {
            let n = Darwin.read(fd, &buffer, buffer.count)
            if n < 0 { return nil }
            if n == 0 { return data }
            data.append(buffer, count: n)
            if data.count > limit { return nil }
        }
    }

    /// RENAME_EXCL from <sys/stdio.h>: fail with EEXIST instead of replacing.
    static let renameExclusive: UInt32 = 0x0000_0004

    static func randomSuffix() -> String {
        UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased()
    }
}
