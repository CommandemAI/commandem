import Darwin
import Foundation

/// Append-only record of every relaunch outcome (Mission m-d881024a, stage 1).
///
/// Trigger: a declined or refused relaunch left no trace, and the one-file receipt only proved an
/// admitted URL relaunch. Evidence: a "relaunch did nothing" report could not be told apart from a
/// busy-chat refusal. Change: one schema-stamped JSON line per transition, so the next reader sees
/// what was asked, by whom, with which chats busy, and how it ended. The receipt file is unchanged.
///
/// This stage only observes. It grants nothing and adds no force or wait path.
enum RelaunchJournal {
    static let schema = 1

    enum Outcome: String, Codable, Sendable {
        case requested, refused, deferred, declined, expired, admitted, completed, failed
    }

    /// Who is asking. `agent` covers scripts and the URL route: they cannot answer the owner's prompt.
    enum Origin: String, Codable, Sendable { case owner, agent, system }

    struct ChatRow: Codable, Equatable, Sendable {
        var sessionId: String?
        var tabKey: String
        var busy: Bool
        /// Child processes seen under the chat; nil when the census could not say.
        var census: Int?
    }

    struct Event: Codable, Equatable, Sendable {
        var v: Int
        var ts: String
        var requestId: String
        var outcome: Outcome
        var requester: String
        var origin: Origin
        /// The requester's permission mode when known. Not read in stage 1; null means not recorded.
        var mode: String?
        var oldPid: Int32
        var newPid: Int32?
        var commitBefore: String?
        var commitAfter: String?
        var reason: String?
        var chats: [ChatRow]
    }

    /// What one relaunch request carries from request to outcome.
    struct Context: Sendable {
        var requestId = UUID().uuidString
        var requester: RelaunchRequester
        var mode: String? = nil
        var origin: Origin { RelaunchJournal.origin(of: requester) }
    }

    static func origin(of requester: RelaunchRequester) -> Origin {
        switch requester {
        case .button: return .owner
        case .autoUpdate: return .system
        case .url, .cli, .unknown: return .agent
        }
    }

    static func fileURL(supportDir: URL) -> URL {
        supportDir.appendingPathComponent("diagnostics", isDirectory: true)
            .appendingPathComponent("relaunch-journal.jsonl")
    }

    /// The commit this process was built from, or nil (a SwiftPM debug binary carries none).
    static func currentCommit() -> String? {
        let env = ProcessInfo.processInfo.environment
        return (Bundle.main.infoDictionary?["CommandemGitCommit"] as? String).flatMap { $0.isEmpty ? nil : $0 }
            ?? env["COMMANDEM_BUILD_COMMIT"].flatMap { $0.isEmpty ? nil : $0 }
    }

    /// Appends one line. A single O_APPEND write of one small line; a failure is swallowed because the
    /// journal must never stop a relaunch. Rare, owner-triggered events only; never a render path.
    static func record(_ outcome: Outcome, _ context: Context, chats: [ChatRow] = [], reason: String? = nil,
                       supportDir: URL = ThemeStore.supportDir, now: Date = Date()) {
        let event = Event(v: schema, ts: RelaunchReceipt.iso(now), requestId: context.requestId, outcome: outcome,
                          requester: context.requester.rawValue, origin: context.origin, mode: context.mode,
                          oldPid: ProcessInfo.processInfo.processIdentifier, newPid: nil,
                          commitBefore: currentCommit(), commitAfter: nil, reason: reason, chats: chats)
        append(event, supportDir: supportDir)
    }

    /// Called once at launch: closes the newest admitted request that no later process completed.
    @discardableResult
    static func completeIfAdmitted(supportDir: URL = ThemeStore.supportDir, pid: Int32 = ProcessInfo.processInfo.processIdentifier,
                                   now: Date = Date()) -> Event? {
        let events = read(supportDir: supportDir)
        let completed = Set(events.filter { $0.outcome == .completed }.map(\.requestId))
        let failed = Set(events.filter { $0.outcome == .failed }.map(\.requestId))
        guard let admitted = events.last(where: { $0.outcome == .admitted }),
              !completed.contains(admitted.requestId), !failed.contains(admitted.requestId),
              admitted.oldPid != pid else { return nil }
        var done = admitted
        done.ts = RelaunchReceipt.iso(now)
        done.outcome = .completed
        done.newPid = pid
        done.commitAfter = currentCommit()
        done.reason = nil
        append(done, supportDir: supportDir)
        return done
    }

    static func read(supportDir: URL) -> [Event] {
        guard let data = try? Data(contentsOf: fileURL(supportDir: supportDir)) else { return [] }
        let decoder = JSONDecoder()
        return data.split(separator: 10).compactMap { try? decoder.decode(Event.self, from: Data($0)) }
    }

    private static func append(_ event: Event, supportDir: URL) {
        let url = fileURL(supportDir: supportDir)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        guard var line = try? encoder.encode(event) else { return }
        line.append(10)
        try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        let fd = Darwin.open(url.path, O_WRONLY | O_APPEND | O_CREAT, 0o600)
        guard fd >= 0 else { return }
        defer { Darwin.close(fd) }
        line.withUnsafeBytes { raw in _ = Darwin.write(fd, raw.baseAddress, raw.count) }
    }
}
