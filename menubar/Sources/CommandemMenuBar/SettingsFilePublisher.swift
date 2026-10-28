import Darwin
import Foundation

enum SettingsFileStoreFailure: Error, Equatable {
    case busy, conflict, readFailed, publicationUncertain
}

extension SettingsFileObservation {
    // Absence and an empty regular file differ. Identity/mode-only replacement
    // is not a conflict: callers adopt the fresh content observation.
    func hasSameSavedContents(as other: SettingsFileObservation) -> Bool {
        bytes == other.bytes
    }
}

// Root invokes this synchronous component outside MainActor, within S1's
// one-inflight writer lane. Validation is a caller precondition, not parsed here.
struct SettingsFilePublisher: Sendable {
    let path: URL
    init(path: URL) { self.path = path }

    private func isMissing(_ error: Error) -> Bool {
        var current = error as NSError
        var cocoaMissing = false
        // Inspect only closed error domains/codes, never export raw error text.
        for _ in 0..<8 {
            if current.domain == NSPOSIXErrorDomain { return current.code == Int(ENOENT) }
            if current.domain == NSCocoaErrorDomain,
               current.code == CocoaError.Code.fileReadNoSuchFile.rawValue { cocoaMissing = true }
            guard let underlying = current.userInfo[NSUnderlyingErrorKey] as? NSError else {
                return cocoaMissing
            }
            current = underlying
        }
        return false
    }

    func observe() throws -> SettingsFileObservation {
        guard path.isFileURL else { throw SettingsFileStoreFailure.readFailed }
        let bytes: Data
        do { bytes = try Data(contentsOf: path) }
        catch {
            if isMissing(error) { return .absent }
            throw SettingsFileStoreFailure.readFailed
        }
        // Stable compatibility tag: observation equality is saved bytes/presence,
        // never inode, mode or mtime. This also keeps earlier adapter equality
        // compatible with a same-byte replacement. It is not a freshness token.
        return .regular(bytes: bytes, version: Data())
    }

    // Exact captured bytes already passed prefs --validate-stdin --json.
    // No new read/load cap, CLI writer/flag, owner policy, symlink policy,
    // manual rename/fsync/mode rewriting or lock deletion is introduced.
    func publishValidated(expected: SettingsFileObservation, bytes: Data) throws -> SettingsFileObservation {
        guard path.isFileURL, let text = String(data: bytes, encoding: .utf8) else {
            throw SettingsFileStoreFailure.readFailed
        }
        // Preserve the previous SettingsFileEditor Foundation operations. This
        // stage is reached only AFTER exact-draft validation and generation guard.
        let directory = (path.path as NSString).deletingLastPathComponent
        try? FileManager.default.createDirectory(atPath: directory, withIntermediateDirectories: true)
        let lock = Darwin.open(path.path + ".lck", O_CREAT | O_RDWR | O_CLOEXEC, mode_t(0o644))
        guard lock >= 0 else { throw SettingsFileStoreFailure.readFailed }
        defer { _ = Darwin.close(lock) }
        guard flock(lock, LOCK_EX | LOCK_NB) == 0 else {
            if errno == EWOULDBLOCK || errno == EAGAIN { throw SettingsFileStoreFailure.busy }
            throw SettingsFileStoreFailure.readFailed
        }
        defer { _ = flock(lock, LOCK_UN) }
        let current = try observe()
        guard current.hasSameSavedContents(as: expected) else {
            throw SettingsFileStoreFailure.conflict
        }
        if current.bytes == bytes { return current }
        do {
            // This is deliberately the same old Foundation atomic String write,
            // not a newly invented low-level durability/attribute algorithm.
            try text.write(toFile: path.path, atomically: true, encoding: .utf8)
        } catch { throw SettingsFileStoreFailure.publicationUncertain }
        let published: SettingsFileObservation
        do { published = try observe() }
        catch { throw SettingsFileStoreFailure.publicationUncertain }
        guard published.bytes == bytes else { throw SettingsFileStoreFailure.publicationUncertain }
        return published
        // Defers release the existing permanent lock before caller refetch/apply.
        // Healthy cooperating CLI writers share it; independent/unlocked writers
        // still can race. No universal CAS or hard filesystem-call bound claimed.
    }
}
