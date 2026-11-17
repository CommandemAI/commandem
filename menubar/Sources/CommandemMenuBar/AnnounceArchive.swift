import Darwin
import Foundation

// Note records are never deleted; they are archived. Before a record leaves a
// live app store (staged and named notes, outcome receipts, delivery traces) it is appended
// as one JSON line to the same archive the Go side writes:
//   <support>/announce-archive/<kind>-<UTC day>.jsonl   (dir 0700, file 0600)
// Line shape (internal/announce/archive.go ArchiveEntry):
//   {"archived_at":RFC3339,"reason":...,"kind":...,"record":<store's own JSON>}
// Privacy: the archive is exactly as private as its source store. Named records
// carry note text; receipt and trace records are content-free and so are theirs.
// Every call here runs on the store's existing background path; nothing reads an
// archive file, and nothing ever removes one.
enum AnnounceArchive {
    enum Kind: String, CaseIterable { case staged, named, receipts, trace }
    enum Reason: String, CaseIterable { case routed, expired, pruned, rotated }
    enum Failure: Error { case directory, open, write, encode }

    // Failure sink; production logs to the app's diagnostics (NSLog) by name.
    nonisolated(unsafe) static var failureSink: @Sendable (String) -> Void = {
        NSLog("commandem-announce: %@", $0)
    }

    /// The archive directory for a store whose live directory is `live`: the
    /// sibling `announce-archive`. The real stores live directly under the
    /// support directory, so theirs is `<support>/announce-archive` (what the
    /// Go reader expects); a store rooted in a temp tree archives in that tree.
    /// There is no global destination and no environment check.
    static func directory(forLive live: URL) -> URL {
        live.deletingLastPathComponent().appendingPathComponent("announce-archive", isDirectory: true)
    }

    private static let lock = NSLock()
    nonisolated(unsafe) private static var reported = Set<String>()

    static func path(kind: Kind, at: Date, directory: URL) -> URL {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX"); f.timeZone = TimeZone(identifier: "UTC")
        f.dateFormat = "yyyy-MM-dd"
        return directory.appendingPathComponent("\(kind.rawValue)-\(f.string(from: at)).jsonl")
    }

    /// Appends one record. Throws on any failure so the caller keeps the live
    /// record; the failure is logged by kind and id (never the record body).
    static func append(kind: Kind, id: String, reason: Reason, record: Data, directory: URL,
                       now: Date = Date()) throws {
        do {
            try write(kind: kind, reason: reason, record: record, directory: directory, now: now)
        } catch {
            report(kind: kind, id: id, error: error)
            throw error
        }
    }

    static func append<R: Encodable>(kind: Kind, id: String, reason: Reason, record: R, directory: URL,
                                     now: Date = Date()) throws {
        let data: Data
        do { data = try JSONEncoder().encode(record) } catch {
            report(kind: kind, id: id, error: Failure.encode); throw Failure.encode
        }
        try append(kind: kind, id: id, reason: reason, record: data, directory: directory, now: now)
    }

    private static func report(kind: Kind, id: String, error: Error) {
        lock.lock()
        let first = reported.insert(kind.rawValue + "/" + id).inserted
        if reported.count > 4096 { reported.removeAll() }
        lock.unlock()
        guard first else { return } // one line per record, not one per retry tick
        let why = (error as? Failure).map { "\($0)" } ?? "errno \(errno)"
        failureSink("archive \(kind.rawValue) record \"\(id)\" failed (\(why)), record kept in live store")
    }

    private static func write(kind: Kind, reason: Reason, record: Data, directory: URL, now: Date) throws {
        let iso = ISO8601DateFormatter()
        iso.timeZone = TimeZone(identifier: "UTC")
        iso.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let recordJSON: Any
        if let parsed = try? JSONSerialization.jsonObject(with: record, options: [.fragmentsAllowed]) {
            recordJSON = parsed
        } else {
            // Unparseable bytes are kept as evidence, as the Go side does.
            recordJSON = String(decoding: record, as: UTF8.self)
        }
        let envelope: [String: Any] = ["archived_at": iso.string(from: now), "reason": reason.rawValue,
                                       "kind": kind.rawValue, "record": recordJSON]
        guard JSONSerialization.isValidJSONObject(envelope),
              var line = try? JSONSerialization.data(withJSONObject: envelope,
                                                     options: [.sortedKeys, .withoutEscapingSlashes])
        else { throw Failure.encode }
        line.append(0x0A)

        let fm = FileManager.default
        do {
            try fm.createDirectory(at: directory, withIntermediateDirectories: true,
                                   attributes: [.posixPermissions: 0o700])
        } catch { throw Failure.directory }
        // Bind permissions and append to the same opened directory. A path
        // chmod followed an archive symlink in the owned sentinel receiver.
        let directoryFD = Darwin.open(directory.path, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard directoryFD >= 0 else { throw Failure.directory }
        defer { Darwin.close(directoryFD) }
        var directoryStat = stat()
        guard fstat(directoryFD, &directoryStat) == 0,
              directoryStat.st_uid == geteuid(), fchmod(directoryFD, 0o700) == 0 else {
            throw Failure.directory
        }
        let name = path(kind: kind, at: now, directory: directory).lastPathComponent
        let fd = Darwin.openat(directoryFD, name, O_WRONLY | O_APPEND | O_CREAT | O_NOFOLLOW | O_CLOEXEC | O_NONBLOCK, 0o600)
        guard fd >= 0 else { throw Failure.open }
        defer { Darwin.close(fd) }
        var fileStat = stat()
        guard fstat(fd, &fileStat) == 0, fileStat.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG),
              fileStat.st_uid == geteuid(), fileStat.st_nlink == 1,
              fchmod(fd, 0o600) == 0 else { throw Failure.open }
        var offset = 0
        try line.withUnsafeBytes { bytes in
            while offset < bytes.count {
                let n = Darwin.write(fd, bytes.baseAddress!.advanced(by: offset), bytes.count - offset)
                if n < 0 && errno == EINTR { continue }
                guard n > 0 else { throw Failure.write }
                offset += n
            }
        }
        guard fsync(fd) == 0 else { throw Failure.write }
    }
}
