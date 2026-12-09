import Darwin
import Foundation

/// Advisory evidence only. All filesystem work stays on the serial utility queue;
/// refusal never cancels, retries or certifies a chat dispatch.
final class AnnounceDeliveryTraceStore: @unchecked Sendable {
    enum Stage: String, Codable, Sendable, CaseIterable {
        case laneSelected = "lane_selected", writeStarted = "write_started", bytesWritten = "bytes_written"
        case turnStarted = "turn_started"
        case providerAcknowledged = "provider_acknowledged", privacyRefused = "privacy_refused", retired
    }
    enum Acknowledgement: String, Codable, Sendable, CaseIterable { case unknown, unavailable, codexSteer = "codex_steer" }
    enum Reason: String, Codable, Sendable, CaseIterable {
        case writeFailed = "write_failed", privacyRefused = "privacy_refused"
        case processRetired = "process_retired", observerCapacity = "observer_capacity"
        case confirmationDeadline = "confirmation_deadline"
        case observerFailed = "observer_failed", routingUnobserved = "routing_unobserved"
    }
    enum Refusal: Error, Equatable {
        case invalidRecord, invalidBinding, rebind, receiverCapacity, noteCapacity, stageCapacity
        case observerCapacity, fileCapacity, unsafeDirectory, unsafeFile, changed, busy, storage, missing
    }
    struct Event: Codable, Equatable, Sendable {
        let stage: Stage
        let at: String
        let reason: Reason?
        let episode_id: String?
    }
    struct Receiver: Codable, Equatable, Sendable {
        let lane: String
        var bubble_id: UUID?
        var generation: Int?
        var acknowledgement: Acknowledgement
        var stages: [Event]
    }
    struct Record: Codable, Equatable, Sendable {
        let schema_version: Int
        let id: String
        let selected_at: String
        let confirmation_deadline: String
        var receivers: [Receiver]
        var overflow_count: Int
    }
    static let maxNotes = 500, maxBytes = 64 * 1024, maxReceivers = 16, maxStages = 8
    static let shared = AnnounceDeliveryTraceStore(directory:
        ThemeStore.supportDir.appendingPathComponent("announce_delivery", isDirectory: true))
    #if DEBUG
    nonisolated(unsafe) static var testingOverride: AnnounceDeliveryTraceStore?
    #endif
    static var active: AnnounceDeliveryTraceStore {
        #if DEBUG
        if let testingOverride { return testingOverride }
        #endif
        return shared
    }
    private let directory: URL
    private let archiveDirectory: URL
    private let now: @Sendable () -> Date
    private let queue = DispatchQueue(label: "commandem.announce-delivery", qos: .utility)
    private let admission = NSLock()
    private var pending = 0
    private var failure: Refusal?

    /// `archiveDirectory` defaults to the sibling `announce-archive` of `directory`
    /// (never a global), so every instance has a destination tied to its own root.
    init(directory: URL, archiveDirectory: URL? = nil, now: @escaping @Sendable () -> Date = { Date() }) {
        self.directory = directory
        self.archiveDirectory = archiveDirectory ?? AnnounceArchive.directory(forLive: directory)
        self.now = now
    }
    fileprivate func selectedTime() -> Date { now() }
    fileprivate static func validID(_ value: String) -> Bool {
        !value.isEmpty && value.utf8.count <= 128 && value.utf8.allSatisfy {
            (48...57).contains($0) || (65...90).contains($0) || (97...122).contains($0)
                || $0 == 45 || $0 == 95 || $0 == 46
        } && value != "." && value != ".."
    }
    private func failed(_ error: Refusal) {
        admission.lock(); if failure == nil { failure = error }; admission.unlock()
    }
    fileprivate func record(id: String, lane: String, selected: Date, bubble: UUID? = nil,
                            generation: Int? = nil, stage: Stage, acknowledgement: Acknowledgement? = nil,
                            reason: Reason? = nil, episodeID: String? = nil) {
        admission.lock()
        guard pending < 1024 else {
            if failure == nil { failure = .observerCapacity }; admission.unlock(); return
        }
        pending += 1; admission.unlock()
        queue.async { [self] in
            defer { admission.lock(); pending -= 1; admission.unlock() }
            do {
                // An observer failure is sticky for this process lifetime.
                // A later successful write must not certify that a missing
                // ACK was a provider failure rather than lost evidence.
                admission.lock(); let degraded = failure != nil; admission.unlock()
                try update(id: id, lane: lane, selected: selected, at: now(), bubble: bubble,
                           generation: generation, stage: degraded ? .retired : stage,
                           acknowledgement: degraded ? nil : acknowledgement,
                           reason: degraded ? .observerFailed : reason,
                           episodeID: degraded ? nil : episodeID)
            } catch let error as Refusal { failed(error) }
            catch { failed(.storage) } // Never retain or print a raw error/path/body.
        }
    }
    func flushForTesting() throws {
        queue.sync {}
        admission.lock(); let error = failure; admission.unlock()
        if let error { throw error }
    }
    func snapshotForTesting(id: String) throws -> Record? {
        try flushForTesting()
        return try queue.sync {
            guard Self.validID(id) else { throw Refusal.invalidRecord }
            let fd: Int32
            do { fd = try openDirectory(create: false) } catch Refusal.missing { return nil }
            defer { Darwin.close(fd) }
            return try read(id: id, directory: fd)
        }
    }
    private func update(id: String, lane: String, selected: Date, at: Date, bubble: UUID?, generation: Int?,
                        stage: Stage, acknowledgement: Acknowledgement?, reason: Reason?, episodeID: String?) throws {
        guard Self.validID(id), NamedAnnounceRecord.validAddress(lane),
              episodeID.map(Self.validEpisodeID) ?? true
        else { throw Refusal.invalidRecord }
        guard (bubble == nil) == (generation == nil), generation.map({ $0 >= 0 }) ?? true
        else { throw Refusal.invalidBinding }
        let fd = try openDirectory(create: true); defer { Darwin.close(fd) }
        let lock = openat(fd, ".delivery.lck", O_RDWR | O_CREAT | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC, 0o600)
        guard lock >= 0 else { throw Refusal.unsafeFile }
        defer { Darwin.close(lock) }
        var info = stat()
        guard fstat(lock, &info) == 0, safeRegular(info), info.st_size == 0 else { throw Refusal.unsafeFile }
        guard flock(lock, LOCK_EX | LOCK_NB) == 0 else { throw Refusal.busy }
        defer { flock(lock, LOCK_UN) }
        var record: Record
        if let prior = try read(id: id, directory: fd) { record = prior }
        else {
            if try noteCount(directory: fd) >= Self.maxNotes {
                // Rotate the oldest COMPLETED notes to the archive and keep
                // recording. Active notes stay live; capacity is refused only
                // when nothing can be archived (archive failure or all active).
                try rotateCompleted(directory: fd)
                guard try noteCount(directory: fd) < Self.maxNotes else { throw Refusal.noteCapacity }
            }
            record = Record(schema_version: 1, id: id, selected_at: NamedAnnounceRecord.stamp(selected),
                confirmation_deadline: NamedAnnounceRecord.stamp(selected.addingTimeInterval(30)),
                receivers: [], overflow_count: 0)
        }
        let index: Int
        if let existing = record.receivers.firstIndex(where: { $0.lane == lane }) { index = existing }
        else {
            guard record.receivers.count < Self.maxReceivers else {
                if record.overflow_count < Int.max { record.overflow_count += 1 }
                try write(record, directory: fd); throw Refusal.receiverCapacity
            }
            index = record.receivers.count
            record.receivers.append(Receiver(lane: lane, acknowledgement: .unknown,
                stages: [Event(stage: .laneSelected, at: NamedAnnounceRecord.stamp(selected), reason: nil, episode_id: nil)]))
        }
        var receiver = record.receivers[index]
        if let bubble, let generation {
            guard receiver.bubble_id == nil || (receiver.bubble_id == bubble && receiver.generation == generation)
            else { throw Refusal.rebind }
            receiver.bubble_id = bubble; receiver.generation = generation
        }
        if let acknowledgement, acknowledgement != .unknown {
            guard receiver.acknowledgement == .unknown || receiver.acknowledgement == acknowledgement
            else { throw Refusal.invalidRecord }
            if acknowledgement == .codexSteer {
                guard lane.hasPrefix("codex@"), bubble != nil, generation != nil else { throw Refusal.invalidBinding }
            }
            receiver.acknowledgement = acknowledgement
        }
        if stage == .providerAcknowledged {
            guard acknowledgement == .codexSteer, lane.hasPrefix("codex@"),
                  bubble != nil, generation != nil else { throw Refusal.invalidBinding }
        }
        if let existing = receiver.stages.firstIndex(where: { $0.stage == stage }) {
            // A later failure must not be hidden by an earlier retirement.
            if stage == .retired, let reason, reason != .confirmationDeadline,
               receiver.stages[existing].reason == .confirmationDeadline || reason == .observerFailed || reason == .writeFailed {
                let prior = receiver.stages[existing]
                receiver.stages[existing] = Event(stage: stage, at: prior.at, reason: reason, episode_id: episodeID)
            }
        } else {
            guard receiver.stages.count < Self.maxStages else { throw Refusal.stageCapacity }
            receiver.stages.append(Event(stage: stage, at: NamedAnnounceRecord.stamp(at), reason: reason, episode_id: episodeID))
        }
        record.receivers[index] = receiver
        try write(record, directory: fd)
    }
    // Rotation frees a batch at once so the directory scan below is paid once
    // per `rotationBatch` new notes, not on every note at the cap.
    static let rotationBatch = 50
    private func isCompleted(_ record: Record) -> Bool {
        record.receivers.allSatisfy { r in
            r.stages.contains { $0.stage == .retired || $0.stage == .privacyRefused || $0.stage == .providerAcknowledged }
        }
    }
    private func rotateCompleted(directory fd: Int32) throws {
        let copy = dup(fd)
        guard copy >= 0 else { throw Refusal.storage }
        guard let stream = fdopendir(copy) else { Darwin.close(copy); throw Refusal.storage }
        rewinddir(stream) // a dup'd descriptor shares its offset with earlier scans
        var ids: [String] = []
        while let entry = readdir(stream) {
            let name = withUnsafePointer(to: &entry.pointee.d_name) {
                $0.withMemoryRebound(to: CChar.self, capacity: Int(NAME_MAX) + 1) { String(cString: $0) }
            }
            if name.hasSuffix(".json") { ids.append(String(name.dropLast(5))) }
        }
        closedir(stream)
        var done: [Record] = []
        for id in ids where Self.validID(id) {
            if let record = try? read(id: id, directory: fd), isCompleted(record) { done.append(record) }
        }
        done.sort { $0.selected_at == $1.selected_at ? $0.id < $1.id : $0.selected_at < $1.selected_at }
        let target = max(ids.count - (Self.maxNotes - Self.rotationBatch), 1)
        var removed = false
        defer { if removed { fsync(fd) } }
        for record in done.prefix(target) {
            do { try AnnounceArchive.append(kind: .trace, id: record.id, reason: .rotated, record: record, directory: archiveDirectory) }
            catch { throw Refusal.noteCapacity } // archive failed: keep live, report capacity
            guard unlinkat(fd, record.id + ".json", 0) == 0 else { throw Refusal.storage }
            removed = true
        }
    }
    private func validate(_ record: Record) throws {
        guard record.schema_version == 1, Self.validID(record.id), record.overflow_count >= 0,
              let selected = NamedAnnounceRecord.date(record.selected_at),
              let deadline = NamedAnnounceRecord.date(record.confirmation_deadline),
              deadline.timeIntervalSince(selected) == 30,
              !record.receivers.isEmpty, record.receivers.count <= Self.maxReceivers,
              Set(record.receivers.map(\.lane)).count == record.receivers.count else { throw Refusal.invalidRecord }
        for receiver in record.receivers {
            guard NamedAnnounceRecord.validAddress(receiver.lane),
                  (receiver.bubble_id == nil) == (receiver.generation == nil), receiver.generation.map({ $0 >= 0 }) ?? true,
                  !receiver.stages.isEmpty, receiver.stages.count <= Self.maxStages,
                  Set(receiver.stages.map(\.stage)).count == receiver.stages.count else { throw Refusal.invalidRecord }
            if receiver.acknowledgement == .codexSteer || receiver.stages.contains(where: { $0.stage == .providerAcknowledged }) {
                guard receiver.lane.hasPrefix("codex@"), receiver.bubble_id != nil, receiver.generation != nil,
                      receiver.acknowledgement == .codexSteer else { throw Refusal.invalidRecord }
            }
            for event in receiver.stages {
                guard NamedAnnounceRecord.date(event.at) != nil,
                      event.episode_id.map(Self.validEpisodeID) ?? true
                else { throw Refusal.invalidRecord }
            }
        }
    }
    private static func validEpisodeID(_ value: String) -> Bool {
        value.hasPrefix("pvr-") && value.utf8.count == 28 && value.dropFirst(4).utf8.allSatisfy {
            (48...57).contains($0) || (97...102).contains($0)
        }
    }
    private func safeRegular(_ info: stat) -> Bool {
        info.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG) && info.st_mode & 0o7777 == 0o600
            && info.st_uid == geteuid() && info.st_nlink == 1 && info.st_size >= 0
    }
    private func read(id: String, directory: Int32) throws -> Record? {
        let fd = openat(directory, id + ".json", O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC)
        if fd < 0 { if errno == ENOENT { return nil }; throw Refusal.unsafeFile }
        defer { Darwin.close(fd) }
        var before = stat()
        guard fstat(fd, &before) == 0, safeRegular(before) else { throw Refusal.unsafeFile }
        guard before.st_size <= Self.maxBytes else { throw Refusal.fileCapacity }
        var data = Data(), buffer = [UInt8](repeating: 0, count: Self.maxBytes + 1)
        while true {
            let count = buffer.withUnsafeMutableBytes { Darwin.read(fd, $0.baseAddress, $0.count) }
            if count < 0 && errno == EINTR { continue }
            guard count >= 0 else { throw Refusal.storage }
            if count == 0 { break }
            data.append(contentsOf: buffer.prefix(count))
            guard data.count <= Self.maxBytes else { throw Refusal.fileCapacity }
        }
        var after = stat()
        guard fstat(fd, &after) == 0, safeRegular(after), before.st_dev == after.st_dev, before.st_ino == after.st_ino,
              before.st_size == after.st_size, data.count == Int(after.st_size),
              before.st_mtimespec.tv_sec == after.st_mtimespec.tv_sec, before.st_mtimespec.tv_nsec == after.st_mtimespec.tv_nsec,
              before.st_ctimespec.tv_sec == after.st_ctimespec.tv_sec, before.st_ctimespec.tv_nsec == after.st_ctimespec.tv_nsec
        else { throw Refusal.changed }
        guard let object = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              Set(object.keys).isSubset(of: ["schema_version", "id", "selected_at", "confirmation_deadline", "receivers", "overflow_count"]),
              let receivers = object["receivers"] as? [[String: Any]], receivers.allSatisfy({ row in
                  Set(row.keys).isSubset(of: ["lane", "bubble_id", "generation", "acknowledgement", "stages"])
                      && (row["stages"] as? [[String: Any]])?.allSatisfy {
                          Set($0.keys).isSubset(of: ["stage", "at", "reason", "episode_id"])
                      } == true
              }) else { throw Refusal.invalidRecord }
        let record: Record
        do { record = try JSONDecoder().decode(Record.self, from: data) } catch { throw Refusal.invalidRecord }
        guard record.id == id else { throw Refusal.invalidRecord }
        try validate(record); return record
    }
    private func noteCount(directory: Int32) throws -> Int {
        let copy = dup(directory)
        guard copy >= 0 else { throw Refusal.storage }
        guard let stream = fdopendir(copy) else { Darwin.close(copy); throw Refusal.storage }
        defer { closedir(stream) }
        rewinddir(stream) // a dup'd descriptor shares its offset with earlier scans
        var entries = 0, count = 0
        while let entry = readdir(stream) {
            let name = withUnsafePointer(to: &entry.pointee.d_name) {
                $0.withMemoryRebound(to: CChar.self, capacity: Int(NAME_MAX) + 1) { String(cString: $0) }
            }
            if name == "." || name == ".." { continue }
            entries += 1
            guard entries <= Self.maxNotes + 1 else { throw Refusal.noteCapacity }
            if name.hasSuffix(".json") { count += 1 }
            else if name != ".delivery.lck" { throw Refusal.unsafeDirectory }
        }
        return count
    }
    private func write(_ record: Record, directory: Int32) throws {
        try validate(record)
        let encoder = JSONEncoder(); encoder.outputFormatting = [.sortedKeys]
        let data = try encoder.encode(record)
        guard data.count <= Self.maxBytes else { throw Refusal.fileCapacity }
        let name = ".trace-" + UUID().uuidString + ".tmp"
        let fd = openat(directory, name, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC, 0o600)
        guard fd >= 0 else { throw Refusal.storage }
        var renamed = false
        defer { Darwin.close(fd); if !renamed { unlinkat(directory, name, 0) } }
        var info = stat()
        guard fstat(fd, &info) == 0, safeRegular(info), info.st_size == 0 else { throw Refusal.unsafeFile }
        try data.withUnsafeBytes { bytes in
            var offset = 0
            while offset < bytes.count {
                let count = Darwin.write(fd, bytes.baseAddress!.advanced(by: offset), bytes.count - offset)
                if count < 0 && errno == EINTR { continue }
                guard count > 0 else { throw Refusal.storage }; offset += count
            }
        }
        guard fsync(fd) == 0, renameat(directory, name, directory, record.id + ".json") == 0 else { throw Refusal.storage }
        renamed = true
        guard fsync(directory) == 0 else { throw Refusal.storage }
    }
    private func openDirectory(create: Bool) throws -> Int32 {
        guard directory.isFileURL, directory.host == nil || directory.host == "" || directory.host == "localhost",
              directory.user == nil, directory.password == nil, directory.port == nil,
              directory.query == nil, directory.fragment == nil, directory.path.hasPrefix("/"),
              !directory.path.utf8.contains(0), directory.path.utf8.count < Int(PATH_MAX)
        else { throw Refusal.unsafeDirectory }
        var path = directory.path
        // Darwin's two standard aliases only; do not resolve arbitrary symlinks.
        for alias in ["tmp", "var"] where path == "/" + alias || path.hasPrefix("/" + alias + "/") {
            var info = stat()
            if lstat("/" + alias, &info) == 0, info.st_mode & mode_t(S_IFMT) == mode_t(S_IFLNK) {
                var buffer = [CChar](repeating: 0, count: Int(PATH_MAX))
                let size = readlink("/" + alias, &buffer, buffer.count - 1)
                guard size > 0 else { throw Refusal.unsafeDirectory }
                let target = String(cString: buffer)
                guard target == "private/" + alias || target == "/private/" + alias else { throw Refusal.unsafeDirectory }
                path = "/private/" + alias + String(path.dropFirst(alias.count + 1))
            }
        }
        let parts = path.split(separator: "/")
        guard !parts.isEmpty, parts.allSatisfy({ $0 != "." && $0 != ".." }) else { throw Refusal.unsafeDirectory }
        var fd = Darwin.open("/", O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard fd >= 0 else { throw Refusal.unsafeDirectory }
        for (index, part) in parts.enumerated() {
            if create, index == parts.count - 1, mkdirat(fd, String(part), 0o700) != 0, errno != EEXIST {
                Darwin.close(fd); throw Refusal.storage
            }
            let next = openat(fd, String(part), O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
            let failure = errno; Darwin.close(fd)
            guard next >= 0 else { throw failure == ENOENT ? Refusal.missing : Refusal.unsafeDirectory }; fd = next
        }
        var info = stat()
        guard fstat(fd, &info) == 0, info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              info.st_mode & 0o7777 == 0o700, info.st_uid == geteuid()
        else { Darwin.close(fd); throw Refusal.unsafeDirectory }
        return fd
    }
}

struct AnnounceDeliveryObservation: Sendable {
    typealias Store = AnnounceDeliveryTraceStore
    private let id: String, lane: String
    var noteID: String { id }
    let requestsActedAck: Bool
    private let store: Store
    private let selected: Date
    init?(id: String, lane: String, store: Store = .active, requestsActedAck: Bool = false) {
        guard Store.validID(id), NamedAnnounceRecord.validAddress(lane) else { return nil }
        self.id = id; self.lane = lane; self.store = store; selected = store.selectedTime()
        self.requestsActedAck = requestsActedAck
        store.record(id: id, lane: lane, selected: selected, stage: .laneSelected)
    }
    func bound(bubbleID: UUID, generation: Int, acknowledgement: Store.Acknowledgement) -> Bound {
        let result = Bound(id: id, lane: lane, store: store, selected: selected, bubble: bubbleID,
                           generation: generation, acknowledgement: acknowledgement)
        result.record(.laneSelected, acknowledgement: acknowledgement); return result
    }
    func record(_ stage: Store.Stage, reason: Store.Reason? = nil, episodeID: String? = nil) {
        store.record(id: id, lane: lane, selected: selected, stage: stage, reason: reason, episodeID: episodeID)
    }
    struct Bound: Sendable {
        fileprivate let id: String, lane: String
        fileprivate let store: Store
        fileprivate let selected: Date
        fileprivate let bubble: UUID
        let generation: Int
        let acknowledgement: Store.Acknowledgement
        var noteID: String { id }
        func record(_ stage: Store.Stage, acknowledgement: Store.Acknowledgement? = nil,
                    reason: Store.Reason? = nil, episodeID: String? = nil) {
            store.record(id: id, lane: lane, selected: selected, bubble: bubble, generation: generation,
                         stage: stage, acknowledgement: acknowledgement, reason: reason, episodeID: episodeID)
        }
    }
}
