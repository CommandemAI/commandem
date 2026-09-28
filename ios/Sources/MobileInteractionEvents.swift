import Foundation

/// The phone-side half of the content-free interaction evidence contract.
/// There is deliberately no message, error-description, URL, device-name, or
/// arbitrary metadata field: callers can only select bounded lifecycle tokens.
struct MobileInteractionEvent: Codable, Equatable, Sendable {
    var schemaVersion = 1
    let eventID: String
    let family: String
    let stage: String
    var outcome: String?
    var failureClass: String?
    var reason: String?
    let observedAt: Date
    var elapsedMS: Int64?
    var attempt: Int?
    var parentEventID: String?
    var runID: String?
    var projectID: String?
    var sessionID: String?
    var turnID: String?
    var transitionID: String?
    var approvalID: String?
    var deviceID: String?
    var provider: String?
    var surface = "ios"
    var source = "mobile"
    var scope: String?
    var actionClass: String?
    var producer = "ios_app"
    var redaction = "content-free"

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", eventID = "event_id", family, stage, outcome
        case failureClass = "failure_class", reason, observedAt = "observed_at"
        case elapsedMS = "elapsed_ms", attempt, parentEventID = "parent_event_id", runID = "run_id"
        case projectID = "project_id", sessionID = "session_id", turnID = "turn_id"
        case transitionID = "transition_id", approvalID = "approval_id", deviceID = "device_id"
        case provider, surface, source, scope, actionClass = "action_class", producer, redaction
    }

    var key: String { "\(eventID)\u{0}\(stage)\u{0}\(attempt ?? 0)" }
}

struct MobileInteractionLifecycle: Sendable {
    let id: String
    let startedAt: Date
    let family: String
    var parentID: String?
    var runID: String?
    var projectID: String?
    var sessionID: String?
    var turnID: String?
    var transitionID: String?
    var approvalID: String?
    var provider: String?
}

actor MobileInteractionRecorder {
    static let retention: TimeInterval = 30 * 24 * 60 * 60
    static let maxRows = 2_000
    static let maxBytes = 1 << 20
    static let maxUploadRows = 100

    private let path: URL
    private let deviceID: String
    private let now: @Sendable () -> Date

    init(path: URL, deviceID: String = "ios-\(UUID().uuidString.lowercased())",
         now: @escaping @Sendable () -> Date = { Date() }) {
        self.path = path
        self.deviceID = Self.token(deviceID)
        self.now = now
    }

    static func live() -> MobileInteractionRecorder? {
        guard let root = FileManager.default.urls(for: .applicationSupportDirectory,
                                                   in: .userDomainMask).first else { return nil }
        let directory = root.appendingPathComponent("Commandem", isDirectory: true)
        let defaults = UserDefaults.standard
        let key = "commandem.mobileInteractionDeviceID"
        let id: String
        if let stored = defaults.string(forKey: key), !stored.isEmpty {
            id = stored
        } else {
            id = "ios-\(UUID().uuidString.lowercased())"
            defaults.set(id, forKey: key)
        }
        return MobileInteractionRecorder(
            path: directory.appendingPathComponent("interaction_mobile.jsonl"),
            deviceID: id)
    }

    nonisolated static func lifecycle(_ family: String, id: String? = nil,
                                      parentID: String? = nil, projectID: String? = nil,
                                      runID: String? = nil,
                                      sessionID: String? = nil, turnID: String? = nil,
                                      transitionID: String? = nil,
                                      approvalID: String? = nil, provider: String? = nil,
                                      at: Date = Date()) -> MobileInteractionLifecycle {
        MobileInteractionLifecycle(id: token(id ?? "mob-\(UUID().uuidString.lowercased())"),
                                   startedAt: at, family: token(family),
                                   parentID: parentID.map(token), runID: runID.map(token), projectID: projectID.map(token),
                                   sessionID: sessionID.map(token), turnID: turnID.map(token),
                                   transitionID: transitionID.map(token),
                                   approvalID: approvalID.map(token), provider: provider.map(token))
    }

    nonisolated static func approvalLifecycle(_ approvalID: String, runID: String? = nil,
                                              sessionID: String? = nil, turnID: String? = nil,
                                              at: Date = Date()) -> MobileInteractionLifecycle {
        let safeApproval = token(approvalID)
        return lifecycle("mobile", id: "mob-approval-\(stableHash(approvalID))",
                         runID: runID, sessionID: sessionID, turnID: turnID,
                         approvalID: safeApproval, at: at)
    }

    @discardableResult
    func record(_ lifecycle: MobileInteractionLifecycle, stage: String,
                outcome: String? = nil, failureClass: String? = nil,
                reason: String? = nil, scope: String? = nil,
                actionClass: String? = nil, at observedAt: Date? = nil) -> MobileInteractionEvent {
        let stamp = observedAt ?? now()
        let event = MobileInteractionEvent(
            eventID: Self.token(lifecycle.id), family: Self.token(lifecycle.family),
            stage: Self.token(stage), outcome: outcome.map(Self.token),
            failureClass: failureClass.map(Self.token), reason: reason.map(Self.token),
            observedAt: stamp,
            elapsedMS: max(0, Int64(stamp.timeIntervalSince(lifecycle.startedAt) * 1_000)),
            parentEventID: lifecycle.parentID.map(Self.token),
            runID: lifecycle.runID.map(Self.token),
            projectID: lifecycle.projectID.map(Self.token),
            sessionID: lifecycle.sessionID.map(Self.token),
            turnID: lifecycle.turnID.map(Self.token),
            transitionID: lifecycle.transitionID.map(Self.token),
            approvalID: lifecycle.approvalID.map(Self.token), deviceID: deviceID,
            provider: lifecycle.provider.map(Self.token), scope: scope.map(Self.token),
            actionClass: actionClass.map(Self.token))
        append(event)
        return event
    }

    func pending(limit: Int = maxUploadRows) -> [MobileInteractionEvent] {
        Array(readValid().suffix(max(0, min(limit, Self.maxUploadRows))))
    }

    func markUploaded(_ events: [MobileInteractionEvent]) {
        let keys = Set(events.map(\.key))
        guard !keys.isEmpty, let data = try? Data(contentsOf: path) else { return }
        let lines = splitLines(data)
        let decoder = jsonDecoder()
        let kept = lines.filter { line in
            guard let event = try? decoder.decode(MobileInteractionEvent.self, from: line) else {
                return true // preserve corrupt evidence for local diagnosis
            }
            return !keys.contains(event.key)
        }
        write(lines: kept)
    }

    private func append(_ event: MobileInteractionEvent) {
        let encoder = jsonEncoder()
        guard let row = try? encoder.encode(event) else { return }
        var lines = (try? Data(contentsOf: path)).map(splitLines) ?? []
        let cutoff = now().addingTimeInterval(-Self.retention)
        let decoder = jsonDecoder()
        lines = lines.filter { line in
            guard let old = try? decoder.decode(MobileInteractionEvent.self, from: line) else { return true }
            return old.observedAt >= cutoff
        }
        lines.append(row)
        if lines.count > Self.maxRows { lines = Array(lines.suffix(Self.maxRows)) }
        while encodedSize(lines) > Self.maxBytes, lines.count > 1 { lines.removeFirst() }
        write(lines: lines)
    }

    private func readValid() -> [MobileInteractionEvent] {
        guard let data = try? Data(contentsOf: path) else { return [] }
        let decoder = jsonDecoder()
        var seen = Set<String>()
        return splitLines(data).compactMap { line in
            guard let event = try? decoder.decode(MobileInteractionEvent.self, from: line),
                  event.redaction == "content-free", event.producer == "ios_app",
                  seen.insert(event.key).inserted else { return nil }
            return event
        }.sorted { $0.observedAt < $1.observedAt }
    }

    private func write(lines: [Data]) {
        do {
            try FileManager.default.createDirectory(at: path.deletingLastPathComponent(),
                                                    withIntermediateDirectories: true)
            var data = Data()
            for line in lines { data.append(line); data.append(0x0a) }
            try data.write(to: path, options: .atomic)
            var attributes: [FileAttributeKey: Any] = [.posixPermissions: 0o600]
            #if os(iOS)
            attributes[.protectionKey] = FileProtectionType.completeUntilFirstUserAuthentication
            #endif
            try FileManager.default.setAttributes(attributes, ofItemAtPath: path.path)
        } catch {
            // Diagnostics must never block the interaction they describe.
        }
    }

    private func splitLines(_ data: Data) -> [Data] {
        data.split(separator: 0x0a).map(Data.init)
    }

    private func encodedSize(_ lines: [Data]) -> Int {
        lines.reduce(0) { $0 + $1.count + 1 }
    }

    private func jsonEncoder() -> JSONEncoder {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        return encoder
    }

    private func jsonDecoder() -> JSONDecoder {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        return decoder
    }

    nonisolated static func failureClass(_ error: Error) -> String {
        if let api = error as? APIError {
            switch api {
            case .badURL: return "invalid_url"
            case .status(let status):
                if status == 401 { return "authentication" }
                if status == 408 || status == 504 { return "timeout" }
                if status >= 500 { return "server"
                }
                return "request_rejected"
            case .message: return "response_invalid"
            }
        }
        if let url = error as? URLError {
            switch url.code {
            case .timedOut: return "timeout"
            case .cancelled: return "cancelled"
            case .cannotConnectToHost, .networkConnectionLost, .notConnectedToInternet:
                return "unreachable"
            default: return "transport"
            }
        }
        return "unknown"
    }

    nonisolated private static func token(_ raw: String) -> String {
        let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "._:-"))
        let scalars = raw.unicodeScalars
        if !raw.isEmpty, raw.utf8.count <= 256, scalars.allSatisfy({ allowed.contains($0) }) {
            return raw
        }
        return "tok-\(stableHash(raw))"
    }

    // FNV-1a is not used as a security boundary; it only converts an opaque
    // correlation value into the fixed token grammar without retaining text.
    nonisolated private static func stableHash(_ raw: String) -> String {
        var hash: UInt64 = 14_695_981_039_346_656_037
        for byte in raw.utf8 { hash = (hash ^ UInt64(byte)) &* 1_099_511_628_211 }
        return String(hash, radix: 16)
    }
}
