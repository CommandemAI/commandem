import Foundation
import Darwin

/// An inactive adoption prerequisite. Only cooperating writers share this CAS
/// lock. Canonical-path checks observe replacement; they cannot make an ACK
/// atomic with arbitrary same-user namespace changes after the final check.
struct ChatReconnectCheckpointStore: Sendable {
    typealias Checkpoint = ChatReconnectCheckpoint
    static let fileName = "checkpoint.json"
    static let lockName = ".checkpoint.lock"

    enum Operation: String, Sendable {
        case openDirectory, inspect, close, lock, unlock, read, temporaryCreate
        case write, fileSync, rename, directorySync, unlink
    }
    enum Refusal: Error, Equatable, Sendable {
        case invalidDirectory, invalidLimit, unsafeDirectory, unsafeFile
        case changedBinding, conflict, busy, unmatchedInput, cleanupIdentityChanged
        case componentOpen(Int, Int32)
        case unsafeAncestor(Int)
        case system(Operation, Int32)
    }
    struct CompoundFailure: Error {
        let primary: any Error
        let cleanup: any Error
    }
    struct Identity: Equatable, Sendable {
        let device: UInt64
        let inode: UInt64
        init(_ attributes: stat) {
            device = UInt64(truncatingIfNeeded: attributes.st_dev)
            inode = UInt64(truncatingIfNeeded: attributes.st_ino)
        }
    }
    enum Stage: String, Equatable, Sendable {
        case locked, priorMatched, temporaryCreated, fileSynced, renamed
        case directorySynced, bindingVerified
    }
    struct Observation: Sendable {
        let stage: Stage
        let directory: Identity
        let temporaryName: String?
    }
    typealias Observer = @Sendable (Observation) throws -> Void
    typealias DirectorySync = @Sendable (Int32) throws -> Void

    let directoryURL: URL
    private let directoryIdentity: Identity
    private let maximumFileBytes: Int
    private let maximumSnapshotBytes: Int
    private let syncDirectory: DirectorySync
    private let observer: Observer?

    init(directoryURL: URL, privacyMode: PrivacyMode, effectiveIncognito: Bool,
         maximumFileBytes: Int, maximumSnapshotBytes: Int,
         syncDirectory: @escaping DirectorySync = Self.checkedDirectorySync,
         observer: Observer? = nil) throws {
        // Retention admission precedes even a read-only directory open.
        guard privacyMode == .standard, !effectiveIncognito else {
            throw Checkpoint.Refusal.privateRetentionRefused
        }
        guard maximumFileBytes > 0, maximumSnapshotBytes > 0 else {
            throw Refusal.invalidLimit
        }
        let opened = try Self.openDirectory(directoryURL)
        try Self.withDescriptor(opened.descriptor) { _ in }
        self.directoryURL = directoryURL
        self.directoryIdentity = opened.identity
        self.maximumFileBytes = maximumFileBytes
        self.maximumSnapshotBytes = maximumSnapshotBytes
        self.syncDirectory = syncDirectory
        self.observer = observer
    }

    static func checkedDirectorySync(_ descriptor: Int32) throws {
        guard Darwin.fsync(descriptor) == 0 else {
            throw Refusal.system(.directorySync, errno)
        }
    }

    /// Reopen the canonical path rather than trusting a still-valid old dirFD.
    /// The fence calls this separately immediately before each ACK/retry.
    func confirmDirectoryBinding() throws {
        let opened = try Self.openDirectory(directoryURL)
        try Self.withDescriptor(opened.descriptor) { _ in
            guard opened.identity == directoryIdentity else { throw Refusal.changedBinding }
        }
    }

    func load(scope: String, epoch: String) throws -> Checkpoint? {
        try Checkpoint.checkIdentity(scope: scope, epoch: epoch)
        return try withLockedDirectory { descriptor in
            let value = try readCheckpoint(in: descriptor, scope: scope, epoch: epoch)
            try confirmDirectoryBinding()
            return value
        }
    }

    func commit(_ bytes: Data, expectedPrevious: Checkpoint.Receipt?,
                expectedNext: Checkpoint.Receipt) throws -> Checkpoint.Receipt {
        let next = try Checkpoint.restore(bytes, scope: expectedNext.scope,
            epoch: expectedNext.epoch, maximumFileBytes: maximumFileBytes,
            maximumSnapshotBytes: maximumSnapshotBytes)
        guard next.receipt == expectedNext else { throw Refusal.unmatchedInput }
        return try withLockedDirectory { directory in
            let previous = try readCheckpoint(in: directory, scope: expectedNext.scope,
                                              epoch: expectedNext.epoch)
            guard previous?.receipt == expectedPrevious else { throw Refusal.conflict }
            try observe(.priorMatched)
            let name = ".checkpoint-\(UUID().uuidString).tmp"
            let descriptor = openat(directory, name,
                O_WRONLY | O_CREAT | O_EXCL | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW, mode_t(0o600))
            guard descriptor >= 0 else { throw Refusal.system(.temporaryCreate, errno) }
            var temporaryIdentity: Identity?
            var renamed = false
            do {
                try Self.withDescriptor(descriptor) { file in
                    temporaryIdentity = try Self.privateFile(file)
                    try observe(.temporaryCreated, temporaryName: name)
                    try Self.writeAll(bytes, to: file)
                    guard Darwin.fsync(file) == 0 else { throw Refusal.system(.fileSync, errno) }
                    try observe(.fileSynced, temporaryName: name)
                    // A real barrier may have changed mode or link count while
                    // preserving inode identity. Recheck the held file too.
                    guard try Self.privateFile(file) == temporaryIdentity else { throw Refusal.unsafeFile }
                }
                // A second exact read catches cooperative fixture changes made
                // at the precommit barrier; the lock does not defeat hostile races.
                let finalPrevious = try readCheckpoint(in: directory, scope: expectedNext.scope,
                                                       epoch: expectedNext.epoch)
                guard finalPrevious?.receipt == expectedPrevious else { throw Refusal.conflict }
                guard let temporaryIdentity,
                      try Self.privateChildIdentity(name, in: directory) == temporaryIdentity else {
                    throw Refusal.cleanupIdentityChanged
                }
                guard renameat(directory, name, directory, Self.fileName) == 0 else {
                    throw Refusal.system(.rename, errno)
                }
                renamed = true
                try observe(.renamed)
                // Failure here is unresolved even though new bytes are visible.
                try syncDirectory(directory)
                try observe(.directorySynced)
                try confirmDirectoryBinding()
                try observe(.bindingVerified)
                return next.receipt
            } catch {
                if !renamed {
                    do {
                        guard let temporaryIdentity,
                              try Self.childIdentity(name, in: directory) == temporaryIdentity else {
                            throw Refusal.cleanupIdentityChanged
                        }
                        guard unlinkat(directory, name, 0) == 0 else {
                            throw Refusal.system(.unlink, errno)
                        }
                    } catch let cleanup { throw CompoundFailure(primary: error, cleanup: cleanup) }
                }
                throw error
            }
        }
    }

    private func observe(_ stage: Stage, temporaryName: String? = nil) throws {
        try observer?(Observation(stage: stage, directory: directoryIdentity, temporaryName: temporaryName))
    }

    private func withLockedDirectory<T>(_ body: (Int32) throws -> T) throws -> T {
        let opened = try Self.openDirectory(directoryURL)
        return try Self.withDescriptor(opened.descriptor) { directory in
            guard opened.identity == directoryIdentity else { throw Refusal.changedBinding }
            let lock = openat(directory, Self.lockName,
                O_RDWR | O_CREAT | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW, mode_t(0o600))
            guard lock >= 0 else { throw Refusal.system(.lock, errno) }
            return try Self.withDescriptor(lock) { lock in
                let identity = try Self.privateFile(lock)
                // Nonblocking acquisition: contention is a refusal, never a
                // polling loop or a promise to bound arbitrary filesystem I/O.
                guard flock(lock, LOCK_EX | LOCK_NB) == 0 else {
                    if errno == EWOULDBLOCK || errno == EAGAIN { throw Refusal.busy }
                    throw Refusal.system(.lock, errno)
                }
                var result: Result<T, any Error>
                do {
                    guard try Self.childIdentity(Self.lockName, in: directory) == identity else {
                        throw Refusal.unsafeFile
                    }
                    try observe(.locked)
                    result = .success(try body(directory))
                } catch { result = .failure(error) }
                if flock(lock, LOCK_UN) != 0 {
                    let failure = Refusal.system(.unlock, errno)
                    if case .failure(let primary) = result {
                        throw CompoundFailure(primary: primary, cleanup: failure)
                    }
                    throw failure
                }
                return try result.get()
            }
        }
    }

    private func readCheckpoint(in directory: Int32, scope: String, epoch: String) throws -> Checkpoint? {
        let file = openat(directory, Self.fileName, O_RDONLY | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW)
        guard file >= 0 else {
            if errno == ENOENT { return nil }
            throw Refusal.system(.read, errno)
        }
        return try Self.withDescriptor(file) { descriptor in
            let identity = try Self.privateFile(descriptor)
            var attributes = stat()
            guard fstat(descriptor, &attributes) == 0 else { throw Refusal.system(.inspect, errno) }
            guard attributes.st_size >= 0, UInt64(attributes.st_size) <= UInt64(maximumFileBytes) else {
                throw Checkpoint.Refusal.oversized
            }
            var bytes = Data()
            var buffer = [UInt8](repeating: 0, count: min(maximumFileBytes, 64 * 1024))
            while true {
                let count = Darwin.read(descriptor, &buffer, buffer.count)
                if count < 0 && errno == EINTR { continue }
                guard count >= 0 else { throw Refusal.system(.read, errno) }
                if count == 0 { break }
                guard count <= maximumFileBytes - bytes.count else { throw Checkpoint.Refusal.oversized }
                bytes.append(contentsOf: buffer.prefix(count))
            }
            guard try Self.privateFile(descriptor) == identity,
                  try Self.childIdentity(Self.fileName, in: directory) == identity else {
                throw Refusal.unsafeFile
            }
            return try Checkpoint.restore(bytes, scope: scope, epoch: epoch,
                maximumFileBytes: maximumFileBytes, maximumSnapshotBytes: maximumSnapshotBytes)
        }
    }

    private static func writeAll(_ bytes: Data, to descriptor: Int32) throws {
        var offset = 0
        while offset < bytes.count {
            let count = bytes.withUnsafeBytes { buffer in
                Darwin.write(descriptor, buffer.baseAddress!.advanced(by: offset), bytes.count - offset)
            }
            if count < 0 && errno == EINTR { continue }
            guard count > 0 else { throw Refusal.system(.write, errno) }
            offset += count
        }
    }

    private static func privateFile(_ descriptor: Int32) throws -> Identity {
        var attributes = stat()
        guard fstat(descriptor, &attributes) == 0 else { throw Refusal.system(.inspect, errno) }
        return try privateIdentity(attributes)
    }

    private static func privateIdentity(_ attributes: stat) throws -> Identity {
        guard attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG),
              attributes.st_mode & mode_t(0o7777) == mode_t(0o600),
              attributes.st_uid == geteuid(), attributes.st_nlink == 1 else { throw Refusal.unsafeFile }
        return Identity(attributes)
    }

    private static func privateChildIdentity(_ name: String, in directory: Int32) throws -> Identity {
        var attributes = stat()
        guard fstatat(directory, name, &attributes, AT_SYMLINK_NOFOLLOW) == 0 else {
            throw Refusal.system(.inspect, errno)
        }
        return try privateIdentity(attributes)
    }

    private static func childIdentity(_ name: String, in directory: Int32) throws -> Identity {
        var attributes = stat()
        guard fstatat(directory, name, &attributes, AT_SYMLINK_NOFOLLOW) == 0 else {
            throw Refusal.system(.inspect, errno)
        }
        return Identity(attributes)
    }

    private static func openDirectory(_ url: URL) throws -> (descriptor: Int32, identity: Identity) {
        let path = url.path
        let parts = path.split(separator: "/")
        let encodedPath = URLComponents(url: url, resolvingAgainstBaseURL: false)?.percentEncodedPath
        // Foundation's standardized URL can display a canonical /private/tmp
        // path as /tmp. Validate URI/path grammar here; the actual descriptor
        // walk below, not display-string equality, enforces no-follow identity.
        guard let encodedPath, !encodedPath.contains("%00"),
              url.isFileURL, url.host == nil || url.host == "" || url.host?.lowercased() == "localhost",
              url.user == nil, url.password == nil, url.port == nil,
              url.query == nil, url.fragment == nil,
              path.hasPrefix("/"), path != "/", !path.contains("//"),
              !path.utf8.contains(0), path.utf8.count < Int(PATH_MAX),
              parts.allSatisfy({ $0 != "." && $0 != ".." }) else {
            throw Refusal.invalidDirectory
        }
        var descriptor = Darwin.open("/", O_RDONLY | O_DIRECTORY | O_CLOEXEC | O_NOFOLLOW)
        guard descriptor >= 0 else { throw Refusal.system(.openDirectory, errno) }
        do {
            for (index, part) in parts.enumerated() {
                let next = openat(descriptor, String(part), O_RDONLY | O_DIRECTORY | O_CLOEXEC | O_NOFOLLOW)
                guard next >= 0 else { throw Refusal.componentOpen(index + 1, errno) }
                if Darwin.close(descriptor) != 0 {
                    let failure = Refusal.system(.close, errno)
                    // close failure is ambiguous: never retry that descriptor.
                    descriptor = -1
                    if Darwin.close(next) != 0 {
                        throw CompoundFailure(primary: failure, cleanup: Refusal.system(.close, errno))
                    }
                    throw failure
                }
                descriptor = next
                var ancestor = stat()
                guard fstat(descriptor, &ancestor) == 0 else { throw Refusal.system(.inspect, errno) }
                let path = "/" + parts.prefix(index + 1).joined(separator: "/")
                // Explicit shared-temp exception; other ancestors must be
                // root/self owned and not writable by group or other users.
                let stickyTemporary = (path == "/private/tmp" || path == "/private/var/tmp")
                    && ancestor.st_uid == 0 && ancestor.st_mode & mode_t(S_ISVTX) != 0
                guard ancestor.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
                      ancestor.st_uid == 0 || ancestor.st_uid == geteuid(),
                      ancestor.st_mode & mode_t(0o022) == 0 || stickyTemporary else {
                    throw Refusal.unsafeAncestor(index + 1)
                }
            }
            var attributes = stat()
            guard fstat(descriptor, &attributes) == 0 else { throw Refusal.system(.inspect, errno) }
            guard attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
                  attributes.st_mode & mode_t(0o7777) == mode_t(0o700),
                  attributes.st_uid == geteuid() else { throw Refusal.unsafeDirectory }
            return (descriptor, Identity(attributes))
        } catch {
            if descriptor >= 0, Darwin.close(descriptor) != 0 {
                throw CompoundFailure(primary: error, cleanup: Refusal.system(.close, errno))
            }
            throw error
        }
    }

    /// Even a successful body is unresolved if its required close fails.
    private static func withDescriptor<T>(_ descriptor: Int32, _ body: (Int32) throws -> T) throws -> T {
        let result: Result<T, any Error>
        do { result = .success(try body(descriptor)) }
        catch { result = .failure(error) }
        if Darwin.close(descriptor) != 0 {
            let failure = Refusal.system(.close, errno)
            if case .failure(let primary) = result {
                throw CompoundFailure(primary: primary, cleanup: failure)
            }
            throw failure
        }
        return try result.get()
    }
}
