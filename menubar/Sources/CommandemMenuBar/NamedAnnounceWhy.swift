import Foundation

/// Why a stored named note has not reached a live lane. Content-free and closed;
/// the raw values are the wire vocabulary `announce_not_accepted_reasons` in
/// contract/vocab.json (the Go receipt projection reads them). Observation
/// only: nothing here gates or changes delivery.
enum NamedAnnounceBlock: String, CaseIterable, Sendable {
    case noMatchingLane = "no_matching_lane"
    case ambiguousLanes = "ambiguous_lanes"
    case quotaHold = "quota_hold"
    case restoredQuotaBinding = "restored_quota_binding"
    case notConnected = "not_connected"
    case loading = "loading"
    case generationMismatch = "generation_mismatch"
    case processNotRunning = "process_not_running"
    case pendingConfirmation = "pending_confirmation"
    case pendingPlan = "pending_plan"
    case privateChat = "private_chat"
    case tierRoutingPending = "tier_routing_pending"
    case demotionPending = "demotion_pending"
    case matrixBridgeArmed = "matrix_bridge_armed"
}

/// The `canAcceptNamedAnnounce` inputs as plain values, so each failed
/// condition can be named by a pure function and tested one at a time.
struct NamedAcceptConditions: Equatable, Sendable {
    var quotaHold = false
    var restoredQuotaBinding = false
    var connected = true
    var loading = false
    var generationMatches = true
    var processRunningWithStdin = true
    var pendingConfirm = false
    var pendingPlan = false
    var privateChat = false
    var tierRoutingPending = false
    var demotionPending = false
    var matrixBridgeBlocked = false

    /// The first failed condition, in the order the accept gate evaluates them.
    var firstBlock: NamedAnnounceBlock? {
        if quotaHold { return .quotaHold }
        if restoredQuotaBinding { return .restoredQuotaBinding }
        if !connected { return .notConnected }
        if loading { return .loading }
        if !generationMatches { return .generationMismatch }
        if !processRunningWithStdin { return .processNotRunning }
        if pendingConfirm { return .pendingConfirmation }
        if pendingPlan { return .pendingPlan }
        if privateChat { return .privateChat }
        if tierRoutingPending { return .tierRoutingPending }
        if demotionPending { return .demotionPending }
        if matrixBridgeBlocked { return .matrixBridgeArmed }
        return nil
    }
}

/// One small content-free file per note (`announce_named_why/<id>.json`), written
/// only when the reason changes, so a repeating tick does no repeated disk work.
/// The Go receipt projection reads it. Failures are ignored: observation only.
enum NamedAnnounceWhyStore {
    nonisolated(unsafe) static var dirOverride: URL?
    private static let lock = NSLock()
    nonisolated(unsafe) private static var last: [String: String] = [:]

    static var dir: URL {
        dirOverride ?? ThemeStore.supportDir.appendingPathComponent("announce_named_why", isDirectory: true)
    }

    static func record(id: String, reason: NamedAnnounceBlock) {
        lock.lock()
        let changed = last[id] != reason.rawValue
        if changed { last[id] = reason.rawValue }
        if last.count > 2048 { last.removeAll() }
        lock.unlock()
        guard changed, !id.isEmpty, id.allSatisfy({ $0.isLetter || $0.isNumber || "-_.".contains($0) }) else { return }
        let body = Data("{\"id\":\"\(id)\",\"reason\":\"\(reason.rawValue)\"}".utf8)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true,
                                                 attributes: [.posixPermissions: 0o700])
        let url = dir.appendingPathComponent(id + ".json")
        try? body.write(to: url, options: .atomic)
        try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }

    static func resetCacheForTesting() { lock.lock(); last = [:]; lock.unlock() }
}
