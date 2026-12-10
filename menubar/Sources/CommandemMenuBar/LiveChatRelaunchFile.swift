import Darwin
import Foundation
import CryptoKit

/// Private metadata only; all callers execute these filesystem operations off
/// the main actor. A read retains the old frame until each tab receives an explicit
/// disposition. A stalled kernel call has no promised filesystem deadline.
enum LiveChatRelaunchFile {
    struct Frame: Codable, Sendable {
        let version: Int
        let recordedAt: Date
        let tabs: [LiveChatRelaunchPlan.Observed]
    }
    static let byteLimit = 256 * 1024
    private static let name = "previous-live.json"

    static func take(directory: URL, now: Date = Date()) -> [LiveChatRelaunchPlan.Observed]? {
        load(directory: directory, now: now)?.tabs
    }
    enum ReadResult: Sendable {
        case missing, expired, refused
        case valid(Frame)
    }

    static func load(directory: URL, now: Date = Date()) -> Frame? {
        switch read(directory: directory, now: now) {
        case .valid(let frame): return frame
        case .missing, .expired: return Frame(version: 1, recordedAt: now, tabs: [])
        case .refused: return nil
        }
    }

    static func read(directory: URL, now: Date = Date()) -> ReadResult {
        guard let dir = openDirectory(directory) else { return .refused }
        defer { close(dir) }
        let file = openat(dir, name, O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC)
        guard file >= 0 else { return errno == ENOENT ? .missing : .refused }
        defer { close(file) }
        guard let (frame, _) = readFrame(file, now: now) else { return .refused }
        return now.timeIntervalSince(frame.recordedAt) > 7 * 24 * 3600 ? .expired : .valid(frame)
    }

    private static func readFrame(_ file: Int32, now: Date) -> (Frame, Data)? {
        var attrs = stat()
        guard fstat(file, &attrs) == 0, safe(attrs), attrs.st_size <= byteLimit else { return nil }
        var bytes = Data(), buffer = [UInt8](repeating: 0, count: 8192)
        while bytes.count <= byteLimit {
            let count = buffer.withUnsafeMutableBytes { Darwin.read(file, $0.baseAddress, $0.count) }
            if count < 0 && errno == EINTR { continue }
            guard count >= 0 else { return nil }
            if count == 0 { break }
            bytes.append(contentsOf: buffer.prefix(count))
        }
        guard bytes.count <= byteLimit, let frame = try? JSONDecoder().decode(Frame.self, from: bytes),
              frame.version == 1, frame.tabs.count <= 128, frame.tabs.allSatisfy({ $0.privacy == "standard" }),
              frame.recordedAt <= now.addingTimeInterval(60) else { return nil }
        return (frame, bytes)
    }

    static func write(_ tabs: [LiveChatRelaunchPlan.Observed], directory: URL, now: Date = Date()) -> Bool {
        guard tabs.count <= 128, tabs.allSatisfy({ $0.privacy == "standard" }), let dir = openDirectory(directory) else { return false }
        defer { close(dir) }
        return replace(tabs, dir: dir, now: now)
    }

    /// Exclusive durable marker survives frame replacement and future launches.
    /// Never remove it on an automatic result, crash, or reattach.
    static let maxContinuationsPerSessionPerHour = 3
    static func claimContinuation(_ tab: LiveChatRelaunchPlan.Observed, directory: URL, quotaEpisode: Date? = nil) -> Bool {
        guard tab.privacy == "standard", let session = tab.sessionID, !session.isEmpty,
              session != "@latest", session != "latest", let dir = openDirectory(directory) else { return false }
        defer { close(dir) }
        var identity = Data()
        let episode = quotaEpisode.map { [String($0.timeIntervalSinceReferenceDate.bitPattern)] } ?? []
        // One quit episode is continued once, not one per session lifetime: the journaled quit time (else the last
        // turn) names the episode, so a later cut-off of the same session is a new claim while a replay of the same
        // observation is refused. A record with neither keeps the older session-only key.
        let stamp = tab.quitAt ?? tab.lastTurnAt
        let interruption = quotaEpisode == nil
            ? (stamp.map { ["episode", String($0.timeIntervalSinceReferenceDate.bitPattern)] } ?? []) : []
        for value in [tab.agent, quotaEpisode == nil ? tab.account : LiveChatSessionIdentity.canonicalAccount(tab.account), session] + episode + interruption {
            let bytes = Data(value.utf8)
            guard bytes.count <= 4096 else { return false }
            identity.append(Data(String(bytes.count).utf8)); identity.append(0); identity.append(bytes)
        }
        // Rate cap: a crash loop produces a new episode each launch, so bound continuations per session per hour.
        var sessionIdentity = Data(tab.agent.utf8); sessionIdentity.append(0); sessionIdentity.append(Data(session.utf8))
        let sessionTag = SHA256.hash(data: sessionIdentity).prefix(8).map { String(format: "%02x", $0) }.joined()
        let recent = ((try? FileManager.default.contentsOfDirectory(
            at: directory, includingPropertiesForKeys: [.contentModificationDateKey])) ?? [])
            .filter { $0.lastPathComponent.hasPrefix("continued-s" + sessionTag + "-") }
            .filter { (try? $0.resourceValues(forKeys: [.contentModificationDateKey]).contentModificationDate)
                .map { Date().timeIntervalSince($0) < 3600 } ?? false }
        guard recent.count < maxContinuationsPerSessionPerHour else { return false }
        let name = "continued-s" + sessionTag + "-"
            + SHA256.hash(data: identity).map { String(format: "%02x", $0) }.joined() + ".claim"
        let file = openat(dir, name, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
        guard file >= 0 else { return false }
        defer { close(file) }
        var attrs = stat()
        return fstat(file, &attrs) == 0 && safe(attrs) && fsync(file) == 0 && fsync(dir) == 0
    }

    private static func openDirectory(_ directory: URL) -> Int32? {
        guard directory.isFileURL, !directory.path.utf8.contains(0) else { return nil }
        if mkdir(directory.path, 0o700) != 0 && errno != EEXIST { return nil }
        let dir = Darwin.open(directory.path, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard dir >= 0 else { return nil }
        var attrs = stat()
        guard fstat(dir, &attrs) == 0, attrs.st_uid == geteuid(),
              attrs.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              attrs.st_mode & mode_t(0o7777) == 0o700 else { close(dir); return nil }
        return dir
    }

    private static func safe(_ attrs: stat) -> Bool {
        attrs.st_uid == geteuid() && attrs.st_nlink == 1
            && attrs.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG)
            && attrs.st_mode & mode_t(0o7777) == 0o600
    }

    private static func replace(_ tabs: [LiveChatRelaunchPlan.Observed], dir: Int32, now: Date) -> Bool {
        guard let bytes = try? JSONEncoder().encode(Frame(version: 1, recordedAt: now, tabs: tabs)),
              bytes.count <= byteLimit else { return false }
        let prior = openat(dir, name, O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC)
        if prior >= 0 {
            defer { close(prior) }
            guard let (_, previousBytes) = readFrame(prior, now: now),
                  atomicWrite(previousBytes, dir: dir, name: name + ".prev") else { return false }
        } else if errno != ENOENT { return false }
        return atomicWrite(bytes, dir: dir, name: name)
    }

    private static func atomicWrite(_ bytes: Data, dir: Int32, name: String) -> Bool {
        var existing = stat()
        let found = fstatat(dir, name, &existing, AT_SYMLINK_NOFOLLOW) == 0
        guard found ? safe(existing) && existing.st_size <= byteLimit : errno == ENOENT else { return false }
        let temporary = "." + UUID().uuidString + ".tmp"
        let file = openat(dir, temporary, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
        guard file >= 0 else { return false }
        var renamed = false
        defer { close(file); if !renamed { unlinkat(dir, temporary, 0) } }
        var attrs = stat()
        guard fstat(file, &attrs) == 0, safe(attrs) else { return false }
        let wrote = bytes.withUnsafeBytes { raw -> Bool in
            var offset = 0
            while offset < raw.count {
                let n = Darwin.write(file, raw.baseAddress!.advanced(by: offset), raw.count - offset)
                if n < 0 && errno == EINTR { continue }
                guard n > 0 else { return false }
                offset += n
            }
            return true
        }
        guard wrote, fsync(file) == 0, renameat(dir, temporary, dir, name) == 0 else { return false }
        renamed = true
        return fsync(dir) == 0
    }
}
