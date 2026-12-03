import Foundation
import OSLog

private let mobileChatLog = Logger(subsystem: "ai.commandem", category: "chat")

// Reachability + chat client methods, kept apart from the core CommandemAPI so
// the mobile-parity surface reads as one unit.

// Reachability is the app's honesty contract: it must never silently look dead
// or lie about WHY. A timeout means the Mac is asleep/unreachable; a 401 means
// the token is bad (re-pair); reachable carries the server's capabilities.
enum Reachability: Equatable {
    case unknown
    case checking
    case reachable(allowDispatch: Bool, version: String?)
    case unreachable          // timeout / connection refused -> Mac asleep or off the tailnet
    case badToken             // 200 path but 401 -> token revoked/wrong
    case error(String)

    var isReachable: Bool { if case .reachable = self { return true }; return false }
    var allowsDispatch: Bool { if case let .reachable(a, _) = self { return a }; return false }
}

extension CommandemAPI {
    static func chatRequestBody(project: String, resume: String, message: String,
                                mode: String, agent: String, model: String,
                                effort: String, idempotencyKey: String,
                                approve: Bool, steering: Bool = false) -> [String: Any] {
        var body: [String: Any] = [
            "project": project, "resume": resume, "message": message,
            "mode": mode, "agent": agent, "model": model,
            "effort": effort, "idempotency_key": idempotencyKey,
        ]
        if approve { body["approve"] = true }
        if steering { body["steering"] = true }
        return body
    }

    // health probes /api/health and classifies the result into a Reachability.
    // Short timeout so an asleep Mac fails fast into a truthful state.
    func checkReachability() async -> Reachability {
        // The debug-only override must win over `demo`, not the other way
        // around: it exists so a UI test can force a specific reachability
        // state (e.g. to exercise the offline banner) regardless of which
        // other launch flags are set, including COMMANDEM_IOS_DEMO=1. The
        // override used to sit after the `demo` early-return, so DEMO=1 +
        // REACHABILITY=unreachable together always resolved reachable and
        // the unreachable banner could never appear under demo data.
        #if DEBUG
        switch ProcessInfo.processInfo.environment["COMMANDEM_IOS_REACHABILITY"] {
        case "unreachable": return .unreachable
        case "bad-token": return .badToken
        default: break
        }
        #endif
        if demo { return .reachable(allowDispatch: true, version: "demo") }
        let lifecycle = MobileInteractionRecorder.lifecycle("mobile")
        await interactions?.record(lifecycle, stage: "reachability_probe_started")
        let result = await probeReachability(baseURL: base, token: token)
        let evidence = reachabilityEvidence(result)
        await interactions?.record(lifecycle, stage: "reachability_probe_finished",
                                   outcome: evidence.outcome,
                                   failureClass: evidence.failureClass,
                                   reason: evidence.reason)
        if result.isReachable { await syncInteractionEvents() }
        return result
    }

    func refreshProfileReachability(_ id: String) async {
        guard let profile = profiles.first(where: { $0.id == id }) else { return }
        #if DEBUG
        if ProcessInfo.processInfo.environment["COMMANDEM_IOS_PROFILES"] == "1" {
            profileReachability[id] = id == activeProfileID
                ? .reachable(allowDispatch: true, version: "preview") : .unreachable
            return
        }
        #endif
        let profileToken = id == activeProfileID ? token : Keychain.load(profileID: id) ?? ""
        let state: Reachability
        if profileToken.isEmpty {
            state = .badToken
        } else {
            state = await probeReachability(baseURL: profile.baseURL, token: profileToken)
        }
        profileReachability[id] = state
    }

    func refreshAllProfileReachability() async {
        for profile in profiles {
            await refreshProfileReachability(profile.id)
        }
    }

    private func probeReachability(baseURL: String, token: String) async -> Reachability {
        let normalized = ConnectionProfileCatalog.normalizedURL(baseURL)
        guard let url = URL(string: normalized + "/api/health") else { return .error(MobileReadFailure.reason(for: APIError.badURL)) }
        var req = URLRequest(url: url)
        req.timeoutInterval = 6
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        do {
            let (data, resp) = try await MobileTransport.data(for: req)
            guard let http = resp as? HTTPURLResponse else { return .unreachable }
            if http.statusCode == 401 { return .badToken }
            guard http.statusCode == 200 else { return .error(MobileReadFailure.reason(for: APIError.status(http.statusCode))) }
            let h = try JSONDecoder().decode(HealthResponse.self, from: data)
            return .reachable(allowDispatch: h.allowDispatch ?? false, version: h.version)
        } catch let e as URLError where e.code == .timedOut || e.code == .cannotConnectToHost || e.code == .networkConnectionLost {
            return .unreachable
        } catch {
            return .error(MobileReadFailure.reason(for: error))
        }
    }

    // A paired-device token may revoke itself. Static server tokens are not in
    // the device registry and receive a clear error; the local-only removal
    // action remains available in Settings for those profiles.
    func revokeOnMacAndRemoveProfile(_ id: String) async throws {
        guard let profile = profiles.first(where: { $0.id == id }) else { return }
        let profileToken = id == activeProfileID ? token : Keychain.load(profileID: id) ?? ""
        guard !profileToken.isEmpty else { throw APIError.status(401) }
        guard let url = URL(string: ConnectionProfileCatalog.normalizedURL(profile.baseURL) + "/api/pair/current") else {
            throw APIError.badURL
        }
        var request = URLRequest(url: url)
        request.httpMethod = "DELETE"
        request.timeoutInterval = 15
        request.setValue("Bearer \(profileToken)", forHTTPHeaderField: "Authorization")
        let (data, response) = try await MobileTransport.data(for: request)
        guard let http = response as? HTTPURLResponse else {
            throw APIError.message("No response from the server.")
        }
        guard http.statusCode == 200 else {
            if let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               let message = object["error"] as? String {
                throw APIError.message(message)
            }
            throw APIError.status(http.statusCode)
        }
        removeProfileLocally(id)
    }

    // Returns the server's RAW provider/model catalog -- possibly empty --
    // rather than silently substituting ChatProviderOption.fallbacks here.
    // That substitution used to erase the one signal callers need to show a
    // staleness affordance: "the live list came back empty/failed" and "the
    // live list is populated" became indistinguishable once this function
    // had already picked a non-empty answer either way. Callers decide the
    // fallback (and whether to disclose it); demo mode is the one
    // legitimate exception, since there is no live server to ask.
    func chatOptions(project: String? = nil) async throws -> [ChatProviderOption] {
        if demo { return ChatProviderOption.fallbacks }
        let suffix = project.map { "?project=\(urlEscape($0))" } ?? ""
        let response: ChatOptionsResponse = try await getChat("/api/chat/options\(suffix)")
        return response.providers
    }

    func sessions(project: String, provider: String = "claude") async throws -> [ChatSession] {
        if demo {
            return provider == "all"
                ? DemoData.sessions
                : DemoData.sessions.filter { ($0.provider ?? "claude") == provider }
        }
        // 30s: a phone over Tailscale/cellular hitting a project with many
        // transcripts (the mobile-chat-timeout fix, 2026-10-13 -- the Mac-side
        // measured evidence was a 6.1s listing under load against 68
        // transcripts). The server now also caches this for a few seconds, so
        // the raised timeout is a backstop for a genuinely slow link, not a
        // mask for repeated uncached work.
        let r: SessionsResponse = try await getChat(
            "/api/sessions?project=\(urlEscape(project))&provider=\(urlEscape(provider))", timeout: 30)
        return r.sessions ?? []
    }

    func sessionMessages(project: String, id: String, provider: String = "claude") async throws -> [ChatMessage] {
        try await sessionSnapshot(project: project, id: id, provider: provider).messages
    }

    func sessionSnapshot(project: String, id: String, provider: String = "claude",
                         revision: String? = nil, before: Int? = nil, limit: Int? = nil) async throws -> ChatSessionSnapshot {
        if demo {
            return ChatSessionSnapshot(messages: DemoData.transcript,
                                       model: nil, effort: nil,
                                       revision: "demo", notModified: revision == "demo")
        }
        var path = "/api/session?project=\(urlEscape(project))&id=\(urlEscape(id))&provider=\(urlEscape(provider))"
        if let before { path += "&before=\(before)" }
        if let limit { path += "&limit=\(limit)" }
        guard let url = URL(string: base + path) else { throw APIError.badURL }
        var request = URLRequest(url: url)
        // 45s: raised from 15s (the mobile-chat-timeout fix, 2026-10-13). The
        // coordinator's tailnet evidence measured 4.9s for a single session
        // fetch under machine load with the old, uncached server path; a
        // phone on a slower link than the Mac's own LAN test needs more
        // headroom than 15s even with the server-side cache this fix adds
        // (the FIRST request for a changed transcript still pays the real
        // parse cost -- the cache only protects repeats of the SAME revision).
        request.timeoutInterval = 45
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        if let revision, !revision.isEmpty {
            request.setValue(revision, forHTTPHeaderField: "If-None-Match")
        }
        let (data, response) = try await MobileTransport.data(for: request)
        guard let http = response as? HTTPURLResponse else {
            throw APIError.message("No response from the server.")
        }
        if http.statusCode == 304 {
            return ChatSessionSnapshot(messages: [], model: nil, effort: nil,
                                       revision: revision, notModified: true)
        }
        guard http.statusCode == 200 else { throw APIError.status(http.statusCode) }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        let decoded = try decoder.decode(SessionMessagesResponse.self, from: data)
        return ChatSessionSnapshot(messages: decoded.messages ?? [],
                                   model: decoded.model, effort: decoded.effort,
                                   revision: http.value(forHTTPHeaderField: "ETag"),
                                   notModified: false,
                                   hasMore: decoded.hasMore ?? false,
                                   nextBefore: decoded.nextBefore)
    }

    func approvals() async throws -> [RemoteApproval] {
        if demo { return DemoData.approvals }
        let lifecycle = MobileInteractionRecorder.lifecycle("mobile")
        await interactions?.record(lifecycle, stage: "approval_refresh_started")
        do {
            let response: ApprovalsResponse = try await getChat("/api/approvals")
            await interactions?.record(lifecycle, stage: "approval_refresh_finished", outcome: "success")
            for approval in response.approvals {
                let presented = MobileInteractionRecorder.approvalLifecycle(
                    approval.id, runID: approval.runID, at: approval.createdAt)
                await interactions?.record(presented, stage: "approval_presented", outcome: "pending",
                                           actionClass: approval.kind ?? "tool")
            }
            await syncInteractionEvents()
            return response.approvals
        } catch {
            await interactions?.record(lifecycle, stage: "approval_refresh_finished", outcome: "failed",
                                       failureClass: MobileInteractionRecorder.failureClass(error))
            throw error
        }
    }

    func inbox() async throws -> [RemoteInboxItem] {
        if demo { return DemoData.inbox }
        let response: InboxResponse = try await getChat("/api/inbox")
        return response.items
    }

    func inboxDecision(ref: String, decision: String) async throws {
        if demo { return }
        guard let url = URL(string: base + "/api/inbox/decision") else {
            throw APIError.badURL
        }
        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: [
            "kind": "plan", "ref": ref, "decision": decision,
        ])
        let (data, response) = try await MobileTransport.data(for: request)
        guard let http = response as? HTTPURLResponse else {
            throw APIError.message("No response from the server.")
        }
        guard http.statusCode == 200 else {
            if let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               let message = object["error"] as? String {
                throw APIError.message(message)
            }
            throw APIError.status(http.statusCode)
        }
    }

    func approvalDecision(id: String, decision: String, scope: String = "",
                          runID: String? = nil) async throws -> String {
        if demo { return decision }
        let lifecycle = MobileInteractionRecorder.approvalLifecycle(id, runID: runID)
        await interactions?.record(lifecycle, stage: "approval_tapped", outcome: decision, scope: scope)
        guard let url = URL(string: base + "/api/approvals/decision") else {
            await interactions?.record(lifecycle, stage: "approval_receipt", outcome: "failed",
                                       failureClass: "invalid_url")
            throw APIError.badURL
        }
        var failureClassOverride: String?
        do {
            var request = URLRequest(url: url)
            request.httpMethod = "POST"
            request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            var body = ["id": id, "decision": decision, "source": "mobile"]
            if !scope.isEmpty { body["scope"] = scope }
            request.httpBody = try JSONSerialization.data(withJSONObject: body)
            let (data, response) = try await MobileTransport.data(for: request)
            guard let http = response as? HTTPURLResponse else {
                throw APIError.message("No response from the server.")
            }
            guard http.statusCode == 200 else {
                failureClassOverride = MobileInteractionRecorder.failureClass(
                    APIError.status(http.statusCode))
                if let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                   let message = object["error"] as? String {
                    throw APIError.message(message)
                }
                throw APIError.status(http.statusCode)
            }
            let accepted = (try? JSONDecoder().decode(ApprovalDecisionReceipt.self, from: data).decision) ?? decision
            guard accepted == decision else {
                throw APIError.message("The Mac accepted a different approval decision. Refresh and try again.")
            }
            await interactions?.record(lifecycle, stage: "approval_receipt", outcome: accepted, scope: scope)
            await syncInteractionEvents()
            return accepted
        } catch {
            await interactions?.record(lifecycle, stage: "approval_receipt", outcome: "failed",
                                       failureClass: failureClassOverride
                                           ?? MobileInteractionRecorder.failureClass(error),
                                       reason: "decision_delivery_failed", scope: scope)
            throw error
        }
    }

    private struct ApprovalDecisionReceipt: Decodable { let decision: String? }

    // chatStream resumes `resume` (empty = fresh) with one message and yields
    // ChatEvents as the Mac produces them (NDJSON, one JSON object per line).
    // The idempotencyKey dedupes a retry so a flaky link can't double-spend a
    // turn. Returns an AsyncThrowingStream the view consumes.
    func chatStream(project: String, resume: String, message: String, mode: String = "",
                    agent: String = "claude", model: String = "default", effort: String = "default",
                    idempotencyKey: String, approve: Bool = false, steering: Bool = false,
                    session: URLSession? = nil,
                    cancellationObserver: (@Sendable () -> Void)? = nil)
        -> AsyncThrowingStream<ChatEvent, Error> {
        AsyncThrowingStream { continuation in
            let requestTask = Task {
                if demo {
                    for ev in DemoData.chatTurn(message: message) {
                        do { try await Task.sleep(for: .milliseconds(220)) }
                        catch { continuation.finish(); return }
                        guard !Task.isCancelled else { continuation.finish(); return }
                        continuation.yield(ev)
                    }
                    continuation.finish()
                    return
                }
                guard let url = URL(string: base + "/api/chat") else {
                    continuation.finish(throwing: APIError.badURL); return
                }
                var lifecycle = MobileInteractionRecorder.lifecycle(
                    "mobile", sessionID: resume,
                    turnID: idempotencyKey, provider: agent)
                await interactions?.record(lifecycle, stage: "chat_send_started")
                var req = URLRequest(url: url)
                req.httpMethod = "POST"
                req.timeoutInterval = 300
                req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
                req.setValue("application/json", forHTTPHeaderField: "Content-Type")
                let body = Self.chatRequestBody(
                    project: project, resume: resume, message: message, mode: mode,
                    agent: agent, model: model, effort: effort,
                    idempotencyKey: idempotencyKey, approve: approve, steering: steering)
                // STEERING: arm interactive approval so a tool that needs
                // permission emits a `confirm` the phone answers via
                // /api/chat/decision, instead of the turn dead-ending.
                req.httpBody = try? JSONSerialization.data(withJSONObject: body)
                do {
                    let (bytes, resp) = try await MobileTransport.bytes(for: req, session: session)
                    if let http = resp as? HTTPURLResponse, http.statusCode != 200 {
                        await interactions?.record(lifecycle, stage: "chat_stream_finished", outcome: "failed",
                                                   failureClass: MobileInteractionRecorder.failureClass(APIError.status(http.statusCode)),
                                                   reason: "stream_response_rejected")
                        continuation.finish(throwing: APIError.status(http.statusCode)); return
                    }
                    await interactions?.record(lifecycle, stage: "chat_response_started", outcome: "success")
                    let dec = JSONDecoder()
                    for try await line in bytes.lines {
                        let trimmed = line.trimmingCharacters(in: .whitespaces)
                        guard !trimmed.isEmpty, let d = trimmed.data(using: .utf8) else { continue }
                        do {
                            let ev = try dec.decode(ChatEvent.self, from: d)
                            if let sid = ev.sessionId, !sid.isEmpty { lifecycle.sessionID = sid }
                            if ev.event == "confirm", let approvalID = ev.confirmId {
                                let approval = MobileInteractionRecorder.approvalLifecycle(
                                    approvalID, sessionID: lifecycle.sessionID,
                                    turnID: idempotencyKey)
                                await interactions?.record(approval, stage: "approval_presented", outcome: "pending")
                            }
                            continuation.yield(ev)
                        } catch {
                            await interactions?.record(lifecycle, stage: "chat_event_dropped", outcome: "failed",
                                                       failureClass: "decode", reason: "malformed_stream_event")
                            // Never log the event body: streamed text and tool input can
                            // contain source code, prompts, or credentials. Byte count and
                            // the decoder error identify wire drift without copying content.
                            mobileChatLog.error("Dropped malformed chat event (\(d.count) bytes): \(error.localizedDescription, privacy: .public)")
                        }
                    }
                    await interactions?.record(lifecycle, stage: "chat_stream_finished", outcome: "success")
                    await syncInteractionEvents()
                    continuation.finish()
                } catch {
                    if Task.isCancelled || (error as? URLError)?.code == .cancelled {
                        await interactions?.record(lifecycle, stage: "chat_stream_finished", outcome: "cancelled",
                                                   failureClass: "cancelled", reason: "operator_cancelled")
                        continuation.finish()
                    } else {
                        await interactions?.record(lifecycle, stage: "chat_stream_finished", outcome: "failed",
                                                   failureClass: MobileInteractionRecorder.failureClass(error),
                                                   reason: "stream_transport_failed")
                        continuation.finish(throwing: error)
                    }
                }
            }
            // AsyncThrowingStream cancellation does not automatically own an
            // unstructured producer task. Bind the two explicitly so leaving
            // the view or pressing Stop cancels URLSession, disconnects HTTP,
            // and therefore cancels the server request context and agent.
            continuation.onTermination = { @Sendable _ in
                requestTask.cancel()
                cancellationObserver?()
            }
        }
    }

    // chatDecision answers a `confirm` event from a running approve=true turn:
    // Allow/Deny a tool call from the phone (mobile STEERING). `key` is the
    // turn's idempotency key (the decision channel), confirmID from the event.
    func chatDecision(key: String, confirmID: String, decision: String,
                      scope: String = "", pattern: String = "",
                      sessionID: String? = nil) async throws {
        if demo { return }
        let lifecycle = MobileInteractionRecorder.approvalLifecycle(
            confirmID, sessionID: sessionID, turnID: key)
        await interactions?.record(lifecycle, stage: "approval_tapped", outcome: decision, scope: scope)
        do {
            guard let url = URL(string: base + "/api/chat/decision") else { throw APIError.badURL }
            var req = URLRequest(url: url)
            req.httpMethod = "POST"
            req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            var body = ["key": key, "confirm_id": confirmID, "decision": decision, "source": "mobile"]
            if !scope.isEmpty {
                body["scope"] = scope
                body["pattern"] = pattern
            }
            req.httpBody = try? JSONSerialization.data(withJSONObject: body)
            let (_, resp) = try await MobileTransport.data(for: req)
            if let http = resp as? HTTPURLResponse, http.statusCode != 200 {
                throw APIError.status(http.statusCode)
            }
            await interactions?.record(lifecycle, stage: "approval_receipt", outcome: decision, scope: scope)
            await syncInteractionEvents()
        } catch {
            await interactions?.record(lifecycle, stage: "approval_receipt", outcome: "failed",
                                       failureClass: MobileInteractionRecorder.failureClass(error),
                                       reason: "decision_delivery_failed", scope: scope)
            throw error
        }
    }

    // Only a 202 with the exact ID is a submission receipt. Provider delivery
    // arrives on the existing stream. Never retry a lost response here.
    func chatSteer(key: String, id: String, text: String,
                   session: URLSession? = nil) async throws {
        guard MobileChatSteering.eligible(text) else { throw APIError.message("Use a bounded plain-text correction.") }
        if demo { throw APIError.status(409) } // no channel submission in demo mode
        guard let url = URL(string: base + "/api/chat/steer") else { throw APIError.badURL }
        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        request.timeoutInterval = 15
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: ["key": key, "id": id, "text": text])
        let (data, response) = try await MobileTransport.data(for: request, session: session)
        guard let http = response as? HTTPURLResponse else { throw APIError.message("Correction receipt is missing; delivery is unknown.") }
        guard http.statusCode == 202 else { throw APIError.status(http.statusCode) }
        struct Receipt: Decodable { let status: String; let id: String }
        let receipt = try JSONDecoder().decode(Receipt.self, from: data)
        guard receipt.status == "submitted", receipt.id == id else { throw APIError.message("Correction receipt does not match; delivery is unknown.") }
    }

    // pair exchanges a one-time pairing code (from a scanned QR or manual entry)
    // for a per-device token, then adopts that URL+token as the connection.
    func pair(url baseURL: String, code: String, name: String,
              pin: TransportPin? = nil, parentID: String? = nil) async throws {
        let lifecycle = MobileInteractionRecorder.lifecycle("mobile", parentID: parentID)
        await interactions?.record(lifecycle, stage: "pair_requested")
        var b = baseURL.trimmingCharacters(in: .whitespaces)
        if b.hasSuffix("/") { b.removeLast() }
        var failureClassOverride: String?
        // The one-time code is the first secret sent to this address, so the
        // pin from the QR has to be in force before the exchange, not after.
        // A failed exchange restores whatever the saved profiles say.
        if let pin, let endpoint = URL(string: b) {
            MobileTransport.pins.set(pin, for: endpoint)
        }
        var adopted = false
        defer { if !adopted { MobileTransport.pins.replaceAll(with: profiles) } }
        do {
            guard let u = URL(string: b + "/api/pair") else { throw APIError.badURL }
            var req = URLRequest(url: u)
            req.httpMethod = "POST"
            req.timeoutInterval = 15
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = try JSONSerialization.data(withJSONObject: ["code": code, "name": name])
            let (data, resp) = try await MobileTransport.data(for: req)
            guard let http = resp as? HTTPURLResponse else { throw APIError.message("No response from the server.") }
            guard http.statusCode == 200 else {
                failureClassOverride = MobileInteractionRecorder.failureClass(
                    APIError.status(http.statusCode))
                if let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                   let message = object["error"] as? String {
                    throw APIError.message(message)
                }
                throw APIError.status(http.statusCode)
            }
            let pr = try JSONDecoder().decode(PairResponse.self, from: data)
            // PairResponse.name identifies this phone in the Mac's revocation
            // list. The local connection row names the Mac endpoint instead.
            try adoptConnection(url: b, token: pr.token,
                                name: ConnectionProfileCatalog.suggestedName(for: b), pin: pin)
            adopted = true
            await interactions?.record(lifecycle, stage: "pair_finished", outcome: "success")
            await syncInteractionEvents()
        } catch {
            await interactions?.record(lifecycle, stage: "pair_finished", outcome: "failed",
                                       failureClass: failureClassOverride
                                           ?? MobileInteractionRecorder.failureClass(error),
                                       reason: "pair_exchange_failed")
            throw error
        }
    }

    // base is the normalized base URL (trailing slash stripped), exposed for the
    // chat/pair paths in this extension.
    var base: String {
        var b = baseURL.trimmingCharacters(in: .whitespaces)
        if b.hasSuffix("/") { b.removeLast() }
        return b
    }

    private func urlEscape(_ s: String) -> String {
        s.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) ?? s
    }

    // getChat is a JSON GET that decodes the mobile-parity read endpoints; a
    // dedicated JSONDecoder with ISO8601 dates (the transcript timestamps).
    // `timeout` defaults to 15s for the cheap endpoints (options/approvals/
    // inbox); sessions() passes a longer one explicitly.
    private func getChat<T: Decodable>(_ path: String, timeout: TimeInterval = 15) async throws -> T {
        guard let url = URL(string: base + path) else { throw APIError.badURL }
        var req = URLRequest(url: url)
        req.timeoutInterval = timeout
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        let (data, resp) = try await MobileTransport.data(for: req)
        guard let http = resp as? HTTPURLResponse else { throw APIError.message("No response from the server.") }
        guard http.statusCode == 200 else { throw APIError.status(http.statusCode) }
        let dec = JSONDecoder()
        dec.dateDecodingStrategy = .iso8601
        return try dec.decode(T.self, from: data)
    }

    private func reachabilityEvidence(_ state: Reachability) ->
        (outcome: String, failureClass: String?, reason: String?) {
        switch state {
        case .reachable: return ("reachable", nil, nil)
        case .unreachable: return ("unreachable", "unreachable", "transport")
        case .badToken: return ("unreachable", "authentication", "token_rejected")
        case .error: return ("failed", "response_invalid", "probe_error")
        case .unknown, .checking: return ("unknown", nil, nil)
        }
    }

    func recordReachabilityTransition(from old: Reachability, to new: Reachability) async {
        let from = reachabilityToken(old)
        let to = reachabilityToken(new)
        guard from != to else { return }
        let transitionID = "reach-\(UUID().uuidString.lowercased())"
        let lifecycle = MobileInteractionRecorder.lifecycle(
            "mobile", transitionID: transitionID)
        await interactions?.record(lifecycle, stage: "reachability_changed",
                                   outcome: to, reason: "from_\(from)")
        if new.isReachable { await syncInteractionEvents() }
    }

    private func reachabilityToken(_ state: Reachability) -> String {
        switch state {
        case .unknown: return "unknown"
        case .checking: return "checking"
        case .reachable: return "reachable"
        case .unreachable: return "unreachable"
        case .badToken: return "bad_token"
        case .error: return "error"
        }
    }

    /// Best-effort paired-device sync. Failed uploads remain in the bounded
    /// phone journal; a later successful reachability or lifecycle completion
    /// retries them. The response body contains counts only.
    private func syncInteractionEvents(session: URLSession? = nil) async {
        guard let interactions, !demo,
              let url = URL(string: base + "/api/interaction-events") else { return }
        let events = await interactions.pending()
        guard !events.isEmpty else { return }
        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        request.timeoutInterval = 15
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        guard let body = try? encoder.encode(MobileInteractionBatch(events: events)) else { return }
        request.httpBody = body
        guard let (_, response) = try? await MobileTransport.data(for: request, session: session),
              let http = response as? HTTPURLResponse, http.statusCode == 200 else { return }
        await interactions.markUploaded(events)
    }
}

private struct MobileInteractionBatch: Encodable {
    let events: [MobileInteractionEvent]
}
