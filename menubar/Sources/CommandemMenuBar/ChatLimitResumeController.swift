import Foundation
import Observation
import CryptoKit

/// One controller per durable tab namespace. No subprocess,
/// provider start, mailbox write, continuation text, or global polling lives here.
enum ChatLimitResumePrefs {
    static let defaultKey = "auto_resume_after_limit"
    private static let tabPrefix = "auto_resume_after_limit.tab."

    static func enabled(for fullPreferenceKey: String,
                        defaults: UserDefaults = TestPrefsOverride.defaults) -> Bool {
        let global = defaults.object(forKey: defaultKey) as? Bool ?? true
        // Global off is authoritative; a tab may opt out but cannot override it.
        let tab = defaults.object(forKey: tabPrefix + fullPreferenceKey) as? Bool ?? true
        return global && tab
    }

    static func setEnabled(_ enabled: Bool, for fullPreferenceKey: String,
                           defaults: UserDefaults = TestPrefsOverride.defaults) {
        // Preserve the complete U+0001 pane/tab namespace verbatim.
        defaults.set(enabled, forKey: tabPrefix + fullPreferenceKey)
    }
}

struct ChatLimitResumeSpec: Codable, Equatable, Sendable {
    struct Binding: Codable, Equatable, Sendable {
        let episode: String
        let ownerAddress: String
        let sessionID: String
        let agent: String
        let account: String
        let rejectedAt: String
        let resetAt: String

        enum CodingKeys: String, CodingKey {
            case episode, agent, account
            case ownerAddress = "owner_address", sessionID = "session_id"
            case rejectedAt = "rejected_at", resetAt = "reset_at"
        }
    }

    let project: String
    let preferenceKey: String
    let binding: Binding

    enum CodingKeys: String, CodingKey {
        case project, binding
        case preferenceKey = "preference_key"
    }

    var resetDate: Date? { Self.date(binding.resetAt) }

    static func date(_ raw: String) -> Date? {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return formatter.date(from: raw) ?? ISO8601DateFormatter().date(from: raw)
    }
}

struct ChatLimitResumeIntent: Decodable, Sendable {
    let id: String
    let spec: ChatLimitResumeSpec
    let outcome: String
}

enum ChatLimitResumeCancelSource: String, Codable, Sendable {
    case manualStop = "manual_stop"
    case manualSend = "manual_send"
    case manualRelease = "manual_release"
    case optOut = "opt_out"
    case bindingChange = "binding_change"
    case wrongHello = "wrong_hello"
    case deadline
    case stageFailure = "stage_failure"
    case releaseFailure = "release_failure"
    case teardown
}

struct ChatLimitResumeRequest: Codable, Equatable, Sendable {
    enum Action: String, Codable, Sendable { case stage, check, release, cancel }
    let action: Action
    let spec: ChatLimitResumeSpec
    let id: String?
    let lastAssistant: String?
    var cancelSource: ChatLimitResumeCancelSource? = nil

    enum CodingKeys: String, CodingKey {
        case action, spec, id
        case lastAssistant = "last_assistant"
        case cancelSource = "cancel_source"
    }
}

struct ChatLimitResumeReply: Decodable, Equatable, Sendable {
    struct Result: Decodable, Equatable, Sendable {
        let id: String?
        let name: String?
        let ready: Bool
        let reason: String
        let outcome: String?
        let expiresAt: String?
        /// When the usage reading the verdict rests on was taken. Additive;
        /// absent from older binaries.
        var observedAt: String? = nil

        enum CodingKeys: String, CodingKey {
            case id, name, ready, reason, outcome
            case expiresAt = "expires_at"
            case observedAt = "observed_at"
        }
    }
    let schemaVersion: Int
    let result: Result

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case result
    }
}

struct ChatLimitResumeClient: Sendable {
    let recordID: @Sendable (ChatLimitResumeSpec) -> String
    let perform: @Sendable (ChatLimitResumeRequest) async throws -> ChatLimitResumeReply

    init(recordID: @escaping @Sendable (ChatLimitResumeSpec) -> String = {
        ChatLimitResumeID.forEpisode($0.binding.episode)
    }, perform: @escaping @Sendable (ChatLimitResumeRequest) async throws -> ChatLimitResumeReply) {
        self.recordID = recordID
        self.perform = perform
    }
}

enum ChatLimitResumeID {
    /// Cross-language contract: UTF-8 episode only, SHA-256 first 16 bytes,
    /// lowercase hexadecimal, prefixed with auto-. Never hash display tab IDs.
    static func forEpisode(_ episode: String) -> String {
        "auto-" + SHA256.hash(data: Data(episode.utf8)).prefix(16)
            .map { String(format: "%02x", $0) }.joined()
    }
}

@MainActor
@Observable
final class ChatLimitResumeController {
    private enum Outcome: String {
        case pending, released, stored, uncertain, delivered, cancelled, expired
    }

    enum Phase: String, Equatable, Sendable {
        case staging, pending, checking, waitingForProvider, releasing
        case awaitingDelivery, cancelling, cancelFailed
    }

    struct Pending: Equatable, Sendable {
        let episode: String
        let recordID: String?
        let agent: String
        let resetAt: Date
        let phase: Phase
        let detail: String
    }

    private struct Episode {
        let token: UInt64
        let spec: ChatLimitResumeSpec
        let resetAt: Date
        let id: String
        var nextCheckAt: Date
        var nextDeliveryCheckAt: Date = .distantPast
        var providerReadyDeadline: Date? = nil
        /// First post-reset check in this process; the 15 minute deadline runs from it.
        var firstCheckAt: Date? = nil
    }

    private(set) var pending: Pending?
    /// True once the pending resume gave up 15 minutes after its first check.
    private(set) var deadlineExpired = false
    static let checkDeadline: TimeInterval = 15 * 60
    /// A genuine unconfirmed/terminal cancellation warning, separate from an
    /// explanation of an already-cleaned scheduling failure.
    private(set) var cancellationIssue: String?
    private(set) var schedulingIssue: String?
    @ObservationIgnored private let client: ChatLimitResumeClient
    @ObservationIgnored private let enabled: @MainActor (String) -> Bool
    /// Synchronous admission only: root captures its provider generation and
    /// starts/resumes exactly this binding WITHOUT sending any prompt. Returning
    /// true promises a later providerReady call for this exact spec/id.
    @ObservationIgnored private let restart: @MainActor (ChatLimitResumeSpec, String) -> Bool
    @ObservationIgnored private var token: UInt64 = 0
    @ObservationIgnored private var episode: Episode?
    @ObservationIgnored private var deliveryCheckInFlight = false
    @ObservationIgnored private var detachedForRelaunch = false
    @ObservationIgnored private var cancellationSource: ChatLimitResumeCancelSource?

    init(client: ChatLimitResumeClient,
         enabled: @escaping @MainActor (String) -> Bool = { ChatLimitResumePrefs.enabled(for: $0) },
         restart: @escaping @MainActor (ChatLimitResumeSpec, String) -> Bool) {
        self.client = client
        self.enabled = enabled
        self.restart = restart
    }

    func detachForRelaunch() {
        guard cancellationSource == nil else { return }
        detachedForRelaunch = true
        token &+= 1
        episode = nil
        pending = nil
    }

    func restore(_ intent: ChatLimitResumeIntent) -> Bool {
        guard episode == nil, !detachedForRelaunch, enabled(intent.spec.preferenceKey),
              intent.id == client.recordID(intent.spec), let reset = intent.spec.resetDate,
              intent.outcome == "pending" || intent.outcome == "stored" else { return false }
        token &+= 1
        episode = Episode(token: token, spec: intent.spec, resetAt: reset, id: intent.id, nextCheckAt: reset)
        if intent.outcome == "stored" {
            publish(.awaitingDelivery, detail: "One continuation is waiting for safe delivery.")
        } else {
            publish(.pending, detail: "Waiting for this agent's usage to recover.")
        }
        return true
    }

    /// Duplicate rejected/error signals cannot stage a second operation. Root
    /// cancels an old episode before replacing it with a different binding.
    func stage(_ spec: ChatLimitResumeSpec, now: Date, lastAssistant: String? = nil) async {
        guard episode == nil, !detachedForRelaunch, enabled(spec.preferenceKey),
              let reset = spec.resetDate, reset > now,
              let rejected = ChatLimitResumeSpec.date(spec.binding.rejectedAt),
              rejected <= now, rejected < reset else { return }
        let id = client.recordID(spec)
        guard !id.isEmpty else { return }
        deadlineExpired = false
        token &+= 1
        let current = token
        cancellationSource = nil
        episode = Episode(token: current, spec: spec, resetAt: reset, id: id,
                          nextCheckAt: reset)
        publish(.staging, detail: "Preparing one continuation after this usage limit.")
        do {
            let reply = try await client.perform(request(.stage, spec: spec, id: id,
                                                         lastAssistant: Self.boundedTail(lastAssistant)))
            guard matches(reply, id: id) else {
                await refuseStage(current, spec: spec, id: id)
                return
            }
            // Cancel-before-stage creates a backend tombstone. Repeat cancel
            // after a late stage reply as a second explicit durable barrier.
            guard isCurrent(current) else {
                await cancelRecord(spec: spec, id: id, retiredToken: current, source: cancellationSource ?? .stageFailure)
                return
            }
            if finishTerminal(reply, id: id) { return }
            guard reply.result.outcome == Outcome.pending.rawValue else {
                // A tombstone, a prior release, or an unrecognized response is
                // never evidence that a fresh pending operation was staged.
                await refuseStage(current, spec: spec, id: id)
                return
            }
            publish(.pending, detail: "Waiting for this agent's usage to recover.")
        } catch {
            // A lost stage reply does not prove that no record was committed.
            await refuseStage(current, spec: spec, id: id)
        }
    }

    /// Called by the existing announce tick. No self-owned timer or task loop.
    /// Ordinary pending checks run no earlier than reset, at most once/minute.
    func tick(now: Date) async {
        guard let work = episode, isCurrent(work.token) else { return }
        let id = work.id
        guard enabled(work.spec.preferenceKey) else { await cancel(source: .optOut); return }
        if pending?.phase == .waitingForProvider {
            // One minute is a bounded product policy, not a claim about
            // measured provider startup speed. Root ticks before ready release.
            if let deadline = work.providerReadyDeadline, now >= deadline {
                await retireAndCancel(work.token, spec: work.spec, id: id, source: .deadline,
                    detail: "The conversation was not ready within one minute. Cancelling the pending continuation.")
            }
            return
        }
        guard pending?.phase == .pending, now >= work.resetAt,
              now >= work.nextCheckAt else { return }
        if let first = work.firstCheckAt, now.timeIntervalSince(first) >= Self.checkDeadline {
            deadlineExpired = true
            await retireAndCancel(work.token, spec: work.spec, id: id, source: .deadline,
                detail: "Automatic resume gave up 15 minutes after the reset. Send Continue to pick up.")
            return
        }
        if work.firstCheckAt == nil { episode?.firstCheckAt = now }
        episode?.nextCheckAt = now.addingTimeInterval(60)
        publish(.checking, detail: "Checking this agent's current usage.")
        do {
            let reply = try await client.perform(request(.check, spec: work.spec, id: id))
            ChatTrace.note("LIMIT-RESUME check ready=\(reply.result.ready) reason=\(reply.result.reason) "
                + "observedAt=\(reply.result.observedAt ?? "unknown")")
            guard isCurrent(work.token) else { return }
            guard enabled(work.spec.preferenceKey) else { await cancel(source: .optOut); return }
            if finishTerminal(reply, id: id) { return }
            guard ready(reply, id: id) else {
                publish(.pending, detail: "Usage has not confirmed recovery. Nothing will start yet.")
                return
            }
            // No await separates the stale check and restart admission.
            episode?.providerReadyDeadline = now.addingTimeInterval(60)
            publish(.waitingForProvider, detail: "Reconnecting this conversation for one continuation.")
            if !restart(work.spec, id), isCurrent(work.token) {
                episode?.providerReadyDeadline = nil
                publish(.pending, detail: "Waiting for this conversation to be ready.")
            }
        } catch {
            ChatTrace.note("LIMIT-RESUME check reason=request-failed observedAt=unknown")
            guard isCurrent(work.token) else { return }
            publish(.pending, detail: "Usage could not be checked. Nothing will start yet.")
        }
    }

    /// Root calls this only for the new ready generation of the exact same
    /// tab/provider/account/session. Release rechecks usage Go-side and composes
    /// through internal/continuation; this method never writes provider stdin.
    func providerReady(spec: ChatLimitResumeSpec, id: String, lastAssistant: String?) async {
        guard let work = episode, isCurrent(work.token), work.spec == spec,
              work.id == id, pending?.phase == .waitingForProvider else { return }
        guard enabled(spec.preferenceKey) else { await cancel(source: .optOut); return }
        episode?.providerReadyDeadline = nil
        publish(.releasing, detail: "Checking usage before releasing one continuation.")
        do {
            // Only staging accepts a bounded assistant tail. Release uses the
            // already composed deferred continuation and must carry no tail.
            let reply = try await client.perform(request(.release, spec: spec, id: id))
            guard isCurrent(work.token) else {
                // A cancellation may have raced the server-side release.
                await cancelRecord(spec: spec, id: id, retiredToken: work.token, source: cancellationSource ?? .releaseFailure)
                return
            }
            guard enabled(spec.preferenceKey) else { await cancel(source: .optOut); return }
            if finishTerminal(reply, id: id) { return }
            guard ready(reply, id: id) else {
                // Reconnecting was already admitted, but release refused the
                // spend boundary. Retire this operation; do not restart-loop.
                await cancel(source: .releaseFailure)
                return
            }
            publish(.awaitingDelivery, detail: "One continuation is waiting for safe delivery.")
        } catch {
            // The backend may already have inserted the same-ID named note.
            // Cancel it even when no release acknowledgment reached the app;
            // returning to pending would try to restart an already-live proxy.
            await retireAndCancel(work.token, spec: spec, id: id, source: .releaseFailure,
                detail: "Release could not be confirmed. Cancelling the pending continuation.")
        }
    }

    /// Additional gate for this ID only; ordinary named notes keep their
    /// existing behavior. The named drain still owns its durable claim and pipe
    /// receipt, and must recheck exact ready generation before writing.
    func mayDeliverNamed(spec: ChatLimitResumeSpec, id: String, now: Date) async -> Bool {
        guard let work = episode, isCurrent(work.token), work.spec == spec, work.id == id,
              pending?.phase == .awaitingDelivery, !deliveryCheckInFlight,
              now >= work.nextDeliveryCheckAt else { return false }
        guard enabled(spec.preferenceKey) else { await cancel(source: .optOut); return false }
        deliveryCheckInFlight = true
        defer { deliveryCheckInFlight = false }
        do {
            let reply = try await client.perform(request(.check, spec: spec, id: id))
            guard isCurrent(work.token), enabled(spec.preferenceKey) else { return false }
            if finishTerminal(reply, id: id) { return false }
            let allowed = ready(reply, id: id)
            if !allowed { episode?.nextDeliveryCheckAt = now.addingTimeInterval(60) }
            return allowed
        } catch {
            if isCurrent(work.token) { episode?.nextDeliveryCheckAt = now.addingTimeInterval(60) }
            return false
        }
    }

    /// Called after named drain has durably claimed the one delivery attempt.
    /// A missing/failed pipe acknowledgment stays uncertain, never a retry.
    func namedAttemptClaimed(spec: ChatLimitResumeSpec, id: String) {
        guard let work = episode, isCurrent(work.token), work.spec == spec,
              work.id == id else { return }
        token &+= 1
        episode = nil
        pending = nil
    }

    /// Root invokes on explicit stop/close, binding replacement, manual takeover
    /// or opt-out. Internal quota teardown must not invoke this method.
    func prepareCancellation(source: ChatLimitResumeCancelSource) {
        clearSchedulingIssue()
        guard episode != nil, cancellationSource == nil else { return }
        // This barrier runs before chat teardown can detach the controller.
        token &+= 1
        cancellationSource = source
        publish(.cancelling, detail: "Cancelling the pending continuation.")
    }

    func cancel(source: ChatLimitResumeCancelSource = .manualStop) async {
        prepareCancellation(source: source)
        guard let work = episode else { return }
        await cancelRecord(spec: work.spec, id: work.id, retiredToken: work.token, source: cancellationSource ?? source)
    }

    /// Explicit takeover/end can dismiss a successfully cleaned scheduling
    /// explanation synchronously, without erasing cancellation uncertainty.
    func clearSchedulingIssue() { schedulingIssue = nil }

    private func cancelRecord(spec: ChatLimitResumeSpec, id: String, retiredToken: UInt64, source: ChatLimitResumeCancelSource) async {
        guard !detachedForRelaunch else { return }
        do {
            let reply = try await client.perform(.init(action: .cancel, spec: spec, id: id, lastAssistant: nil, cancelSource: source))
            let outcome = matches(reply, id: id)
                ? reply.result.outcome.flatMap(Outcome.init(rawValue:)) : nil
            let cancelled = outcome == .cancelled
            let resolvedIssue = cancellationResolution(outcome)
            guard episode?.token == retiredToken else {
                if let resolvedIssue {
                    cancellationIssue = resolvedIssue
                } else if !cancelled {
                    cancellationIssue = "Could not confirm cancellation of a retired continuation."
                }
                return
            }
            if cancelled || resolvedIssue != nil {
                if let resolvedIssue { cancellationIssue = resolvedIssue }
                episode = nil
                pending = nil
            } else {
                publish(.cancelFailed, detail: "Cancellation was not confirmed. Retry cancelling this continuation.")
            }
        } catch {
            guard episode?.token == retiredToken else {
                cancellationIssue = "Could not confirm cancellation of a retired continuation."
                return
            }
            publish(.cancelFailed, detail: "Cancellation could not be checked. Retry cancelling this continuation.")
        }
    }

    private func refuseStage(_ current: UInt64, spec: ChatLimitResumeSpec, id: String) async {
        if isCurrent(current) {
            schedulingIssue = "Automatic resume could not be scheduled. This chat remains paused. Send a message after the reset or switch agent to continue."
        }
        await retireAndCancel(current, spec: spec, id: id, source: .stageFailure)
    }

    private func retireAndCancel(_ current: UInt64, spec: ChatLimitResumeSpec, id: String, source: ChatLimitResumeCancelSource,
                                 detail: String = "Staging could not be confirmed. Cancelling the pending continuation.") async {
        if isCurrent(current) {
            token &+= 1
            cancellationSource = source
            publish(.cancelling, detail: detail)
        }
        await cancelRecord(spec: spec, id: id, retiredToken: current, source: cancellationSource ?? source)
    }

    private func isCurrent(_ candidate: UInt64) -> Bool {
        token == candidate && episode?.token == candidate
    }

    private func cancellationResolution(_ outcome: Outcome?) -> String? {
        switch outcome {
        case .uncertain:
            return "The continuation was already claimed; delivery is uncertain. It will not be retried automatically."
        case .delivered:
            return "The continuation was already delivered before cancellation. It will not be retried automatically."
        case .expired:
            return "The continuation expired before cancellation. It will not be retried automatically."
        case .pending, .released, .stored, .cancelled, nil:
            return nil
        }
    }

    private func publish(_ phase: Phase, detail: String) {
        guard let work = episode else { return }
        pending = Pending(episode: work.spec.binding.episode, recordID: work.id,
                          agent: work.spec.binding.agent, resetAt: work.resetAt,
                          phase: phase, detail: detail)
    }

    private func ready(_ reply: ChatLimitResumeReply, id: String) -> Bool {
        guard matches(reply, id: id), reply.result.ready else { return false }
        // Optional outcome is compatible with the initial check/release wire;
        // an explicit unknown outcome must never authorize a provider start.
        guard let raw = reply.result.outcome else { return true }
        switch Outcome(rawValue: raw) {
        case .pending, .released, .stored: return true
        case .uncertain, .delivered, .cancelled, .expired, nil: return false
        }
    }

    private func matches(_ reply: ChatLimitResumeReply, id: String) -> Bool {
        reply.schemaVersion == 1 && reply.result.id == id
    }

    private func finishTerminal(_ reply: ChatLimitResumeReply, id: String) -> Bool {
        guard matches(reply, id: id), let raw = reply.result.outcome,
              let outcome = Outcome(rawValue: raw) else { return false }
        switch outcome {
        case .pending, .released, .stored: return false
        case .uncertain, .delivered, .cancelled, .expired: break
        }
        if outcome == .uncertain {
            cancellationIssue = "The continuation's delivery is uncertain. It will not be retried automatically."
        }
        token &+= 1
        episode = nil
        pending = nil
        return true
    }

    private func request(_ action: ChatLimitResumeRequest.Action, spec: ChatLimitResumeSpec,
                         id: String? = nil, lastAssistant: String? = nil) -> ChatLimitResumeRequest {
        ChatLimitResumeRequest(action: action, spec: spec, id: id, lastAssistant: lastAssistant)
    }

    private static func boundedTail(_ tail: String?) -> String? {
        guard let tail, !tail.isEmpty else { return nil }
        var bytes = tail.utf8.prefix(2400)
        while !bytes.isEmpty {
            if let value = String(bytes: bytes, encoding: .utf8) { return value }
            bytes = bytes.dropLast()
        }
        return nil
    }
}
