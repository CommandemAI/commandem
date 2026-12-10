import Foundation

/// `commandem setup --json`, decoded for the Settings > Accounts &
/// permissions pane (roadmap 778 S4; design-accounts-wizard.md 4.7: "Swift
/// renders, Go decides"). Model only: no view mounts it yet.
///
/// Rows are Equatable so a view can diff them, and the store runs the CLI on
/// a detached task and caches the result, so a render path never spawns a
/// subprocess (CLAUDE.md render rule).
struct SetupInventoryRow: Equatable, Identifiable, Sendable {
    let id: String
    let kind: String
    let vendor: String
    let profile: String
    let state: String
    let reason: String
    let billingKind: String
    let fix: String?
    let probe: String
    let checkedAt: Date?

    /// Go's NeedsAttention rule: anything that is not ok or not_used.
    var needsYou: Bool { state != "ok" && state != "not_used" }
}

enum SetupInventory {
    /// Schema versions this decoder knows. A newer report is refused as a
    /// whole rather than half-read (state files evolve additively; a reader
    /// never guesses at a newer shape).
    static let supportedSchema = 1

    enum Failure: Error, Equatable {
        case malformed
        case newerSchema(Int)
    }

    private struct Wire: Decodable {
        struct Evidence: Decodable {
            let probe: String?
            let checked_at: String?
        }
        struct Item: Decodable {
            let id: String
            let kind: String
            let vendor: String?
            let profile: String?
            let state: String
            let reason: String?
            let billing_kind: String?
            let fix: String?
            let evidence: Evidence?
        }
        let schema_version: Int
        let items: [Item]
    }

    static func decode(_ data: Data) throws -> [SetupInventoryRow] {
        guard let wire = try? JSONDecoder().decode(Wire.self, from: data) else { throw Failure.malformed }
        guard wire.schema_version <= supportedSchema else { throw Failure.newerSchema(wire.schema_version) }
        let iso = ISO8601DateFormatter()
        let isoFractional = ISO8601DateFormatter()
        isoFractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return wire.items.map { item in
            let stamp = item.evidence?.checked_at
            let fix = item.fix.flatMap { $0.isEmpty ? nil : $0 }
            return SetupInventoryRow(
                id: item.id, kind: item.kind, vendor: item.vendor ?? "", profile: item.profile ?? "",
                state: item.state, reason: item.reason ?? "", billingKind: item.billing_kind ?? "unknown",
                fix: fix, probe: item.evidence?.probe ?? "",
                checkedAt: stamp.flatMap { isoFractional.date(from: $0) ?? iso.date(from: $0) })
        }
    }
}

/// Runs `setup --json` off the main thread and keeps the last good rows.
/// Render paths read `rows` only.
final class SetupInventoryStore: @unchecked Sendable {
    typealias Runner = @Sendable (_ path: String, _ args: [String], _ timeout: TimeInterval) async -> CommandemExec.Result

    private let lock = NSLock()
    private var cachedRows: [SetupInventoryRow] = []
    private var cachedError: SetupInventory.Failure?
    private var refreshedAt: Date?
    private let runner: Runner
    let ttl: TimeInterval

    init(ttl: TimeInterval = 300,
         runner: @escaping Runner = { path, args, timeout in
             await CommandemExec.capture(commandemPath: path, args, timeout: timeout)
         }) {
        self.ttl = ttl
        self.runner = runner
    }

    var rows: [SetupInventoryRow] { lock.lock(); defer { lock.unlock() }; return cachedRows }
    var lastError: SetupInventory.Failure? { lock.lock(); defer { lock.unlock() }; return cachedError }

    /// Reads the inventory unless the cache is fresh. A failed or malformed
    /// read keeps the previous rows and records why; it never blanks a
    /// known-good list (an unreadable report is not an empty one).
    @discardableResult
    func refresh(commandemPath: String?, force: Bool = false) async -> [SetupInventoryRow] {
        if !force, let fresh = freshRows() { return fresh }
        guard let path = commandemPath, path.hasPrefix("/") else { return rows }
        let runner = self.runner
        let result = await Task.detached(priority: .utility) {
            await runner(path, ["setup", "--json"], 30)
        }.value
        guard result.exitCode == 0, !result.didNotStart, let data = result.output.data(using: .utf8) else {
            record(nil, error: .malformed)
            return rows
        }
        do {
            let decoded = try SetupInventory.decode(data)
            record(decoded, error: nil)
            return decoded
        } catch let failure as SetupInventory.Failure {
            record(nil, error: failure)
            return rows
        } catch {
            record(nil, error: .malformed)
            return rows
        }
    }

    private func freshRows() -> [SetupInventoryRow]? {
        lock.lock(); defer { lock.unlock() }
        guard let refreshedAt, cachedError == nil, Date().timeIntervalSince(refreshedAt) < ttl else { return nil }
        return cachedRows
    }

    private func record(_ decoded: [SetupInventoryRow]?, error: SetupInventory.Failure?) {
        lock.lock(); defer { lock.unlock() }
        if let decoded { cachedRows = decoded; refreshedAt = Date() }
        cachedError = error
    }
}
