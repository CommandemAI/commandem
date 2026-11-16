import Darwin
import Foundation

// Separate from legacy announce stages/receipts: a stored named note survives
// app restarts and never becomes a legacy provider-wide draft or skipped note.
struct NamedAnnounceRecord: Codable, Equatable, Sendable {
    enum Outcome: String, Codable, Sendable { case stored, uncertain, delivered, expired, cancelled }

    let schema_version: Int
    let id: String
    let name: String
    let project: String
    let preference_key: String
    var message: String?
    let from: String?
    let from_project: String?
    // Sender tab's permanent @name (additive; stamped Go-side at stage time).
    var from_name: String? = nil
    // Sender tab's declared role id (additive; stamped Go-side).
    var role: String? = nil
    // Sent by the human owner (additive; Go-stamped). Never with a sender/role.
    var from_owner: Bool? = nil
    var options: [String]?
    let created_at: String
    let expires_at: String
    var outcome: Outcome
    var resolved_at: String?
    var recipient_address: String?
    // Default keeps existing schema-1 memberwise initializers source-compatible.
    var auto_resume: ChatLimitResumeSpec.Binding? = nil

    var createdDate: Date? { Self.date(created_at) }
    var expiryDate: Date? { Self.date(expires_at) }

    // One shared pair of formatters. Constructing an ISO8601DateFormatter is
    // expensive and the prune sort used to build two per comparison (2026-11-12
    // live sample: 83% of a background thread burning a core). The formatters
    // are guarded by a lock because the same instance is reused across threads.
    private final class Formatters: @unchecked Sendable {
        let lock = NSLock()
        var creations = 0
        let fractional: ISO8601DateFormatter
        let plain: ISO8601DateFormatter
        init() {
            fractional = ISO8601DateFormatter()
            fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
            plain = ISO8601DateFormatter()
            creations = 2
        }
    }
    private static let formatters = Formatters()

    /// Test-visible count of ISO8601DateFormatter constructions by this type
    /// (a constant 2 in production; it used to grow per call).
    static var formatterCreations: Int {
        formatters.lock.lock(); defer { formatters.lock.unlock() }
        return formatters.creations
    }

    static func date(_ value: String) -> Date? {
        let f = formatters
        f.lock.lock(); defer { f.lock.unlock() }
        return f.fractional.date(from: value) ?? f.plain.date(from: value)
    }

    static func stamp(_ value: Date) -> String {
        let f = formatters
        f.lock.lock(); defer { f.lock.unlock() }
        return f.fractional.string(from: value)
    }

    // Terminal observation is quantized upward to milliseconds. Original Go
    // RFC3339Nano identity timestamps stay byte-for-byte unchanged. Advancing
    // the parsed lower-bound millisecond avoids a rounded-down resolution
    // preceding a same-millisecond created_at/expires_at on Go readback.
    static func terminalStamp(_ observation: Date, lowerBound: Date) -> String {
        let milliseconds = max(ceil(observation.timeIntervalSince1970 * 1000),
                               floor(lowerBound.timeIntervalSince1970 * 1000) + 1)
        return stamp(Date(timeIntervalSince1970: milliseconds / 1000))
    }

    func valid() -> Bool {
        guard (schema_version == 1 && auto_resume == nil)
                || (schema_version == 2 && auto_resume.map(Self.validAutoResume) == true)
        else { return false }
        guard Self.token(id, max: 128), Self.text(name, max: 48),
              name.range(of: "^[a-z][a-z0-9-]{0,47}$", options: .regularExpression) != nil,
              Self.text(project, max: 512), Self.preferenceKey(preference_key, project: project),
              let created = createdDate, let expiry = expiryDate,
              expiry.timeIntervalSince(created) == 7 * 24 * 60 * 60,
              from.map({ Self.lane($0, exact: false) }) ?? true,
              from_project.map({ Self.text($0, max: 512) }) ?? true,
              from_name.map({ AnnounceWatch.permanentName($0) != nil }) ?? true,
              role.map({ AnnounceWatch.knownRole($0) != nil }) ?? true,
              from_owner != true || ((from ?? "").isEmpty && role == nil) else { return false }
        switch outcome {
        case .stored:
            guard let message, !message.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                  message.utf8.count <= 8192,
                  resolved_at == nil, recipient_address == nil else { return false }
            return options.map {
                $0.count <= 16 && $0.allSatisfy {
                    !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && $0.utf8.count <= 1024
                }
            } ?? true
        case .uncertain, .delivered, .expired, .cancelled:
            guard message == nil, options == nil,
                  let resolved_at, let resolved = Self.date(resolved_at), resolved >= created else { return false }
            if outcome == .cancelled { return auto_resume != nil && recipient_address == nil }
            if let binding = auto_resume, outcome == .uncertain || outcome == .delivered,
               recipient_address != binding.ownerAddress { return false }
            return outcome == .expired ? recipient_address == nil && resolved >= expiry
                : recipient_address.map({ Self.lane($0, exact: true) }) == true
        }
    }

    private static func token(_ value: String, max: Int) -> Bool {
        !value.isEmpty && value.utf8.count <= max && value.utf8.allSatisfy {
            (48...57).contains($0) || (65...90).contains($0) || (97...122).contains($0)
                || $0 == 45 || $0 == 95 || $0 == 46
        }
    }

    private static func text(_ value: String, max: Int) -> Bool {
        !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && value.utf8.count <= max
            && !value.unicodeScalars.contains { $0.value < 0x20 || $0.value == 0x7f }
    }

    // Preference namespaces contain the app's U+0001 secondary/tab separator.
    // Preserve that full key exactly; never truncate it to a displayed tab ID.
    private static func preferenceKey(_ value: String, project: String) -> Bool {
        (value == project || value.hasPrefix(project + "\u{1}")) && value.utf8.count <= 4096
            && !value.unicodeScalars.contains { ($0.value < 0x20 && $0.value != 1) || $0.value == 0x7f }
    }

    private static func lane(_ value: String, exact: Bool) -> Bool {
        guard text(value, max: 128) else { return false }
        if !exact, !value.contains("@"), token(value, max: 128) { return true }
        let provider = "(?:[a-z][a-z0-9_:-]*|api:[A-Za-z0-9][A-Za-z0-9_.-]*)"
        let instance = "@[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"
        return value.range(of: "^" + provider + ((exact || value.contains("@")) ? instance : "") + "$",
                           options: .regularExpression) != nil
    }

    static func validAddress(_ value: String) -> Bool { lane(value, exact: true) }

    private static func validAutoResume(_ binding: ChatLimitResumeSpec.Binding) -> Bool {
        guard token(binding.episode, max: 128), token(binding.sessionID, max: 128),
              ["claude", "codex"].contains(binding.agent),
              validAddress(binding.ownerAddress), binding.ownerAddress.hasPrefix(binding.agent + "@"),
              binding.account.range(of: "^[A-Za-z0-9][A-Za-z0-9_.-]{0,47}$",
                                    options: .regularExpression) != nil,
              binding.account.lowercased() != "default" || binding.account == "default",
              let rejected = date(binding.rejectedAt), let reset = date(binding.resetAt),
              rejected.timeIntervalSince1970 != -62_135_596_800,
              reset.timeIntervalSince1970 != -62_135_596_800, reset >= rejected else { return false }
        return true
    }
}

enum NamedAnnounceStore {
    static let maxBytes = 16 * 1024
    static let maxFiles = 1024
    static let maxPending = 512
    static let maxHistory = 512

    struct DirectorySignature: Equatable {
        let device: dev_t, inode: ino_t, sec: Int, nsec: Int
        init?(_ descriptor: Int32) {
            var info = stat()
            guard fstat(descriptor, &info) == 0 else { return nil }
            device = info.st_dev; inode = info.st_ino
            sec = info.st_mtimespec.tv_sec; nsec = info.st_mtimespec.tv_nsec
        }
    }
    nonisolated(unsafe) private static var cleanSignatures: [String: DirectorySignature] = [:]
    private static func cleanSignature(for directory: URL) -> DirectorySignature? {
        scanLock.lock(); defer { scanLock.unlock() }
        return cleanSignatures[directory.path]
    }
    private static func rememberClean(_ signature: DirectorySignature, for directory: URL) {
        scanLock.lock(); cleanSignatures[directory.path] = signature; scanLock.unlock()
    }

    // Test-visible number of full history scans performed by pruneHistory.
    nonisolated(unsafe) private static var scanTotal = 0
    private static let scanLock = NSLock()
    static var pruneScanCount: Int { scanLock.lock(); defer { scanLock.unlock() }; return scanTotal }
    private static func noteScan() { scanLock.lock(); scanTotal += 1; scanLock.unlock() }
    nonisolated(unsafe) static var dirOverride: URL?

    static var dir: URL {
        dirOverride ?? ThemeStore.supportDir.appendingPathComponent("announce_named", isDirectory: true)
    }

    enum Refusal: Error { case unsafeDirectory, unsafeFile, invalidRecord, changed, busy, io }

    // Per-call immutable dependencies keep fault controls local. Production
    // retains the exact existing one-shot flock and close system calls.
    struct LockSystemCalls: Sendable {
        let flockCall: @Sendable (Int32, Int32) -> Int32
        let close: @Sendable (Int32) -> Int32

        static var system: Self {
            Self(flockCall: { flock($0, $1) }, close: { Darwin.close($0) })
        }
    }

    // Test-visible number of full directory reads performed by pending().
    nonisolated(unsafe) private static var pendingScanTotal = 0
    static var pendingScanCount: Int { scanLock.lock(); defer { scanLock.unlock() }; return pendingScanTotal }

    // Cheap change signal for the drain tick: one open + fstat, no directory read.
    static func directorySignature(directory: URL = dir) -> DirectorySignature? {
        guard let descriptor = try? openDirectory(directory) else { return nil }
        defer { Darwin.close(descriptor) }
        return DirectorySignature(descriptor)
    }

    // Only an existing private store is observed. The app never scaffolds a
    // store just to check whether a CLI note arrived.
    static func pending(directory: URL = dir, now: Date = Date()) throws -> [NamedAnnounceRecord] {
        let descriptor = try openDirectory(directory)
        defer { Darwin.close(descriptor) }
        scanLock.lock(); pendingScanTotal += 1; scanLock.unlock()
        let records = try readRecords(in: descriptor).filter { $0.outcome == .stored }
        let pendingCount = records.filter { now < ($0.expiryDate ?? .distantPast) }.count
        guard pendingCount <= maxPending else { throw Refusal.unsafeDirectory }
        let dated = records.map { (record: $0, created: $0.createdDate ?? .distantPast) }
        return dated.sorted {
            if $0.created == $1.created { return $0.record.id < $1.record.id }
            return $0.created < $1.created
        }.map(\.record)
    }

    // Retain recent content-free history without eventually turning every
    // enqueue into a permanent capacity refusal. Stored records, including
    // those past TTL, are never deleted here: drain must clear their body and
    // record the actual expiry outcome first. No lock spans chat dispatch.
    //
    // LOCK SCOPE (2026-11-03, evidence: `announce --to @name` refused with
    // "named store is busy ... held the lock across ~122-127 attempts over
    // 5.0s" three times under ordinary load while exact-address sends, which
    // never touch this lock, succeeded). Mechanism: this ran twice per 3s
    // drain tick on a background-QoS task and held `.mailbox.lck` for the
    // WHOLE directory scan (open, size-check, decode and validate up to 1024
    // records) even when nothing needed removing, which is almost always. A
    // CPU-starved background holder keeps the flock while descheduled, so the
    // CLI's bounded wait expired. Fix: do the scan unlocked and take the lock
    // only to delete the (usually zero, never many) records past the
    // retention cap, re-reading each one under the lock first. Terminal
    // records are immutable, so the unlocked scan cannot pick a record that
    // later changes; a record that raced away is simply skipped next tick.
    static func pruneHistory(directory: URL = dir, alwaysLock: Bool = false,
                             lockObservations: MailboxLockObservation.Recorder = .process,
                       lockSystemCalls: LockSystemCalls = .system) throws {
        let descriptor = try openDirectory(directory)
        defer { Darwin.close(descriptor) }
        // Skip the whole scan when the directory is byte-for-byte the one the
        // last clean scan saw. Every record transition is a rename into the
        // directory (and every enqueue a create), both of which bump the
        // directory mtime, so an unchanged signature means no record changed.
        // The signature is read BEFORE the scan: a write racing the scan
        // changes it and forces the next tick to rescan.
        let signature = DirectorySignature(descriptor)
        if !alwaysLock, let signature, cleanSignature(for: directory) == signature { return }
        noteScan()
        let terminal = historyOrder(try readRecords(in: descriptor).filter { $0.outcome != .stored })
        let excess = Array(terminal.dropFirst(maxHistory))
        // `alwaysLock` is a test seam: lock-contention controls need the lock
        // path exercised even on a directory with nothing to remove.
        guard !excess.isEmpty || alwaysLock else {
            if let signature { rememberClean(signature, for: directory) }
            return
        }
        let lock = try exclusiveLock(directory: descriptor, operation: .pruneHistory, recorder: lockObservations,
                                     systemCalls: lockSystemCalls)
        defer { lock.release() }
        var removed = false
        for record in excess {
            // ID/filename/body/state were validated by the bounded reader.
            // Re-read under the shared CLI/native lock immediately before
            // deletion so a cooperative writer cannot turn it into pending.
            guard try read(name: record.id + ".json", directory: descriptor) == record else { throw Refusal.changed }
            // Records are archived, never deleted. If the archive append fails
            // the record stays live (the live cap may be exceeded) and the
            // failure was already logged by name; try the next record.
            do { try AnnounceArchive.append(kind: .named, id: record.id, reason: .pruned, record: record,
                                                directory: AnnounceArchive.directory(forLive: directory)) }
            catch { continue }
            guard unlinkat(descriptor, record.id + ".json", 0) == 0 else { throw Refusal.io }
            removed = true
        }
        if removed, fsync(descriptor) != 0 { throw Refusal.io }
    }

    // Newest resolution first; ties break by id descending; an unparsable or
    // missing resolved_at sorts as distantPast.
    static func historyOrder(_ records: [NamedAnnounceRecord]) -> [NamedAnnounceRecord] {
        // Decorate once: each date is parsed once per record, not per comparison.
        let decorated = records.map {
            (record: $0, resolved: $0.resolved_at.flatMap(NamedAnnounceRecord.date) ?? Date.distantPast)
        }
        return decorated.sorted {
            $0.resolved == $1.resolved ? $0.record.id > $1.record.id : $0.resolved > $1.resolved
        }.map(\.record)
    }

    private static func readRecords(in descriptor: Int32) throws -> [NamedAnnounceRecord] {
        let duplicate = dup(descriptor)
        guard duplicate >= 0 else { throw Refusal.io }
        guard let stream = fdopendir(duplicate) else { Darwin.close(duplicate); throw Refusal.io }
        defer { closedir(stream) }
        var names: [String] = []
        var count = 0
        while let entry = readdir(stream) {
            let name = withUnsafePointer(to: &entry.pointee.d_name) { pointer in
                pointer.withMemoryRebound(to: CChar.self, capacity: Int(NAME_MAX) + 1) { String(cString: $0) }
            }
            if name == "." || name == ".." { continue }
            count += 1
            guard count <= maxFiles + 2 else { throw Refusal.unsafeDirectory }
            if name.hasSuffix(".json") { names.append(name) }
        }
        guard names.count <= maxFiles else { throw Refusal.unsafeDirectory }
        var records: [NamedAnnounceRecord] = []
        for name in names.sorted() {
            // Corrupt/unrecognized files remain untouched for the CLI's
            // diagnostic path. No deletion/quarantine guesses in the watcher.
            guard let record = try? read(name: name, directory: descriptor) else { continue }
            records.append(record)
        }
        return records
    }

    static func current(_ expected: NamedAnnounceRecord, directory: URL = dir) throws -> NamedAnnounceRecord {
        let descriptor = try openDirectory(directory)
        defer { Darwin.close(descriptor) }
        let record = try read(name: expected.id + ".json", directory: descriptor)
        guard record == expected else { throw Refusal.changed }
        return record
    }

    // Claim before dispatch, under the same brief CLI/native lock. Only the
    // caller retains the original body in memory. A crash or a missing pipe
    // acknowledgment leaves a content-free uncertain terminal, never a retry.
    static func claim(_ expected: NamedAnnounceRecord, recipient: String,
                      now: Date, directory: URL = dir,
                      lockObservations: MailboxLockObservation.Recorder = .process,
                      lockSystemCalls: LockSystemCalls = .system) throws -> NamedAnnounceRecord {
        guard expected.outcome == .stored,
              let created = expected.createdDate, let expiry = expected.expiryDate,
              created <= now, now < expiry else { throw Refusal.invalidRecord }
        return try transition(expected, outcome: .uncertain, recipient: recipient,
                              now: now, directory: directory, operation: .claimNamed,
                              lockObservations: lockObservations, lockSystemCalls: lockSystemCalls)
    }

    static func finish(_ expected: NamedAnnounceRecord, outcome: NamedAnnounceRecord.Outcome,
                       recipient: String? = nil, now: Date, directory: URL = dir,
                       lockObservations: MailboxLockObservation.Recorder = .process,
                       lockSystemCalls: LockSystemCalls = .system) throws {
        switch (expected.outcome, outcome) {
        case (.stored, .expired):
            guard let expiry = expected.expiryDate, now >= expiry,
                  recipient == nil else { throw Refusal.invalidRecord }
        case (.uncertain, .delivered):
            guard recipient == expected.recipient_address else { throw Refusal.invalidRecord }
        default:
            throw Refusal.invalidRecord
        }
        _ = try transition(expected, outcome: outcome, recipient: recipient,
                           now: now, directory: directory,
                           operation: outcome == .expired ? .finishExpired : .finishDelivered,
                           lockObservations: lockObservations, lockSystemCalls: lockSystemCalls)
    }

    private static func transition(_ expected: NamedAnnounceRecord,
                                   outcome: NamedAnnounceRecord.Outcome,
                                   recipient: String?, now: Date,
                                   directory: URL, operation: MailboxLockObservation.Operation,
                                   lockObservations: MailboxLockObservation.Recorder,
                                   lockSystemCalls: LockSystemCalls) throws -> NamedAnnounceRecord {
        let descriptor = try openDirectory(directory)
        defer { Darwin.close(descriptor) }
        let lock = try exclusiveLock(directory: descriptor, operation: operation, recorder: lockObservations,
                                     systemCalls: lockSystemCalls)
        defer { lock.release() }
        guard try read(name: expected.id + ".json", directory: descriptor) == expected else { throw Refusal.changed }
        var record = expected
        record.outcome = outcome
        record.message = nil
        record.options = nil
        guard let created = record.createdDate, let expiry = record.expiryDate else { throw Refusal.invalidRecord }
        let priorResolution = expected.resolved_at.flatMap(NamedAnnounceRecord.date) ?? created
        record.resolved_at = NamedAnnounceRecord.terminalStamp(
            now, lowerBound: outcome == .expired ? expiry : max(created, priorResolution))
        record.recipient_address = recipient
        guard record.valid() else { throw Refusal.invalidRecord }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        let data = try encoder.encode(record)
        guard data.count <= maxBytes else { throw Refusal.invalidRecord }
        let temporary = ".announce-" + expected.id + "." + UUID().uuidString + ".tmp"
        let file = openat(descriptor, temporary, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
        guard file >= 0 else { throw Refusal.io }
        var renamed = false
        defer {
            Darwin.close(file)
            if !renamed { unlinkat(descriptor, temporary, 0) }
        }
        try data.withUnsafeBytes { bytes in
            var offset = 0
            while offset < bytes.count {
                let written = Darwin.write(file, bytes.baseAddress!.advanced(by: offset), bytes.count - offset)
                if written < 0 && errno == EINTR { continue }
                guard written > 0 else { throw Refusal.io }
                offset += written
            }
        }
        guard fsync(file) == 0,
              renameat(descriptor, temporary, descriptor, expected.id + ".json") == 0 else { throw Refusal.io }
        renamed = true
        guard fsync(descriptor) == 0 else { throw Refusal.io }
        return record
    }

    private static func read(name: String, directory: Int32) throws -> NamedAnnounceRecord {
        guard !name.contains("/"), name.hasSuffix(".json") else { throw Refusal.unsafeFile }
        let file = openat(directory, name, O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC)
        guard file >= 0 else { throw Refusal.unsafeFile }
        defer { Darwin.close(file) }
        var before = stat()
        guard fstat(file, &before) == 0, safeRegular(before),
              UInt64(before.st_size) <= UInt64(maxBytes) else { throw Refusal.unsafeFile }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: maxBytes + 1)
        while true {
            let count = buffer.withUnsafeMutableBytes { Darwin.read(file, $0.baseAddress, $0.count) }
            if count < 0 && errno == EINTR { continue }
            guard count >= 0 else { throw Refusal.io }
            if count == 0 { break }
            data.append(contentsOf: buffer.prefix(count))
            guard data.count <= maxBytes else { throw Refusal.unsafeFile }
        }
        var after = stat()
        guard fstat(file, &after) == 0, safeRegular(after), before.st_dev == after.st_dev,
              before.st_ino == after.st_ino, before.st_size == after.st_size,
              before.st_mtimespec.tv_sec == after.st_mtimespec.tv_sec,
              before.st_mtimespec.tv_nsec == after.st_mtimespec.tv_nsec,
              data.count == Int(after.st_size) else { throw Refusal.changed }
        let record = try JSONDecoder().decode(NamedAnnounceRecord.self, from: data)
        guard record.valid(), name == record.id + ".json" else { throw Refusal.invalidRecord }
        return record
    }

    private static func safeRegular(_ attributes: stat) -> Bool {
        attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG)
            && attributes.st_mode & mode_t(0o7777) == mode_t(0o600)
            && attributes.st_uid == geteuid() && attributes.st_nlink == 1 && attributes.st_size >= 0
    }

    // Internal solely for @testable real-descriptor release controls.
    // Production obtains this value only from the guarded acquisition path.
    struct HeldMailboxLock {
        let descriptor: Int32
        let observation: MailboxLockObservation.Attempt?
        let waitStarted: UInt64
        let acquired: MailboxLockObservation.Acquisition?
        let systemCalls: LockSystemCalls

        func release() {
            let beforeUnlock = observation?.now() ?? 0
            let unlocked = systemCalls.flockCall(descriptor, LOCK_UN) == 0
            let afterUnlock = observation?.now() ?? 0
            let releasedAt = unlocked ? observation?.wallNow() : nil
            let closed = systemCalls.close(descriptor) == 0
            let finishedAt = unlocked ? afterUnlock : beforeUnlock
            let release: MailboxLockObservation.Release
            switch (unlocked, closed) {
            case (true, true): release = .released
            case (false, true): release = .unlockError
            case (true, false): release = .closeError
            case (false, false): release = .unlockAndCloseError
            }
            // Attempt unlock and close before any diagnostic write. Release
            // failures remain explicit; diagnostics cannot certify a release.
            if let acquired {
                observation?.released(waitStarted: waitStarted, acquired: acquired,
                                      holdEnded: finishedAt, releasedAt: releasedAt,
                                      release: release, lowerBound: !unlocked)
            }
        }
    }

    private static func exclusiveLock(directory: Int32, operation: MailboxLockObservation.Operation,
                                      recorder: MailboxLockObservation.Recorder,
                                      systemCalls: LockSystemCalls) throws -> HeldMailboxLock {
        let observation = recorder.begin(operation)
        let lock = openat(directory, ".mailbox.lck", O_RDWR | O_CREAT | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC, 0o600)
        guard lock >= 0 else {
            observation?.refused(.error, attempts: 0)
            throw Refusal.unsafeFile
        }
        var attributes = stat()
        // Keep exactly the existing safety predicates and thrown refusal.
        guard fstat(lock, &attributes) == 0 else {
            _ = systemCalls.close(lock)
            observation?.refused(.error, attempts: 0)
            throw Refusal.busy
        }
        guard attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG),
              attributes.st_uid == geteuid(), attributes.st_nlink == 1, attributes.st_size == 0,
              [mode_t(0o600), mode_t(0o644)].contains(attributes.st_mode & mode_t(0o7777)) else {
            _ = systemCalls.close(lock)
            observation?.refused(.refused, attempts: 0)
            throw Refusal.busy
        }
        // Native admission deliberately remains one non-blocking attempt.
        let waitStarted = observation?.now() ?? 0
        guard systemCalls.flockCall(lock, LOCK_EX | LOCK_NB) == 0 else {
            let failure = errno
            let waitEnded = observation?.now() ?? 0
            let contention = failure == EWOULDBLOCK || failure == EAGAIN
            _ = systemCalls.close(lock)
            observation?.refused(contention ? .busy : .error, attempts: 1,
                                 waitStarted: waitStarted, waitEnded: waitEnded)
            throw Refusal.busy
        }
        return HeldMailboxLock(descriptor: lock, observation: observation,
                               waitStarted: waitStarted, acquired: observation?.acquired(),
                               systemCalls: systemCalls)
    }

    private static func openDirectory(_ url: URL) throws -> Int32 {
        guard url.isFileURL, url.host == nil || url.host == "" || url.host == "localhost",
              url.user == nil, url.password == nil, url.port == nil,
              url.path.hasPrefix("/"), !url.path.utf8.contains(0),
              url.path.utf8.count < Int(PATH_MAX), url.query == nil, url.fragment == nil else { throw Refusal.unsafeDirectory }
        let components = url.path.split(separator: "/")
        guard !components.isEmpty, components.allSatisfy({ $0 != "." && $0 != ".." }) else { throw Refusal.unsafeDirectory }
        var descriptor = Darwin.open("/", O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard descriptor >= 0 else { throw Refusal.unsafeDirectory }
        for component in components {
            let next = openat(descriptor, String(component), O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
            Darwin.close(descriptor)
            guard next >= 0 else { throw Refusal.unsafeDirectory }
            descriptor = next
        }
        var attributes = stat()
        guard fstat(descriptor, &attributes) == 0,
              attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              attributes.st_mode & mode_t(0o7777) == mode_t(0o700), attributes.st_uid == geteuid() else {
            Darwin.close(descriptor)
            throw Refusal.unsafeDirectory
        }
        return descriptor
    }
}
