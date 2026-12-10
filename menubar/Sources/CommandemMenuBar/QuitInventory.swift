import Foundation

/// Instrument only (Mission m-9c2df512, owner 2026-12-10 "we keep having these issues"): at quit, every open chat
/// lane and a state class go into `chat_relaunch/quit-inventory.json`; after the next launch's recovery, the
/// inventory is diffed against what was restored and each violation is named. Nothing here changes what
/// recovery resumes or skips. A separate sibling file keeps the relaunch frame (strict version 1, 128 tabs,
/// 256 KB) untouched; the schema field is the additive-evolution hook and a newer schema is refused.
enum QuitInventory {
    static let schema = 1
    static let fileName = "quit-inventory.json"
    static let byteLimit = 256 * 1024
    static let maxAge: TimeInterval = 7 * 24 * 3600

    /// What the lane was at quit. `unjournaled` is an open lane with a chat but no relaunch record.
    enum State: String, Codable, Equatable {
        case neverStarted = "never_started", idle, midTurn = "mid_turn", awaitingDecision = "awaiting_decision"
        case quotaHeld = "quota_held", stopped, `private`, unjournaled
    }

    struct Lane: Codable, Equatable {
        let key: String
        let project: String
        let agent: String
        var sessionID: String? = nil
        let state: String
    }

    struct Frame: Codable, Equatable {
        let schema: Int
        let recordedAt: Date
        let lanes: [Lane]
    }

    /// First match wins: privacy and Stop are the owner's refusals, then the journaled turn facts.
    static func classify(observed: LiveChatRelaunchPlan.Observed?, chatExists: Bool,
                         stopped: Bool, privateLane: Bool) -> State {
        if privateLane { return .private }
        if stopped { return .stopped }
        guard let observed else { return chatExists ? .unjournaled : .neverStarted }
        if observed.quotaBlocked == true { return .quotaHeld }
        if observed.awaitingDecision == true { return .awaitingDecision }
        if observed.midTurn { return .midTurn }
        return .idle
    }

    struct Facts { var chatExists = false, stopped = false, privateLane = false, session: String? = nil }

    /// Pure: open lanes (from persisted tab records) plus every observed record, one entry per namespace.
    static func build(open: [InterruptedLaneSweep.Lane], observed: [LiveChatRelaunchPlan.Observed],
                      facts: (InterruptedLaneSweep.Lane) -> Facts, isAdmiral: (String) -> Bool) -> [Lane] {
        var out: [Lane] = []
        var seen = Set<String>()
        func add(_ lane: InterruptedLaneSweep.Lane) {
            guard !isAdmiral(lane.namespace), seen.insert(lane.namespace).inserted, out.count < 128 else { return }
            let record = observed.first { $0.namespace == lane.namespace }
            let f = facts(lane)
            let state = classify(observed: record, chatExists: f.chatExists, stopped: f.stopped, privateLane: f.privateLane)
            out.append(Lane(key: lane.namespace, project: lane.project, agent: lane.agent,
                            sessionID: record?.sessionID ?? f.session, state: state.rawValue))
        }
        open.forEach(add)
        observed.forEach { add(.init(project: $0.project, namespace: $0.namespace, agent: $0.agent)) }
        return out
    }

    static func url(directory: URL) -> URL { directory.appendingPathComponent(fileName) }

    @discardableResult
    static func write(_ lanes: [Lane], directory: URL, now: Date = Date()) -> Bool {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = [.sortedKeys]
        guard let data = try? encoder.encode(Frame(schema: schema, recordedAt: now, lanes: lanes)),
              data.count <= byteLimit else { return false }
        return (try? DesignFiles.writeAtomic(data, to: url(directory: directory))) != nil
    }

    enum ReadResult: Equatable { case missing, expired, refused(String), valid(Frame) }

    /// Read only; a newer schema, an oversized or corrupt file is refused and left in place.
    static func read(directory: URL, now: Date = Date()) -> ReadResult {
        let target = url(directory: directory)
        guard let data = try? Data(contentsOf: target, options: [.mappedIfSafe]) else { return .missing }
        guard data.count <= byteLimit else { return .refused("oversized") }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        struct Header: Decodable { let schema: Int }
        guard let header = try? decoder.decode(Header.self, from: data) else { return .refused("corrupt") }
        guard header.schema <= schema else { return .refused("newer_schema") }
        guard let frame = try? decoder.decode(Frame.self, from: data) else { return .refused("corrupt") }
        return now.timeIntervalSince(frame.recordedAt) > maxAge ? .expired : .valid(frame)
    }

    /// Consumed after one diff so a later crash launch is not compared with an old quit.
    static func consume(directory: URL) { try? FileManager.default.removeItem(at: url(directory: directory)) }
}

enum LaneInvariant {
    static let reportSchema = 1
    static let reportFileName = "lane-invariant-latest.json"
    /// Lanes named in the Admiral's reconnect note before "and N more".
    static let noteCap = 8

    enum Kind: String, Codable, Equatable {
        case tabMissing = "tab_missing", laneNotResumed = "lane_not_resumed"
        case sessionAttachedTwice = "session_attached_twice"
    }

    struct Violation: Codable, Equatable {
        let key: String
        let project: String
        let agent: String
        let kind: Kind
        let reason: String
        /// The journaled state class at quit; `not_in_inventory` for a lane the inventory never named.
        let state: String
    }

    /// What the launch actually produced, gathered by recovery after its pass.
    struct Outcome {
        var openAfter: Set<String> = []
        var resumed: Set<String> = []
        var skipReasons: [String: String] = [:]
        /// Attached session per open lane (lanes with none are omitted).
        var sessions: [String: String] = [:]
        var hasChat: Set<String> = []
    }

    /// Lanes with these states are not expected back by recovery's own design (a re-armed quota timer, a
    /// refusal by the owner, a chat that never started), so a missing resume is not a violation.
    static func shouldResume(_ lane: QuitInventory.Lane) -> Bool {
        guard lane.sessionID?.isEmpty == false, let state = QuitInventory.State(rawValue: lane.state) else { return false }
        switch state {
        case .idle, .midTurn, .awaitingDecision, .unjournaled: return true
        case .neverStarted, .quotaHeld, .stopped, .private: return false
        }
    }

    static func diff(inventory: [QuitInventory.Lane], outcome: Outcome) -> [Violation] {
        var out: [Violation] = []
        for lane in inventory {
            if !outcome.openAfter.contains(lane.key) {
                out.append(.init(key: lane.key, project: lane.project, agent: lane.agent, kind: .tabMissing,
                                 reason: "no_tab_after_launch", state: lane.state))
            } else if shouldResume(lane), !outcome.resumed.contains(lane.key) {
                let reason = outcome.skipReasons[lane.key]
                    ?? (outcome.hasChat.contains(lane.key) ? "no_recovery_outcome" : "no_chat_controller")
                out.append(.init(key: lane.key, project: lane.project, agent: lane.agent, kind: .laneNotResumed,
                                 reason: reason, state: lane.state))
            }
        }
        let known = Dictionary(inventory.map { ($0.key, $0) }, uniquingKeysWith: { first, _ in first })
        let bySession = Dictionary(grouping: outcome.sessions.keys.sorted(), by: { outcome.sessions[$0] ?? "" })
        for (session, keys) in bySession.sorted(by: { $0.key < $1.key }) where keys.count > 1 && !session.isEmpty {
            for key in keys {
                let other = keys.filter { $0 != key }.joined(separator: ",")
                let lane = known[key]
                out.append(.init(key: key, project: lane?.project ?? "", agent: lane?.agent ?? "",
                                 kind: .sessionAttachedTwice, reason: "session=\(session) also_on=\(other)",
                                 state: lane?.state ?? "not_in_inventory"))
            }
        }
        return out
    }

    static func line(_ v: Violation) -> String {
        "LANE-INVARIANT kind=\(v.kind.rawValue) lane=\(v.key.debugDescription) project=\(v.project.debugDescription) "
            + "agent=\(v.agent) state=\(v.state) reason=\(v.reason)"
    }

    struct Report: Codable, Equatable {
        let schema: Int
        let recordedAt: Date
        let inventoryRecordedAt: Date
        let inventoryLanes: Int
        let violations: [Violation]
    }

    @discardableResult
    static func writeReport(violations: [Violation], inventory: QuitInventory.Frame, directory: URL,
                            now: Date = Date()) -> Bool {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = [.sortedKeys, .prettyPrinted]
        let report = Report(schema: reportSchema, recordedAt: now, inventoryRecordedAt: inventory.recordedAt,
                            inventoryLanes: inventory.lanes.count, violations: violations)
        guard let data = try? encoder.encode(report) else { return false }
        return (try? DesignFiles.writeAtomic(data, to: directory.appendingPathComponent(reportFileName))) != nil
    }

    static func readReport(directory: URL) -> Report? {
        guard let data = try? Data(contentsOf: directory.appendingPathComponent(reportFileName)) else { return nil }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        guard let report = try? decoder.decode(Report.self, from: data), report.schema <= reportSchema else { return nil }
        return report
    }

    /// One short clause per lane for the Admiral's reconnect note, capped.
    static func namedList(_ violations: [Violation], cap: Int = noteCap) -> String {
        guard !violations.isEmpty else { return "" }
        let parts = violations.prefix(cap).map { v -> String in
            let name = v.project.isEmpty ? v.key : (v.agent.isEmpty ? v.project : "\(v.project) (\(v.agent))")
            switch v.kind {
            case .tabMissing: return "\(name) tab is missing"
            case .laneNotResumed: return "\(name) did not resume: \(v.reason)"
            case .sessionAttachedTwice: return "\(name) shares a session with another tab"
            }
        }
        let more = violations.count - parts.count
        return parts.joined(separator: "; ") + (more > 0 ? "; and \(more) more" : "") + "."
    }
}
