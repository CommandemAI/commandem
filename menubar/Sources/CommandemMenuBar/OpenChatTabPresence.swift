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

    private struct Row: Encodable {
        let project: String
        let preference_key: String
        let agent: String
        let chat_started = false
        // The account the tab would start on. Additive; omitted when unknown.
        var account: String? = nil
    }
    private struct Snapshot: Encodable {
        let schema_version = 1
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
                                  pid: Int32, birth: String, token: String, now: Date) -> Bool {
        func text(_ value: String, limit: Int, namespace: Bool = false) -> Bool {
            !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                && value.utf8.count <= limit
                && !value.unicodeScalars.contains {
                    CharacterSet.controlCharacters.contains($0) && !(namespace && $0.value == 1)
                }
        }
        guard directory.isFileURL, !directory.path.utf8.contains(0), pid > 0,
              !token.isEmpty, token.utf8.count <= 64,
              token.utf8.allSatisfy({ (48...57).contains($0) || (97...122).contains($0) || $0 == 45 }),
              text(birth, limit: 128), tabs.count <= 128,
              tabs.allSatisfy({
                  !$0.chatStarted && !$0.ephemeral && !$0.fileTab
                      && text($0.project, limit: 512) && text($0.agent, limit: 128)
                      && text($0.preferenceKey, limit: 4096, namespace: true)
                      && (Data($0.preferenceKey.utf8) == Data($0.project.utf8)
                          || $0.preferenceKey.utf8.starts(with: ($0.project + "\u{1}").utf8))
              }) else { return false }
        let snapshot = Snapshot(owner_pid: pid, owner_lstart: birth,
            observed_at: NamedAnnounceRecord.stamp(now), tabs: tabs.map {
                Row(project: $0.project, preference_key: $0.preferenceKey, agent: $0.agent,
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

    nonisolated private static func safeFile(_ attrs: stat) -> Bool {
        attrs.st_uid == geteuid() && attrs.st_nlink == 1
            && attrs.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG)
            && attrs.st_mode & mode_t(0o7777) == mode_t(0o600)
    }
}
