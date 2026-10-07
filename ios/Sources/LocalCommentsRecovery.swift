import Foundation

#if DEBUG
// The first runtime read may be held until its loading pixels are observed.
// This pure gate owns no timer or transport. A winning resolution removes its
// callback before returning a single-use effect; callers run it outside ALL locks.
final class LocalCommentsLoadingWitnessGate: @unchecked Sendable {
    struct Ticket: Equatable, Sendable {
        private let identity: UUID
        fileprivate init() { identity = UUID() }
    }

    enum Resolution: Equatable, Sendable {
        case release, cancel, expire
    }

    final class Effect: @unchecked Sendable {
        private let lock = NSLock()
        private var callback: (@Sendable () -> Void)?

        fileprivate init(_ callback: @escaping @Sendable () -> Void) {
            self.callback = callback
        }

        func run() {
            lock.lock()
            let callback = self.callback
            self.callback = nil
            lock.unlock()
            callback?()
        }
    }

    private struct Pending: Sendable {
        let ticket: Ticket
        let onRelease: @Sendable (Ticket) -> Void
        let onInvalidation: @Sendable (Ticket, Resolution) -> Void
    }

    private let lock = NSLock()
    private var pending: Pending?

    var pendingTicket: Ticket? {
        lock.lock(); defer { lock.unlock() }
        return pending?.ticket
    }

    // Tickets are generated here, never supplied or reused by callers.
    func register(onRelease: @escaping @Sendable (Ticket) -> Void,
                  onInvalidation: @escaping @Sendable (Ticket, Resolution) -> Void) -> Ticket? {
        lock.lock(); defer { lock.unlock() }
        guard pending == nil else { return nil }
        let ticket = Ticket()
        pending = Pending(ticket: ticket, onRelease: onRelease, onInvalidation: onInvalidation)
        return ticket
    }

    func resolve(_ ticket: Ticket, as resolution: Resolution) -> Effect? {
        lock.lock()
        guard let pending, pending.ticket == ticket else { lock.unlock(); return nil }
        self.pending = nil
        lock.unlock()
        switch resolution {
        case .release:
            return Effect { pending.onRelease(ticket) }
        case .cancel, .expire:
            return Effect { pending.onInvalidation(ticket, resolution) }
        }
    }
}
#endif

#if DEBUG && os(iOS)
import Combine
import Foundation

// App-process transport instrument. Every value is synthetic and fixed here;
// neither response identities nor expected requests are derived from input.
@MainActor
final class LocalCommentsRecoveryFixture: ObservableObject {

    struct AcceptedReadTicket: Equatable, Sendable {
        fileprivate let identity: UUID
        fileprivate let ordinal: UInt64

        fileprivate init(ordinal: UInt64) {
            identity = UUID()
            self.ordinal = ordinal
        }
    }

    enum AcceptedReadOutcome: String, Sendable {
        case success
        case status503
        case otherFailure = "other_failure"
    }

    private static var shared: LocalCommentsRecoveryFixture?
    let api: CommandemAPI
    @Published private(set) var isReady = false
    @Published private(set) var calibrationFailure: String?
    @Published private(set) var ledgerRevision: UInt64 = 0

    @Published private(set) var readHandlerWitness: String =
        "schema=1;acceptedRead=0;terminalRead=0;outcome=pending;invalid=0"
    private var acceptedRead: UInt64 = 0
    private var terminalRead: UInt64 = 0
    private var pendingAcceptedReadTicket: AcceptedReadTicket?
    private var readWitnessInvalid = false
    private var preparation: Task<Void, Never>?

    static func current() -> LocalCommentsRecoveryFixture? {
        let environment = ProcessInfo.processInfo.environment
        guard environment["COMMANDEM_IOS_DEMO"] == "1",
              let name = environment["COMMANDEM_IOS_COMMENTS_FIXTURE"],
              let mode = LocalCommentsFixtureMode(rawValue: name) else { return nil }
        if let shared { return shared }
        LocalCommentsFixtureProtocol.store.configure(
            mode, holdInitialRead: environment["COMMANDEM_IOS_COMMENTS_HOLD_INITIAL_READ"] == "1")
        // Register in the app, not the UI-test runner, before constructing API.
        let registered = URLProtocol.registerClass(LocalCommentsFixtureProtocol.self)
        let fixture = LocalCommentsRecoveryFixture(registered: registered)
        shared = fixture
        LocalCommentsFixtureProtocol.store.onChange { [weak fixture] in
            Task { @MainActor in fixture?.ledgerRevision &+= 1 }
        }
        return fixture
    }

    private init(registered: Bool) {
        api = CommandemAPI(baseURL: LocalCommentsFixtureValues.baseURL,
                           token: LocalCommentsFixtureValues.token, demo: false)
        if !registered {
            calibrationFailure = "Fixture calibration failed."
            LocalCommentsFixtureProtocol.store.failCalibration()
        }
    }

    func prepare() async {
        if isReady || calibrationFailure != nil { return }
        if let preparation { await preparation.value; return }
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            await self.calibrate()
        }
        preparation = task
        await task.value
    }

    private func calibrate() async {
        do {
            let empty = try await api.localComments(kind: "mission", projectID: "commandem",
                                                   objectID: "m-43443443")
            guard LocalCommentsFixtureValues.isFixedEmpty(empty) else {
                rejectCalibration(); return
            }
            do {
                _ = try await api.addLocalComment(kind: "mission", projectID: "commandem",
                                                 objectID: "m-43443443", body: "Fixture calibration")
                // A transport status alone is insufficient: record treatment
                // only after the actual API accepted and decoded the response.
                LocalCommentsFixtureProtocol.store.acceptedCalibrationPost()
                // The always-success instrument must reach this rejection.
                rejectCalibration(); return
            } catch {
                guard let failure = error as? APIError, case .status(403) = failure,
                      LocalCommentsFixtureProtocol.store.acceptCalibration() else {
                    rejectCalibration(); return
                }
            }
            isReady = true
        } catch {
            rejectCalibration()
        }
    }

    private func rejectCalibration() {
        calibrationFailure = "Fixture calibration failed."
        LocalCommentsFixtureProtocol.store.failCalibration()
    }

    // Observe only accepted reads. Refusal invalidates evidence, never the load.
    func beginAcceptedRead() -> AcceptedReadTicket? {
        guard isReady, calibrationFailure == nil, !readWitnessInvalid,
              pendingAcceptedReadTicket == nil, acceptedRead < UInt64.max else {
            invalidateReadHandlerWitness()
            return nil
        }
        acceptedRead += 1
        let ticket = AcceptedReadTicket(ordinal: acceptedRead)
        pendingAcceptedReadTicket = ticket
        publishReadHandlerWitness(outcome: "pending")
        return ticket
    }

    // The View supplies the actual API outcome after clearing its busy flags.
    func finishAcceptedRead(_ ticket: AcceptedReadTicket?, outcome: AcceptedReadOutcome?) {
        guard isReady, calibrationFailure == nil, !readWitnessInvalid,
              let ticket, let outcome,
              pendingAcceptedReadTicket == ticket, ticket.ordinal == acceptedRead else {
            invalidateReadHandlerWitness()
            return
        }
        pendingAcceptedReadTicket = nil
        terminalRead = ticket.ordinal
        publishReadHandlerWitness(outcome: outcome.rawValue)
    }

    private func invalidateReadHandlerWitness() {
        readWitnessInvalid = true
        pendingAcceptedReadTicket = nil
        publishReadHandlerWitness(outcome: "invalid")
    }

    private func publishReadHandlerWitness(outcome: String) {
        readHandlerWitness = "schema=1;acceptedRead=\(acceptedRead);terminalRead=\(terminalRead)"
            + ";outcome=\(outcome);invalid=\(readWitnessInvalid ? 1 : 0)"
    }

    var heldInitialReadTicket: LocalCommentsLoadingWitnessGate.Ticket? {
        LocalCommentsFixtureProtocol.store.heldInitialReadTicket
    }

    @discardableResult
    func releaseHeldInitialRead(_ ticket: LocalCommentsLoadingWitnessGate.Ticket) -> Bool {
        LocalCommentsFixtureProtocol.store.resolveHeldRead(ticket, as: .release)
    }

    func ledger(dynamicType: String) -> String {
        LocalCommentsFixtureProtocol.store.ledger(dynamicType: dynamicType)
    }
}

private enum LocalCommentsFixtureMode: String {
    case initialFailure = "initial-failure"
    case verifiedEmpty = "verified-empty"
    case history
    case readability
    case missingReceipt = "missing-receipt"
    case validReceipt = "valid-receipt"
    case uncertainWrite = "uncertain-write"
    case calibrationAlwaysSuccess = "calibration-always-success"
    case calibrationGetOnly = "calibration-get-only"

    var script: [LocalCommentsFixtureStep] {
        let empty = LocalCommentsFixtureValues.empty
        let failure = LocalCommentsFixtureValues.untrustedFailure
        switch self {
        case .initialFailure:
            // Leave a bounded visible loading interval for the actual UI
            // witness; a missed interval is an invalid sample, not a RED.
            return [.get(503, failure, 3.0), .get(200, empty), .get(200, empty)]
        case .verifiedEmpty:
            return [.get(200, empty, 0.9), .get(200, empty)]
        case .history:
            return [.get(200, LocalCommentsFixtureValues.history, 0.9),
                    .get(503, failure), .get(200, LocalCommentsFixtureValues.revisedHistory),
                    .get(200, empty)]
        case .readability:
            return [.get(200, LocalCommentsFixtureValues.readability, 0.9),
                    .get(200, LocalCommentsFixtureValues.readability)]
        case .missingReceipt:
            return [.get(200, empty, 0.9),
                    .post(201, LocalCommentsFixtureValues.receipt(posted: false)),
                    .get(200, LocalCommentsFixtureValues.receipt(posted: false))]
        case .validReceipt:
            return [.get(200, empty, 0.9),
                    .post(201, LocalCommentsFixtureValues.receipt(posted: true))]
        case .uncertainWrite:
            return [.get(200, empty, 0.9), .post(500, failure),
                    .get(200, LocalCommentsFixtureValues.receipt(posted: false))]
        case .calibrationAlwaysSuccess, .calibrationGetOnly:
            return []
        }
    }
}

private struct LocalCommentsFixtureStep: Sendable {
    let method: String
    let status: Int
    let data: Data
    let delay: TimeInterval
    static func get(_ status: Int, _ data: Data, _ delay: TimeInterval = 0.12) -> Self {
        Self(method: "GET", status: status, data: data, delay: delay)
    }
    static func post(_ status: Int, _ data: Data) -> Self {
        Self(method: "POST", status: status, data: data, delay: 0.12)
    }
}

private enum LocalCommentsFixtureValues {
    static let host = "local-comments-recovery.commandem.invalid"
    static let baseURL = "https://local-comments-recovery.commandem.invalid"
    static let token = "synthetic-local-comments-fixture-token"
    static let threadID = "thread-fixture-local-comments"
    static let runtimeBody = "Fixture receipt body"
    static let untrustedFailure = Data(#"{"error":"UNTRUSTED FIXTURE ERROR MUST NOT APPEAR"}"#.utf8)
    static let empty = response(comments: [])
    static let history = response(comments: [entry(id: "comment-fixture-history", body: "History before refresh")])
    static let revisedHistory = response(comments: [
        entry(id: "comment-fixture-history", body: "History after retry", edited: "2026-10-02T13:30:00Z")
    ])
    static let readability = response(comments: [
        entry(id: "comment-fixture-parent", body: "Readable parent comment", edited: "2026-10-02T13:30:00Z"),
        entry(id: "comment-fixture-reply", body: "Reply with loaded parent", parent: "comment-fixture-parent"),
        entry(id: "comment-fixture-deleted", body: "DELETED BODY MUST NOT APPEAR", tombstone: true),
        entry(id: "comment-fixture-deleted-reply", body: "Reply to deleted parent", parent: "comment-fixture-deleted"),
        entry(id: "comment-fixture-unloaded-reply", body: "Reply to unloaded parent", parent: "comment-fixture-unloaded"),
        entry(id: "comment-fixture-unknown-reply", body: "Reply to unknown parent", parent: "unknown-fixture-parent")
    ], total: 8, truncated: true)

    static func receipt(posted: Bool) -> Data {
        let comment = entry(id: "comment-fixture-receipt", body: runtimeBody)
        return response(comments: [comment], posted: posted ? comment : nil)
    }

    static var calibrationReceipt: Data {
        let comment = entry(id: "comment-fixture-calibration", body: "Fixture calibration")
        return response(comments: [comment], posted: comment)
    }

    private static func entry(id: String, body: String, parent: String? = nil,
                              edited: String? = nil, tombstone: Bool = false) -> [String: Any] {
        var entry: [String: Any] = [
            "id": id, "thread_id": threadID, "revision": "revision-fixture-1", "body": body,
            "author": ["kind": "human", "id": "fixture-author", "display_name": "Fixture author"],
            "created_at": "2026-10-01T12:00:00Z", "provenance": ["origin": "local"],
            "tombstone": tombstone
        ]
        if let parent { entry["parent_id"] = parent }
        if let edited { entry["edited_at"] = edited }
        return entry
    }

    private static func response(comments: [[String: Any]], posted: [String: Any]? = nil,
                                 total: Int? = nil, truncated: Bool = false) -> Data {
        var object: [String: Any] = [
            "conversation_kind": "local_comment", "source": "local_store",
            "local_comments": ["exists": !comments.isEmpty,
                               "thread": ["id": threadID, "visibility": "project",
                                          "target": ["kind": "mission", "project_id": "commandem",
                                                     "object_id": "m-43443443", "display_path": "Fixture / Mission"]],
                               "comments": comments],
            "total": total ?? comments.count, "truncated": truncated
        ]
        if let posted { object["posted"] = posted }
        // Only authored synthetic literals enter this serializer.
        return try! JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
    }

    static func isFixedEmpty(_ response: LocalCommentsResponse) -> Bool {
        let target = response.localComments.thread.target
        return response.conversationKind == "local_comment" && response.source == "local_store"
            && target.kind == "mission" && target.projectID == "commandem"
            && target.objectID == "m-43443443" && response.localComments.thread.id == threadID
            && !response.localComments.exists && response.localComments.comments.isEmpty
            && response.posted == nil
    }

    // Accept the API serializer's key ordering without using a permissive
    // decoder: every accepted byte string independently contains exactly four
    // fixed keys, once each. Duplicate keys, extra fields and whitespace fail.
    static func postBodies(calibration: Bool) -> Set<Data> {
        let body = calibration ? "Fixture calibration" : runtimeBody
        let fields = [#""kind":"mission""#, #""project_id":"commandem""#,
                      #""object_id":"m-43443443""#, "\"body\":\"\(body)\""]
        func permutations(_ remaining: [String]) -> [[String]] {
            if remaining.isEmpty { return [[]] }
            return remaining.indices.flatMap { index -> [[String]] in
                var rest = remaining
                let first = rest.remove(at: index)
                return permutations(rest).map { [first] + $0 }
            }
        }
        return Set(permutations(fields).map { Data(("{" + $0.joined(separator: ",") + "}").utf8) })
    }

    static func matches(_ request: URLRequest, body: Data?, calibration: Bool) -> Bool {
        guard let url = request.url,
              let components = URLComponents(url: url, resolvingAgainstBaseURL: false),
              components.scheme == "https", components.host == host,
              components.port == nil, components.user == nil, components.password == nil,
              components.fragment == nil, components.percentEncodedPath == "/api/comments",
              request.value(forHTTPHeaderField: "Authorization") == "Bearer \(token)",
              let body else { return false }
        switch request.httpMethod {
        case "GET":
            guard body.isEmpty,
                  components.percentEncodedQuery == "kind=mission&project_id=commandem&object_id=m-43443443",
                  let items = components.queryItems, items.count == 3 else { return false }
            let fixed = [("kind", "mission"), ("project_id", "commandem"), ("object_id", "m-43443443")]
            return fixed.allSatisfy { name, value in
                items.filter { $0.name == name && $0.value == value }.count == 1
            }
        case "POST":
            return components.query == nil
                && request.value(forHTTPHeaderField: "Content-Type") == "application/json"
                && postBodies(calibration: calibration).contains(body)
        default:
            return false
        }
    }
}

private enum LocalCommentsFixtureDisposition {
    case scheduled
    // Issued only in the validated first-runtime-step branch, not inferred
    // later from counters or a status. This claim also binds pre-registration cancellation.
    case holdInitialRead(UUID)
}

private final class LocalCommentsFixtureStore: @unchecked Sendable {
    private let lock = NSLock()
    private var mode: LocalCommentsFixtureMode = .verifiedEmpty
    private var phase = "calibration"
    private var calibration = "pending"
    private var calGET = 0
    private var calPOST = 0
    private var calDeniedPOST = 0
    private var calAcceptedPOST = 0
    private var runtimeGET = 0
    private var runtimePOST = 0
    private var invalid = 0
    private var completed = 0
    private var calCompleted = 0
    private var cursor = 0
    private var changed: (@Sendable () -> Void)?
    let loadingWitnessGate = LocalCommentsLoadingWitnessGate()
    private var holdInitialRead = false
    private struct HeldReadClaim {
        let identity: UUID
        var ticket: LocalCommentsLoadingWitnessGate.Ticket?
        var invalidated = false
    }
    private var heldReadClaim: HeldReadClaim?

    func configure(_ mode: LocalCommentsFixtureMode, holdInitialRead: Bool) {
        lock.lock(); defer { lock.unlock() }
        self.mode = mode
        self.holdInitialRead = holdInitialRead && mode == .initialFailure
    }

    func onChange(_ handler: @escaping @Sendable () -> Void) {
        lock.lock(); defer { lock.unlock() }
        changed = handler
    }

    func response(to request: URLRequest, body: Data?)
        -> (LocalCommentsFixtureStep, Bool, LocalCommentsFixtureDisposition) {
        lock.lock()
        let isCalibration = phase == "calibration"
        let method = request.httpMethod ?? ""
        // Deliberately broken recorder remains intercepted and denied locally.
        let underRecord = isCalibration && mode == .calibrationGetOnly && method == "POST"
        if isCalibration {
            if method == "GET" { calGET += 1 }
            if method == "POST" && !underRecord { calPOST += 1 }
        } else {
            if method == "GET" { runtimeGET += 1 }
            if method == "POST" { runtimePOST += 1 }
        }
        let step: LocalCommentsFixtureStep
        var disposition = LocalCommentsFixtureDisposition.scheduled
        if underRecord || phase == "failed"
            || !LocalCommentsFixtureValues.matches(request, body: body, calibration: isCalibration) {
            invalid += 1
            step = .init(method: method, status: 400, data: Data("{}".utf8), delay: 0)
        } else if isCalibration {
            if calGET == 1 && calPOST == 0 && method == "GET" {
                step = .get(200, LocalCommentsFixtureValues.empty, 0)
            } else if calGET == 1 && calPOST == 1 && method == "POST" {
                if mode == .calibrationAlwaysSuccess {
                    step = .init(method: "POST", status: 201,
                                 data: LocalCommentsFixtureValues.calibrationReceipt, delay: 0)
                } else {
                    calDeniedPOST += 1
                    step = .init(method: "POST", status: 403, data: Data("{}".utf8), delay: 0)
                }
            } else {
                invalid += 1
                step = .init(method: method, status: 400, data: Data("{}".utf8), delay: 0)
            }
        } else if cursor < mode.script.count && mode.script[cursor].method == method {
            step = mode.script[cursor]
            if holdInitialRead && mode == .initialFailure && phase == "runtime" && cursor == 0
                && method == "GET" {
                let identity = UUID()
                heldReadClaim = HeldReadClaim(identity: identity)
                disposition = .holdInitialRead(identity)
            }
            cursor += 1
        } else {
            invalid += 1
            step = .init(method: method, status: 400, data: Data("{}".utf8), delay: 0)
        }
        let notify = changed
        lock.unlock()
        notify?()
        return (step, isCalibration, disposition)
    }

    // Registration calls this while its protocol completion lock is held.
    // Return the notification; never invoke it under that enclosing lock.
    func bindHeldRead(_ ticket: LocalCommentsLoadingWitnessGate.Ticket, claim: UUID)
        -> (Bool, (@Sendable () -> Void)?) {
        lock.lock(); defer { lock.unlock() }
        guard var current = heldReadClaim, current.identity == claim,
              current.ticket == nil, !current.invalidated else { return (false, nil) }
        current.ticket = ticket
        heldReadClaim = current
        return (true, changed)
    }

    var heldInitialReadTicket: LocalCommentsLoadingWitnessGate.Ticket? {
        lock.lock()
        let current = heldReadClaim
        lock.unlock()
        guard let current, !current.invalidated, let ticket = current.ticket,
              loadingWitnessGate.pendingTicket == ticket else { return nil }
        return ticket
    }

    @discardableResult
    func resolveHeldRead(_ ticket: LocalCommentsLoadingWitnessGate.Ticket,
                         as resolution: LocalCommentsLoadingWitnessGate.Resolution) -> Bool {
        guard let effect = loadingWitnessGate.resolve(ticket, as: resolution) else { return false }
        notifyChange()
        effect.run()
        return true
    }

    func invalidateHeldRead(claim: UUID, ticket: LocalCommentsLoadingWitnessGate.Ticket? = nil) {
        lock.lock()
        guard var current = heldReadClaim, current.identity == claim, !current.invalidated,
              ticket == nil || current.ticket == ticket else { lock.unlock(); return }
        current.invalidated = true
        heldReadClaim = current
        invalid += 1
        let notify = changed
        lock.unlock()
        notify?()
    }

    private func notifyChange() {
        lock.lock()
        let notify = changed
        lock.unlock()
        notify?()
    }

    func complete(calibration: Bool) {
        lock.lock()
        if calibration { calCompleted += 1 } else { completed += 1 }
        let notify = changed
        lock.unlock()
        notify?()
    }

    func acceptCalibration() -> Bool {
        lock.lock(); defer { lock.unlock() }
        guard phase == "calibration", calGET == 1, calPOST == 1,
              calDeniedPOST == 1, calAcceptedPOST == 0,
              calCompleted == 2, invalid == 0 else { return false }
        calibration = "pass"
        phase = "runtime"
        return true
    }

    func acceptedCalibrationPost() {
        lock.lock()
        if phase == "calibration" { calAcceptedPOST += 1 }
        else { invalid += 1 }
        let notify = changed
        lock.unlock()
        notify?()
    }

    func failCalibration() {
        lock.lock()
        calibration = "failed"
        phase = "failed"
        let notify = changed
        lock.unlock()
        notify?()
    }

    func ledger(dynamicType: String) -> String {
        let allowed = ["xSmall", "small", "medium", "large", "xLarge", "xxLarge", "xxxLarge",
                       "accessibility1", "accessibility2", "accessibility3", "accessibility4", "accessibility5"]
        let delivered = allowed.contains(dynamicType) ? dynamicType : "unknown"
        lock.lock(); defer { lock.unlock() }
        return "case=\(mode.rawValue);ready=\(calibration == "pass" ? 1 : 0);calibration=\(calibration)"
            + ";calGET=\(calGET);calPOST=\(calPOST);calDeniedPOST=\(calDeniedPOST);calAcceptedPOST=\(calAcceptedPOST)"
            + ";calCompleted=\(calCompleted)"
            + ";runtimeGET=\(runtimeGET);runtimePOST=\(runtimePOST);invalid=\(invalid);completed=\(completed)"
            + ";dynamicType=\(delivered)"
    }
}

private final class LocalCommentsFixtureProtocol: URLProtocol, @unchecked Sendable {
    static let store = LocalCommentsFixtureStore()
    private let completionLock = NSLock()
    private var stopped = false
    private var finished = false
    private var work: DispatchWorkItem?
    private var watchdog: DispatchWorkItem?
    private struct HeldRead: Sendable {
        let claim: UUID
        let ticket: LocalCommentsLoadingWitnessGate.Ticket
    }
    private var heldRead: HeldRead?

    override class func canInit(with request: URLRequest) -> Bool {
        // Every method/path at the unique host is intercepted. Validation
        // failures never fall through to a real network request.
        request.url?.host?.lowercased() == LocalCommentsFixtureValues.host
    }

    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let body = Self.boundedBody(request)
        let (step, isCalibration, disposition) = Self.store.response(to: request, body: body)
        if case .holdInitialRead(let claim) = disposition {
            registerHeldRead(step: step, calibration: isCalibration, claim: claim)
            return
        }
        let work = DispatchWorkItem { [weak self] in
            self?.deliver(step: step, calibration: isCalibration)
        }
        completionLock.lock()
        self.work = work
        let cancelled = stopped
        completionLock.unlock()
        if cancelled { work.cancel() }
        else { DispatchQueue.global(qos: .userInitiated).asyncAfter(deadline: .now() + step.delay, execute: work) }
    }

    private func registerHeldRead(step: LocalCommentsFixtureStep, calibration: Bool, claim: UUID) {
        completionLock.lock()
        guard !stopped, !finished else {
            completionLock.unlock()
            Self.store.invalidateHeldRead(claim: claim)
            return // URLSession has already canceled this request.
        }
        // Gate registration invokes nothing. Ticket publication and registration
        // share this lock with stopLoading, so cancellation cannot miss the ticket.
        guard let ticket = Self.store.loadingWitnessGate.register(onRelease: { [weak self] ticket in
            self?.scheduleHeldDelivery(step: step, calibration: calibration,
                                       held: HeldRead(claim: claim, ticket: ticket))
        }, onInvalidation: { [weak self] ticket, resolution in
            Self.store.invalidateHeldRead(claim: claim, ticket: ticket)
            self?.failHeldRead(HeldRead(claim: claim, ticket: ticket),
                               code: resolution == .expire ? .timedOut : .cancelled)
        }) else {
            finished = true
            completionLock.unlock()
            Self.store.invalidateHeldRead(claim: claim)
            client?.urlProtocol(self, didFailWithError: URLError(.badServerResponse))
            return
        }
        let deadline = DispatchTime.now() + 12
        let held = HeldRead(claim: claim, ticket: ticket)
        heldRead = held
        let (bound, notify) = Self.store.bindHeldRead(ticket, claim: claim)
        let watchdog = DispatchWorkItem {
            Self.store.resolveHeldRead(ticket, as: .expire)
        }
        self.watchdog = watchdog
        completionLock.unlock()
        guard bound else {
            Self.store.resolveHeldRead(ticket, as: .cancel)
            return
        }
        notify?()
        // A stop/release before submission cancels this same work item. Even if
        // GCD executes a canceled item, its stale UUID cannot resolve another read.
        DispatchQueue.global(qos: .userInitiated).asyncAfter(deadline: deadline, execute: watchdog)
    }

    private func scheduleHeldDelivery(step: LocalCommentsFixtureStep, calibration: Bool, held: HeldRead) {
        let work = DispatchWorkItem { [weak self] in
            self?.deliver(step: step, calibration: calibration, held: held)
        }
        completionLock.lock()
        let cancelled = stopped || finished || heldRead?.ticket != held.ticket
        if !cancelled { self.work = work }
        let watchdog = self.watchdog
        self.watchdog = nil
        completionLock.unlock()
        watchdog?.cancel()
        if cancelled {
            work.cancel()
            Self.store.invalidateHeldRead(claim: held.claim, ticket: held.ticket)
        } else {
            DispatchQueue.global(qos: .userInitiated).async(execute: work)
        }
    }

    private func deliver(step: LocalCommentsFixtureStep, calibration: Bool, held: HeldRead? = nil) {
        completionLock.lock()
        guard !stopped, !finished,
              held == nil || heldRead?.ticket == held?.ticket else {
            let cancelledBeforeClaim = stopped && !finished
            completionLock.unlock()
            if cancelledBeforeClaim, let held {
                Self.store.invalidateHeldRead(claim: held.claim, ticket: held.ticket)
            }
            return
        }
        // Terminal delivery claim, not proof of client receipt/API await/render.
        // Stop after this claim cannot interrupt the outside-lock callback sequence.
        finished = true
        let watchdog = self.watchdog
        self.watchdog = nil
        completionLock.unlock()
        watchdog?.cancel()
        guard let url = request.url,
              let response = HTTPURLResponse(url: url, statusCode: step.status,
                                             httpVersion: "HTTP/1.1",
                                             headerFields: ["Content-Type": "application/json",
                                                            "Cache-Control": "no-store"]) else {
            if let held { Self.store.invalidateHeldRead(claim: held.claim, ticket: held.ticket) }
            client?.urlProtocol(self, didFailWithError: URLError(.badServerResponse))
            return
        }
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: step.data)
        Self.store.complete(calibration: calibration)
        client?.urlProtocolDidFinishLoading(self)
    }

    private func failHeldRead(_ held: HeldRead, code: URLError.Code) {
        completionLock.lock()
        guard heldRead?.ticket == held.ticket, !stopped, !finished else {
            completionLock.unlock()
            return // stopLoading already canceled it, or another terminal claim won.
        }
        finished = true
        let work = self.work
        let watchdog = self.watchdog
        self.watchdog = nil
        completionLock.unlock()
        work?.cancel()
        watchdog?.cancel()
        // Expiry terminally fails the actual API await; it never emits the503
        // or increments completed. Explicit URLSession cancellation emits no late callback.
        client?.urlProtocol(self, didFailWithError: URLError(code))
    }

    override func stopLoading() {
        completionLock.lock()
        stopped = true
        let work = work
        let watchdog = self.watchdog
        self.watchdog = nil
        let held = finished ? nil : heldRead
        completionLock.unlock()
        work?.cancel()
        watchdog?.cancel()
        if let held {
            // Release may have won the gate but not yet claimed protocol delivery.
            // Cancellation still invalidates that exact claim, even if resolve is nil.
            Self.store.invalidateHeldRead(claim: held.claim, ticket: held.ticket)
            Self.store.resolveHeldRead(held.ticket, as: .cancel)
        }
    }

    private static func boundedBody(_ request: URLRequest) -> Data? {
        let limit = 16 * 1024
        if let body = request.httpBody {
            guard request.httpBodyStream == nil, body.count <= limit else { return nil }
            return body
        }
        guard let stream = request.httpBodyStream else { return Data() }
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 1024)
        while true {
            let count = stream.read(&buffer, maxLength: buffer.count)
            if count < 0 { return nil }
            if count == 0 { return data }
            guard data.count + count <= limit else { return nil }
            data.append(contentsOf: buffer.prefix(count))
        }
    }
}
#endif
