import Darwin
import Foundation

/// Optional observational status, never a startup capability. A single worker
/// holds its slot until the filesystem operation returns; newer frames replace
/// one pending frame instead of spawning more workers behind a stalled write.
actor OpenChatTabPresence {
    static let shared = OpenChatTabPresence()
    private var busy = false
    private var latest: [OpenChatTabMount]?
    private(set) var lastWriteSucceeded: Bool?
    private let token = UUID().uuidString.lowercased()
    private let writer: (@Sendable ([OpenChatTabMount]) async -> Bool)?

    init(writer: (@Sendable ([OpenChatTabMount]) async -> Bool)? = nil) { self.writer = writer }

    func submit(_ tabs: [OpenChatTabMount]) {
        latest = tabs
        guard !busy else { return }
        busy = true
        flushNext()
    }

    private func flushNext() {
        guard let frame = latest else { busy = false; return }
        latest = nil
        let token = token
        let writer = writer
        Task.detached(priority: .utility) {
            if let writer {
                let result = await writer(frame)
                await self.completed(result)
                return
            }
            let pid = ProcessInfo.processInfo.processIdentifier
            let birth = ChatProcessLedger.realLstart(pid)
            let directory = CommandemSupportDir.resolved.appendingPathComponent("chat_open_tabs")
            let result = Self.write(frame, directory: directory, pid: pid, birth: birth,
                                    token: token, now: Date())
            await self.completed(result)
        }
    }

    private func completed(_ result: Bool) {
        lastWriteSucceeded = result
        flushNext()
    }

    private struct Row: Codable {
        let project: String
        let preference_key: String
        let agent: String
        var chat_started = false
        // The account the tab would start on. Additive; omitted when unknown.
        var account: String? = nil
    }
    private struct Snapshot: Codable {
        var schema_version = 1
        let owner_pid: Int32
        let owner_lstart: String
        let observed_at: String
        let tabs: [Row]
    }

    /// The account a not-yet-started tab would start on, for providers that
    /// have accounts. A preferences read; nothing is spawned or resolved.
    nonisolated private static func accountFor(_ tab: OpenChatTabMount) -> String? {
        guard AgentAccountPrefs.supports(tab.agent) else { return nil }
        let value = AgentAccountPrefs.account(agent: tab.agent, for: tab.project, preferenceKey: tab.preferenceKey)
        return value.isEmpty || value.utf8.count > 128 ? nil : value
    }

    /// Rooted descriptor operations avoid following a replacement file or a
    /// final-directory symlink. The parent support path remains the ordinary
    /// application boundary; this does not claim an OS filesystem deadline.
    nonisolated static func write(_ tabs: [OpenChatTabMount], directory: URL,
                                  pid: Int32, birth: String, token: String, now: Date,
                                  isDefinitelyAbsent: (Int32) -> Bool = {
                                      Darwin.kill($0, 0) == -1 && errno == ESRCH
                                  },
                                  processBirth: (Int32) -> String? = OpenChatTabPresence.liveProcessBirth) -> Bool {
        guard directory.isFileURL, !directory.path.utf8.contains(0), pid > 0,
              validToken(token), validText(birth, limit: 128), tabs.count <= 128,
              tabs.allSatisfy({
                  !$0.chatStarted && !$0.ephemeral && !$0.fileTab
                      && validRow(project: $0.project, agent: $0.agent, preferenceKey: $0.preferenceKey)
              }) else { return false }
        let snapshot = Snapshot(owner_pid: pid, owner_lstart: birth,
            observed_at: NamedAnnounceRecord.stamp(now), tabs: tabs.map {
                Row(project: $0.project, preference_key: ChatRegistry.laneKey(forNamespace: $0.preferenceKey), agent: $0.agent,
                    account: accountFor($0))
            })
        guard let data = try? JSONEncoder().encode(snapshot), data.count <= 128 << 10 else { return false }
        if mkdir(directory.path, 0o700) != 0 && errno != EEXIST { return false }
        let dir = Darwin.open(directory.path, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard dir >= 0 else { return false }
        defer { Darwin.close(dir) }
        var attrs = stat()
        guard fstat(dir, &attrs) == 0, attrs.st_uid == geteuid(),
              attrs.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              attrs.st_mode & mode_t(0o7777) == mode_t(0o700) else { return false }
        pruneStalePublishers(in: dir, currentPID: pid, now: now, isDefinitelyAbsent: isDefinitelyAbsent,
                             processBirth: processBirth)
        let name = "\(pid).\(token).json"
        var existing = stat()
        let found = fstatat(dir, name, &existing, AT_SYMLINK_NOFOLLOW) == 0
        guard found ? safeFile(existing) : errno == ENOENT else { return false }
        if tabs.isEmpty { return !found || unlinkat(dir, name, 0) == 0 }
        let temporary = "." + name + "." + UUID().uuidString + ".tmp"
        let fd = openat(dir, temporary, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
        guard fd >= 0 else { return false }
        var renamed = false
        defer {
            Darwin.close(fd)
            if !renamed { unlinkat(dir, temporary, 0) }
        }
        var file = stat()
        guard fstat(fd, &file) == 0, safeFile(file) else { return false }
        let wrote = data.withUnsafeBytes { bytes -> Bool in
            var offset = 0
            while offset < bytes.count {
                let count = Darwin.write(fd, bytes.baseAddress!.advanced(by: offset), bytes.count - offset)
                if count < 0 && errno == EINTR { continue }
                guard count > 0 else { return false }
                offset += count
            }
            return true
        }
        guard wrote, renameat(dir, temporary, dir, name) == 0 else { return false }
        renamed = true
        return true
    }

    // Match the consumption window in internal/chatlanes.OpenPresenceMaxAge.
    // A dead publisher still stays untouched while either time is this fresh.
    nonisolated private static func pruneStalePublishers(
        in directory: Int32, currentPID: Int32, now: Date, isDefinitelyAbsent: (Int32) -> Bool,
        processBirth: (Int32) -> String?
    ) {
        let copy = dup(directory)
        guard copy >= 0 else { return }
        guard let stream = fdopendir(copy) else { Darwin.close(copy); return }
        defer { closedir(stream) }
        let cutoff = now.addingTimeInterval(-45)
        var candidates: [(String, Int32)] = []
        for _ in 0..<512 {
            guard let entry = readdir(stream) else { break }
            let name = withUnsafePointer(to: &entry.pointee.d_name) {
                $0.withMemoryRebound(to: CChar.self, capacity: Int(NAME_MAX) + 1) { String(cString: $0) }
            }
            let parts = name.split(separator: ".", omittingEmptySubsequences: false)
            guard parts.count == 3, parts[2] == "json",
                  let pid = Int32(parts[0]), pid > 0, pid != currentPID, parts[0] == String(pid),
                  validToken(String(parts[1])) else { continue }
            candidates.append((name, pid))
        }
        // Collect first so unlink cannot perturb the directory stream's cursor.
        for (name, pid) in candidates {
            removeStalePublisher(in: directory, name: name, pid: pid, cutoff: cutoff,
                                 isDefinitelyAbsent: isDefinitelyAbsent, processBirth: processBirth)
        }
    }

    nonisolated private static func removeStalePublisher(
        in directory: Int32, name: String, pid: Int32, cutoff: Date, isDefinitelyAbsent: (Int32) -> Bool,
        processBirth: (Int32) -> String?
    ) {
        var found = stat()
        guard fstatat(directory, name, &found, AT_SYMLINK_NOFOLLOW) == 0, safeFile(found),
              found.st_size > 0, found.st_size <= 128 << 10,
              Date(timeIntervalSince1970: Double(found.st_mtimespec.tv_sec)
                   + Double(found.st_mtimespec.tv_nsec) / 1e9) < cutoff else { return }
        let fd = openat(directory, name, O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC)
        guard fd >= 0 else { return }
        defer { Darwin.close(fd) }
        var opened = stat()
        guard fstat(fd, &opened) == 0, samePublisher(found, opened) else { return }
        let size = Int(opened.st_size)
        var data = Data(count: size + 1)
        let count = data.withUnsafeMutableBytes { Darwin.pread(fd, $0.baseAddress, size + 1, 0) }
        guard count == size else { return }
        data.removeLast()
        guard let snapshot = try? JSONDecoder().decode(Snapshot.self, from: data),
              snapshot.schema_version == 1, snapshot.owner_pid == pid,
              validText(snapshot.owner_lstart, limit: 128),
              let observed = NamedAnnounceRecord.date(snapshot.observed_at), observed < cutoff,
              snapshot.tabs.count <= 128, snapshot.tabs.allSatisfy({
                  !$0.chat_started && validRow(project: $0.project, agent: $0.agent, preferenceKey: $0.preference_key)
                      && ($0.account.map { validText($0, limit: 128) } ?? true)
              }), publisherIsGone(pid: pid, ownerLstart: snapshot.owner_lstart,
                                  isDefinitelyAbsent: isDefinitelyAbsent, processBirth: processBirth) else { return }
        // Recheck after reading and probing. A refreshed or replaced report is
        // not the snapshot whose age and publisher we just established.
        var current = stat()
        guard fstatat(directory, name, &current, AT_SYMLINK_NOFOLLOW) == 0,
              samePublisher(opened, current) else { return }
        _ = unlinkat(directory, name, 0)
    }

    /// The publisher is gone when its process is absent, or when the pid now
    /// belongs to a different process (its start time differs from the one the
    /// file recorded: a recycled pid). An unknown birth keeps the file.
    nonisolated private static func publisherIsGone(
        pid: Int32, ownerLstart: String, isDefinitelyAbsent: (Int32) -> Bool, processBirth: (Int32) -> String?
    ) -> Bool {
        if isDefinitelyAbsent(pid) { return true }
        guard let birth = processBirth(pid) else { return false }
        func normal(_ s: String) -> String { s.split(whereSeparator: \.isWhitespace).joined(separator: " ") }
        return !normal(birth).isEmpty && normal(birth) != normal(ownerLstart)
    }

    /// `ps -o lstart=` of a live pid, bounded; nil when it cannot be read.
    nonisolated static func liveProcessBirth(_ pid: Int32) -> String? {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/ps")
        p.arguments = ["-p", String(pid), "-o", "lstart="]
        p.environment = ["LC_ALL": "C"]
        let out = Pipe()
        p.standardOutput = out
        p.standardError = FileHandle.nullDevice
        guard (try? p.run()) != nil else { return nil }
        let deadline = Date().addingTimeInterval(2)
        while p.isRunning, Date() < deadline { usleep(5_000) }
        if p.isRunning { p.terminate(); return nil }
        let text = String(decoding: out.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return text.isEmpty ? nil : text
    }

    nonisolated private static func samePublisher(_ lhs: stat, _ rhs: stat) -> Bool {
        safeFile(rhs) && lhs.st_dev == rhs.st_dev && lhs.st_ino == rhs.st_ino && lhs.st_size == rhs.st_size
            && lhs.st_mtimespec.tv_sec == rhs.st_mtimespec.tv_sec && lhs.st_mtimespec.tv_nsec == rhs.st_mtimespec.tv_nsec
            && lhs.st_ctimespec.tv_sec == rhs.st_ctimespec.tv_sec && lhs.st_ctimespec.tv_nsec == rhs.st_ctimespec.tv_nsec
    }

    nonisolated private static func validText(_ value: String, limit: Int, namespace: Bool = false) -> Bool {
        !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && value.utf8.count <= limit
            && !value.unicodeScalars.contains {
                CharacterSet.controlCharacters.contains($0) && !(namespace && $0.value == 1)
            }
    }

    nonisolated private static func validToken(_ token: String) -> Bool {
        !token.isEmpty && token.utf8.count <= 64
            && token.utf8.allSatisfy { (48...57).contains($0) || (97...122).contains($0) || $0 == 45 }
    }

    nonisolated private static func validRow(project: String, agent: String, preferenceKey: String) -> Bool {
        validText(project, limit: 512) && validText(agent, limit: 128)
            && validText(preferenceKey, limit: 4096, namespace: true)
            && (Data(preferenceKey.utf8) == Data(project.utf8)
                || preferenceKey.utf8.starts(with: (project + "\u{1}").utf8))
    }

    nonisolated private static func safeFile(_ attrs: stat) -> Bool {
        attrs.st_uid == geteuid() && attrs.st_nlink == 1
            && attrs.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG)
            && attrs.st_mode & mode_t(0o7777) == mode_t(0o600)
    }
}
