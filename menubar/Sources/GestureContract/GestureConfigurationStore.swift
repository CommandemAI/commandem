import Foundation
#if canImport(Darwin)
import Darwin
#elseif canImport(Glibc)
import Glibc
#endif

public enum GestureConfigurationRecoveryReason: Equatable, Sendable {
    case quarantined(GestureConfigurationCodecError)
    case previousQuarantine
}

public enum GestureConfigurationStoreState: Sendable {
    case missing
    case document(GestureConfigurationDocument)
    case recoveryRequired(GestureConfigurationRecoveryReason)
}

/// An exact content expectation, not a monotonic runtime binding revision.
public struct GestureConfigurationStoreRevision: Equatable, Sendable {
    fileprivate let namespace: String
    fileprivate let directoryDevice: UInt64
    fileprivate let directoryInode: UInt64
    fileprivate let bytes: Data?
    fileprivate let recoveryPresent: Bool
}

public struct GestureConfigurationStoreSnapshot: Sendable {
    public let state: GestureConfigurationStoreState
    public let revision: GestureConfigurationStoreRevision

    fileprivate init(state: GestureConfigurationStoreState, revision: GestureConfigurationStoreRevision) {
        self.state = state
        self.revision = revision
    }
}

public enum GestureConfigurationStoreError: Error, Equatable, Sendable {
    case invalidDirectoryURL
    case directoryUnavailable
    case invalidLockFile
    case busy
    case readFailed
    case notRegularFile
    case quarantineFailed
    case quarantineCommittedButNotDurable
    case writeFailed
    case saveCommittedButNotDurable
    case revisionConflict
    case storedDocumentNotEditable(GestureConfigurationEditorError)
    case replacementNotEditable(GestureConfigurationEditorError)
}

/// Owns files only inside an explicit existing directory. Cooperating writers
/// use the retained lock; external writers can still race the final check.
public struct GestureConfigurationStore: Sendable {
    public static let fileName = "bindings.json"
    public static let quarantineDirectoryName = "bindings.json.corrupt"
    internal static let lockFileName = ".bindings.lock"
    public let directoryURL: URL
    private let beforeCommit: (@Sendable () throws -> Void)?

    public init(directoryURL: URL) throws {
        try self.init(directoryURL: directoryURL, beforeCommit: nil)
    }

    internal init(directoryURL: URL, beforeCommit: (@Sendable () throws -> Void)?) throws {
        let opened = try Self.openDirectory(directoryURL)
        _ = close(opened.descriptor)
        self.directoryURL = directoryURL
        self.beforeCommit = beforeCommit
    }

    public func load() throws -> GestureConfigurationStoreSnapshot {
        try withLockedDirectory { descriptor, identity in
            try readState(in: descriptor, identity: identity).snapshot
        }
    }

    public func save(
        _ document: GestureConfigurationDocument,
        expectedRevision: GestureConfigurationStoreRevision
    ) throws -> GestureConfigurationStoreSnapshot {
        // Refuse an unsafe replacement before even creating the lock file.
        do { try GestureConfigurationEditor.validateEditable(document) }
        catch let error as GestureConfigurationEditorError {
            throw GestureConfigurationStoreError.replacementNotEditable(error)
        } catch { throw GestureConfigurationStoreError.writeFailed }
        let data = document.reexport()

        return try withLockedDirectory(expectedRevision: expectedRevision) { descriptor, identity in
            let initial = try readState(in: descriptor, identity: identity)
            guard !initial.didQuarantine, initial.snapshot.revision == expectedRevision else {
                throw GestureConfigurationStoreError.revisionConflict
            }
            try Self.validateStored(initial.snapshot)

            let temporary = ".bindings.\(UUID().uuidString).tmp"
            let opened = Self.openChild(temporary, in: descriptor,
                                       flags: O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC | O_NOFOLLOW,
                                       mode: mode_t(0o600))
            guard opened.descriptor >= 0 else { throw GestureConfigurationStoreError.writeFailed }
            var committed = false
            defer {
                _ = close(opened.descriptor)
                if !committed { _ = Self.retryStatus { unlinkat(descriptor, temporary, 0) } }
            }
            guard Self.retryStatus({ fchmod(opened.descriptor, mode_t(0o600)) }) else {
                throw GestureConfigurationStoreError.writeFailed
            }
            try Self.writeAll(data, to: opened.descriptor)
            guard Self.retryStatus({ fsync(opened.descriptor) }) else {
                throw GestureConfigurationStoreError.writeFailed
            }
            do { try beforeCommit?() }
            catch { throw GestureConfigurationStoreError.writeFailed }

            let final = try readState(in: descriptor, identity: identity)
            guard !final.didQuarantine, final.snapshot.revision == expectedRevision else {
                throw GestureConfigurationStoreError.revisionConflict
            }
            try Self.validateStored(final.snapshot)
            guard Self.retryStatus({ renameat(descriptor, temporary, descriptor, Self.fileName) }) else {
                throw GestureConfigurationStoreError.writeFailed
            }
            committed = true
            guard Self.retryStatus({ fsync(descriptor) }) else {
                throw GestureConfigurationStoreError.saveCommittedButNotDurable
            }
            return GestureConfigurationStoreSnapshot(
                state: .document(document),
                revision: revision(bytes: data, recoveryPresent: final.snapshot.revision.recoveryPresent,
                                   identity: identity))
        }
    }

    private struct FileIdentity: Equatable {
        let device: UInt64
        let inode: UInt64

        init(_ attributes: stat) {
            device = UInt64(truncatingIfNeeded: attributes.st_dev)
            inode = UInt64(truncatingIfNeeded: attributes.st_ino)
        }
    }

    private struct RawFile {
        let bytes: Data
        let identity: FileIdentity
    }

    private struct StateRead {
        let snapshot: GestureConfigurationStoreSnapshot
        let didQuarantine: Bool
    }

    private func revision(
        bytes: Data?, recoveryPresent: Bool, identity: FileIdentity
    ) -> GestureConfigurationStoreRevision {
        GestureConfigurationStoreRevision(
            namespace: directoryURL.absoluteString, directoryDevice: identity.device,
            directoryInode: identity.inode, bytes: bytes, recoveryPresent: recoveryPresent)
    }

    private func withLockedDirectory<T>(
        expectedRevision: GestureConfigurationStoreRevision? = nil,
        _ body: (Int32, FileIdentity) throws -> T
    ) throws -> T {
        let opened = try Self.openDirectory(directoryURL)
        defer { _ = close(opened.descriptor) }
        if let expectedRevision {
            guard expectedRevision.namespace == directoryURL.absoluteString,
                  expectedRevision.directoryDevice == opened.identity.device,
                  expectedRevision.directoryInode == opened.identity.inode else {
                throw GestureConfigurationStoreError.revisionConflict
            }
        }
        let lock = Self.openChild(Self.lockFileName, in: opened.descriptor,
                                  flags: O_RDWR | O_CREAT | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW,
                                  mode: mode_t(0o600))
        guard lock.descriptor >= 0 else { throw GestureConfigurationStoreError.invalidLockFile }
        defer { _ = close(lock.descriptor) }
        var attributes = stat()
        guard Self.retryStatus({ fstat(lock.descriptor, &attributes) }),
              attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG),
              attributes.st_mode & mode_t(0o777) == mode_t(0o600) else {
            throw GestureConfigurationStoreError.invalidLockFile
        }
        while flock(lock.descriptor, LOCK_EX | LOCK_NB) != 0 {
            let failure = errno
            if failure == EINTR { continue }
            if failure == EWOULDBLOCK || failure == EAGAIN { throw GestureConfigurationStoreError.busy }
            throw GestureConfigurationStoreError.invalidLockFile
        }
        defer { _ = flock(lock.descriptor, LOCK_UN) }
        return try body(opened.descriptor, opened.identity)
    }

    private func readState(in descriptor: Int32, identity: FileIdentity) throws -> StateRead {
        let raw = try Self.readMain(in: descriptor)
        let recoveryPresent = try Self.recoveryExists(in: descriptor)
        guard let raw else {
            return StateRead(snapshot: GestureConfigurationStoreSnapshot(
                state: recoveryPresent ? .recoveryRequired(.previousQuarantine) : .missing,
                revision: revision(bytes: nil, recoveryPresent: recoveryPresent, identity: identity)),
                             didQuarantine: false)
        }
        let document: GestureConfigurationDocument
        do { document = try GestureConfigurationCodec.decode(raw.bytes) }
        catch let error as GestureConfigurationCodecError {
            try Self.quarantine(raw.identity, in: descriptor)
            guard case nil = try Self.readMain(in: descriptor) else {
                throw GestureConfigurationStoreError.revisionConflict
            }
            return StateRead(snapshot: GestureConfigurationStoreSnapshot(
                state: .recoveryRequired(.quarantined(error)),
                revision: revision(bytes: nil, recoveryPresent: true, identity: identity)),
                             didQuarantine: true)
        } catch { throw GestureConfigurationStoreError.readFailed }
        return StateRead(snapshot: GestureConfigurationStoreSnapshot(
            state: .document(document),
            revision: revision(bytes: raw.bytes, recoveryPresent: recoveryPresent, identity: identity)),
                         didQuarantine: false)
    }

    private static func validateStored(_ snapshot: GestureConfigurationStoreSnapshot) throws {
        guard case .document(let document) = snapshot.state else { return }
        do { try GestureConfigurationEditor.validateEditable(document) }
        catch let error as GestureConfigurationEditorError {
            throw GestureConfigurationStoreError.storedDocumentNotEditable(error)
        } catch { throw GestureConfigurationStoreError.readFailed }
    }

    private static func openDirectory(_ url: URL) throws -> (descriptor: Int32, identity: FileIdentity) {
        let host = url.host ?? ""
        guard url.isFileURL, host.isEmpty || host.lowercased() == "localhost",
              url.user == nil, url.password == nil, url.port == nil,
              url.query == nil, url.fragment == nil,
              let encodedPath = URLComponents(url: url, resolvingAgainstBaseURL: false)?.percentEncodedPath,
              !encodedPath.contains("%00"), !url.path.utf8.contains(0) else {
            throw GestureConfigurationStoreError.invalidDirectoryURL
        }
        let descriptor = try url.withUnsafeFileSystemRepresentation { path -> Int32 in
            guard let path else { throw GestureConfigurationStoreError.invalidDirectoryURL }
            var result: Int32
            repeat { result = open(path, O_RDONLY | O_DIRECTORY | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW) }
            while result < 0 && errno == EINTR
            return result
        }
        guard descriptor >= 0 else { throw GestureConfigurationStoreError.directoryUnavailable }
        var attributes = stat()
        guard retryStatus({ fstat(descriptor, &attributes) }),
              attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR) else {
            _ = close(descriptor)
            throw GestureConfigurationStoreError.directoryUnavailable
        }
        return (descriptor, FileIdentity(attributes))
    }

    private static func openChild(
        _ name: String, in directory: Int32, flags: Int32, mode: mode_t = 0
    ) -> (descriptor: Int32, error: Int32) {
        name.withCString { path in
            var descriptor: Int32
            var failure: Int32
            repeat {
                descriptor = openat(directory, path, flags, mode)
                failure = errno
            } while descriptor < 0 && failure == EINTR
            return (descriptor, failure)
        }
    }

    private static func readMain(in directory: Int32) throws -> RawFile? {
        let opened = openChild(fileName, in: directory, flags: O_RDONLY | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW)
        guard opened.descriptor >= 0 else {
            if opened.error == ENOENT { return nil }
            if opened.error == ELOOP { throw GestureConfigurationStoreError.notRegularFile }
            throw GestureConfigurationStoreError.readFailed
        }
        defer { _ = close(opened.descriptor) }
        var attributes = stat()
        guard retryStatus({ fstat(opened.descriptor, &attributes) }) else {
            throw GestureConfigurationStoreError.readFailed
        }
        guard attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG) else {
            throw GestureConfigurationStoreError.notRegularFile
        }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 64 * 1024)
        let maximum = GestureConfigurationCodec.maximumDocumentBytes
        while true {
            let requested = min(buffer.count, maximum + 1 - data.count)
            let result = buffer.withUnsafeMutableBytes { bytes -> (count: Int, error: Int32) in
                #if canImport(Darwin)
                let count = Darwin.read(opened.descriptor, bytes.baseAddress, requested)
                #elseif canImport(Glibc)
                let count = Glibc.read(opened.descriptor, bytes.baseAddress, requested)
                #endif
                return (count, errno)
            }
            if result.count < 0 {
                if result.error == EINTR { continue }
                throw GestureConfigurationStoreError.readFailed
            }
            if result.count == 0 { break }
            data.append(contentsOf: buffer.prefix(result.count))
            if data.count > maximum { break }
        }
        return RawFile(bytes: data, identity: FileIdentity(attributes))
    }

    private static func openRecovery(in directory: Int32, create: Bool) throws -> Int32? {
        let flags = O_RDONLY | O_DIRECTORY | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW
        var opened = openChild(quarantineDirectoryName, in: directory, flags: flags)
        if opened.descriptor < 0 && opened.error == ENOENT {
            guard create else { return nil }
            if !retryStatus({ mkdirat(directory, quarantineDirectoryName, mode_t(0o700)) }), errno != EEXIST {
                throw GestureConfigurationStoreError.quarantineFailed
            }
            opened = openChild(quarantineDirectoryName, in: directory, flags: flags)
        }
        guard opened.descriptor >= 0 else { throw GestureConfigurationStoreError.quarantineFailed }
        var attributes = stat()
        guard retryStatus({ fstat(opened.descriptor, &attributes) }),
              attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              attributes.st_mode & mode_t(0o777) == mode_t(0o700) else {
            _ = close(opened.descriptor)
            throw GestureConfigurationStoreError.quarantineFailed
        }
        return opened.descriptor
    }

    private static func recoveryExists(in directory: Int32) throws -> Bool {
        guard let descriptor = try openRecovery(in: directory, create: false) else { return false }
        _ = close(descriptor)
        return true
    }

    private static func quarantine(_ source: FileIdentity, in directory: Int32) throws {
        guard let recovery = try openRecovery(in: directory, create: true) else {
            throw GestureConfigurationStoreError.quarantineFailed
        }
        defer { _ = close(recovery) }
        let artifact = "quarantine-\(UUID().uuidString).json"
        let placeholder = openChild(artifact, in: recovery,
                                    flags: O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC | O_NOFOLLOW,
                                    mode: mode_t(0o600))
        guard placeholder.descriptor >= 0 else { throw GestureConfigurationStoreError.quarantineFailed }
        var committed = false
        defer {
            _ = close(placeholder.descriptor)
            if !committed { _ = retryStatus { unlinkat(recovery, artifact, 0) } }
        }
        guard retryStatus({ fchmod(placeholder.descriptor, mode_t(0o600)) }) else {
            throw GestureConfigurationStoreError.quarantineFailed
        }
        var current = stat()
        guard retryStatus({ fstatat(directory, fileName, &current, AT_SYMLINK_NOFOLLOW) }),
              current.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG), FileIdentity(current) == source else {
            throw GestureConfigurationStoreError.quarantineFailed
        }
        guard retryStatus({ renameat(directory, fileName, recovery, artifact) }) else {
            throw GestureConfigurationStoreError.quarantineFailed
        }
        committed = true
        guard retryStatus({ fsync(recovery) }), retryStatus({ fsync(directory) }) else {
            throw GestureConfigurationStoreError.quarantineCommittedButNotDurable
        }
    }

    private static func writeAll(_ data: Data, to descriptor: Int32) throws {
        try data.withUnsafeBytes { bytes in
            guard let base = bytes.baseAddress else {
                if bytes.isEmpty { return }
                throw GestureConfigurationStoreError.writeFailed
            }
            var offset = 0
            while offset < bytes.count {
                let requested = min(64 * 1024, bytes.count - offset)
                #if canImport(Darwin)
                let count = Darwin.write(descriptor, base.advanced(by: offset), requested)
                #elseif canImport(Glibc)
                let count = Glibc.write(descriptor, base.advanced(by: offset), requested)
                #endif
                let failure = errno
                if count < 0 && failure == EINTR { continue }
                guard count > 0 else { throw GestureConfigurationStoreError.writeFailed }
                offset += count
            }
        }
    }

    private static func retryStatus(_ operation: () -> Int32) -> Bool {
        var result: Int32
        repeat { result = operation() } while result < 0 && errno == EINTR
        return result == 0
    }
}
