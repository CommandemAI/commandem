import Foundation

// Auto-continue after ANY restart (Cmd-Q and reopen, crash, force quit, OS kill), not only the planned
// "Relaunch to update" handoff. Trigger: owner 2026-11-18, "chats don't continue after relaunching". The
// unplanned path only knew "the previous proxy was alive" (ChatInterruptedPrefs, liveness not turn state), so
// it could only show a manual Continue banner. Mechanism of the fix: the provider's own transcript says whether
// the turn was cut off, and two small durable marks say what the transcript cannot (an approval card was open,
// the owner pressed Stop). Everything else reuses the planned path's policy, countdown, Undo and disclosure.

/// Durable, per-lane marks written as things happen, read only at the next launch. Absent means neither.
enum ChatTurnGuardPrefs {
    enum Mark: String { case approval, stopped }
    private static func key(_ storageKey: String) -> String { "commandem.chatTurnGuard.\(storageKey)" }
    static func mark(for storageKey: String) -> Mark? {
        TestPrefsOverride.defaults.string(forKey: key(storageKey)).flatMap(Mark.init(rawValue:))
    }
    static func set(_ mark: Mark, for storageKey: String) {
        guard self.mark(for: storageKey) != mark else { return }
        TestPrefsOverride.defaults.set(mark.rawValue, forKey: key(storageKey))
    }
    static func clear(for storageKey: String, only mark: Mark? = nil) {
        if let mark, self.mark(for: storageKey) != mark { return }
        TestPrefsOverride.defaults.removeObject(forKey: key(storageKey))
    }
}

enum UnplannedTurnState: Equatable {
    /// The transcript shows a turn that began and did not finish.
    case cutOff
    /// The last turn ended (Claude end_turn, Codex task_complete): nothing to continue.
    case finished
    /// The transcript itself records an owner interruption.
    case ownerStopped
    case unknown
}

enum UnplannedTurnProbe {
    private static func object(_ line: String) -> [String: Any]? {
        guard line.hasPrefix("{"), let data = line.data(using: .utf8) else { return nil }
        return (try? JSONSerialization.jsonObject(with: data)) as? [String: Any]
    }

    /// `lines` are the transcript's trailing JSONL lines, oldest first.
    static func state(agent: String, lines: [String]) -> UnplannedTurnState {
        switch agent {
        case "claude":
            switch StuckTurnProbe.claude(lines: lines) {
            case .ended: return .finished
            case .unknown: return .unknown
            case .running:
                // Claude records an owner Stop as a trailing human-role "[Request interrupted by user...]".
                for line in lines.reversed() {
                    guard let o = object(line), o["type"] as? String == "user" || o["type"] as? String == "assistant",
                          let message = o["message"] as? [String: Any] else { continue }
                    guard o["type"] as? String == "user" else { break }
                    var text = message["content"] as? String ?? ""
                    if text.isEmpty {
                        text = (message["content"] as? [[String: Any]] ?? [])
                            .compactMap { $0["text"] as? String }.joined(separator: " ")
                    }
                    if text.hasPrefix("[Request interrupted by user") { return .ownerStopped }
                    break
                }
                return .cutOff
            }
        case "codex":
            switch StuckTurnProbe.codex(lines: lines) {
            case .ended: return .finished
            case .unknown: return .unknown
            case .running:
                var started = -1, aborted = -1
                for (i, line) in lines.enumerated() {
                    guard let o = object(line), o["type"] as? String == "event_msg",
                          let kind = (o["payload"] as? [String: Any])?["type"] as? String else { continue }
                    if kind == "task_started" { started = i }
                    if kind == "turn_aborted" { aborted = i }
                }
                return aborted > started ? .ownerStopped : .cutOff
            }
        case "antigravity":
            // agy's own step log (brain/<id>/.system_generated/logs/transcript.jsonl). The newest step that is not
            // a system note decides: a completed answer with no tool call ended the turn; a user message, a tool
            // call or a tool result means work was cut off. An error record proves nothing about cut-off work.
            // agy records no owner Stop here, so the durable .stopped mark is the only Stop signal.
            for line in lines.reversed() {
                guard let o = object(line), let type = o["type"] as? String else { continue }
                if type == "SYSTEM_MESSAGE" { continue }
                if type == "ERROR_MESSAGE" || o["status"] as? String == "ERROR" { return .unknown }
                if type == "PLANNER_RESPONSE" {
                    let calls = (o["tool_calls"] as? [Any]) ?? []
                    let text = (o["content"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                    return calls.isEmpty && !text.isEmpty && o["status"] as? String == "DONE" ? .finished : .cutOff
                }
                return type == "USER_INPUT" || type == "GENERIC" ? .cutOff : .unknown
            }
            return .unknown
        case "grok":
            // Grok Build's chat_history.jsonl (one record per message, reasoning records between). The newest
            // record that is not reasoning or a synthetic system reminder decides: an assistant message with text
            // and no tool call is the finished answer; a real user message, a tool call or a tool result means work
            // was cut off. Anything else proves nothing, so it is unknown and nothing is resent.
            for line in lines.reversed() {
                guard let o = object(line), let type = o["type"] as? String else { continue }
                switch type {
                case "reasoning", "system": continue
                case "user":
                    if o["synthetic_reason"] is String { continue }
                    return .cutOff
                case "tool_result": return .cutOff
                case "assistant":
                    let calls = o["tool_calls"]
                    let hasCalls = (calls as? [Any]).map { !$0.isEmpty } ?? ((calls as? String).map { !$0.isEmpty && $0 != "[]" } ?? false)
                    if hasCalls { return .cutOff }
                    let text = (o["content"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                    return text.isEmpty ? .unknown : .finished
                default: continue
                }
            }
            return .unknown
        case "gemini":
            // Gemini CLI's saved session (~/.gemini/tmp/<project>/chats/session-*.jsonl): one record per message,
            // plus $set bookkeeping. A model message with text and no tool call is the finished answer; a user
            // message or a tool step means work was cut off. The CLI records no owner Stop and no approval, so
            // the durable marks are the only Stop and approval signals. A rewind, an empty reply or an
            // unreadable tail proves nothing, so it is unknown and nothing is resent.
            var decided: UnplannedTurnState?
            for line in lines.reversed() {
                guard let o = object(line) else { continue }
                if o["$rewindTo"] != nil { return .unknown }
                guard decided == nil, let type = o["type"] as? String else { continue }
                switch type {
                case "user": decided = .cutOff
                case "gemini":
                    if !((o["toolCalls"] as? [Any]) ?? []).isEmpty { decided = .cutOff; break }
                    // The CLI writes a string; a list of {"text"} parts is accepted too.
                    var text = o["content"] as? String ?? ""
                    if text.isEmpty { text = (o["content"] as? [[String: Any]] ?? []).compactMap { $0["text"] as? String }.joined() }
                    decided = text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? .unknown : .finished
                default: continue // info, warning, error notes do not decide
                }
            }
            return decided ?? .unknown
        default: return .unknown
        }
    }
}

/// Where a Codex lane's rollouts live: the session's own account's CODEX_HOME, resolved the way the app launches it
/// (the profile's `home` in `<support>/codex_accounts.json`). The default account uses $CODEX_HOME or ~/.codex.
/// A named account whose profile or directory is unavailable is `.unavailable`: it never falls back to the default
/// account's files (a different account's rollout must not decide this lane's turn state).
enum CodexSessionsRoot {
    enum Resolution: Equatable { case root(URL), unavailable }

    static func resolve(account: String?, support: URL, home: URL, environment: [String: String]) -> Resolution {
        let name = (account ?? "").trimmingCharacters(in: .whitespaces)
        if name.isEmpty || name.caseInsensitiveCompare("default") == .orderedSame {
            let custom = (environment["CODEX_HOME"] ?? "").trimmingCharacters(in: .whitespaces)
            let base = custom.isEmpty ? home.appendingPathComponent(".codex", isDirectory: true) : URL(fileURLWithPath: custom, isDirectory: true)
            return .root(base.appendingPathComponent("sessions", isDirectory: true))
        }
        struct Registry: Decodable { struct Profile: Decodable { var name: String; var home: String }; var profiles: [Profile] }
        guard let data = try? Data(contentsOf: support.appendingPathComponent("codex_accounts.json")),
              let registry = try? JSONDecoder().decode(Registry.self, from: data),
              let profile = registry.profiles.first(where: { $0.name == name }),
              profile.home.hasPrefix("/") else { return .unavailable }
        var isDirectory: ObjCBool = false
        guard FileManager.default.fileExists(atPath: profile.home, isDirectory: &isDirectory), isDirectory.boolValue else {
            return .unavailable
        }
        return .root(URL(fileURLWithPath: profile.home, isDirectory: true).appendingPathComponent("sessions", isDirectory: true))
    }
}

/// Finds the provider transcript for one lane's session and classifies it. Pure over its inputs (no app state),
/// so the account rules are testable with fixture directories.
enum UnplannedTurnLocator {
    static func state(agent: String, account: String?, session: String, support: URL, home: URL,
                      environment: [String: String]) -> UnplannedTurnState {
        let url: URL?
        switch agent {
        // Grok: <GROK_HOME or ~/.grok>/sessions/<encoded cwd>/<id>/chat_history.jsonl. No transcript, no verdict:
        // a lane without end-event evidence is unknown, never assumed cut off (that looped, 2026-12-08).
        case "grok": url = StuckTurnLocator.grokTranscript(sessionID: session, home: home, environment: environment)
        case "claude": url = StuckTurnLocator.claudeTranscript(sessionID: session, home: home)
        case "antigravity": url = StuckTurnLocator.antigravityTranscript(sessionID: session, home: home)
        case "gemini": url = StuckTurnLocator.geminiSession(sessionID: session, home: home)
        default:
            switch CodexSessionsRoot.resolve(account: account, support: support, home: home, environment: environment) {
            case .root(let sessions): url = StuckTurnLocator.codexRollout(sessionID: session, sessionsRoot: sessions)
            case .unavailable: url = nil   // never fall back to another account's rollouts
            }
        }
        return url.map { UnplannedTurnProbe.state(agent: agent, lines: StuckTurnProbe.tail(of: $0)) } ?? .unknown
    }
}

enum UnplannedResumePolicy {
    /// The one list of agents whose cut-off turn can be resumed (policy and the chat's own gate share it).
    static let resumableAgents: Set<String> = ["claude", "codex", "antigravity", "gemini", "grok"]
    enum Skip: String, Equatable {
        case turnFinished, ownerStopped, approvalPending, transcriptUnknown, unsupportedAgent, noSession
    }
    enum Outcome: Equatable {
        case none(Skip)
        /// The planned path's own decision (auto send after the undo window, or the setting-off offer).
        case policy(RelaunchResumeDecision)
    }

    /// First "never" wins. The planned-path policy decides the rest, so the setting, quota, privacy,
    /// owner-sent and already-resumed rules are one set of rules for both paths.
    ///
    /// `workInFlight` is the journal's fact that the lane had work in flight when the app quit (a squadron claim,
    /// an undelivered note, a cut-off turn). A transcript that reads `finished` or `unknown` cannot veto that:
    /// the idle-with-claim lane and the unreadable-transcript lane both continue. An owner Stop, an open approval
    /// card and every planned-path rule below still win.
    static func decide(agent: String, session: String?, state: UnplannedTurnState, mark: ChatTurnGuardPrefs.Mark?,
                       facts: RelaunchResumeFacts, workInFlight: Bool = false) -> Outcome {
        guard UnplannedResumePolicy.resumableAgents.contains(agent) else { return .none(.unsupportedAgent) }
        guard let session, !session.isEmpty else { return .none(.noSession) }
        if mark == .stopped { return .none(.ownerStopped) }
        if mark == .approval { return .none(.approvalPending) }
        switch state {
        case .finished: if !workInFlight { return .none(.turnFinished) }
        case .ownerStopped: return .none(.ownerStopped)
        case .unknown: if !workInFlight { return .none(.transcriptUnknown) }
        case .cutOff: break
        }
        var f = facts
        f.interrupted = true
        return .policy(RelaunchResumePolicy.decide(f))
    }
}

@MainActor extension CommandemChat {
    /// Mirrors "an approval card is open" into a durable mark, so a restart can tell a turn that was waiting on
    /// the owner from one that was running.
    func syncApprovalTurnGuard() {
        guard let key = unsentStorageKey else { return }
        let open = pendingConfirm != nil || pendingPlan != nil || flaggedTurn != nil
        if open {
            approvalGuardWasOpen = true
            ChatTurnGuardPrefs.set(.approval, for: key)
        } else if approvalGuardWasOpen {
            // Only a card that was open IN THIS PROCESS and closed clears the mark. Trigger (your-day F3, 2026-11-19,
            // TURN-GUARD log): a fresh controller after a restart assigns nil to these properties while it starts,
            // which wiped the previous run's mark before the unplanned-resume decision read it, so an
            // approval-pending turn was auto-continued.
            approvalGuardWasOpen = false
            ChatTurnGuardPrefs.clear(for: key, only: .approval)
        }
    }

    /// Called once per marked lane when its session is live again after a restart. Reads the transcript off the
    /// main thread, then applies the same rules, countdown, Undo and disclosure as the planned relaunch.
    func beginUnplannedResume() {
        guard LiveChatRelaunchRecovery.active?.ownsAdmiralLaunchWake(for: self) != true else { return }
        guard let agent = startedAccount?.agent, let key = unsentStorageKey else { return }
        let prefKey = registryPreferenceKey.isEmpty ? nil : registryPreferenceKey
        let session = sessionID ?? ChatLiveSessionPrefs.id(for: registryProject, agent: agent, preferenceKey: prefKey)
            ?? (agent == "gemini" ? GeminiPendingSessionPrefs.resumable(for: registryProject, preferenceKey: prefKey) : nil)
        let owner = generation
        let home = FileManager.default.homeDirectoryForCurrentUser
        let account = startedAccount?.account
        let support = ThemeStore.supportDir
        let environment = ProcessInfo.processInfo.environment
        Task { @MainActor [weak self] in
            var state = UnplannedTurnState.unknown
            if let session, !session.isEmpty, UnplannedResumePolicy.resumableAgents.contains(agent) {
                state = await Task.detached(priority: .utility) {
                    UnplannedTurnLocator.state(agent: agent, account: account, session: session,
                                               support: support, home: home, environment: environment)
                }.value
            }
            self?.applyUnplannedResume(state: state, session: session, key: key, generation: owner)
        }
    }

    @discardableResult
    func applyUnplannedResume(state: UnplannedTurnState, session: String?, key: String, generation owner: Int,
                              now: Date = Date(), workInFlight: Bool? = nil) -> UnplannedResumePolicy.Outcome? {
        guard generation == owner, let agent = startedAccount?.agent else { return nil }
        let enabled = AdmiralTab.isTab(namespace: registryPreferenceKey)
            || RelaunchResumePrefs.enabled(TestPrefsOverride.defaults)
        let outcome = UnplannedResumePolicy.decide(
            agent: agent, session: session, state: state, mark: ChatTurnGuardPrefs.mark(for: key),
            facts: relaunchResumeFacts(interrupted: true, enabled: enabled),
            workInFlight: workInFlight ?? relaunchWorkInFlightAtLaunch)
        // The mark was this launch's to read; consumed, so it cannot veto an unrelated later restart.
        ChatTurnGuardPrefs.clear(for: key, only: .approval)
        ChatTrace.note("UNPLANNED-RESUME \(traceProject) agent=\(agent) state=\(state) outcome=\(outcome)")
        if AdmiralTab.isTab(namespace: registryPreferenceKey), outcome == .none(.turnFinished),
           relaunchResume == nil {
            interruptedNotice = false
        }
        guard case .policy(.autoSend) = outcome, let session, !busy, canAcceptNamedAnnounce,
              sessionID == nil || sessionID == session,
              !KillSentinel.active, relaunchContinuationGeneration != generation else { return outcome }
        relaunchContinuationGeneration = generation
        unplannedResumeGeneration = generation
        let countdown = RelaunchResumeCountdown(startedAt: now)
        relaunchResumeCountdown = countdown
        relaunchResume = .pending(deadline: countdown.deadline)
        interruptedNotice = true
        probeLog("scheduled", .restartContinue, "in=\(Int(countdown.window))s planned=false")
        let ownerGeneration = generation
        Task { @MainActor [weak self] in
            let wait = countdown.deadline.timeIntervalSinceNow
            if wait > 0 { try? await Task.sleep(for: .seconds(wait)) }
            await self?.runRelaunchResumeFire(session: session, generation: ownerGeneration)
        }
        return outcome
    }
}
