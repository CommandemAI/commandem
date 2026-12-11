import AppKit
import Darwin
import Foundation
import Observation
import SwiftUI

// CommandemChat is the bidirectional transport for the window's Chat
// pane: the streaming sibling of CommandemStream. It spawns
// `commandem chat <project>`, parses the ChatEvent NDJSON the Go proxy
// emits, and writes user turns back to the subprocess stdin.
//
// Doctrine, same as everywhere else in this shell: NO chat logic
// lives here. The Go proxy (internal/agents) owns the claude session,
// the safety floor (denylist/budget/quota lock), and the session
// state. This class is a pure renderer + keystroke pipe — it never
// parses claude's wire schema (only commandem's stable ChatEvent), and
// it cannot widen what the agent may do.
// @Observable (not ObservableObject): PER-PROPERTY observation tracking. The
// five freezes all shared one amplifier -- object-grained invalidation: with
// @ObservedObject, EVERY one of this class's ~24 published writes re-evaluated
// every observing view (pane, transcript, tab bar) regardless of what their
// bodies read. The 14-agent investigation measured the consequence: live
// tool/message events publish at event rate outside the streaming throttle,
// so a large conversation re-evaluated its O(500)-scan transcript ~45x/s.
// With @Observable, a view re-evaluates ONLY when a property its body READS
// changes -- which contains every invalidation source, including ones not yet
// discovered, structurally. (macOS 14 floor already required; no code
// subscribed to objectWillChange or projected publishers -- verified before
// the migration.)
@Observable
@MainActor
final class CommandemChat {
    // Finalized turns, oldest first.
    var messages: [ChatMessage] = [] {
        didSet {
            syncMessageDerived()
            #if DEBUG
            messagesObserverForTesting?(messages)
            #endif
        }
    }
    #if DEBUG
    @ObservationIgnored var messagesObserverForTesting: (([ChatMessage]) -> Void)?
    #endif

    // Cheap, SEPARATELY-tracked derivations of `messages`, for views that need a
    // fact ABOUT the transcript but must not subscribe to the whole array.
    //
    // WHY (a measured 98%-CPU storm): CommandemChat is @Observable, so reading
    // `chat.messages` in a body subscribes that body to EVERY streamed flush.
    // The composer's `commandMenu` did exactly that (`chat.messages.isEmpty`),
    // and a SwiftUI `Menu` builds its content EAGERLY -- so all four Pickers
    // (AppKitPopUpAdaptor, each doing uncached CFBundle localized/AX-label
    // lookups) were rebuilt at flush rate, times every live chat pane. These
    // flags flip only at turn boundaries, so reading them is nearly free.
    // Nil is an older backend. Only its established Claude actions are assumed.
    private(set) var adapterCapabilities: [String]?
    private(set) var capabilityProvider: String?
    /// Image input an ACP peer negotiated after `initialize` (Grok, configured
    /// ACP, watched Gemini): the engine publishes it as a session-scoped
    /// {"event":"capabilities","images_available":bool} (internal/agents
    /// acp_peer_images.go) because the hello cannot know it. nil = nothing
    /// negotiated, so only the static hello list applies. A hello clears it.
    private(set) var negotiatedImages: Bool?
    private var negotiatedImagesSession: String?

    /// Peers whose image support is negotiated per session, after the first
    /// send. While that answer is unknown, staging and sending are allowed
    /// (the server falls back to text or declines in plain words).
    nonisolated static func negotiatesImages(_ provider: String) -> Bool {
        provider.hasPrefix("acp:") || provider == "grok" || provider == "gemini"
    }

    /// Shown when an image-only send was declined and nothing was sent.
    static let imageOnlyDeclinedNotice = "This agent does not accept images, so nothing was sent."

    /// Takes back the in-flight turn that carried an image when the server
    /// refused it with blocked_send: the text and images return to the
    /// composer. Keyed on the pending image, never on the message prose.
    private func restoreDeclinedImageTurn() -> Bool {
        guard busy || loading,
              let index = messages.lastIndex(where: { $0.role == "user" && !$0.historical }),
              let turn = sentTurns[messages[index].id], !turn.images.isEmpty else { return false }
        messages.remove(at: index)
        pendingImages = turn.images
        if !turn.text.isEmpty { pendingDraft = turn.text }
        noticeOccurrence = ChatNoticeOccurrence(text: Self.imageOnlyDeclinedNotice, category: nil)
        loading = false
        streamingBuf = ""; thinkingBuf = ""; flushRender()
        busy = false
        pendingConfirm = nil
        clearSteering()
        advanceQueue()
        return true
    }

    /// Plain-words reason shown when the peer declined images.
    static let imagesDeclinedNotice = "This agent declined images, so nothing was attached. Send the text, or switch to an agent that takes images."

    /// Live model switch (proxy `set_model`, internal/agents/chat_setmodel.go).
    /// Requires an EXPLICIT capability: unlike the established Claude actions,
    /// an older proxy without it must keep the restart path.
    var supportsLiveModelSwitch: Bool {
        capabilityProvider == "claude" && adapterCapabilities?.contains("set_model") == true
    }
    @ObservationIgnored private var modelSwitchWaiters: [String: CheckedContinuation<Bool, Never>] = [:]

    /// Asks the running claude process to switch models between turns and
    /// waits for claude's own confirmation (claude applies set_model
    /// asynchronously, so the routed turn must not be written before the ack).
    /// false on any refusal, error, timeout, or teardown -- the caller then
    /// falls back to the restart path, so a failed switch never loses a turn.
    func liveSwitchModel(_ model: String, timeoutSeconds: Double = 8) async -> Bool {
        guard !busy, modelSwitchWaiters.isEmpty, let stdin, process?.isRunning == true, supportsLiveModelSwitch else { return false }
        let id = UUID().uuidString
        guard var line = try? JSONSerialization.data(
            withJSONObject: ["type": "set_model", "model": model, "id": id]) else { return false }
        line.append(0x0A)
        return await withCheckedContinuation { cont in
            modelSwitchWaiters[id] = cont
            let fh = stdin
            stdinQueue.async { try? fh.write(contentsOf: line) }
            Task { @MainActor [weak self] in
                try? await Task.sleep(nanoseconds: UInt64(timeoutSeconds * 1_000_000_000))
                self?.resolveModelSwitch(id, ok: false)
            }
        }
    }

    func resolveModelSwitch(_ id: String, ok: Bool) {
        guard let cont = modelSwitchWaiters.removeValue(forKey: id) else { return }
        cont.resume(returning: ok)
    }

    func supportsAction(_ action: String, agent: String) -> Bool {
        if action == "images", capabilityProvider == agent {
            if let negotiatedImages { return negotiatedImages }
            if Self.negotiatesImages(agent) { return true }
        }
        if capabilityProvider == agent, let adapterCapabilities {
            return adapterCapabilities.contains(action)
        }
        return agent.isEmpty || agent == "claude"
    }

    // Missing/old capability metadata never enables a new wire control. Only
    // plain human corrections target the running turn; task-shaped payloads
    // keep their original queued semantics.
    func codexSteeringControl(busy: Bool, auto: Bool, text: String,
                              images: [String], wire: String?, roadmapRef: String?,
                              messageID: UUID) -> [String: String]? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard busy, !auto, !trimmed.isEmpty, capabilityProvider == "codex",
              adapterCapabilities?.contains("steer") == true,
              images.isEmpty, wire == nil, (roadmapRef ?? "").isEmpty,
              !trimmed.hasPrefix("/") else { return nil }
        return ["type": "steer", "id": messageID.uuidString]
    }

    private(set) var hasMessages = false
    private(set) var lastVisibleRole = "" // role of the newest non-historical, non-system message
    // Terminal live-response boundary for optional speech playback. This is
    // deliberately separate from `messages`: replay and streaming mutations
    // must never make an old or partial response speak unexpectedly.
    private(set) var completedResponseText = ""
    private(set) var completedResponseSerial = 0
    @ObservationIgnored private var completedResponseMessageID: UUID?

    private func syncMessageDerived() {
        let has = !messages.isEmpty
        if hasMessages != has { hasMessages = has }
        // Reverse scan, but the match is virtually always the last element, so
        // this is O(1) in practice -- cheap enough for every mutation.
        var role = ""
        for m in messages.reversed() where !m.historical && m.role != "system" {
            role = m.role
            break
        }
        if lastVisibleRole != role { lastVisibleRole = role }

        // Cache the transcript's O(n) derivations HERE, on mutation, instead
        // of recomputing them in the body.
        //
        // The transcript body was doing FOUR full passes over up to 500
        // messages on EVERY render -- displayedMessages, hiddenHistoryCount,
        // a contains(where:) scan, and userIndexByID, which also ALLOCATES a
        // dictionary and hashes every user message. During a turn the body
        // re-renders constantly, so that work ran over and over to produce an
        // answer that only changes when `messages` does. Computing it on
        // mutation makes it once-per-change instead of once-per-frame.
        var idx: [UUID: Int] = [:]
        var n = 0
        for m in messages where m.role == "user" {
            n += 1
            idx[m.id] = n
        }
        userIndexByID = idx
    }

    nonisolated static func completedAssistantMessage(
        in messages: [ChatMessage]
    ) -> ChatMessage? {
        guard let userIndex = messages.lastIndex(where: {
            $0.role == "user" && !$0.historical
        }), userIndex + 1 < messages.endIndex else { return nil }
        return messages[(userIndex + 1)...].last(where: {
            $0.role == "assistant" && !$0.historical
                && !$0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        })
    }

    nonisolated static func completedAssistantText(
        in messages: [ChatMessage]
    ) -> String? {
        completedAssistantMessage(in: messages)?.text
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// A mergeable "queued burst": 2+ trailing, CONSECUTIVE queued user turns
    /// -- no assistant reply (and no steering delivery) between them -- the
    /// same shape enterQuotaHold/freezeQueuedIntoHold already treats as one
    /// held episode, whether it's still forming (live-busy queueing) or
    /// already frozen (a quota hold). Scans from the end of `messages`; the
    /// first message that ISN'T a queued, non-steering user turn ends the
    /// run, so an interleaved assistant reply (or the active in-flight send,
    /// which is never itself queued) naturally stops the scan. Returns nil
    /// below two messages -- there is nothing to offer combining.
    nonisolated static func mergeableQueuedBurst(
        in messages: [ChatMessage]
    ) -> [ChatMessage]? {
        var burst: [ChatMessage] = []
        for m in messages.reversed() {
            guard m.role == "user", m.queued, !m.steering else { break }
            burst.append(m)
        }
        guard burst.count >= 2 else { return nil }
        return burst.reversed()
    }

    /// Combines a mergeable burst's texts into ONE order-preserving message.
    /// Delimiter convention: each original send becomes a numbered line
    /// ("1. ...", "2. ...", ...) separated by a blank line, so multiple
    /// asks stay visually distinguishable on the far side even when one of
    /// them is itself multi-line. `burst` is expected oldest-first, the
    /// shape `mergeableQueuedBurst` returns.
    /// The kind of a per-spawn session-start disclosure, or nil for any other
    /// system line. Keyed by KIND, not exact text: the large-session line
    /// carries a size that drifts ("64 MB" -> "65 MB"), the ledger line a
    /// fact count. Pure; unit-tested.
    nonisolated static func sessionStartDisclosureKey(_ text: String) -> String? {
        if text.hasPrefix("Resuming a large session") { return "large-session" }
        if text.hasPrefix("Restored ") && text.contains("re-seed ledger") { return "reseed-ledger" }
        return nil
    }

    nonisolated static func combinedBurstText(_ burst: [ChatMessage]) -> String {
        numberedCombination(burst.map(\.text))
    }

    /// One numbered list from several sends. A send that OPENS with its own
    /// top-level numbered list contributes each of its items rather than
    /// being wrapped as one item -- owner report 2026-09-27: combining
    /// "1. a\n\n2. b" with "c" produced "1. 1. a / 2. b / 2. c" (a doubled
    /// marker and a repeated 2). Everything is renumbered 1..n.
    nonisolated static func numberedCombination(_ texts: [String]) -> String {
        var items: [String] = []
        for text in texts {
            let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
            let lines = t.components(separatedBy: "\n")
            guard let first = lines.first, listItemBody(first) != nil else {
                items.append(t)
                continue
            }
            var current: [String] = []
            func flush() {
                let item = current.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
                if !item.isEmpty { items.append(item) }
            }
            for line in lines {
                if let body = listItemBody(line) {
                    flush()
                    current = [body]
                } else {
                    current.append(line)
                }
            }
            flush()
        }
        return items.enumerated()
            .map { i, item in "\(i + 1). \(item)" }
            .joined(separator: "\n\n")
    }

    /// The text after a column-0 "N. " / "N) " list marker, else nil.
    /// Indented markers are nested items and stay inside their parent.
    nonisolated static func listItemBody(_ line: String) -> String? {
        guard let r = line.range(of: #"^[0-9]{1,3}[.)][ \t]+"#, options: .regularExpression) else {
            return nil
        }
        return String(line[r.upperBound...])
    }

    /// 1-based ordinal of each user message, by id (for "edit & rewind to
    /// here"). Maintained on mutation; see syncMessageDerived.
    private(set) var userIndexByID: [UUID: Int] = [:]


    // TouchedFile: one file a tool touched this session, for the "files
    // mentioned in chat" surface (the gap VS Code's Claude chat handles
    // poorly). `edited` distinguishes an edit-class tool (Edit/Write/
    // NotebookEdit/MultiEdit) from a read-only Read.
    struct TouchedFile: Identifiable, Hashable {
        var path: String
        var edited: Bool
        var id: String { path }
        var name: String { (path as NSString).lastPathComponent }
    }
    // Files touched this session, MOST RECENT FIRST, deduped by path.
    // Maintained INCREMENTALLY (recordTouchedFile) as tool events arrive,
    // never scanned per render -- so the pane can read it storm-safely
    // (@Observable: this changes only when a new file is touched).
    private(set) var filesTouched: [TouchedFile] = []

    // Tools that MODIFY a file (vs Read, which only views it).
    private static let editingTools: Set<String> =
        ["Edit", "Write", "NotebookEdit", "MultiEdit"]

    // recordTouchedFile folds one tool's file path into filesTouched: moves an
    // existing path to the front (OR-ing in `edited`), else prepends it.
    /// Coalesced count for the PANE to read. ChatPaneView.body read
    /// filesTouched.isEmpty/.count directly, and under @Observable a read
    /// IS a subscription -- so every tool event in a burst (an agent turn
    /// does 10-30 Read/Edit calls) re-evaluated the ENTIRE chat pane,
    /// rebuilding the composer's Picker-bearing Menus. The 2026-08-02
    /// freeze capture (pane=detail:Chat, 5.5s while typing) shows exactly
    /// that: 2,153 sizeThatFits + 394 samples in
    /// PlatformItemList.Item.accessibilityEffectiveText, the menu AX-label
    /// resolution the render doctrine names as the storm class. This
    /// scalar changes far less often than the array does.
    private(set) var filesTouchedCount = 0

    func recordTouchedFile(_ path: String, tool: String) {
        guard !path.isEmpty else { return }
        let edited = Self.editingTools.contains(tool)
        if let i = filesTouched.firstIndex(where: { $0.path == path }) {
            let wasEdited = filesTouched[i].edited
            filesTouched.remove(at: i)
            filesTouched.insert(TouchedFile(path: path, edited: wasEdited || edited), at: 0)
        } else {
            filesTouched.insert(TouchedFile(path: path, edited: edited), at: 0)
        }
        // GUARDED. @Observable publishes on every write with no equality check
        // of its own, so the unconditional assign invalidated ChatPaneView (which
        // reads this count) on EVERY tool event -- including the common case of
        // re-touching a file already in the list, where the count did not move.
        // An agent turn re-reads the same handful of files constantly, so this
        // is most tool events during a run.
        if filesTouchedCount != filesTouched.count {
            filesTouchedCount = filesTouched.count
        }
    }

    // rebuildFilesTouched recomputes the list from a message array (used when a
    // whole transcript is restored from cache -- a one-off scan, not per render).
    // Walks oldest->newest and records each, so the final order is most-recent-first.
    func rebuildFilesTouched(from msgs: [ChatMessage]) {
        filesTouched = []
        for m in msgs where m.role == "tool" && !m.filePath.isEmpty {
            recordTouchedFile(m.filePath, tool: m.toolName)
        }
    }
    // The in-progress assistant message assembled from token deltas;
    // shown live, then committed to `messages` on the final message.
    var streaming: String = ""
    // Live extended-thinking reasoning (claude's thinking_delta). Shown
    // as a distinct dimmed bubble so the user sees the command IS being
    // processed during the long pre-answer reasoning phase. Cleared the
    // moment the real answer / a tool call / the turn boundary begins.
    var thinking: String = ""
    // Provider identity for BOTH live and settled thinking normalization. The
    // requested agent seeds it before launch; hello replaces it with the
    // actual adapter identity. This keeps Codex's Markdown-boundary repair
    // from rewriting Claude/Gemini/Antigravity/local text.
    private(set) var thinkingProvider: String = "claude"
    var connected: Bool = false
    // True from spawn until the proxy's `ready` boundary (process
    // launch + connect + any resumed-transcript replay). Drives the
    // initial loading animation — distinct from `busy` (a live turn
    // in flight). Cleared on ready / first content / error / stop.
    var loading: Bool = false
    // A turn is in flight. The didSet stamps turnStartedAt on the
    // false->true edge and clears it when the turn ends, so the UI can show a
    // live elapsed counter -- the difference between "claude is thinking
    // silently" (Opus 4.8 hides thinking text, so a real turn looks like dead
    // air) and "the indicator is stuck" (a missed result event / a turn blocked
    // on a confirm) is otherwise invisible. The counter never falsely clears
    // busy; it just makes the wait honest so you know when to Stop.
    var busy: Bool = false {
        didSet {
            if oldValue != busy {
                updateRelaunchGuardInventory()
                if oldValue && !busy {
                    // Bind the queued collection to THIS turn-end edge. A
                    // replacement proxy may exist before the task first runs.
                    let idleProcess = process
                    let idleGeneration = generation
                    let idleRevision = relaunchIdleStateRevision
                    Task { @MainActor [weak self] in
                        guard let self, self.process === idleProcess,
                              self.generation == idleGeneration,
                              self.relaunchIdleStateRevision == idleRevision else { return }
                        _ = await self.recordRelaunchIdleBaseline()
                    }
                }
                composerRecallActivityEpoch &+= 1
                laneLifecycle?.observedBusy(busy)
            }
            if busy && !oldValue {
                latestTurnReplyForInfo = nil
                turnStartedAt = Date()
                lastTurnStartedAt = turnStartedAt
                lastRealTurnAt = turnStartedAt
                lastStreamEventAt = Date()
                startStuckTurnWatchdog()
            }
            else if !busy {
                latestTurnReplyForInfo = nil
                turnStartedAt = nil
                stuckWatchTask?.cancel(); stuckWatchTask = nil
            }
            if busy != oldValue { LiveChatRelaunchRecovery.active?.observed(self) }
            // Capture a completed turn while its process still owns the tab.
            // The quit callback can synchronously stop it and finish the journal.
            if !busy { busyClearedForQuit?() }
        }
    }
    // When the current turn started (nil when idle). Drives the elapsed counter.
    var turnStartedAt: Date? = nil
    // The start of the newest turn, kept after it ends. The diff pane's "Last
    // turn" scope reads it; it is never observed by a view.
    @ObservationIgnored var lastTurnStartedAt: Date?
    // Stuck-turn safety net (StuckTurnRecovery.swift): plain stamps, never observed by a view.
    @ObservationIgnored var lastStreamEventAt = Date()
    @ObservationIgnored var stuckWatchTask: Task<Void, Never>?
    @ObservationIgnored var stuckProbeInFlight = false
    @ObservationIgnored var stuckRecoveredTurn: Date?
    // Probes (ChatProbes.swift). `probeNotice` is the one line the chat shows; the rest are plain state.
    var probeNotice: ProbeNotice?
    var probeOverride: ProbePrefs.ChatOverride?
    @ObservationIgnored var probeLedger = ProbeLedger()
    @ObservationIgnored var probePending: (text: String, reason: ChatAutomaticReason, id: UUID)?
    @ObservationIgnored var probeTask: Task<Void, Never>?
    @ObservationIgnored var probeOwnerSends = 0
    @ObservationIgnored var probeEpisodeOwnerSends = 0
    @ObservationIgnored var probeErrorSettled = false
    @ObservationIgnored var probeSendForTesting: ((String, ChatAutomaticReason) -> Void)?
    // In-memory notice publication stamps, read only by the notice adapter.
    // These eight bounded counters are not preferences and are never token state.
    private(set) var noticeOccurrenceRevisions = ChatNoticeOccurrenceRevisions()
    /// The proxy's classification of the current `lastError`, when it sent one.
    var lastErrorClass: ChatErrorClassVocab?
    var lastError: String? = nil {
        didSet {
            if lastError == nil { lastErrorClass = nil }
            if lastError != nil { noticeOccurrenceRevisions.published(.lastError) }
            else if oldValue != nil { noticeOccurrenceRevisions.cleared(.lastError) }
        }
    }
    /// A side effect the owner asked for (rewind, branch) failed. Shown in the
    /// alert dock until dismissed; successes stay a brief toast.
    var actionFailure: String?
    private(set) var privacyIssue: ChatPrivacyIssueOccurrence?
    private(set) var privacyOverrideUse: ChatPrivacyOverrideUse?
    @ObservationIgnored private var privacyOwnerClientGeneration: Int?
    @ObservationIgnored private weak var recoveryInbox: PrivacyRecoveryInboxStore?
    @ObservationIgnored private var recoveryLifetime: PrivacyRecoveryInboxStore.LifetimeToken?
    @ObservationIgnored private var recoveryRegistration: PrivacyRecoveryInboxStore.Registration?
    @ObservationIgnored private var recoveryEpochRetention: PrivacyRecoveryDescriptor.Retention?
    @ObservationIgnored private var recoveryEpochProject: String?
    #if DEBUG
    var recoveryRegistrationForTesting: PrivacyRecoveryInboxStore.Registration? { recoveryRegistration }
    #endif

    var recoveryCoverageWarning: String? {
        guard let recoveryInbox, let recoveryLifetime else { return nil }
        return recoveryInbox.coverageWarning(for: recoveryLifetime)
    }

    func bindPrivacyRecoveryInbox(_ store: PrivacyRecoveryInboxStore) {
        guard recoveryInbox !== store else { return }
        endRecoveryLifetime(reason: "owner-changed")
        recoveryInbox = store
        recoveryLifetime = store.openLifetime()
    }

    /// Register before any process starts or startup refusal can be handled.
    /// Retention comes from these captured launch arguments, never hello's
    /// resettable incognitoActive value.
    func beginRecoveryStream(project: String, privacyMode: PrivacyMode) {
        guard let recoveryInbox else { return }
        let retention: PrivacyRecoveryDescriptor.Retention = privacyMode.usesEphemeralRetention ? .ephemeral : .standard
        if (recoveryEpochRetention == .ephemeral && retention == .standard)
            || (recoveryEpochProject != nil && recoveryEpochProject != project) {
            endRecoveryLifetime(reason: "private-epoch-ended")
        }
        if recoveryLifetime == nil { recoveryLifetime = recoveryInbox.openLifetime() }
        retireRecoveryStream()
        if let recoveryLifetime {
            recoveryRegistration = recoveryInbox.register(recoveryLifetime, project: project, retention: retention)
        }
        recoveryEpochRetention = retention
        recoveryEpochProject = project
    }

    func retireRecoveryStream() {
        if let recoveryRegistration { recoveryInbox?.retire(recoveryRegistration) }
        recoveryRegistration = nil
    }

    /// Confirmed close/purge/epoch end is distinct from Stop and EOF.
    func endRecoveryLifetime(reason: String) {
        for child in mentionTurns.values { child.endRecoveryLifetime(reason: reason) }
        if let recoveryLifetime { recoveryInbox?.endLifetime(recoveryLifetime) }
        recoveryLifetime = nil
        recoveryRegistration = nil
        recoveryEpochRetention = nil
        recoveryEpochProject = nil
    }


    func dismissPrivacyOverrideUse(id: String) {
        guard privacyOverrideUse?.id == id else { return }
        privacyOverrideUse = nil
    }

    // The same eligibility decision drives both the disabled action and its
    // visible explanation. These reasons confer no permission or retry authority.
    var projectPrivacyOwnerSessionUnavailableReason: String? {
        if busy {
            return "Wait for the current reply to finish, or use Stop. Then start with the project privacy override and resend your correction."
        }
        if isMentionTurn {
            return "Project privacy overrides belong to the project's main chat, not a mentioned agent. Open the main project chat to continue."
        }
        if transportDir != nil {
            return "This chat is attached to a background session. Project privacy overrides are not available in this chat."
        }
        guard let args = lastStartArgs else {
            return "Start a local project chat before enabling its project privacy override."
        }
        guard args.commandemPath != nil else {
            return "The local Commandem connection is unavailable. A project privacy override session cannot start here yet."
        }
        guard ["claude", "codex", "gemini"].contains(args.agent) else {
            return "This provider does not support project privacy override sessions."
        }
        guard !ChatTransportPrefs.eligible(agent: args.agent, privacyMode: args.privacyMode) else {
            return "This chat uses shared sessions. Project privacy overrides are not supported on that connection."
        }
        return nil
    }

    var canStartProjectPrivacyOwnerSession: Bool {
        projectPrivacyOwnerSessionUnavailableReason == nil
    }

    // Only the named owner action calls this. No consent state survives into
    // StartArgs, automatic retries, attached sessions or mention children.
    func startProjectPrivacyOwnerSession() {
        guard canStartProjectPrivacyOwnerSession, let args = lastStartArgs else {
            notice = "Project privacy overrides require an idle local stdio chat with a current Commandem CLI."
            return
        }
        let resume = args.privacyMode.usesEphemeralRetention ? nil : sessionID
        stop()
        start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
              resume: resume, model: args.model, effort: args.effort, agent: args.agent,
              account: args.account, workbench: args.workbench, noSeed: args.noSeed,
              privacyMode: args.privacyMode, authorizeProjectPrivacy: true)
    }
    // Only the immediate ready resend paths are suppressed for this process
    // generation. Dismissal affects presentation; manual controls keep their
    // existing behavior, and a new generation ends this narrow suppression.
    @ObservationIgnored private var privacyReadySuppressionGeneration: Int? {
        didSet { if oldValue != privacyReadySuppressionGeneration { updateRelaunchGuardInventory() } }
    }

    /// What was written for a turn, kept briefly so a refusal the owner
    /// answers with "Send anyway" can send exactly the same message with the
    /// same authorship. In memory only; bounded.
    struct SentTurn: Equatable {
        let text: String
        let images: [String]
        let wire: String?
        let roadmapRef: String?
        let auto: Bool
        let authorship: ChatPrivacyAuthorship
        let automaticReason: ChatAutomaticReason?
    }
    @ObservationIgnored private var sentTurns: [UUID: SentTurn] = [:]
    @ObservationIgnored private var sentTurnOrder: [UUID] = []
    /// The refused message a "Send anyway" would resend, tied to one issue.
    @ObservationIgnored private var privacyRefusedTurn: (issue: UUID, message: UUID, turn: SentTurn)?

    private func rememberSentTurn(_ id: UUID, _ turn: SentTurn) {
        sentTurns[id] = turn
        sentTurnOrder.append(id)
        while sentTurnOrder.count > 16 { sentTurns.removeValue(forKey: sentTurnOrder.removeFirst()) }
    }

    /// One chip per message: a repeat for the same message merges into it.
    private func applyPrivacyLabel(_ value: ChatPrivacyLabelPayload.Value) {
        commitLive()
        guard let index = messages.lastIndex(where: { $0.id == value.messageID && $0.role == "user" }) else { return }
        let merged = messages[index].privacyLabel?.merging(value.label) ?? value.label
        if messages[index].privacyLabel != merged { messages[index].privacyLabel = merged }
    }

    /// The owner pressed "Send anyway" on this exact issue. This is the ONLY
    /// writer of an acknowledgement line; no automatic path calls it.
    func acknowledgePrivacyIssue(id: UUID) {
        guard var issue = privacyIssue, issue.id == id, issue.offersSendAnyway, issue.ackState != .waiting,
              let occurrence = issue.occurrenceID, privacyRefusedTurn?.issue == id,
              let fh = stdin, process?.isRunning == true,
              var line = try? JSONSerialization.data(withJSONObject: ["type": "privacy_ack", "occurrence_id": occurrence]) else { return }
        line.append(0x0A)
        issue.ackState = .waiting
        privacyIssue = issue
        stdinQueue.async { try? fh.write(contentsOf: line) }
    }

    /// The proxy's reply. Accepted: send the same message again, unchanged,
    /// with the authorship it had. Refused: say so on the card.
    private func receivePrivacyAck(_ ack: ChatPrivacyAckPayload.Value) {
        guard var issue = privacyIssue, issue.ackState == .waiting, issue.occurrenceID == ack.occurrenceID,
              let refused = privacyRefusedTurn, refused.issue == issue.id else { return }
        guard ack.accepted else {
            issue.ackState = .refused
            privacyIssue = issue
            return
        }
        privacyIssue = nil
        privacyRefusedTurn = nil
        commitLive()
        // The refused bubble was never delivered; the resend shows it once.
        if let index = messages.lastIndex(where: { $0.id == refused.message }) { messages.remove(at: index) }
        let turn = refused.turn
        beginTurnEvidence(auto: turn.auto, automaticReason: turn.automaticReason)
        send(turn.text, images: turn.images, auto: turn.auto, wire: turn.wire, roadmapRef: turn.roadmapRef,
             force: true, tierRouted: true, authorship: turn.authorship, automaticReason: turn.automaticReason)
    }

    /// "Edit": hand the refused text back to the composer and close the card.
    func editPrivacyRefusedMessage(id: UUID) {
        guard privacyIssue?.id == id else { return }
        if let refused = privacyRefusedTurn, refused.issue == id {
            let original = messages.last(where: { $0.id == refused.message })?.originalPlainText ?? refused.turn.text
            if !original.isEmpty { pendingDraft = ChatDraftPrefs.appendingDraft(original, to: pendingDraft ?? "") }
            privacyRefusedTurn = nil
        }
        privacyIssue = nil
    }

    func dismissPrivacyIssue(id: UUID) {
        guard privacyIssue?.id == id else { return }
        // Dismissing a card that still holds the message must not lose it.
        if privacyRefusedTurn?.issue == id { editPrivacyRefusedMessage(id: id); return }
        privacyIssue = nil
    }
    // The current Claude API retry, shown only in the live transcript tail.
    private(set) var apiRetryNotice: String?

    // Non-fatal notices are shown in the notice banner.
    private(set) var noticeOccurrence: ChatNoticeOccurrence? = nil
    var notice: String? {
        get { noticeOccurrence?.text }
        set { noticeOccurrence = newValue.map { ChatNoticeOccurrence(text: $0) } }
    }

    /// Header-only compatibility view. Retain the raw occurrence, UUID and
    /// existing exact-ID dismissal/history behavior; never mutate from body.
    var paneNoticeOccurrence: ChatNoticeOccurrence? {
        guard let occurrence = noticeOccurrence else { return nil }
        let provider = capabilityProvider ?? lastStartArgs?.agent
        return ChatLegacyFullAutoNotice.isCanonicalLegacyFullAutoSummary(
            provider: provider, text: occurrence.text) ? nil : occurrence
    }

    /// Clear only the occurrence that a rendered action displayed. Repeated
    /// text is a new occurrence, so a stale action cannot hide a replacement.
    @discardableResult
    func dismissNotice(_ occurrence: ChatNoticeOccurrence) -> Bool {
        guard noticeOccurrence == occurrence else { return false }
        noticeOccurrence = nil
        return true
    }
    var costUSD: Double = 0
    // Token accounting from the latest result: context sent, output, and
    // the model's window — drives the context/token meter in the header.
    var tokenUsageReported = false
    var promptTokens: Int = 0
    var outputTokens: Int = 0
    var contextWindow: Int = 0
    // Most recent CONFIRMED cache-prefix reset for this live session. Nil is
    // deliberately "no evidence", never "cache warm": providers do not expose
    // a reliable cache-state bit on every turn.
    struct CacheContinuity: Equatable {
        let reason: String
        let observedAt: Date

        var shortLabel: String {
            switch ContinuityReasonVocab(rawValue: reason) {
            case .fork: "cache reset · fork"
            case .agentSwitch: "cache reset · agent"
            case .modeFlip: "cache reset · mode"
            case .modelSwitch: "cache reset · model"
            case .profileSwitch: "cache reset · Account"
            case .compaction: "cache reset · compacted"
            case nil, .some(.none): "cache continuity unknown"
            }
        }

        var explanation: String {
            let cause: String
            switch ContinuityReasonVocab(rawValue: reason) {
            case .fork: cause = "The conversation was forked."
            case .agentSwitch: cause = "The underlying agent changed."
            case .modeFlip: cause = "The permission mode changed and the session process restarted."
            case .modelSwitch: cause = "The model changed."
            case .profileSwitch: cause = "The provider Account changed."
            case .compaction: cause = "The provider compacted the conversation."
            case nil, .some(.none): cause = "A newer cache-prefix reset reason was reported."
            }
            return "\(cause) Shared history may be billed as fresh input; Commandem did not observe the provider's cache or billing decision."
        }
    }
    var cacheContinuity: CacheContinuity? = nil
    // Slash commands claude's system/init advertises (built-in + the
    // project's custom .claude/commands), surfaced in the / menu.
    var slashCommands: [String] = []
    // The model claude resolved for this session (from system/init). Lets the
    // model menu show what "Default" actually is; empty until the session lands.
    var sessionModel: String = ""
    /// Sessions this chat was restarted away from by a restart brief, oldest first. Their transcripts stay in history.
    private(set) var restartedFromSessions: [String] = []
    func noteRestartedFrom(_ session: String) { restartedFromSessions.append(session) }
    /// Set by handleRestartRequest just before its fresh start: the next prepareTranscriptForStart keeps the
    /// rows on screen (the earlier conversation stays above the new-session divider) and clears this.
    var restartCarryPending = false
    /// The session this tab paused for a Terminal handoff; nil when it is not paused (ChatTerminalHandoff).
    var terminalHandoffSession: String? = nil

    private(set) var sessionID: String? = nil {
        // Forward repeated assignments too: a new process can observe the
        // same provider ID, while its binding must begin with no session.
        didSet {
            laneLifecycle?.observedSession(sessionID)
            LiveChatRelaunchRecovery.active?.observed(self)
        }
    }
    // A gated tool is awaiting the user's Allow/Deny. Non-nil drives
    // the inline approval card; cleared the instant a decision is sent
    // (or the turn ends / session stops). The Go proxy owns the policy
    // and fail-closed timeout — this is purely the render + the answer.
    var pendingConfirm: PendingConfirm? = nil {
        didSet {
            syncApprovalTurnGuard()
#if DEBUG
            if YourDayHook.enabled, let card = pendingConfirm, card.id != oldValue?.id {
                YourDayHook.noteApprovalCard(project: registryProject, tool: card.tool,
                                             preview: card.preview, floor: card.floor)
            }
#endif
            if (oldValue != nil) != (pendingConfirm != nil) {
                laneLifecycle?.observedApproval(pendingConfirm != nil || pendingPlan != nil)
                LiveChatRelaunchRecovery.active?.observed(self)
            }
        }
    }

    var mcpSubmittingID: String? = nil

    struct PendingConfirm: Identifiable, Equatable {
        let id: String   // confirm_id (claude's tool_use_id)
        let tool: String
        let preview: String
        var diff: String = ""   // bounded -/+ preview for Edit/Write
        // A normally-DENIED tool (git push / gh / ...) the session elevated to
        // a human decision. The card shows a heightened "normally blocked"
        // banner; elevatedNote is the friendly label.
        // Suggested always-allow pattern from the proxy ("git push").
        var pattern: String = ""
        var elevated: Bool = false
        var elevatedNote: String = ""
        // Hard-floor call reaching the gate under an armed override. Drives
        // the card's heightened labeling AND suppresses the Always-allow
        // menu (audit C3: a floor decision is per-call by construction).
        var floor: Bool = false
        var floorNote: String = ""
        var elicitation: MCPRequest? = nil
        var approvalSource: String? = nil
        var approvalReason: String? = nil
    }

    // A plan-mode turn just finished (ExitPlanMode): the markdown plan
    // awaiting your "Approve & proceed" / "Keep planning". Drives the
    // plan-approval card. Cleared on the next turn or on stop().
    var pendingPlan: String? = nil {
        didSet {
            syncApprovalTurnGuard()
            if (oldValue != nil) != (pendingPlan != nil) {
                laneLifecycle?.observedApproval(pendingConfirm != nil || pendingPlan != nil)
                LiveChatRelaunchRecovery.active?.observed(self)
            }
        }
    }

    // Auto-continue: when on, after a turn ends with no decision pending, the
    // pane auto-sends a bounded "keep going" continuation, so a full-auto
    // session runs turn-after-turn without a human sending each one. This is
    // the interactive-chat analog of `commandem nudge --watch` (same
    // continuation text) under the same guardrails: a hard turn cap, and it
    // stops on any pending confirm/plan/flag, the session ending, or the user
    // taking over (a manual send refills the budget). Off by default -- an
    // interactive chat has no goal, so unbounded auto-continue would loop and
    // burn quota; the cap + the "ask, don't guess" continuation are the floor.
    /// Per-tab, in-memory Ultracode opt-in (Claude only). See UltracodeKeyword.
    var ultracode = false
    var autoContinue = false {
        didSet {
            if autoContinue && !oldValue { autoContinueRemaining = autoContinueCap }
            if !autoContinue {
                autoContinueQuotaResumeItem?.cancel()
                autoContinueQuotaResumeItem = nil
                autoContinueQuotaResetAt = nil
                consecutiveAutoContinueQuotaWaits = 0
            }
            // Persist the arm PER PROJECT so full auto survives a relaunch/reboot
            // (restored in start()). Skip before a project is known (startedProject
            // empty) and skip the internal restore write (restoringArm) to avoid a
            // redundant round-trip.
            if !startedProject.isEmpty && !restoringArm {
                ChatAutoContinuePrefs.setArmed(autoContinue, for: startedProject)
            }
        }
    }
    // True only while start() restores the persisted arm, so the didSet above
    // doesn't rewrite what it just read.
    private var restoringArm = false
    // Set in start() when a RESUME should fire one continuation once the session
    // settles (full auto was armed + the restart-continue setting is on).
    private var resumeContinuationPending = false
    // The turn budget an arm/refill grants. User-tunable from the chat
    // auto-continue button's context menu (commandem.chat.autoContinueCap);
    // read from UserDefaults directly so it is not an @Observable subscription
    // on this hot object. 25 when unset/invalid.
    var autoContinueCap: Int {
        let v = TestPrefsOverride.defaults.integer(forKey: "commandem.chat.autoContinueCap")
        return v > 0 ? v : 25
    }
    private(set) var autoContinueRemaining = 0
    // Manually refill the auto-continue budget to the current cap (the button's
    // context menu "Refill budget now"). A no-op unless auto-continue is armed.
    func refillAutoContinue() { if autoContinue { autoContinueRemaining = autoContinueCap } }
    // How long a session must sit IDLE before auto-continue nudges it (the "Nudge
    // after idle for" menu). This is a STALENESS threshold, not a between-turns
    // delay: after a turn ends we arm a single timer, and nudge only if nothing
    // has happened for this long. Minutes-scale by design (sub-minute would nudge
    // an agent that's merely thinking -- the "spamming continue" bug). Read from
    // UserDefaults directly (not an @Observable subscription on this hot object),
    // clamped to [1min, 60min]. 3 min when unset.
    static let autoContinueDelayKey = "commandem.chat.autoContinueDelaySec"
    var autoContinueDelaySec: Double {
        let v = TestPrefsOverride.defaults.object(forKey: Self.autoContinueDelayKey) as? Double ?? 180
        return min(3600, max(60, v))
    }
    // The single outstanding idle-nudge timer (nil when none armed). Cancelled +
    // re-armed on each turn end and cancelled on a user send, so an active session
    // is never nudged and at most ONE nudge is ever pending.
    private var idleNudgeItem: DispatchWorkItem?
    // A hard quota event with a provider reset pauses the loop without spending
    // or erasing its remaining turn budget. Exactly one consecutive wait is
    // allowed; a second refusal after the resumed attempt disarms the loop.
    @ObservationIgnored private var autoContinueQuotaResumeItem: DispatchWorkItem?
    private(set) var autoContinueQuotaResetAt: Date?
    private var consecutiveAutoContinueQuotaWaits = 0
    // Test seam: captures the wall-clock callback without sleeping. Production
    // always uses DispatchWallTime so a Mac sleep cannot delay the reset.
    nonisolated(unsafe) static var autoContinueQuotaScheduler: ((Date, @escaping () -> Void) -> Void)?
    nonisolated(unsafe) static var autoContinueQuotaResumeProbe: ((CommandemChat) -> Void)?
    // Save the CURRENT auto-continue configuration as the default for newly
    // opened chats: the armed on/off state, the turn budget, and the inter-attempt
    // delay. Cap + delay are already global keys (menu edits persist immediately);
    // this also commits the armed state as the new-chat default and confirms it,
    // so "save as default" is one legible action rather than three scattered ones.
    func saveAutoContinueAsDefault() {
        ChatAutoContinuePrefs.setDefaultOn(autoContinue)
        // Re-affirm the tunables (idempotent -- the menu writes these live).
        TestPrefsOverride.defaults.set(autoContinueCap, forKey: "commandem.chat.autoContinueCap")
        TestPrefsOverride.defaults.set(autoContinueDelaySec, forKey: Self.autoContinueDelayKey)
        let mins = Int((autoContinueDelaySec / 60).rounded())
        notice = "Saved as default for new chats: auto-continue \(autoContinue ? "on" : "off"), nudge after \(mins) min idle, give up after \(autoContinueCap)."
    }

    // Custom auto-continue MESSAGE (the "continue text"): what the chat sends
    // itself each auto-continue turn. A per-project override wins over a global
    // ("all chats") default; both empty falls through to the composed
    // ContinuationPrompt (goal + tail-classified next-step directive). Editable
    // from the auto-continue button's menu ("Edit continue text...").
    static let continueTextGlobalKey = "commandem.chat.continueTextGlobal"
    static func continueTextProjectKey(_ p: String) -> String {
        "commandem.chat.continueText.\(p)"
    }
    // Resolves the custom continuation text for the current project, or nil to
    // use the composed default. Read from UserDefaults directly (not an
    // @Observable subscription on this hot object).
    func customContinuationText() -> String? {
        let proj = startedProject
        if !proj.isEmpty,
           let v = TestPrefsOverride.defaults.string(forKey: Self.continueTextProjectKey(proj))?
               .trimmingCharacters(in: .whitespacesAndNewlines), !v.isEmpty {
            return v
        }
        let g = (TestPrefsOverride.defaults.string(forKey: Self.continueTextGlobalKey) ?? "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return g.isEmpty ? nil : g
    }
    // Flipped true by the auto-continue menu to present the continue-text editor
    // sheet (the chat pane observes it). Not a hot property -- flips on a tap.
    var showContinueEditor = false
    // Tool uses in the CURRENT turn. Reset when a turn starts, incremented on
    // each tool event. At turn end it tells auto-continue whether the agent
    // actually DID anything: a turn with zero tool calls means the agent just
    // talked (asked / said it's waiting / declared done) -- re-poking it is the
    // quota waste we saw babysitting long jobs, so auto-continue halts instead.
    // This is the "agent stops the loop by asking" graceful stop the prompt
    // below was always meant to trigger but nothing actually detected.
    private var turnToolUses = 0
    /// Set by any live provider output, cleared when the turn ends. A turn
    /// claude starts itself (background task notifications) is open here while
    /// `busy` is false, because busy only follows an app send.
    @ObservationIgnored private var providerTurnOpen = false {
        didSet {
            guard providerTurnOpen != oldValue else { return }
            if providerTurnOpen && !busy { lastRealTurnAt = Date() }
            LiveChatRelaunchRecovery.active?.observed(self)
        }
    }
    @ObservationIgnored private var lastRealTurnAt: Date?
    @ObservationIgnored private var sessionReservation: LiveChatSessionIdentity?
    @ObservationIgnored private var observedSessionOwnership: LiveChatSessionIdentity?
    /// The owner pressed Stop during this turn: a limit that ends it is not an
    /// interrupted reply to resume.
    @ObservationIgnored private var ownerInterruptedTurn = false
    /// YOLO is on for this tab (ChatYOLO.swift); the gate is the authority.
    var yoloActive = false
    // Mirrors nudge.go's defaultNudge: continue, and if blocked, ASK concisely
    // rather than guess -- so the agent stops the loop by asking when it needs
    // a real decision, the graceful stop for an interactive session.
    // The LEGACY generic prompt, kept as the documented floor + for the Go
    // nudge parity note (nudge.go's defaultNudge mirrors it). Live auto-
    // continue now composes state-aware prompts via ContinuationPrompt.
    static let autoContinuePrompt = "Please continue where you left off. If you were blocked or waiting on a decision from me, say concisely what you need to proceed rather than guessing."
    // The last composed continuation's kind, for the transcript marker.
    @ObservationIgnored private(set) var lastAutoKind = ContinuationPrompt.Kind.general.rawValue

    // A reset this far out is a WEEKLY window hit early, not a 5-hour session
    // limit (which is always < 24h away by construction). Owner report
    // 2026-09-30: auto-continue silently arming a multi-day wait is a worse
    // surprise than the wall it replaces, so a NEW hold whose reset is past
    // this threshold defaults to "Queue for me" regardless of the standing
    // "Wait, then send" preference -- see enterQuotaHold. The existing
    // per-episode menu is the escape hatch, not a new preference: an explicit
    // "Wait, then send" click still arms it, exactly like any other hold.
    static let farResetThreshold: TimeInterval = 24 * 3600

    // Live rate-limit headroom from claude's own rate_limit_event —
    // hard facts (not an estimate). Persists across turns within the
    // session; cleared on stop(). Drives the header banner.
    var rateLimit: RateLimit? = nil {
        didSet {
            LiveChatRelaunchRecovery.active?.observed(self)
            // A visible severity class is one episode. Repeated snapshots and
            // reset-time enrichment preserve dismissal; escalation is new.
            if oldValue?.severity != rateLimit?.severity {
                if let severity = rateLimit?.severity, severity != .silent {
                    noticeOccurrenceRevisions.beganEpisode(.rateLimit)
                } else { noticeOccurrenceRevisions.cleared(.rateLimit) }
            }
        }
    }

    // Staged image attachments (base64 PNG) for the NEXT send. Lives on
    // the model, NOT view-local @State: ChatPaneView is recreated on
    // every tab toggle, and Finder/clipboard image loads complete
    // async — a completion landing after the view is gone must still
    // reach the right project's composer. Cleared on send. Owned here
    // so a staged image also survives a tab/project switch.
    // Keep the source-compatible array API; its explicit setter is also the
    // writeback route for append/remove/inout and projected Binding setters.
    // The UI draft owner stores the sole array and rotates lifetime on every
    // replacement, including equal bytes; no writer maintains a second epoch.
    @ObservationIgnored private let pendingImageDraft = ComposerAttachmentDraftState()
    var pendingImages: [String] {
        get { pendingImageDraft.images }
        set { pendingImageDraft.replace(newValue) }
    }
    var pendingImagesMenuEpoch: UUID { pendingImageDraft.epoch }

    /// Read only bounded in-memory ownership. Busy/recall activity does not
    /// revoke the existing attachment-removal capability of this same draft.
    func composerAttachmentScope(namespace: String) -> ComposerAttachmentScope {
        .init(chatObject: ObjectIdentifier(self),
              namespace: registryPreferenceKey.isEmpty ? namespace : registryPreferenceKey,
              generation: generation, provider: lastStartArgs?.agent ?? registryAgent,
              account: lastStartArgs?.account ?? "default",
              project: lastStartArgs?.project ?? registryProject, session: sessionID)
    }

    // Smart-replies: SHORT tap-to-send suggestions reacting to the agent's LAST
    // message (the analog of a messaging app's suggested responses). Populated
    // on turn completion by shelling `commandem suggest <p> --reply` (which the Go
    // core routes FREE-ONLY -- on-device Apple / local -- so it never spends
    // cloud quota per turn); empty when idle, no model is available, or the
    // draft is non-empty. Cleared on the next send()/stop(). Logic stays
    // Go-side; this holds the rendered strings only.
    var smartReplies: [ChatReply] = []
    var smartReplyEvidence: SuggestionProducerEvidence?
    // True while an on-demand "Suggest replies" fetch is in flight -- drives the
    // button spinner. Reset only by the latest request's completion.
    var generatingReplies = false
    // Monotonic token so a slow reply fetch from turn N can't overwrite the
    // chips for turn N+1 (a fresh turn started while we awaited the subprocess).
    private var replySeq = 0
    // Resolved once in start(); reused to shell the smart-reply fetch.
    private var commandemBinaryPath: String?

    // Set when the proxy reports the just-finished turn was flagged
    // (claude stop_reason == "refusal"): the safety system declined it.
    // Carries the flagged user prompt so the view can offer a one-click
    // "retry on another model", or auto-switch when that pref is on.
    // Cleared on the next send()/stop().
    var flaggedTurn: FlaggedTurn? = nil {
        didSet {
            syncApprovalTurnGuard()
            LiveChatRelaunchRecovery.active?.observed(self)
            if oldValue == nil, flaggedTurn != nil {
                noticeOccurrenceRevisions.beganEpisode(.flaggedTurn)
            } else if oldValue != nil, flaggedTurn == nil {
                noticeOccurrenceRevisions.cleared(.flaggedTurn)
            }
        }
    }
    struct FlaggedTurn: Equatable {
        let text: String    // the flagged user prompt, to resend
        let reason: String  // raw stop_reason, for the banner/diagnosis
        // Refusal diagnostics (proxy `refusal` event). Claude's own message
        // names no cause by design, so these describe what WE sent -- the
        // only half we can actually inspect. They drive which recovery
        // actions the banner offers, so an action is never a dead end.
        var diagnosticPath: String? = nil  // the on-disk record
        var seedInjected: Bool = false     // a carried summary rode along
        var resumedSession: String? = nil  // we reattached to this transcript
        var detail: String? = nil          // claude's own wording, if any
        var automaticReason: ChatAutomaticReason? = nil

        /// A refusal that reproduces on every retry usually has one of these
        /// two causes; with neither, the user's own text is the suspect.
        var hasCarriedContext: Bool { seedInjected || (resumedSession?.isEmpty == false) }
    }
    // A queued resend (the flagged prompt) drained once the chat next
    // reaches `ready` -- used by the model-switch flow, which restarts the
    // proxy on the fallback model and then re-asks. Internal (not
    // @Published): only the ready handler reads it.
    var pendingResend: String? = nil {
        didSet {
            pendingResendAutomaticReason = nil
            pendingResendAuthorship = .unknown
            if oldValue != pendingResend { updateRelaunchGuardInventory() }
        }
    }
    /// Who composed `pendingResend`. Reset to unknown whenever the text is
    /// assigned, so a site that parks text without stating its authorship
    /// cannot inherit an owner claim from an earlier one. Set it AFTER the text.
    var pendingResendAuthorship: ChatPrivacyAuthorship = .unknown
    var pendingResendAutomaticReason: ChatAutomaticReason? = nil
    var pendingResendRoadmapRef: String? = nil
    private var pendingTierResend = false
    private var pendingTierWire: String?
    private(set) var tierRoutingPending = false {
        didSet { if oldValue != tierRoutingPending { updateRelaunchGuardInventory() } }
    }
    /// Sends that arrived while a tier-routing decision was in flight, in
    /// order. Routing is async (a `roles --json` round-trip), and the old
    /// guard simply RETURNED -- silently discarding, e.g., the 2nd..nth
    /// item of a restored-unsent auto-resend (2026-09-26, reproduced by
    /// CodexModelSwitchIntegrationTests' harness). Drained in
    /// finishTierRouting(); never dropped.
    @ObservationIgnored private var tierRouteQueue: [TierQueuedSend] = [] {
        didSet { if oldValue.isEmpty != tierRouteQueue.isEmpty { updateRelaunchGuardInventory() } }
    }
    struct TierQueuedSend {
        let text: String; let images: [String]; let wire: String?
        let roadmapRef: String?; let force: Bool
        var privacyOwnerGeneration: Int? = nil
        var authorship: ChatPrivacyAuthorship = .unknown
        var automaticReason: ChatAutomaticReason? = nil
    }
    private var tierSuperSession = false
    private var tierSessions: [String: String] = [:]
    @ObservationIgnored private var tierEstimateDraft = ""
    @ObservationIgnored private var tierEstimate: ComplexityEstimate?
    func cacheComplexity(_ estimate: ComplexityEstimate, draft: String) {
        tierEstimateDraft = draft
        tierEstimate = estimate
    }
    var tierDemotionText: String?
    var tierDemotionDraft: String?

    /// roles.demotion_mode == "ask": a demotion decision is made but not
    /// yet acted on -- the composer shows DemotionCountdownBanner reading
    /// only this (display) half. Equatable/@Observable so the banner
    /// appears/disappears on ONE property write, never a per-second one;
    /// the countdown number itself ticks inside the banner's own leaf
    /// view state, never here (CLAUDE.md render-storm doctrine).
    struct PendingDemotion: Equatable {
        let tier: String
        let tierLabel: String
        let workerLabel: String
        let superLabel: String
        let countdownSeconds: Int
    }
    var pendingDemotion: PendingDemotion?
    /// The resend context a pending "ask"-mode decision needs to finish
    /// (confirm/keep-super/cancel) -- kept OUT of the Equatable/@Observable
    /// PendingDemotion above so a body reading only `pendingDemotion` for
    /// display never re-evaluates over context fields it doesn't render.
    @ObservationIgnored private var pendingDemotionContext: DemotionContext?
    /// The resend context the "auto"-mode post-send insist chip needs to
    /// re-ask on the super binding -- the chip's OWN equivalent of
    /// pendingDemotionContext above, since a demotion in "auto" mode (unlike
    /// "ask" mode) already restarted onto worker by the time the user can
    /// tap it. `gen`/`args` inside are therefore STALE the moment this is
    /// stored (captured before that restart) and reaskOnSuper() must re-read
    /// `generation`/`lastStartArgs` fresh rather than trust the stored ones --
    /// reusing the stale `gen` would make finishTierDecision's own
    /// generation-race guard treat a legitimate tap as an aborted restart and
    /// silently stash it in carryAcrossRestart forever (the actual mechanism
    /// behind "the reask button isn't working", owner report 2026-10-12).
    @ObservationIgnored private var tierReaskContext: DemotionContext?
    private struct DemotionContext {
        let draft: String
        let images: [String]
        let wire: String?
        let roadmapRef: String?
        let force: Bool
        let tier: String
        let superRow: RolesSettingsPayload.RoleBinding
        let worker: RolesSettingsPayload.RoleBinding
        let args: StartArgs
        let path: String
        let gen: Int
        var privacyOwnerGeneration: Int? = nil
        var authorship: ChatPrivacyAuthorship = .unknown
        var automaticReason: ChatAutomaticReason? = nil
    }

    // QUOTA HOLD (owner report 2026-09-14: "you've hit your session limit"
    // repeated ~10x, plus three red lines saying the same thing). One
    // provider-limit episode is ONE state, not a stream of errors: the hold
    // owns the single banner, freezes sends (held locally, never written to
    // the proxy), dedupes the provider's repeated limit text, and knows when
    // it ends. Entered from an `error` event that ChatCapacityError
    // classifies; ended by the reset timer, an agent switch, or the user.
    var limitResumeController: ChatLimitResumeController?
    @ObservationIgnored private var limitResumeSpec: ChatLimitResumeSpec? {
        didSet { if (oldValue == nil) != (limitResumeSpec == nil) { updateRelaunchGuardInventory() } }
    }
    @ObservationIgnored private var restoredLimitResumeSpec: ChatLimitResumeSpec?
    @MainActor private final class LimitResumeLookup {
        var cancelSource: ChatLimitResumeCancelSource?
    }
    @ObservationIgnored private var limitResumeLookup: LimitResumeLookup?
    @ObservationIgnored private var limitResumeInternalLifecycle = false
    @ObservationIgnored private var limitResumeControlsAutomaticReset = false
    @ObservationIgnored private var dispatchHeldOnLimitResume = false
    @ObservationIgnored private var heldResumeDeliveryGeneration: Int?
    @ObservationIgnored private var restoredSwiftClaimInFlight = false
    @ObservationIgnored private var restoredQuotaBinding: RelaunchQuotaBinding?
    @ObservationIgnored private var limitResumeObservedAccount: String?
    private var limitResumeDisclosureHoldStartedAt: Date?
#if DEBUG
    @ObservationIgnored var limitResumeClientForTesting: ChatLimitResumeClient?
    @ObservationIgnored var limitResumeLookupForTesting: (() async -> ChatLimitResumeIntent?)?
    @ObservationIgnored var limitResumeRestartForTesting: ((ChatLimitResumeSpec) -> Bool)?
#endif

    enum ResumeSource: String, Equatable { case provider, usageCache, recheck }

    struct QuotaHold: Equatable {
        var kind: ChatCapacityError.Kind
        var reason: String        // the provider's own first line, verbatim
        var resetsAt: Date?       // when the hold resumes (see resumeSource), else parsed from the text
        /// Where `resetsAt` came from. Only `.provider` is a reset the provider
        /// stated; `.recheck` is our own timer and must never be shown as a reset.
        var resumeSource: ResumeSource = .provider
        var hits: Int             // limit responses absorbed in this episode
        var startedAt: Date
        var sendAtReset: Bool     // user armed auto-dispatch of held messages
        // The limit landed while a turn was actively running (not merely
        // queued behind one) -- there is a reply in flight with no
        // "held" bubble representing it. Distinct from heldSends: those are
        // TYPED follow-ups the sendAtReset toggle decides whether to fire;
        // this is the turn that was already in progress when the provider
        // cut it off, which has no such decision to make -- see
        // scheduleHoldRelease.
        var midTurn: Bool = false
        // What was refused. A per-model refusal (a rate window or limit text
        // that names Fable, Opus, ...) holds only that model family; an
        // account-wide one has no family and holds every model. Switching to a
        // target the hold does not cover releases it (see `covers`).
        var agent = ""
        var account = "default"
        var model = ""
        var family: String? = nil

        /// Whether this hold still blocks a send to `agent`/`account`/`model`.
        /// Unknown provenance (an older persisted hold) and an unknown target
        /// model ("default") are treated as covered: never release on a guess.
        func covers(agent target: String, account targetAccount: String, model targetModel: String) -> Bool {
            if !agent.isEmpty, agent != target { return false }
            if !agent.isEmpty, account != (targetAccount.isEmpty ? "default" : targetAccount) { return false }
            guard let family else { return true }
            guard let targetFamily = ChatModelFallback.familyWord(of: targetModel) else { return true }
            return targetFamily == family
        }
    }
    var quotaHold: QuotaHold? = nil {
        // The persisted held queue carries its hold (ChatUnsentPrefs
        // .Snapshot.holdResetsAt), so a hold that starts, ends, or changes
        // its reset or send-at-reset choice while messages are held rewrites
        // the record. A repeated limit hit (hits += 1) does not.
        didSet {
            LiveChatRelaunchRecovery.active?.observed(self)
            if oldValue == nil, quotaHold != nil {
                noticeOccurrenceRevisions.beganEpisode(.quotaHold)
            } else if oldValue != nil, quotaHold == nil {
                noticeOccurrenceRevisions.cleared(.quotaHold)
            }
            guard !heldSends.isEmpty,
                  oldValue?.resetsAt != quotaHold?.resetsAt
                    || oldValue?.sendAtReset != quotaHold?.sendAtReset
            else { return }
            persistUnsentForQuit()
        }
    }
    // A CONTEXT-OVERFLOW ("prompt is too long") is a DIFFERENT failure class
    // from quotaHold above: there is no reset to wait for, so it is retried
    // immediately rather than held. Owner report 2026-09-30 (mid-incident,
    // live-verified from this very session's own transcript): a quota-hold
    // release resumed at reset exactly on schedule, but the resume carried an
    // invisible RECOVERED CONTEXT seed (internal/reseed -- the compaction
    // re-seed / oversize-continue carry) that pushed an already-huge session
    // over the model's context window. The retry that actually recovered was
    // the user's own next plain message, which worked ONLY because the
    // server-side seed hand-off is one-shot (already drained by the failed
    // attempt) -- i.e. an ORDINARY resend, not a smaller one, happened to be
    // "trimmed" by accident. This makes that trim DELIBERATE: retry once via
    // a full respawn with `noSeed: true` (NoSeed already suppresses both
    // invisible carries; see its doc comment in internal/agents/chat.go),
    // so the retry is guaranteed lean rather than lucky. Capped at
    // maxContextOverflowRetries so a session that is durably too large (not
    // just seed-inflated) still surfaces a clear, actionable error instead of
    // retrying forever; reset to 0 on any turn that actually completes (see
    // the "result" case) so a later, unrelated overflow gets its own budget.
    var contextOverflowRetries = 0
    static let maxContextOverflowRetries = 1

    // RECONNECTING: a Transient infrastructure failure (DNS/connection/
    // timeout/5xx -- see the `reconnecting` event) is being recovered WITHOUT
    // tearing down this pane's proxy process. Unlike quotaHold, nothing here
    // needs to stop()/respawn: the Go proxy backs off and respawns the
    // INNER claude subprocess itself, resuming the same session and sending
    // a continuation -- this struct only drives the banner. Cleared the
    // moment any OTHER event arrives (see handle(_:)'s guard above), which is
    // exactly when the Go side has something new to report.
    struct ReconnectStatus: Equatable {
        var reason: String       // the transient diagnostic, verbatim
        var attempt: Int
        var maxAttempts: Int
        var retryAt: Date        // startedAt + retryInSeconds, for a live countdown
        var generation: String = ""  // the proxy's token for THIS wait; "" from an older proxy
    }
    var reconnectStatus: ReconnectStatus? = nil {
        didSet {
            if oldValue == nil, reconnectStatus != nil {
                noticeOccurrenceRevisions.beganEpisode(.reconnect)
            } else if oldValue != nil, reconnectStatus == nil {
                noticeOccurrenceRevisions.cleared(.reconnect)
            }
        }
    }
    // Messages sent while held: kept HERE (never in the proxy's stdin, which
    // would drain them straight into the limit) until release dispatches them
    // in order. Each still has its queued bubble in `messages`.
    struct HeldSend: Equatable {
        let id: UUID
        let text: String
        let images: [String]
        let wire: String?
        let roadmapRef: String?
        var automaticReason: ChatAutomaticReason? = nil
        /// Who composed it, kept in memory so a later release sends the same
        /// claim. Not persisted: a held message restored after a relaunch has
        /// no claim (unknown).
        var authorship: ChatPrivacyAuthorship = .unknown
    }
    struct HeldBurstMerge: Equatable {
        let ids: [UUID]
        let texts: [String]

        var count: Int { ids.count }
        var fingerprint: String { ids.map(\.uuidString).joined(separator: ":") }
        var combinedText: String { CommandemChat.numberedCombination(texts) }
    }
    // Persisted on EVERY change, not only at quit (owner 2026-09-27, "does
    // the continuation system survive relaunches?"): held messages were
    // written to ChatUnsentPrefs by pauseForQuit alone, so a crash, a kill
    // -9 or a panic lost them. A hold is a rare event with a handful of
    // items, so this is a few small defaults writes per episode, never a
    // per-keystroke path. persistUnsentForQuit is idempotent and clears the
    // slot when the queue empties (a dispatch or a discard).
    private(set) var heldSends: [HeldSend] = [] {
        didSet {
            if heldSends != oldValue { persistUnsentForQuit() }
            if oldValue.isEmpty != heldSends.isEmpty { updateRelaunchGuardInventory() }
        }
    }
    var heldCount: Int { heldSends.count }

    // MARK: - Interaction evidence (mission 602, chat family)
    //
    // Content-free lifecycle stages per user turn, written through
    // InteractionEventJournal (async, best-effort, idempotent by
    // event_id + stage + attempt). The hook map lives in
    // docs/design-602-interactive-product-evidence.md; every call below is
    // an OBSERVATION at an existing seam -- none changes chat behavior. One
    // stable id per turn survives queueing, holds and retries; `attempt`
    // counts re-submissions. Attribution is the actual route where the app
    // knows it (provider from hello, model from the session event) and the
    // REQUESTED model/effort otherwise -- no resolved-effort signal reaches
    // the app, and codex reports no model in-app.
    private struct TurnEvidence {
        let id: String
        var attempt: Int
        var source: String
        var noteID: String?
        var submittedAt: TimeInterval?   // monotonic (systemUptime), set at the stdin write
        var firstOutputSeen = false
        var eligibleEmitted = false
    }
    @ObservationIgnored private var turnEvidence: [UUID: TurnEvidence] = [:]
    @ObservationIgnored private var turnEvidenceCarry: TurnEvidence?
    @ObservationIgnored private var activeEvidenceBubble: UUID?
    @ObservationIgnored private var sessionEvidenceID = UUID().uuidString
    /// Set by a caller that knows where the next send came from
    /// ("restored" after a relaunch); consumed by the next eligible turn.
    @ObservationIgnored var pendingEvidenceSource: String?
    /// Why the next stop() cancels an in-flight turn ("quit", "restart");
    /// defaults back to "user_stop" after each stop.
    @ObservationIgnored var evidenceStopReason = "user_stop"

    private static func evidenceToken(_ s: String) -> String? {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty else { return nil }
        return String(t.map { $0.isWhitespace ? Character("_") : $0 })
    }
    static func evidenceSizeBucket(_ n: Int) -> String {
        switch n {
        case ..<256: return "xs"
        case ..<2048: return "s"
        case ..<16384: return "m"
        case ..<131072: return "l"
        default: return "xl"
        }
    }
    private func emitEvidence(_ stage: String, eventID: String, attempt: Int = 1, outcome: String? = nil,
                              failureClass: String? = nil, reason: String? = nil, elapsedMS: Int64? = nil,
                              parentEventID: String? = nil, turnID: String? = nil, transition: Bool = false,
                              source: String? = nil, outputBucket: String? = nil, resetsAt: Date? = nil,
                              turns: Int? = nil, counts: (preload: Int, replay: Int, kept: Int)? = nil,
                              noteID: String? = nil) {
        let args = lastStartArgs
        InteractionEventJournal.append(InteractionEventRecord(
            eventID: eventID, stage: stage, attempt: attempt, outcome: outcome, failureClass: failureClass,
            reason: reason, elapsedMS: elapsedMS, parentEventID: parentEventID,
            projectID: Self.evidenceToken(registryProject.isEmpty ? startedProject : registryProject),
            sessionID: Self.evidenceToken(sessionID ?? ""), turnID: turnID,
            transitionID: transition ? "g\(generation)" : nil,
            provider: Self.evidenceToken(capabilityProvider ?? args?.agent ?? ""),
            accountID: Self.evidenceToken(args?.account ?? ""),
            model: Self.evidenceToken(sessionModel ?? ""),
            requestedModel: Self.evidenceToken(args?.model ?? ""),
            requestedEffort: Self.evidenceToken(args?.effort ?? ""),
            surface: "chat", source: source, outputBucket: outputBucket, resetsAt: resetsAt, turns: turns,
            preloadCount: counts?.preload, replayCount: counts?.replay, keptCount: counts?.kept,
            noteID: noteID),
            incognito: incognitoActive)
    }
    /// send() entry (not the tier-routed re-entry): mint or keep the carry
    /// and emit `eligible` once per turn.
    private func beginTurnEvidence(auto: Bool, automaticReason: ChatAutomaticReason? = nil, noteID: String? = nil) {
        if turnEvidenceCarry == nil {
            let source = automaticReason?.rawValue ?? (auto ? "auto_continue" : (pendingEvidenceSource ?? "composer"))
            pendingEvidenceSource = nil
            turnEvidenceCarry = TurnEvidence(id: UUID().uuidString, attempt: 1, source: source, noteID: noteID)
        } else if let noteID, turnEvidenceCarry?.noteID == nil {
            turnEvidenceCarry?.noteID = noteID
        }
        guard var ev = turnEvidenceCarry, !ev.eligibleEmitted else { return }
        ev.eligibleEmitted = true
        turnEvidenceCarry = ev
        emitEvidence("eligible", eventID: ev.id, attempt: ev.attempt, turnID: ev.id, source: ev.source, noteID: ev.noteID)
    }
    /// The bubble a send() branch created takes over the carried evidence.
    @discardableResult
    private func adoptTurnEvidence(_ bubble: UUID) -> TurnEvidence? {
        guard let ev = turnEvidenceCarry else { return nil }
        turnEvidenceCarry = nil
        turnEvidence[bubble] = ev
        return ev
    }
    private func noteTurnQueued(_ ev: TurnEvidence?, outcome: String, transition: Bool = false) {
        guard let ev else { return }
        emitEvidence("queued", eventID: ev.id, attempt: ev.attempt, outcome: outcome, turnID: ev.id,
                     transition: transition, source: ev.source, noteID: ev.noteID)
    }
    private func markSubmitted(_ bubble: UUID, active: Bool) {
        guard var ev = turnEvidence[bubble] else { return }
        ev.submittedAt = ProcessInfo.processInfo.systemUptime
        ev.firstOutputSeen = false
        turnEvidence[bubble] = ev
        if active { activeEvidenceBubble = bubble }
        emitEvidence("submitted", eventID: ev.id, attempt: ev.attempt, turnID: ev.id, source: ev.source, noteID: ev.noteID)
    }
    private func elapsedSinceSubmit(_ ev: TurnEvidence) -> Int64? {
        guard let t = ev.submittedAt else { return nil }
        return Int64(max(0, (ProcessInfo.processInfo.systemUptime - t) * 1000))
    }
    private func noteFirstOutput() {
        guard let b = activeEvidenceBubble, var ev = turnEvidence[b], !ev.firstOutputSeen else { return }
        ev.firstOutputSeen = true
        turnEvidence[b] = ev
        emitEvidence("first_output", eventID: ev.id, attempt: ev.attempt, elapsedMS: elapsedSinceSubmit(ev), turnID: ev.id, noteID: ev.noteID)
    }
    private func noteTurnCompleted(outputChars: Int) {
        guard let b = activeEvidenceBubble, let ev = turnEvidence[b] else { return }
        emitEvidence("completed", eventID: ev.id, attempt: ev.attempt, outcome: "ok",
                     elapsedMS: elapsedSinceSubmit(ev), turnID: ev.id,
                     outputBucket: Self.evidenceSizeBucket(outputChars), turns: 1, noteID: ev.noteID)
        turnEvidence[b] = nil
        activeEvidenceBubble = nil
    }
    private func noteTurnFailed(failureClass: String) {
        guard let b = activeEvidenceBubble, let ev = turnEvidence[b] else { return }
        emitEvidence("failed", eventID: ev.id, attempt: ev.attempt, failureClass: failureClass,
                     elapsedMS: elapsedSinceSubmit(ev), turnID: ev.id, noteID: ev.noteID)
        turnEvidence[b] = nil
        activeEvidenceBubble = nil
    }
    /// An `error` event: a capacity refusal is the hold path's business
    /// (it lands as `held`); anything else fails the in-flight turn by class.
    private func noteTurnErrored(_ text: String) {
        guard activeEvidenceBubble != nil, ChatCapacityError.kind(text) == nil else { return }
        let lower = text.lowercased()
        let cls: String
        if lower.contains("no output") || lower.contains("killed after") { cls = "stall" }
        else if lower.contains("auth") || lower.contains("login") || lower.contains("401") { cls = "auth" }
        else { cls = "other" }
        noteTurnFailed(failureClass: cls)
    }
    private func noteTurnCancelled(reason: String) {
        guard let b = activeEvidenceBubble, let ev = turnEvidence[b] else { return }
        emitEvidence("cancelled", eventID: ev.id, attempt: ev.attempt, outcome: reason,
                     elapsedMS: elapsedSinceSubmit(ev), turnID: ev.id, noteID: ev.noteID)
        turnEvidence[b] = nil
        activeEvidenceBubble = nil
    }
    private func noteHeld(_ bubble: UUID) {
        guard let ev = turnEvidence[bubble], let hold = quotaHold else { return }
        emitEvidence("held", eventID: ev.id, attempt: ev.attempt,
                     outcome: hold.kind == .credits ? "credits" : "limit", turnID: ev.id, resetsAt: hold.resetsAt, noteID: ev.noteID)
        if activeEvidenceBubble == bubble { activeEvidenceBubble = nil }
    }
    /// A held bubble is about to be re-sent: same turn id, next attempt.
    private func carryTurnEvidenceForRetry(from bubble: UUID) {
        guard var ev = turnEvidence.removeValue(forKey: bubble) else { return }
        ev.attempt += 1
        ev.submittedAt = nil
        ev.firstOutputSeen = false
        emitEvidence("retried", eventID: ev.id, attempt: ev.attempt, parentEventID: ev.id, turnID: ev.id, source: ev.source, noteID: ev.noteID)
        turnEvidenceCarry = ev
    }
    /// True when a Send would do something even though no proxy is live:
    /// a quota hold keeps it, or send() respawns this pane's session and
    /// delivers it on ready. The composer's Send button reads this so it
    /// does not grey out after a hold or EOF while Return still works.
    var canSendWhileDisconnected: Bool {
        quotaHold != nil || lastStartArgs?.commandemPath != nil
    }

    /// Only locally-held, plain-text sends can be replaced safely. Live busy
    /// follow-ups have already crossed the provider boundary (Claude accepts
    /// them as mid-turn steering), and attachments / rewritten wire payloads /
    /// Mission refs cannot be losslessly represented by one editable string.
    var heldBurstMerge: HeldBurstMerge? {
        guard heldSends.count >= 2,
              heldSends.allSatisfy({
                  $0.images.isEmpty && $0.wire == nil && $0.roadmapRef == nil
                      // An automatic note is not the owner's text: a merge would
                      // re-send it as one owner-typed numbered item.
                      && $0.automaticReason == nil && !$0.authorship.isAutomaticOrigin
                      && !$0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
              }) else { return nil }
        return HeldBurstMerge(ids: heldSends.map(\.id), texts: heldSends.map(\.text))
    }

    /// Atomically retire the exact held burst that an editable preview was
    /// made from. A reset/switch may have dispatched it while the user edited;
    /// in that case refuse rather than duplicating or deleting newer sends.
    func consumeHeldBurst(_ preview: HeldBurstMerge) -> Bool {
        guard heldSends.map(\.id) == preview.ids else { return false }
        let ids = Set(preview.ids)
        heldSends.removeAll()
        pendingHeldDispatchAutomaticReason = nil
        messages.removeAll { ids.contains($0.id) }
        return true
    }
    @ObservationIgnored private var holdReleaseItem: DispatchWorkItem?
    // Which call site asked for the most recent start() (file:line). Trace
    // only -- ObservationIgnored so recording it never invalidates a view.
    @ObservationIgnored private(set) var lastStartCaller = "?"
    // True while a restart continues the conversation already live in this
    // process; reconcileHistory then keeps the on-screen transcript.
    @ObservationIgnored private var continuingLiveSession = false
    // NSWorkspace wake observer backing armWakeRecheck's sleep-proofing;
    // removed in deinit like the other resources below.
    @ObservationIgnored private var wakeObserver: NSObjectProtocol?

    // Text/attachments restored from a PRIOR quit's unsent/held state
    // (mission m-1066c30f), surfaced once this chat's session is live again.
    // Under ChatLifecyclePrefs.ResumeUnsent.chip these sit here for a
    // visible "resume?" affordance (ChatRestoredUnsentBanner); under
    // .autoResend they are sent immediately instead (see
    // applyRestoredUnsentIfAny) and this stays empty. Cleared by either
    // sendRestoredUnsent() or discardRestoredUnsent().
    var restoredUnsent: [ChatUnsentPrefs.Item] = [] {
        didSet {
            if !restoredUnsent.isEmpty { noticeOccurrenceRevisions.published(.restoredUnsent) }
            else if !oldValue.isEmpty { noticeOccurrenceRevisions.cleared(.restoredUnsent) }
        }
    }
    // True once this pane+agent lane's previous subprocess was found alive
    // and reconciled as a crash orphan at THIS launch (ChatInterruptedPrefs,
    // session-restore reliability 2026-10-12) -- i.e. a kill -9 / OS-killed
    // wedge / power loss plausibly cut a turn off mid-response. Surfaced as
    // ChatInterruptedBanner with a manual Continue action; NEVER auto-sent.
    // Set by applyInterruptedNoticeIfAny(), cleared by
    // continueFromInterruption() or dismissInterruptedNotice().
    var interruptedNotice: Bool = false {
        didSet {
            if interruptedNotice, !oldValue {
                noticeOccurrenceRevisions.beganEpisode(.interrupted)
            } else if !interruptedNotice, oldValue {
                noticeOccurrenceRevisions.cleared(.interrupted)
            }
        }
    }
    // A staged operator/peer note for a lane that was not live when it
    // arrived (AnnounceWatch's .drafted outcome). Surfaced as a labeled card
    // (PendingAnnounceCard) instead of being dumped into the free-text
    // composer -- see PendingAnnounceNote's declaration. Cleared by sending
    // (ChatActions.sendPendingAnnounceNote) or discarding.
    var pendingAnnounceNote: AnnounceWatch.PendingAnnounceNote? {
        didSet {
            if pendingAnnounceNote != nil { noticeOccurrenceRevisions.published(.pendingAnnounceNote) }
            else if oldValue != nil { noticeOccurrenceRevisions.cleared(.pendingAnnounceNote) }
        }
    }
    // Set by an agent switch or a release that had to respawn the proxy:
    // dispatch the held messages once the new session reports `ready`.
    private var pendingHeldDispatch = false {
        didSet {
            if !pendingHeldDispatch { pendingHeldDispatchAutomaticReason = nil }
            if oldValue != pendingHeldDispatch { updateRelaunchGuardInventory() }
        }
    }
    @ObservationIgnored private var pendingHeldDispatchAutomaticReason: ChatAutomaticReason?

    // A queued composer DRAFT (not a send): another surface -- the roadmap's
    // "work on this in chat" buttons, say -- tees an action up in the composer
    // for the user to review and send. @Published so the chat pane's onChange
    // picks it up; the pane clears it after loading it into the draft field.
    var pendingDraft: String? = nil

    // The suggestion funnel's remaining stages (mission 600/602): a chip tap
    // binds its seed here, and send()/bindSuggestionSeed() derive the
    // sent/edited/abandoned outcome from it. Not @Published -- it is
    // correlation bookkeeping, never rendered, and must be readable from the
    // nonisolated deinit below to catch a project-switch/close abandonment.
    @ObservationIgnored private var pendingSuggestionSeed: SuggestionSeed?
    // After a suggestion-backed send, retain only its CONTENT-FREE correlation
    // identity long enough to offer one explicit usefulness rating. The text
    // is cleared before this observed state is published; dismissing or rating
    // consumes it, so one send can never produce duplicate ratings.
    var suggestionRatingSeed: SuggestionSeed?

    // Called by the composer when a suggestion/smart-reply chip is tapped. A
    // still-pending PRIOR seed means the user picked again without sending the
    // first -- that resolves as an abandonment before the new seed takes over.
    func bindSuggestionSeed(_ seed: SuggestionSeed) {
        if let prior = pendingSuggestionSeed, prior.impressionID != seed.impressionID {
            ChatSuggestionEvidence.recordOutcome(seed: prior, stage: "abandoned")
        }
        suggestionRatingSeed = nil
        pendingSuggestionSeed = seed
    }

    func rateLastSuggestion(_ rating: String) {
        guard let seed = suggestionRatingSeed else { return }
        suggestionRatingSeed = nil
        ChatSuggestionEvidence.recordOutcome(seed: seed, stage: "rated", rating: rating)
    }

    // Only an actual editor clear calls this. A queued model-switch send has
    // already committed its draft, so leave its seed for the ready/send drain.
    func abandonSuggestionOnManualDraftClear() {
        guard pendingResend == nil, let seed = pendingSuggestionSeed else { return }
        pendingSuggestionSeed = nil
        ChatSuggestionEvidence.recordOutcome(seed: seed, stage: "abandoned")
    }

    func dismissSuggestionRating() {
        suggestionRatingSeed = nil
    }

    // Correlates a pending seed against the text actually sent: unedited ->
    // "sent" only; edited -> both "edited" (with a local-only distance bucket)
    // and "sent", since the funnel counts them independently. Consumes the
    // seed so a later send never double-correlates it. Called from send()
    // before any other state changes, so every path that reaches a real send
    // (including a held/queued dispatch) is covered.
    private func resolveSuggestionSeed(against sentText: String) {
        guard let seed = pendingSuggestionSeed else {
            // A later hand-written send makes an unanswered rating prompt
            // ambiguous, so retire it rather than asking about an older turn.
            suggestionRatingSeed = nil
            return
        }
        pendingSuggestionSeed = nil
        let bucket = ChatSuggestionEvidence.editBucket(original: seed.text, sent: sentText)
        if bucket != "none" {
            ChatSuggestionEvidence.recordOutcome(seed: seed, stage: "edited", editBucket: bucket)
        }
        ChatSuggestionEvidence.recordOutcome(seed: seed, stage: "sent")
        var contentFreeSeed = seed
        contentFreeSeed.text = ""
        suggestionRatingSeed = contentFreeSeed
    }

    // Set when the user picked a different model/effort MID-SESSION: the switch
    // is applied LAZILY on the next send (restart resuming this session, then
    // deliver the message) instead of restarting the proxy the moment the
    // picker changes. An instant restart replayed the entire session history --
    // on a big transcript that was a visible reload + seconds of lag just for
    // touching the model menu. Cleared by start() (any restart applies the
    // current settings).
    var pendingModelSwitch = false

    // Confirmed by the proxy hello, not inferred from a selected control. The
    // composer can therefore distinguish a requested private start from the
    // provider actually accepting the no-retention contract.
    var incognitoActive = false {
        didSet {
            laneLifecycle?.observedPrivacy(ephemeral: incognitoActive)
            LiveChatRelaunchRecovery.active?.observed(self)
        }
    }

    // The launch parameters of the CURRENT start, so the hello handler can
    // retry the same start once when a specific resume falls back (see the
    // stash site in start()). resumeRetriedFor is the one-shot guard: a second
    // empty-resumed hello for the SAME id means the session is genuinely
    // unresumable (deleted, or held by a process that isn't letting go), and
    // the old degrade-to-fresh path runs.
    struct StartArgs {
        let commandemPath: String?
        let project: String
        let mode: String
        let model: String
        let effort: String
        let agent: String
        let account: String
        let workbench: Bool
        let noSeed: Bool
        let privacyMode: PrivacyMode
    }
    var permissionCommandemPath: String? { lastStartArgs?.commandemPath }
    private var approvalConversationID = UUID().uuidString
    /// Stable Commandem-owned identity used by approvals and context manifests.
    /// Provider session ids may change during fallback or resume; this id does not.
    var contextOwnerID: String { approvalConversationID }
    private var lastStartArgs: StartArgs? { didSet { updateRelaunchGuardInventory() } }
    /// The provider and account this chat was last started on; nil before a start.
    /// The settings the next restart of this chat launches with (test seam).
    var startArgsForRestart: StartArgs? { lastStartArgs }

    // Captured at successful launch or transport adoption. Reading the meter
    // does not inspect the ledger or preferences on the render path.
    private(set) var composerProcessAccount: (project: String, agent: String, account: String)?

    var startedAccount: (agent: String, account: String)? {
        lastStartArgs.map { ($0.agent, $0.account.isEmpty ? "default" : $0.account) }
    }
    /// The provider of the last start (nil before any). Read by the registry's persona queue.
    var lastStartedAgent: String? { lastStartArgs?.agent }
    var startedMode: String? { lastStartArgs?.mode }

    struct PendingAccessSwitch: Equatable {
        let mode: String
        let agent: String
        let project: String
        let preferenceKey: String?
        var label: String { ChatModePrefs.providerLabel(mode, agent: agent) }
        var promptText: String {
            "Access will change to \(label) after this turn."
        }
    }
    var pendingAccessSwitch: PendingAccessSwitch? = nil
    private var pendingAccessSwitchApply: ((String) -> Void)? = nil

    static var isUnattendedAgentRunOverride: Bool? = nil
    static var isUnattendedAgentRun: Bool {
        if let override = isUnattendedAgentRunOverride { return override }
        let value = (ProcessInfo.processInfo.environment["COMMANDEM_AGENT_RUN"] ?? "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        return !value.isEmpty && value != "0" && value != "false" && value != "no"
    }

    func effectiveAccessMode(fallback: String, agent: String) -> String {
        if let started = lastStartArgs?.mode, !started.isEmpty {
            return ChatModePrefs.effective(started, agent: agent)
        }
        return ChatModePrefs.effective(fallback, agent: agent)
    }

    @discardableResult
    func requestAccessModeSwitch(to newMode: String, agent: String? = nil,
                                 project: String? = nil, preferenceKey: String? = nil,
                                 onApply: ((String) -> Void)? = nil) -> Bool {
        if Self.isUnattendedAgentRun {
            notice = "Unattended agent runs cannot change their own access mode."
            return false
        }
        let resolvedAgent = (agent?.isEmpty == false ? agent : nil)
            ?? lastStartArgs?.agent
            ?? (registryAgent.isEmpty ? "claude" : registryAgent)
        let resolvedProject = (project?.isEmpty == false ? project : nil)
            ?? lastStartArgs?.project
            ?? (registryProject.isEmpty ? "default" : registryProject)
        let resolvedPrefKey = (preferenceKey?.isEmpty == false ? preferenceKey : nil)
            ?? (registryPreferenceKey.isEmpty ? resolvedProject : registryPreferenceKey)
        let targetMode = ChatModePrefs.effective(newMode, agent: resolvedAgent)
        if let reason = ChatModePrefs.unavailableReason(for: targetMode, agent: resolvedAgent) {
            notice = reason
            return false
        }
        if busy {
            pendingAccessSwitch = PendingAccessSwitch(
                mode: targetMode,
                agent: resolvedAgent,
                project: resolvedProject,
                preferenceKey: resolvedPrefKey
            )
            pendingAccessSwitchApply = onApply
            notice = "Access set to \(ChatModePrefs.providerLabel(targetMode, agent: resolvedAgent)). Applies on your next message."
            return false
        }
        pendingAccessSwitch = nil
        pendingAccessSwitchApply = nil
        applyAccessModeSwitch(
            mode: targetMode,
            agent: resolvedAgent,
            project: resolvedProject,
            preferenceKey: resolvedPrefKey,
            onApply: onApply
        )
        return true
    }

    @discardableResult
    func confirmPendingAccessSwitch() -> Bool {
        if Self.isUnattendedAgentRun {
            notice = "Unattended agent runs cannot change their own access mode."
            return false
        }
        // Never stops a running reply: a staged Access pick applies only once
        // the turn has ended (the Stop button is the one way to cut a reply).
        guard !busy, let pending = pendingAccessSwitch else { return false }
        let applyCallback = pendingAccessSwitchApply
        pendingAccessSwitch = nil
        pendingAccessSwitchApply = nil
        applyAccessModeSwitch(
            mode: pending.mode,
            agent: pending.agent,
            project: pending.project,
            preferenceKey: pending.preferenceKey,
            onApply: applyCallback
        )
        return true
    }

    /// Applies a staged Access pick when the turn is over; false otherwise.
    @discardableResult
    func settlePendingAccessSwitchIfIdle() -> Bool {
        guard !busy, pendingAccessSwitch != nil else { return false }
        return confirmPendingAccessSwitch()
    }

    func cancelPendingAccessSwitch() {
        pendingAccessSwitch = nil
        pendingAccessSwitchApply = nil
    }

    private func applyAccessModeSwitch(mode targetMode: String, agent: String,
                                       project: String, preferenceKey: String?,
                                       onApply: ((String) -> Void)?) {
        ChatModePrefs.setMode(targetMode, for: project, agent: agent, preferenceKey: preferenceKey)
        onApply?(targetMode)
        let label = ChatModePrefs.providerLabel(targetMode, agent: agent)
        let savedMessages = messages
        if let args = lastStartArgs {
            let sid = args.privacyMode.usesEphemeralRetention ? nil
                : (checkScopeID != nil ? sessionID : restartResume(
                    agent: args.agent, pick: .auto, project: args.project, account: args.account))
            stop()
            start(commandemPath: args.commandemPath,
                  project: args.project,
                  mode: targetMode,
                  resume: sid,
                  model: args.model,
                  effort: args.effort,
                  agent: args.agent,
                  account: args.account,
                  workbench: args.workbench,
                  noSeed: args.noSeed,
                  privacyMode: args.privacyMode)
            if messages.isEmpty && !savedMessages.isEmpty {
                messages = savedMessages
            }
            if preloadedSID == nil {
                preloadedSID = sid ?? "@latest"
            }
            continuingLiveSession = true
        }
        messages.append(ChatMessage(role: "system", text: "Access changed to \(label)"))
    }
    /// From the last hello: the persona slug the process started with, its
    /// enforcement grade (PersonaEnforcementVocab) and the plain label. nil =
    /// no persona on this spawn.
    var personaSlug: String?
    var personaEnforcement: String?
    var personaLabel: String?
    private var sessionPreferenceKey: String {
        let base = registryPreferenceKey.isEmpty ? startedProject : registryPreferenceKey
        guard let args = lastStartArgs else { return base }
        return AgentAccountPrefs.sessionPreferenceKey(base, agent: args.agent, account: args.account)
    }
    // Mention children use the normal proxy and approval protocol, but never
    // arm continuations or replace the primary provider's session preferences.
    var mentionTurns: [String: CommandemChat] = [:] {
        didSet { ChatRegistry.shared.publishRelaunchGuardInventory() }
    }
    private var mentionResumeIDs: [String: String] = [:]
    var isMentionTurn = false
    var mentionEvent: ((String) -> Void)?
    private var resumeRetriedFor: String?

    struct RateLimit: Equatable {
        let status: String     // e.g. "allowed"
        let type: String       // e.g. "five_hour"
        let resetsAt: Date?    // window reset, local-rendered
        let overage: Bool      // drawing on overage allowance

        // How the header banner should present this event. claude's
        // status is one of: "allowed" (fine), "allowed_warning" (nearing
        // the window limit but STILL has headroom — NOT blocked), or
        // "rejected" (actually blocked). Only "rejected" is the red
        // "rate limited" state; showing "allowed_warning" as rate-limited
        // was the false positive (marked limited before it actually was).
        // Anything that is neither plain "allowed" nor "rejected" is the
        // soft warning, so an unforeseen intermediate status can't
        // masquerade as a hard limit. overage is orthogonal: a plain
        // "allowed" event can still be drawing on the overage allowance.
        enum Severity { case silent, warning, overage, blocked }

        var severity: Severity {
            let s = status.lowercased()
            if s == "rejected" { return .blocked }
            // overage is an INDEPENDENT wire field and must take precedence over
            // the soft-warning branch: an "allowed_warning" event that is ALSO
            // drawing on overage would otherwise mask as .warning, and the GUI
            // full-auto quota backstop (autoContinueQuotaHalt) only halts on
            // .blocked/.overage -- so the unattended loop would keep burning
            // overage quota silently. Mirrors the Go runner's status-independent
            // overage gate (RunnerShouldPause on w.Overage).
            if overage { return .overage }
            if s != "allowed" { return .warning }   // e.g. allowed_warning, no overage
            return .silent
        }
    }

    @ObservationIgnored private var relaunchIdleStateRevision: UInt64 = 0
    @ObservationIgnored private var process: Process? {
        didSet {
            if process == nil { releaseSessionOwnership() }
            updateRelaunchGuardInventory()
        }
    }
    @ObservationIgnored private var relaunchSnapshotStopping = false
    @ObservationIgnored var relaunchContinuationGeneration: Int?
    /// What the notice strip shows about a relaunch; drives ChatRelaunchResumeBanner.
    var relaunchResume: RelaunchResumeBanner?
    @ObservationIgnored var relaunchResumeCountdown: RelaunchResumeCountdown?
    @ObservationIgnored var relaunchReopenAction: (() -> Void)?
    /// The owner (not the app) has sent something since this controller was created.
    @ObservationIgnored var ownerSentSinceLaunch = false
    /// Set when an unplanned restart's auto-continue was armed for this generation (ChatUnplannedResume.swift).
    @ObservationIgnored var unplannedResumeGeneration: Int?
    @ObservationIgnored private var admiralLaunchWakeGeneration: Int?
    /// An approval card (confirm, plan or flag) has been open in this process; see syncApprovalTurnGuard.
    @ObservationIgnored var approvalGuardWasOpen = false
    // One receipt/projection per successfully spawned proxy generation.
    // Keep the thread-safe binding separate so nonisolated deinit can close
    // it without entering the main-actor projection.
    @ObservationIgnored private var laneLedgerBinding: ChatProcessLedger.Binding?
    @ObservationIgnored private var laneLifecycle: ChatLaneLifecycle?

    private func attachLaneLedger(_ binding: ChatProcessLedger.Binding, ephemeral: Bool,
                                  now: @escaping () -> Date = Date.init) {
        laneLedgerBinding?.close()
        laneLedgerBinding = binding
        laneLifecycle = ChatLaneLifecycle(ephemeral: ephemeral, now: now) { binding.update($0) }
    }

    /// Set by the seat-launch path for ONE startup. The spawn bind consumes it,
    /// so a restart, reattach or adoption never inherits the launch context.
    @ObservationIgnored var pendingStaffLaunch: StaffLaunchContext?

    private func bindLaneLedger(process p: Process, project: String, agent: String,
                                address: String, ephemeral: Bool, mode: String) {
        let staffLaunch = pendingStaffLaunch.map { context in
            StaffLaunchAttachment(context: context, isCurrentGeneration: { [p] in p.isRunning })
        }
        pendingStaffLaunch = nil
        let preferenceKey = registryPreferenceKey.isEmpty ? nil : registryPreferenceKey
        var initial = ChatLaneLifecycle.initialMetadata
        // Mission m-60289f3a: set here (not only via the later control-line
        // handler) so a crash BEFORE the attach bridge ever reports back
        // still leaves the directory discoverable for the next launch's
        // reservation step -- the generation defaults to 0 (a fresh
        // session's only valid first-attach value) until the real
        // "attached" control line updates it.
        if let transportDir { initial.transportDir = transportDir; initial.transportGeneration = 0 }
        initial.mode = mode
        initial.autonomy = Self.ledgerAutonomy(mode: mode, agent: agent)
        // Keep the exact launched child, not just a pid that could be reused
        // while birth lookup waits on the background ledger queue. Binding
        // checks this child before registration; it is not a liveness claim.
        attachLaneLedger(ChatProcessLedger.bind(
            pid: p.processIdentifier, project: project, agent: agent, preferenceKey: preferenceKey,
            address: address, account: composerProcessAccount?.account ?? startedAccount?.account, initialMetadata: initial,
            staffLaunch: staffLaunch,
            stillCurrent: { [p] in p.isRunning }), ephemeral: ephemeral)
        // ChatLaneLifecycle's OWN tracked transportDir/generation start nil
        // regardless of what `initial` above already wrote -- without this,
        // the FIRST ordinary lifecycle event (observedBusy/observedApproval)
        // would publish a fresh Metadata with transportDir=nil under the
        // plain-replace semantics persist() uses, WIPING what was just set.
        if let transportDir { laneLifecycle?.observedTransport(dir: transportDir, generation: 0) }
        recordLaneMode(mode: mode, agent: agent)
    }

    /// XP-1: publish the launched mode and tier into the ledger row. The tier
    /// is the effective tier as resolved at launch/adoption. Publishing is off-main.
    private func recordLaneMode(mode: String, agent: String) {
        laneLifecycle?.observedMode(mode, autonomy: Self.ledgerAutonomy(mode: mode, agent: agent))
    }

    static func ledgerAutonomy(mode: String, agent: String) -> String? {
        // The tier the Mac resolved for this agent (app defaults, per-agent
        // override, default full), exactly what launch passes to the proxy.
        // nil for agents that have no tier. Display-only; never authority.
        launchAutonomy(agent: agent, defaults: TestPrefsOverride.defaults)
    }
    // Mission m-60289f3a: non-nil only for a transport-capable spawn/adopt
    // (see start()'s useTransport branch and adoptTransportProcess). Purely
    // descriptive -- it is never dialed from here; ChatTransportAdoption
    // owns every real Dial attempt.
    @ObservationIgnored private var transportDir: String?
    @ObservationIgnored private var stdin: FileHandle?
    @ObservationIgnored private var stdoutRead: FileHandle?  // stdout pipe read end; closed in stop() to unblock the reader
    @ObservationIgnored private var readTask: PipeReaderThread?
    // The old-binary "no ready" fallback flush. Tracked so stop()/a
    // restart can cancel it — otherwise (the chat now lives in a
    // registry, so the instance outlives a stop) it could fire ~1.5s
    // later onto a DIFFERENT session started for the same project,
    // dumping stale history and clearing the new session's loading.
    @ObservationIgnored private var fallbackTask: Task<Void, Never>?

    // 120Hz render throttle for streaming/thinking deltas. Incoming
    // tokens accumulate in private buffers; a scheduled flush copies
    // them to the @Published vars at most every ~8.3ms. Without this,
    // each token delta directly mutated @Published (triggering a
    // SwiftUI body eval + markdown re-parse + scrollTo per token),
    // which under fast streaming could queue layout work faster than
    // the main thread drained it.
    // Live-event coalescing buffer (investigation finding #1): tool /
    // tool_result / message events used to mutate the observed `messages`
    // array at EVENT RATE, each in its own MainActor job -- during an agentic
    // burst (parallel Bash/Read/Edit) that alone re-evaluated the transcript
    // 40+x/s, entirely outside the streaming throttle. Live appends now land
    // here and commit to `messages` on the SAME render tick as streaming
    // deltas (scheduleRender/flushRender), so a burst costs one transcript
    // re-eval per tick, not per event. Synchronous consumers of `messages`
    // (send/stop/advanceQueue/sidecar marks/result) call commitLive() first
    // so ordering-sensitive flows never see a stale array.
    @ObservationIgnored private var liveBuf: [ChatMessage] = []

    // Display-only evidence, retained for the newest restorable live replies.
    // Metadata does not invalidate a message or survive transcript replay.
    @ObservationIgnored private var turnMetadata: [UUID: ChatTurnMeta] = [:]
    @ObservationIgnored private var turnMetadataOrder: [UUID] = []
    @ObservationIgnored private var latestTurnReplyForInfo: UUID?

    func recordedMessageInfo(for id: UUID) -> ChatTurnMeta? { turnMetadata[id] }

    private func recordMessageInfoResult(_ event: ChatEvent) {
        guard let id = latestTurnReplyForInfo else { return }
        latestTurnReplyForInfo = nil
        let args = lastStartArgs
        let provider = event.provider ?? args?.agent
        let observedModel = event.model ?? sessionModel
        let requestedModel = args.map(\.model).flatMap { $0.isEmpty || $0 == "default" ? nil : $0 }
        let account = event.account ?? args.map { $0.account.isEmpty ? "default" : $0.account }
        let duration = turnStartedAt.map { Date().timeIntervalSince($0) }
        let input = event.usageReported == false ? nil : event.promptTokens
        let output = event.usageReported == false ? nil : event.outputTokens
        let context: Int?
        if let input, input >= 0, let window = event.contextWindow, window > 0 {
            context = Int(min(100, (Double(input) / Double(window) * 100).rounded()))
        } else {
            context = nil
        }
        turnMetadata[id] = ChatTurnMeta(agent: provider.map(ChatAgentPrefs.label),
                                        model: observedModel ?? requestedModel, account: account,
                                        durationSeconds: duration, promptTokens: input, outputTokens: output,
                                        contextPercent: context, modelWasRequested: observedModel == nil && requestedModel != nil)
        turnMetadataOrder.append(id)
        if turnMetadataOrder.count > 512 {
            turnMetadata.removeValue(forKey: turnMetadataOrder.removeFirst())
        }
    }

    /// Where the reader left saved history when the tab was switched away
    /// (see ChatHistoryPaging.ReadingMemo). Cleared on jump to latest.
    @ObservationIgnored var historyReadingMemo: ChatHistoryPaging.ReadingMemo?

    private func commitLive() {
        guard !liveBuf.isEmpty else { return }
        messages.append(contentsOf: liveBuf)
        liveBuf.removeAll()
        boundMessages()
    }

    private var streamingBuf = ""
    private var thinkingBuf = ""
    private var renderScheduled = false
    // MARK: - Graceful pause for quit (mission m-1066c30f)
    // Fired (and cleared by finishPauseForQuit) the instant `busy` flips
    // false while a quit-time wait is outstanding. Single slot -- only ONE
    // quit-time wait is ever outstanding per chat instance.
    @ObservationIgnored private var busyClearedForQuit: (() -> Void)?
    @ObservationIgnored private var quitBoundedTimer: DispatchWorkItem?
    // Session generation. Task.cancel() is cooperative -- the detached
    // stdout reader only checks isCancelled at the top of its read loop,
    // so a line it already split can still be mid-flight in an
    // `await MainActor.run { handle(line) }` hop when stop() runs. That
    // stale event would then mutate @Published state belonging to the NEXT
    // session. Bumping `generation` in start()/stop() and guarding each
    // main hop on the value captured at spawn makes such late work a no-op.
    // private(set): a deferred-restart caller (ChatActions' stop()+sleep+start()
    // sites) captures this the instant after stop() and threads it back as
    // start(expectedGeneration:), so a start whose wait overlapped a NEWER
    // restart becomes a no-op instead of a duplicate resume (the 14s
    // double-restart class, mission m-b8e348b0). Write stays internal to this
    // instance; only stop()/start() mutate it.
    private(set) var generation = 0
    @ObservationIgnored private var confirmedResumeSession: String?
    @ObservationIgnored private var unconfirmedRelaunch: (session: String, generation: Int, detail: String)?
    @ObservationIgnored private var exactResumeGeneration: Int?
    // Serial queue for writes to the proxy's stdin. FileHandle.write is a
    // BLOCKING write: a small text turn fits the OS pipe buffer and returns
    // at once, but a multi-MB turn (base64 image attachments) or a proxy
    // that is momentarily not draining its stdin (mid image-materialize, a
    // restart window, a full backlog) makes the write block until the proxy
    // reads it. Doing that on the @MainActor thread froze the whole app
    // mid-send (the "disappears after sending a message" beachball). Off the
    // main actor, a slow write can't hang the UI; serial keeps turn order.
    private let stdinQueue = DispatchQueue(label: "com.scarcrux.commandem.chat.stdin", qos: .userInitiated)

    private enum MatrixBridgeWritePhase: Equatable { case armed, writing, written, sealing }
    private struct MatrixBridgeWrite {
      let pending: MatrixBridgeDelivery.Pending
      var phase: MatrixBridgeWritePhase = .armed
      var generation: Int?
      var turnID = ""
      var requestText = ""
      var writtenAt: Date?
    }
    // Local-memory only. Review text is never copied into defaults, trace, or
    // interaction evidence. It survives the fresh proxy's ready drain but is
    // consumed by exactly one successful request write.
    @ObservationIgnored private var matrixBridgeWrite: MatrixBridgeWrite?
    /// Focused transport-test seam. Nil in production; content is never passed.
    @ObservationIgnored var matrixBridgeWriteProbe: (@Sendable (String) -> Void)?
    // Created only from a successful `transition deliver` receipt. This keeps
    // review dismissal and Start clean outside the feedback population: neither
    // crosses the request boundary, so neither can produce a prompt or label.
    var matrixBridgeFeedbackPrompt: MatrixBridgeFeedback.Prompt?

    func armMatrixBridgeDelivery(_ pending: MatrixBridgeDelivery.Pending) {
      matrixBridgeWrite = MatrixBridgeWrite(pending: pending)
    }

    private func matrixBridgeDestinationMatches() -> Bool {
      guard let bridge = matrixBridgeWrite?.pending, let args = lastStartArgs else { return false }
      return bridge.project == args.project && bridge.provider == args.agent
        && (bridge.account.isEmpty ? "default" : bridge.account)
          == (args.account.isEmpty ? "default" : args.account)
        && bridge.model == args.model && bridge.effort == args.effort
    }

    private func beginMatrixBridgeWrite(_ request: String, turnID: UUID) -> String {
      guard var bridge = matrixBridgeWrite, bridge.phase == .armed else { return request }
      let exact = MatrixBridgeDelivery.requestText(
        draft: request, payload: bridge.pending.payload)
      bridge.phase = .writing
      bridge.generation = generation
      bridge.turnID = turnID.uuidString
      bridge.requestText = exact
      matrixBridgeWrite = bridge
      matrixBridgeWriteProbe?("payload_appended")
      return exact
    }

    private func resetMatrixBridgeWrite(_ turnID: UUID, generation writeGeneration: Int) {
      guard var bridge = matrixBridgeWrite, bridge.phase == .writing,
        bridge.generation == writeGeneration,
        bridge.turnID == turnID.uuidString
      else { return }
      bridge.phase = .armed
      bridge.generation = nil
      bridge.turnID = ""
      bridge.requestText = ""
      matrixBridgeWrite = bridge
    }

    private func finishMatrixBridgeWrite(
      _ turnID: UUID, writtenAt: Date,
      generation writeGeneration: Int
    ) {
      guard var bridge = matrixBridgeWrite, bridge.phase == .writing,
        bridge.generation == writeGeneration,
        bridge.turnID == turnID.uuidString
      else { return }
      guard writeGeneration == generation else {
        emitMatrixBridgeDeliveryState(
          bridge, stage: "delivery_unresolved",
          outcome: "unresolved",
          reason: "generation_changed_after_write")
        matrixBridgeWrite = nil
        return
      }
      bridge.phase = .written
      bridge.writtenAt = writtenAt
      matrixBridgeWrite = bridge
      if sessionID?.isEmpty != false {
        emitMatrixBridgeDeliveryState(
          bridge, stage: "delivery_pending",
          outcome: "awaiting_session",
          reason: "request_written")
      }
      sealMatrixBridgeIfReady()
    }

    private func sealMatrixBridgeIfReady() {
      guard var bridge = matrixBridgeWrite, bridge.phase == .written,
        bridge.generation == generation,
        let writtenAt = bridge.writtenAt, let sessionID, !sessionID.isEmpty,
        let args = lastStartArgs, let path = args.commandemPath
      else { return }
      let acceptance = MatrixBridgeDelivery.Acceptance(
        project: args.project, provider: args.agent, account: args.account,
        model: args.model, effort: args.effort, ownerID: contextOwnerID,
        sessionID: sessionID, turnID: bridge.turnID,
        requestText: bridge.requestText, writtenAt: writtenAt)
      guard
        let input = MatrixBridgeDelivery.input(
          reviewArtifact: bridge.pending.reviewArtifact, acceptance: acceptance)
      else {
        emitMatrixBridgeDeliveryState(
          bridge, stage: "delivery_unresolved",
          outcome: "unresolved",
          reason: "receipt_encoding_failed",
          sessionID: sessionID)
        matrixBridgeWrite = nil
        lastError = "Matrix context was sent, but its delivery receipt could not be encoded."
        return
      }
      bridge.phase = .sealing
      // The exact provider session is now captured in `input`; consume the
      // in-memory bridge before the asynchronous seal so a later restart or
      // new transition cannot cause the request bytes to be sent again.
      matrixBridgeWrite = nil
      Task { @MainActor [weak self] in
        let result = await CommandemExec.capture(
          commandemPath: path,
          ["transition", "deliver", "--json", "--delivery-file", "-"],
          stdin: input, timeout: 20)
        guard let self else { return }
        if !result.ok {
          self.emitMatrixBridgeDeliveryState(
            bridge, stage: "delivery_unresolved", outcome: "unresolved",
            reason: "receipt_write_failed", sessionID: sessionID)
          self.lastError =
            "Matrix context crossed the request boundary, but its delivery receipt was not saved."
        } else if let prompt = MatrixBridgeFeedback.prompt(
          deliveryJSON: result.output,
          expectedTransitionID: bridge.pending.transitionID,
          commandemPath: path)
        {
          self.matrixBridgeFeedbackPrompt = prompt
        } else {
          self.lastError =
            "Matrix context was delivered, but its feedback identity could not be verified."
        }
      }
    }

    func rateLastMatrixBridge(_ rating: String) {
      guard var prompt = matrixBridgeFeedbackPrompt,
        !busy,
        !prompt.submitting,
        let arguments = MatrixBridgeFeedback.arguments(prompt: prompt, rating: rating)
      else { return }
      prompt.submitting = true
      prompt.error = nil
      matrixBridgeFeedbackPrompt = prompt
      let identity = prompt.receipt.identity
      Task { @MainActor [weak self] in
        let result = await CommandemExec.capture(
          commandemPath: prompt.commandemPath, arguments, timeout: 20)
        guard let self,
          var current = self.matrixBridgeFeedbackPrompt,
          current.receipt.identity == identity
        else { return }
        if result.ok,
          MatrixBridgeFeedback.accepted(
            output: result.output, prompt: current, rating: rating)
        {
          self.matrixBridgeFeedbackPrompt = nil
        } else {
          current.submitting = false
          current.error = MatrixBridgeFeedback.failureMessage(output: result.output)
          self.matrixBridgeFeedbackPrompt = current
        }
      }
    }

    func dismissMatrixBridgeFeedback() {
      guard matrixBridgeFeedbackPrompt?.submitting != true else { return }
      matrixBridgeFeedbackPrompt = nil
    }

    /// Persist only lifecycle identity for a request whose reviewed bytes may
    /// already have crossed stdin. The payload, request text, and review
    /// artifact never enter this journal. A later provider-session event may
    /// seal only while the same chat generation remains live.
    private func emitMatrixBridgeDeliveryState(
      _ bridge: MatrixBridgeWrite, stage: String, outcome: String, reason: String,
      sessionID: String? = nil
    ) {
      let args = lastStartArgs
      InteractionEventJournal.append(
        InteractionEventRecord(
          eventID: "matrix-delivery-\(bridge.turnID)", stage: stage,
          outcome: outcome, reason: reason,
          projectID: Self.evidenceToken(registryProject.isEmpty ? startedProject : registryProject),
          sessionID: Self.evidenceToken(sessionID ?? ""), turnID: bridge.turnID,
          transitionID: Self.evidenceToken(bridge.pending.transitionID),
          provider: Self.evidenceToken(args?.agent ?? bridge.pending.provider),
          accountID: Self.evidenceToken(args?.account ?? bridge.pending.account),
          requestedModel: Self.evidenceToken(args?.model ?? bridge.pending.model),
          requestedEffort: Self.evidenceToken(args?.effort ?? bridge.pending.effort),
          surface: "chat", source: "matrix_bridge",
          evidenceID: Self.evidenceToken(bridge.pending.payloadRevision)),
        incognito: incognitoActive || args?.privacyMode.usesEphemeralRetention == true)
    }

    private func abandonMatrixBridgeWriteForStop() {
      guard let bridge = matrixBridgeWrite else { return }
      switch bridge.phase {
      case .armed:
        return
      case .writing:
        emitMatrixBridgeDeliveryState(
          bridge, stage: "delivery_unresolved",
          outcome: "unresolved",
          reason: "request_boundary_unknown")
        matrixBridgeWrite = nil
      case .written:
        emitMatrixBridgeDeliveryState(
          bridge, stage: "delivery_unresolved",
          outcome: "unresolved",
          reason: "session_not_observed")
        matrixBridgeWrite = nil
      case .sealing:
        // Sealing consumes matrixBridgeWrite before starting the CLI task.
        matrixBridgeWrite = nil
      }
    }
    // Optional saved-history browsing is a separate source projection. It
    // never replaces the live transcript or invents source IDs from text.
    @ObservationIgnored private let historyChatObject = UUID()
    @ObservationIgnored private var composerRecallHistory = ComposerRecallHistory()
    @ObservationIgnored private var composerRecallActivityEpoch: UInt64 = 0
    @ObservationIgnored private let historyReplay = ChatHistoryReplayCohort()
    @ObservationIgnored private var historyReuse: ChatHistoryReplayCohort.BoundMessages?
    @ObservationIgnored private var historyHelloMatches = false
    @ObservationIgnored private var historyDisplaySession: String?
    // True when the displayed history belongs to the picked session while a
    // fresh live session took over (resume failed). The pager still binds to
    // the picked session; live sessionID legitimately differs.
    @ObservationIgnored private var historyDisplayIsFallback = false
    private(set) var savedHistory: ChatHistoryReplayCohort.Projection?
    private(set) var savedHistoryFailure: String?
#if DEBUG
    @ObservationIgnored var initialHistoryTraceForTesting: ((String) -> Void)?
    @ObservationIgnored var reconcileTraceForTesting: ((String) -> Void)?
#endif
    private func traceInitialHistory(_ detail: String) {
        let provider = lastStartArgs.map { ["codex", "claude"].contains($0.agent) ? $0.agent : "other" } ?? "unknown"
        let project = lastStartArgs?.project ?? registryProject
        let line = "HISTORY-INITIAL-" + detail + " provider=" + provider
            + " project=" + String(project.prefix(128)).debugDescription + " generation=\(generation)"
#if DEBUG
        initialHistoryTraceForTesting?(line)
#endif
        ChatTrace.note(line)
    }
    /// Content-free attribution for the existing empty-ready diagnostic. Counts
    /// describe this exact reconcile call; a missing source is not an empty chat.
    private static func emptyReconcileTrace(project: String, namespace: String, pane: String,
                                            provider: String, session: String?, generation: Int,
                                            before: Int, replay: Int, after: Int,
                                            refusal: String?) -> String {
        let classification: String
        if before > 0 {
            classification = "had_messages_now_empty"
        } else if refusal != nil {
            classification = "refused_empty"
        } else if replay > 0 {
            classification = "had_replay_now_empty"
        } else {
            classification = "legitimate_empty"
        }
        return "EMPTY-AFTER-RECONCILE \(project) namespace=\(namespace.debugDescription)"
            + " pane=\(pane.debugDescription) provider=\(evidenceToken(provider) ?? "unknown")"
            + " session=\((session ?? "<none>").debugDescription) generation=\(generation)"
            + " before=\(before) replay=\(replay) after=\(after)"
            + " refusal=\(refusal ?? "none") classification=\(classification)"
    }
#if DEBUG
    static func emptyReconcileTraceForTesting(namespace: String = "fixture-pane",
                                              session: String? = "fixture-session",
                                              before: Int, replay: Int, refusal: String? = nil) -> String {
        emptyReconcileTrace(project: "Fixture", namespace: namespace, pane: "fixture-object",
                            provider: "codex", session: session, generation: 3,
                            before: before, replay: replay, after: 0, refusal: refusal)
    }
#endif
    // Local saved display only: never a live session/permission authority.
    /// One passive history attempt per chat when its tab is selected after launch.
    @ObservationIgnored var selectionHistoryGate = SelectionHistoryGate()
    @ObservationIgnored private var startupHistoryBinding: (candidate: ChatStartupHistory.Candidate, executable: ChatHistoryExecutableIdentity.Snapshot)?
    var historyCommandemPath: String? { lastStartArgs?.commandemPath ?? startupHistoryBinding?.executable.path }

    /// `afterStart` is the selection path: a tab whose proxy already started (or was
    /// reattached at relaunch) but shows nothing may still take its first page, as
    /// long as it holds no rows, saved history or in-flight turn. The later replay
    /// reconciles through preloadedSID exactly as it does for a launch preload.
    func restoreStartupHistory(_ candidate: ChatStartupHistory.Candidate,
                               executable: ChatHistoryExecutableIdentity.Snapshot,
                               afterStart: Bool = false,
                               stillCurrent: () -> Bool) async {
        guard afterStart ? !busy : (!everStarted && !isRunning), messages.isEmpty, savedHistory == nil,
              ChatStartupHistory.isCurrent(candidate), stillCurrent() else { return }
        let expectedGeneration = generation
        let began = ProcessInfo.processInfo.systemUptime
        let context = "project=\(String(candidate.project.prefix(128)).debugDescription) provider=\(candidate.provider)"
        var result = "FAILED reason=local_page_unavailable"
        ChatTrace.note("HISTORY-STARTUP-LOAD " + context + " conversation_target=40")
        defer {
            let elapsed = Int(max(0, ProcessInfo.processInfo.systemUptime - began) * 1000)
            ChatTrace.note("HISTORY-STARTUP-" + result + " " + context + " elapsed_ms=\(elapsed)")
        }
        let read = await ChatStartupHistory.readDetailed(candidate, executable: executable.path)
        let prepared = read.prepared
        guard !Task.isCancelled, generation == expectedGeneration,
              afterStart ? !busy : (!everStarted && !isRunning),
              messages.isEmpty, savedHistory == nil, stillCurrent(), ChatStartupHistory.isCurrent(candidate),
              ChatHistoryExecutableIdentity.inspect(executable.path) == executable else {
            result = "REFUSED reason=owner_changed"
            return
        }
        guard let prepared else {
            result = "FAILED reason=local_page_unavailable cause=" + read.cause
            return
        }
        let scope = ChatHistoryReplayCohort.Scope(context: .init(project: candidate.project,
            provider: candidate.provider, account: candidate.account), session: candidate.session)
        historyReplay.begin(generation: generation, context: scope.context, priorMessages: [])
        do {
            for row in prepared.page.typedRows { _ = try historyReplay.record(row, generation: generation, scope: scope) }
            historyReplay.recordMetadata(.init(metadata: prepared.metadata), generation: generation)
            let projection = try historyReplay.finish(generation: generation, scope: scope)
            startupHistoryBinding = (candidate, executable)
            savedHistory = projection; savedHistoryFailure = nil
            messages = projection.messages
            preloadedSID = candidate.session
            rebuildFilesTouched(from: projection.messages)
            let conversations = projection.messages.filter { ["user", "assistant"].contains($0.role) }.count
            result = "LOADED rows=\(projection.messages.count) conversations=\(conversations) has_more=\(projection.metadata.hasMore)"
        } catch {
            historyReplay.retire()
            result = "FAILED reason=source_projection"
        }
    }

    // Replayed transcript is buffered and applied as ONE batch on
    // "ready" (or first live content), so the view scrolls to the
    // bottom once instead of chasing every streamed historical line.
    private var historyBuffer: [ChatMessage] = []
    // Field report 2026-09-27 ("strange chat jumps"): a KEPT-ON-CONTINUE
    // restart (routeTierTurn's model/mode-switch restart of the SAME live
    // session) declares the on-screen transcript authoritative the moment
    // `ready` arrives and discards historyBuffer -- but the resumed CLI's
    // replay stream is not guaranteed to have fully landed by then (`ready`
    // is a proxy-side signal, not a hard barrier on the replay). chat_events
    // .log showed shown=147 against the msgs=88 recorded a moment earlier at
    // restart, with only replay=19 visible at reconcile time: ~59 more
    // "historical" rows kept trickling in AFTER reconcileHistory had already
    // decided to keep the preview, and the very next live event's
    // flushHistory() blind-appended that late tail onto the settled
    // transcript -- a burst of already-shown history reappearing as if new,
    // exactly what read as a "jump". Since a KEPT-ON-CONTINUE preview is BY
    // DEFINITION the full authoritative transcript for this session, any
    // "historical" row that arrives after that decision can only be a
    // duplicate of something already on screen, never new content -- so it
    // is dropped rather than buffered. Scoped to this one proven path (not
    // MERGED/REPLACED, which have no such evidence): reset false on every
    // restart in prepareTranscriptForStart, set true only in reconcile
    // History's continuingLiveSession branch.
    private var discardLateHistoricalReplay = false
    // BOUNDED REPLAY. A resumed session's ENTIRE transcript is replayed by
    // `claude --resume` (we can't ask it for fewer events), and holding all of
    // it -- a real 128MB / 193MB session is thousands of rows -- is what made a
    // resumed pane heavy even after the reader was made linear. Retain only the
    // last `maxRetainedHistory` replayed messages: the display clamp already
    // paints just the last 60, and claude keeps the FULL context server-side, so
    // dropping older DISPLAY rows changes nothing the model sees. When we drop
    // any, `historyTruncated` flags it so the transcript can say so honestly.
    static let maxRetainedHistory = 500
    // Trim in bulk once the buffer overshoots by this slack, so trimming is
    // amortized O(1) per append (a removeFirst-per-line would be quadratic --
    // the exact trap the pipe-reader fix just escaped).
    private static let historyTrimSlack = 256
    private(set) var historyTruncated = false

    // Cap the STORED text of a replayed/historical message. The 500-message
    // count clamp bounds HOW MANY rows we keep, but not how BIG each is -- a
    // single giant row (a multi-MB tool dump or pasted file, common in a large
    // resumed session) still materialized in full, and SwiftUI resolves the
    // whole AttributedString (incl. accessibility) on layout. A 220MB session
    // did this across enough rows to hit 27GB RSS and wedge the render loop.
    // Bound each historical row's text; the FULL content stays on disk
    // (`commandem sessions --view`), and the model keeps full context
    // server-side, so this is display-only. 16000 > the 6000 fold threshold,
    // so a folded preview still renders normally.
    static let historicalTextCap = 16000
    static func boundHistorical(_ m: ChatMessage) -> ChatMessage {
        var out = m
        if m.text.count > historicalTextCap {
            out.text = String(m.text.prefix(historicalTextCap)) +
                "\n\n… (truncated saved display preview)"
            out.messageBodyTruncated = true
        }
        // toolResult was only ever bounded by the Go proxy's 8KB wire cap --
        // attached AFTER this bounding on the live path, and never enforced
        // Swift-side (memory audit, 2026-08-09). Enforce the same contract
        // here so a cached/historical row can't smuggle an unbounded dump.
        if let r = m.toolResult, r.count > 8_000 {
            out.toolResult = String(r.prefix(8_000)) + "…"
            out.messageBodyTruncated = true
        }
        return out
    }
    // Set in start() when we optimistically pre-populated `messages` from the
    // transcript cache; the `ready` replay reconciles against it.
    private var preloadedSID: String?

    // appendHistory buffers a replayed message under the retention bound.
    // Dropped outright once a KEPT-ON-CONTINUE reconcile has already run (see
    // discardLateHistoricalReplay): a late-arriving "historical" row past
    // that point can only be a duplicate of the already-authoritative preview.
    private func appendHistory(_ m: ChatMessage) {
        guard !discardLateHistoricalReplay else { return }
        historyBuffer.append(Self.boundHistorical(m))
        if historyBuffer.count > Self.maxRetainedHistory + Self.historyTrimSlack {
            historyBuffer.removeFirst(historyBuffer.count - Self.maxRetainedHistory)
            historyTruncated = true
        }
    }

    // Optional per-resume phase-timing callback. Set by start() when
    // POLARIS_CHAT_TIMING=1; nil otherwise. handle() and the stdout
    // task call it at key boundaries so the user can see where the
    // chat-startup time is actually going. Captures the chat-start
    // wallclock in its closure for cumulative-ms reporting.
    fileprivate var timingLogger: ((String) -> Void)?

    // Identity of the conversation this object is driving. The Chat
    // view (recreated on every tab switch) compares this to decide
    // whether to preserve the running session or restart — so the
    // transcript survives leaving and returning to the Chat tab.
    var controlKey = ""
    private(set) var everStarted = false

    // Resource cleanup if the instance is deallocated while a chat is
    // running. Terminates the subprocess and cancels the read task so
    // the pipe/process/pid are not leaked. Only touches non-@Published
    // fields (safe from nonisolated deinit); the @Published state is
    // irrelevant once the object is being torn down.
    deinit {
        let recoveryStore = recoveryInbox
        let recoveryToken = recoveryLifetime
        if let recoveryStore, let recoveryToken {
            Task { @MainActor in recoveryStore.endLifetime(recoveryToken) }
        }
        if let seed = pendingSuggestionSeed {
            ChatSuggestionEvidence.recordOutcome(seed: seed, stage: "abandoned")
        }
        try? stdoutRead?.close()
        readTask?.cancel()
        fallbackTask?.cancel()
        try? stdin?.close()
        laneLedgerBinding?.close()
        process?.terminate()
        if let wakeObserver { NSWorkspace.shared.notificationCenter.removeObserver(wakeObserver) }
    }

    struct ChatMessage: Identifiable, Hashable {
        /// The "this row has no time" value (the epoch); see parseHistoricalTS.
        static let noTimestamp = Date(timeIntervalSince1970: 0)
        var id = UUID() // source-bound history can preserve an existing UUID
        let role: String  // "user" | "assistant" | "system" | "tool" | "sidecar"
        var text: String  // var so boundHistorical can cap a giant replayed row
        var privacyOverrideUse: ChatPrivacyOverrideUse? = nil
        var timestamp = Date()  // event ts (replay = original) or now
        var historical = false  // replayed from a resumed session
        var notSent = false     // held because the selected model is unavailable on this account
        // Display-only local source provenance. These never identify a live
        // turn, approval or permission and remain absent for legacy messages.
        var sourceID = ""
        var recordRevision = ""
        var messageBodyTruncated = false
        var historyPartial = false
        var historyActivityKind = ""
        var stepCount = 1 // logical reasoning records, never synthesized source rows
        var earlierSteps = 0 // content omitted before this message's retained window
        var historyReportedError = false // source-reported, independent of live tool state
        var queued = false      // sent while a turn was in flight; the
                                // proxy is holding it (released 1/turn)
        // role == "tool": a resolved tool call. toolResult is filled
        // in later when the matching tool_result arrives (correlated
        // by toolID). Rendered as one collapsible call/result row.
        var toolID = ""
        var toolName = ""
        var toolInput = ""
        // filePath: the absolute path a file tool (Read/Edit/Write/...) touched,
        // extracted structurally Go-side. Drives click-to-open on the tool row
        // and the "files touched this session" collection. Empty for non-file
        // tools. A stored value, so ChatMessageRow's == picks up a change.
        var filePath = ""
        var toolResult: String? = nil
        // Latest one-line sub-agent progress (Go `tool_progress`), shown under a
        // still-running Agent row. Cleared in effect when toolResult arrives.
        var toolProgress = ""
        var toolError = false
        // The closed FailureKind classification of a failed tool_result
        // (Go's agents.FailureKind / ToolFailureKindVocab): "" when
        // toolError is false, or for an adapter/path that hasn't reached
        // classification yet. See isNeutralToolFailure.
        var failureKind = ""
        // Provider-neutral references to bounded image bytes materialized by the
        // Go proxy. The local files are transient, so rendering always retains a
        // visible fallback when one has disappeared.
        var toolImages: [ChatImageReference] = []
        // A standalone result row created because its tool call hadn't
        // arrived yet. Identified by THIS flag, not by toolName (an
        // MCP tool may legitimately be named "result").
        var isOrphanResult = false
        // Chat steering (phase 29): the proxy ACCEPTED this send-while-busy
        // message INTO the running turn (accepted_mid_turn) instead of
        // holding it. Rendered as a subtle "steering" state; cleared when
        // the turn's result consumes it. Lives ON the message value so
        // ChatMessageRow's == picks the change up (storm-safe: no shared
        // cross-row state).
        var steering = false
        // Sidecar (phase 30), role == "sidecar": a question asked ALONGSIDE
        // the running turn, answered by a separate one-shot agent. `text`
        // is the question; the answer fills in on sidecar_result (pending
        // spinner until then), errors land inline via sidecarError. All on
        // the message value for the same == reason as `steering`.
        var sidecarAgent = ""
        var sidecarID = ""              // correlation id (the control message's uuid)
        var sidecarStarted = false      // proxy acked with sidecar_start
        var sidecarAnswer: String? = nil // answer (or inline error text)
        var sidecarError = false

        // Display-only provenance for returning a refused manual draft. nil
        // means unknown/automatic origin: never reconstruct it from a label
        // or restore hidden wire/continuation text into the composer.
        var originalPlainText: String? = nil
        var hadImages = false
        var automaticReason: ChatAutomaticReason? = nil
        /// The authorship this turn was sent with. In memory only; a replayed
        /// or restored message has no claim.
        var authorship: ChatPrivacyAuthorship = .unknown
        /// Set when the gate reports this message carried personal data and was
        /// sent. One per message; drives one quiet chip, nothing else.
        var privacyLabel: ChatPrivacyLabel? = nil

        // Neutral-vs-alarm tool-failure styling (CLAUDE.md's 2026-10-13
        // evidence note): of ~120 failed shell tool calls observed in one
        // window, ~109 were the command's OWN ordinary non-zero exit (a
        // grep with no match, a red `go test`) and zero were a guardrail/
        // approval/sandbox denial -- yet every one rendered identically
        // alarm-red, because nothing distinguished them. `exit` and
        // `not_found` (a missing PATH binary, e.g. before the stashguard
        // timeout/tac shims) are judged benign and render in neutral
        // secondary styling with a short "exit N" label.
        //
        // FOLLOW-UP (owner, 2026-10-14, "i still see the red bash commands
        // for simple operations like read"): `usage` joined the neutral set
        // -- the harness's own sleep-chain housekeeping guard and non-Bash
        // tool precondition rejections (unread-before-Edit, an oversized
        // Read, a stale replace string, ...) the agent self-corrects next
        // turn, not a guardrail/approval/sandbox denial. Every OTHER
        // FailureKind (blocked/denied/sandbox/timeout/error) -- INCLUDING
        // an empty failureKind on a toolError event from a path that
        // hasn't been taught to classify -- keeps the red treatment,
        // fail-safe: an unclassified real error must never silently read
        // as benign.
        static let neutralFailureKinds: Set<String> = [
            ToolFailureKindVocab.exit.rawValue, ToolFailureKindVocab.notFound.rawValue,
            ToolFailureKindVocab.usage.rawValue,
        ]

        var isNeutralToolFailure: Bool {
            toolError && Self.neutralFailureKinds.contains(failureKind)
        }

        /// `exitCodeLabelPattern` extracts the number from claude's "Exit
        /// code N" Bash-wrapper prefix or Go's "exit status N" (localShell's
        /// `exec.ExitError` wrap) -- the SAME two text shapes
        /// `classifyToolFailure` matches Go-side. Shared regex so a change
        /// to one side's pattern is a visible drift, not a silent mismatch.
        private static let exitCodeLabelPattern = try? NSRegularExpression(
            pattern: #"(?i)\bexit (?:code|status) (\d+)\b"#)

        /// A short "exit N" label for a neutral-failure tool row, parsed
        /// from the tool_result text; falls back to a bare "exit" when no
        /// number is found (e.g. a not_found classification whose text
        /// doesn't happen to carry the "Exit code N" prefix).
        static func exitLabel(_ text: String?) -> String {
            guard let text, let re = exitCodeLabelPattern else { return "exit" }
            let range = NSRange(text.startIndex..., in: text)
            guard let match = re.firstMatch(in: text, range: range),
                  let numberRange = Range(match.range(at: 1), in: text) else {
                return "exit"
            }
            return "exit \(text[numberRange])"
        }

        /// The short label a neutral-failure tool row shows, picked by
        /// `failureKind` rather than always parsing an exit code: `usage`
        /// (the sleep-chain guard, a precondition rejection) reads as
        /// "retried" -- the agent corrects itself and moves on -- while
        /// `exit`/`not_found` keep the existing "exit N" parse. Shared by
        /// the live row (ChatTranscriptViews) and the settled document
        /// (ChatTranscriptDoc) so the two never drift.
        static func neutralLabel(failureKind: String, text: String?) -> String {
            failureKind == ToolFailureKindVocab.usage.rawValue ? "retried" : exitLabel(text)
        }
    }

    // What this run asked to resume + for which project, so the hello
    // handler can detect a proxy fall-back (asked for a concrete session,
    // got a fresh one) and self-heal the persisted pick.
    private var requestedResume: String?
    // The pick the proxy deliberately skipped as oversized (hello
    // skipped_resume). Its continuation's id arrives with the first `session`
    // event, and the persisted pin moves forward to it then.
    private var repinFrom: String?
    private var startedProject = ""

    // The registry key this chat was created under (set at creation by
    // ChatRegistry.chat(for:)). startedProject is set only by start(), so any
    // trace that fired before a start printed an EMPTY project name -- the
    // untraceable chat_events.log lines in the 2026-08-09 blank-pane field
    // report. Trace attribution only; never drives behavior.
    @ObservationIgnored var registryProject = ""
    // Provider is part of the registry identity. Keeping it explicit lets a
    // pane switch between live provider runtimes without relaunching either.
    @ObservationIgnored var registryAgent = "claude" { didSet { updateRelaunchGuardInventory() } }
    // Explicit adoption is pending until an actual provider session binds it.
    // Restarts restore a scope by exact conversation identity, never by latest.
    @ObservationIgnored private var routedCheckScopeID: String? = nil
    @ObservationIgnored private var routedCheckScopeContext: ChatCheckScopePrefs.Context? = nil
    @ObservationIgnored private var routedCheckScopeSession: String? = nil
    @ObservationIgnored private var freshOrdinaryCheckRecovery = false
    @ObservationIgnored private var pendingCheckScopeID: String? = nil
    @ObservationIgnored private var pendingCheckScopeContext: ChatCheckScopePrefs.Context? = nil
    @ObservationIgnored private var pendingCheckScopeResume: String? = nil
    var checkScopeID: String? {
        get { routedCheckScopeID ?? pendingCheckScopeID }
        set {
            routedCheckScopeID = nil
            routedCheckScopeContext = nil
            routedCheckScopeSession = nil
            pendingCheckScopeID = newValue
            pendingCheckScopeContext = nil
            pendingCheckScopeResume = nil
        }
    }

    private func checkScopeContext(project: String, agent: String, account: String) -> ChatCheckScopePrefs.Context {
        ChatCheckScopePrefs.Context(project: project,
            namespace: registryPreferenceKey.isEmpty ? project : registryPreferenceKey,
            agent: agent.isEmpty ? "claude" : agent, account: account.isEmpty ? "default" : account)
    }

    /// A present but unreadable binding stops before any proxy or transport
    /// launch; it never permits a resume outside the checked workspace.
    private func prepareCheckScope(project: String, agent: String, account: String,
                                   resume: String?, fork: Bool, privacyMode: PrivacyMode) -> Bool {
        let context = checkScopeContext(project: project, agent: agent, account: account)
        freshOrdinaryCheckRecovery = false
        if fork {
            let previous = ChatCheckScopePrefs.resolve(context: context, sessionID: resume)
            let attached = routedCheckScopeContext == context && routedCheckScopeID != nil
            guard case .ordinary = previous, !attached, pendingCheckScopeID == nil else {
                lastError = "Forking a checked conversation into another workspace is not supported. Choose a new conversation instead; the checked workspace is retained."
                return false
            }
        }
        if privacyMode.usesEphemeralRetention {
            let previous = ChatCheckScopePrefs.resolve(context: context, sessionID: resume)
            checkScopeID = nil
            guard case .ordinary = previous else {
                lastError = "A checked conversation cannot resume outside its workspace in a private chat. Choose a new conversation instead."
                return false
            }
            return true
        }
        if let pending = pendingCheckScopeID, !fork {
            if pendingCheckScopeContext == nil {
                pendingCheckScopeContext = context
                pendingCheckScopeResume = resume
            }
            if pendingCheckScopeContext == context, pendingCheckScopeResume == resume {
                routedCheckScopeID = pending
                routedCheckScopeContext = context
                return true
            }
        }
        // Existing checked reconnect callers intentionally omit --resume so Go
        // can select the scope's authoritative SID. Keep only this live exact
        // binding; New/History selection clears it through checkScopeID's setter.
        if routedCheckScopeID != nil, routedCheckScopeContext == context, !fork,
           routedCheckScopeSession != nil,
           resume == nil || resume == routedCheckScopeSession {
            return true
        }
        pendingCheckScopeID = nil
        pendingCheckScopeContext = nil
        pendingCheckScopeResume = nil
        switch ChatCheckScopePrefs.resolve(context: context, sessionID: resume) {
        case .ordinary:
            freshOrdinaryCheckRecovery = resume == nil && !fork
            routedCheckScopeID = nil
            routedCheckScopeContext = nil
            routedCheckScopeSession = nil
            return true
        case .scope(let id):
            routedCheckScopeID = id
            routedCheckScopeContext = context
            routedCheckScopeSession = resume
            return true
        case .refused:
            routedCheckScopeID = nil
            routedCheckScopeContext = nil
            routedCheckScopeSession = nil
            lastError = "This conversation's checked workspace binding cannot be read safely. Resume was stopped. Choose New conversation in the session menu to start fresh; the checked workspace and its records are retained."
            return false
        }
    }

    /// Persist before publishing a resumable SID. The actual accepted session
    /// event, not an inferred latest conversation, joins the two identities.
    private func recordCheckScope(sessionID: String, provider: String) -> Bool {
        guard lastStartArgs?.privacyMode.usesEphemeralRetention != true,
              !isMentionTurn, let args = lastStartArgs else { return true }
        let context = checkScopeContext(project: startedProject, agent: provider, account: args.account)
        guard let scope = routedCheckScopeID else {
            guard freshOrdinaryCheckRecovery else { return true }
            guard ChatCheckScopePrefs.recordFreshOrdinary(sessionID: sessionID, context: context) else {
                notice = "The fresh conversation is active, but its safe resume identity could not be saved. Existing checked records are retained; automatic resume was not updated."
                return false
            }
            return true
        }
        guard ChatCheckScopePrefs.record(scopeID: scope, sessionID: sessionID, context: context) else {
            notice = "The checked workspace is active, but its conversation binding could not be saved. Automatic resume has not been updated."
            return false
        }
        pendingCheckScopeID = nil
        pendingCheckScopeContext = nil
        pendingCheckScopeResume = nil
        routedCheckScopeContext = context
        routedCheckScopeSession = sessionID
        return true
    }
    // App-instance routing only: survives provider-process restarts, expires
    // when this chat is replaced. Never a provider session or permission ID.
    @ObservationIgnored let announceLaneID = UUID().uuidString.lowercased()
    // Tier routing may temporarily run another provider inside this registry
    // slot. Match the accepted launch, exactly as the child environment does.
    var announceAddress: String { (lastStartArgs?.agent ?? registryAgent) + "@" + announceLaneID }
    // The pane-owned preference namespace. Primary panes keep the historical
    // project key; a secondary pane gets its own key so provider/session/draft
    // state cannot overwrite or resume the primary pane's conversation.
    @ObservationIgnored var registryPreferenceKey = ""
    /// The name diagnostics print: the started project once known, else the
    /// registry attribution marked unstarted, else "?".
    var traceProject: String {
        if !startedProject.isEmpty { return startedProject }
        return registryProject.isEmpty ? "?" : "unstarted:\(registryProject)"
    }

    /// Shared by launch and regression tests: provider/model selections must
    /// reach the CLI unchanged on both first and resumed turns.
    static func launchArguments(project: String, mode: String, resume: String?,
                                fork: Bool, model: String, effort: String, agent: String,
                                account: String = "default", workbench: Bool = false,
                                autonomy: String? = nil) -> [String] {
        // Stdlib `flag` quirk: flags MUST precede the positional.
        let isClaude = agent.isEmpty || agent == "claude"
        var args: [String]
        if isClaude {
            args = ["chat", "--agent", "claude", "--mode", mode]
            if !account.isEmpty, account != "default" { args += ["--account", account] }
            if model != "" && model != "default" { args += ["--model", model] }
            // The accepted set is low|medium|high|xhigh|max, matching
            // internal/agents.effortArgs. It was ["low","medium","high"], so
            // picking Extra high or Max SILENTLY passed no --effort and
            // ran at claude's default -- a silent capability loss, not an error.
            if ChatEffortPrefs.all.contains(effort), effort != "default" {
                args += ["--effort", effort]
            }
            if let resume, !resume.isEmpty {
                args += ["--resume", resume]
                if fork { args.append("--fork") } // branch into a new session id
            }
        } else {
            // Non-Claude models use provider-isolated preferences. Codex
            // forwards its OWN effort vocabulary (model_reasoning_effort,
            // provider-isolated pref -- never the Claude tiers); gemini has
            // no verified effort control and passes none (395.1).
            // Grok and Muse run default (every call asks) or Full on purpose
            // (explicit bypass mode plus the full tier, still through the live
            // approval client). Guarded bypass is unsupported, so it asks.
            let watched = agent == "grok" || agent == "muse"
            let full = watched && mode == "bypassPermissions" && autonomy == "full"
            args = ["chat", "--agent", agent, "--mode",
                    watched ? (full ? "bypassPermissions" : "default") : ChatModePrefs.effective(mode, agent: agent)]
            if full { args += ["--autonomy", "full"] }
            if AgentAccountPrefs.supports(agent), !account.isEmpty, account != "default" {
                args += ["--account", account]
            }
            if watched {
                // Grok Build and Muse only run a watched turn (no effort or
                // elevation), so the approval client is always attached. The
                // model is one Grok itself reported (never invented); a saved
                // conversation resumes by id.
                if agent == "grok", model != "" && model != "default" { args += ["--model", model] }
                if let resume, !resume.isEmpty { args += ["--resume", resume] }
                args.append("--approve")
                if workbench { args.append("--workbench") }
                args.append(project)
                return args
            }
            if model != "" && model != "default" { args += ["--model", model] }
            if (agent == "codex" || agent == "antigravity"), effort != "default", ChatEffortPrefs.all(for: agent).contains(effort) {
                args += ["--effort", effort]
            }
            if let resume, !resume.isEmpty { args += ["--resume", resume] }
            if agent.hasPrefix("acp:"), mode != "plan" { args.append("--approve") }
        }
        if workbench { args.append("--workbench") }
        args.append(project)
        return args
    }

    // detectContinuityHint names WHY start() is about to respawn the proxy
    // instead of leaving the live process alone, for the classes ONLY
    // start() can confirm (mission m-b78d462e task 2): a fresh
    // `commandem chat` invocation has no memory of the PREVIOUS invocation's
    // settings, but start() does, via `previous` (lastStartArgs, read by the
    // caller BEFORE this call overwrites it). --fork-session is deliberately
    // NOT one of these -- chat.go/agentproxy.go confirm that one entirely on
    // their own from opts.Fork + opts.ResumeID (effectiveContinuityReason),
    // so a fork here would double-report it.
    //
    // Returns nil (report nothing) when there is no previous launch to
    // compare against (a first-ever start) or this call IS a fork --
    // chat.go already has that one covered.
    //
    // agentSwitch is checked FIRST and does NOT require resume ==
    // liveSessionID: per-provider session tracking means switching provider
    // is a discontinuity BY CONSTRUCTION (there is no shared prefix across
    // providers regardless of which session, if any, the new provider
    // resumes) -- restartResume() itself falls through to the NEW agent's
    // OWN last-known session when the agent differs (see restartResume's
    // `lastStartArgs?.agent == agent` guard), so requiring session equality
    // here would make an agent switch undetectable by construction, exactly
    // backwards from the mission's most explicit example class.
    //
    // The remaining three classes (modeFlip / modelSwitch / profileSwitch)
    // DO require resuming the SAME live session: they only mean anything as
    // "a reset of the conversation in progress" when there IS one in
    // progress being restarted, vs. the user picking a different past
    // conversation via the session picker (mirrors start()'s own
    // `changedConversation` "different session" carve-out just above this
    // call site). Priority among them: modeFlip (the permission-mode/
    // autonomy-tier/arm-toggle respawn, chatKey's identity) before
    // modelSwitch/profileSwitch, the two settings deliberately excluded from
    // chatKey and applied lazily instead (queueModelSwitch /
    // restartOnCurrentSettings) -- an arbitrary but stable tie-break for the
    // rare case more than one changed in the same restart.
    //
    // The returned strings are internal/agents.ContinuityReason's wire
    // values, asserted in lockstep against contract/vocab.json's
    // continuity_reasons by both TestContinuityReasonsMatchContract (Go) and
    // WireVocabTests (Swift) -- a rename on either side fails one of them.
    static func detectContinuityHint(previous: StartArgs?, fork: Bool, resume: String?,
                                      liveSessionID: String?, mode: String, agent: String,
                                      model: String, account: String) -> String? {
        guard !fork, let previous else { return nil }
        if previous.agent != agent { return "agent_switch" }
        guard let resume, !resume.isEmpty, resume == liveSessionID else { return nil }
        if previous.mode != mode { return "mode_flip" }
        if previous.model != model { return "model_switch" }
        if previous.account != account { return "profile_switch" }
        return nil
    }

    /// Identify the departing account only when the next launch requests the
    /// live Codex thread across an account switch on the same project.
    static func codexCarrySourceAccount(previous: StartArgs?, fork: Bool,
                                        resume: String?, liveSessionID: String?,
                                        project: String, agent: String, account: String) -> String? {
        guard !fork, agent == "codex", let previous, previous.agent == agent,
              previous.project == project, let resume, !resume.isEmpty, resume != "@latest",
              resume == liveSessionID else { return nil }
        let source = normalizedAccount(previous.account)
        guard source.caseInsensitiveCompare(normalizedAccount(account)) != .orderedSame else { return nil }
        return source
    }

    // start launches the proxy for `project`. `resume` continues a
    // prior session. Safe to call again after stop(); a no-op if already running.
    // noSeed suppresses the invisible carried-context seeds (compaction
    // re-seed + oversize continuation) for this session, so claude receives
    // exactly what the user typed. Used by the refusal-recovery action:
    // a carried summary is prepended without appearing in the transcript, so
    // it cannot otherwise be ruled out as the trigger.
    func start(commandemPath: String?, project: String, mode: String,
               resume: String?, fork: Bool = false, model: String = "", effort: String = "",
               agent: String = "claude", account: String = "default",
               workbench: Bool = false, noSeed: Bool = false,
               privacyMode: PrivacyMode = .standard,
               handoffFromSession: String? = nil, handoffFromAgent: String? = nil,
               expectedGeneration: Int? = nil,
               allowResumeContinuation: Bool = true,
               requireExactResume: Bool = false,
               authorizeProjectPrivacy: Bool = false,
               callerFile: String = #fileID, callerLine: Int = #line) {
        if SeededDemoWorkspace.active {
            guard let demo = SeededDemoWorkspace.context, demo.simulation != nil else {
                lastError = "Demo workspace: provider connections are disabled. Local planning, files and Git remain available."
                return
            }
            do {
                try demo.admitSimulationStart(commandemPath: commandemPath, project: project,
                    preferenceKey: registryPreferenceKey, agent: agent, registeredAgent: registryAgent,
                    mode: mode, resume: resume, fork: fork, model: model, effort: effort, account: account,
                    workbench: workbench, noSeed: noSeed, ephemeral: privacyMode.usesEphemeralRetention,
                    handoff: handoffFromSession != nil || handoffFromAgent != nil)
            } catch {
                lastError = "Demo simulation refused before launch: " + String(describing: error)
                return
            }
        }
        // Name the code path that asked for this start, so every KEPT/CLEARED/
        // REPLACED trace line says WHY the chat restarted (2026-09-25: this
        // pane restarted twice 14s apart after a relaunch, the second time
        // showing 11 of 152 messages, and nothing recorded which path fired).
        // #fileID/#line evaluate at the CALL site, so no caller changes.
        lastStartCaller = "\(callerFile):\(callerLine)"
        // The last line of defense: whatever asked for this start, another
        // agent's model is never handed to this agent's process.
        var model = model
        if !ChatModelOwnership.check(model, agent: agent, site: "start", key: registryPreferenceKey) {
            notice = ChatModelOwnership.notice(rejected: model, agent: agent)
            model = "default"
        }
        thinkingProvider = agent
        // The soak harness NEVER spawns sessions: it stresses layout with
        // typing + synthesized churn, and a real claude/codex spawn would
        // spend cloud quota nondeterministically (auto-resume fires on the
        // very project switches the soak performs). One central gate here
        // covers every auto-start path.
        if LiveSoak.enabled {
            NSLog("commandem-soak: suppressed chat start for %@", project)
            return
        }
        // SUPERSEDED-RESTART guard (mission m-b8e348b0). A deferred restart
        // (ChatActions' stop() -> sleep(300ms) -> start()) captures `generation`
        // right after its stop() and passes it here. If a NEWER stop()/start()
        // intervened during that wait, `generation` has moved on, so this stale
        // closure must NOT fire a second resume of the same conversation -- the
        // double-KEPT-ACROSS-RESTART / transcript-shrink symptom. routeTierTurn
        // already carried this guard inline; its six sibling deferred-restart
        // sites did not, so a model switch (etc.) whose window overlapped the
        // pane's own .task restart issued two resumes. A `nil` expectation (the
        // ordinary direct callers: the pane, cold-start retry) is unguarded, as
        // before. Placed before `generation &+= 1` so a skip leaves it untouched.
        if let expectedGeneration, generation != expectedGeneration {
            ChatTrace.note("START-SUPERSEDED \(project) expected=\(expectedGeneration) now=\(generation) via=\(lastStartCaller)")
            return
        }
        if let parked = restoredQuotaBinding, !limitResumeInternalLifecycle {
            if parked.matches(project: project, agent: agent, account: account, model: model, resume: resume),
               !fork, !privacyMode.usesEphemeralRetention { return }
            retireRestoredQuota()
            cancelLimitResume(source: .bindingChange)
            quotaHold = nil
            limitResumeControlsAutomaticReset = false
        }
        if let intent = limitResumeSpec, !limitResumeInternalLifecycle {
            // A passive pane reattachment must not start a parked provider.
            // Explicit Stop/Reconnect clears the intent before calling start.
            let sameTarget = project == intent.project && agent == intent.binding.agent
                && Self.limitResumeAccount(account) == intent.binding.account
                && (resume == intent.binding.sessionID || resume == "@latest")
                && lastStartArgs?.model == model && lastStartArgs?.effort == effort
                && lastStartArgs?.mode == mode && !fork
            if sameTarget { return }
            cancelLimitResume(source: .bindingChange)
        }
        if let hold = quotaHold, limitResumeControlsAutomaticReset, !limitResumeInternalLifecycle {
            if hold.covers(agent: agent, account: account, model: model) {
                // Never a silent refusal: say why nothing started.
                notice = "Waiting for the usage limit to reset; the chat resumes by itself. "
                    + "Switch model or agent to continue now."
                return
            }
            // The hold does not cover this target: the switch goes ahead.
            cancelLimitResume(source: .bindingChange)
        }
        guard process == nil else {
            // A start that arrives while a proxy is already live is a no-op;
            // tracing it shows duplicate-start races by name.
            ChatTrace.note("START-SKIPPED \(project) already-running via=\(lastStartCaller)")
            return
        }
        beginRecoveryStream(project: project, privacyMode: privacyMode)
        // Refuse before spawning either a transport host or an unsupported
        // adapter. A rejected explicit request never degrades to silent enable.
        if authorizeProjectPrivacy && (isMentionTurn || transportDir != nil ||
            !["claude", "codex", "gemini"].contains(agent) ||
            ChatTransportPrefs.eligible(agent: agent, privacyMode: privacyMode)) {
            notice = "Project privacy overrides require a supported local stdio chat. Attached and background chats cannot enable them."
            return
        }
        let identity = fork ? nil : LiveChatSessionIdentity(provider: agent, account: account, session: resume)
        if let identity {
            if let owner = LiveChatSessionOwnership.shared.reserve(identity, for: self) {
                showSessionOwner(owner)
                return
            }
            sessionReservation = identity
        }
        defer { if process == nil { releaseSessionOwnership() } }
        guard prepareCheckScope(project: project, agent: agent, account: account,
                                resume: resume, fork: fork, privacyMode: privacyMode) else { return }
        retireSavedHistory()
        retireAnnounceObservations()
        generation &+= 1
        confirmedResumeSession = nil
        unconfirmedRelaunch = nil
        exactResumeGeneration = requireExactResume ? generation : nil
        privacyOwnerClientGeneration = nil
        privacyOverrideUse = nil
        everStarted = true
        relaunchSnapshotStopping = false
        privacyIssue = nil
        privacyRefusedTurn = nil // a new process cannot answer the old one's occurrence
        // Owner spec (notice consolidation): "the session is no longer
        // resumable" clears the interrupted-session banner too. By this
        // point the `process == nil` guard above has already confirmed no
        // live process exists, so this start() is about to replace
        // whatever session the notice described (a fresh spawn, a mode/
        // agent switch, a restart after the proxy exited) -- continuing
        // THAT old session is no longer possible regardless of whether this
        // new one happens to keep its transcript. If the NEW session's own
        // `ready` handler finds a fresh orphan for ITS lane, it re-raises
        // the notice on its own (applyInterruptedNoticeIfAny); this reset
        // only retires a stale one that can no longer be acted on.
        interruptedNotice = false
        if !pendingTierResend {
            tierSuperSession = false
            // The post-send "insist on super" chip deliberately does NOT
            // clear here. It used to, and that was the real mechanism
            // behind "the insist chip disappears almost immediately"
            // (owner report, 2026-10-12): ANY ordinary restart that landed
            // inside the chip's visible window (a quota-hold reconnect, the
            // resume-fallback retry a few lines below, a model switch for
            // an unrelated reason) silently wiped it -- there was never a
            // timer to find. Per spec it now persists until the user's own
            // next routed send resolves (finishTierDecision clears/updates
            // it there) or an explicit dismiss. A genuinely pending
            // "ask"-mode decision, though, DOES need to end here: its
            // resend context targets the session this restart is about to
            // replace, so treat it like an explicit cancel (never silently
            // drop the draft).
            cancelPendingDemotion()
        }
        pendingModelSwitch = false // any (re)start applies the current settings
        requestedResume = resume
        repinFrom = nil
        startedProject = project
        // Stashed so the hello handler can RETRY this exact start once when a
        // specific resume comes back empty (the held-session race: the model-
        // switch flow stops the old claude and respawns 300ms later, but claude
        // refuses to --resume a session still being released, and the old
        // behavior silently accepted a FRESH session + wiped the pick -- the
        // "switching models lands me in a different chat" report, 2026-09-10).
        adapterCapabilities = nil
        capabilityProvider = nil
        negotiatedImages = nil
        negotiatedImagesSession = nil
        let sameProvider = lastStartArgs == nil || lastStartArgs?.agent == agent
        let changedConversation = sameProvider && resume?.isEmpty == false && sessionID != nil && resume != sessionID
        if fork || changedConversation || (sameProvider && lastStartArgs != nil && resume?.isEmpty != false) {
            approvalConversationID = UUID().uuidString
        }
        // Read BEFORE lastStartArgs is overwritten below -- this is the one
        // place that has both the PREVIOUS launch's settings and the new
        // ones, so it is the one place that can confirm mission m-b78d462e's
        // agent/mode/model/profile continuity classes (see
        // detectContinuityHint's doc comment for why this is the right seam).
        let continuityHint = Self.detectContinuityHint(
            previous: lastStartArgs, fork: fork, resume: resume, liveSessionID: sessionID,
            mode: mode, agent: agent, model: model, account: account)
        let codexCarryFromAccount = Self.codexCarrySourceAccount(
            previous: lastStartArgs, fork: fork, resume: resume, liveSessionID: sessionID,
            project: project, agent: agent, account: account)
        let outgoingMayPersist = lastStartArgs?.privacyMode.usesEphemeralRetention != true
        // An account switch on the same provider looks at a different history
        // home. Its empty answer must never blank the transcript on screen.
        let accountSwitch = lastStartArgs.map {
            $0.agent == agent && $0.project == project && $0.account != account
        } == true
        let modelChanged = lastStartArgs.map { $0.model != model } == true
        if accountSwitch || !sameProvider {
            unrecognizedModels.removeAll()
        }
        if accountSwitch || modelChanged || !sameProvider {
            modelLimitDecision?.cancel()
            modelLimitDecision = nil
            modelLimit = nil
            lastError = nil
        }
        if accountSwitch, pendingResend == nil {
            commitLive()
            if let index = messages.lastIndex(where: { $0.role == "user" && $0.notSent }) {
                let message = messages.remove(at: index)
                let sent = sentTurns[message.id] ?? (modelLimitSent?.id == message.id ? modelLimitSent?.turn : nil)
                carryTurnEvidenceForRetry(from: message.id)
                pendingResend = sent?.text ?? ChatAutomaticReason.payloadBody(message.text, known: message.automaticReason)
                pendingResendAuthorship = message.authorship.resent
                pendingResendAutomaticReason = message.automaticReason
                pendingResendRoadmapRef = sent?.roadmapRef
                pendingImages = sent?.images ?? []
                pendingTierWire = sent?.wire
                modelLimitRefusedID = nil
            } else if let interrupted = interruptedSendOnStop {
                interruptedSendOnStop = nil
                if let index = messages.lastIndex(where: { $0.id == interrupted.id }) {
                    messages.remove(at: index)
                }
                carryTurnEvidenceForRetry(from: interrupted.id)
                pendingResend = interrupted.turn.text
                pendingResendAuthorship = interrupted.turn.authorship.resent
                pendingResendAutomaticReason = interrupted.turn.automaticReason
                pendingResendRoadmapRef = interrupted.turn.roadmapRef
                pendingImages = interrupted.turn.images
                pendingTierWire = interrupted.turn.wire
            }
        }
        interruptedSendOnStop = nil
        if lastStartArgs?.agent != agent
            || lastStartArgs.map({ Self.limitResumeAccount($0.account) }) != Self.limitResumeAccount(account)
            || fork || identity == nil
            || identity != LiveChatSessionIdentity(provider: agent, account: account, session: sessionID) {
            lastRealTurnAt = nil
        }
        lastStartArgs = StartArgs(commandemPath: commandemPath, project: project,
                                  mode: mode, model: model, effort: effort,
                                  agent: agent, account: account,
                                  workbench: workbench, noSeed: noSeed,
                                  privacyMode: privacyMode)
        releaseQuotaHoldIfTargetNotCovered()
        // A pane restart cancels the timer in stop() but preserves its hold
        // and queued owner messages. Re-arm only after the new target has
        // passed the existing binding/privacy guards and uncovered holds clear.
        if quotaHold != nil {
            scheduleHoldRelease()
            ChatTrace.note("QUOTA-HOLD rearm path=start timer_armed=\(holdReleaseItem != nil) \(quotaHoldTraceIdentity) \(traceProject)")
        }
        // Restore full-auto ACROSS RELAUNCH/REBOOT: if this project's chat had
        // auto-continue armed, re-arm it. Only a genuine RESUME (not a fresh /
        // forked session) may also fire ONE continuation once the session
        // settles -- and only when the global restart-continue setting is on.
        // The idle_after_reply gate + the 25-cap keep that continuation from
        // looping (there is no no-work halt: a stopped agent is the case
        // auto-continue EXISTS to un-stick).
        let isResume = !fork && (resume?.isEmpty == false)
        // Arm auto-continue if the user explicitly armed THIS project, or (for a
        // project they've never toggled) if the global default-on is set.
        if !isMentionTurn && ChatAutoContinuePrefs.shouldArmOnOpen(for: project) {
            restoringArm = true
            autoContinue = true
            restoringArm = false
            resumeContinuationPending = isResume && ChatAutoContinuePrefs.shouldContinueOnRestart
                && allowResumeContinuation
        }
        guard let commandemPath else {
            // Expected at cold start until the stream resolves the
            // binary — a muted notice, not a red error.
            notice = "Connecting… (resolving the commandem binary)"
            return
        }
        commandemBinaryPath = commandemPath  // reused for the smart-reply fetch
        // Phase timing for chat-resume perf diagnosis. Enabled by
        // POLARIS_CHAT_TIMING=1 in the app's environment. Run the
        // app from a terminal so stderr is visible:
        //   POLARIS_CHAT_TIMING=1 /Applications/Commandem.app/Contents/MacOS/Commandem
        // Cheap when disabled (a single env lookup + nil-check per
        // event).
        let timing = ProcessInfo.processInfo.commandemEnv("CHAT_TIMING") == "1"
        let chatStart = Date()
        let logTiming: (String) -> Void = { phase in
            let ms = Int(Date().timeIntervalSince(chatStart) * 1000)
            FileHandle.standardError.write(Data(
                "commandem-chat-timing(swift): \(String(format: "%6d", ms))ms  \(phase)\n".utf8))
        }
        timingLogger = timing ? logTiming : nil
        timingLogger?("start() called for \(project) resume=\(resume ?? "<none>")")
        // Preserve the OUTGOING session's transcript so switching back to it is
        // instant (the chat is reused per-project, so a session switch wipes it).
        if outgoingMayPersist, let sid = sessionID, !messages.isEmpty {
            ChatTranscriptCache.set(sid, messages)
        }
        prepareTranscriptForStart(resume: resume, fork: fork, project: project, sameProvider: sameProvider,
                                  accountSwitch: accountSwitch)
        streaming = ""
        modelLimit = nil
        lastError = nil
        notice = nil
        costUSD = 0
        tokenUsageReported = false
        promptTokens = 0
        outputTokens = 0
        contextWindow = 0

        let p = Process()
        p.executableURL = URL(fileURLWithPath: commandemPath)
        let isClaude = agent.isEmpty || agent == "claude"
        p.arguments = Self.launchArguments(project: project, mode: mode, resume: resume,
                                           fork: fork, model: model, effort: effort, agent: agent,
                                           account: account, workbench: workbench && checkScopeID == nil,
                                           autonomy: Self.launchAutonomy(agent: agent, defaults: TestPrefsOverride.defaults))
        if authorizeProjectPrivacy {
            guard var authorizedArguments = p.arguments, authorizedArguments.last == project else { return }
            authorizedArguments.insert(contentsOf: ["--authorize-project-privacy", "--privacy-override-client=chat-v1"],
                                       at: authorizedArguments.count - 1)
            p.arguments = authorizedArguments
            privacyOwnerClientGeneration = generation
            // Explicit authorization starts a session, never resends the
            // previous refusal's retained text or a restart continuation.
            privacyReadySuppressionGeneration = generation
            resumeContinuationPending = false
        }
        // Opt into interactive per-tool approval via the environment,
        // NOT a --flag: an older commandem binary errors on an unknown
        // flag but ignores an unknown env var, so a new-app/old-binary
        // skew degrades to prior (no-prompt) behavior instead of
        // breaking chat. The Go proxy still only activates prompts in
        // "default" mode regardless.
        var env = ProcessInfo.processInfo.environment
        env["COMMANDEM_APPROVAL_CONVERSATION"] = approvalConversationID
        // Assigning nil removes any inherited switch signal on ordinary launches.
        env["COMMANDEM_CODEX_CARRY_FROM_ACCOUNT"] = codexCarryFromAccount
        env.removeValue(forKey: "COMMANDEM_CHAT_HANDOFF_FROM_SESSION")
        env.removeValue(forKey: "COMMANDEM_CHAT_HANDOFF_FROM_AGENT")
        // Mission m-b78d462e task 2: tell chat.go/agentproxy.go WHY this
        // start doesn't continue the same live process, when start() alone
        // could confirm it (see detectContinuityHint). Env, not a --flag,
        // for the same skew-safety as every other desktop-only signal here --
        // an older commandem binary ignores an unrecognized env var instead
        // of erroring, and agents.Chat/ChatViaAgent independently validate
        // it (.Valid()) before trusting it either way.
        // Which agent this proxy runs. The agent's own shell commands inherit
        // it, so `commandem announce` run BY an agent knows its sender (skips
        // its own lanes; tells the recipient how to reply).
        env["COMMANDEM_CHAT_AGENT"] = agent
        let laneAddress = agent + "@" + announceLaneID
        env["COMMANDEM_CHAT_ADDRESS"] = laneAddress
        env["COMMANDEM_CHAT_PROJECT"] = project
        // The tab's durable identity, so `commandem announce` can stamp the
        // sender's permanent @name (announce name ls) into the note it stages.
        if registryPreferenceKey.isEmpty {
            env.removeValue(forKey: "COMMANDEM_CHAT_PREFERENCE_KEY")
        } else {
            env["COMMANDEM_CHAT_PREFERENCE_KEY"] = registryPreferenceKey
        }
        // The tab's declared Role (tab context menu), so `commandem announce`
        // can carry it on the note header. Absent = none; never inferred.
        ChatTabRolePrefs.export(into: &env, project: project, preferenceKey: registryPreferenceKey)
        // The tab's Persona (agent definition slug); the Go proxy resolves it
        // and appends its instructions + tool limit (claude). Absent = none.
        ChatTabPersonaPrefs.export(into: &env, project: project, preferenceKey: registryPreferenceKey)
        AdmiralTab.exportCarryOver(into: &env, namespace: registryPreferenceKey.isEmpty ? project : registryPreferenceKey)
        AdmiralTab.exportLaneRole(into: &env, namespace: registryPreferenceKey.isEmpty ? project : registryPreferenceKey)
        // The role this resumed session last ran under, so the proxy can restart
        // with a brief after a role handoff. Fresh sessions export none.
        LaneRoleHistory.exportPrior(into: &env, resume: resume, currentRole: env[AdmiralTab.laneRoleEnvKey] ?? "")
        env.removeValue(forKey: "COMMANDEM_CHAT_CONTINUITY_HINT")
        if let continuityHint { env["COMMANDEM_CHAT_CONTINUITY_HINT"] = continuityHint }
        env["COMMANDEM_PRIVACY_MODE"] = privacyMode.rawValue
        env.removeValue(forKey: "COMMANDEM_CHAT_CHECK_SCOPE")
        if let checkScopeID, !privacyMode.usesEphemeralRetention { env["COMMANDEM_CHAT_CHECK_SCOPE"] = checkScopeID }
        if privacyMode.usesEphemeralRetention {
            env["COMMANDEM_CHAT_INCOGNITO"] = "1"
        } else {
            env.removeValue(forKey: "COMMANDEM_CHAT_INCOGNITO")
        }
        // Bisect a refusal: send only what the user typed. Passed as an ENV
        // var, not a --flag, for the same skew-safety as the approval flags --
        // an older commandem binary errors on an unknown flag but ignores an
        // unknown env var, so new-app/old-binary degrades to prior behavior.
        if noSeed { env["COMMANDEM_CHAT_NO_SEED"] = "1" }
        if let sourceSession = handoffFromSession?.trimmingCharacters(in: .whitespacesAndNewlines),
           !sourceSession.isEmpty {
            env["COMMANDEM_CHAT_HANDOFF_FROM_SESSION"] = sourceSession
            if let sourceAgent = handoffFromAgent?.trimmingCharacters(in: .whitespacesAndNewlines),
               !sourceAgent.isEmpty {
                env["COMMANDEM_CHAT_HANDOFF_FROM_AGENT"] = sourceAgent
            }
        }
        // Claude uses its hook gate; watched Codex/Gemini use their native
        // bidirectional protocols; local models use Commandem's own tool loop;
        // Antigravity now uses a Commandem-installed PreToolUse hook (its own
        // headless stream has no bidirectional transport, so the hook is the
        // only answering surface -- see internal/agents/antigravityapproval.go).
        if isClaude || agent == "codex" || agent == "gemini" || agent == "local" || agent == "antigravity" {
            env["COMMANDEM_CHAT_APPROVE"] = "1"
        }
        // Elevated approval (opt-in, persisted): let normally-denied tools
        // (git push / gh / curl / wget / WebFetch) PROMPT instead of being
        // hard-walled. Passed via env for the same skew-safety as APPROVE (an
        // old binary ignores an unknown env var). The Go proxy still keeps the
        // hard floor and only honors this alongside a live approval gate.
        if (isClaude || agent == "codex" || agent == "gemini" || agent == "local"),
           TestPrefsOverride.defaults.bool(forKey: "commandem.chatAllowElevated") {
            env["COMMANDEM_CHAT_ALLOW_ELEVATED"] = "1"
        }
        // Hard-floor override arm (opt-in, persisted): with the live gate, the
        // ENTIRE floor -- hard floor included (ssh/scp/rsync/nc, cloud CLIs,
        // publishers, git history rewrite) -- routes to the approval prompt
        // instead of being walled, and each approval is logged kind="override".
        // Standing user-authored "never" rules still win. The Go proxy only
        // honors this alongside a live gate (fail-safe), and it lifts elevated
        // implicitly (the whole floor drops from the argv wall). Skew-safe: an
        // old binary ignores the unknown env var.
        if (isClaude || agent == "codex" || agent == "gemini" || agent == "local"),
           TestPrefsOverride.defaults.bool(forKey: "commandem.chatAllowOverride") {
            env["COMMANDEM_CHAT_ALLOW_OVERRIDE"] = "1"
        }
        // Full-auto autonomy contract: only meaningful in bypassPermissions mode
        // (the Go proxy ignores it otherwise). guarded/guarded-web install the
        // scoped gate (reversible auto, outward prompts); full = true full auto.
        // Skew-safe: an old binary ignores the unknown env var (prior behavior).
        if let tier = Self.launchAutonomy(agent: agent, defaults: TestPrefsOverride.defaults) {
            // Default tier is "full" (owner decision 2026-11-18, paired with the
            // bypassPermissions mode default); an explicit stored tier wins. Set the env
            // ALWAYS (not only when non-standard) so the app's choice is
            // authoritative over the CLI's own default -- an explicit "standard"
            // must still read as standard even though the CLI default moved to
            // guarded. Skew-safe: an old binary ignores the unknown env var.
            env["COMMANDEM_CHAT_AUTONOMY"] = tier
        }
        // Negotiate source-paged display only with this app's retained Codex
        // reader. An older CLI ignores the env key; actual typed metadata must
        // still qualify. Direct launch and a NEW transport host share this env.
        env = ChatHistoryClientCapability.applying(to: env, agent: agent,
            usesEphemeralRetention: privacyMode.usesEphemeralRetention)
        p.environment = env

        let launchedAccount = ComposerMeterAccount.processAccount(arguments: p.arguments ?? [])

        // Mission m-60289f3a (chat-survive-app-recovery), default OFF
        // (ChatTransportPrefs.enabled): spawn a SEPARATE, long-lived HOST
        // process (unchanged `commandem chat --transport unix-v1` -- the
        // Go kernel's own `run` callback only starts the provider once
        // something attaches, so the host alone does nothing) and redirect
        // `p` (the process this instance actually reads/writes) to the
        // thin --transport-attach CLIENT bridge instead of a plain stdio
        // spawn. `p` stays the ONE process this instance tracks/signals --
        // everything below (ledger binding, pipes, readTask) is unchanged
        // and does not know or care that `p` is a bridge rather than the
        // provider itself. The host is deliberately fire-and-forget: losing
        // the Swift Process wrapper does not terminate the child (Foundation
        // never signals on deinit), and this mode's own doc comment in
        // cmd/commandem/chat_transport.go notes the host's stdio is unused.
        // A host-spawn failure degrades to the ORIGINAL plain stdio args
        // already built above -- this feature must never be able to strand
        // a chat that would otherwise have worked.
        if ChatTransportPrefs.eligible(agent: agent, privacyMode: privacyMode) {
            let directory = ChatTransportAdoption.freshTransportDirectory()
            let tab = ChatTransportAdoption.tabIdentity(preferenceKey: registryPreferenceKey, project: project)
            if (try? FileManager.default.createDirectory(
                at: directory, withIntermediateDirectories: true,
                attributes: [.posixPermissions: 0o700])) != nil {
                let host = Process()
                host.executableURL = URL(fileURLWithPath: commandemPath)
                host.arguments = (p.arguments ?? []) + ["--transport=unix-v1",
                    "--transport-dir=\(directory.path)", "--transport-tab=\(tab)"]
                host.environment = env
                host.standardInput = Pipe()
                host.standardOutput = Pipe()
                host.standardError = Pipe()
                if (try? host.run()) != nil {
                    transportDir = directory.path
                    p.arguments = ["chat", "--transport=unix-v1", "--transport-attach",
                        "--transport-dir=\(directory.path)", "--transport-generation=0",
                        "--transport-offset=0", project]
                }
            }
        }

        let inPipe = Pipe()
        let outPipe = Pipe()
        p.standardInput = inPipe
        p.standardOutput = outPipe
        // Diagnostic stderr passthrough: when timing is enabled,
        // forward the Go proxy's stderr to the app's stderr so the
        // user sees commandem-chat-timing lines from the Go side
        // (POLARIS_CHAT_TIMING=1 in the proxy writes there). Without
        // this the proxy's stderr lands in a discarded Pipe and the
        // Swift-only half of the timing is all the user sees.
        if timing {
            p.standardError = FileHandle.standardError
        } else {
            p.standardError = Pipe()  // discard; errors arrive as ChatEvent
        }

        do {
            try p.run()
        } catch {
            retireRecoveryStream()
            lastError = "chat spawn failed: " + UserErrorText.describe(error, fallback: "The chat process did not start.")
            mentionEvent?("error")
            return
        }
        timingLogger?("commandem-chat spawned (pid \(p.processIdentifier))")
        // Durable record for ChatProcessLedger.reconcileOrphansFromPreviousLaunch:
        // a CRASH (unlike stop()) never reaches the removal below, so the next
        // launch can find and clean up this pid if it's still alive then.
        // preferenceKey carries the exact pane/tab namespace so a reconciled
        // orphan can be attributed to the one tab it belonged to (session-
        // restore reliability, 2026-10-12) -- not just "this project".
        composerProcessAccount = (project, isClaude ? "claude" : agent, launchedAccount)
        bindLaneLedger(process: p, project: project, agent: agent,
                       address: laneAddress, ephemeral: privacyMode.usesEphemeralRetention, mode: mode)
        process = p
        watchAdmiralExit(p)
        LiveChatRelaunchRecovery.active?.observed(self)
        scheduleInitialRelaunchBaseline()
        stdin = inPipe.fileHandleForWriting
        let readHandle = outPipe.fileHandleForReading
        stdoutRead = readHandle
        // Capture while the handle is unquestionably open. Calling the
        // FileHandle.fileDescriptor accessor after stop() closes it raises an
        // Objective-C exception, even when the eventual POSIX read is safe.
        let readFD = readHandle.fileDescriptor
        loading = true  // until the proxy's `ready` boundary

        // Reader runs on a DETACHED task so the byte->line accumulator
        // is off the main actor. The prior `for try await line in
        // handle.bytes.lines` ran on main (captured from this
        // @MainActor method), and AsyncBytes iterates a byte at a
        // time -- for a resumed chat with 81 historical events
        // totaling multi-MB of JSON, that round-tripped main per
        // byte, producing the 15-second hello-to-ready gap the
        // timing probe surfaced. Read in pipe-buffer-sized chunks,
        // split on '\n' off-main, hop to main per LINE (where the
        // @Published state writes have to happen anyway).
        // Captured at spawn; every main-actor hop below no-ops if stop()
        // (or a fresh start()) has since bumped `generation`, so a line
        // already split before cancellation can't mutate the next
        // session's state.
        let gen = generation
        let recoveryRegistration = self.recoveryRegistration
        // A dedicated thread, not Task.detached: see PipeReaderThread for the
        // pool-starvation mechanism (2026-11-25). Line split, cursor compaction
        // and one main hop per chunk are unchanged.
        readTask = PipeReaderThread(
            fd: readFD, kind: "chat", name: "commandem.chat.reader",
            firstByte: { [weak self] in
                guard let self, self.generation == gen else { return }
                self.timingLogger?("first byte from proxy")
            },
            lines: { [weak self] batch in
                { @MainActor in
                    guard let self, self.generation == gen else { return }
                    for line in batch {
                        guard self.generation == gen else { return }
                        self.handle(line, recoveryRegistration: recoveryRegistration)
                    }
                }
            },
            ended: { [weak self] in
                { @MainActor in
                    guard let self, self.generation == gen else { return }
                    self.handleReaderEnded()
                }
            })
        // Resilience against an older `commandem` binary that doesn't
        // emit `ready` (the app shells a separately-installed CLI):
        // if a resumed transcript is still buffered shortly after
        // start, show it anyway rather than strand it — and end the
        // loading state so an old binary can't leave it spinning.
        fallbackTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: 1_500_000_000)
            if Task.isCancelled { return }
            self?.flushHistory()
            self?.loading = false
        }
    }

    /// Mission m-60289f3a (chat-survive-app-recovery), the Swift "Swift
    /// follow-up" half: wires an ALREADY-SPAWNED, ALREADY-DIALED
    /// `commandem chat --transport-attach` process into THIS instance,
    /// exactly as start()'s tail wires a freshly spawned one. Deliberately
    /// NOT a variant of start() that also knows how to spawn -- the spawn +
    /// dial-success decision belongs to ChatTransportAdoption (the
    /// launch-time reservation step, which must decide adopt-vs-reap BEFORE
    /// any CommandemChat exists for this entry), so by the time this is
    /// called the process is already running and already past its
    /// "attached" handshake.
    ///
    /// Called ONLY on a chat that has never started (process == nil): the
    /// reservation step always calls this on a freshly vended
    /// ChatRegistry.shared.chat(...) instance, so there is nothing on
    /// screen yet to deduplicate against -- the replayed journal (which
    /// includes the provider's own historical-resume replay, if any, plus
    /// whatever was buffered after that) lands through the exact same
    /// handle(_:) pipeline an ordinary resume already uses, including the
    /// existing historical-replay and pending-approval (`confirm`) handling.
    /// A second call while already running is a no-op, matching start()'s
    /// own "already live" guard.
    func adoptTransportProcess(_ p: Process, inPipe: Pipe, outPipe: Pipe, leftover: Data = Data(),
                               project: String, agent: String, transportDir: String,
                               transportGeneration: UInt64, commandemPath: String?, ledgerAccount: String? = nil) {
        guard process == nil, p.isRunning else { return }
        beginRecoveryStream(project: project, privacyMode: .standard)
        retireSavedHistory()
        retireAnnounceObservations()
        generation &+= 1  // this instance's own session counter, distinct from transportGeneration
        everStarted = true
        startedProject = project
        self.transportDir = transportDir
        let preferenceKey = registryPreferenceKey.isEmpty ? nil : registryPreferenceKey
        // The adopted process runs on the tab's saved account. Recording
        // "default" made a later restart omit --account, so the provider used
        // another home and could not find the conversation (2026-12-06).
        let runtimeAccount = ComposerMeterAccount.processAccount(
            ledgerAccount: ledgerAccount, arguments: p.arguments ?? [])
        composerProcessAccount = (project, agent, runtimeAccount)
        let hasAccountEvidence = ledgerAccount?.isEmpty == false || (p.arguments ?? []).contains {
            $0 == "--account" || $0.hasPrefix("--account=")
        }
        let adoptedAccount = hasAccountEvidence || !AgentAccountPrefs.supports(agent) ? runtimeAccount
            : AgentAccountPrefs.account(agent: agent, for: project, preferenceKey: preferenceKey)
        // Mode, model and effort come from the same saved tab settings, so a
        // restart of an adopted chat does not fall back to defaults.
        let pk = preferenceKey ?? project
        lastStartArgs = StartArgs(commandemPath: commandemPath, project: project,
                                  mode: ChatModePrefs.mode(for: project, agent: agent, preferenceKey: pk),
                                  model: ChatModelPrefs.model(for: project, agent: agent, preferenceKey: pk),
                                  effort: ChatEffortPrefs.effort(for: project, agent: agent, preferenceKey: pk),
                                  agent: agent, account: adoptedAccount,
                                  workbench: false, noSeed: false, privacyMode: .standard)
        var initial = ChatLaneLifecycle.initialMetadata
        initial.transportDir = transportDir
        initial.transportGeneration = transportGeneration
        let adoptedMode = ChatModePrefs.mode(for: project, agent: agent, preferenceKey: pk)
        initial.mode = adoptedMode
        initial.autonomy = Self.ledgerAutonomy(mode: adoptedMode, agent: agent)
        attachLaneLedger(ChatProcessLedger.bind(
            pid: p.processIdentifier, project: project, agent: agent, preferenceKey: preferenceKey,
            address: agent + "@" + announceLaneID, account: runtimeAccount, initialMetadata: initial,
            stillCurrent: { [p] in p.isRunning }), ephemeral: false)
        // See bindLaneLedger's matching call: ChatLaneLifecycle's own tracked
        // fields start nil regardless of `initial` above, so the first
        // ordinary lifecycle event would otherwise wipe transportDir.
        laneLifecycle?.observedTransport(dir: transportDir, generation: transportGeneration)
        recordLaneMode(mode: adoptedMode, agent: agent)
        process = p
        watchAdmiralExit(p)
        LiveChatRelaunchRecovery.active?.observed(self)
        stdin = inPipe.fileHandleForWriting
        let readHandle = outPipe.fileHandleForReading
        stdoutRead = readHandle
        let readFD = readHandle.fileDescriptor
        loading = true
        let gen = generation
        let recoveryRegistration = self.recoveryRegistration
        // Process any bytes the reservation step already pulled out of the
        // pipe while hunting for the "attached" control line BEFORE this
        // loop starts its own read -- those bytes will never arrive again.
        // Split on newlines the same way the ordinary readTask does; any
        // trailing partial line (no newline yet) seeds the loop's buffer
        // instead of being handed to handle() incomplete.
        var seedBuffer = Data()
        if !leftover.isEmpty {
            var cursor = leftover.startIndex
            while let nl = leftover[cursor...].firstIndex(of: 0x0A) {
                let line = Data(leftover[cursor..<nl])
                cursor = leftover.index(after: nl)
                if !line.isEmpty { handle(line, recoveryRegistration: recoveryRegistration) }
                guard generation == gen else { return }
            }
            if cursor < leftover.endIndex { seedBuffer = Data(leftover[cursor...]) }
        }
        readTask = PipeReaderThread(
            fd: readFD, kind: "chat", name: "commandem.chat.reader", seed: seedBuffer,
            lines: { [weak self] batch in
                { @MainActor in
                    guard let self, self.generation == gen else { return }
                    for line in batch {
                        guard self.generation == gen else { return }
                        self.handle(line, recoveryRegistration: recoveryRegistration)
                    }
                }
            },
            ended: { [weak self] in
                { @MainActor in
                    guard let self, self.generation == gen else { return }
                    if AdmiralTab.isTab(namespace: self.registryPreferenceKey) {
                        self.handleReaderEnded()
                        return
                    }
                    self.retireRecoveryStream()
                    self.connected = false
                    self.busy = false
                    self.loading = false
                }
            })
    }

    /// One transcript line per terminal failure, so the history keeps what the
    /// dock clears. An identical consecutive line is not repeated.
    @ObservationIgnored private var failureAwaitingRecovery = false
    private func recordFailureLine(_ text: String) {
        failureAwaitingRecovery = true
        let line = "Chat error: " + text
        if messages.last(where: { $0.role == "system" })?.text == line { return }
        messages.append(ChatMessage(role: "system", text: line))
    }

    /// The matching line when the chat is live again after a recorded failure.
    private func recordRecoveryLine() {
        guard failureAwaitingRecovery else { return }
        failureAwaitingRecovery = false
        messages.append(ChatMessage(role: "system", text: "Recovered: the chat is connected again."))
    }

    @ObservationIgnored private var admiralEOF: (generation: Int, midTurn: Bool)?

    private func watchAdmiralExit(_ proxy: Process) {
        guard AdmiralTab.isTab(namespace: registryPreferenceKey), proxy.terminationHandler == nil else { return }
        let expectedGeneration = generation
        let exited: @Sendable (Process) -> Void = { [weak self] terminated in
            Task { @MainActor in
                guard let self, self.generation == expectedGeneration,
                      self.process === terminated else { return }
                // A final quota or sign-in error may still be in the pipe.
                // Normally EOF finishes the exit. Bound the wait in case a
                // subprocess inherited the pipe and never closes it.
                if self.admiralEOF?.generation != expectedGeneration {
                    try? await Task.sleep(for: .milliseconds(500))
                }
                self.finishAdmiralExit(terminated, expectedGeneration: expectedGeneration)
            }
        }
        proxy.terminationHandler = exited
        // A fast-failing child can exit before registration. The exit guard
        // deduplicates this observation and any subsequent notification.
        if !proxy.isRunning { exited(proxy) }
    }

    private func finishAdmiralExit(_ proxy: Process, expectedGeneration: Int) {
        guard generation == expectedGeneration, process === proxy, !proxy.isRunning,
              AdmiralTab.isTab(namespace: registryPreferenceKey) else { return }
        let drained = admiralEOF?.generation == expectedGeneration
        let interrupted = busy || providerTurnOpen || (drained && admiralEOF?.midTurn == true)
        admiralEOF = nil
        // An old pipe batch or EOF may still be queued past the drain deadline.
        generation &+= 1
        retireExitedProxyForDisconnectedSend()
        if !drained { handleReaderEnded() }
        LiveChatRelaunchRecovery.active?.admiralProcessExited(self,
            generation: expectedGeneration, midTurn: interrupted)
    }

    /// The proxy's stdout closed while this generation was current. The owner
    /// asked for none of that, so say so: with no error already explaining it,
    /// name the disconnect so the dock can show a reason and Reconnect.
    func handleReaderEnded() {
        apiRetryNotice = nil
        if process != nil, AdmiralTab.isTab(namespace: registryPreferenceKey) {
            admiralEOF = (generation, busy || providerTurnOpen)
        }
        if busy { noteTurnFailed(failureClass: "transport_eof") }
        retireRecoveryStream()
        connected = false
        busy = false
        loading = false
        if lastError == nil, quotaHold == nil, privacyIssue == nil, reconnectStatus == nil,
           limitResumeController?.pending == nil {
            lastError = "Agent disconnected: the chat process ended unexpectedly."
        }
        mentionEvent?("eof")
        LiveChatRelaunchRecovery.active?.observed(self)
        if let proxy = process, admiralEOF?.generation == generation {
            finishAdmiralExit(proxy, expectedGeneration: generation)
        }
    }

    /// The bridge's sideband discriminator (chat_transport_attach.go's
    /// chatTransportAttachControl) -- matched against raw line bytes before
    /// paying for a full JSON decode, since it is checked on EVERY line of
    /// EVERY chat (transport-capable or not).
    nonisolated static let chatTransportControlMarker = Data("chat_transport_control".utf8)

    /// Decodes ONLY the fields this app actually consumes (generation, to
    /// feed the ledger so a FUTURE reattach knows what to ask for). barrier/
    /// high_water/command_high_water/offset are diagnostic on the Go side
    /// and not needed here: offset-based resume tracking was deliberately
    /// deferred for this first landing in favor of content-safe full replay
    /// into an always-empty freshly adopted chat (see adoptTransportProcess's
    /// doc comment) -- there is nothing on screen yet to need a precise
    /// resume point against.
    struct ChatTransportControlLine: Decodable {
        let kind: String
        let generation: UInt64
        enum CodingKeys: String, CodingKey {
            case kind = "chat_transport_control"
            case generation
        }
    }

    // send writes one user turn (text + optional base64-PNG images).
    // The Go proxy wraps it into claude's stream-json envelope — the
    // window only ever speaks {"text":...,"images":[...]}.
    // maybeAutoContinue auto-sends a bounded continuation after a turn ends, so
    // a full-auto chat runs without a human sending each turn. Returns true when
    // it fired (the caller then skips smart replies). Guardrails: armed only,
    // within the turn budget, no pending decision (confirm/plan/flag), a live
    // process, and no draft the user is mid-typing. The actual send is deferred
    // a beat so the finished turn paints first and a burst can't hammer the
    // proxy; re-checks the guards at fire time (the user may have taken over).
    // ---- outcome instrument (docs/design-stuck-aware-auto-continue.md, slice 1)
    // The loop's own record of what it decided and what came back. Before this
    // nobody could say whether a nudge un-sticks a session or spends quota for
    // nothing, because `turnDidWork` was computed and thrown away and no line
    // was written anywhere.
    //
    // Every path below appends to <support>/autocontinue_outcomes.jsonl via
    // AutoContinueOutcomeLog -- the SAME file and field set
    // cmd/commandem/autocontinue_outcome.go writes for `commandem nudge`, with
    // source "gui". One file, both surfaces, so `commandem stalled --outcomes`
    // reads GUI and CLI continuations as one series rather than two.

    /// The consult sidecar, injected. nil = the deterministic rule decides
    /// (the shipped default; the pref alone does not spend anything).
    nonisolated(unsafe) static var consultProvider: ((String) -> String?)?

    /// Whether the turn preceding the armed nudge made tool calls.
    private var lastTurnDidWork = true
    /// When that turn ended -- the idle clock the state gate reads.
    private var lastTurnEndedAt: Date?
    /// Set when a continuation was sent, so the FOLLOWING result fills
    /// next_turn on its line rather than on an unrelated one.
    private var awaitingAutoResult = false
    private var awaitingAutoOutcome: (id: String, generation: Int)?
    /// Tool-use counts of the last few continuation results, for dry_twice.
    private var recentAutoNextTurnToolUses: [Int] = []

    /// currentSessionState evaluates the shared three-valued state for THIS
    /// chat. Every input is local: the app owns this session, so "busy" is the
    /// in-flight signal and lastTurnEndedAt is the idle clock.
    func currentSessionState() -> SessionStateSwift {
        SessionStateSwift.state(
            tail: ContinuationPrompt.lastAssistantText(messages) ?? "",
            goal: ContinuationPrompt.goalFrom(messages) ?? "",
            agentSpokeLast: messages.last(where: { $0.role == "user" || $0.role == "assistant" })?
                .role == "assistant",
            busy: busy,
            idle: lastTurnEndedAt.map { Date().timeIntervalSince($0) } ?? 0,
            window: SessionStateSwift.idleWindow(autoContinueDelaySec: autoContinueDelaySec))
    }

    /// logAutoOutcome writes one line. Best-effort: a telemetry write must
    /// never fail the nudge it is measuring.
    ///
    /// evaluatedAfterIdle distinguishes the two ways a line can be written:
    /// `false` for an IMMEDIATE backstop (kill / quota / completion-or-
    /// waiting / dry_twice) decided synchronously the instant the preceding
    /// turn ended, with the idle timer never consulted; `true` for a
    /// decision reached only after the idle window actually elapsed inside
    /// the armed DispatchWorkItem. nil leaves it unrecorded (the quota
    /// "resume" wake marker, which is neither). idleWindowSec is read from
    /// the live pref at every call so the line always states the threshold
    /// that was in effect, whether or not it was the reason for this decision.
    func logAutoOutcome(composer: String, kind: String, state: String, turnDidWork: Bool,
                        decision: String, decisionSource: String,
                        haltReason: String? = nil, resumedAfter: String? = nil,
                        replyLen: Int? = nil, evaluatedAfterIdle: Bool? = nil) {
        guard !incognitoActive, lastStartArgs?.privacyMode.usesEphemeralRetention != true else {
            awaitingAutoOutcome = nil
            return
        }
        let outcome = AutoContinueOutcome(
            project: startedProject, sessionID: sessionID, composer: composer,
            kind: kind, state: state, turnDidWorkBefore: turnDidWork,
            remaining: autoContinueRemaining, decision: decision,
            decisionSource: decisionSource, haltReason: haltReason,
            resumedAfter: resumedAfter,
            consultReplyLen: replyLen,
            agent: lastStartArgs?.agent, account: lastStartArgs?.account,
            evaluatedAfterIdle: evaluatedAfterIdle,
            idleWindowSec: SessionStateSwift.idleWindow(autoContinueDelaySec: autoContinueDelaySec))
        AutoContinueOutcomeLog.append(outcome)
        if haltReason == nil && (decision == "continue" || decision == "fallback") {
            if let id = outcome.outcome_id { awaitingAutoOutcome = (id, generation) }
        }
    }

    /// Evidence is consumed before queue advancement, independently of the
    /// existing dry-twice counters. A replaced process or human takeover must
    /// leave the measurement missing, not attach a later unrelated result.
    func completeAutoOutcome(toolUses: Int) {
        guard let pending = awaitingAutoOutcome else { return }
        awaitingAutoOutcome = nil
        guard pending.generation == generation, !incognitoActive,
              lastStartArgs?.privacyMode.usesEphemeralRetention != true else { return }
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: toolUses), outcomeID: pending.id)
    }

    /// recordAutoResult closes the loop: the turn that FOLLOWED a continuation
    /// just ended, so its tool-use count becomes that line's evidence.
    func recordAutoResult(toolUses: Int) {
        guard awaitingAutoResult else { return }
        awaitingAutoResult = false
        consecutiveAutoContinueQuotaWaits = 0
        recentAutoNextTurnToolUses.append(toolUses)
        if recentAutoNextTurnToolUses.count > 4 { recentAutoNextTurnToolUses.removeFirst() }
    }

    // autoContinueShouldHalt is RETAINED ONLY for the restart-continue path's
    // legacy contract and its existing test. It is NOT the loop's policy: the
    // loop stopped halting on a zero-tool turn when the owner pointed out that
    // a stopped, idle agent is precisely what auto-continue exists to un-stick
    // (2026-09-06). What bounds the loop now is the idle_after_reply gate
    // (SessionStateSwift), the turn budget, and the dry_twice escalation --
    // see maybeAutoContinue.
    static func autoContinueShouldHalt(armed: Bool, turnDidWork: Bool) -> Bool {
        armed && !turnDidWork
    }

    // autoMarkerLabel: the transcript marker for an auto-sent turn. Pure so the
    // "a custom prompt shows its text, not the word custom" contract is
    // unit-tested (AutoContinueMarkerTests).
    nonisolated static func autoMarkerLabel(kind: String, remaining: Int, sentText: String) -> String {
        kind == "custom"
            ? "\u{27F3} auto-continue (\(remaining) left): \(clipText(sentText, 100))"
            : "\u{27F3} auto-continue: \(kind) (\(remaining) left)"
    }

    /// Why auto-continue stopped itself. nil = keep going.
    enum AutoHalt: String {
        case awaitingDecision  // the agent asked the user to choose
        case declaredComplete  // the agent said there is nothing left to do
    }

    /// Should auto-continue STOP because the agent has nothing left to continue?
    ///
    /// OWNER (2026-09-07, with a transcript): a finished task was nudged again
    /// and again, each time answering "Complete. No next action." -- the agent
    /// eventually wrote "If this prompt is firing automatically, it will keep
    /// getting this answer." Every one of those turns spent real quota to be
    /// told the same thing. "If we just keep spamming continue when the llm has
    /// nothing to continue or report then that's wasteful."
    ///
    /// Two signals, deliberately ordered strongest-first:
    ///
    /// 1. STRUCTURAL -- an ```options fence. The standing directive tells agents
    ///    to emit one whenever they need the user to choose, so its presence is
    ///    a declaration of "waiting on you", not a guess about phrasing. This is
    ///    the reliable half.
    /// 2. LEXICAL -- a small set of high-specificity completion phrases. Kept
    ///    narrow ON PURPOSE: halting a loop that should have continued is also a
    ///    failure, so "complete" alone is NOT a trigger (a mid-work turn says
    ///    "completed step 1, now step 2"). Only phrases that assert there is
    ///    nothing left qualify.
    ///
    /// Pure + static so both the halt and the NON-halt cases are testable
    /// without a live session (AutoContinueHaltTests).
    nonisolated static func autoContinueHaltReason(lastAssistant: String?) -> AutoHalt? {
        guard let raw = lastAssistant?.trimmingCharacters(in: .whitespacesAndNewlines),
              !raw.isEmpty else { return nil }
        // (1) The agent asked for a decision.
        if raw.contains("```options") || InferredOptionChips.infer(raw, role: "assistant") != nil { return .awaitingDecision }
        let low = raw.lowercased()
        // (2) Declarations that nothing remains. High-specificity only.
        let done = [
            "no next action",
            "no action to take",
            "nothing further",
            "nothing is outstanding",
            "nothing outstanding",
            "nothing to continue",
            "nothing left to do",
            "further action would be padding",
            "it will keep getting this answer",
        ]
        return done.contains(where: low.contains) ? .declaredComplete : nil
    }

    // autoContinueQuotaHalt pauses unattended full-auto on a hard rate limit or
    // an overage draw. The user is on a QUOTA plan (a higher-tier plan), not per-dollar, so
    // a dollar budget is the wrong backstop: firing more turns while REJECTED is
    // futile, and while in OVERAGE it burns the quota allowance with no human
    // watching. Both are wrong for an auto-loop; a manual send overrides. This is
    // the committee's "full auto never checks quota-overage" gap, scoped to the
    // real subscription. Pure for unit-testing without a live session.
    static func autoContinueQuotaHalt(_ severity: RateLimit.Severity?) -> Bool {
        severity == .blocked || severity == .overage
    }

    /// Pause an armed loop until a confirmed reset without consuming its next
    /// continuation. A repeated refusal before any successful continuation is
    /// the cap: it disarms rather than waiting forever through shifting windows.
    enum AutoQuotaDisposition: Equatable { case notHandled, waiting, stopped }

    func handleAutoContinueQuotaReset(turnDidWork: Bool, now: Date = Date()) -> AutoQuotaDisposition {
        if limitResumeSpec != nil || (quotaHold != nil && limitResumeControlsAutomaticReset) { return .waiting }
        guard rateLimit?.severity == .blocked,
              let resetAt = rateLimit?.resetsAt, resetAt > now else { return .notHandled }
        if autoContinueQuotaResetAt != nil { return .waiting } // duplicate event
        if consecutiveAutoContinueQuotaWaits >= 1 {
            autoContinueRemaining = 0
            logAutoOutcome(composer: "composed", kind: lastAutoKind,
                           state: currentSessionState().rawValue,
                           turnDidWork: turnDidWork, decision: "halt_waiting",
                           decisionSource: "rule", haltReason: "quota", evaluatedAfterIdle: false)
            notice = "Auto-continue stopped after a second quota interruption. Send a message to resume."
            return .stopped
        }
        consecutiveAutoContinueQuotaWaits += 1
        lastTurnDidWork = turnDidWork
        lastTurnEndedAt = now
        autoContinueQuotaResetAt = resetAt
        logAutoOutcome(composer: "composed", kind: lastAutoKind,
                       state: currentSessionState().rawValue,
                       turnDidWork: turnDidWork, decision: "halt_waiting",
                       decisionSource: "rule", haltReason: "quota", evaluatedAfterIdle: false)
        notice = "Auto-continue is waiting for the quota reset at \(resetAt.formatted(date: .omitted, time: .shortened))."
        let fire: () -> Void = { [weak self] in
            guard let self else { return }
            self.resumeAutoContinueAfterQuota()
        }
        if let schedule = Self.autoContinueQuotaScheduler {
            schedule(resetAt, fire)
        } else {
            let item = DispatchWorkItem(block: fire)
            autoContinueQuotaResumeItem = item
            let deadline = DispatchWallTime.now() + max(1, resetAt.timeIntervalSinceNow + 5)
            DispatchQueue.main.asyncAfter(wallDeadline: deadline, execute: item)
        }
        return .waiting
    }

    func resumeAutoContinueAfterQuota() {
        guard limitResumeSpec == nil, quotaHold == nil || !limitResumeControlsAutomaticReset else { return }
        guard autoContinueQuotaResetAt != nil else { return }
        autoContinueQuotaResumeItem?.cancel(); autoContinueQuotaResumeItem = nil
        autoContinueQuotaResetAt = nil
        rateLimit = nil // the rejected snapshot expired at its own reset
        notice = nil
        logAutoOutcome(composer: "composed", kind: lastAutoKind,
                       state: currentSessionState().rawValue,
                       turnDidWork: lastTurnDidWork, decision: "resume",
                       decisionSource: "rule", resumedAfter: "quota")
        if let probe = Self.autoContinueQuotaResumeProbe {
            probe(self)
        } else {
            _ = maybeAutoContinue(turnDidWork: lastTurnDidWork, resumedAfterQuota: true)
        }
    }

    // Legacy unqualified picks remain Claude-owned; explicit Codex picks carry
    // their provider. Auto continues to use only this app's saved thread.
    /// The tier a chat of `agent` launches with: that agent's own tier, else the shared one, else full.
    /// Always passed to the child as COMMANDEM_CHAT_AUTONOMY, which Go honors before its TOML seed, so one
    /// agent's pick never reaches another through the mirrored shared value.
    static func launchAutonomy(agent: String, defaults: UserDefaults) -> String? {
        launchAutonomy(agent: agent, configured: ChatAutonomyPrefs.effective(agent: agent, defaults: defaults))
    }

    static func launchAutonomy(agent: String, configured: String?) -> String? {
        guard agent.isEmpty || agent == "claude" || agent == "codex" || agent == "gemini" || agent == "local"
            || agent == "grok" || agent == "muse" || agent.hasPrefix("acp:") else { return nil }
        return configured ?? "full"
    }

    /// Providers whose `session` event id is saved as the tab's live session.
    /// Gemini is excluded on purpose (committed at its result boundary). ACP
    /// presets ("acp:*") and Grok Build save it so a relaunch can ask the agent to
    /// session/load (the Go engine falls back to a new conversation, with a
    /// notice, when the agent does not advertise loadSession).
    static func persistsLiveSession(agent: String) -> Bool {
        agent == "claude" || agent == "codex" || agent == "antigravity" || agent == "local"
            || agent == "grok" || agent.hasPrefix("acp:")
    }

    static func resumeID(agent: String, pick: SessionPick, project: String,
                         preferenceKey: String? = nil) -> String? {
        guard agent == "claude" || agent == "codex" || agent == "gemini" || agent == "antigravity" || agent == "local"
                || agent == "grok" || agent.hasPrefix("acp:") else { return nil }
        switch pick {
        case .fresh: return nil
        // A history pin belongs to its provider. When switching providers,
        // continue the destination's own saved conversation, never the pin.
        case .resume(let id):
            return agent == "claude" ? id : ChatLiveSessionPrefs.id(
                for: project, agent: agent, preferenceKey: preferenceKey)
        case .providerResume(let owner, let id):
            return owner == agent ? id : ChatLiveSessionPrefs.id(
                for: project, agent: agent, preferenceKey: preferenceKey)
        case .auto:
            return ChatLiveSessionPrefs.id(for: project, agent: agent,
                                           preferenceKey: preferenceKey)
                ?? (agent == "gemini" ? GeminiPendingSessionPrefs.resumable(for: project, preferenceKey: preferenceKey) : nil)
                ?? (agent == "claude"
                    ? ChatLiveSessionPrefs.siblingAccountID(for: project, agent: agent, preferenceKey: preferenceKey)
                    : nil)
                ?? (agent == "claude" ? "@latest" : nil)
        }
    }

    /// Pass the live session to the proxy when switching a Claude or Codex
    /// tab between accounts. The proxy applies carry preferences and discloses
    /// the outcome. On 2026-12-09 an older target-account record took priority
    /// over a live switch and dropped the conversation the owner was having.
    /// `ownRecord` is retained for call-site stability.
    static func liveSessionCarriesAcrossAccounts(startedAgent: String?, agent: String,
                                                 startedProject: String, project: String,
                                                 ownRecord: String?) -> Bool {
        (agent == "claude" || agent == "codex") && startedAgent == agent && startedProject == project
    }

    /// The live session can be resumed directly when its provider, account,
    /// and project still match the current selection.
    private static func normalizedAccount(_ a: String?) -> String {
        guard let a, !a.isEmpty else { return "default" }
        return a
    }

    static func liveSessionCarries(startedAgent: String?, startedAccount: String?,
                                   agent: String, account: String,
                                   startedProject: String, project: String) -> Bool {
        startedAgent == agent
            && normalizedAccount(startedAccount) == normalizedAccount(account)
            && startedProject == project
    }

    // A live ID belongs to the provider that launched it, not the newly
    // selected preference. Explicit New/History choices take precedence.
    func restartResume(agent: String, pick: SessionPick, project: String,
                       account: String = "default") -> String? {
        let base = registryPreferenceKey.isEmpty ? project : registryPreferenceKey
        let pref = AgentAccountPrefs.sessionPreferenceKey(base, agent: agent, account: account)
        let consumedFresh = pick == .fresh
            && ChatPickPrefs.pick(for: pref, agent: agent) == .auto
        if (pick == .auto || consumedFresh),
           Self.liveSessionCarries(startedAgent: lastStartArgs?.agent, startedAccount: lastStartArgs?.account,
                                   agent: agent, account: account,
                                   startedProject: startedProject, project: project),
           let sid = sessionID, !sid.isEmpty { return sid }
        if pick == .auto || consumedFresh,
           Self.liveSessionCarriesAcrossAccounts(
               startedAgent: lastStartArgs?.agent, agent: agent,
               startedProject: startedProject, project: project,
               ownRecord: ChatLiveSessionPrefs.id(for: project, agent: agent, preferenceKey: pref)),
           let sid = sessionID, !sid.isEmpty { return sid }
        return Self.resumeID(agent: agent, pick: pick, project: project,
                             preferenceKey: pref)
    }

    /// Moves a persisted pin from `old` to `new` (oversize redirect / skip),
    /// keeping its provider form. A no-op unless the slot is still pinned to
    /// `old`: an Auto pick already follows the live-session record, and a pin
    /// the user changed meanwhile is theirs. Deliberately leaves controlKey
    /// alone -- the running process IS this conversation; only the NEXT launch
    /// needs the new id.
    private func repinPick(from old: String, to new: String) {
        let prefKey = sessionPreferenceKey
        let provider = lastStartArgs?.agent ?? "claude"
        guard let next = Self.repinned(ChatPickPrefs.pick(for: prefKey, agent: provider),
                                       from: old, to: new) else { return }
        ChatPickPrefs.setPick(next, for: prefKey, agent: provider)
        // The write above only reaches disk. A LIVE ProjectViewState for this
        // exact pane -- the common case, since a repin only fires for a chat
        // the user has open -- keeps its own in-memory chatPick, which still
        // reads `old`. Left alone, that stale value gets written back to disk
        // the next time anything re-assigns chatPick (even to its own current
        // value -- ProjectViewState's didSet persists unconditionally), undoing
        // this repin a turn or two later (field trace, chat_events.log
        // 2026-10-09: RESUME-REPIN a7ecfd87->dfd9ee3e at 04:31:14, then
        // PICK-SET dfd9ee3e->a7ecfd87 24s later with no user action). Recompute
        // from the LIVE value (not `next`): if the user repinned it themselves
        // meanwhile, repinned(...) returns nil and this is correctly a no-op.
        if let live = ChatRegistry.shared.existingViewState(key: prefKey),
           let liveNext = Self.repinned(live.chatPick, from: old, to: new) {
            live.chatPick = liveNext
        }
        ChatTrace.note("RESUME-REPIN \(startedProject) \(old.prefix(8))->\(new.prefix(8))")
    }

    static func repinned(_ pick: SessionPick, from old: String, to new: String) -> SessionPick? {
        guard !new.isEmpty, old != new else { return nil }
        switch pick {
        case .resume(let id) where id == old: return .resume(new)
        case .providerResume(let owner, let id) where id == old: return .providerResume(owner, new)
        default: return nil
        }
    }

    // controlKey is the conversation-identity string. SINGLE source of truth for
    // the format so ChatPaneView.chatKey and the launch resume pass produce the
    // IDENTICAL key -- otherwise a pre-started session wouldn't reattach and the
    // pane would restart it (double session / double continuation).
    static func controlKey(project: String, resume: String?, mode: String,
                           agent: String, autonomy: String,
                           allowElevated: Bool = false,
                           allowOverride: Bool = false) -> String {
        let tier = mode == "bypassPermissions" ? autonomy : ""
        // The arm toggles (elevated / hard-floor override) change the spawned
        // claude's --disallowedTools + --settings whenever a gate can come up --
        // every mode except plan. Folding them into the identity means flipping
        // "Arm elevated/override" in Settings restarts+resumes the LIVE session so
        // the new wall wraps it, exactly like `mode` and the bypass `tier` already
        // do. Without this the arm-env is read once at spawn and a mid-session
        // toggle silently never reached the already-running proxy -- the reported
        // "arming doesn't take effect until I switch projects" gap. Plan mode has
        // no gate, so it's excluded to avoid a pointless restart.
        let arm = mode == "plan"
            ? ""
            : "\(allowElevated ? "e" : "")\(allowOverride ? "o" : "")"
        return "\(project)|\(resume ?? "")|\(mode)|\(agent)|\(tier)|\(arm)"
    }

    /// Full pane identity shared by visible and mounted-background startup.
    static func paneControlKey(project: String, resume: String?, mode: String, agent: String,
                               autonomy: String, allowElevated: Bool, allowOverride: Bool,
                               workbench: Bool, account: String, privacyMode: PrivacyMode,
                               namespace: String, checkScopeID: String?, reloadNonce: Int) -> String {
        let base = controlKey(project: project, resume: resume, mode: mode, agent: agent,
                              autonomy: autonomy, allowElevated: allowElevated, allowOverride: allowOverride)
        let checkout = base + (workbench ? "|workbench" : "|main")
        let profile = AgentAccountPrefs.supports(agent) ? "|account:\(account)" : ""
        let tab = ChatRegistry.isChatTabKey(namespace) ? "|pane:\(namespace)" : ""
        let identity = checkout + profile + "|privacy:\(privacyMode.rawValue)" + tab
            + (checkScopeID.map { "|check:" + $0 } ?? "")
        return reloadNonce == 0 ? identity : identity + "|r\(reloadNonce)"
    }

    // A turn just ended. Auto-continue's REAL job (owner, 2026-09-06): un-stick a
    // session that has gone STALE -- the agent stopped and is idle, because Claude
    // and other models are poor at continuing on their own. So we do NOT fire a
    // continuation after every turn (that was the "spamming continue" bug); we arm
    // a SINGLE cancellable idle timer, and nudge ONCE only if the session is still
    // idle after `autoContinueDelaySec` (a minutes-scale threshold). Any new turn
    // or a user message cancels + re-arms it, so an actively-working or actively-
    // chatted session is never nudged. Returns true if a nudge was armed (the
    // caller then skips smart-replies for this turn).
    @discardableResult
    func maybeAutoContinue(turnDidWork: Bool = true, resumedAfterQuota: Bool = false) -> Bool {
        idleNudgeItem?.cancel(); idleNudgeItem = nil
        guard limitResumeSpec == nil, quotaHold == nil || !limitResumeControlsAutomaticReset else { return false }
        guard autoContinue, autoContinueRemaining > 0,
              pendingConfirm == nil, pendingPlan == nil, flaggedTurn == nil,
              process?.isRunning == true else { return false }
        // EMERGENCY BRAKE: `commandem kill` halts GUI auto-continue like the CLI.
        if KillSentinel.active {
            autoContinueRemaining = 0
            logAutoOutcome(composer: "composed", kind: lastAutoKind, state: currentSessionState().rawValue,
                           turnDidWork: turnDidWork, decision: "halt_done",
                           decisionSource: "rule", haltReason: "kill", evaluatedAfterIdle: false)
            notice = "Auto-continue stopped: `commandem kill` is active. Run `commandem kill --clear` to resume."
            return false
        }
        // QUOTA BACKSTOP: don't nudge into a hard rate limit / overage burn.
        // IMMEDIATE, like the completion backstop below: decided the instant
        // this turn ended, without ever consulting the idle window.
        if Self.autoContinueQuotaHalt(rateLimit?.severity) {
            switch handleAutoContinueQuotaReset(turnDidWork: turnDidWork) {
            case .waiting: return true
            case .stopped: return false
            case .notHandled: break
            }
            autoContinueRemaining = 0
            logAutoOutcome(composer: "composed", kind: lastAutoKind, state: currentSessionState().rawValue,
                           turnDidWork: turnDidWork, decision: "halt_waiting",
                           decisionSource: "rule", haltReason: "quota", evaluatedAfterIdle: false)
            notice = rateLimit?.severity == .blocked
                ? "Auto-continue didn't wait: the provider did not report a usable reset time. Send a message to resume."
                : "Auto-continue didn't wait: drawing on overage quota. Send a message to keep going."
            return false
        }
        // COMPLETION BACKSTOP: the agent says there is nothing to continue, or
        // is waiting on a decision only the user can make. Nudging either is
        // pure quota waste -- it gets the same answer every time. IMMEDIATE:
        // this reads the turn that JUST ended, so it decides (and can log a
        // halt) the instant that turn's `result` event arrives -- the idle
        // window below is never armed, let alone waited out, for this branch.
        // A real field report (2026-10-12) read a halt line logged this way
        // as "auto-continue fired" despite a configured 10-minute idle
        // setting, because nothing on screen said this decision skipped the
        // timer entirely; the notice and outcome line now say so explicitly.
        if let why = Self.autoContinueHaltReason(
            lastAssistant: ContinuationPrompt.lastAssistantText(messages)) {
            autoContinueRemaining = 0
            logAutoOutcome(composer: "composed", kind: lastAutoKind, state: currentSessionState().rawValue,
                           turnDidWork: turnDidWork,
                           decision: why == .awaitingDecision ? "halt_waiting" : "halt_done",
                           decisionSource: "rule",
                           haltReason: why == .awaitingDecision ? "awaiting_decision" : "done_phrase",
                           evaluatedAfterIdle: false)
            notice = why == .awaitingDecision
                ? "Auto-continue didn't wait: the agent's own reply asked you to decide, so nudging would only repeat the question. Pick an option or send a message to resume."
                : "Auto-continue didn't wait: the agent reported nothing left to do, so there was nothing to nudge. Send a message to resume."
            return false
        }
        // DRY-TWICE: two consecutive continuations whose next turn made zero
        // tool calls means the nudge is not un-sticking anything, it is buying
        // the same answer twice. Escalate instead of spending a third. Also
        // IMMEDIATE: this reads PRIOR continuations' results, not this
        // turn's idle duration.
        if AutoContinueConsult.dryTwice(recentNextTurnToolUses: recentAutoNextTurnToolUses) {
            autoContinueRemaining = 0
            recentAutoNextTurnToolUses.removeAll()
            logAutoOutcome(composer: "composed", kind: lastAutoKind, state: currentSessionState().rawValue,
                           turnDidWork: turnDidWork, decision: "escalate",
                           decisionSource: "rule", haltReason: AutoContinueConsult.dryTwiceHaltReason,
                           evaluatedAfterIdle: false)
            notice = "Auto-continue stopped: the last two nudges produced no work. Say what to do next, or change the goal."
            return false
        }
        // NOTE: we deliberately do NOT halt on a no-work turn. A stopped/idle
        // agent is EXACTLY what auto-continue exists to un-stick. What bounds
        // the loop is the turn budget (autoContinueRemaining), the tiered idle
        // window, and the idle_after_reply STATE GATE below -- the audit's
        // finding was that a timer alone nudges working, done, and
        // waiting-on-you sessions indiscriminately.
        lastTurnDidWork = turnDidWork
        let idleWindow = SessionStateSwift.idleWindow(autoContinueDelaySec: autoContinueDelaySec)
        lastTurnEndedAt = resumedAfterQuota ? Date().addingTimeInterval(-idleWindow) : Date()
        let item = DispatchWorkItem { [weak self] in
            guard let self, self.autoContinue, self.autoContinueRemaining > 0,
                  self.process?.isRunning == true, !self.busy,
                  self.pendingConfirm == nil, self.pendingPlan == nil,
                  self.flaggedTurn == nil else { return }
            self.idleNudgeItem = nil
            // THE GATE (slice 2): fire only when this session is
            // idle_after_reply. The tail classifier is the shared one
            // (contract/continuation_corpus.json), so the GUI loop and
            // `commandem stalled` cannot disagree about what a tail means.
            let state = self.currentSessionState()
            guard state == .idleAfterReply else { return }
            guard self.probeAllowsIdleNudge() else { return }
            self.autoContinueRemaining -= 1
            self.clearSmartReplies()
            // A user-set custom continue text (per-project override, else the
            // global "all chats" default) wins; otherwise the composed
            // continuation carries the standing goal + a tail-classified directive.
            let goal = ContinuationPrompt.goalFrom(self.messages)
            let tail = ContinuationPrompt.lastAssistantText(self.messages) ?? ""
            // THE CONSULT (slice 3) may PICK a template; it never writes one.
            // Off unless the pref is set AND a sidecar is wired, and anything
            // it says that is not exactly one line of the closed vocabulary
            // falls back to the deterministic composer.
            var composer = "composed"
            var decision = "continue"
            var decisionSource = "rule"
            var replyLen: Int? = nil
            var forcedKind: ContinuationPrompt.Kind? = nil
            if AutoContinueConsult.enabled, let ask = CommandemChat.consultProvider {
                let reply = ask(AutoContinueConsult.prompt(
                    goal: goal ?? "", tail: tail,
                    turnDidWorkBefore: self.lastTurnDidWork,
                    lastOutcome: AutoContinueOutcomeLog.latest(
                        project: self.startedProject, sessionID: self.sessionID,
                        agent: self.lastStartArgs?.agent, account: self.lastStartArgs?.account)?.line())) ?? ""
                switch AutoContinueConsult.parse(reply) {
                case .cont(let k):
                    composer = "consult"; decisionSource = "consult"; forcedKind = k
                case .haltDone:
                    self.autoContinueRemaining = 0
                    self.logAutoOutcome(composer: "consult", kind: "", state: state.rawValue,
                                        turnDidWork: self.lastTurnDidWork, decision: "halt_done",
                                        decisionSource: "consult", haltReason: "done_phrase",
                                        evaluatedAfterIdle: true)
                    self.notice = "Auto-continue stopped: the orchestrator judged the work finished."
                    return
                case .haltWaiting:
                    self.autoContinueRemaining = 0
                    self.logAutoOutcome(composer: "consult", kind: "", state: state.rawValue,
                                        turnDidWork: self.lastTurnDidWork, decision: "halt_waiting",
                                        decisionSource: "consult", haltReason: "awaiting_decision",
                                        evaluatedAfterIdle: true)
                    self.notice = "Auto-continue stopped: the orchestrator judged this needs you."
                    return
                case .escalate(let opts):
                    self.autoContinueRemaining = 0
                    self.messages.append(ChatMessage(
                        role: "assistant", text: AutoContinueConsult.escalateBlock(opts)))
                    self.logAutoOutcome(composer: "consult", kind: "", state: state.rawValue,
                                        turnDidWork: self.lastTurnDidWork, decision: "escalate",
                                        decisionSource: "consult", haltReason: "escalate",
                                        evaluatedAfterIdle: true)
                    self.notice = "Auto-continue stopped: pick how to proceed."
                    return
                case .fallback(let n):
                    decision = "fallback"; replyLen = n
                }
            }
            if let custom = self.customContinuationText() {
                self.lastAutoKind = "custom"
                self.logAutoOutcome(composer: "custom", kind: "custom", state: state.rawValue,
                                    turnDidWork: self.lastTurnDidWork, decision: decision,
                                    decisionSource: decisionSource, replyLen: replyLen,
                                    evaluatedAfterIdle: true)
                self.awaitingAutoResult = true
                self.send(custom, auto: true, automaticReason: .idleContinue)
                self.probeNoteIdleSent()
            } else {
                let kind = forcedKind ?? ContinuationPrompt.compose(
                    goal: goal, lastAssistant: tail).kind
                // The BYTES are always the composer's, whoever picked the kind.
                let text = ContinuationPrompt.composeKind(kind, goal: goal)
                self.lastAutoKind = kind.rawValue
                self.logAutoOutcome(composer: composer,
                                    kind: AutoContinueConsult.contractToken(kind),
                                    state: state.rawValue, turnDidWork: self.lastTurnDidWork,
                                    decision: decision, decisionSource: decisionSource,
                                    replyLen: replyLen, evaluatedAfterIdle: true)
                self.awaitingAutoResult = true
                self.send(text, auto: true, automaticReason: .idleContinue)
                self.probeNoteIdleSent()
            }
        }
        idleNudgeItem = item
        DispatchQueue.main.asyncAfter(
            deadline: .now() + (resumedAfterQuota ? 0 : idleWindow),
            execute: item)
        return true
    }

    // Resolve before writing to stdin. A live tool run bypasses this path;
    // asynchronous results are generation-checked so a stopped/replaced chat
    // cannot be restarted by a stale estimate.
    private func routeTierTurn(_ text: String, images: [String], wire: String?,
                               roadmapRef: String?, force: Bool, privacyOwnerGeneration: Int?,
                               authorship: ChatPrivacyAuthorship, automaticReason: ChatAutomaticReason?) {
        // The "Summon super" chip is rewritten below into a question the agent
        // wrote; the owner's tap sends it, the owner did not type it.
        let authorship = text == "Summon super" ? authorship.resent : authorship
        guard let args = lastStartArgs, let path = args.commandemPath else {
            // No routing context: deliver on the current provider rather
            // than discarding the message (was a bare `return`).
            send(text, images: images, wire: wire, roadmapRef: roadmapRef,
                 force: force, tierRouted: true, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
            return
        }
        guard !tierRoutingPending else {
            tierRouteQueue.append(TierQueuedSend(text: text, images: images, wire: wire,
                                                 roadmapRef: roadmapRef, force: force, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason))
            return
        }
        // An "ask"-mode decision is outstanding (the countdown banner is
        // showing). tierRoutingPending is already false by this point (the
        // routing Task that set up the banner already returned), so without
        // this a second send arriving before the banner resolves would
        // start its OWN routing decision and silently clobber
        // pendingDemotionContext -- the same silent-drop class
        // tierRoutingPending itself guards against. Queue it instead;
        // confirm/keep-super/cancel all drain this queue once they resolve.
        guard pendingDemotionContext == nil else {
            tierRouteQueue.append(TierQueuedSend(text: text, images: images, wire: wire,
                                                 roadmapRef: roadmapRef, force: force, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason))
            return
        }
        // A private session cannot hop to another provider/session behind the
        // user's back. Strict routing is decided by the Data Use Gate; ordinary
        // Incognito stays in the one verified adapter it started with.
        guard !args.privacyMode.usesEphemeralRetention else {
            send(text, images: images, wire: wire, roadmapRef: roadmapRef,
                 force: force, tierRouted: true, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
            return
        }
        tierRoutingPending = true
        let gen = generation
        Task { @MainActor [weak self] in
            guard let self else { return }
            defer { self.finishTierRouting() }
            let settings = await CommandemExec.capture(commandemPath: path, ["roles", "--json", args.project])
            guard self.generation == gen else {
                self.carryAcrossRestart(text, images: images, wire: wire, roadmapRef: roadmapRef, force: force, authorship: authorship, automaticReason: automaticReason)
                return
            }
            guard settings.ok, let data = settings.output.data(using: .utf8),
                  let roles = try? JSONDecoder().decode(RolesSettingsPayload.self, from: data),
                  let superRow = roles.roles.first(where: { $0.role == "super" }),
                  let worker = roles.roles.first(where: { $0.role == "worker" }) else {
                self.send(text, images: images, wire: wire, roadmapRef: roadmapRef,
                          force: force, tierRouted: true, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
                return
            }
            let isSuper = args.agent == superRow.agent && (ChatTierRouting.sameModel(args.model, superRow.model) || ChatTierRouting.sameModel(self.sessionModel, superRow.model))
            self.tierSuperSession = self.tierSuperSession || isSuper
            var draft = text
            if text == "Summon super", let last = self.messages.last(where: { $0.role == "assistant" }),
               let question = ChatTierRouting.escalationQuestion(last.text) {
                draft = "@super " + question
            }
            let floor = roles.super_floor ?? "hard"
            let classification = self.tierClassificationInput(for: draft)
            var tier = "hard"
            if self.tierSuperSession && floor != "off", self.tierEstimateDraft == draft,
               let estimate = self.tierEstimate {
                tier = estimate.tier
            } else if self.tierSuperSession && floor != "off" {
                let estimate = await CommandemExec.capture(commandemPath: path, ["complexity", "--json", "--", draft])
                guard self.generation == gen else {
                    self.carryAcrossRestart(draft, images: images, wire: wire, roadmapRef: roadmapRef, force: force, authorship: authorship, automaticReason: automaticReason)
                    return
                }
                if estimate.ok, let bytes = estimate.output.data(using: .utf8),
                   let parsed = try? JSONDecoder().decode(ComplexityEstimate.self, from: bytes) { tier = parsed.tier }
            }
            if self.tierSuperSession && floor != "off",
               classification.source == .structuredOption,
               let priorUser = classification.priorUser {
                let draftTier = tier
                var priorTier = "unknown"
                let prior = await CommandemExec.capture(
                    commandemPath: path, ["complexity", "--json", "--", priorUser])
                guard self.generation == gen else {
                    self.carryAcrossRestart(draft, images: images, wire: wire,
                                            roadmapRef: roadmapRef, force: force, authorship: authorship, automaticReason: automaticReason)
                    return
                }
                if prior.ok, let bytes = prior.output.data(using: .utf8),
                   let parsed = try? JSONDecoder().decode(ComplexityEstimate.self, from: bytes) {
                    priorTier = parsed.tier
                }
                // Missing context evidence must not authorize a downgrade.
                // `unknown` ranks with hard and therefore keeps the super role.
                tier = ChatTierRouting.effectiveTier(draft: draftTier, prior: priorTier)
                // Content-free causal evidence for the exact branch: the log
                // states provenance, both judgments, and the resulting tier,
                // but never records the option or prior prompt text.
                ChatTrace.note("TIER-CONTEXT \(self.traceProject) source=\(classification.source.rawValue) draft=\(draftTier) prior=\(priorTier) effective=\(tier) draft_chars=\(draft.count) prior_chars=\(priorUser.count)")
            }
            let targetRole = ChatTierRouting.decide(model: self.tierSuperSession ? "super" : "current", tier: tier, floor: floor, draft: draft)
            guard !self.busy, targetRole == "super" || targetRole == "worker" else {
                self.send(draft, images: images, wire: wire, roadmapRef: roadmapRef,
                          force: force, tierRouted: true, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
                return
            }
            // roles.demotion_mode handling: only relevant when the floor
            // would actually demote to worker, and never for an explicit
            // "Summon super" turn (that IS an insistence, not something to
            // re-ask about).
            if targetRole == "worker", text != "Summon super" {
                switch roles.demotion_mode ?? "auto" {
                case "never":
                    // Equivalent to floor=off for interactive chat only:
                    // behave as if this turn were never demoted.
                    await self.finishTierDecision(role: "super", draft: draft, images: images, wire: wire,
                                                   roadmapRef: roadmapRef, force: force, tier: tier,
                                                   superRow: superRow, worker: worker, args: args,
                                                   path: path, gen: gen, recordEscalateOnSuper: false, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
                    return
                case "ask":
                    let seconds = min(30, max(3, roles.demotion_countdown_seconds ?? 8))
                    self.pendingDemotion = PendingDemotion(
                        tier: tier, tierLabel: ChatTierRouting.tierLabel(tier),
                        workerLabel: ChatTierRouting.modelLabel(agent: worker.agent, model: worker.model),
                        superLabel: ChatTierRouting.modelLabel(agent: superRow.agent, model: superRow.model),
                        countdownSeconds: seconds)
                    self.pendingDemotionContext = DemotionContext(
                        draft: draft, images: images, wire: wire, roadmapRef: roadmapRef, force: force,
                        tier: tier, superRow: superRow, worker: worker, args: args, path: path, gen: gen, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
                    return
                default:
                    break  // "auto" (default): immediate demoted send, unchanged below.
                }
            }
            let recordEscalate = text == "Summon super" && targetRole == "super"
            await self.finishTierDecision(role: targetRole, draft: draft, images: images, wire: wire,
                                           roadmapRef: roadmapRef, force: force, tier: tier,
                                           superRow: superRow, worker: worker, args: args, path: path,
                                           gen: gen, recordEscalateOnSuper: recordEscalate, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
        }
    }

    /// Completes an already-decided tier-routing outcome: records the
    /// demote/escalate audit event, sets or clears the post-send "insist on
    /// super" chip, and -- unless the target binding already matches the
    /// live provider/model/effort -- restarts the session onto it, carrying
    /// the draft as a queued resend. Shared by the immediate path ("auto"
    /// mode, or a turn that never demoted) and all three outcomes of the
    /// "ask"-mode countdown banner (confirm/keep-super/expire), so the
    /// restart machinery and its generation/busy races stay in ONE place.
    private func finishTierDecision(role: String, draft: String, images: [String], wire: String?,
                                     roadmapRef: String?, force: Bool, tier: String,
                                     superRow: RolesSettingsPayload.RoleBinding,
                                     worker: RolesSettingsPayload.RoleBinding,
                                     args: StartArgs, path: String, gen: Int,
                                     recordEscalateOnSuper: Bool, privacyOwnerGeneration: Int? = nil,
                                     authorship: ChatPrivacyAuthorship = .unknown,
                                     automaticReason: ChatAutomaticReason? = nil) async {
        if recordEscalateOnSuper, role == "super" {
            _ = await CommandemExec.capture(commandemPath: path, ["roles", "record-routing", "escalate", args.project])
            guard self.generation == gen else {
                self.carryAcrossRestart(draft, images: images, wire: wire, roadmapRef: roadmapRef, force: force, authorship: authorship, automaticReason: automaticReason)
                return
            }
        }
        let target = role == "super" ? superRow : worker
        if role == "worker" {
            _ = await CommandemExec.capture(commandemPath: path, ["roles", "record-routing", "demote", args.project])
            guard self.generation == gen else {
                self.carryAcrossRestart(draft, images: images, wire: wire, roadmapRef: roadmapRef, force: force, authorship: authorship, automaticReason: automaticReason)
                return
            }
            self.tierDemotionText = "Answered by \(ChatTierRouting.modelLabel(agent: worker.agent, model: worker.model)). Re-ask on \(ChatTierRouting.modelLabel(agent: superRow.agent, model: superRow.model))."
            self.tierDemotionDraft = draft
            self.tierReaskContext = DemotionContext(draft: draft, images: images, wire: wire,
                                                     roadmapRef: roadmapRef, force: force, tier: tier,
                                                     superRow: superRow, worker: worker, args: args,
                                                     path: path, gen: gen, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
        } else {
            self.tierDemotionText = nil
            self.tierDemotionDraft = nil
            self.tierReaskContext = nil
        }
        let plan = ChatTierRouting.switchPlan(
            currentAgent: args.agent, currentModel: args.model, currentEffort: args.effort,
            sessionModel: self.sessionModel, targetAgent: target.agent, targetModel: target.model,
            targetEffort: target.effort, liveModelSwitch: self.supportsLiveModelSwitch)
        if plan == .none {
            self.send(draft, images: images, wire: wire, roadmapRef: roadmapRef,
                      force: force, tierRouted: true, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
            return
        }
        // Audit writes above suspend the main actor. Recheck immediately
        // before stop so a tool that started meanwhile is never interrupted.
        guard !self.busy else {
            self.tierDemotionText = nil
            self.tierDemotionDraft = nil
            self.tierReaskContext = nil
            self.send(draft, images: images, wire: wire, roadmapRef: roadmapRef,
                      force: force, tierRouted: true, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
            return
        }
        let fromLabel = "\(args.agent)/\(args.model.isEmpty ? "default" : args.model)@\(args.effort.isEmpty ? "default" : args.effort)"
        let toEffort = ChatTierRouting.restartEffort(currentAgent: args.agent, currentEffort: args.effort,
                                                     targetAgent: target.agent, targetEffort: target.effort)
        let toLabel = "\(target.agent)/\(target.model.isEmpty ? "default" : target.model)@\(toEffort.isEmpty ? "default" : toEffort)"
        // Same-agent claude model change: switch the LIVE process instead of
        // a cold respawn + --resume (the frequent "resuming" the owner saw).
        if case .liveModel(let liveModel) = plan {
            let switched = await self.liveSwitchModel(liveModel)
            guard self.generation == gen else {
                self.carryAcrossRestart(draft, images: images, wire: wire, roadmapRef: roadmapRef, force: force, authorship: authorship, automaticReason: automaticReason)
                return
            }
            ChatTrace.note("TIER-LIVE-SWITCH \(self.traceProject) role=\(role) from=\(fromLabel) to=\(toLabel) ok=\(switched)")
            if switched {
                self.applyLiveModelSwitch(liveModel)
                self.send(draft, images: images, wire: wire, roadmapRef: roadmapRef,
                          force: force, tierRouted: true, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
                return
            }
            guard !self.busy else {
                self.send(draft, images: images, wire: wire, roadmapRef: roadmapRef,
                          force: force, tierRouted: true, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
                return
            }
        }
        // Provider session IDs are never passed across providers. Remember
        // each provider's own session when returning after a worker turn.
        if let sid = self.sessionID { self.tierSessions[args.agent] = sid }
        let resume = args.agent == target.agent ? self.sessionID : self.tierSessions[target.agent]
        // A restart with no resume id (this pane's own session is unknown,
        // or the target provider has never been used in this pane) leaves
        // prepareTranscriptForStart no way to tell "genuinely fresh" from
        // "this conversation just doesn't have an id for that provider
        // yet" -- it hard-clears the visible transcript either way. That
        // silently discarded live, non-empty history under a tier-routing
        // restart (2026-09-23 field report: "it was like a new session
        // was automatically started"; chat_events.log showed
        // CLEARED .../resume=<fresh> against a session with real
        // messages). A cost-tier switch is never worth losing visible
        // conversation history, so skip it this turn and send on the
        // CURRENT provider instead; routing can retry once a resumable
        // session exists.
        guard resume != nil || self.messages.isEmpty else {
            self.tierDemotionText = nil
            self.tierDemotionDraft = nil
            self.tierReaskContext = nil
            self.send(draft, images: images, wire: wire, roadmapRef: roadmapRef,
                      force: force, tierRouted: true, privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
            return
        }
        self.pendingResend = draft
        self.pendingResendAuthorship = authorship
        self.pendingResendAutomaticReason = automaticReason
        self.pendingResendRoadmapRef = roadmapRef
        self.pendingTierResend = true
        self.pendingTierWire = wire
        self.pendingImages = images
        self.noteTurnQueued(self.turnEvidenceCarry, outcome: "tier_route", transition: true)
        ChatTrace.note("TIER-RESTART \(self.traceProject) role=\(role) from=\(fromLabel) to=\(toLabel) plan=\(plan)")
        self.evidenceStopReason = "restart"
        self.stop()
        let restartGeneration = self.generation
        try? await Task.sleep(nanoseconds: 300_000_000)
        guard self.generation == restartGeneration else { return }
        self.start(commandemPath: path, project: args.project, mode: args.mode,
                   resume: resume, model: target.model, effort: toEffort,
                   agent: target.agent, account: args.agent == target.agent ? args.account : "default",
                   workbench: args.workbench, noSeed: args.noSeed,
                   privacyMode: args.privacyMode)
    }

    /// Records a confirmed live model switch as the session's start args, so
    /// the next routing decision compares against the model actually running
    /// (and a later restart of this pane resumes on it).
    private func applyLiveModelSwitch(_ model: String) {
        guard let a = lastStartArgs else { return }
        lastStartArgs = StartArgs(commandemPath: a.commandemPath, project: a.project, mode: a.mode,
                                  model: model, effort: a.effort, agent: a.agent, account: a.account,
                                  workbench: a.workbench, noSeed: a.noSeed, privacyMode: a.privacyMode)
        sessionModel = model
    }

    /// "ask"-mode banner: the countdown expired, or the user tapped
    /// "Send now" -- deliver the demoted turn.
    func confirmPendingDemotion() {
        guard let ctx = pendingDemotionContext else { return }
        pendingDemotion = nil
        pendingDemotionContext = nil
        finishTierRouting()  // drain any send queued while this was pending
        Task { @MainActor [weak self] in
            guard let self else { return }
            await self.finishTierDecision(role: "worker", draft: ctx.draft, images: ctx.images, wire: ctx.wire,
                                           roadmapRef: ctx.roadmapRef, force: ctx.force, tier: ctx.tier,
                                           superRow: ctx.superRow, worker: ctx.worker, args: ctx.args,
                                           path: ctx.path, gen: ctx.gen, recordEscalateOnSuper: false, privacyOwnerGeneration: ctx.privacyOwnerGeneration, authorship: ctx.authorship, automaticReason: ctx.automaticReason)
        }
    }

    /// "ask"-mode banner: "Keep <super>" -- the user insists on the super
    /// binding for this turn instead, recorded as an escalation.
    func keepSuperForPendingDemotion() {
        guard let ctx = pendingDemotionContext else { return }
        pendingDemotion = nil
        pendingDemotionContext = nil
        finishTierRouting()  // drain any send queued while this was pending
        Task { @MainActor [weak self] in
            guard let self else { return }
            await self.finishTierDecision(role: "super", draft: ctx.draft, images: ctx.images, wire: ctx.wire,
                                           roadmapRef: ctx.roadmapRef, force: ctx.force, tier: ctx.tier,
                                           superRow: ctx.superRow, worker: ctx.worker, args: ctx.args,
                                           path: ctx.path, gen: ctx.gen, recordEscalateOnSuper: true, privacyOwnerGeneration: ctx.privacyOwnerGeneration, authorship: ctx.authorship, automaticReason: ctx.automaticReason)
        }
    }

    /// Escape, or editing the draft, during the countdown: abandon the
    /// pending send entirely (nothing is sent, nothing restarts) and hand
    /// the text back to the composer -- via the existing pendingDraft tee
    /// (CommandemChatPane's consumePendingDraft) -- so the user can edit it.
    func cancelPendingDemotion() {
        guard let ctx = pendingDemotionContext else { return }
        pendingDemotion = nil
        pendingDemotionContext = nil
        pendingDraft = ctx.draft
        finishTierRouting()  // drain any send queued while this was pending
    }

    /// "auto"-mode post-send insist chip: the explicit dismiss the chip
    /// never had (it previously relied only on the next routed send to
    /// replace or clear it, which read as an unannounced timeout -- see the
    /// start() comment above for the other half of that fix).
    func dismissDemotionChip() {
        tierDemotionText = nil
        tierDemotionDraft = nil
        tierReaskContext = nil
    }

    /// "auto"-mode post-send insist chip: force the SUPER binding for the
    /// turn the worker just answered, with the ORIGINAL draft, mirroring
    /// what "Keep <super>" does for the ask-mode countdown banner's
    /// equivalent choice.
    ///
    /// The chip used to wire its tap straight to `send("@super " + text)`,
    /// which re-entered ORDINARY tier routing on a mangled draft instead of
    /// insisting: the literal "@super " marker leaked into the wire text
    /// sent to the model, and -- because that path never passes
    /// `recordEscalateOnSuper: true` -- no escalation was ever recorded.
    /// Depending on the live `tierSuperSession`/busy state at tap time, that
    /// routing could also silently re-demote the SAME draft back onto the
    /// worker it just came from, which is indistinguishable from the button
    /// doing nothing (owner report 2026-10-12, "the reask button isn't
    /// working"). Calling finishTierDecision directly with role: "super"
    /// skips tier routing's re-classification entirely -- insisting is not a
    /// request to re-estimate complexity.
    ///
    /// `gen`/`args` are read FRESH here rather than taken from the stored
    /// `tierReaskContext`: that context was captured before the demotion's
    /// own restart (onto worker), so its `gen` is stale by the time a user
    /// can see and tap the chip. finishTierDecision's generation-race guard
    /// (meant to catch a restart that happens WHILE it awaits the CLI) would
    /// otherwise treat every tap as superseded and hand the draft to
    /// carryAcrossRestart, which stashes it for a "ready" event that a
    /// resolved chat is never going to fire again -- a tap that updates no
    /// UI and sends nothing, the exact silent failure reported.
    func reaskOnSuper() {
        guard let ctx = tierReaskContext, let liveArgs = lastStartArgs else { return }
        tierDemotionText = nil
        tierDemotionDraft = nil
        tierReaskContext = nil
        finishTierRouting()  // drain any send queued while the chip was showing
        let gen = generation
        Task { @MainActor [weak self] in
            guard let self else { return }
            await self.finishTierDecision(role: "super", draft: ctx.draft, images: ctx.images, wire: ctx.wire,
                                           roadmapRef: ctx.roadmapRef, force: ctx.force, tier: ctx.tier,
                                           superRow: ctx.superRow, worker: ctx.worker, args: liveArgs,
                                           path: ctx.path, gen: gen, recordEscalateOnSuper: true, automaticReason: ctx.automaticReason)
        }
    }

    /// Finds the assistant choice surface and the user turn that established
    /// its meaning. This reads live transcript state only; it does not mutate,
    /// replay, start, stop, or restart a session.
    func tierClassificationInput(for draft: String) -> ChatTierRouting.ClassificationInput {
        guard let assistantIndex = messages.lastIndex(where: { $0.role == "assistant" }) else {
            return ChatTierRouting.classificationInput(
                draft: draft, assistant: nil, priorUser: nil)
        }
        let assistant = messages[assistantIndex].text
        let priorUser = messages[..<assistantIndex].last(where: { $0.role == "user" })?.text
        return ChatTierRouting.classificationInput(
            draft: draft, assistant: assistant, priorUser: priorUser)
    }

    // `wire`, when set, is the text actually sent to claude while the transcript
    // bubble still shows `text` -- the display-vs-wire split the auto-continue
    // marker already uses. The Commander summon uses it: the bubble shows what
    // the human typed ("@Commander do X"), the wire carries the subagent
    // delegation prompt (CommanderSummon.delegationPrompt).
    /// Ends one routing decision and delivers queued sends in order. Each
    /// send may start a NEW routing decision (which re-arms
    /// tierRoutingPending synchronously), so the loop stops there and that
    /// decision's own finish continues the drain.
    private func finishTierRouting() {
        tierRoutingPending = false
        while !tierRoutingPending, !tierRouteQueue.isEmpty {
            let next = tierRouteQueue.removeFirst()
            send(next.text, images: next.images, wire: next.wire, roadmapRef: next.roadmapRef, force: next.force,
                 privacyOwnerGeneration: next.privacyOwnerGeneration, authorship: next.authorship, automaticReason: next.automaticReason)
        }
    }

    /// The chat restarted (generation changed) while a routing decision was
    /// awaiting the CLI. The message was never delivered, so hand it to the
    /// new session's `ready` drain -- the same slot a model switch uses --
    /// instead of discarding it (the old `guard ... else { return }`).
    private func carryAcrossRestart(_ text: String, images: [String], wire: String?,
                                    roadmapRef: String?, force: Bool,
                                    authorship: ChatPrivacyAuthorship = .unknown,
                                    automaticReason: ChatAutomaticReason? = nil) {
        ChatTrace.note("TIER-ROUTE-CARRIED \(traceProject) (restart during routing; delivered on ready)")
        if connected, !loading, process?.isRunning == true, stdin != nil {
            send(text, images: images, wire: wire, roadmapRef: roadmapRef, force: force,
                 tierRouted: true, authorship: authorship, automaticReason: automaticReason)
            return
        }
        guard pendingResend == nil else {
            tierRouteQueue.append(TierQueuedSend(text: text, images: images, wire: wire,
                                                 roadmapRef: roadmapRef, force: force,
                                                 authorship: authorship, automaticReason: automaticReason))
            return
        }
        pendingResend = text
        pendingResendAuthorship = authorship
        pendingResendAutomaticReason = automaticReason
        pendingResendRoadmapRef = roadmapRef
        pendingTierResend = true
        pendingTierWire = wire
        pendingImages = images
    }

    // The composer submit is the only caller allowed to name a human message.
    // Generic sends include announces, held restores and generated continuations.
    // `authorship` is the composer's own verdict on the draft
    // (ComposerDraftProvenance): owner_composed only for text the owner typed.
    // The default is the weaker owner claim, and a non-owner value is not
    // promoted here.
    func sendOwnerMessage(_ text: String, images: [String] = [], wire: String? = nil,
                          roadmapRef: String? = nil,
                          authorship: ChatPrivacyAuthorship = .ownerRelayed) {
        modelFallbackUsedThisTurn = false
        send(text, images: images, wire: wire, roadmapRef: roadmapRef,
             privacyOwnerGeneration: privacyOwnerClientGeneration == generation ? generation : nil,
             // A rewritten wire (a summon) is not the text the owner typed.
             authorship: wire == nil ? authorship : authorship.resent)
    }

    // A named mailbox addresses this exact running lane, rather than a new
    // cost-tier routing decision. Never start/reconnect a provider or retain a
    // durable mailbox message inside an ephemeral conversation. Preflight
    // refusal keeps a note stored; a refusal after its durable claim leaves
    // it uncertain. Policy/approval decisions remain with the proxy.
    @ObservationIgnored private var namedAnnounceReadyGeneration: Int?

    /// Provider confirmations for operator notes written to a lane that was
    /// mid-turn, keyed by the exact bubble id the proxy echoes back. Resolved
    /// true by `accepted_mid_turn` (the text is in the running turn) and false
    /// by `steer_queued` / `steer_failed` (not in this turn).
    @ObservationIgnored private var providerConfirmations: [UUID: @MainActor @Sendable (Bool) -> Void] = [:]

    // Observations carry no dispatch authority. At most 128 inputs are held
    // for 30 seconds, independently of the existing receipt callbacks.
    @ObservationIgnored private var announceObservations: [UUID: AnnounceDeliveryObservation.Bound] = [:]
    @ObservationIgnored private var announceObservationTimers: [UUID: Task<Void, Never>] = [:]
    /// How long a delivered note waits for the provider to confirm it before
    /// it is retired with confirmationDeadline. Tests pin this value.
    static let announceConfirmationDeadline: TimeInterval = 30
    /// Test-only: a shorter deadline so the mechanism can be exercised
    /// without waiting the real 30 s. Nil in production.
    @ObservationIgnored var announceConfirmationDeadlineForTesting: TimeInterval?

    private func retireAnnounceObservations() {
        for observation in announceObservations.values {
            observation.record(.retired, reason: .processRetired)
        }
        announceObservations.removeAll()
        for timer in announceObservationTimers.values { timer.cancel() }
        announceObservationTimers.removeAll()
    }

    private func observeAnnounceInput(_ observation: AnnounceDeliveryObservation.Bound, id: UUID) {
        guard announceObservations.count < 128 else {
            observation.record(.retired, reason: .observerCapacity)
            return
        }
        announceObservations[id] = observation
        let expectedGeneration = observation.generation
        announceObservationTimers[id] = Task { @MainActor [weak self] in
            let deadline = self?.announceConfirmationDeadlineForTesting ?? Self.announceConfirmationDeadline
            do { try await Task.sleep(for: .seconds(deadline)) } catch { return }
            guard let self, let pending = self.announceObservations[id],
                  pending.generation == expectedGeneration else { return }
            self.announceObservationTimers.removeValue(forKey: id)
            let stillQueued = self.messages.contains { $0.id == id && $0.queued }
            // A queued non-steer note can start minutes after the watch
            // window. Keep its binding so advanceQueue can record
            // turn_started on the same note. A Codex steer drops here:
            // its confirmation is the proxy acknowledgement.
            if pending.acknowledgement == .codexSteer || !stillQueued {
                self.announceObservations.removeValue(forKey: id)
            }
            pending.record(.retired, reason: .confirmationDeadline)
        }
    }

    /// Whether a note written to this lane right now is known to reach the
    /// provider's input at write time. An idle lane starts the turn; a claude
    /// proxy takes mid-turn stdin into the running turn. Anything else that is
    /// busy (Codex steer or its next-turn queue) needs the proxy's
    /// acknowledgement.
    var operatorNoteConfirmsAtWrite: Bool { !busy || capabilityProvider == "claude" }

    func resolveProviderConfirmation(_ id: UUID, _ confirmed: Bool) {
        if let observation = announceObservations[id], observation.generation == generation,
           observation.acknowledgement == .codexSteer {
            if confirmed {
                observation.record(.providerAcknowledged, acknowledgement: .codexSteer)
            } else {
                announceObservations.removeValue(forKey: id)
                announceObservationTimers.removeValue(forKey: id)?.cancel()
                observation.record(.retired, reason: .processRetired)
            }
        }
        if let callback = providerConfirmations.removeValue(forKey: id) { callback(confirmed) }
    }

    var canAcceptNamedAnnounce: Bool { namedAnnounceBlock == nil }

    /// The first failed accept condition (observation for the stored-note
    /// receipt); nil means this lane can take a named note now.
    var namedAnnounceBlock: NamedAnnounceBlock? { namedAcceptConditions(includingQuota: true).firstBlock }

    /// The transport conditions alone (no quota hold or restored binding).
    private var namedAnnounceTransportReady: Bool { namedAcceptConditions(includingQuota: false).firstBlock == nil }

    private func namedAcceptConditions(includingQuota: Bool) -> NamedAcceptConditions {
        NamedAcceptConditions(
            quotaHold: includingQuota && quotaHold != nil,
            restoredQuotaBinding: includingQuota && restoredQuotaBinding != nil,
            connected: connected, loading: loading,
            generationMatches: namedAnnounceReadyGeneration == generation,
            processRunningWithStdin: process?.isRunning == true && stdin != nil,
            pendingConfirm: pendingConfirm != nil, pendingPlan: pendingPlan != nil,
            privateChat: incognitoActive || lastStartArgs?.privacyMode.usesEphemeralRetention == true,
            tierRoutingPending: tierRoutingPending, demotionPending: pendingDemotionContext != nil,
            matrixBridgeBlocked: matrixBridgeWrite?.phase == .armed && !matrixBridgeDestinationMatches()
        )
    }

    #if DEBUG
    func seededSimulationNamedAvailability() -> [String: Any] {
        guard SeededDemoWorkspace.context?.simulation != nil,
              ProcessInfo.processInfo.environment[SeededDemoSimulationProbe.environmentKey] == "1" else { return [:] }
        return ["provider": registryAgent, "preference_key": registryPreferenceKey,
                "connected": connected, "loading": loading, "busy": busy,
                "ready_generation_matches": namedAnnounceReadyGeneration == generation,
                "process_running": process?.isRunning == true, "has_stdin": stdin != nil,
                "quota_hold": quotaHold != nil, "confirmation": pendingConfirm != nil,
                "plan": pendingPlan != nil, "incognito": incognitoActive,
                "ephemeral": lastStartArgs?.privacyMode.usesEphemeralRetention == true,
                "tier_routing": tierRoutingPending, "demotion_pending": pendingDemotionContext != nil,
                "matrix_armed": matrixBridgeWrite?.phase == .armed,
                "matrix_matches": matrixBridgeDestinationMatches(),
                "can_accept": canAcceptNamedAnnounce, "is_running": isRunning,
                "session": sessionID ?? "", "message_count": messages.count,
                "last_error": lastError ?? "",
                "messages": messages.map { ["role": $0.role, "text_prefix": String($0.text.prefix(512))] }]
    }
    #endif

    var canStartMountedNamedAnnounce: Bool {
        !everStarted && generation == 0 && process == nil && !connected && !busy
            && pendingConfirm == nil && pendingPlan == nil && quotaHold == nil
            && !incognitoActive && !tierRoutingPending && pendingDemotionContext == nil
            && matrixBridgeWrite == nil && !isMentionTurn
    }

    func sendNamedAnnounce(_ text: String, wire: String? = nil,
                           automaticReason: ChatAutomaticReason = .operatorNote,
                           authorship: ChatPrivacyAuthorship = .relayed,
                           observation: AnnounceDeliveryObservation? = nil,
                           completion: @escaping @MainActor @Sendable (Bool) -> Void) {
        guard canAcceptNamedAnnounce else {
            observation?.record(.retired, reason: .processRetired)
            completion(false); return
        }
        beginTurnEvidence(auto: false, automaticReason: automaticReason, noteID: observation?.noteID)
        // 2026-11-03: this used to pass `wire: text`, which disabled Codex
        // steering, so a note to a lane mid-turn went out as a plain line. The
        // proxy keeps a plain line for the NEXT turn and (FIFO) holds every
        // later steer behind it, so on a multi-hour turn the body never
        // reached the model while the receipt said delivered. A busy
        // steering-capable lane now takes it as a steer, and the receipt
        // (completion) fires only when the provider confirms.
        let deliveryGeneration = generation
        let recoveryDelivery = automaticReason == .quotaResume
            && heldResumeDeliveryGeneration == deliveryGeneration
        send(text, wire: wire, tierRouted: true, authorship: authorship, automaticReason: automaticReason,
             transportReceipt: { [weak self] accepted in
                 completion(accepted)
                 guard recoveryDelivery, let self, self.generation == deliveryGeneration,
                       self.heldResumeDeliveryGeneration == deliveryGeneration else { return }
                 self.heldResumeDeliveryGeneration = nil
                 guard accepted, self.connected, !self.loading, self.process?.isRunning == true,
                       self.stdin != nil, self.quotaHold == nil, !self.incognitoActive,
                       self.lastStartArgs?.privacyMode.usesEphemeralRetention != true else { return }
                 self.dispatchHeldSends(automaticReason: .quotaResume, preserveTarget: true)
             }, announceObservation: observation)
    }

    /// Retire our exited proxy before an explicit queued request starts another.
    /// This is resource cleanup, not Stop: pending work, reasons and turn evidence
    /// must survive. start() owns the replacement generation and its launch.
    private func retireExitedProxyForDisconnectedSend() {
        guard let exited = process, !exited.isRunning else { return }
        retireRecoveryStream()
        laneLedgerBinding?.close()
        laneLedgerBinding = nil
        laneLifecycle = nil
        try? stdoutRead?.close()
        stdoutRead = nil
        readTask?.cancel()
        readTask = nil
        fallbackTask?.cancel()
        fallbackTask = nil
        try? stdin?.close()
        stdin = nil
        process = nil
        yoloActive = false // YOLO never survives a chat process
    }

    func send(_ text: String, images: [String] = [], auto: Bool = false, wire: String? = nil,
              roadmapRef: String? = nil, force: Bool = false, tierRouted: Bool = false,
              privacyOwnerGeneration: Int? = nil,
              // Who composed this text. The default is NO claim: a call site
              // that does not state its authorship is sent as unknown, never as
              // the owner's. ChatPrivacyAuthorship.forTurn can only weaken it.
              authorship: ChatPrivacyAuthorship = .unknown,
              automaticReason: ChatAutomaticReason? = nil,
              transportReceipt: (@MainActor @Sendable (Bool) -> Void)? = nil,
              announceObservation: AnnounceDeliveryObservation? = nil) {
        if !auto { ownerSentSinceLaunch = true; probeOwnerSent() }
        // Watched Gemini's peer lives for one turn, so its image answer does too:
        // unknown again until the next turn's capabilities event arrives.
        if capabilityProvider == "gemini" { negotiatedImages = nil }
        if let key = unsentStorageKey { ChatTurnGuardPrefs.clear(for: key, only: .stopped) } // a new turn supersedes a Stop
        // Only the named-mailbox entrypoint supplies this receipt. A callback
        // cannot certify delivery merely because send() returned or queued a
        // bubble: it fires true after the actual pipe write, never earlier.
        var writeScheduled = false
        defer {
            if !writeScheduled {
                transportReceipt?(false)
                announceObservation?.record(.retired, reason: .processRetired)
            }
        }
        if transportReceipt != nil && (!tierRouted || !canAcceptNamedAnnounce) { return }
        let ownerFollowUp = !auto && !tierRouted && !force && automaticReason == nil
        let awaitingHeldRecovery = ownerFollowUp && ((limitResumeSpec != nil && !heldSends.isEmpty)
            || heldResumeDeliveryGeneration == generation)
        if !auto && (!text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !images.isEmpty) {
            if !(tierRouted && automaticReason == .quotaResume)
                && (!ownerFollowUp || (quotaHold == nil && !awaitingHeldRecovery)) {
                cancelLimitResume(source: .manualSend)
                limitResumeControlsAutomaticReset = false
            }
            awaitingAutoOutcome = nil // human takeover invalidates telemetry, not loop policy
        }
        if !tierRouted { beginTurnEvidence(auto: auto, automaticReason: automaticReason, noteID: announceObservation?.noteID) }  // evidence only
        if !tierRouted && !auto {
            let sent = text.trimmingCharacters(in: .whitespacesAndNewlines)
            if !sent.isEmpty { resolveSuggestionSeed(against: sent) }
        }
        if !tierRouted && !auto && !busy && quotaHold == nil && !awaitingHeldRecovery && lastStartArgs != nil {
            // Preserve routing as-is. Its asynchronous provider/session
            // changes are outside this exact-lane observation slice.
            announceObservation?.record(.retired, reason: .routingUnobserved)
            routeTierTurn(text, images: images, wire: wire, roadmapRef: roadmapRef, force: force,
                          privacyOwnerGeneration: privacyOwnerGeneration, authorship: authorship, automaticReason: automaticReason)
            return
        }
        commitLive()  // ordering: buffered live rows land before this path reads/mutates messages
        // Any send starts a turn, so cancel a pending idle nudge (the session is
        // no longer stale). A MANUAL send also means the human is participating:
        // refill the budget so answering a question doesn't count against the loop.
        idleNudgeItem?.cancel(); idleNudgeItem = nil
        if !auto {
            autoContinueQuotaResumeItem?.cancel(); autoContinueQuotaResumeItem = nil
            autoContinueQuotaResetAt = nil
            consecutiveAutoContinueQuotaWaits = 0
            if autoContinue { autoContinueRemaining = autoContinueCap }
        }
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        let wireAuthorship = ChatPrivacyAuthorship.forTurn(declared: authorship, auto: auto,
                                                           automaticReason: automaticReason)
        let privacyOwner = !auto && privacyOwnerClientGeneration == generation && privacyOwnerGeneration == generation
        let originalPlainText = !auto && automaticReason == nil && (privacyOwnerClientGeneration != generation || privacyOwner) ? trimmed : nil
        // The bytes to claude: `wire` when a summon rewrote the prompt, else the
        // displayed text. Empty-guard uses the DISPLAY (a summon's display is
        // always non-empty), so a normal send is unchanged.
        let wireText = (wire ?? text).trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty || !images.isEmpty else { return }
        // Owner spec (notice consolidation, 2026-10-26): the interrupted-
        // session notice must clear itself once the chat resumes, not only
        // via the banner's own Continue/Dismiss actions. Any genuine new
        // turn -- typed text the user actually sends, whether or not it is
        // literally "Continue your previous response" -- IS the chat
        // resuming, so a stale banner left over from a prior reconnect no
        // longer describes reality. An empty/no-op attempt (caught by the
        // guard above) does not count.
        if interruptedNotice { interruptedNotice = false }
        if modelLimit != nil { modelLimit = nil }
        // HELD: a provider limit is in effect. Keep the message locally with a
        // queued bubble; it dispatches at release (reset / switch / Send now).
        // `force` is the explicit "send anyway" escape hatch.
        // A hold saved by an older build records no agent, account or model, so
        // nothing but its reset time can say it has ended. Once that has passed
        // it blocks nothing: drop it and let this send (and any held ones) go.
        if let stale = quotaHold, stale.agent.isEmpty, let at = stale.resetsAt, at <= Date() {
            holdReleaseItem?.cancel(); holdReleaseItem = nil
            quotaHold = nil
            ChatTrace.note("HOLD-DROPPED \(traceProject) legacy-hold-past-reset")
        }
        if (quotaHold != nil || awaitingHeldRecovery) && !force {
            let message = ChatMessage(role: "user", text: ChatAutomaticReason.envelope(images.isEmpty ? trimmed
                                      : "\(trimmed)  🖼 \(images.count)", reason: automaticReason), queued: true,
                                      originalPlainText: originalPlainText,
                                      hadImages: !auto && !images.isEmpty, automaticReason: automaticReason,
                                      authorship: wireAuthorship)
            heldSends.append(HeldSend(id: message.id, text: text, images: images, wire: wire,
                                      roadmapRef: roadmapRef, automaticReason: automaticReason,
                                      authorship: authorship))
            messages.append(message)
            adoptTurnEvidence(message.id)
            noteHeld(message.id)
            scheduleHoldRelease() // explicit typed follow-up retains its existing reset choice
            return
        }
        // DISCONNECTED: the proxy is gone (a quota hold tore it down and the
        // user chose "Queue for me", it hit EOF, ...) but this pane still
        // knows its session. Owner report 2026-09-27: after a limit reset the
        // Send button stayed grey while typing, and a send here fell through
        // to `guard let stdin else { return }` -- the draft was cleared and
        // the message vanished. Queue it with any already-held messages and
        // respawn the session; the `ready` drain delivers them in order (the
        // same path releaseQuotaHold(dispatch:) uses).
        if !auto, process?.isRunning != true, let args = lastStartArgs, args.commandemPath != nil {
            // The process can exit after named preflight. Never turn an
            // addressed delivery attempt into a reconnect or a held resend.
            if transportReceipt != nil { return }
            retireExitedProxyForDisconnectedSend()
            let message = ChatMessage(role: "user", text: ChatAutomaticReason.envelope(images.isEmpty ? trimmed
                                      : "\(trimmed)  🖼 \(images.count)", reason: automaticReason), queued: true,
                                      originalPlainText: originalPlainText, hadImages: !images.isEmpty, automaticReason: automaticReason,
                                      authorship: wireAuthorship)
            heldSends.append(HeldSend(id: message.id, text: text, images: images, wire: wire,
                                      roadmapRef: roadmapRef, automaticReason: automaticReason,
                                      authorship: authorship))
            messages.append(message)
            noteTurnQueued(adoptTurnEvidence(message.id), outcome: "respawn")
            ChatTrace.note("RESPAWN-ON-SEND \(traceProject) held=\(heldSends.count)")
            // No process is running (we are in that branch), so no spawn is
            // in flight: a spawned-but-not-ready proxy already counts as
            // running and takes the normal stdin path below.
            pendingHeldDispatch = true
            pendingHeldDispatchAutomaticReason = nil
            start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
                  resume: sessionID, model: args.model, effort: args.effort,
                  agent: args.agent, account: args.account,
                  workbench: args.workbench, noSeed: args.noSeed,
                  privacyMode: args.privacyMode)
            return
        }
        guard let stdin else { return }
        // Don't write into a dead pipe. If the proxy already exited (the
        // session ended / quota / error), writing would raise EPIPE; we
        // ignore SIGPIPE app-wide (see CommandemApp.init) so this no longer
        // kills the app, but a clean "reopen the chat" notice beats a raw
        // send error. The reader task also flips connected=false on EOF.
        guard process?.isRunning == true else {
            lastError = "chat session ended; reopen the chat to continue"
            busy = false
            return
        }
        if !auto, matrixBridgeWrite?.phase == .armed, !matrixBridgeDestinationMatches() {
            lastError = "The reviewed Matrix destination changed. Review the transition again before sending."
            return
        }
        // An auto-continue turn shows a compact marker (with the remaining
        // budget) instead of dumping the full nudge prompt into the transcript.
        let label: String
        if auto {
            // Self-describing marker (owner report 2026-09-06: "auto-continue
            // sent the word custom instead of my customized prompt"). The wire
            // always carried the full text; the transcript marker showed only
            // the KIND, and for a custom prompt the kind string is literally
            // "custom" -- which reads as if that word was sent. A custom
            // continuation now shows the actual text (clipped); composed kinds
            // keep their label, since their prompts are generated boilerplate.
            label = Self.autoMarkerLabel(kind: lastAutoKind,
                                         remaining: autoContinueRemaining,
                                         sentText: trimmed)
        } else if images.isEmpty {
            label = trimmed
        } else {
            label = trimmed.isEmpty ? "🖼 \(images.count) image\(images.count == 1 ? "" : "s")"
                : "\(trimmed)  🖼 \(images.count)"
        }
        // Busy sends begin queued. An exact provider steering acknowledgement
        // promotes the matching correction; unsupported/task-shaped sends
        // retain the proxy's one-next-turn-per-completion treatment.
        let wasBusy = busy
        let bubble = ChatMessage(role: "user", text: ChatAutomaticReason.envelope(label, reason: automaticReason), queued: wasBusy,
                                 originalPlainText: originalPlainText,
                                 hadImages: !auto && !images.isEmpty, automaticReason: automaticReason,
                                 authorship: wireAuthorship)
        let requestText = auto ? wireText : beginMatrixBridgeWrite(wireText, turnID: bubble.id)
        let providerRequestText = ChatAutomaticReason.envelope(requestText, reason: automaticReason)
        let writeGeneration = generation
        messages.append(bubble)
        if wasBusy { noteTurnQueued(adoptTurnEvidence(bubble.id), outcome: "busy") } else { adoptTurnEvidence(bubble.id) }
        busy = true
        pendingPlan = nil // sending a turn supersedes any pending plan card
        flaggedTurn = nil // ...and clears a prior flag banner
        clearSmartReplies() // a new turn supersedes the last turn's tap-replies
        thinkingBuf = ""; flushRender()
        var payload: [String: Any] = ["text": providerRequestText]
        // Every turn line states its authorship and names its bubble, so the
        // gate can pick the rule and a label can find its message.
        payload["authorship"] = wireAuthorship.rawValue
        payload["privacy_message_id"] = bubble.id.uuidString
        if privacyOwnerClientGeneration == generation {
            payload["privacy_origin"] = privacyOwner ? "owner" : "automatic"
        }
        if requestText == trimmed,
           let control = codexSteeringControl(busy: wasBusy, auto: auto, text: trimmed,
                                              images: images, wire: wire, roadmapRef: roadmapRef,
                                              messageID: bubble.id) {
            for (key, value) in control { payload[key] = value }
            if automaticReason == .operatorNote, let observation = announceObservation,
               observation.requestsActedAck {
                let id = AnnounceWatch.shellArgument(observation.noteID)
                payload["text"] = providerRequestText + "\n\nAfter acting on this note, record the result with "
                    + "commandem announce --ack \(id) --evidence \"<verifying output>\"."
            }
        }
        if !images.isEmpty { payload["images"] = images }
        if let roadmapRef, !roadmapRef.isEmpty { payload["roadmap_ref"] = roadmapRef }
        if registryAgent == "antigravity" {
            // Antigravity spawns a new process per turn: send the tab's CURRENT
            // model and effort as the exact catalog selector, so a mid-session
            // picker change reaches the next turn (owner decision 2026-12-06).
            let prefKey = registryPreferenceKey.isEmpty ? nil : registryPreferenceKey
            let model = ChatModelPrefs.model(for: registryProject, agent: "antigravity", preferenceKey: prefKey)
            let effort = ChatEffortPrefs.effort(for: registryProject, agent: "antigravity", preferenceKey: prefKey)
            let families = AntigravityCatalogState.shared.families(for: startedAccount?.account ?? "default")
            if let choice = AntigravityTurnModel.payload(families: families, model: model, effort: effort) {
                payload["antigravity_model"] = choice
            }
        }
        guard var data = try? JSONSerialization.data(withJSONObject: payload) else {
            // The bubble + busy were already set above; a bare return here
            // would wedge the composer (stuck busy, message looks sent,
            // nothing sent). Mirror the write-failure handling below.
            lastError = "send failed: could not encode message"
            busy = false
            resetMatrixBridgeWrite(bubble.id, generation: writeGeneration)
            return
        }
        data.append(0x0A)  // newline-delimited
        rememberSentTurn(bubble.id, SentTurn(text: text, images: images, wire: wire, roadmapRef: roadmapRef,
                                             auto: auto, authorship: authorship, automaticReason: automaticReason))
        markSubmitted(bubble.id, active: !wasBusy)
        // Off the main actor (see stdinQueue): the write can block on a
        // multi-MB turn or a stalled proxy, which must never freeze the UI.
        let fh = stdin  // strong capture keeps the handle alive for the write
        let bridgeWriteProbe = matrixBridgeWriteProbe
        writeScheduled = true
        // A mid-turn Codex steer is confirmed by the proxy's accepted_mid_turn
        // for this exact bubble, not by the pipe write. Register before the
        // write so a fast acknowledgement cannot beat the registration. Any
        // other busy non-claude send waits in the proxy's next-turn queue and
        // is NOT confirmed (its receipt stays false); an idle or claude lane
        // starts or joins the turn at write time.
        let steered = payload["type"] as? String == "steer"
        let observation = announceObservation?.bound(bubbleID: bubble.id, generation: writeGeneration,
            acknowledgement: steered && capabilityProvider == "codex" ? .codexSteer : .unavailable)
        if let observation { observeAnnounceInput(observation, id: bubble.id) }
        let confirmation = transportReceipt
        let confirmsAtWrite = !steered && (!wasBusy || capabilityProvider == "claude")
        if steered, let confirmation { providerConfirmations[bubble.id] = confirmation }
        let bubbleID = bubble.id
        stdinQueue.async {
            observation?.record(.writeStarted)
            bridgeWriteProbe?("write_attempted")
            do {
                try fh.write(contentsOf: data)
                observation?.record(.bytesWritten)
                if confirmsAtWrite { observation?.record(.turnStarted) }
                bridgeWriteProbe?("write_succeeded")
                Task { @MainActor [weak self] in
                    if !steered { confirmation?(confirmsAtWrite) }
                    self?.finishMatrixBridgeWrite(
                        bubble.id, writtenAt: Date(), generation: writeGeneration)
                }
            } catch {
                observation?.record(.retired, reason: .writeFailed)
                Task { @MainActor [weak self] in
                    if self?.announceObservations[bubbleID]?.generation == writeGeneration {
                        self?.announceObservations.removeValue(forKey: bubbleID)
                        self?.announceObservationTimers.removeValue(forKey: bubbleID)?.cancel()
                    }
                    if steered { self?.providerConfirmations.removeValue(forKey: bubbleID) }
                    confirmation?(false)
                    self?.lastError = "send failed: " + UserErrorText.describe(error, fallback: "The message was not delivered.")
                    self?.busy = false
                    self?.resetMatrixBridgeWrite(bubble.id, generation: writeGeneration)
                }
            }
        }
    }

    /// One mention is one adapter turn. The main proxy and selected provider
    /// remain intact. Each provider's mention lane resumes only its own session.
    @discardableResult
    func sendMention(_ text: String, task: String, agent: String,
                     authorship: ChatPrivacyAuthorship = .ownerRelayed) -> Bool {
        guard MentionRoute.agents.contains(agent), !task.isEmpty,
              let args = lastStartArgs, args.commandemPath != nil else {
            notice = "Chat is not ready; your mentioned turn is kept in the composer."
            return false
        }
        guard !args.privacyMode.usesEphemeralRetention else {
            notice = "Mentioned provider turns are unavailable in (args.privacyMode.label); they would create a separate provider session."
            return false
        }
        resolveSuggestionSeed(against: text.trimmingCharacters(in: .whitespacesAndNewlines))
        if agent == args.agent {
            guard connected, process?.isRunning == true else { return false }
            messages.append(ChatMessage(role: "system", text: "\(ChatAgentPrefs.label(agent)) · mentioned turn"))
            // The wire is the task with the mention peeled off, not the draft.
            send(text, wire: task, authorship: authorship.resent)
            return true
        }
        guard mentionTurns[agent] == nil else {
            notice = "\(ChatAgentPrefs.label(agent)) is still answering a mention; your draft is kept."
            return false
        }
        let child = makeMentionTurn(text, task: task, agent: agent)
        child.pendingResendAuthorship = authorship.resent
        let pref = registryPreferenceKey.isEmpty ? args.project : registryPreferenceKey
        child.start(commandemPath: args.commandemPath, project: args.project,
                    mode: args.mode, resume: mentionResumeIDs[agent]
                        ?? ChatLiveSessionPrefs.id(for: args.project, agent: agent,
                                                   preferenceKey: child.registryPreferenceKey),
                    model: ChatModelPrefs.model(for: pref, agent: agent),
                    effort: ChatEffortPrefs.effort(for: pref, agent: agent),
                    agent: agent, account: args.account,
                    workbench: args.workbench, noSeed: args.noSeed,
                    privacyMode: args.privacyMode)
        return true
    }

    /// Kept separate from process launch so event/lifecycle behavior is testable
    /// with the real ChatEvent decoder and zero CLI invocations.
    func makeMentionTurn(_ text: String, task: String, agent: String) -> CommandemChat {
        commitLive()
        let sid = UUID().uuidString
        var message = ChatMessage(role: "sidecar", text: text)
        message.sidecarID = sid
        message.sidecarAgent = agent
        messages.append(message)
        let child = CommandemChat()
        if let recoveryInbox { child.bindPrivacyRecoveryInbox(recoveryInbox) }
        child.isMentionTurn = true
        child.registryPreferenceKey = "\(registryPreferenceKey.isEmpty ? startedProject : registryPreferenceKey)#mention:\(agent)"
        child.pendingResend = task
        mentionTurns[agent] = child
        child.mentionEvent = { [weak self, weak child] event in
            guard let self, let child else { return }
            if event == "hello", let i = self.messages.firstIndex(where: { $0.sidecarID == sid }) {
                self.messages[i].sidecarStarted = true
            }
            guard event == "result" || event == "error" || event == "eof" else { return }
            child.commitLive()
            // Skip replayed history: this bubble represents only this turn.
            let turnStart = child.messages.lastIndex(where: { $0.role == "user" }).map { $0 + 1 } ?? 0
            let answer = child.messages.dropFirst(turnStart).filter { !$0.historical && $0.role == "assistant" }
                .map(\.text).joined(separator: "\n\n")
            let failed = event != "result" || child.flaggedTurn != nil
            let body = failed ? (child.lastError ?? child.quotaHold?.reason ?? child.flaggedTurn?.reason ?? "Agent ended before completing the turn.")
                : (answer.isEmpty ? "Turn completed without a text reply." : answer)
            self.markSidecar(sid, answer: body, isError: failed)
            if event == "result", let session = child.sessionID {
                self.mentionResumeIDs[agent] = session
            }
            child.mentionEvent = nil
            // End the proxy after the terminal event has finished decoding.
            // No continuation or next user turn can enter this child.
            Task { @MainActor [weak self] in
                child.stop()
                if self?.mentionTurns[agent] === child { self?.mentionTurns.removeValue(forKey: agent) }
            }
        }
        return child
    }

    // askSidecar (phase 30) asks a question ALONGSIDE the running turn:
    // it appends a distinct sidecar bubble to the transcript and writes a
    // {"type":"sidecar","id","text"} control line the proxy answers with a
    // SEPARATE one-shot agent (same model), leaving the live turn
    // untouched. The bubble spins until sidecar_start/result/error lands
    // (correlated by id). No-op on empty text / dead pipe. Returns the
    // message id so a caller can react if needed.
    @discardableResult
    func askSidecar(_ text: String) -> UUID? {
        let q = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty else { return nil }
        guard let stdin, process?.isRunning == true else {
            lastError = "chat session ended; reopen the chat to continue"
            return nil
        }
        resolveSuggestionSeed(against: q)
        let sid = UUID().uuidString
        var m = ChatMessage(role: "sidecar", text: q)
        m.sidecarID = sid
        messages.append(m)
        let payload: [String: Any] = ["type": "sidecar", "id": sid, "text": q]
        guard var data = try? JSONSerialization.data(withJSONObject: payload) else {
            markSidecar(sid, answer: "could not encode the question", isError: true)
            return m.id
        }
        data.append(0x0A)
        let fh = stdin
        stdinQueue.async {
            do {
                try fh.write(contentsOf: data)
            } catch {
                Task { @MainActor [weak self] in
                    self?.markSidecar(sid, answer: "send failed: " + UserErrorText.describe(error, fallback: "The message was not delivered."),
                                      isError: true)
                }
            }
        }
        return m.id
    }

    // markSidecar fills the matching sidecar bubble's answer / error state
    // in place (found by correlation id). Mutating the value re-renders
    // exactly that row via ChatMessageRow's ==.
    private func markSidecar(_ id: String, answer: String, isError: Bool) {
        commitLive()  // ordering: buffered live rows land before this path reads/mutates messages
        guard let i = messages.firstIndex(where: {
            $0.role == "sidecar" && $0.sidecarID == id
        }) else { return }
        messages[i].sidecarAnswer = answer
        messages[i].sidecarError = isError
        messages[i].sidecarStarted = true
    }

    // decide answers a pending `confirm` with Allow/Deny by writing the
    // decision line back on the proxy stdin. The Go side owns the
    // policy + fail-closed timeout; clearing pendingConfirm here is
    // just the UI returning to the composer. If the write fails the
    // proxy still fails closed (denies) on its own timeout.
    func decide(_ id: String, allow: Bool, scope: String? = nil, pattern: String? = nil) {
        // Generic command grants cannot answer MCP forms, even through a stale caller.
        guard pendingConfirm?.elicitation == nil else { return }
        pendingConfirm = nil
        guard let stdin else { return }
        var payload: [String: Any] = [
            "confirm_id": id, "decision": allow ? "allow" : "deny"]
        // Always-allow (no dead ends): scope session|project|global + the
        // pattern; the proxy records it (session memory or policy write).
        if allow, let scope, let pattern, !pattern.isEmpty {
            payload["scope"] = scope
            payload["pattern"] = pattern
        }
        guard var data = try? JSONSerialization.data(withJSONObject: payload)
        else {
            // Encode failed: the card is already dismissed, so surface why
            // the decision didn't go through (the proxy still fails closed
            // and denies on its own timeout, so this is safe, not silent).
            lastError = "decision failed: could not encode"
            return
        }
        data.append(0x0A)
        // Off-main like send() (the proxy fails closed on its own timeout if
        // this write is lost, so a blocked/failed write is safe, never
        // silent app-freeze).
        let fh = stdin
        stdinQueue.async { try? fh.write(contentsOf: data) }
    }

    // Keep MCP input visible until the backend confirms resolution. The backend
    // validates content against its own parsed schema and refuses standing grants.
    func decideMCP(_ id: String, action: MCPConfirmationAction,
                   content: [String: MCPConfirmationValue]?) {
        guard let pending = pendingConfirm, pending.id == id,
              let request = pending.elicitation, mcpSubmittingID != id, let stdin else { return }
        guard action != .allow || request.unavailableReason == nil else { return }
        struct Answer: Encodable {
            let confirm_id: String
            let decision: MCPConfirmationAction
            let elicitation_content: [String: MCPConfirmationValue]?
            func encode(to encoder: Encoder) throws {
                var c = encoder.container(keyedBy: Keys.self)
                try c.encode(confirm_id, forKey: .confirm_id)
                try c.encode(decision, forKey: .decision)
                if let elicitation_content { try c.encode(elicitation_content, forKey: .elicitation_content) }
                else { try c.encodeNil(forKey: .elicitation_content) }
            }
            enum Keys: String, CodingKey { case confirm_id, decision, elicitation_content }
        }
        let answer = Answer(confirm_id: id, decision: action,
                            elicitation_content: action == .allow && request.mode != "url" ? content : nil)
        guard var data = try? JSONEncoder().encode(answer), data.count <= 40 * 1024 else {
            lastError = "MCP response could not be encoded within the supported size."
            return
        }
        data.append(0x0A)
        mcpSubmittingID = id
        let fh = stdin
        let responseGeneration = generation
        let responseBytes = data
        stdinQueue.async { [weak self] in
            do { try fh.write(contentsOf: responseBytes) }
            catch {
                Task { @MainActor [weak self] in
                    guard let self, self.generation == responseGeneration,
                          self.pendingConfirm?.id == id, self.mcpSubmittingID == id else { return }
                    self.mcpSubmittingID = nil
                    self.lastError = "MCP response could not be delivered. The request remains pending."
                }
            }
        }
    }

    // interrupt cancels the in-flight turn IN-BAND: it writes a control line
    // the proxy forwards as claude's {"type":"interrupt"}, which stops the
    // current turn WITHOUT killing + respawning the session. The terminal
    // event that follows (result/error) clears `busy` the usual way; the
    // session stays alive and resumable. A no-op if nothing is running.
    /// Writes one control line on the proxy's stdin, off main like interrupt().
    /// Returns false when no live process can take it.
    @discardableResult
    func writeControlLine(_ line: Data) -> Bool {
        guard let stdin, process?.isRunning == true else { return false }
        let fh = stdin
        stdinQueue.async { try? fh.write(contentsOf: line) }
        return true
    }

    func interrupt() {
        ownerInterruptedTurn = true
        if let key = unsentStorageKey { ChatTurnGuardPrefs.set(.stopped, for: key) } // the owner stopped this turn on purpose
        guard let stdin, process?.isRunning == true else { return }
        let line = Data("{\"interrupt\":true}\n".utf8)
        let fh = stdin
        stdinQueue.async { try? fh.write(contentsOf: line) }
    }

    // "Retry now" on the reconnecting banner: short-circuits the Go proxy's
    // remaining backoff wait (reconnectWait's skipAhead channel) rather than
    // tearing anything down here -- the proxy process never died, so there
    // is nothing to respawn on this side. A no-op if the process already
    // exited (the bounded give-up already happened; an ordinary `error`
    // event will have cleared reconnectStatus).
    func retryReconnectNow(shownGeneration: String? = nil) {
        guard let stdin, process?.isRunning == true,
              let line = ReconnectRetry.line(shown: shownGeneration, current: reconnectStatus) else { return }
        let fh = stdin
        stdinQueue.async { try? fh.write(contentsOf: line) }
    }

    private func scheduleRender() {
        guard !renderScheduled else { return }
        let nanos = ChatAppearancePrefs.renderNanos(
            TestPrefsOverride.defaults.string(forKey: ChatAppearancePrefs.speedKey) ?? "Normal")
        // (The former transcript-size ADAPTIVE floor is gone: under @Observable
        // with the StreamingTail extraction, a token flush re-evaluates only the
        // two-view tail and re-lays one Text -- transcript size no longer
        // multiplies the flush cost, so big sessions stream at full rate again.)
        if nanos == 0 {
            flushRender()
            return
        }
        renderScheduled = true
        Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: nanos)
            self?.flushRender()
        }
    }

    /// Settle the live thinking buffer into the transcript as its own row
    /// instead of discarding it (owner: "why aren't the thinking comments
    /// shown and kept in the message history?"). Called at each boundary that
    /// used to zero the buffer mid-turn -- first answer delta, a tool call,
    /// the assistant message -- so the record keeps the reasoning in the
    /// order it happened. Error/stop/reset paths still discard: a torn
    /// half-thought from an aborted turn is noise, not record.
    private func commitThinking() {
        guard !thinkingBuf.isEmpty else { return }
        liveBuf.append(ChatMessage(role: "thinking", text: readableThinkingText(thinkingBuf)))
        thinkingBuf = ""
    }

    /// Codex emits each user-visible reasoning summary as Markdown such as
    /// `**Inspecting the parser**`. Consecutive summary events used to be
    /// concatenated byte-for-byte, producing `**first****second**`: invalid
    /// Markdown and an unreadable run of labels. Repair only that exact closing
    /// bold / opening bold boundary. Arbitrary token deltas remain byte-exact.
    /// Applying this at display time also repairs transcripts saved before the
    /// streaming join was fixed.
    nonisolated static func readableThinkingText(_ text: String,
                                                 provider: String) -> String {
        guard provider == "codex" else { return text }
        return text.replacingOccurrences(of: "****", with: "**\n\n**")
    }

    private func readableThinkingText(_ text: String) -> String {
        Self.readableThinkingText(text, provider: thinkingProvider)
    }

    private func appendThinking(_ text: String) {
        thinkingBuf = readableThinkingText(thinkingBuf + text)
    }

    private func flushRender() {
        renderScheduled = false
        commitLive()
        let cleanedStream = Self.cleanChatText(streamingBuf)
        if cleanedStream != streaming { streaming = cleanedStream }
        let readableThinking = readableThinkingText(thinkingBuf)
        if readableThinking != thinking { thinking = readableThinking }
    }

    // clearSmartReplies drops the last turn's tap-replies and invalidates any
    // in-flight fetch (so its result can't land after the state moved on).
    func clearSmartReplies() {
        replySeq &+= 1
        if !smartReplies.isEmpty { smartReplies = [] }
    }

    // scheduleSmartReplies fetches SHORT tap-to-send replies to the agent's last
    // message once a turn completes. Pure transport: the Go core (`commandem
    // suggest --reply`) owns generation + cheap-first routing and parsing.
    // The selected route may use provider quota. Silent on failure; never
    // an error surface.
    // AUTO path (turn completion). OFF BY DEFAULT: generation once cost
    // ~1.2-2.5s PER TURN on the on-device route, with heavy neural-engine work
    // that saturated the machine right as you read the reply and typed the next
    // message. A per-turn model call for tap-reply chips is a bad default; it's
    // now opt-in (Settings > Chat > "Smart replies"). Unset => false. The
    // lighter, cached starter-chip suggestions stay on.
    private func scheduleSmartReplies() {
        replySeq &+= 1 // invalidate any prior fetch even if we bail
        guard TestPrefsOverride.defaults.bool(forKey: "commandem.chatSmartReplies") else {
            if !smartReplies.isEmpty { smartReplies = [] }
            return
        }
        generateSmartReplies()
    }

    // ON-DEMAND path: the composer's "Suggest replies" button. An explicit tap
    // is an explicit generation request (the user asked for it),
    // so it bypasses the default-off gate and flips generatingReplies for a
    // spinner. Distinct from the auto path only in the gate.
    func requestSmartReplies() {
        replySeq &+= 1
        generateSmartReplies()
    }

    // Shared generation. Sets smartReplies (or leaves them) on the latest
    // request; generatingReplies drives the button spinner and is reset only by
    // the LATEST request's completion (a stale one must not clear a live one).
    private func generateSmartReplies() {
        let seq = replySeq
        guard lastStartArgs?.privacyMode.usesEphemeralRetention != true else {
            if !smartReplies.isEmpty { smartReplies = [] }
            generatingReplies = false
            return
        }
        guard let assistant = messages.last(where: { $0.role == "assistant" })?.text,
              !assistant.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              let path = commandemBinaryPath else {
            if !smartReplies.isEmpty { smartReplies = [] }
            return
        }
        let project = startedProject
        guard !project.isEmpty else { return }
        let args = lastStartArgs
        let evidence = SuggestionProducerEvidence(
            family: "smart_reply", context: .init(
                project: project, provider: args?.agent ?? "",
                account: args?.account ?? "", model: args?.model ?? "",
                privacy: args?.privacyMode ?? .standard),
            path: "unknown", source: "assistant_turn", scorer: "smart_reply")
        generatingReplies = true
        Task { [weak self] in
            let r = await CommandemExec.capture(
                commandemPath: path,
                ["suggest", project, "--reply", "--json", "-n", "3"],
                stdin: assistant)
            guard let self else {
                evidence.complete(candidateIDs: [], failure: "superseded"); return
            }
            // A newer request started while we awaited -> this result is stale;
            // leave the spinner to the newer one.
            guard seq == self.replySeq else {
                evidence.complete(candidateIDs: [], failure: "superseded"); return
            }
            defer { self.generatingReplies = false }
            guard r.ok, let data = r.output.data(using: .utf8),
                  let env = try? JSONDecoder().decode(ReplyEnvelope.self, from: data)
            else { evidence.complete(candidateIDs: [], failure: "generation"); return }
            let reps = env.suggestions
                .map { ChatReply(text: $0.text, insert: $0.insert) }
                .filter { !$0.text.isEmpty }
            evidence.complete(candidateIDs: reps.map(\.metricID), generation: env.generation)
            self.smartReplyEvidence = evidence
            if reps != self.smartReplies { self.smartReplies = reps }
        }
    }

    private struct ReplyEnvelope: Decodable {
        struct Item: Decodable {
            let text: String
            let insert: String?
        }
        let suggestions: [Item]
        let generation: ReplyGenerationEvidence?
    }

    func stop(preserveRelaunchSnapshot: Bool = false, limitResumeCancelSource: ChatLimitResumeCancelSource = .manualStop) {
        apiRetryNotice = nil
        relaunchSnapshotStopping = true
        LiveChatRelaunchRecovery.active?.stopped(self, preserveForQuit: preserveRelaunchSnapshot)
        retireRecoveryStream()
        if !limitResumeInternalLifecycle {
            if !preserveRelaunchSnapshot, restoredQuotaBinding != nil {
                retireRestoredQuota()
                quotaHold = nil
            }
            if preserveRelaunchSnapshot {
                limitResumeLookup = nil
                limitResumeController?.detachForRelaunch()
                limitResumeController = nil
                limitResumeSpec = nil
                restoredLimitResumeSpec = nil
            } else {
                cancelLimitResume(source: limitResumeCancelSource)
            }
            if quotaHold != nil {
                ChatTrace.note("QUOTA-HOLD suspend path=stop \(quotaHoldTraceIdentity) \(traceProject)")
            }
            holdReleaseItem?.cancel(); holdReleaseItem = nil
            providerTurnOpen = false; ownerInterruptedTurn = false
            if let wakeObserver { NSWorkspace.shared.notificationCenter.removeObserver(wakeObserver) }
            wakeObserver = nil
            limitResumeControlsAutomaticReset = false
        }
        // Invalidate queued persistence before any busy/approval/privacy clear
        // can project teardown as a new state for this or a replacement row.
        laneLedgerBinding?.close()
        laneLedgerBinding = nil
        laneLifecycle = nil
        for id in Array(modelSwitchWaiters.keys) { resolveModelSwitch(id, ok: false) }
        // An armed review may ride the existing stop/start that creates its
        // fresh destination. Once bytes were written, however, a restart must
        // never bind that old request to the new provider session.
        abandonMatrixBridgeWriteForStop()
        noteTurnCancelled(reason: evidenceStopReason)
        evidenceStopReason = "user_stop"
        autoContinueQuotaResumeItem?.cancel()
        autoContinueQuotaResumeItem = nil
        autoContinueQuotaResetAt = nil
        consecutiveAutoContinueQuotaWaits = 0
        for child in mentionTurns.values {
            child.mentionEvent = nil
            child.stop()
        }
        mentionTurns.removeAll()
        commitLive()  // ordering: buffered live rows land before this path reads/mutates messages
        modelLimitDecision?.cancel()
        modelLimitDecision = nil
        if busy, pendingResend == nil,
           let lastIdx = messages.lastIndex(where: { $0.role == "user" && !$0.historical }),
           !messages.dropFirst(lastIdx + 1).contains(where: { $0.role == "assistant" && !$0.historical }) {
            let msg = messages[lastIdx]
            let turn = sentTurns[msg.id] ?? SentTurn(
                text: ChatAutomaticReason.payloadBody(msg.text, known: msg.automaticReason),
                images: [], wire: nil, roadmapRef: nil, auto: false,
                authorship: msg.authorship, automaticReason: msg.automaticReason)
            interruptedSendOnStop = (id: msg.id, turn: turn)
        }
        // Cache the CURRENT transcript before teardown, so any restart that
        // resumes this session (mode flip, plan approval -> acceptEdits)
        // preloads what's on screen instead of blanking through the replay
        // window ("chat disappeared after I clicked approve", 2026-07-27).
        // start()'s outgoing capture only covers restarts of THIS instance;
        // a mode flip starts a DIFFERENT instance, and reconcileHistory's
        // cache write is only as fresh as the last replay.
        if lastStartArgs?.privacyMode.usesEphemeralRetention != true,
           let sid = sessionID, !messages.isEmpty {
            ChatTranscriptCache.set(sid, messages)
        }
        // Invalidate any stdout-reader work already dispatched to the main
        // actor: a line split before this cancel can still be mid-hop, and
        // would otherwise mutate state belonging to the next session.
        retireSavedHistory()
        retireAnnounceObservations()
        generation &+= 1
        // Close the stdout pipe BEFORE cancelling the read task so the
        // availableData call sees EOF cleanly instead of racing with
        // task cancellation while the pipe is still open.
        try? stdoutRead?.close()
        stdoutRead = nil
        readTask?.cancel()
        readTask = nil
        fallbackTask?.cancel()
        fallbackTask = nil
        try? stdin?.close()
        stdin = nil
        process?.terminate()
        process = nil
        yoloActive = false // YOLO never survives a chat process
        connected = false
        incognitoActive = false
        loading = false
        busy = false
        streamingBuf = ""
        thinkingBuf = ""
        flushRender()
        pendingConfirm = nil
        pendingPlan = nil
        rateLimit = nil
        flaggedTurn = nil
        reconnectStatus = nil // the proxy process is gone -- nothing left reconnecting
        clearSmartReplies()
        // pendingResend is intentionally NOT cleared here: the model-switch
        // flow sets it and then triggers a stop()+restart, and it must
        // survive that stop to fire on the new session's `ready`.
        // The proxy is gone, so nothing is holding queued turns
        // anymore; don't leave bubbles stuck looking "queued" or mid-flight
        // "steering". A sidecar still awaiting its result is likewise
        // orphaned by the teardown -- resolve it to a terminal error so its
        // bubble doesn't spin forever.
        for i in messages.indices {
            if messages[i].queued { messages[i].queued = false }
            if messages[i].steering { messages[i].steering = false }
            if messages[i].role == "sidecar" && messages[i].sidecarAnswer == nil {
                messages[i].sidecarAnswer = "session ended before the answer arrived"
                messages[i].sidecarError = true
                messages[i].sidecarStarted = true
            }
        }
    }

    // MARK: - Graceful pause for quit (mission m-1066c30f)

    /// The persistence key for this pane's unsent/held text
    /// (ChatUnsentPrefs) -- mirrors ChatRegistry.chatStorageKey (pane key +
    /// agent) so a restore after relaunch lands back in exactly the lane it
    /// left from and never crosses into a different project/agent's
    /// composer. nil for a chat that was never attributed to a registry
    /// pane (a bare test instance), so persistence is a harmless no-op there.
    var unsentStorageKey: String? {
        let pane = registryPreferenceKey.isEmpty ? startedProject : registryPreferenceKey
        guard !pane.isEmpty else { return nil }
        return ChatRegistry.chatStorageKey(for: pane, agent: registryAgent)
    }

    /// Snapshot the in-memory pendingResend + heldSends into ChatUnsentPrefs
    /// (or clear the slot when there is nothing to save). Idempotent, and
    /// safe to call from anywhere -- persistUnsentForQuit never mutates
    /// pendingResend/heldSends itself, only reads them.
    func persistUnsentForQuit() {
        guard !relaunchPrivacyForbidsRetention, let key = unsentStorageKey else { return }
        let held = heldSends.map {
            ChatUnsentPrefs.Item(text: $0.text, images: $0.images, wire: $0.wire,
                                 roadmapRef: $0.roadmapRef, automaticReason: $0.automaticReason)
        }
        var resend: ChatUnsentPrefs.Item?
        if let r = pendingResend, !r.isEmpty {
            resend = ChatUnsentPrefs.Item(text: r, images: pendingImages, wire: nil,
                                          roadmapRef: pendingResendRoadmapRef, automaticReason: pendingResendAutomaticReason)
        }
        var snap = ChatUnsentPrefs.Snapshot(pendingResend: resend, held: held)
        if let h = quotaHold, let at = h.resetsAt, relaunchTurnGuard != .stopped {
            snap.holdMidTurn = h.midTurn
            snap.holdStartedAt = h.startedAt
            snap.holdSessionID = restoredQuotaBinding?.session ?? sessionID ?? confirmedResumeSession
            snap.holdModel = lastStartArgs?.model
            snap.holdResetSource = h.resumeSource.rawValue
            snap.holdRequiresUsageGate = limitResumeControlsAutomaticReset || limitResumeSpec != nil
            snap.holdResetsAt = at
            snap.holdSendAtReset = h.sendAtReset
            snap.holdCredits = h.kind == .credits
            snap.holdReason = "Provider usage limit"
            snap.holdAgent = h.agent
            snap.holdAccount = h.account
            snap.holdFamily = h.family
        }
        // An idle controller created from the journal has not loaded any
        // queued payloads. Keep those private items in their original slot.
        if restoredQuotaBinding != nil, let prior = ChatUnsentPrefs.load(for: key) {
            if snap.held.isEmpty { snap.held = prior.held }
            if snap.pendingResend == nil { snap.pendingResend = prior.pendingResend }
        }
        ChatUnsentPrefs.save(snap, for: key)
    }

    /// Applies a PRIOR quit's persisted unsent/held text once this chat's
    /// session is live again (called from the `ready` handler). Never
    /// clobbers anything already pending from THIS in-memory session (an
    /// active model-switch resend or a live quota hold) -- only a genuinely
    /// idle chat restores, and it fires at most once (the disk record is
    /// cleared before acting on it). Auto-resend mirrors dispatchHeldSends'
    /// force-send pattern (so a restored quota-held item can re-enter the
    /// SAME quota-hold machinery if the limit is still in effect); chip
    /// leaves the items for sendRestoredUnsent()/discardRestoredUnsent().
    func applyRestoredUnsentIfAny(now: Date = Date()) {
        guard let key = unsentStorageKey else { return }
        guard pendingResend == nil, heldSends.isEmpty else { return }
        guard let snap = ChatUnsentPrefs.load(for: key) else { return }
        if snap.holdSessionID != nil, snap.holdResetsAt != nil {
            // A scoped hold may only release through the timer or Go claim.
            // On a manual reconnect its queued text remains explicitly sendable.
            guard restoredQuotaBinding == nil else { return }
            restoredUnsent = ([snap.pendingResend].compactMap { $0 } + snap.held)
            ChatUnsentPrefs.clear(for: key)
            return
        }
        ChatUnsentPrefs.clear(for: key)
        pendingEvidenceSource = "restored"
        var items = snap.held
        if let r = snap.pendingResend { items.insert(r, at: 0) }
        guard !items.isEmpty else { return }
        // The limit these were held for has not reset yet: restore the HOLD,
        // not a send. Sending now is what lost them on 2026-10-09 -- the
        // provider rejects each one, and a rejected turn is not re-held, so
        // the reset finds an empty queue. Each item goes back through send()'s
        // held branch (queued bubble + heldSends, which re-persists with the
        // hold), and the release timer is re-armed. This outranks the chip
        // preference: the hold banner already offers Send now and dismiss.
        // A persisted per-model hold whose family no longer matches this tab's
        // model is dropped here: the refused model is not the one in use.
        let persistedHold = QuotaHold(kind: .limit, reason: "", resetsAt: nil, hits: 1, startedAt: now,
                                      sendAtReset: false, agent: snap.holdAgent ?? "",
                                      account: snap.holdAccount ?? "default", family: snap.holdFamily)
        let holdStillCovers = lastStartArgs.map {
            persistedHold.covers(agent: $0.agent, account: $0.account, model: $0.model)
        } ?? true
        if quotaHold == nil, holdStillCovers, let at = snap.holdResetsAt, at > now {
            quotaHold = QuotaHold(kind: snap.holdCredits == true ? .credits : .limit,
                                  reason: snap.holdReason ?? "Provider limit (held across relaunch)",
                                  resetsAt: at, hits: 1, startedAt: now,
                                  sendAtReset: snap.holdSendAtReset ?? ChatLifecyclePrefs.sendAtReset,
                                  agent: snap.holdAgent ?? "", account: snap.holdAccount ?? "default",
                                  family: snap.holdFamily)
            for item in items {
                send(item.text, images: item.images, wire: item.wire, roadmapRef: item.roadmapRef,
                     automaticReason: item.automaticReason ?? .restoredMessage)
            }
            scheduleHoldRelease()
            ChatTrace.note("UNSENT-RESTORED \(traceProject) n=\(items.count) as=hold resetsAt=\(ISODateCache.string(from: at))")
            return
        }
        ChatTrace.note("UNSENT-RESTORED \(traceProject) n=\(items.count) as=\(ChatLifecyclePrefs.resumeUnsent.rawValue)")
        switch ChatLifecyclePrefs.resumeUnsent {
        case .autoResend:
            for item in items {
                send(item.text, images: item.images, wire: item.wire,
                     roadmapRef: item.roadmapRef, force: true, automaticReason: item.automaticReason ?? .restoredMessage)
            }
        case .chip:
            restoredUnsent = items
        }
    }

    /// Send every restored item (in order) and clear the chip -- the user's
    /// explicit "yes, resend those" decision under ChatLifecyclePrefs
    /// .ResumeUnsent.chip.
    func sendRestoredUnsent() {
        guard !restoredUnsent.isEmpty else { return }
        let items = restoredUnsent
        restoredUnsent = []
        for item in items {
            // The owner's click sends text the app restored from disk.
            send(item.text, images: item.images, wire: item.wire,
                 roadmapRef: item.roadmapRef, force: true,
                 authorship: .ownerRelayed, automaticReason: item.automaticReason)
        }
    }

    /// Discard the restored chip without sending -- the persisted disk copy
    /// is already gone (cleared the moment restoredUnsent was populated in
    /// applyRestoredUnsentIfAny), so this only clears the in-memory
    /// affordance.
    func discardRestoredUnsent() {
        restoredUnsent = []
    }

    /// Surfaces ChatInterruptedBanner once this lane's session is live again
    /// (called from the `ready` handler, next to applyRestoredUnsentIfAny).
    /// Read-and-clear via ChatInterruptedPrefs.consume, so a reconnect that
    /// finds nothing marked is a silent no-op and a marked lane shows the
    /// banner exactly once -- revisiting the tab again later never re-shows
    /// it for the same crash.
    func applyInterruptedNoticeIfAny() {
        guard let key = unsentStorageKey else { ChatTrace.note("INTERRUPTED-CHECK \(traceProject) no-storage-key"); return }
        let marked = ChatInterruptedPrefs.consume(for: key)
        ChatTrace.note("INTERRUPTED-CHECK \(traceProject) agent=\(registryAgent) key=\(key) marked=\(marked)")
        guard marked else { return }
        // App-initiated relaunch of a lane the journal knows: no banner and no Continue click. The auto-continue
        // decision below still runs, and an idle lane with nothing in flight just reattaches. A crash, or a lane
        // the journal never saw, keeps the banner; so does the owner's opt-out of auto-continue.
        let journaled = LiveChatRelaunchRecovery.active?.knownRelaunchLane(namespace: registryPreferenceKey)
        let banner = RelaunchBannerPolicy.showsBanner(
            cause: RelaunchBannerPolicy.cause(journaled: journaled), laneKnown: journaled != nil,
            autoContinueEnabled: AdmiralTab.isTab(namespace: registryPreferenceKey)
                || RelaunchResumePrefs.enabled(TestPrefsOverride.defaults))
        interruptedNotice = banner
        beginUnplannedResume()
        ChatTrace.note("INTERRUPTED-NOTICE \(traceProject) agent=\(registryAgent) "
            + "(previous run's subprocess for this tab was found alive and reconciled at this launch) banner=\(banner) journaled=\(journaled != nil)")
    }

    /// The banner's manual Continue action: an ordinary, explicitly
    /// user-initiated turn asking the model to pick its cut-off response back
    /// up. Deliberately NOT an auto-resend of anything queued -- that is
    /// ChatUnsentPrefs' separate contract -- and deliberately not fired by
    /// applyInterruptedNoticeIfAny itself, per the owner's instruction that
    /// reconnecting must never spend a turn on its own.
    func continueFromInterruption() {
        interruptedNotice = false
        // The owner's click on the banner; the app wrote the words.
        send(LaneContinueVocab.line, authorship: .ownerRelayed)
    }

    /// The banner's Dismiss action: clears the affordance without sending
    /// anything. The durable marker is already gone (consumed when the
    /// banner was populated), so this only clears in-memory state.
    func dismissInterruptedNotice() {
        interruptedNotice = false
    }

    /// Mission m-60289f3a, task 768.9: `AppUpdateWatch.relaunch()` ends the
    /// app the same way `RenderWatch.recoverFromFreeze` does (from the
    /// proxy's point of view -- see the design doc's "What breaks today"
    /// section), so a transport-capable chat needs the SAME detach-not-reap
    /// treatment `ChatProcessLedger.reapOwnChatProxies` already gives
    /// `recoverFromFreeze`, here at the `ChatRegistry`/`CommandemChat` level
    /// instead of the ledger-reap level (this path tears down live, in-memory
    /// `CommandemChat` instances via `pauseForQuit`, not a ledger rescan).
    ///
    /// Returns `true` when a detach was performed (the caller must not also
    /// call `stop()`); `false` when this chat is not eligible -- the feature
    /// is off, no transport directory was ever recorded, or nothing is
    /// currently running -- in which case the caller falls through to the
    /// ordinary `stop()` path, UNCHANGED. With `ChatTransportPrefs.enabled`
    /// off (the shipped default), this guard always fails and every relaunch
    /// is byte-for-byte what it was before this task (see
    /// `testForRelaunchFalseWhenFeatureDisabled...` et al.).
    ///
    /// Mechanism: closes only OUR end of stdin (a plain EOF) and never
    /// signals the process. `cmd/commandem/chat_transport_attach.go`'s
    /// `bridgeChatTransportAttach` treats a plain stdin EOF as "detach,
    /// don't stop" (closing its own connection and letting the kernel's
    /// `DetachedTTL` countdown start so a later owner can reattach), but an
    /// explicit SIGTERM reaches its `ctx.Done()` branch and calls
    /// `client.Stop()`, which ends the SESSION outright -- the exact
    /// `stop()`-via-`process?.terminate()` behavior this method exists to
    /// avoid for a transport-capable chat. Deliberately does NOT touch
    /// `laneLedgerBinding`/`laneLifecycle`: closing that binding would
    /// remove the ledger row carrying `transportDir`/`transportGeneration`
    /// that the relaunched instance's `ChatTransportAdoption.
    /// reserveAdoptableEntries` reservation step depends on finding (it
    /// reads every ledger entry with a non-nil `transportDir`, regardless
    /// of which app instance owns it).
    @discardableResult
    private func detachForRelaunchIfTransportCapable() -> Bool {
        guard ChatTransportPrefs.enabled, let dir = transportDir, !dir.isEmpty,
              let proc = process, proc.isRunning else { return false }
        ChatTrace.note("TRANSPORT-DETACHED-FOR-RELAUNCH pid=\(proc.processIdentifier) "
            + "project=\(registryProject) agent=\(registryAgent) transportDir=\(dir) "
            + "(AppUpdateWatch relaunch; closing only our stdin -- a plain EOF, "
            + "never a signal -- so the bridge detaches rather than stops, "
            + "leaving the session for the relaunched instance to reattach)")
        retireRecoveryStream()
        persistUnsentForQuit()
        for id in Array(modelSwitchWaiters.keys) { resolveModelSwitch(id, ok: false) }
        abandonMatrixBridgeWriteForStop()
        readTask?.cancel()
        readTask = nil
        fallbackTask?.cancel()
        fallbackTask = nil
        // Order matters: close OUR stdin write end (plain EOF on the bridge's
        // read side) and never call process.terminate() -- that is the whole
        // difference between this method and stop().
        try? stdin?.close()
        stdin = nil
        try? stdoutRead?.close()
        stdoutRead = nil
        process = nil  // left running/detaching on its own; never signalled
        connected = false
        busy = false
        loading = false
        streamingBuf = ""
        thinkingBuf = ""
        flushRender()
        reconnectStatus = nil  // this instance is no longer the one reconnecting
        return true
    }

    /// Graceful teardown for app quit/relaunch. Persists unsent/held text
    /// first (survives whichever branch runs below), then either stops at
    /// once (an idle chat, or `policy == .never`), waits up to
    /// `boundSeconds` for the in-flight turn to finish (`.bounded`, the
    /// default), or waits unboundedly for it (`.drain`). Non-blocking: the
    /// wait is event-driven off `busy`'s false edge plus (for `.bounded`) an
    /// async timer, never a run-loop spin -- so a bound is an ACTUAL bound
    /// and an unbounded drain never wedges the app, it only delays when
    /// `completion` fires. `completion` runs exactly once, after stop() (or,
    /// for a transport-capable chat during `forRelaunch`, the detach above)
    /// has actually torn the proxy down -- ChatRegistry.stopAllForQuit uses
    /// it to know when every chat is done so app termination can proceed
    /// (NSApp.reply(toApplicationShouldTerminate:)). Gates on `busy` alone
    /// (not `isRunning` too): every path that sets busy=true already
    /// requires a live process (send()'s process?.isRunning guard,
    /// advanceQueue()), so busy is sufficient, and gating on it alone keeps
    /// this testable without spawning a real subprocess.
    ///
    /// `forRelaunch` (Mission m-60289f3a, task 768.9) is the one difference
    /// from an ordinary quit: it is threaded in only by
    /// `AppUpdateWatch.relaunch()` (via `ChatRegistry.stopAllForQuit`), never
    /// by the plain Cmd-Q path (`Snapshot.swift`'s `applicationShouldTerminate`
    /// calls `stopAllForQuit` with the default `false`) -- a deliberate,
    /// evidence-scoped choice: the design doc's own "three real app-death
    /// paths" list names `recoverFromFreeze`, this relaunch path, and a crash
    /// as the paths a forced RESTART expects to reconnect from; an ordinary,
    /// user-chosen Quit has no relaunching instance waiting to adopt
    /// anything, so it keeps ending every chat outright, exactly as before.
    /// It changes ONLY which teardown call each busy/idle branch below makes
    /// (detach-if-eligible-else-stop vs. always-stop); the busy-wait policy,
    /// bounded timer, and completion plumbing are untouched.
    func pauseForQuit(
        policy: ChatLifecyclePrefs.PauseOnQuit = ChatLifecyclePrefs.pauseOnQuit,
        boundSeconds: TimeInterval = ChatLifecyclePrefs.boundedWaitSeconds,
        forRelaunch: Bool = false,
        completion: @escaping () -> Void
    ) {
        persistUnsentForQuit()
        guard busy, policy != .never else {
            teardownForQuit(forRelaunch: forRelaunch)
            completion()
            return
        }
        busyClearedForQuit = { [weak self] in
            self?.finishPauseForQuit(forRelaunch: forRelaunch, completion: completion)
        }
        if policy == .bounded {
            let item = DispatchWorkItem { [weak self] in
                self?.finishPauseForQuit(forRelaunch: forRelaunch, completion: completion)
            }
            quitBoundedTimer = item
            DispatchQueue.main.asyncAfter(deadline: .now() + max(0, boundSeconds), execute: item)
        }
        // .drain: no timer -- waits for the busy-cleared edge alone, however
        // long that takes; `commandem kill` / the user's own Stop still
        // reaches stop() through the normal paths and clears busy too.
    }

    /// Ends a quit-pause NOW (a second Relaunch press): the same idempotent
    /// finish the busy-cleared edge and the bounded timer use. `forRelaunch`
    /// travels with the closure captured in `pauseForQuit` above, so a
    /// forced second press still detaches rather than stops a
    /// transport-capable chat.
    func forceFinishPauseForQuit() { busyClearedForQuit?() }

    /// The one call site for "this chat's quit-pause is actually ending now":
    /// detach a transport-capable chat during a relaunch, else the ordinary
    /// full stop. `forRelaunch: false` makes this identical to calling
    /// `stop()` directly -- the behavior every existing caller/test had
    /// before this task.
    private func teardownForQuit(forRelaunch: Bool) {
        if forRelaunch, detachForRelaunchIfTransportCapable() { return }
        stop(preserveRelaunchSnapshot: true)
    }

    private func finishPauseForQuit(forRelaunch: Bool = false, completion: @escaping () -> Void) {
        // Idempotent: whichever of (the busy-cleared edge, the bounded
        // timer) fires first wins; the other is a no-op against a nil slot.
        guard busyClearedForQuit != nil else { return }
        busyClearedForQuit = nil
        quitBoundedTimer?.cancel()
        quitBoundedTimer = nil
        // The turn may have produced a NEW pendingResend/heldSends entry
        // between the initial persistUnsentForQuit() call and now (e.g. a
        // limit hit mid-wait) -- capture the final state, not the stale one.
        persistUnsentForQuit()
        teardownForQuit(forRelaunch: forRelaunch)
        completion()
    }

    // One turn just completed; the proxy releases the next held turn
    // (it serializes 1/completion). Mirror that locally: the oldest
    // still-queued message is now the active turn.
    // MARK: - Quota hold

    private static func limitResumeAccount(_ value: String) -> String {
        LiveChatSessionIdentity.canonicalAccount(value)
    }

    /// The first guard that keeps a limit hit from staging an automatic resume,
    /// or nil when every guard passes. One definition serves the decision and
    /// its log line, so the logged reason is the real one.
    private func limitResumeStageSkipReason(now: Date) -> String? {
        guard let args = lastStartArgs else { return "no-start-args" }
        if args.commandemPath == nil { return "no-commandem-path" }
        if isMentionTurn { return "mention-turn" }
        if transportDir != nil { return "transport-dir" }
        if args.privacyMode.usesEphemeralRetention { return "ephemeral-privacy" }
        if KillSentinel.active { return "kill-sentinel" }
        if capabilityProvider != args.agent { return "capability-provider-mismatch" }
        if limitResumeObservedAccount != Self.limitResumeAccount(args.account) { return "account-unobserved" }
        if limitResumeSpec != nil { return "episode-already-staged" }
        if !heldSends.isEmpty { return "held-sends" }
        if pendingResend != nil { return "pending-resend" }
        if !["claude", "codex"].contains(args.agent) { return "agent-unsupported" }
        if sessionID?.isEmpty ?? true { return "no-session" }
        guard let reset = quotaHold?.resetsAt else { return "no-reset-time" }
        if reset <= now { return "reset-in-past" }
        if registryProject.isEmpty || registryPreferenceKey.isEmpty { return "unregistered-tab" }
        if !ChatLimitResumePrefs.enabled(for: registryPreferenceKey) { return "tab-opted-out" }
        if ProcessInfo.processInfo.environment["COMMANDEM_AGENT_RUN"] == "1" { return "agent-run" }
        if ProcessInfo.processInfo.environment["COMMANDEM_PLUGIN"] == "1" { return "plugin" }
        return nil
    }

    private func stageLimitResumeIfEligible(now: Date) {
        guard let args = lastStartArgs, args.commandemPath != nil else {
            ChatTrace.note("LIMIT-RESUME stage-skip reason=\(limitResumeStageSkipReason(now: now) ?? "unknown") \(traceProject)")
            return
        }
        // Automatic retries of real interrupted turns are no longer authorized
        // by a clock alone, even if this episode is opted out or unreadable.
        limitResumeControlsAutomaticReset = true
        if let reason = limitResumeStageSkipReason(now: now) {
            ChatTrace.note("LIMIT-RESUME stage-skip reason=\(reason) \(traceProject)")
            return
        }
        guard let session = sessionID, let reset = quotaHold?.resetsAt else { return } // proven by the guards above
        let formatter = ISO8601DateFormatter() // Unix-second provider resets; stable Go round trip.
        // Foundation can round the final fraction of a millisecond into the next second.
        let rejectedAt = Date(timeIntervalSince1970: now.timeIntervalSince1970.rounded(.down))
        let spec = ChatLimitResumeSpec(project: registryProject, preferenceKey: registryPreferenceKey,
            binding: .init(episode: UUID().uuidString.lowercased(), ownerAddress: announceAddress,
                sessionID: session, agent: args.agent, account: Self.limitResumeAccount(args.account),
                rejectedAt: formatter.string(from: rejectedAt), resetAt: formatter.string(from: reset)))
        var client = ChatLimitResumeClient.live(commandemPath: args.commandemPath)
#if DEBUG
        if let injected = limitResumeClientForTesting { client = injected }
#endif
        let controller = ChatLimitResumeController(client: client) { [weak self] spec, _ in
            self?.restartForLimitResume(spec) ?? false
        }
        limitResumeController = controller
        limitResumeSpec = spec
        limitResumeDisclosureHoldStartedAt = quotaHold?.startedAt
        resumeContinuationPending = false
        autoContinueQuotaResumeItem?.cancel(); autoContinueQuotaResumeItem = nil
        autoContinueQuotaResetAt = nil
        idleNudgeItem?.cancel(); idleNudgeItem = nil
        let lastAssistant = ContinuationPrompt.lastAssistantText(messages)
        Task { [weak self] in
            await controller.stage(spec, now: now, lastAssistant: lastAssistant)
            ChatTrace.note("LIMIT-RESUME staged=\(controller.pending != nil) \(self?.traceProject ?? "")")
            guard let self, self.limitResumeSpec == spec else { return }
            if controller.pending == nil {
                self.limitResumeSpec = nil
                if self.quotaHold == nil, let issue = controller.cancellationIssue { self.notice = issue }
            }
        }
    }

    var limitResumeHoldDetail: String? {
        guard let startedAt = limitResumeDisclosureHoldStartedAt,
              quotaHold?.startedAt == startedAt else { return nil }
        return limitResumeController?.cancellationIssue ?? limitResumeController?.schedulingIssue
    }

    func cancelLimitResume(disableForTab: Bool = false, source: ChatLimitResumeCancelSource = .manualStop) {
        if limitResumeSpec != nil { ChatTrace.note("LIMIT-RESUME cancel source=\(source) \(traceProject)") }
        if disableForTab, !registryPreferenceKey.isEmpty {
            ChatLimitResumePrefs.setEnabled(false, for: registryPreferenceKey)
        }
        let cancellationSource = disableForTab ? ChatLimitResumeCancelSource.optOut : source
        if restoredQuotaBinding != nil {
            retireRestoredQuota()
            quotaHold = nil
            limitResumeControlsAutomaticReset = false
        }
        if let lookup = limitResumeLookup, lookup.cancelSource == nil {
            lookup.cancelSource = cancellationSource
        }
        limitResumeLookup = nil
        dispatchHeldOnLimitResume = false
        heldResumeDeliveryGeneration = nil
        restoredLimitResumeSpec = nil
        limitResumeSpec = nil // synchronous barrier before any queued callback can restart
        limitResumeDisclosureHoldStartedAt = nil
        guard let controller = limitResumeController else { return }
        let hadPendingCancellation = controller.pending != nil
        controller.prepareCancellation(source: cancellationSource)
        Task { [weak self] in
            await controller.cancel(source: cancellationSource)
            if hadPendingCancellation, let issue = controller.cancellationIssue { self?.notice = issue }
        }
    }

    func matchesLimitResume(binding: ChatLimitResumeSpec.Binding, id: String) -> Bool {
        let parked = restoredQuotaBinding
        guard let spec = limitResumeSpec, spec.binding == binding,
              ChatLimitResumeID.forEpisode(binding.episode) == id,
              registryProject == spec.project, registryPreferenceKey == spec.preferenceKey,
              (announceAddress == binding.ownerAddress || restoredLimitResumeSpec == spec),
              (parked?.session == binding.sessionID || sessionID == binding.sessionID
                || (sessionID == nil && process?.isRunning == true
                && requestedResume == binding.sessionID && namedAnnounceReadyGeneration != generation)),
              let args = lastStartArgs, args.agent == binding.agent,
              Self.limitResumeAccount(args.account) == binding.account,
              !isMentionTurn, transportDir == nil, !incognitoActive,
              !args.privacyMode.usesEphemeralRetention,
              !KillSentinel.active,
              capabilityProvider == nil || capabilityProvider == binding.agent,
              ChatLimitResumePrefs.enabled(for: registryPreferenceKey) else { return false }
        return parked == nil || parked.flatMap { currentRelaunchQuota($0) } != nil
    }

    private func restartForLimitResume(_ spec: ChatLimitResumeSpec) -> Bool {
        let id = ChatLimitResumeID.forEpisode(spec.binding.episode)
        guard matchesLimitResume(binding: spec.binding, id: id), let args = lastStartArgs,
              pendingResend == nil, pendingConfirm == nil,
              pendingPlan == nil, process == nil else { return false }
        let drainHeld = quotaHold?.sendAtReset == true
#if DEBUG
        if let probe = limitResumeRestartForTesting { return probe(spec) }
#endif
        ChatTrace.note("LIMIT-RESUME restart \(traceProject)")
        holdReleaseItem?.cancel(); holdReleaseItem = nil
        quotaHold = nil
        limitResumeInternalLifecycle = true
        defer { limitResumeInternalLifecycle = false }
        start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
              resume: spec.binding.sessionID, model: args.model, effort: args.effort,
              agent: args.agent, account: args.account, workbench: args.workbench,
              noSeed: args.noSeed, privacyMode: args.privacyMode)
        // A generic relaunch continuation and restored unsent messages must not
        // race the one audited mailbox attempt for this recovery.
        resumeContinuationPending = false
        pendingHeldDispatch = false
        dispatchHeldOnLimitResume = drainHeld
        return process != nil
    }

    func tickLimitResume(now: Date) async {
        guard let controller = limitResumeController, let spec = limitResumeSpec else { return }
        let id = ChatLimitResumeID.forEpisode(spec.binding.episode)
        guard matchesLimitResume(binding: spec.binding, id: id) else { cancelLimitResume(source: .bindingChange); return }
        await controller.tick(now: now)
        guard limitResumeSpec == spec else { return }
        if let parked = restoredQuotaBinding, process == nil,
           currentRelaunchQuota(parked) != nil, controller.pending?.phase == .waitingForProvider {
            // The Go release rechecks usage and publishes the exact named
            // envelope. The mounted-start helper owns spawn after its claim.
            await controller.providerReady(spec: spec, id: id, lastAssistant: nil)
            guard limitResumeSpec == spec else { return }
        }
        if controller.deadlineExpired {
            // Give up visibly: the episode gave up, and so does its hold.
            limitResumeSpec = nil
            retireRestoredQuota()
            limitResumeControlsAutomaticReset = false
            holdReleaseItem?.cancel(); holdReleaseItem = nil
            quotaHold = nil
            notice = "The limit has reset. Send Continue to pick up."
            ChatTrace.note("LIMIT-RESUME deadline-cancel \(traceProject)")
            return
        }
        if controller.pending == nil {
            limitResumeSpec = nil
            if restoredQuotaBinding != nil {
                retireRestoredQuota()
                quotaHold = nil
                limitResumeControlsAutomaticReset = false
            }
            if quotaHold == nil, let issue = controller.cancellationIssue { notice = issue }
            return
        }
        if namedAnnounceReadyGeneration == generation, canAcceptNamedAnnounce {
            await controller.providerReady(spec: spec, id: id, lastAssistant: nil)
        }
    }

    private func armRestartContinuationIfEligible(generation expectedGeneration: Int) {
        if generation == expectedGeneration,
           connected, process?.isRunning == true, autoContinue, autoContinueRemaining > 0,
           limitResumeSpec == nil, !limitResumeControlsAutomaticReset,
           pendingConfirm == nil, pendingPlan == nil, flaggedTurn == nil,
           !KillSentinel.active, !Self.autoContinueQuotaHalt(rateLimit?.severity),
           !busy, heldSends.isEmpty, pendingResend == nil, idleNudgeItem == nil {
            // Eligibility is not elapsed idle time. The ordinary loop owns
            // its real idle window, backstops, budget and eventual send.
            let window = SessionStateSwift.idleWindow(autoContinueDelaySec: autoContinueDelaySec)
            let eligible = SessionStateSwift.state(
                tail: ContinuationPrompt.lastAssistantText(messages) ?? "",
                goal: ContinuationPrompt.goalFrom(messages) ?? "",
                agentSpokeLast: messages.last(where: { $0.role == "user" || $0.role == "assistant" })?.role == "assistant",
                busy: busy, idle: window, window: window) == .idleAfterReply
            let armed = eligible && maybeAutoContinue(turnDidWork: lastTurnDidWork)
            timingLogger?("restart continuation eligible=\(eligible) idle_armed=\(armed) idle_window_sec=\(Int(window))")
        }
    }

    /// Admission is local to this fresh tab and generation. The durable
    /// record keeps its original address and ID for the mailbox claim.
    private func restoreLimitResumeIfReady(armRestartContinuation: Bool) -> Bool {
        guard limitResumeSpec == nil, !ownerSentSinceLaunch, let args = lastStartArgs, let session = confirmedResumeSession,
              session == sessionID, let account = limitResumeObservedAccount,
              account == Self.limitResumeAccount(args.account), capabilityProvider == args.agent,
              ["claude", "codex"].contains(args.agent), !isMentionTurn, transportDir == nil,
              !incognitoActive, !args.privacyMode.usesEphemeralRetention, !KillSentinel.active,
              heldSends.isEmpty, pendingResend == nil, pendingConfirm == nil, pendingPlan == nil,
              ChatLimitResumePrefs.enabled(for: registryPreferenceKey) else { return false }
        let project = registryProject, preferenceKey = registryPreferenceKey
        if limitResumeLookup != nil { return true }
        let epoch = generation
        let lookupTicket = LimitResumeLookup()
        limitResumeLookup = lookupTicket
        var client = ChatLimitResumeClient.live(commandemPath: args.commandemPath)
#if DEBUG
        if let injected = limitResumeClientForTesting { client = injected }
#endif
        Task { [weak self] in
            let intent: ChatLimitResumeIntent?
#if DEBUG
            if let lookup = self?.limitResumeLookupForTesting {
                intent = await lookup()
            } else {
                intent = try? await ChatLimitResumeTransport.lookup(commandemPath: args.commandemPath,
                    project: project, preferenceKey: preferenceKey, agent: args.agent,
                    account: account, sessionID: session)
            }
#else
            intent = try? await ChatLimitResumeTransport.lookup(commandemPath: args.commandemPath,
                project: project, preferenceKey: preferenceKey, agent: args.agent,
                account: account, sessionID: session)
#endif
            let exactIntent = intent.flatMap { intent in
                intent.spec.project == project && intent.spec.preferenceKey == preferenceKey
                    && intent.spec.binding.sessionID == session && intent.spec.binding.agent == args.agent
                    && intent.spec.binding.account == account && intent.id == client.recordID(intent.spec)
                    ? intent : nil
            }
            if let source = lookupTicket.cancelSource, let exactIntent {
                // A manual stop/send or binding change can precede this reply.
                // Cancel its exact old record even after the tab moves on.
                _ = try? await client.perform(.init(action: .cancel, spec: exactIntent.spec,
                    id: exactIntent.id, lastAssistant: nil, cancelSource: source))
                return
            }
            guard let self, self.limitResumeLookup === lookupTicket else { return }
            self.limitResumeLookup = nil
            guard self.generation == epoch, !self.ownerSentSinceLaunch, self.limitResumeSpec == nil, self.namedAnnounceReadyGeneration == epoch,
                  self.registryProject == project, self.registryPreferenceKey == preferenceKey,
                  self.confirmedResumeSession == session, self.sessionID == session,
                  self.limitResumeObservedAccount == account, self.capabilityProvider == args.agent,
                  self.canAcceptNamedAnnounce, self.heldSends.isEmpty, self.pendingResend == nil else { return }
            guard let intent = exactIntent else {
                if armRestartContinuation { self.armRestartContinuationIfEligible(generation: epoch) }
                return
            }
            let controller = ChatLimitResumeController(client: client) { [weak self] _, _ in
                self?.generation == epoch && self?.canAcceptNamedAnnounce == true
            }
            guard controller.restore(intent) else { return }
            self.restoredLimitResumeSpec = intent.spec
            self.limitResumeController = controller
            self.limitResumeSpec = intent.spec
            self.limitResumeControlsAutomaticReset = true
            self.idleNudgeItem?.cancel()
            self.idleNudgeItem = nil
            await self.tickLimitResume(now: Date())
        }
        return true
    }

    func restoredLimitResumeOwner(_ binding: ChatLimitResumeSpec.Binding?, id: String) -> String? {
        guard let binding, let restoredLimitResumeSpec, restoredLimitResumeSpec.binding == binding,
              matchesLimitResume(binding: binding, id: id) else { return nil }
        return binding.ownerAddress
    }

    func mayDeliverLimitResume(binding: ChatLimitResumeSpec.Binding, id: String) async -> Bool {
        guard matchesLimitResume(binding: binding, id: id), let spec = limitResumeSpec,
              let controller = limitResumeController, canAcceptNamedAnnounce,
              capabilityProvider == binding.agent,
              limitResumeObservedAccount == binding.account,
              sessionID == binding.sessionID else { return false }
        let ready = await controller.mayDeliverNamed(spec: spec, id: id, now: Date())
        return ready && matchesLimitResume(binding: binding, id: id) && canAcceptNamedAnnounce
    }

    func limitResumeAttemptClaimed(binding: ChatLimitResumeSpec.Binding, id: String) {
        guard matchesLimitResume(binding: binding, id: id), let spec = limitResumeSpec else { return }
        if restoredQuotaBinding != nil {
            retireRestoredQuota(keepSessionOwnership: true)
            quotaHold = nil
        }
        limitResumeController?.namedAttemptClaimed(spec: spec, id: id)
        if dispatchHeldOnLimitResume && !heldSends.isEmpty { heldResumeDeliveryGeneration = generation }
        dispatchHeldOnLimitResume = false
        restoredLimitResumeSpec = nil
        limitResumeSpec = nil
        limitResumeControlsAutomaticReset = false
    }

    // Enter (or extend) the hold for this provider-limit episode. The FIRST
    // limit response in an episode tears the proxy down: any turns the user
    // had already queued sit in claude's stdin and would otherwise drain one
    // by one into the limit, each returning the same message -- the "~10
    // copies" report. Their bubbles stay queued in the transcript; their text
    // moves to heldSends so release can deliver them in order.
    /// Bounded wait when no source names a reset; the hold then releases and the
    /// next send meets the provider again (re-entering the hold if still limited).
    static let noResetRecheck: TimeInterval = 30 * 60

    /// The chat's own account's future `resets_at` from the usage cache; an
    /// at-limit window wins, else the latest future one.
    private func usageCacheReset(now: Date) -> Date? {
        guard let args = lastStartArgs else { return nil }
        let account = args.account.isEmpty ? "default" : args.account
        let rows = (accountHeadroomSource(args.agent).rows ?? []).filter {
            $0.provider == args.agent && ($0.account ?? "default") == account
        }
        let future: [(row: FleetUsageRow, at: Date)] = rows.compactMap { r in
            guard let raw = r.resets_at, let d = eventTSFormatter.date(from: raw), d > now else { return nil }
            return (r, d)
        }
        let atLimit = future.filter { $0.row.limitState == .at }
        return (atLimit.isEmpty ? future : atLimit).map(\.at).max()
    }

    func enterQuotaHold(kind: ChatCapacityError.Kind, raw: String, midTurn: Bool = false,
                        busyAtHit: Bool? = nil, turnOpen: Bool = false, selfStarted: String? = nil,
                        ownerInterrupt: Bool = false, now: Date = Date()) {
        let mayResume = kind == .limit && midTurn && !incognitoActive
        let reason = raw.split(separator: "\n").first.map(String.init) ?? raw
        // Sources, in order: the provider's rate_limit event, the reset in the text,
        // the account usage cache (Codex words its refusal with no reset: 2026-11-30),
        // then a bounded recheck so a limit hold can never wait forever.
        var reset: Date? = rateLimit?.resetsAt ?? ChatCapacityError.resetDate(in: raw, now: now)
        var source = ResumeSource.provider
        if reset == nil, kind == .limit, lastStartArgs != nil {
            if let cached = usageCacheReset(now: now) { reset = cached; source = .usageCache }
            else { reset = now.addingTimeInterval(Self.noResetRecheck); source = .recheck }
        }
        var farResetNotice: String? = nil
        let hadHold = quotaHold != nil
        if var h = quotaHold {
            h.hits += 1
            if h.resetsAt == nil { h.resetsAt = reset; h.resumeSource = source }
            h.midTurn = h.midTurn || midTurn
            quotaHold = h
        } else {
            // A far-out reset (see farResetThreshold) overrides the standing
            // "Wait, then send" preference to "Queue for me" for THIS episode
            // only -- it never rewrites the persisted preference, so a normal
            // 5-hour hold right after still waits by default.
            let isFarReset = reset.map { $0.timeIntervalSince(now) > Self.farResetThreshold } ?? false
            var created = QuotaHold(kind: kind, reason: reason, resetsAt: reset, resumeSource: source, hits: 1,
                                    startedAt: now,
                                    sendAtReset: ChatLifecyclePrefs.sendAtReset && !isFarReset,
                                    midTurn: midTurn)
            if let args = lastStartArgs {
                created.agent = args.agent
                created.account = args.account.isEmpty ? "default" : args.account
                created.model = args.model
            }
            // Per-model scope: the rate window's own name, else limit text that
            // names a model. Neither means the whole account is held.
            created.family = ChatModelFallback.familyWord(of: rateLimit?.type ?? "")
                ?? ChatCapacityError.modelLimit(raw).flatMap { ChatModelFallback.familyWord(of: $0.model) }
            quotaHold = created
            freezeQueuedIntoHold()
            if isFarReset, let reset {
                farResetNotice = "This limit resets in \(ChatQuotaHoldBanner.relative(reset, now: now)) -- "
                    + "long enough that Commandem won't wait automatically. Choose \"Wait, then send\" "
                    + "above if you want it to wait anyway."
            }
        }
        lastError = nil   // the hold banner is the one surface for this
        notice = farResetNotice
        // Every hold records why it did or did not stage an automatic resume:
        // the 2026-11-28 miss left no line for the branch that skipped it.
        let resetText = quotaHold?.resetsAt.map { ISODateCache.string(from: $0) } ?? "none"
        ChatTrace.note("QUOTA-HOLD enter kind=\(kind) midTurn=\(midTurn) busy=\(busyAtHit ?? (midTurn && selfStarted == nil)) "
            + "turnOpen=\(turnOpen) selfStarted=\(selfStarted ?? "none") ownerInterrupt=\(ownerInterrupt) heldSends=\(heldSends.count) resetsAt=\(resetText) "
            + "mayResume=\(mayResume) \(quotaHoldTraceIdentity) \(traceProject)")
        if mayResume {
            stageLimitResumeIfEligible(now: now)
        } else {
            let why = kind != .limit ? "not-a-limit" : (incognitoActive ? "incognito" : "not-mid-turn")
            ChatTrace.note("LIMIT-RESUME stage-skip reason=\(why) \(traceProject)")
        }
        scheduleHoldRelease()
        if !hadHold { scheduleAutomaticAccountSwitch(midTurn: midTurn) }
    }

    /// Preserve exactly one rejected prompt for the model-switch restart. The
    /// provider refused this turn before execution, so the latest non-queued
    /// user message is the authoritative retry payload.
    @discardableResult
    func prepareModelCapacityRetry() -> Bool {
        guard let message = messages.last(where: { $0.role == "user" && !$0.queued }),
              !message.text.isEmpty else { return false }
        lastError = nil
        pendingResend = ChatAutomaticReason.payloadBody(message.text, known: message.automaticReason)
        pendingResendAuthorship = message.authorship.resent // the app resends it, on the owner's Retry
        pendingResendAutomaticReason = message.automaticReason
        pendingResendRoadmapRef = nil
        return true
    }

    // MARK: Per-model limit
    //
    // Trigger (owner 2026-11-16): "You've reached your Fable limit. Switch to
    // another model ..." produced no recovery. Mechanism: the wording was not
    // classified (ChatCapacityError.modelLimit), so it fell through to a plain
    // red error. A per-model limit leaves the account usable, so the answer is
    // another model, not a quota hold.

    struct ModelLimitState: Equatable {
        var model: String          // as the provider named it, e.g. "Fable"
        var detail: String         // the provider's own sentence
        var current: String        // the model id the chat was on
        var primary: String?       // next model down the ladder
        var others: [String]       // every other manual choice
        var autoFailed: Bool       // an automatic fallback already ran this turn
        var named = false          // an unclassified error that merely names a catalogue model (manual only)
        var account = "default"   // labels follow the chat's account
        var requested: String?     // a selector the provider does not recognize (never resent)
        var availableOnAccount: String? = nil
        var closestModel: String? = nil
        /// Raised when the tab's account changed and the selected model is not
        /// on the new account: no message is held, so the fix-it applies the
        /// model directly instead of resending.
        var preflight = false

        @MainActor func bannerTitle(agent: String) -> String {
            if requested != nil {
                if let otherAccount = availableOnAccount, !otherAccount.isEmpty, otherAccount != account {
                    return "\(model) is on your \(otherAccount) account; this chat uses \(account) · Switch account"
                }
                let target = closestModel ?? others.first ?? "default"
                let targetLabel = CommandemChat.modelNoticeName(target, agent: agent, account: account)
                return "\(model) is no longer offered · Switch to \(targetLabel)"
            }
            return named ? "\(model) could not answer" : "\(model) limit reached"
        }

        @MainActor func primaryActionTitle(agent: String) -> String {
            if requested != nil {
                if let otherAccount = availableOnAccount, !otherAccount.isEmpty, otherAccount != account {
                    return "Switch account"
                }
                let target = closestModel ?? others.first ?? "default"
                let targetLabel = CommandemChat.modelNoticeName(target, agent: agent, account: account)
                return "Switch to \(targetLabel)"
            }
            return "Review"
        }
    }
    /// Set when the turn ended on a per-model limit that needs the owner.
    var modelLimit: ModelLimitState?

    struct AccountFallbackApplied: Equatable {
        let id = UUID()
        let account: String
    }
    var accountFallbackApplied: AccountFallbackApplied?
    @ObservationIgnored private var interruptedSendOnStop: (id: UUID, turn: SentTurn)?

    func offerAccountSwitchForUnavailableModel(_ requestedModel: String, availableOn otherAccount: String,
                                               currentAccount: String, agent: String) {
        let acct = currentAccount.isEmpty ? "default" : currentAccount
        guard !otherAccount.isEmpty, otherAccount != acct else { return }
        let labels = modelLabelSource(agent, otherAccount)
        let displayModel = labels[requestedModel]
            ?? ChatProviderModels.discoveredCatalog(for: agent)?.labels(for: otherAccount)[requestedModel]
            ?? ChatProviderModels.humanizeModelSlug(requestedModel)
        let detail = "\(displayModel) is on your \(otherAccount) account; this chat uses \(acct)."
        modelLimit = ModelLimitState(
            model: displayModel, detail: detail, current: requestedModel,
            primary: nil, others: [], autoFailed: false, named: true,
            account: acct, requested: requestedModel, availableOnAccount: otherAccount, closestModel: nil)
        lastError = detail
    }

    /// Refreshes one account's model catalog (forced, so a stale list is never
    /// kept). Injectable so tests never touch a provider.
    @ObservationIgnored var accountCatalogRefresher: @MainActor (_ agent: String, _ account: String, _ commandemPath: String?) async -> Void = { agent, account, path in
        await ChatProviderModels.refreshCatalogue(agent: agent, account: account,
                                                  commandemPath: path, force: true)
        ProviderModelCatalogRevision.shared.publish()
    }

    /// The tab's account changed. Refresh that account's catalog now, drop any
    /// banner raised for the previous account, and when the selected model is
    /// not offered on the new account raise the fix-it offering the closest
    /// model there. Nothing is switched silently. Returns true when the
    /// fix-it was raised.
    @discardableResult
    func reconcileModelAfterAccountSwitch(agent: String, model: String, account: String,
                                          commandemPath: String?) async -> Bool {
        let acct = account.isEmpty ? "default" : account
        await accountCatalogRefresher(agent, acct, commandemPath)
        if let stale = modelLimit, stale.account != acct {
            modelLimit = nil
            if lastError == stale.detail { lastError = nil }
        }
        guard ChatProviderModels.accountOffers(model, agent: agent, account: acct) == false else {
            if let current = modelLimit, current.preflight, current.requested == model { modelLimit = nil }
            return false
        }
        let labels = modelLabelSource(agent, acct)
        let want = model.lowercased()
        let catalogue = modelLadderSource(agent, model, acct)
            .filter { $0 != "default" && $0.lowercased() != want }
        let closest = ChatModelFallback.closestModel(for: model, in: catalogue, labels: labels)
        let otherLabel = ChatProviderModels.knownAccounts(for: agent).lazy
            .compactMap { self.modelLabelSource(agent, $0)[model] }.first
        let display = labels[model] ?? otherLabel ?? ChatProviderModels.humanizeModelSlug(model)
        let detail = "\(display) isn't offered on your \(acct) account."
        modelLimit = ModelLimitState(
            model: display, detail: detail, current: model, primary: nil,
            others: catalogue, autoFailed: false, named: true, account: acct,
            requested: model, availableOnAccount: nil, closestModel: closest, preflight: true)
        lastError = detail
        return true
    }

    // MARK: Usage-limit account switch
    //
    // Trigger (owner 2026-11-21): an account-wide usage limit offered only
    // "Open Usage" while another account of the provider had room. The switch
    // reuses the model-limit account path: the pane follows `accountFallbackApplied`
    // (commits the per-tab account), and the model list is refreshed and the
    // model reconciled after the restart. See docs/design-switch-on-limit.md.

    struct AccountHeadroomInputs {
        var rows: [FleetUsageRow]?
        var accounts: [String]
        /// Groups of this provider's accounts signed in as one account.
        var sameSignIn: [[String]] = []
    }
    /// Rows and known accounts for a provider. Injectable so tests never read usage.
    @ObservationIgnored var accountHeadroomSource: @MainActor (_ agent: String) -> AccountHeadroomInputs = { agent in
        AccountHeadroomInputs(rows: AccountUsageStore.shared.rows,
                              accounts: AgentAccountProfiles.accounts(for: agent).map(\.name),
                              sameSignIn: AccountUsageStore.shared.snapshot?.sameAccount
                                  .filter { $0.provider == agent }.map(\.accounts) ?? [])
    }
    @ObservationIgnored var accountSwitchExclusion: (_ provider: String, _ account: String) -> Bool = {
        AccountSwitchExclusion.isExcluded(provider: $0, account: $1)
    }
    /// The pane reports whether the composer holds an unsent draft. A draft
    /// blocks the automatic switch (the notice still offers it).
    @ObservationIgnored var composerHasDraft = false
    struct AccountSwitchEpisode: Equatable {
        var agent = ""
        var left: Set<String> = []
        var automaticSwitches = 0
    }
    /// Accounts left and automatic switches made since the last completed turn.
    @ObservationIgnored private(set) var accountSwitchEpisode = AccountSwitchEpisode()
    static let maxAutomaticAccountSwitches = 3
    @ObservationIgnored private var accountSwitchTask: Task<Void, Never>?
    @ObservationIgnored private var accountReconciledBySwitch: String?

    /// The pane's account-change handler asks this so a switch the chat already
    /// reconciled does not refresh the same catalog twice.
    func takeAccountReconcile(for account: String) -> Bool {
        guard accountReconciledBySwitch == (account.isEmpty ? "default" : account) else { return false }
        accountReconciledBySwitch = nil
        return true
    }

    func accountSwitchOffer(now: Date = Date()) -> AccountSwitchOffer? {
        guard let hold = quotaHold, let args = lastStartArgs else { return nil }
        let agent = hold.agent.isEmpty ? args.agent : hold.agent
        let account = hold.agent.isEmpty ? args.account : hold.account
        let inputs = accountHeadroomSource(agent)
        let left = accountSwitchEpisode.agent == agent ? accountSwitchEpisode.left : []
        return ChatQuotaHoldNotice.offer(hold: hold, agent: agent, account: account, rows: inputs.rows,
                                         accounts: inputs.accounts, left: left,
                                         isExcluded: accountSwitchExclusion,
                                         sameSignIn: inputs.sameSignIn, now: now)
    }

    /// A new account-wide usage hold began. Switches only when the setting is
    /// on, a message was interrupted or held, the composer is empty and an
    /// eligible account exists; then re-checks all of it after a short pause so
    /// an owner edit lands first. Every refusal leaves the notice as the answer.
    private func scheduleAutomaticAccountSwitch(midTurn: Bool) {
        guard ChatLifecyclePrefs.autoSwitchAccountOnLimit, !KillSentinel.active, !composerHasDraft,
              let hold = quotaHold, hold.kind == .limit, hold.family == nil,
              let args = lastStartArgs, AgentAccountProfiles.supports(args.agent),
              accountSwitchEpisode.automaticSwitches < Self.maxAutomaticAccountSwitches,
              accountSwitchOffer() != nil else { return }
        let interrupted: (id: UUID, text: String)? = midTurn
            ? messages.last(where: { $0.role == "user" && !$0.queued && !$0.historical }).map { ($0.id, $0.text) }
            : nil
        guard interrupted != nil || !heldSends.isEmpty else { return }
        let started = hold.startedAt
        let gen = generation
        accountSwitchTask?.cancel()
        accountSwitchTask = Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: 300_000_000)
            guard let self, !Task.isCancelled, self.generation == gen,
                  self.quotaHold?.startedAt == started, !self.composerHasDraft, !KillSentinel.active,
                  ChatLifecyclePrefs.autoSwitchAccountOnLimit,
                  self.accountSwitchEpisode.automaticSwitches < Self.maxAutomaticAccountSwitches,
                  let offer = self.accountSwitchOffer() else { return }
            if let interrupted {
                guard let message = self.messages.last(where: { $0.id == interrupted.id }),
                      message.text == interrupted.text else { return }
            }
            _ = self.performUsageLimitAccountSwitch(to: offer.account, reportsUsage: offer.reportsUsage,
                                                    automatic: true, interruptedID: interrupted?.id)
        }
    }

    /// One tap from the notice.
    @discardableResult
    func switchAccountAfterUsageLimit(to targetAccount: String, reportsUsage: Bool) -> Bool {
        performUsageLimitAccountSwitch(to: targetAccount, reportsUsage: reportsUsage,
                                       automatic: false, interruptedID: nil)
    }

    private func performUsageLimitAccountSwitch(to target: String, reportsUsage: Bool, automatic: Bool,
                                                interruptedID: UUID?) -> Bool {
        commitLive()
        guard let args = lastStartArgs, let hold = quotaHold else { return false }
        let current = args.account.isEmpty ? "default" : args.account
        guard !target.isEmpty, target != current else { return false }
        accountSwitchTask?.cancel()
        accountSwitchTask = nil
        let until = ChatUsageLimitPresentation.statedReset(hold) ?? ChatUsageLimitPresentation.absoluteResetHint(in: hold.reason)
        let old = AccountLimitSwitchNotice.limitedAccount(
            reason: hold.reason, tabAccount: hold.agent.isEmpty ? current : hold.account)
        if accountSwitchEpisode.agent != args.agent { accountSwitchEpisode = .init(agent: args.agent) }
        accountSwitchEpisode.left.insert(current)
        accountSwitchEpisode.left.insert(old)
        if automatic { accountSwitchEpisode.automaticSwitches += 1 }
        // The turn the limit cut off is resent once; queued messages ride the
        // held-send path below, exactly as a "Fail over to agent" does.
        let resendID = interruptedID
            ?? (hold.midTurn ? messages.last(where: { $0.role == "user" && !$0.queued && !$0.historical })?.id : nil)
        if let resendID, let index = messages.lastIndex(where: { $0.id == resendID }),
           !messages[index].text.isEmpty {
            let message = messages.remove(at: index)
            let sent = sentTurns[message.id]
            carryTurnEvidenceForRetry(from: message.id)
            pendingResend = sent?.text ?? ChatAutomaticReason.payloadBody(message.text, known: message.automaticReason)
            pendingResendAuthorship = message.authorship.resent
            pendingResendAutomaticReason = message.automaticReason
            pendingResendRoadmapRef = sent?.roadmapRef
            pendingImages = sent?.images ?? []
            pendingTierWire = sent?.wire
        }
        messages.append(ChatMessage(role: "system", text: AccountLimitSwitchNotice.line(
            account: target, reportsUsage: reportsUsage, old: old, until: until)))
        prepareHeldDispatchAfterSwitch()
        lastError = nil
        accountFallbackApplied = AccountFallbackApplied(account: target)
        accountReconciledBySwitch = target
        if process != nil { stop() }
        let restartGeneration = self.generation
        let sid = sessionID
        modelLimitRestartTask?.cancel()
        modelLimitRestartTask = Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: 300_000_000)
            guard let self, !Task.isCancelled, self.generation == restartGeneration else { return }
            self.start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
                       resume: sid, model: args.model, effort: args.effort,
                       agent: args.agent, account: target,
                       workbench: args.workbench, noSeed: args.noSeed,
                       privacyMode: args.privacyMode, expectedGeneration: restartGeneration)
            // After start(), which clears the model banner; the new account's
            // list is refreshed and the selected model reconciled against it.
            await self.reconcileModelAfterAccountSwitch(agent: args.agent, model: args.model, account: target,
                                                        commandemPath: args.commandemPath)
        }
        return true
    }

    /// Applies `chat switch-account`: restart on the target account, resuming
    /// the same session, and record the account as this tab's own so the pane
    /// and a later relaunch keep it. Refused (and said) while a turn runs
    /// unless forced, when already on it, or when the chat is not running.
    func handleAccountSwitchRequest(account target: String, reason: String, force: Bool) {
        let args = lastStartArgs
        let current = (args?.account.isEmpty ?? true) ? "default" : args!.account
        let decision = ChatAccountSwitchRequest.decide(running: args != nil && process != nil, busy: busy,
                                                       force: force, current: current, target: target)
        ChatTrace.note("ACCOUNT-SWITCH-REQUEST \(decision) from=\(current) to=\(target) force=\(force) reason=\(reason)")
        guard decision == .switchAccount, let args else {
            messages.append(ChatMessage(role: "system", text: ChatAccountSwitchRequest.refusal(
                target: target, reason: reason, decision: decision)))
            return
        }
        commitLive()
        let sid = sessionID
        let key = registryPreferenceKey.isEmpty ? args.project : registryPreferenceKey
        ProfileDefaultAccountSwitch.commitExplicitAccount(target, agent: args.agent, project: args.project,
                                                          preferenceKey: key)
        accountFallbackApplied = AccountFallbackApplied(account: target)
        accountReconciledBySwitch = target
        stop()
        let restartGeneration = generation
        modelLimitRestartTask?.cancel()
        modelLimitRestartTask = Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: 300_000_000) // let the stopped process flush its session file
            guard let self, !Task.isCancelled, self.generation == restartGeneration else { return }
            self.start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
                       resume: sid, model: args.model, effort: args.effort,
                       agent: args.agent, account: target,
                       workbench: args.workbench, noSeed: args.noSeed,
                       privacyMode: args.privacyMode, expectedGeneration: restartGeneration)
            if args.agent == "codex", sid?.isEmpty == false {
                // The proxy can still choose a digest or refuse to copy the
                // thread. Its carry notice reports the actual policy outcome.
                let detail = reason.isEmpty ? "" : " (reason: \(reason))"
                self.messages.append(ChatMessage(role: "system",
                    text: "Requested an account switch from \(current) to \(target)\(detail)."))
            } else {
                self.messages.append(ChatMessage(role: "system", text: ChatAccountSwitchRequest.disclosure(
                    from: current, to: target, reason: reason, resumed: !(sid ?? "").isEmpty)))
            }
            await self.reconcileModelAfterAccountSwitch(agent: args.agent, model: args.model, account: target,
                                                        commandemPath: args.commandemPath)
        }
    }

    @discardableResult
    func switchAccountAfterModelLimit(to targetAccount: String) -> Bool {
        commitLive()
        guard let args = lastStartArgs else { return false }
        let currentAccount = args.account.isEmpty ? "default" : args.account
        guard !targetAccount.isEmpty, targetAccount != currentAccount else { return false }
        let refusedIndex = modelLimitRefusedID.flatMap { id in messages.lastIndex(where: { $0.id == id }) }
            ?? messages.lastIndex(where: { $0.role == "user" && ($0.notSent || !$0.queued) })
        modelLimitRefusedID = nil
        if let index = refusedIndex, !messages[index].text.isEmpty {
            let message = messages[index]
            let sent = sentTurns[message.id] ?? (modelLimitSent?.id == message.id ? modelLimitSent?.turn : nil)
            var position = 0
            messages.removeAll { row in
                defer { position += 1 }
                return row.id == message.id
                    || (position > index && row.role == "assistant" && ChatCapacityError.modelLimit(row.text) != nil)
            }
            carryTurnEvidenceForRetry(from: message.id)
            pendingResend = sent?.text ?? ChatAutomaticReason.payloadBody(message.text, known: message.automaticReason)
            pendingResendAuthorship = message.authorship.resent
            pendingResendAutomaticReason = message.automaticReason
            pendingResendRoadmapRef = sent?.roadmapRef
            pendingImages = sent?.images ?? []
            pendingTierWire = sent?.wire
        }
        modelLimit = nil
        lastError = nil
        unrecognizedModels.removeAll()
        modelFallbackUsedThisTurn = false
        accountFallbackApplied = AccountFallbackApplied(account: targetAccount)
        if process != nil { stop() }
        interruptedSendOnStop = nil
        let restartGeneration = self.generation
        let sid = sessionID
        modelLimitRestartTask?.cancel()
        modelLimitRestartTask = Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: 300_000_000)
            guard let self, !Task.isCancelled, self.generation == restartGeneration else { return }
            self.start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
                       resume: sid, model: args.model, effort: args.effort,
                       agent: args.agent, account: targetAccount,
                       workbench: args.workbench, noSeed: args.noSeed,
                       privacyMode: args.privacyMode, expectedGeneration: restartGeneration)
        }
        return true
    }

    @discardableResult
    func sendUnsentMessage(_ id: UUID? = nil) -> Bool {
        commitLive()
        let index = id.flatMap { target in messages.lastIndex(where: { $0.id == target && $0.role == "user" }) }
            ?? messages.lastIndex(where: { $0.role == "user" && $0.notSent })
        guard let index, !messages[index].text.isEmpty else { return false }
        if let args = lastStartArgs, !pendingModelSwitch, unrecognizedModels.contains(args.model) {
            return false
        }
        let message = messages.remove(at: index)
        if modelLimitRefusedID == message.id { modelLimitRefusedID = nil }
        let sent = sentTurns[message.id] ?? (modelLimitSent?.id == message.id ? modelLimitSent?.turn : nil)
        let text = sent?.text ?? ChatAutomaticReason.payloadBody(message.text, known: message.automaticReason)
        let imgs = sent?.images ?? []
        let wire = sent?.wire
        let ref = sent?.roadmapRef
        let authorship = message.authorship.resent
        let reason = message.automaticReason
        carryTurnEvidenceForRetry(from: message.id)
        modelLimit = nil
        lastError = nil
        if pendingModelSwitch, let args = lastStartArgs {
            pendingResend = text
            pendingResendAuthorship = authorship
            pendingResendAutomaticReason = reason
            pendingResendRoadmapRef = ref
            pendingImages = imgs
            pendingTierWire = wire
            if process != nil { stop() }
            interruptedSendOnStop = nil
            let restartGeneration = self.generation
            let sid = sessionID
            modelLimitRestartTask?.cancel()
            modelLimitRestartTask = Task { @MainActor [weak self] in
                try? await Task.sleep(nanoseconds: 300_000_000)
                guard let self, !Task.isCancelled, self.generation == restartGeneration else { return }
                self.start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
                           resume: sid, model: args.model, effort: args.effort,
                           agent: args.agent, account: args.account,
                           workbench: args.workbench, noSeed: args.noSeed,
                           privacyMode: args.privacyMode, expectedGeneration: restartGeneration)
            }
            return true
        }
        send(text, images: imgs, wire: wire, roadmapRef: ref, force: true,
             authorship: authorship, automaticReason: reason)
        return true
    }

    /// The pane adopts this as its selected model. The chat has already
    /// restarted itself on `model`; the pane must not restart a second time.
    struct ModelFallbackApplied: Equatable {
        let id = UUID()
        let model: String
        /// The agent and tab the fallback ran for. A pane adopts the model only
        /// for the same agent and tab, so a switch between tabs can never carry
        /// one agent's fallback into another's picker.
        var agent: String? = nil
        var key: String? = nil
    }
    var modelFallbackApplied: ModelFallbackApplied?

    /// Visible models for the ladder: the catalogue the model menu shows
    /// (owner-hidden models already removed). Injectable for tests.
    @ObservationIgnored var modelLadderSource: @MainActor (_ agent: String, _ selected: String, _ account: String) -> [String] = {
        ChatProviderModels.models(for: $0, selected: $1, account: $2)
    }
    /// One automatic fallback per turn, never a loop. Cleared by a completed
    /// turn, a new owner message, or the owner's own retry.
    @ObservationIgnored private var modelFallbackUsedThisTurn = false
    @ObservationIgnored private var modelLimitRestartTask: Task<Void, Never>?
    /// Selectors a provider told us this chat's account does not have. Never
    /// offered and never resent for this chat.
    @ObservationIgnored private(set) var unrecognizedModels: Set<String> = []
    /// id to display label for the provider's catalogue. Injectable for tests.
    @ObservationIgnored var modelLabelSource: @MainActor (_ agent: String, _ account: String) -> [String: String] = { agent, account in
        ChatProviderModels.discoveredCatalog(for: agent)?.labels(for: account)
            ?? (agent == "claude" ? ClaudeModelCatalog.labels(account: account) : [:])
    }

    /// The provider rejected the selector and listed what it offers: map the
    /// listed labels back to catalogue ids and offer those, manual only.
    private func invalidModelSelectionState(raw: String) -> ModelLimitState? {
        guard let args = lastStartArgs,
              let invalid = ChatCapacityError.invalidModelSelection(raw) else { return nil }
        let account = args.account.isEmpty ? "default" : args.account
        let catalogue = modelLadderSource(args.agent, args.model, account).filter { $0 != "default" }
        let labels = modelLabelSource(args.agent, account)
        let bad = invalid.requested ?? args.model
        unrecognizedModels.insert(bad)
        var choices: [String] = []
        for listed in invalid.available {
            let want = listed.lowercased()
            if let id = catalogue.first(where: { $0.lowercased() == want || labels[$0]?.lowercased() == want }),
               !unrecognizedModels.contains(id), !choices.contains(id) { choices.append(id) }
        }
        let otherAccount = ChatProviderModels.accountOffering(
            model: bad, agent: args.agent, excludingAccount: account)
        let otherLabel = otherAccount.flatMap { acct in
            modelLabelSource(args.agent, acct)[bad]
                ?? ChatProviderModels.discoveredCatalog(for: args.agent)?.labels(for: acct)[bad]
        }
        let displayModel = labels[bad] ?? otherLabel ?? ChatProviderModels.humanizeModelSlug(bad)
        let candidatePool = choices.isEmpty
            ? catalogue.filter { $0 != bad && !unrecognizedModels.contains($0) }
            : choices
        let closest = ChatModelFallback.closestModel(for: bad, in: candidatePool, labels: labels)
        return ModelLimitState(model: displayModel, detail: ChatCapacityError.sanitized(raw),
                               current: args.model, primary: nil, others: choices, autoFailed: false,
                               named: true, account: account, requested: bad,
                               availableOnAccount: otherAccount, closestModel: closest)
    }

    /// What the effective quota rule says for this project: its action and the
    /// `model:` links of its fallback chain, in order. `account:` and `agent:`
    /// links are the rule's business and are never read here. Nil when the
    /// rule could not be read (the default order applies).
    struct ModelLimitRule: Equatable {
        var action: String
        var models: [String]
    }
    /// Reads `commandem limits <project> --json` off the main path. Injectable.
    @ObservationIgnored var modelLimitRuleSource: @MainActor (_ commandemPath: String?, _ project: String) async -> ModelLimitRule? = { path, project in
        struct Envelope: Decodable {
            struct Rule: Decodable { let on_exhausted: String?; let failover: [String]? }
            let rule: Rule
        }
        let result = await CommandemExec.capture(commandemPath: path, ["limits", project, "--json"])
        guard result.ok, let data = result.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(Envelope.self, from: data) else { return nil }
        let models = (env.rule.failover ?? []).compactMap { link -> String? in
            guard link.hasPrefix("model:") else { return nil }
            let name = String(link.dropFirst("model:".count)).trimmingCharacters(in: .whitespaces)
            return name.isEmpty ? nil : name
        }
        return ModelLimitRule(action: env.rule.on_exhausted ?? "stop", models: models)
    }
    @ObservationIgnored private var modelLimitDecision: Task<Void, Never>?
    /// What the fallback needs from the refused turn, kept with the limit event
    /// so a resend never depends on the 16-turn `sentTurns` ring.
    @ObservationIgnored private var modelLimitSent: (id: UUID, turn: SentTurn)?
    /// The bubble the limit refused, fixed before stop() clears queued flags.
    @ObservationIgnored private var modelLimitRefusedID: UUID?
#if DEBUG
    func forgetSentTurnsForTesting() { sentTurns.removeAll(); sentTurnOrder.removeAll() }
#endif

    // Gemini and Antigravity per-model refusals are UNCLASSIFIED pending a
    // real captured error: the repo holds only account-level wording ("Individual
    // quota reached", RESOURCE_EXHAUSTED) and an owner-seen product notice about
    // a plan not including a model, which is not a chat error. Their errors reach
    // `namedModelError` below, which offers the manual banner only.

    /// Handle a turn that ended on a per-model limit. True when it was one
    /// (turn-terminal bookkeeping done); false leaves the ordinary flow alone.
    /// The quota rule is read asynchronously, then the turn either falls back
    /// once automatically or shows the banner.
    private func handleModelLimit(raw: String) -> Bool {
        guard let args = lastStartArgs, args.agent == "claude" else { return false }
        let account = args.account.isEmpty ? "default" : args.account
        let catalogue = modelLadderSource(args.agent, args.model, account)
        // Only the error event reaches here: an assistant reply that merely
        // quotes the sentence is ordinary text and is never classified.
        guard let limit = ChatCapacityError.modelLimit(raw, knownModels: catalogue) else { return false }
        commitLive()
        loading = false
        streamingBuf = ""; thinkingBuf = ""; flushRender()
        busy = false
        pendingConfirm = nil
        clearSteering()
        modelLimitRefusedID = messages.last(where: { $0.role == "user" && !$0.queued })?.id
        if let refused = messages.last(where: { $0.role == "user" && !$0.queued }),
           let turn = sentTurns[refused.id] {
            modelLimitSent = (refused.id, turn)
        }
        // The proxy releases one queued message per finished turn, so a queued
        // message would otherwise reach the limited model while the rule is
        // read. Hold queued input locally and stop the proxy NOW, before any
        // asynchronous decision; the ready drain delivers it after the resend.
        let queued = messages.filter { $0.role == "user" && $0.queued && !$0.steering }
        if !queued.isEmpty {
            heldSends = queued.map { q in
                let turn = sentTurns[q.id]
                return HeldSend(id: q.id, text: turn?.text ?? ChatAutomaticReason.payloadBody(q.text, known: q.automaticReason),
                                images: turn?.images ?? [], wire: turn?.wire, roadmapRef: turn?.roadmapRef,
                                automaticReason: q.automaticReason, authorship: q.authorship)
            } + heldSends
            pendingHeldDispatch = true
            pendingHeldDispatchAutomaticReason = nil
        }
        let evidenceBubble = activeEvidenceBubble
        activeEvidenceBubble = nil // keep the turn's evidence for the retry to carry
        if process != nil { stop() }
        let restartGeneration = generation
        modelLimitDecision?.cancel()
        modelLimitDecision = Task { @MainActor [weak self] in
            guard let self else { return }
            let rule = await self.modelLimitRuleSource(args.commandemPath, args.project)
            guard !Task.isCancelled, self.generation == restartGeneration, !self.busy else { return }
            let chain = rule?.action == "failover" ? (rule?.models ?? []) : []
            let plan = ChatModelFallback.plan(limited: limit.model, current: args.model,
                                              catalogue: catalogue, chain: chain)
            let usedChain = !chain.isEmpty
                && chain.contains(where: { $0 == plan.primary })
            let order: String
            if usedChain { order = "Order taken from your fallback chain." }
            else if let rule, rule.action == "failover" { order = "Default order (your fallback chain has no usable model link)." }
            else if let rule { order = "Default order (your quota rule is \(rule.action); this is a per-model limit, not account exhaustion)." }
            else { order = "Default order." }
            if ChatLifecyclePrefs.modelLimitFallback, !self.modelFallbackUsedThisTurn,
               !KillSentinel.active, let target = plan.primary {
                self.modelFallbackUsedThisTurn = true
                if self.retryAfterModelLimit(on: target, limitedModel: limit.model, automatic: true, orderNote: order) { return }
            }
            self.modelLimit = ModelLimitState(model: limit.model, detail: ChatCapacityError.sanitized(raw),
                                              current: args.model, primary: plan.primary, others: plan.others,
                                              autoFailed: self.modelFallbackUsedThisTurn, account: account)
            self.lastError = ChatCapacityError.message(raw)
            self.activeEvidenceBubble = evidenceBubble
            self.noteTurnFailed(failureClass: "model_limit")
        }
        return true
    }

    /// An unclassified provider error whose text names a model the catalogue
    /// knows. Manual banner only: nothing here may switch model by itself.
    private func namedModelError(raw: String) -> ModelLimitState? {
        guard let args = lastStartArgs, !ChatCapacityError.isModelCapacity(raw),
              !ChatCapacityError.isContextOverflow(raw) else { return nil }
        let account = args.account.isEmpty ? "default" : args.account
        let catalogue = modelLadderSource(args.agent, args.model, account).filter { $0 != "default" }
        let lower = raw.lowercased()
        guard let named = catalogue.first(where: { id in
            let pattern = "(?<![a-z0-9.-])" + NSRegularExpression.escapedPattern(for: id.lowercased()) + "(?![a-z0-9.-])"
            return lower.range(of: pattern, options: .regularExpression) != nil
        }) else { return nil }
        let others = catalogue.filter { $0 != named && $0 != args.model }
        return ModelLimitState(model: Self.modelNoticeName(named, agent: args.agent, account: account),
                               detail: ChatCapacityError.sanitized(raw), current: args.model,
                               primary: nil, others: others, autoFailed: false, named: true, account: account)
    }

    /// Resend the refused prompt once on `target`, resuming this conversation.
    /// The rejected bubble and the provider's limit line are dropped and
    /// send() re-adds the prompt, so the transcript shows it once; the turn's
    /// evidence carries over as the next attempt; attachments, the wire text
    /// and the roadmap link ride along from the remembered send.
    @discardableResult
    func retryAfterModelLimit(on target: String, limitedModel: String? = nil, automatic: Bool = false,
                              orderNote: String? = nil) -> Bool {
        commitLive()
        let refusedIndex = modelLimitRefusedID.flatMap { id in messages.lastIndex(where: { $0.id == id }) }
            ?? messages.lastIndex(where: { $0.role == "user" && !$0.queued })
        guard let args = lastStartArgs, target != args.model, !unrecognizedModels.contains(target),
              let index = refusedIndex,
              !messages[index].text.isEmpty else { return false }
        modelLimitRefusedID = nil
        let message = messages[index]
        let sent = sentTurns[message.id] ?? (modelLimitSent?.id == message.id ? modelLimitSent?.turn : nil)
        let limited = limitedModel ?? modelLimit?.model ?? "Model"
        // Drop the refused bubble and only the provider's limit lines that came
        // after it in this turn; an earlier row that merely quotes the sentence
        // is ordinary history. Queued input was already held when the limit
        // arrived (handleModelLimit), so nothing is left behind a dead proxy.
        var position = 0
        messages.removeAll { row in
            defer { position += 1 }
            return row.id == message.id
                || (position > index && row.role == "assistant" && ChatCapacityError.modelLimit(row.text) != nil)
        }
        carryTurnEvidenceForRetry(from: message.id)
        modelLimit = nil
        lastError = nil
        if !automatic { modelFallbackUsedThisTurn = false }
        // The remembered send holds the text as typed; the bubble's own text
        // carries the attachment marker, which must not reach the provider.
        pendingResend = sent?.text ?? ChatAutomaticReason.payloadBody(message.text, known: message.automaticReason)
        pendingResendAuthorship = message.authorship.resent
        pendingResendAutomaticReason = message.automaticReason
        pendingResendRoadmapRef = sent?.roadmapRef
        pendingImages = sent?.images ?? []
        pendingTierWire = sent?.wire
        let name = Self.modelNoticeName(target, agent: args.agent, account: args.account)
        messages.append(ChatMessage(role: "system", text: automatic
            ? "\(limited) limit reached. Continued this turn on \(name). \(orderNote.map { $0 + " " } ?? "")\(name) stays selected for your next messages; switch back from the model menu."
            : "\(limited) limit reached. Retried this turn on \(name). \(name) is now selected."))
        modelFallbackApplied = ModelFallbackApplied(model: target, agent: args.agent, key: registryPreferenceKey)
        if process != nil { stop() }
        let restartGeneration = self.generation
        let sid = sessionID
        modelLimitRestartTask?.cancel()
        modelLimitRestartTask = Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: 300_000_000)
            guard let self, !Task.isCancelled, self.generation == restartGeneration else { return }
            self.start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
                       resume: sid, model: target, effort: args.effort,
                       agent: args.agent, account: args.account,
                       workbench: args.workbench, noSeed: args.noSeed,
                       privacyMode: args.privacyMode, expectedGeneration: restartGeneration)
        }
        return true
    }

    static func modelNoticeName(_ model: String, agent: String = "claude", account: String) -> String {
        let account = account.isEmpty ? "default" : account
        return ChatProviderModels.label(model, agent: agent, discoveredLabel: agent == "antigravity"
                ? ChatProviderModels.antigravityCatalog.labels(for: account)[model] : nil, account: account)
            .replacingOccurrences(of: " (latest)", with: "")
    }

    private func freezeQueuedIntoHold() {
        commitLive()
        if let active = activeEvidenceBubble { noteHeld(active) }
        let queued = messages.filter { $0.role == "user" && $0.queued && !$0.steering }
        for q in queued { noteHeld(q.id) }
        heldSends = queued.map { HeldSend(id: $0.id,
            text: ChatAutomaticReason.payloadBody($0.text, known: $0.automaticReason),
            images: [], wire: nil, roadmapRef: nil, automaticReason: $0.automaticReason,
            authorship: $0.authorship) } + heldSends
        // Tear the proxy down so its stdin queue dies with it; the session
        // itself persists on disk and resumes by id at release.
        if process != nil {
            let keep = quotaHold
            let wasInternal = limitResumeInternalLifecycle
            limitResumeInternalLifecycle = true
            stop()
            limitResumeInternalLifecycle = wasInternal
            quotaHold = keep
        }
    }

    // WALL-CLOCK deadline, not DispatchTime.now()'s monotonic uptime clock.
    // Uptime pauses across a Mac sleep, so a countdown armed before the lid
    // closes resumes from where it paused on wake instead of accounting for
    // the sleep -- firing however-many-hours late relative to the real
    // reset time (owner report 2026-09-24: "didn't see the chat session
    // automatically continue after reset"). DispatchWallTime tracks wall
    // time, which keeps advancing asleep, so a deadline already in the past
    // on wake fires as soon as the process is next scheduled rather than
    // resuming a paused countdown.
    private func scheduleHoldRelease() {
        holdReleaseItem?.cancel(); holdReleaseItem = nil
        guard limitResumeSpec == nil else { return } // usage gate owns this episode
        guard let h = quotaHold, let at = h.resetsAt else { return }
        let item = DispatchWorkItem { [weak self] in
            self?.holdReleaseItem = nil
            self?.fireHoldRelease()
        }
        holdReleaseItem = item
        let deadline = DispatchWallTime.now() + max(1, at.timeIntervalSinceNow + 5)
        DispatchQueue.main.asyncAfter(wallDeadline: deadline, execute: item)
        armWakeRecheck()
    }

    // Belt-and-suspenders for the same sleep gap: a wall-time GCD timer that
    // was already past-due is documented to fire as soon as the process is
    // next scheduled, but "a full-system sleep spans the reset" is exactly
    // the untested edge this fix exists for, so also recheck explicitly on
    // wake instead of trusting the timer alone. Armed once for the life of
    // this chat instance (idempotent; the closure reads `quotaHold` fresh
    // each time, so it costs nothing across holds that never sleep through
    // their reset).
    private func armWakeRecheck() {
        guard wakeObserver == nil else { return }
        wakeObserver = NSWorkspace.shared.notificationCenter.addObserver(
            forName: NSWorkspace.didWakeNotification, object: nil, queue: .main
        ) { [weak self] _ in
            guard let self, let h = self.quotaHold, let at = h.resetsAt, at <= Date() else { return }
            self.holdReleaseItem?.cancel(); self.holdReleaseItem = nil
            self.fireHoldRelease()
        }
    }

    // Project alone cannot distinguish simultaneous holds in sibling tabs.
    // IDs only: never record message text or provider credentials here.
    private var quotaHoldTraceIdentity: String {
        "key=\(registryPreferenceKey.debugDescription) session=\(sessionID?.debugDescription ?? "none")"
    }

    // Fires at the reset, from either the wall-time timer or the wake
    // recheck. A mid-turn interruption with nothing queued has no "held
    // message" decision to honor -- Wait-then-send / Queue-for-me both
    // describe what happens to a TYPED follow-up, and there isn't one; there
    // is only the reply that was already in flight, so it always resumes
    // rather than stranding it at the passive notice.
    private func fireHoldRelease() {
        if let parked = restoredQuotaBinding {
            guard limitResumeSpec == nil else { return }
            fireRestoredSwiftHold(parked)
            return
        }
        guard limitResumeSpec == nil else {
            ChatTrace.note("QUOTA-HOLD fire path=controlled reason=episode-staged heldSends=\(heldSends.count) \(quotaHoldTraceIdentity) \(traceProject)")
            return
        }
        if limitResumeControlsAutomaticReset && heldSends.isEmpty {
            // Staging was attempted but no episode exists (a guard failed or it
            // ended). Nobody else will act at the reset, so say so rather than
            // going silent (the 2026-11-28 miss).
            ChatTrace.note("QUOTA-HOLD fire path=controlled reason=no-episode-notice heldSends=0 \(quotaHoldTraceIdentity) \(traceProject)")
            limitResumeControlsAutomaticReset = false
            holdReleaseItem?.cancel(); holdReleaseItem = nil
            quotaHold = nil
            notice = "The limit has reset. Send Continue to pick up."
            return
        }
        guard let cur = quotaHold else { return }
        let sends = cur.sendAtReset || (cur.midTurn && heldSends.isEmpty)
        ChatTrace.note("QUOTA-HOLD fire path=\(sends ? "send" : "notice") midTurn=\(cur.midTurn) "
            + "heldSends=\(heldSends.count) \(quotaHoldTraceIdentity) \(traceProject)")
        if sends {
            releaseQuotaHold(dispatch: true, automaticReason: .quotaResume)
        } else {
            quotaHold = nil
            let n = heldSends.count
            notice = n > 0
                ? "The limit has reset. \(n) held message\(n == 1 ? "" : "s") -- Send delivers \(n == 1 ? "it" : "them")."
                : "The limit has reset."
        }
    }

    /// A hold records what was refused. When the chat now points at a model,
    /// account or provider the hold does not cover (the owner switched from
    /// Fable to Opus), drop it and let the held messages go to the new target
    /// once the session is ready.
    func releaseQuotaHoldIfTargetNotCovered() {
        guard let hold = quotaHold, let args = lastStartArgs,
              !hold.covers(agent: args.agent, account: args.account, model: args.model) else { return }
        holdReleaseItem?.cancel(); holdReleaseItem = nil
        quotaHold = nil
        notice = "Continuing on a model the limit does not cover."
        pendingHeldDispatchAutomaticReason = nil
        pendingHeldDispatch = !heldSends.isEmpty
    }

    /// For the pane: would this chat's next send still be held if it moved to
    /// the given target? False means the pane should restart on the target now.
    func quotaHoldStillCovers(agent: String, account: String, model: String) -> Bool {
        quotaHold?.covers(agent: agent, account: account, model: model) ?? false
    }

    func armSendAtReset(_ on: Bool) {
        quotaHold?.sendAtReset = on
        // The banner choice is also the default for the next hold.
        TestPrefsOverride.defaults.set(on, forKey: ChatLifecyclePrefs.sendAtResetKey)
    }

    // End the hold. With dispatch, deliver every held message in order --
    // respawning the proxy (resuming this session) first if the hold tore it
    // down; the `ready` hook then drains. Without dispatch the held messages
    // stay held (and queued in the transcript) for the next explicit Send.
    // With no held messages but a mid-turn interruption, resume the session
    // with a continuation instead of leaving the reply dead-ended: mirrors
    // the CLI autopilot fix (dispatch_account.go's withQuotaWait) -- the
    // task is already in the session's history, so this sends a
    // continuation, never the original prompt again.
    func releaseQuotaHold(dispatch: Bool, automaticReason: ChatAutomaticReason? = nil) {
        // An explicit manual release/dismiss supersedes an earlier automatic trigger.
        pendingHeldDispatchAutomaticReason = nil
        if !limitResumeInternalLifecycle {
            cancelLimitResume(source: .manualRelease)
            limitResumeControlsAutomaticReset = false
        }
        holdReleaseItem?.cancel(); holdReleaseItem = nil
        let wasMidTurn = quotaHold?.midTurn == true
        quotaHold = nil
        notice = nil
        guard dispatch else { return }
        if !heldSends.isEmpty {
            if process?.isRunning == true {
                dispatchHeldSends(automaticReason: automaticReason)
            } else if let args = lastStartArgs {
                pendingHeldDispatch = true
                pendingHeldDispatchAutomaticReason = automaticReason
                start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
                      resume: sessionID, model: args.model, effort: args.effort,
                      agent: args.agent, account: args.account,
                      workbench: args.workbench, noSeed: args.noSeed,
                      privacyMode: args.privacyMode)
            } else {
                notice = "Held messages are ready; reopen the chat to send them."
            }
            return
        }
        guard wasMidTurn else { return }
        resumeInterruptedTurn()
    }

    private func resumeInterruptedTurn() {
        guard let args = lastStartArgs else {
            notice = "The limit has reset. Reopen the chat to continue."
            return
        }
        guard probeAllowsLimitResetContinue() else {
            notice = "The limit has reset. Send Continue to pick up where the reply stopped."
            return
        }
        messages.append(ChatMessage(role: "system", text: "Limit reset -- resuming the reply that was cut off."))
        if process?.isRunning == true {
            send(CommandemChat.autoContinuePrompt, automaticReason: .quotaResume)
        } else {
            pendingResend = CommandemChat.autoContinuePrompt
            pendingResendAutomaticReason = .quotaResume
            start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
                  resume: sessionID, model: args.model, effort: args.effort,
                  agent: args.agent, account: args.account,
                  workbench: args.workbench, noSeed: args.noSeed,
                  privacyMode: args.privacyMode)
        }
    }

    // An agent switch is the pane's job (it owns the agent binding and the
    // restart); it calls this so the held messages ride the new session.
    func prepareHeldDispatchAfterSwitch() {
        cancelLimitResume(source: .bindingChange)
        limitResumeControlsAutomaticReset = false
        holdReleaseItem?.cancel(); holdReleaseItem = nil
        quotaHold = nil
        notice = nil
        pendingHeldDispatchAutomaticReason = nil
        pendingHeldDispatch = !heldSends.isEmpty
    }

    private func dispatchHeldSends(automaticReason: ChatAutomaticReason? = nil, preserveTarget: Bool = false) {
        commitLive()
        let batch = heldSends
        heldSends = []
        // Drop the held bubbles; send() re-appends each as it goes out, so
        // the transcript shows them once, in order, as live sends.
        for h in batch {
            if let i = messages.lastIndex(where: { $0.id == h.id }) {
                messages.remove(at: i)
            }
        }
        // Owner decision 2026-11-28: a message the owner typed stays the owner's
        // when a reset releases it. Only a held send that was itself automatic
        // keeps its own automatic label; the release trigger never relabels it.
        if automaticReason != nil, batch.contains(where: { $0.automaticReason == nil }) {
            messages.append(ChatMessage(role: "system",
                text: "Your message was held until the usage limit reset, and is being sent now."))
        }
        for h in batch {
            carryTurnEvidenceForRetry(from: h.id)
            if preserveTarget { beginTurnEvidence(auto: false, automaticReason: h.automaticReason) }
            send(h.text, images: h.images, wire: h.wire, roadmapRef: h.roadmapRef, force: true,
                 tierRouted: preserveTarget, authorship: h.authorship, automaticReason: h.automaticReason)
        }
    }

    private func advanceQueue() {
        commitLive()  // ordering: buffered live rows land before this path reads/mutates messages
        if let i = messages.firstIndex(where: { $0.queued }) {
            messages[i].queued = false
            busy = true  // its turn is now in flight
            activeEvidenceBubble = messages[i].id  // evidence: its stdin write already counted as submitted
            let started = messages[i].id
            if let observation = announceObservations[started], observation.acknowledgement != .codexSteer {
                observation.record(.turnStarted)
                announceObservations.removeValue(forKey: started)
                announceObservationTimers.removeValue(forKey: started)?.cancel()
            }
        }
    }

    // Codex identifies the exact accepted bubble. Legacy Claude events
    // omit the ID and retain their oldest-held positional acknowledgement.
    // Duplicate/foreign identified acknowledgements cannot mark another
    // bubble. Steering clears at the turn-terminal boundary below.
    private func markDeliveredMidTurn(messageID: String?) {
        commitLive()  // ordering: buffered live rows land before this path reads/mutates messages
        let index: Int?
        if let messageID {
            guard let id = UUID(uuidString: messageID) else { return }
            index = messages.firstIndex(where: { $0.id == id && $0.queued && !$0.steering })
        } else {
            index = messages.firstIndex(where: { $0.queued && !$0.steering })
        }
        if let i = index {
            messages[i].queued = false
            messages[i].steering = true
            resolveProviderConfirmation(messages[i].id, true)
        }
    }

    private func holdUnconfirmedSteering(messageID: String?, explanation: String?) {
        commitLive()
        guard let messageID, let id = UUID(uuidString: messageID),
              let index = messages.firstIndex(where: { $0.id == id && $0.queued }) else { return }
        // It remains copyable in the transcript, but must not join heldSends:
        // that queue auto-drains on ready/quota release and could send twice.
        messages[index].queued = false
        messages[index].steering = false
        resolveProviderConfirmation(id, false)
        noteHeld(id)
        let reason = explanation ?? "Steering delivery is unknown. Check the reply before resending this correction."
        notice = reason
        messages.append(ChatMessage(role: "system", text: reason))
    }

    private func presentPrivacyOverrideNotice(_ ev: ChatEvent) {
        guard ev.historical != true else { return }
        let warning = "Privacy override disclosure could not be verified. Review Privacy settings before sending again."
        guard let use = ev.privacyOverride?.value, use.accepts(topLevelMessageID: ev.userMessageID) else {
            privacyOverrideUse = nil
            messages.append(ChatMessage(role: "system", text: warning))
            return
        }
        if let prior = messages.compactMap(\.privacyOverrideUse).first(where: { $0.id == use.id }) {
            if prior != use {
                privacyOverrideUse = nil
                messages.append(ChatMessage(role: "system", text: warning))
            }
            return
        }
        // The row is an independent attempt record, never a positional claim
        // about the last bubble. Opaque message IDs stay content-free metadata.
        var row = ChatMessage(role: "system", text: use.summary)
        row.privacyOverrideUse = use
        messages.append(row)
        privacyOverrideUse = use
    }

    private func privacyDraftSource(phase: ChatPrivacyIssuePhase, messageID: String?) -> ChatMessage? {
        switch phase {
        case .startup, .continuation, .unknown:
            // Continuation's original is already accepted. Unknown provenance
            // cannot identify an unsent original; leave both cases manual.
            return nil
        case .steer:
            guard let messageID, let id = UUID(uuidString: messageID) else { return nil }
            return messages.first { $0.id == id && $0.role == "user" && !$0.historical && $0.queued }
        case .turn:
            guard busy else { return nil }
            if let id = activeEvidenceBubble {
                return messages.first {
                    $0.id == id && $0.role == "user" && !$0.historical && !$0.queued && !$0.steering
                }
            }
            let candidates = messages.filter {
                $0.role == "user" && !$0.historical && !$0.queued && !$0.steering
            }
            return candidates.count == 1 ? candidates[0] : nil
        }
    }

    private func presentPrivacyIssue(_ value: ChatPrivacyIssuePayload.Value, messageID: String?,
                                     preserveRunningTurn: Bool = false) {
        // Resolve identity before terminal bookkeeping clears the active turn.
        // Unknown provenance stays manual; user-visible image labels are never
        // parsed to invent original text or recover attachment bytes.
        let source = privacyDraftSource(phase: value.phase, messageID: messageID)
        let original = source?.originalPlainText
        // An answerable refusal of a message this chat still holds keeps the
        // message where it is: "Send anyway" resends it, "Edit" hands it back.
        // Every other refusal returns the text to the composer as before.
        let held = value.ackable && value.occurrenceID != nil && value.phase == .turn
            ? source.flatMap { message in sentTurns[message.id].map { (message.id, $0) } } : nil
        if held == nil, let original, !original.isEmpty {
            pendingDraft = ChatDraftPrefs.appendingDraft(original, to: pendingDraft ?? "")
        }
        var issue = ChatPrivacyIssueOccurrence(
            kind: value.kind, phase: value.phase, auditFailed: value.auditFailed,
            imagesNotReattached: held == nil && original != nil && source?.hadImages == true)
        issue.occurrenceID = value.occurrenceID
        issue.ackable = value.ackable
        issue.kinds = value.kinds
        issue.ruleID = value.ruleID
        issue.ruleSource = value.ruleSource
        issue.authorship = value.authorship
        issue.cause = value.cause
        issue.canResend = held != nil
        privacyRefusedTurn = held.map { (issue: issue.id, message: $0.0, turn: $0.1) }
        privacyIssue = issue
        privacyReadySuppressionGeneration = generation
        lastError = nil
        if value.phase == .steer || preserveRunningTurn {
            // Rejected steering leaves the original turn running and retains
            // the existing correction disposition, using only fixed prose.
            holdUnconfirmedSteering(messageID: messageID,
                explanation: "Privacy prevented this correction. Review Privacy settings before sending again.")
            return
        }
        noteTurnFailed(failureClass: "other")
        loading = false
        streamingBuf = ""; thinkingBuf = ""; flushRender()
        busy = false
        pendingConfirm = nil
        clearSteering()
        // A refused request is terminal here; do not immediately advanceQueue.
    }

    // clearSteering drops the transient "delivered mid-turn" annotation
    // once a turn ends (the steering message has been consumed by the
    // running turn). Called from the turn-terminal result/error paths.
    private func clearSteering() {
        commitLive()  // ordering: buffered live rows land before this path reads/mutates messages
        for i in messages.indices where messages[i].steering {
            messages[i].steering = false
        }
    }

    // True only while the proxy process is actually alive. The
    // reattach guard uses this so a registry-held chat that was
    // stopped or whose claude exited is restarted on the next visit
    // (revived) instead of reattaching to a dead pane.
    var isRunning: Bool { process?.isRunning == true }
    /// A limit resume is staged (spec held); stop() would cancel it.
    var hasStagedLimitResume: Bool { limitResumeSpec != nil }

#if DEBUG
    @ObservationIgnored var handshakeForTesting: ((Data) -> Void)?
#endif
    // handle is internal (not private) so @testable can reach it
    // for the chat-state-machine unit tests. The pipe reader is the
    // Strip Claude Code internal XML tags that leak into chat text.
    // These are protocol artifacts (task notifications, system reminders,
    // tool metadata) that are never useful to display.
    static let internalTagPattern: NSRegularExpression? = {
        let blockTags = [
            "task-notification", "system-reminder",
            "ide_selection", "ide_diagnostics", "ide_opened_file",
            "persisted-output",
            "user-prompt-submit-hook", "antml:thinking",
            "antml:function_calls",
        ]
        let blockAlt = blockTags.map { NSRegularExpression.escapedPattern(for: $0) }.joined(separator: "|")
        return try? NSRegularExpression(
            pattern: "<(?:\(blockAlt))[^>]*>[\\s\\S]*?</(?:\(blockAlt))>",
            options: [.dotMatchesLineSeparators])
    }()

    static func cleanChatText(_ text: String) -> String {
        var cleaned: String
        if let pattern = CommandemChat.internalTagPattern {
            let range = NSRange(text.startIndex..., in: text)
            cleaned = pattern.stringByReplacingMatches(in: text, range: range, withTemplate: "")
        } else {
            cleaned = text
        }
        // Collapse runs of 3+ blank lines left by stripped blocks.
        while let r = cleaned.range(of: "\n\n\n") {
            cleaned.replaceSubrange(r, with: "\n\n")
        }
        return cleaned.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    static func cacheContinuity(reason: String?, ts: String?) -> CacheContinuity? {
        guard let reason, !reason.isEmpty, reason != ContinuityReasonVocab.none.rawValue else {
            return nil
        }
        return CacheContinuity(reason: reason, observedAt: parseEventTS(ts))
    }

    // only production caller; flipping visibility doesn't change
    // anyone else's behavior.
    func handle(_ data: Data, recoveryRegistration capturedRecoveryRegistration: PrivacyRecoveryInboxStore.Registration? = nil) {
        lastStreamEventAt = Date()
#if DEBUG
        handshakeForTesting?(data)
#endif
        // Mission m-60289f3a: the unix-v1 attach bridge (cmd/commandem/
        // chat_transport_attach.go) interleaves its OWN sideband lines on
        // the same stdout as ordinary ChatEvent NDJSON -- deliberately
        // shaped WITHOUT an "event" key (which every real ChatEvent
        // requires), so a cheap substring pre-check before paying for a
        // full JSON decode on every ordinary line is safe: an ordinary
        // ChatEvent payload containing this literal string anywhere (e.g.
        // quoted inside assistant text) would still fail the stricter
        // decode below and fall through to the normal path.
        if data.range(of: Self.chatTransportControlMarker) != nil,
           let control = try? JSONDecoder().decode(ChatTransportControlLine.self, from: data) {
            laneLifecycle?.observedTransport(dir: transportDir, generation: control.generation)
            return
        }
        let ev: ChatEvent
        do {
            ev = try JSONDecoder().decode(ChatEvent.self, from: data)
        } catch {
            // If it's valid JSON but fails typed decoding, that's schema
            // drift between the Go proxy and this decoder -- surface it
            // (mirroring CommandemStream's snapshot decode-failure path).
            // Non-JSON lines are genuinely unknown transport noise: skip
            // silently for forward-compat.
            if (try? JSONSerialization.jsonObject(with: data)) != nil {
                if ["codex", "claude"].contains(lastStartArgs?.agent ?? ""), historyReplay.generation == generation {
                    rejectSavedHistoryReplay()
                }
                lastError = "chat event decode failed: \(error)"
            }
            return
        }
        defer { mentionEvent?(ev.event) }
        // Observe replay ownership BEFORE existing privacy/steering early
        // returns. Their actual behavior/order remains unchanged.
        if ev.historical == true, ["codex", "claude"].contains(lastStartArgs?.agent ?? ""),
           historyReplay.generation == generation,
           !(["message", "history_activity"].contains(ev.event) && ev.historySourceRow != nil) {
            rejectSavedHistoryReplay()
        }
        if ev.event == "notice",
           let object = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any],
           object.keys.contains("privacy_override") {
            // Presence includes explicit null, which optional Decodable alone
            // cannot distinguish from absent legacy metadata. Never raw-fallback.
            presentPrivacyOverrideNotice(ev)
            return
        }
        if ev.event == "notice",
           let object = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any],
           object.keys.contains("privacy_label") || object.keys.contains("privacy_ack") {
            // Presence, including an explicit null, decides: optional
            // Decodable alone cannot tell null from absent.
            // A label or an acknowledgement reply is never a banner, a notice
            // or a notification. A label becomes one chip on its message; an
            // ack reply only moves a card the owner already answered. Anything
            // that does not decode or match is dropped without a fallback, so
            // the proxy's plain-text copy of it never reaches the notice slot.
            if let label = ev.privacyLabel?.value { applyPrivacyLabel(label) }
            if let ack = ev.privacyAck?.value { receivePrivacyAck(ack) }
            return
        }
        if let privacy = ev.privacy?.value,
           ev.event == "error" || (ev.event == "steer_failed" && (privacy.phase == .steer || privacy.phase == .unknown)) {
            // A refused correction is independent of the original reply's
            // reconnect attempt. Terminal privacy failures retain the old
            // error-event clearing behavior.
            if privacy.phase != .steer && ev.event != "steer_failed" { reconnectStatus = nil }
            if let registration = capturedRecoveryRegistration ?? recoveryRegistration {
                if let recovery = ev.privacyRecovery?.value {
                    let admitted = recoveryInbox?.receive(recovery, item: ev.privacyRecoveryItem?.value, registration: registration) == true
                    if admitted, recovery.descriptor.retention == .ephemeral { recoveryEpochRetention = .ephemeral }
                } else {
                    // Entropy/descriptor failure and older CLIs can omit both
                    // fields. The refusal still exists; coverage is incomplete.
                    recoveryInbox?.rejectPayload(registration: registration)
                }
            }
            if let messageID = ev.userMessageID, let id = UUID(uuidString: messageID),
               let observation = announceObservations[id], observation.generation == generation {
                // Occurrence ids (po-) and recovery episode ids (pvr-)
                // are distinct contracts. Keep only the typed episode id,
                // when supplied; older peers still record the refusal stage.
                observation.record(.privacyRefused, reason: .privacyRefused,
                                   episodeID: ev.privacyRecovery?.value?.descriptor.id)
                announceObservations.removeValue(forKey: id)
                announceObservationTimers.removeValue(forKey: id)?.cancel()
            }
            presentPrivacyIssue(privacy, messageID: ev.userMessageID,
                                preserveRunningTurn: ev.event == "steer_failed" && privacy.phase == .unknown)
            return
        }
        // Any event other than another `reconnecting` means the proxy is
        // alive and making progress again (the Go side only emits one once
        // it has actually respawned claude and written the continuation) --
        // clear the banner here rather than special-casing every event type
        // that could follow a successful reconnect.
        // A capabilities event is metadata (a late revoke on peer teardown):
        // it must not clear reconnect progress or any other chat state.
        if reconnectStatus != nil, ev.event != "reconnecting", ev.event != "capabilities" {
            reconnectStatus = nil
        }
        if consumeSavedHistoryEvent(ev) { return }
        switch ev.event {
        case ChatRestartVocab.event:
            if let request = ChatRestartRequest(ev) { handleRestartRequest(request) }
        case "capabilities":
            // Session-scoped image negotiation. Another provider's event, or a
            // revoke from a session that is not the negotiated one, is ignored;
            // an event without the flag changes nothing.
            guard let available = ev.imagesAvailable, ev.provider == capabilityProvider else { break }
            let session = ev.sessionID ?? ""
            if available {
                negotiatedImages = true
                negotiatedImagesSession = session
            } else if negotiatedImagesSession == nil || negotiatedImagesSession == session {
                negotiatedImages = false
            }
        case "hello":
            // Forks can echo the requested source in hello. Only a different
            // resume target is a new ownership claim at this boundary.
            if let resumed = ev.resumed,
               Data(resumed.utf8) != Data((requestedResume ?? "").utf8),
               !admitReportedSession(resumed) { return }
            providerTurnOpen = false; ownerInterruptedTurn = false
            historyHelloMatches = lastStartArgs.map { args in
                ["codex", "claude"].contains(args.agent) && ev.provider == args.agent
                    && ev.project == args.project && ev.account == args.account
                    && ev.incognito != true && !args.privacyMode.usesEphemeralRetention
            } ?? false
            // Local display identity only. A Claude hello does not prove the
            // provider accepted a SID and must not update live prefs/check scope.
            historyDisplaySession = historyHelloMatches ? ev.resumed : nil
            historyDisplayIsFallback = false
            if historyHelloMatches, (ev.resumed ?? "").isEmpty, let shown = ev.historySession, !shown.isEmpty,
               let requestedResume, requestedResume == shown, lastStartArgs?.agent == "claude" {
                historyDisplaySession = shown
                historyDisplayIsFallback = true
            }
            if let requestedResume, requestedResume != "@latest", !requestedResume.isEmpty,
               lastStartArgs?.agent == "claude", historyDisplaySession != requestedResume {
                historyHelloMatches = false; historyDisplaySession = nil; historyDisplayIsFallback = false
            }
            adapterCapabilities = ev.capabilities
            capabilityProvider = ev.provider
            negotiatedImages = nil
            negotiatedImagesSession = nil
            limitResumeObservedAccount = ev.account.map(Self.limitResumeAccount)
            incognitoActive = ev.incognito ?? false
            // A hello describes THIS process spawn. Absence clears an older
            // badge but remains unknown; only an explicit reason is rendered.
            cacheContinuity = Self.cacheContinuity(reason: ev.continuityReason, ts: ev.ts)
            // The persona this process really started with, and how well this
            // engine enforces it. Absence clears an older value (a hello
            // describes THIS spawn).
            personaSlug = ev.persona
            personaEnforcement = ev.personaEnforcement
            personaLabel = ev.personaLabel
            if let label = ev.personaLabel, !label.isEmpty {
                notice = ChatTabPersonaMenu.startNotice(
                    title: ChatPersonaCatalog.shared.options.first { $0.slug == ev.persona }?.title ?? ev.persona ?? "",
                    label: label)
            }
            if let provider = ev.provider, !provider.isEmpty {
                thinkingProvider = provider
            }
            // ACTUAL-provider attribution (provider-audit finding 3 / 395.1):
            // the hello names the engine the proxy really launched; if it ever
            // disagrees with what this chat was started as, say so instead of
            // letting the labels imply an engine that isn't answering. Every
            // proxy hello now carries provider, so silence means agreement.
            if let engine = ev.provider, !engine.isEmpty,
               let started = lastStartArgs?.agent, engine != started {
                notice = "Engine mismatch: this session is running \(ChatAgentPrefs.label(engine)), not the selected \(ChatAgentPrefs.label(started)). Restart the chat to apply the selection."
            }
            connected = true
            lastError = nil
            if let requestedResume, !requestedResume.isEmpty, requestedResume != "@latest",
               ev.provider == lastStartArgs?.agent, ev.incognito != true,
               lastStartArgs?.privacyMode.usesEphemeralRetention != true,
               Data((ev.resumed ?? "").utf8) == Data(requestedResume.utf8) {
                confirmedResumeSession = requestedResume
                LiveChatRelaunchRecovery.active?.observed(self)
            }
            if exactResumeGeneration == generation,
               ev.provider != lastStartArgs?.agent
                || (requestedResume.map { !$0.isEmpty && $0 != "@latest" && ev.resumed != $0 } ?? false) {
                // Automatic addressed startup is one attempt, never the generic
                // resume retry or a fresh-session fallback on another thread.
                resumeContinuationPending = false
                stop()
                interruptedNotice = true
                notice = "Automatic startup could not confirm the selected provider conversation. Reconnect manually; no automatic message was sent."
                return
            }
            if let intent = limitResumeSpec,
               ev.provider != intent.binding.agent || ev.resumed != intent.binding.sessionID
                || limitResumeObservedAccount != intent.binding.account {
                // Automatic recovery must never degrade to a fresh or different
                // provider conversation through the generic resume fallback.
                cancelLimitResume(source: .wrongHello)
                resumeContinuationPending = false
                notice = "Automatic resume stopped because the same provider conversation could not be confirmed. Reconnect manually to continue."
                stop()
                return
            }
            // An oversized pick is skipped (skipped_resume) or followed to its
            // recorded continuation (resumed != requested) BY POLICY, not by
            // failure: retrying it only spawned a second fresh session and
            // repeated the notice. Move the persisted pin forward instead, so
            // later launches ask for the continuation itself.
            let skippedPick = (ev.skippedResume ?? "").isEmpty ? nil : ev.skippedResume
            if let req = requestedResume, let skipped = skippedPick, skipped == req {
                repinFrom = req
            } else if let req = requestedResume, !req.isEmpty, req != "@latest",
                      let got = ev.resumed, !got.isEmpty, got != req {
                repinPick(from: req, to: got)
            }
            // A specific resume that SUCCEEDED clears the retry guard, so a
            // later transient failure of the same id gets its own retry.
            if let req = requestedResume, !req.isEmpty, req != "@latest",
               !(ev.resumed ?? "").isEmpty {
                resumeRetriedFor = nil
            }
            // If we asked to resume a specific session but the proxy fell back
            // to a fresh one (empty `resumed`), the pick was unresumable. That
            // is usually TRANSIENT -- claude refuses to --resume a session its
            // outgoing process is still releasing, which is exactly the
            // model-switch/restart window -- so RETRY ONCE with the same id
            // after a beat (owner 2026-09-10: switching models silently landed
            // in a fresh chat and then wiped the pick, so it never recovered).
            // Only a SECOND empty-resumed for the same id degrades to fresh.
            if let req = requestedResume, !req.isEmpty, req != "@latest",
               (ev.resumed ?? "").isEmpty, resumeRetriedFor != req, skippedPick == nil,
               let args = lastStartArgs {
                resumeRetriedFor = req
                NSLog("commandem-chat: resume of %@ fell back; retrying once", String(req.prefix(8)))
                ChatTrace.note("RESUME-RETRY \(startedProject) id=\(req.prefix(8))")
                // Only the failed hello's generation owns this retry. An owner
                // stop or replacement supersedes either delayed callback.
                let retryGeneration = generation
                DispatchQueue.main.asyncAfter(deadline: .now() + 1.2) { [weak self] in
                    guard let self, self.generation == retryGeneration else { return }
                    self.stop()
                    let restartGeneration = self.generation
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { [weak self] in
                        guard let self, self.generation == restartGeneration else { return }
                        self.start(commandemPath: args.commandemPath, project: args.project,
                                   mode: args.mode, resume: req, model: args.model,
                                   effort: args.effort, agent: args.agent, account: args.account,
                                   workbench: args.workbench, noSeed: args.noSeed,
                                   privacyMode: args.privacyMode,
                                   expectedGeneration: restartGeneration)
                    }
                }
                return
            }
            if let req = requestedResume, !req.isEmpty, req != "@latest",
               (ev.resumed ?? "").isEmpty, skippedPick == nil {
                // Second failure for this id: genuinely unresumable (deleted,
                // or held by a process that isn't letting go). Degrade to a
                // fresh pick -- and drop the app's own live-session record if
                // it points at this id, or every future Auto open would retry
                // the dead session once per open.
                if ChatLiveSessionPrefs.id(for: startedProject,
                    agent: lastStartArgs?.agent ?? "claude",
                    preferenceKey: sessionPreferenceKey) == req {
                    ChatLiveSessionPrefs.clear(for: startedProject,
                        agent: lastStartArgs?.agent ?? "claude",
                        preferenceKey: sessionPreferenceKey)
                }
                ChatTrace.note("RESUME-DEGRADED \(startedProject) id=\(req.prefix(8))")
                ChatPickPrefs.setPick(.auto,
                    for: sessionPreferenceKey,
                    agent: lastStartArgs?.agent ?? "claude")
                // The pick didn't resume anything -- there's nothing to "continue
                // where you left off," so cancel the restart continuation.
                resumeContinuationPending = false
                // Heal the running controlKey too: the pane will recompute its
                // chatKey from the now-.auto pick as "<project>|@latest|...", so
                // unless we rewrite the resume component here, the reattach guard
                // (controlKey == chatKey) fails and the pane tears down + respawns
                // this just-launched session (possibly mid continuation). The
                // format is owned by CommandemChat.controlKey; only field [1]
                // (the resume component) changed.
                var parts = controlKey.split(separator: "|", omittingEmptySubsequences: false).map(String.init)
                if parts.count >= 2 {
                    parts[1] = "@latest"
                    controlKey = parts.joined(separator: "|")
                }
            }
            // Only an actual resumed hello may keep the start() request. Ready
            // owns the decision after history and pending deliveries settle.
            if resumeContinuationPending, ev.resumed?.isEmpty != false {
                resumeContinuationPending = false
            }
            timingLogger?("received hello")
        case "session":
            if let s = ev.sessionID, !s.isEmpty {
                if ev.historical != true, relaunchSessionMismatch(reported: s) {
                    stop()
                    showRelaunchInterruption("The restarted \(ChatAgentPrefs.label(lastStartArgs?.agent ?? "claude")) reported a different session than the one recorded before relaunch. The chat was stopped; reconnect manually.")
                    return
                }
                guard admitReportedSession(s) else { return }
                let prefKey = sessionPreferenceKey
                let provider = lastStartArgs?.agent ?? "claude"
                let wasAutoPick = ChatPickPrefs.pick(for: prefKey, agent: provider) == .auto
                sessionID = s
                LaneRoleHistory.record(sessionID: s, role: LaneRoleHistory.currentRole(namespace: registryPreferenceKey.isEmpty ? startedProject : registryPreferenceKey))
                if ev.historical != true { clearUnconfirmedRelaunch(session: s) }
                if provider == "gemini" {
                    GeminiPendingSessionPrefs.set(s, for: startedProject, preferenceKey: sessionPreferenceKey)
                }
                if let from = repinFrom {
                    repinFrom = nil
                    repinPick(from: from, to: s)
                }
                // "New conversation" is a ONE-SHOT, not a sticky mode. Once the
                // fresh session has a real id, revert the persisted pick from
                // .fresh to .auto so the NEXT app launch resumes THIS
                // conversation instead of opening yet another blank session --
                // the "reload = a new chat session every time" bug. An explicit
                // .resume(id) pin is deliberately left untouched (that one the
                // user chose to keep across launches).
                if ChatPickPrefs.pick(for: prefKey, agent: provider) == .fresh {
                    ChatPickPrefs.setPick(.auto, for: prefKey, agent: provider)
                }
                // Gemini prints init/session_id before authentication and model
                // execution. Persisting that provisional UUID made a rejected
                // UNSUPPORTED_CLIENT turn the app's "last Gemini session" even
                // though Gemini never wrote a transcript. Commit Gemini
                // ownership only at its successful result boundary below.
                if Self.persistsLiveSession(agent: provider),
                   recordCheckScope(sessionID: s, provider: provider) {
                    ChatLiveSessionPrefs.set(s, for: startedProject, agent: provider,
                                             preferenceKey: sessionPreferenceKey)
                }
                // Auto now resolves to this newly saved ID. Rebase the live
                // pane's matching key at the same time, or its next render
                // interprets that persistence update as a conversation switch.
                if provider != "claude", wasAutoPick {
                    var parts = controlKey.components(separatedBy: "|")
                    if parts.count >= 4, parts[0] == startedProject,
                       parts[3] == provider, parts[1] == (requestedResume ?? "") {
                        parts[1] = s
                        controlKey = parts.joined(separator: "|")
                    }
                }
                // A fresh provider assigns its real session only after the
                // first request starts. The stdin write and session event may
                // arrive in either order; both call this idempotent join, and
                // only their conjunction may persist delivered Matrix state.
                sealMatrixBridgeIfReady()
            }
            if let sc = ev.slashCommands, !sc.isEmpty { slashCommands = sc }
            // The model claude RESOLVED for this session. Surfaced so the model
            // menu can show what "Default" actually is (the #50364 confusion).
            if let m = ev.model, !m.isEmpty {
                sessionModel = m
                laneLifecycle?.observedModel(m)
                if (lastStartArgs?.agent ?? registryAgent) == "local" {
                    let ns = registryPreferenceKey.isEmpty ? registryProject : registryPreferenceKey
                    LocalModelTabCache.shared.record(model: m, namespace: ns)
                    MentionDirectory.shared.refreshCaptions()
                }
            }
            timingLogger?("received session id")
        case "ready":
            // Consume this generation's request before a pending delivery can
            // reenter start() and install a newer generation's request.
            let restartContinuationRequested = resumeContinuationPending
            let restartContinuationGeneration = generation
            resumeContinuationPending = false
            namedAnnounceReadyGeneration = generation
            loading = false  // initial load done (deterministic boundary)
            emitEvidence("provider_ready", eventID: sessionEvidenceID,
                         turnID: pendingResend != nil ? turnEvidenceCarry?.id : nil, transition: true)
            timingLogger?("received ready (\(historyBuffer.count) historical messages buffered)")
            let displayedBeforeReconcile = messages.count
            let replayBeforeReconcile = historyBuffer.count
            reconcileHistory()  // one batch, one scroll (honors a cache preload)
            let historyRefusalForTrace = finishSavedHistoryReplay() // display-only; ready drains keep their order
            // Report the OUTCOME, not the fact that we called it. The old
            // line printed unconditionally, so a reconcile that dropped
            // everything still logged "flushed history into messages" -- it
            // read as proof the transcript was populated when it was not.
            timingLogger?("after reconcile: messages=\(messages.count) buffer=\(historyBuffer.count)")
            if messages.isEmpty {
                NSLog("commandem-chat: EMPTY transcript after reconcile for %@ (replayed into an empty pane)",
                      traceProject)
                let emptyTrace = Self.emptyReconcileTrace(project: traceProject,
                    namespace: registryPreferenceKey.isEmpty ? registryProject : registryPreferenceKey,
                    pane: announceLaneID, provider: lastStartArgs?.agent ?? registryAgent,
                    session: sessionID, generation: generation, before: displayedBeforeReconcile,
                    replay: replayBeforeReconcile, after: messages.count, refusal: historyRefusalForTrace)
                ChatTrace.note(emptyTrace)
#if DEBUG
                reconcileTraceForTesting?(emptyTrace)
#endif
            }
            // Drain a queued resend (the flagged-retry flow, a deferred
            // model switch, or an edit-rewind): the proxy just restarted
            // (resuming the session), so deliver the message now that it's
            // ready -- carrying any images that were attached to it.
            if limitResumeSpec == nil, privacyReadySuppressionGeneration != generation,
               let resend = pendingResend, !resend.isEmpty {
                let automaticReason = pendingResendAutomaticReason
                let resendAuthorship = pendingResendAuthorship
                pendingResend = nil
                let roadmapRef = pendingResendRoadmapRef
                pendingResendRoadmapRef = nil
                let imgs = pendingImages
                pendingImages = []
                let routed = pendingTierResend
                pendingTierResend = false
                let routedWire = pendingTierWire
                pendingTierWire = nil
                send(resend, images: imgs, wire: routedWire, roadmapRef: roadmapRef,
                     tierRouted: routed, authorship: resendAuthorship, automaticReason: automaticReason)
            }
            if limitResumeSpec == nil, privacyReadySuppressionGeneration != generation, pendingHeldDispatch {
                let automaticReason = pendingHeldDispatchAutomaticReason
                pendingHeldDispatch = false
                dispatchHeldSends(automaticReason: automaticReason)
            }
            // A prior quit may have persisted unsent/held text for this
            // exact pane+agent (mission m-1066c30f); this session is now
            // genuinely live, so restore it per ChatLifecyclePrefs
            // .resumeUnsent. No-ops when nothing was persisted, or when
            // something from THIS session (above) already claimed the slot.
            if limitResumeSpec == nil, privacyReadySuppressionGeneration != generation {
                applyRestoredUnsentIfAny()
            }
            // A crash (kill -9 / OS-killed wedge / power loss) may have left
            // THIS exact lane's previous subprocess running as an orphan,
            // reconciled at this launch before any chat existed
            // (ChatProcessLedger). Surface that distinctly now that the
            // lane is live again; no-op when nothing was marked.
            applyInterruptedNoticeIfAny()
            if !restoreLimitResumeIfReady(armRestartContinuation: restartContinuationRequested),
               restartContinuationRequested {
                armRestartContinuationIfEligible(generation: restartContinuationGeneration)
            }
            recordRecoveryLine()
            LiveChatRelaunchRecovery.active?.observed(self)
        case "thinking":
            // Guard the @Published set: it fires objectWillChange on EVERY
            // assignment even when the value is unchanged, and this runs per
            // token. An unconditional `loading = false` here re-rendered the
            // whole ChatPaneView at the raw token rate (~45/s, a measured render
            // storm), bypassing scheduleRender's coalescing entirely.
            if loading { loading = false }
            if ev.historical ?? false {
                // A resumed session replays its thinking blocks (whole, one
                // event per block, never a token stream): keep them buffered
                // like every other historical row until `ready` reconciles the
                // replay. Flushing here grew a 92-row live preload to 165 rows
                // before ready on 2026-09-29, appending old replay after the
                // live tail and making the newest answer appear to disappear.
                if let t = ev.text, !t.isEmpty {
                    appendHistory(ChatMessage(role: "thinking",
                                              text: readableThinkingText(t),
                                              timestamp: parseEventTS(ev.ts),
                                              historical: true))
                }
            } else {
                flushHistory()
                if let t = ev.text { providerTurnOpen = true; appendThinking(t); scheduleRender(); noteFirstOutput() }
            }
        case "delta":
            if apiRetryNotice != nil, let text = ev.text, !text.isEmpty { apiRetryNotice = nil }
            if loading { loading = false }
            flushHistory()
            commitThinking()
            if let t = ev.text { providerTurnOpen = true; streamingBuf += t; scheduleRender() }
            noteFirstOutput()
        case "message":
            if let continuity = Self.cacheContinuity(reason: ev.continuityReason, ts: ev.ts) {
                cacheContinuity = continuity
            }
            let role = ev.role ?? "assistant"
            let text = Self.cleanChatText(ev.text ?? "")
            let historical = ev.historical ?? false
            guard !text.isEmpty else { break }
            if role == "assistant", !historical { apiRetryNotice = nil }
            if role == "system" || role == "assistant", !historical,
               let waited = ApprovalAttention.waitedDuration(inChatLine: text), !registryProject.isEmpty {
                let privacy = PrivacyModePrefs.effective(project: registryProject, paneKey: registryPreferenceKey)
                ExpiredApprovalLedger.shared.record(
                    project: registryProject, waited: waited, id: ev.confirmID,
                    preferenceKey: registryPreferenceKey.isEmpty ? nil : registryPreferenceKey,
                    preview: ApprovalAttention.expiredPreview(ev.toolInput, privacy: privacy))
            }
            // Replayed messages carry their ORIGINAL transcript ts;
            // live ones the proxy's emit ts. Fall back to now.
            let ts = historical ? parseHistoricalTS(ev.ts) : parseEventTS(ev.ts)
            if historical {
                // Buffer — don't mutate @Published per line. Bounded (see
                // appendHistory): a resumed session's full replay is dropped to
                // a rolling window.
                appendHistory(
                    ChatMessage(role: role, text: text, timestamp: ts, historical: true))
            } else {
                flushHistory()
                // Dedupe the proxy's per-SESSION-START system disclosures (the
                // "elevated approval ON ..." / "interactive approval
                // unavailable ..." banners): the pane restarts the proxy on
                // every project switch, so without this the SAME banner stacked
                // once per switch -- "why do I keep seeing the elevated
                // approval message". One disclosure stays; repeats drop.
                if role == "system",
                   (liveBuf.last(where: { $0.role == "system" })
                       ?? messages.last(where: { $0.role == "system" }))?.text == text {
                    break
                }
                // SESSION-START disclosures -- the large-session warning and the
                // re-seed ledger line -- are emitted by the proxy on EVERY spawn,
                // and this pane respawns far more often than a user would guess:
                // a model/effort switch, a tier-routing hop, an account switch, a
                // relaunch each re-resume the same transcript. The last-system-
                // line dedupe above misses them (other lines land in between),
                // so a 64 MB session showed the warning on nearly every turn
                // (owner 2026-09-27: "way too excessive"). Show each kind ONCE
                // per transcript: a kept-across-restart transcript still holds
                // the earlier copy, a cleared one starts fresh and shows it again.
                if role == "system", let key = Self.sessionStartDisclosureKey(text),
                   messages.contains(where: { $0.role == "system" && Self.sessionStartDisclosureKey($0.text) == key })
                   || liveBuf.contains(where: { $0.role == "system" && Self.sessionStartDisclosureKey($0.text) == key }) {
                    break
                }
                // A provider limit line is the hold's business, not a bubble
                // per attempt: the FIRST one stays in the transcript (it is
                // what the model said), repeats only bump the hold's counter.
                if role == "assistant", ChatCapacityError.kind(text) != nil,
                   let last = liveBuf.last(where: { $0.role == "assistant" })
                       ?? messages.last(where: { $0.role == "assistant" }),
                   ChatCapacityError.kind(last.text) != nil {
                    quotaHold?.hits += 1
                    break
                }
                if role == "assistant" { if !historical { providerTurnOpen = true }; commitThinking() }
                let row = ChatMessage(role: role, text: text, timestamp: ts)
                liveBuf.append(row)
                if role == "assistant", busy { latestTurnReplyForInfo = row.id }
                // Message events are 1-2 per turn (never the burst source --
                // that's tools), so they commit SYNCHRONOUSLY: through the
                // buffer to preserve ordering after coalesced tool rows, then
                // an immediate flush so the paint-immediately contract holds.
                if role == "assistant" { streamingBuf = "" }
                flushRender()
            }
        case "tool":
            guard let tool = ev.tool, !tool.isEmpty else { break }
            let hist = ev.historical ?? false
            // Count LIVE tool uses in this turn (not historical replay) so
            // auto-continue can tell a working turn from a talk-only one.
            if !hist { turnToolUses += 1; providerTurnOpen = true }
            let tid = ev.toolID ?? ""
            var m = ChatMessage(
                role: "tool", text: "", historical: hist,
                toolID: tid, toolName: tool, toolInput: ev.toolInput ?? "",
                filePath: ev.filePath ?? "")
            // Maintain the "files touched this session" list. Record LIVE tool
            // events incrementally (cheap, one file per turn, storm-safe). For
            // HISTORICAL replay, do NOT record per-event: that published
            // filesTouched on nearly every replayed event (re-storming the exact
            // replay this fix de-storms) AND grew unbounded past the 500-row
            // clamp. Historical rows are folded in ONCE via rebuildFilesTouched
            // after the replay settles (flushHistory / reconcileHistory), so the
            // list stays bounded + identical regardless of cache-vs-replay path.
            if !hist, !m.filePath.isEmpty { recordTouchedFile(m.filePath, tool: tool) }
            // Out-of-order safety: a standalone orphan result for this
            // id may already sit in EITHER list (a live result before
            // the historical replay of its own call, or vice versa).
            // Fold it in and drop the orphan, wherever it is, so the
            // call row never stays a permanent spinner.
            let adopt: (inout [ChatMessage]) -> Bool = { list in
                if !tid.isEmpty, let i = list.lastIndex(where: {
                    $0.isOrphanResult && $0.toolID == tid
                }) {
                    m.toolResult = list[i].toolResult
                    m.toolError = list[i].toolError
                    m.failureKind = list[i].failureKind
                    m.toolImages = list[i].toolImages
                    list.remove(at: i)
                    return true
                }
                return false
            }
            if !adopt(&historyBuffer), !adopt(&liveBuf) {
                // NOT adopt(&messages): Swift `inout` on an @Observable tracked
                // property is a get+SET round-trip, so the probe PUBLISHED
                // `messages` on every live tool event even when no orphan
                // matched -- silently defeating the coalescer (RenderWatch
                // still saw 44x/s burst seconds). Search read-only; mutate the
                // tracked array only on an actual hit.
                if !tid.isEmpty, let i = messages.lastIndex(where: {
                    $0.isOrphanResult && $0.toolID == tid
                }) {
                    m.toolResult = messages[i].toolResult
                    m.toolError = messages[i].toolError
                    m.failureKind = messages[i].failureKind
                    m.toolImages = messages[i].toolImages
                    messages.remove(at: i)
                }
            }
            if hist {
                appendHistory(m)  // batched + bounded like other history
            } else {
                flushHistory()
                commitThinking()  // reasoning that preceded this tool call
                liveBuf.append(m)
                noteFirstOutput()
                scheduleRender()  // coalesced: commits on the render tick
            }
        case "tool_progress":
            // Live sub-agent progress for a running Agent call. Search read-only
            // (an inout probe on `messages` would publish per event); mutate only
            // on a hit, and only when the text changed.
            guard ev.historical != true, let id = ev.toolID, !id.isEmpty else { break }
            let line = [ev.tool ?? "", ev.text ?? ""].filter { !$0.isEmpty }.joined(separator: ": ")
            guard !line.isEmpty else { break }
            if let i = liveBuf.lastIndex(where: { $0.role == "tool" && $0.toolID == id && $0.toolResult == nil }) {
                liveBuf[i].toolProgress = line
                scheduleRender()
            } else if let i = messages.lastIndex(where: { $0.role == "tool" && $0.toolID == id && $0.toolResult == nil }),
                      messages[i].toolProgress != line {
                messages[i].toolProgress = line
            }
        case "tool_result":
            if !(ev.historical ?? false) { providerTurnOpen = true }
            attachToolResult(
                id: ev.toolID ?? "", text: ev.text ?? "",
                isError: ev.toolError ?? false,
                failureKind: ev.failureKind ?? "",
                images: ev.images ?? [],
                historical: ev.historical ?? false)
        case "confirm":
            // Only pop the approval card for a LIVE confirm. A REPLAYED
            // (historical) confirm -- e.g. switching projects resumes the
            // session and the transcript replays a past elevated-tool approval
            // -- must NOT re-present the card, which read as "the elevated
            // approval prompt keeps reappearing every time I switch projects".
            // Mirrors the same guard the `plan` case already applies.
            if ev.historical != true, let id = ev.confirmID, !id.isEmpty {
                flushHistory()
                mcpSubmittingID = nil
                pendingConfirm = PendingConfirm(
                    id: id,
                    tool: ev.tool ?? "tool",
                    preview: ev.toolInput ?? "",
                    diff: ev.diff ?? "",
                    pattern: ev.pattern ?? "",
                    elevated: ev.elevated ?? false,
                    elevatedNote: ev.elevatedNote ?? "",
                    floor: ev.floor ?? false,
                    floorNote: ev.floorNote ?? "",
                    elicitation: ev.elicitation,
                    approvalSource: ev.approvalSource,
                    approvalReason: ev.approvalReason)
            }
        case "confirm_resolved":
            if ev.historical != true, pendingConfirm?.id == ev.confirmID { pendingConfirm = nil; mcpSubmittingID = nil }
        case "plan":
            // Only surface a LIVE plan card. A REPLAYED (historical) ExitPlanMode
            // -- e.g. when switching to "Full auto" restarts + resumes the session
            // (chatKey includes mode) and the transcript replays the last plan --
            // must NOT re-pop the "Plan ready" card, which read as "switching to
            // full auto presented a plan again".
            if ev.historical != true,
               let p = ev.text, !p.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                flushHistory()
                pendingPlan = p
            }
        case "usage":
            tokenUsageReported = ev.usageReported ?? (ev.promptTokens != nil || ev.outputTokens != nil)
            promptTokens = ev.promptTokens ?? 0
            outputTokens = ev.outputTokens ?? 0
        case "result":
            apiRetryNotice = nil
            providerTurnOpen = false; ownerInterruptedTurn = false
            modelFallbackUsedThisTurn = false
            accountSwitchEpisode = AccountSwitchEpisode() // a completed turn ends the episode
            noteTurnCompleted(outputChars: (ev.text ?? "").count + streamingBuf.count)
            contextOverflowRetries = 0  // a completed turn earns a fresh retry budget
            probeOnTurnCompleted()
            // Owner report (2026-10-28 screenshot): a prior turn-failure
            // banner ("Codex turn failed: ...") stayed visible with its
            // Agent-setup/Reconnect buttons through several LATER, visibly
            // successful turns in the same session. `result` is this wire
            // protocol's one unconditional "the turn completed, not
            // errored" signal (failures route through the separate `error`
            // case above, never this one), so a completed turn is always
            // proof the stale error no longer describes reality. quotaHold
            // is deliberately NOT touched here -- it tracks messages
            // actually held for a known reset and must only clear via its
            // own explicit release, never a coincidental unrelated result.
            lastError = nil
            if isMentionTurn, let sid = ev.sessionID, !sid.isEmpty {
                guard admitReportedSession(sid) else { return }
                sessionID = sid
            }
            // SALVAGE STREAMED TEXT THAT NO `message` EVENT EVER COMMITTED.
            //
            // claude ends a turn with a final non-delta `message` carrying the
            // full assistant text; the deltas are only for live painting, and
            // that handler clears streamingBuf -- so for claude this is a no-op.
            // GEMINI DOES NOT. Verified live against gemini-cli 0.58
            // (2026-09-07, the first live verification of that adapter -- the
            // 0.44 attempt was 429-blocked): every assistant event arrives
            // `delta:true` and no consolidated message is ever sent. The old
            // code then cleared streamingBuf here, so a gemini turn STREAMED
            // its reply into the transcript and lost it the moment the turn
            // ended.
            //
            // Committing the remainder fixes the CLASS -- any agent that
            // streams without a final message -- rather than special-casing
            // gemini. Safe by construction: an agent that does send the final
            // message has already emptied this buffer.
            let tail = Self.cleanChatText(streamingBuf)
            if !tail.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                let row = ChatMessage(role: "assistant", text: tail, timestamp: parseEventTS(ev.ts))
                liveBuf.append(row)
                latestTurnReplyForInfo = row.id
            }
            commitLive()  // the turn is over: settle the transcript before the summary state lands
            recordMessageInfoResult(ev)
            if let c = ev.costUSD { costUSD = c }
            tokenUsageReported = ev.usageReported ?? (ev.promptTokens != nil || ev.outputTokens != nil)
            if ev.usageReported != nil { promptTokens = ev.promptTokens ?? 0; outputTokens = ev.outputTokens ?? 0 }
            if let p = ev.promptTokens { promptTokens = p }
            if let o = ev.outputTokens { outputTokens = o }
            if let w = ev.contextWindow, w > 0 { contextWindow = w }
            // The proxy attaches Gemini's session ID only to a successful
            // result event. At this point the turn completed and its local
            // transcript is durable, so it is safe to make the ID resumable.
            if lastStartArgs?.agent == "gemini",
               let sid = ev.sessionID ?? sessionID, !sid.isEmpty,
               recordCheckScope(sessionID: sid, provider: "gemini") {
                ChatLiveSessionPrefs.set(sid, for: startedProject, agent: "gemini",
                                         preferenceKey: sessionPreferenceKey)
                GeminiPendingSessionPrefs.clear(for: startedProject, preferenceKey: sessionPreferenceKey)
            }
            streamingBuf = ""; thinkingBuf = ""; flushRender()
            busy = false
            pendingConfirm = nil
            clearSteering()  // the running turn consumed any mid-turn message
            // The safety system flagged/declined this turn. Surface the
            // flagged prompt (the last user message) so the view can offer
            // -- or auto-trigger -- a retry on a different model.
            if ev.flagged == true {
                let lastUserMessage = messages.last(where: { $0.role == "user" })
                let lastUser = lastUserMessage.map {
                    ChatAutomaticReason.payloadBody($0.text, known: $0.automaticReason)
                } ?? ""
                flaggedTurn = FlaggedTurn(text: lastUser, reason: ev.stopReason ?? "refusal",
                    automaticReason: messages.last(where: { $0.role == "user" })?.automaticReason)
            }
            let completedAssistant = Self.completedAssistantMessage(in: messages)
            completeAutoOutcome(toolUses: turnToolUses)
            advanceQueue()
            // A turn just completed. If auto-continue is armed, keep the
            // session going (bounded); otherwise offer tap-to-send replies to
            // what the agent said. Both are skipped if more turns are queued
            // (advanceQueue set busy back to true -- a fresh turn supersedes).
            if !busy && !isMentionTurn {
                let didWork = turnToolUses > 0
                recordAutoResult(toolUses: turnToolUses)
                turnToolUses = 0 // boundary: reset for the next turn
                if !maybeAutoContinue(turnDidWork: didWork) {
                    scheduleSmartReplies()
                    // Publish only the final visible response for this manual
                    // turn. Queued and auto-continued work stays silent until
                    // the chain settles, and a flagged refusal keeps its
                    // dedicated diagnostic surface instead of being read as a
                    // normal answer.
                    if ev.flagged != true, let completedAssistant,
                       completedAssistant.id != completedResponseMessageID {
                        completedResponseMessageID = completedAssistant.id
                        completedResponseText = completedAssistant.text
                        completedResponseSerial &+= 1
                    }
                }
            }
        case "reconnecting":
            // A Transient failure (DNS/connection/timeout/5xx) is being
            // recovered -- the Go proxy is backing off before it respawns
            // claude to resume THIS session. No process/session teardown
            // here (contrast quotaHold): nothing to stop(), nothing queued
            // to freeze. Just show an honest, non-alarming state; the
            // Go side either reconnects (any later event clears this, see
            // handle(_:)'s guard) or gives up after its own bound (an
            // ordinary `error` event, Transient=true, with the attempt
            // count named in its text).
            let attempt = ev.attempt ?? 1
            lastError = nil
            reconnectStatus = ReconnectStatus(
                reason: ev.message ?? "Connection lost",
                attempt: attempt,
                maxAttempts: ev.maxAttempts ?? attempt,
                retryAt: Date().addingTimeInterval(Double(ev.retryInSeconds ?? 0)),
                generation: ev.reconnectGeneration ?? "")
        case "refusal":
            // Claude declined the turn. Their message is deliberately
            // generic, so the proxy recorded what commandem actually sent;
            // enrich (or create) the flag banner with it so the user gets
            // named next steps instead of a wall. Arrives alongside the
            // result/error, which handles the turn-terminal bookkeeping.
            let lastUserMessage = messages.last(where: { $0.role == "user" })
            let lastUser = lastUserMessage.map {
                ChatAutomaticReason.payloadBody($0.text, known: $0.automaticReason)
            } ?? ""
            flaggedTurn = FlaggedTurn(
                text: flaggedTurn?.text.isEmpty == false ? flaggedTurn!.text : lastUser,
                reason: ev.stopReason ?? "refusal",
                diagnosticPath: ev.refusalPath,
                seedInjected: ev.seedInjected ?? false,
                resumedSession: ev.resumed,
                detail: ev.message,
                automaticReason: flaggedTurn?.automaticReason ?? messages.last(where: { $0.role == "user" })?.automaticReason)
            // A refusal is not an ordinary error: the banner IS the surface.
            // Leaving lastError set too would show the raw API text under it.
            lastError = nil
        case "error":
            apiRetryNotice = nil
            if ev.errorClass == ChatErrorClassVocab.blockedSend.rawValue, restoreDeclinedImageTurn() { break }
            if handleModelLimit(raw: ev.message ?? "") { break }
            noteTurnErrored(ev.message ?? "")
            // A refusal already routed to the banner above; don't also show
            // the generic notice as a red error row.
            if flaggedTurn?.diagnosticPath != nil,
               ChatRefusalDetector.isUsagePolicyRefusal(ev.message ?? "") {
                loading = false
                streamingBuf = ""; thinkingBuf = ""; flushRender()
                busy = false
                pendingConfirm = nil
                clearSteering()
                advanceQueue()
                break
            }
            let raw = ev.message ?? "chat error"
            if ChatCapacityError.isContextOverflow(raw), busy,
               contextOverflowRetries < Self.maxContextOverflowRetries,
               let args = lastStartArgs,
               let retryMessage = messages.last(where: { $0.role == "user" && !$0.queued }),
               !retryMessage.text.isEmpty {
                // See contextOverflowRetries' doc comment above: retry ONCE via
                // a full respawn with noSeed, so the retry is guaranteed lean
                // rather than luckily lean (what happened live pre-fix, when a
                // plain resend only worked because the server-side seed
                // hand-off had already been drained by the failed attempt).
                contextOverflowRetries += 1
                loading = false
                streamingBuf = ""; thinkingBuf = ""; flushRender()
                busy = false
                pendingConfirm = nil
                clearSteering()
                messages.append(ChatMessage(role: "system",
                    text: "This reply's context was too large to send. Retrying once with the invisible resume context trimmed."))
                pendingResend = ChatAutomaticReason.payloadBody(retryMessage.text, known: retryMessage.automaticReason)
                pendingResendAutomaticReason = .contextRetry
                if process != nil { stop() }
                start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
                      resume: sessionID, model: args.model, effort: args.effort,
                      agent: args.agent, account: args.account,
                      workbench: args.workbench, noSeed: true, privacyMode: args.privacyMode)
                break  // NOT advanceQueue: the retry itself is the next turn
            }
            if let kind = ChatCapacityError.kind(raw) {
                // Capture BEFORE clearing: `busy` is true here exactly when
                // this error terminated a turn that was actively running
                // (not one merely queued behind it), i.e. the limit cut off
                // a reply mid-flight. enterQuotaHold needs that to decide
                // whether there is an interrupted reply to resume at reset.
                //
                // A turn claude started itself (task notifications from
                // background agents) is open without busy: count live provider
                // output as mid-turn too (tier A). A live limit error on a
                // connected chat with nothing open and no hold yet is also one
                // (tier B, zero output). An owner Stop is neither.
                let wasBusy = busy
                let turnOpen = providerTurnOpen
                let ownerStopped = ownerInterruptedTurn
                let zeroOutput = !wasBusy && !turnOpen && connected && quotaHold == nil
                    && !(ev.historical ?? false)
                let midTurn = !ownerStopped && (wasBusy || turnOpen || zeroOutput)
                let origin: String? = (!wasBusy && midTurn) ? (turnOpen ? "turn_open" : "zero_output") : nil
                loading = false
                streamingBuf = ""; thinkingBuf = ""; flushRender()
                busy = false
                providerTurnOpen = false; ownerInterruptedTurn = false
                pendingConfirm = nil
                clearSteering()
                enterQuotaHold(kind: kind, raw: raw, midTurn: midTurn, busyAtHit: wasBusy,
                               turnOpen: turnOpen, selfStarted: origin, ownerInterrupt: ownerStopped)
                break  // NOT advanceQueue: nothing may drain into the limit
            }
            if let invalid = invalidModelSelectionState(raw: raw) {
                commitLive()
                if let idx = messages.lastIndex(where: { $0.role == "user" && !$0.historical }) {
                    messages[idx].notSent = true
                    messages[idx].queued = false
                    modelLimitRefusedID = messages[idx].id
                    if let turn = sentTurns[messages[idx].id] {
                        modelLimitSent = (messages[idx].id, turn)
                    }
                }
                modelLimit = invalid
            }
            else if let named = namedModelError(raw: raw) { modelLimit = named }
            lastError = ChatCapacityError.message(raw)
            lastErrorClass = ev.errorClass.flatMap(ChatErrorClassVocab.init(rawValue:))
            if !(ev.historical ?? false) { recordFailureLine(ChatCapacityError.message(raw)) }
            loading = false
            streamingBuf = ""; thinkingBuf = ""; flushRender()
            busy = false
            pendingConfirm = nil
            clearSteering()
            advanceQueue()  // turn-terminal too: proxy frees the next
            probeOnTurnError(raw)
        case "queued":
            // Authoritative signal from the proxy; the queued bubble
            // state is driven locally (send-while-busy + advanceQueue,
            // which mirror the proxy's 1-turn-per-completion release
            // exactly), so this is intentionally a no-op - reacting
            // here too would double-count.
            break
        case "accepted_mid_turn":
            // Delivery into the running turn, not merely an stdin write.
            // Codex names the matching bubble; legacy Claude events remain
            // positional. An old proxy never emits Codex acceptance, so
            // that bubble retains its queued treatment.
            markDeliveredMidTurn(messageID: ev.userMessageID)
        case "steer_queued":
            // The provider declined to take this correction into the running
            // turn; the proxy keeps it for the NEXT turn. Not delivered yet.
            if let raw = ev.userMessageID, let id = UUID(uuidString: raw) {
                resolveProviderConfirmation(id, false)
            }
        case "steer_failed":
            holdUnconfirmedSteering(messageID: ev.userMessageID, explanation: ev.message)
        case "sidecar_start":
            // Phase 30: the proxy spun up the one-shot sidecar agent for
            // this id. Flip the bubble from "queued to ask" to an active
            // pending spinner. (A missing start before a result is
            // tolerated -- markSidecar sets started too.)
            if let id = ev.sidecarID, !id.isEmpty,
               let i = messages.firstIndex(where: {
                   $0.role == "sidecar" && $0.sidecarID == id }) {
                messages[i].sidecarStarted = true
            }
        case "model_set", "model_set_failed":
            if ev.event == "model_set_failed" {
                ChatTrace.note("TIER-LIVE-SWITCH-FAILED \(traceProject) model=\(ev.model ?? "?") reason=\(ev.message ?? "?")")
            }
            if let id = ev.sidecarID, !id.isEmpty {
                resolveModelSwitch(id, ok: ev.event == "model_set")
            }
        case "sidecar_result":
            if let id = ev.sidecarID, !id.isEmpty {
                markSidecar(id, answer: ev.text ?? "", isError: false)
            }
        case "sidecar_error":
            // Includes the "busy" refusal (a third in-flight sidecar):
            // surfaced INLINE on the bubble, not as an alert.
            if let id = ev.sidecarID, !id.isEmpty {
                markSidecar(id, answer: ev.message ?? "sidecar failed", isError: true)
            }
        case "notice":
            if ev.noticeCategory == ChatAPIRetryVocab.noticeCategory.rawValue {
                if ev.historical != true, let text = ev.text, !text.isEmpty {
                    apiRetryNotice = text
                }
                break
            }
            // Informational only: never touches busy/loading or the queue.
            // The proxy's drift alarm used to arrive as "error", which ended
            // the turn locally while claude was still working.
            if let t = ev.text ?? ev.message, !t.isEmpty {
                noteYOLONotice(t)
                noticeOccurrence = ChatNoticeOccurrence(text: t, category: ev.noticeCategory)
            }
        case "ratelimit":
            guard let st = ev.rateStatus, !st.isEmpty else { break }
            rateLimit = RateLimit(
                status: st,
                type: ev.rateType ?? "",
                resetsAt: ev.resetsAt.flatMap { eventTSFormatter.date(from: $0) },
                overage: ev.overage ?? false)
            if st == "rejected", busy || providerTurnOpen || quotaHold?.midTurn == true {
                let wasBusy = busy
                let turnOpen = providerTurnOpen
                let ownerStopped = ownerInterruptedTurn
                let interrupted = !ownerStopped && (busy || turnOpen || quotaHold?.midTurn == true)
                loading = false
                streamingBuf = ""; thinkingBuf = ""; flushRender()
                busy = false
                providerTurnOpen = false; ownerInterruptedTurn = false
                pendingConfirm = nil
                clearSteering()
                enterQuotaHold(kind: .limit, raw: "Provider usage limit reached.", midTurn: interrupted,
                               busyAtHit: wasBusy, turnOpen: turnOpen,
                               selfStarted: (!wasBusy && turnOpen) ? "turn_open" : nil, ownerInterrupt: ownerStopped)
            }
        default:
            break
        }
    }

    // flushHistory applies the buffered replayed transcript in a
    // single @Published mutation — one body update, one scroll to
    // bottom — instead of an append (and scroll) per historical line.
    // Normally driven by the `ready` event; also called on first live
    // content, and on a timed fallback so an OLDER `commandem` binary
    // (no `ready` — the app shells a separately-installed CLI) can't
    // strand a resumed transcript invisibly.
    func flushHistory() {
        guard !historyBuffer.isEmpty else { return }
        messages.append(contentsOf: historyBuffer)
        historyBuffer.removeAll()
        boundMessages()
        // Recompute the files list ONCE from the final bounded transcript, so it
        // matches the ≤500-row window (not the unbounded per-event replay) and is
        // identical whether the session opened via cache-preload or fresh replay.
        // A no-op during live streaming (historyBuffer is empty then), so live
        // incremental records aren't clobbered.
        rebuildFilesTouched(from: messages)
    }

    // boundMessages caps the retained transcript to the same rolling window as
    // the replay buffer. Display-only (claude keeps full context); keeps a
    // resumed OR a very long active session from growing memory without limit.
    private func boundMessages() {
        // Fires ONCE per flush, so it trims TIGHT to the cap (no amortization
        // slack, unlike the per-append buffer trim) -- the final retained count
        // is exactly bounded.
        if messages.count > Self.maxRetainedHistory {
            messages.removeFirst(messages.count - Self.maxRetainedHistory)
            historyTruncated = true
        }
    }

    // prepareTranscriptForStart is the transcript half of start(): decide
    // whether this (re)start KEEPS the on-screen transcript or clears it, reset
    // the replay buffers either way, and arm preloadedSID so reconcileHistory
    // treats the incoming replay as authoritative-when-nonempty.
    //
    // KEPT-ACROSS-RESTART (field trace, chat_events.log 2026-08-09:
    //   17:02:38Z CLEARED demo-capstone resume=@latest msgs=70
    // -- a deferred model switch applied on send restarted the proxy and the
    // unconditional removeAll blanked a 70-message transcript for the ~3s
    // replay window). The RECONCILE side was made atomic long ago (an empty
    // replay never wipes; a replacement never transits through empty); this
    // closes the START side, the same symptom through a different door: a
    // restart that RESUMES keeps the existing transcript as the preview and
    // hands it to that same machinery, so the replay swaps in atomically
    // instead of blanking first. Precedence:
    //  - resuming with the CURRENT transcript on screen -> KEEP it (best
    //    available preview; covers @latest, an explicit same-session id, and a
    //    rewind/branch restart whose new id has no cache yet -- there the
    //    atomic REPLACE truncates it when the replay lands).
    //  - resuming a DIFFERENT conversation that HAS a cached transcript (the
    //    session picker) -> that cache is the truthful preview; it still wins.
    //  - a FRESH start (resume nil/empty, the .fresh pick) or a FORK -> clear,
    //    as before: those genuinely begin a new conversation.
    func prepareTranscriptForStart(resume: String?, fork: Bool, project: String, sameProvider: Bool = true,
                                   accountSwitch: Bool = false) {
        if let preload = startupHistoryBinding {
            let value = preload.candidate
            let exact = !fork && resume == value.session && lastStartArgs.map {
                $0.project == value.project && $0.agent == value.provider && $0.account == value.account
                    && $0.workbench == value.workbench && $0.privacyMode == .standard
            } == true
            startupHistoryBinding = nil
            if !exact { messages.removeAll(); preloadedSID = nil }
        }
        let priorSID = sessionID
        let resuming = !fork && (resume?.isEmpty == false)
        // The picked-a-different-conversation case: an explicit resume id that
        // is not the live session and has its own cached rows.
        let pickedCached = resuming && resume != "@latest" && resume != priorSID
            && ChatTranscriptCache.get(resume!) != nil
        let keepAcrossRestart = sameProvider && resuming && !messages.isEmpty && !pickedCached
            && (priorSID == nil || resume == priorSID || resume == "@latest")
        // Switching Profile (account) keeps the visible rows until the new
        // account's history is admitted; 2026-11-19 a switch to an account with
        // no matching history blanked a live chat that looked like data loss.
        // Never when the owner picked another conversation or forked.
        let carryRestart = restartCarryPending
        restartCarryPending = false
        let keepAcrossAccountSwitch = ((accountSwitch && sameProvider) || carryRestart) && !fork && !messages.isEmpty
            && !pickedCached && !keepAcrossRestart
        // A restart that CONTINUES the conversation already live in this
        // process (a model/mode/Profile switch, a capacity retry) must never
        // let its replay discard what is on screen: nothing new can be in it
        // (a message sent with the restart is delivered AFTER ready). Named
        // 2026-09-26 by the call-site trace: via=ChatActions.swift:111
        // (restartOnCurrentSettings) REPLACED preload=93 with replay=5,
        // sameSession=false -- the resume replayed a short, non-overlapping
        // tail and the pane emptied mid-conversation. A rewind or a picked
        // session resumes a DIFFERENT id and is unaffected.
        continuingLiveSession = keepAcrossRestart && priorSID?.isEmpty == false
            && (resume == priorSID || resume == "@latest")
        if keepAcrossRestart {
            NSLog("commandem-chat: transcript kept across restart for %@ (resume=%@, %d msgs)",
                  project, resume ?? "?", messages.count)
            ChatTrace.note("KEPT-ACROSS-RESTART \(project) resume=\(resume ?? "?") msgs=\(messages.count) via=\(lastStartCaller)")
        } else if keepAcrossAccountSwitch {
            ChatTrace.note("KEPT-ACROSS-ACCOUNT-SWITCH \(project) resume=\(resume ?? "<fresh>") msgs=\(messages.count) via=\(lastStartCaller)")
        } else {
            // Vanish breadcrumb: every path that can blank a visible transcript
            // names itself (2026-07-26 field report: "the chat disappeared for
            // a while then came back" with no user action -- the cause was not
            // reproducible from theory, so each clear logs; read via
            // `log show --process Commandem` or Console).
            if !messages.isEmpty {
                NSLog("commandem-chat: transcript cleared for %@ (start/restart, resume=%@, %d msgs)",
                      project, resume ?? "<fresh>", messages.count)
                ChatTrace.note("CLEARED \(project) resume=\(resume ?? "<fresh>") msgs=\(messages.count) via=\(lastStartCaller)")
            }
            messages.removeAll()
            filesTouched = []  // rebuilt below if a cached transcript is restored
            // The truncation flag resets ONLY on a clear (sticky across restarts
            // it falsely bannered a fresh fully-loaded session); on a KEPT
            // transcript it still describes the rows on screen.
            historyTruncated = false
        }
        // Reset the replay buffers on EVERY (re)start, kept or cleared (torn
        // replay protection): a stop() mid-replay leaves rows in historyBuffer/
        // liveBuf that a later flush would materialize into the NEW session.
        historyBuffer.removeAll()
        liveBuf.removeAll()
        sessionID = nil
        preloadedSID = nil
        discardLateHistoricalReplay = false // fresh restart earns a fresh replay
        sessionEvidenceID = UUID().uuidString
        if keepAcrossRestart || keepAcrossAccountSwitch {
            // Arm the preload with the most truthful id for the INCOMING
            // replay: the explicit resume target, else the prior session id (an
            // "@latest" restart resumes this same session). The bare "@latest"
            // fallback is safe: reconcileHistory prefers the live sessionID for
            // its cache write and refuses to key the alias, so one project's
            // transcript can never be handed to another project's @latest.
            if let r = resume, r != "@latest" {
                preloadedSID = r
            } else if let p = priorSID, !p.isEmpty {
                preloadedSID = p
            } else {
                preloadedSID = resume
            }
        } else if let resume, !resume.isEmpty, !fork,
                  let cached = ChatTranscriptCache.get(resume) {
            // Show a CACHED transcript INSTANTLY while the proxy spawns (fills
            // the blank pane during claude's ~1-2s startup -- the loading
            // spinner is gated on messages.isEmpty, so a non-empty preload
            // skips it). Only an explicit resume id can hit; the replay
            // reconciles it on `ready` (kept if identical -> no flicker,
            // replaced if the session changed).
            // Bound the restored transcript the same way replay is bounded: the
            // last maxRetainedHistory rows, each text-capped, so restoring a big
            // cached session can't re-trigger the materialization blow-up.
            let trimmed = cached.count > Self.maxRetainedHistory
                ? Array(cached.suffix(Self.maxRetainedHistory)) : cached
            let bounded = trimmed.map(Self.boundHistorical)
            messages = bounded
            if bounded.count < cached.count { historyTruncated = true }
            rebuildFilesTouched(from: bounded)  // keep the files list in sync with a restored transcript
            preloadedSID = resume
        }
        if let args = lastStartArgs, ["codex", "claude"].contains(args.agent),
           !args.privacyMode.usesEphemeralRetention {
            historyReplay.begin(generation: generation,
                context: .init(project: args.project, provider: args.agent, account: args.account),
                priorMessages: messages)
        }
    }

    // reconcileHistory replaces flushHistory at the `ready` boundary. When we
    // pre-populated `messages` from the cache, the replay (historyBuffer) is
    // authoritative: if it MATCHES the preload we keep the cached messages (same
    // ids -> no re-diff, no flicker), else we replace with the fresh replay.
    // Either way the result is cached for the next open.
#if DEBUG
    /// XP-1: the real spawn-time bind (production ledger path, private test file).
    func bindLaneLedgerForTesting(process p: Process, project: String, agent: String,
                                  address: String, mode: String) {
        bindLaneLedger(process: p, project: project, agent: agent, address: address,
                       ephemeral: false, mode: mode)
    }

    // Attach an explicitly private binding while driving the real busy and
    // NDJSON handle paths. No process, provider, rendering or owner ledger is
    // needed. Existing sessionID is deliberately not seeded into the binding.
    func attachLaneLedgerForTesting(_ binding: ChatProcessLedger.Binding,
                                     ephemeral: Bool = false,
                                     now: @escaping () -> Date = Date.init) {
        attachLaneLedger(binding, ephemeral: ephemeral, now: now)
    }

    func setSmartReplyInputsForTesting(path: String, project: String,
                                      assistant: String, privacy: PrivacyMode = .standard) {
        commandemBinaryPath = path
        startedProject = project
        messages = [ChatMessage(role: "assistant", text: assistant)]
        setLastStartArgsForTesting(commandemPath: path, project: project, privacyMode: privacy)
    }

    func setPreloadedSIDForTesting(_ s: String?) { preloadedSID = s }
    func setHistoryBufferForTesting(_ b: [ChatMessage]) { historyBuffer = b }
    func setSessionIDForTesting(_ id: String?) { sessionID = id }
    /// Test seam: a user bubble with its remembered turn, as send() leaves it.
    @discardableResult
    func seedSentTurnForTesting(text: String, images: [String]) -> UUID {
        let bubble = ChatMessage(role: "user", text: text)
        messages.append(bubble)
        rememberSentTurn(bubble.id, SentTurn(text: text, images: images, wire: nil, roadmapRef: nil,
                                             auto: false, authorship: .unknown, automaticReason: nil))
        busy = true
        return bubble.id
    }
    // DEBUG-only relaunch capture input: sets actual queue facts, never sends,
    // starts a routing task, arms a timer, or calls a provider/CLI.
    func testSeedRelaunchQueueFacts(routing: Bool = false, routedQueue: Bool = false,
                                   armedHeld: Bool = false, limitBlocked: Bool = false,
                                   privacyBlocked: Bool = false, decisionDraft: Bool = false) {
        tierRoutingPending = routing
        tierRouteQueue = routedQueue ? [.init(text: "synthetic queued turn", images: [], wire: nil,
                                              roadmapRef: nil, force: false)] : []
        pendingHeldDispatch = armedHeld
        privacyReadySuppressionGeneration = privacyBlocked ? generation : nil
        limitResumeSpec = limitBlocked ? .init(project: "Synthetic", preferenceKey: "synthetic-tab",
            binding: .init(episode: "synthetic-episode", ownerAddress: "synthetic-owner", sessionID: "synthetic-session",
                           agent: "codex", account: "default", rejectedAt: "2026-11-13T00:00:00Z",
                           resetAt: "2026-11-13T00:01:00Z")) : nil
        if decisionDraft {
            let args = StartArgs(commandemPath: nil, project: "Synthetic", mode: "default", model: "default",
                effort: "", agent: "codex", account: "default", workbench: false, noSeed: false, privacyMode: .standard)
            let role = RolesSettingsPayload.RoleBinding(role: "super", agent: "codex", model: "default", source: "synthetic")
            pendingDemotionContext = .init(draft: "synthetic unaccepted draft", images: [], wire: nil,
                roadmapRef: nil, force: false, tier: "simple", superRow: role, worker: role,
                args: args, path: "/synthetic/not-executed", gen: generation)
        } else { pendingDemotionContext = nil }
    }
    var testRelaunchQueueFacts: (routing: Bool, queued: Int, armedHeld: Bool,
                                limitBlocked: Bool, privacyBlocked: Bool, decisionDraft: Bool) {
        (tierRoutingPending, tierRouteQueue.count, pendingHeldDispatch,
         limitResumeSpec != nil, privacyReadySuppressionGeneration == generation, pendingDemotionContext != nil)
    }

    var hasScheduledQuotaReleaseForTesting: Bool { holdReleaseItem != nil && wakeObserver != nil }
    func fireLimitResetForTesting() { fireHoldRelease() }
    func reconcileHistoryForTesting() { reconcileHistory() }
    // The real spawned process's pid, so a test can prove a tab move never
    // stops/restarts the provider (the design doc's "process remain attached
    // to that namespace" -- IPC continuity means the SAME pid throughout,
    // not a fresh one that merely resumed the same session).
    var processIdentifierForTesting: Int32? { process?.processIdentifier }
    // A nil commandemPath makes start() bail out at its own early guard
    // (sets `notice`, spawns nothing), so a test can exercise the
    // restart-with-resume path of releaseQuotaHold/resumeInterruptedTurn
    // synchronously with no real subprocess.
    /// Injects the same recall core with a suspended local reader for model
    /// lifecycle controls. It never changes the wrapper guard or starts a CLI.
    func setComposerRecallHistoryForTesting(_ history: ComposerRecallHistory) {
        composerRecallHistory = history
    }

    func setRequestedResumeForTesting(_ resume: String) {
        requestedResume = resume
    }

    func setLastStartArgsForTesting(commandemPath: String? = nil, project: String = "test-project",
                                     agent: String = "claude", privacyMode: PrivacyMode = .standard,
                                     account: String = "default") {
        lastStartArgs = StartArgs(commandemPath: commandemPath, project: project, mode: "default",
                                  model: "", effort: "", agent: agent, account: account,
                                  workbench: false, noSeed: false, privacyMode: privacyMode)
    }
#endif

    private func savedHistorySourceScope() -> ChatHistoryReplayCohort.Scope? {
        if let binding = startupHistoryBinding, !everStarted, !isRunning,
           ChatStartupHistory.isCurrent(binding.candidate) {
            let value = binding.candidate
            return .init(context: .init(project: value.project, provider: value.provider, account: value.account), session: value.session)
        }
        guard historyHelloMatches, let args = lastStartArgs, ["codex", "claude"].contains(args.agent),
              !args.privacyMode.usesEphemeralRetention else { return nil }
        let displaySession = args.agent == "claude" ? historyDisplaySession : sessionID
        guard let displaySession, !displaySession.isEmpty, displaySession != "@latest",
              args.agent != "claude" || sessionID == nil || sessionID == displaySession || historyDisplayIsFallback else { return nil }
        return .init(context: .init(project: args.project, provider: args.agent, account: args.account),
                     session: displaySession)
    }

    private func retireSavedHistory() {
        composerRecallHistory.retire()
        if let savedHistory, historyReplay.isAdmitted(savedHistory) {
            historyReuse = .init(scope: savedHistory.scope, messages: savedHistory.messages)
        }
        savedHistory = nil
        savedHistoryFailure = nil
        historyHelloMatches = false
        historyDisplaySession = nil
        historyDisplayIsFallback = false
        historyReplay.retire()
    }

    private func rejectSavedHistoryReplay() {
        historyReplay.observeUntypedHistorical(generation: generation)
        if savedHistory != nil { savedHistory = nil }
        if savedHistoryFailure == nil {
            savedHistoryFailure = "Saved history is unavailable for this replay. The live transcript is unchanged."
        }
    }

    private func consumeSavedHistoryEvent(_ event: ChatEvent) -> Bool {
        guard ["codex", "claude"].contains(lastStartArgs?.agent ?? ""), historyReplay.generation == generation else {
            if event.event == "history_page" { traceInitialHistory("REFUSED reason=inactive_generation_or_provider") }
            return false
        }
        if event.event == "history_page" {
            historyReplay.recordMetadata(event.historyPage, generation: generation)
            let metadata = event.historyPage?.metadata
            let hasMore = metadata.map { String($0.hasMore) } ?? "unknown"
            traceInitialHistory("METADATA envelope_valid=\(metadata != nil) has_more=\(hasMore) admission=pending")
            return true
        }
        if ["message", "history_activity"].contains(event.event), let row = event.historySourceRow {
            if let scope = savedHistorySourceScope(),
               let message = try? historyReplay.record(row, generation: generation,
                                                       scope: scope, existing: historyReuse) {
                appendHistory(message)
                return true
            }
            rejectSavedHistoryReplay()
            // Optional source admission cannot erase a valid display record.
            // Keep its neutral display subset without enabling the pager.
            if let message = try? ChatHistoryRows.message(row) {
                appendHistory(message)
                return true
            }
        }
        if event.historical == true { rejectSavedHistoryReplay() }
        return false
    }

    private func finishSavedHistoryReplay() -> String? {
        guard savedHistory == nil, historyReplay.generation == generation else { return nil }
        guard let scope = savedHistorySourceScope() else {
            // A conversation that never had a session (a new chat, on any
            // profile) has no history to admit. That is a skip, not a failure:
            // the old trace reported every fresh Claude chat as
            // HISTORY-INITIAL-FAILED. A session that was requested, or a hello
            // that did not match this tab, remains a failure and now says why.
            let sessionRequested = !(requestedResume ?? "").isEmpty
            if historyHelloMatches, !sessionRequested, (historyDisplaySession ?? "").isEmpty {
                traceInitialHistory("SKIPPED reason=no_session_to_show")
                return nil
            }
            traceInitialHistory("FAILED reason=source_scope_unavailable hello_matched=\(historyHelloMatches)"
                + " session_requested=\(sessionRequested)"
                + " account=\(String((lastStartArgs?.account ?? "none").prefix(64)).debugDescription)")
            return "source_scope_unavailable"
        }
        do {
            let projection = try historyReplay.finish(generation: generation, scope: scope)
            savedHistory = projection
            historyReuse = nil
            savedHistoryFailure = nil
            let conversations = projection.messages.filter { ["user", "assistant"].contains($0.role) }.count
            traceInitialHistory("ADMITTED rows=\(projection.messages.count) conversations=\(conversations) has_more=\(projection.metadata.hasMore)")
            return nil
        } catch {
            let reason: String
            switch error as? ChatHistoryReplayCohort.Rejection {
            case .scope: reason = "scope"
            case .metadata: reason = "metadata"
            case .repeatedMetadata: reason = "repeated_metadata"
            case .rows: reason = "rows"
            case .identities: reason = "identities"
            case .bytes: reason = "bytes"
            case .retired: reason = "retired"
            case .untypedHistory: reason = "untyped_history"
            case nil: reason = "projection"
            }
            traceInitialHistory("FAILED reason=" + reason)
            if savedHistoryFailure == nil {
                savedHistoryFailure = "Saved history is unavailable for this replay. The live transcript is unchanged."
            }
            return reason
        }
    }

    /// Call from an explicit native reading intent, not on every token/body.
    /// Existing buffers are committed in their normal order before capturing
    /// the source/local projection. This never mutates the paging cache.
    func savedHistoryLocalMessages() -> [ChatMessage]? {
        guard let savedHistory, historyReplay.isAdmitted(savedHistory),
              savedHistory.generation == generation,
              savedHistorySourceScope() == savedHistory.scope else { return nil }
        commitLive()
        return savedHistory.localMessages(currentMessages: messages,
                                         protectedLocalIDs: Set(heldSends.map(\.id)))
    }

    func savedHistoryScope(presentationGeneration: Int, commandemIdentity: String) -> HistoryPageStore.Scope? {
        guard let savedHistory, historyReplay.isAdmitted(savedHistory),
              savedHistory.generation == generation,
              savedHistorySourceScope() == savedHistory.scope,
              !commandemIdentity.isEmpty else { return nil }
        let source = savedHistory.scope
        let workbench: Bool
        if let passive = startupHistoryBinding { workbench = passive.candidate.workbench }
        else if let args = lastStartArgs { workbench = args.workbench }
        else { return nil }
        return .init(chatObject: historyChatObject, commandemIdentity: commandemIdentity,
            project: source.context.project, workbench: workbench, provider: source.context.provider,
            account: source.context.account, session: source.session,
            chatGeneration: generation, presentationGeneration: presentationGeneration)
    }

    // Recall is an explicit composer action, independent of the painted history
    // window. The binding getter stays memory-only; filesystem identity is read
    // only at admission/adoption, never while rendering or on each output token.
    var composerRecallBinding: String {
        [String(generation), String(composerRecallActivityEpoch),
         lastStartArgs?.agent ?? registryAgent, lastStartArgs?.account ?? "default",
         lastStartArgs?.project ?? registryProject, sessionID ?? ""].joined(separator: "|")
    }

    var composerRecallStatus: String? { composerRecallHistory.status }

    private func prepareComposerRecall() -> (HistoryPageStore.Scope, ChatHistoryExecutableIdentity.Snapshot, String)? {
        guard let path = lastStartArgs?.commandemPath,
              let executable = ChatHistoryExecutableIdentity.inspect(path),
              let scope = savedHistoryScope(presentationGeneration: 0,
                                             commandemIdentity: executable.identity),
              let savedHistory else {
            composerRecallHistory.retire()
            return nil
        }
        composerRecallHistory.bind(scope: scope, metadata: savedHistory.metadata)
        return (scope, executable, savedHistory.metadata.representation)
    }

    func composerRecallEntries() -> [ComposerRecallHistory.Entry] {
        _ = prepareComposerRecall()
        return composerRecallHistory.entries(messages: messages)
    }

    /// A user pressing Up may read up to eight existing local history pages.
    /// This neither sends a turn nor publishes rows into the transcript.
    func loadOlderComposerRecall() async -> Bool {
        guard let (scope, executable, representation) = prepareComposerRecall() else { return false }
        let binding = composerRecallBinding
        let loaded = await composerRecallHistory.loadOlder(executable: executable.path,
            scope: scope, representation: representation)
        guard !Task.isCancelled, composerRecallBinding == binding,
              ChatHistoryExecutableIdentity.inspect(executable.path) == executable,
              savedHistoryScope(presentationGeneration: 0,
                                commandemIdentity: executable.identity) == scope else {
            // Lifecycle/scope binding owns retirement. This completion may
            // belong to A while B already has an admitted read on the same
            // collector; A must not clear B's cache or in-flight generation.
            return false
        }
        return loaded
    }

    private func reconcileHistory() {
        commitLive()  // ordering: buffered live rows land before this path reads/mutates messages
        if let sid = preloadedSID {
            preloadedSID = nil
            // An EMPTY replay is not evidence the conversation is empty -- it
            // means we received no history this time (the proxy replayed
            // nothing, or the events had not landed when `ready` arrived).
            // Treating it as authoritative was self-perpetuating and total:
            // it wiped a good preloaded transcript, then CACHED the empty
            // result below, so every later open preloaded empty and wiped
            // again. The chat looked like it never resumed even though claude
            // held the full context -- and it never healed on its own.
            //
            // So the replay only wins when it actually carries something.
            if historyBuffer.isEmpty {
                if !messages.isEmpty {
                    NSLog("commandem-chat: empty replay for %@ -- keeping %d preloaded messages",
                          traceProject, messages.count)
                    ChatTrace.note("EMPTY-REPLAY \(traceProject) kept=\(messages.count)")
                    emitEvidence("history", eventID: sessionEvidenceID, outcome: "empty_replay",
                                 counts: (messages.count, 0, messages.count))
                }
                // Do NOT re-cache: nothing was learned this pass, and writing
                // here is what poisoned the cache before.
                return
            }
            if messagesMatch(messages, historyBuffer) {
                emitEvidence("history", eventID: sessionEvidenceID, outcome: "kept",
                             counts: (messages.count, historyBuffer.count, messages.count))
                historyBuffer.removeAll() // identical -> keep the instant preload
            } else if let merged = Self.tailMergedTranscript(preload: messages, replay: historyBuffer) {
                // The replay is this transcript's TAIL (a long or compacted
                // session resumes replaying only recent history). Keep the
                // preload's rows (ids stable, no flicker) and append only what
                // is new. 2026-09-25: the REPLACE branch below turned a
                // 226-row preload into a 6-row replay, and the pane showed a
                // handful of messages mid-conversation.
                ChatTrace.note("MERGED \(traceProject) preload=\(messages.count) replay=\(historyBuffer.count) kept=\(merged.count) via=\(lastStartCaller)")
                emitEvidence("history", eventID: sessionEvidenceID, outcome: "merged",
                             counts: (messages.count, historyBuffer.count, merged.count))
                historyBuffer.removeAll()
                var m = merged
                if m.count > Self.maxRetainedHistory {
                    m.removeFirst(m.count - Self.maxRetainedHistory)
                    historyTruncated = true
                }
                if m.count != messages.count { messages = m }
                rebuildFilesTouched(from: messages)
            } else if continuingLiveSession {
                // Same live conversation restarted for a settings change:
                // the on-screen transcript is authoritative. Keep it; do not
                // cache the short replay.
                ChatTrace.note("KEPT-ON-CONTINUE \(traceProject) shown=\(messages.count) replay=\(historyBuffer.count) sameSession=\(sessionID == sid) via=\(lastStartCaller)")
                emitEvidence("history", eventID: sessionEvidenceID, outcome: "kept_continue",
                             counts: (messages.count, historyBuffer.count, messages.count))
                historyBuffer.removeAll()
                continuingLiveSession = false
                discardLateHistoricalReplay = true // any further "historical" rows this generation are stale duplicates
                return
            } else {
                NSLog("commandem-chat: transcript replaced for %@ (replay mismatch: preload %d msgs vs replay %d)",
                      traceProject, messages.count, historyBuffer.count)
                ChatTrace.note("REPLACED \(traceProject) preload=\(messages.count) replay=\(historyBuffer.count) sameSession=\(sessionID == sid) via=\(lastStartCaller)")
                emitEvidence("history", eventID: sessionEvidenceID, outcome: "replaced",
                             counts: (messages.count, historyBuffer.count, historyBuffer.count))
                // ATOMIC swap. removeAll() followed by a refill leaves
                // `messages` EMPTY in between, and under @Observable that
                // intermediate state is publishable -- so the transcript can
                // paint blank for a frame before the new rows land. That is
                // the "chat disappeared temporarily" report, and the trace
                // above caught it happening twice in three minutes.
                // Build the replacement first, assign once.
                var replacement = historyBuffer
                historyBuffer.removeAll()
                if replacement.count > Self.maxRetainedHistory {
                    replacement.removeFirst(replacement.count - Self.maxRetainedHistory)
                    historyTruncated = true
                }
                messages = replacement
                rebuildFilesTouched(from: messages)
            }
            // Cache under the REAL session id when the new proxy has already
            // reported one (the `session` event precedes `ready`). A
            // kept-across-restart preload can be keyed by the "@latest" resume
            // alias, which must NEVER become a cache key: the cache is global,
            // so get("@latest") would hand this transcript to ANY project
            // resuming its latest session.
            let cacheKey = (sessionID?.isEmpty == false) ? sessionID! : sid
            // Never let a SHORTER transcript overwrite a longer cache for the
            // same conversation: that is how the 2026-09-25 shrink persisted
            // (later opens preloaded the shortened copy). Same rule as the
            // empty-replay guard above -- a short replay is not evidence the
            // earlier history is gone. A different key (rewind/branch minted
            // a new session id) is a new conversation and caches normally.
            let prior = ChatTranscriptCache.get(cacheKey)?.count ?? 0
            let shrinksSameSession = cacheKey == sid && messages.count < prior
            if shrinksSameSession {
                ChatTrace.note("CACHE-SHRINK-REFUSED \(traceProject) cached=\(prior) now=\(messages.count)")
            }
            if lastStartArgs?.privacyMode.usesEphemeralRetention != true,
               cacheKey != "@latest", !shrinksSameSession { ChatTranscriptCache.set(cacheKey, messages) }
            return
        }
        flushHistory()
        // Never cache an empty transcript: a resumed session that replayed
        // nothing would otherwise persist "this conversation is blank" and
        // hand it back as the preload on every future open.
        if lastStartArgs?.privacyMode.usesEphemeralRetention != true,
           let sid = sessionID, !messages.isEmpty {
            ChatTranscriptCache.set(sid, messages)
        }
    }

    /// A resume REPLAY that is the tail of the cached PRELOAD, merged: the
    /// preload's rows followed by any replayed rows past the overlap. The
    /// overlap must run through to the preload's LAST row -- that is what
    /// distinguishes a resumed tail (long/compacted session) from a rewind,
    /// whose replay is a PREFIX that must still truncate via REPLACE. Up to
    /// two leading replay rows may be unmatched (a compaction summary).
    /// nil = no such overlap; the caller keeps its REPLACE behavior.
    nonisolated static func tailMergedTranscript(preload: [ChatMessage],
                                                 replay: [ChatMessage]) -> [ChatMessage]? {
        guard !preload.isEmpty, !replay.isEmpty else { return nil }
        func same(_ a: ChatMessage, _ b: ChatMessage) -> Bool {
            a.role == b.role && a.text == b.text && a.toolImages == b.toolImages
        }
        for i in preload.indices {                   // ascending = longest overlap first
            let overlap = preload.count - i
            for j in 0...min(2, replay.count - 1) {
                guard replay.count - j >= overlap else { continue }   // must reach preload's end
                let appending = replay.count - j > overlap
                if overlap < 2 && appending { continue }             // 1-row coincidence can't extend
                var ok = true
                for k in 0..<overlap where !same(preload[i + k], replay[j + k]) { ok = false; break }
                if ok { return preload + replay[(j + overlap)...] }
            }
        }
        return nil
    }

    private func messagesMatch(_ a: [ChatMessage], _ b: [ChatMessage]) -> Bool {
        guard a.count == b.count else { return false }
        for i in a.indices where a[i].role != b[i].role || a[i].text != b[i].text
            || a[i].toolImages != b[i].toolImages {
            return false
        }
        return true
    }

    // Attach a tool_result to its tool call (correlated by toolID),
    // searching BOTH lists (the call may be a buffered historical row
    // or a live one). No match (result arrived first / orphan) -> a
    // standalone result row flagged isOrphanResult, which the matching
    // `tool` event later adopts; output is never silently dropped.
    private func attachToolResult(id: String, text: String,
                                  isError: Bool, failureKind: String,
                                  images: [ChatImageReference],
                                  historical: Bool) {
        // Keep a bounded preview while the transient files are certainly
        // there. Returns at once: the work is queued off the main actor.
        TranscriptMedia.captureToolImages(images)
        let put = { (list: inout [ChatMessage]) -> Bool in
            if !id.isEmpty, let i = list.lastIndex(where: {
                $0.role == "tool" && $0.toolID == id
                    && !$0.isOrphanResult && $0.toolResult == nil
            }) {
                list[i].toolResult = text
                list[i].toolError = isError
                list[i].failureKind = failureKind
                list[i].toolImages = images
                return true
            }
            return false
        }
        if put(&historyBuffer) || put(&liveBuf) { return }
        // Read-only search on the tracked array (see the tool case: an inout
        // probe would publish `messages` per event); mutate only on a hit.
        if !id.isEmpty, let i = messages.lastIndex(where: {
            $0.role == "tool" && $0.toolID == id
                && !$0.isOrphanResult && $0.toolResult == nil
        }) {
            messages[i].toolResult = text
            messages[i].toolError = isError
            messages[i].failureKind = failureKind
            messages[i].toolImages = images
            return
        }
        // A historical orphan result with no home this late is the same
        // stale-duplicate case appendHistory guards against; drop it rather
        // than start a new historyBuffer row after the transcript settled.
        if historical, discardLateHistoricalReplay { return }
        let orphan = ChatMessage(
            role: "tool", text: "", historical: historical,
            toolID: id, toolName: "result",
            toolResult: text, toolError: isError, failureKind: failureKind, toolImages: images,
            isOrphanResult: true)
        if historical {
            historyBuffer.append(orphan)
        } else {
            flushHistory()
            liveBuf.append(orphan)
            scheduleRender()
        }
    }
}

// parseEventTS turns a ChatEvent ts (RFC3339, possibly with
// fractional seconds / numeric offset, as claude writes transcripts)
// into a Date. Strip fractional seconds first - ISO8601DateFormatter
// won't take 9-digit nanos reliably. Unparseable / absent -> now (a
// timestamp is better than none, and live events are ~now anyway).
private let eventTSFormatter: ISO8601DateFormatter = {
    let f = ISO8601DateFormatter()
    f.formatOptions = [.withInternetDateTime]
    return f
}()

/// A replayed or paged HISTORY row's own event time. A row with no usable time
/// gets the "no timestamp" sentinel (the epoch), never the load time: the
/// transcript shows no stamp for it. Live events keep `parseEventTS`.
func parseHistoricalTS(_ s: String?) -> Date {
    guard let s, !s.isEmpty else { return CommandemChat.ChatMessage.noTimestamp }
    let stripped = s.replacingOccurrences(of: "\\.[0-9]+", with: "", options: .regularExpression)
    return eventTSFormatter.date(from: stripped) ?? CommandemChat.ChatMessage.noTimestamp
}

func parseEventTS(_ s: String?) -> Date {
    guard let s, !s.isEmpty else { return Date() }
    let stripped = s.replacingOccurrences(
        of: "\\.[0-9]+", with: "", options: .regularExpression)
    return eventTSFormatter.date(from: stripped) ?? Date()
}

// ChatEvent mirrors agents.ChatEvent (Go) with matching JSON tags.
// The window decodes only this stable commandem surface, never claude's.
struct ChatEvent: Decodable {
    let capabilities: [String]?
    /// Session-scoped ACP image negotiation (Go ChatEvent.ImagesAvailable).
    let imagesAvailable: Bool?
    let provider: String?
    let account: String?
    let event: String
    let ts: String?
    let text: String?
    let role: String?
    let tool: String?
    let message: String?
    let privacy: ChatPrivacyIssuePayload?
    let privacyOverride: ChatPrivacyOverridePayload?
    let privacyLabel: ChatPrivacyLabelPayload?
    let privacyAck: ChatPrivacyAckPayload?
    let privacyRecovery: PrivacyRecoveryPayload<PrivacyRecoveryEpisode>?
    let privacyRecoveryItem: PrivacyRecoveryPayload<CommandemInbox.Item>?
    let costUSD: Double?
    let sessionID: String?
    let schemaVersion: Int?
    let mode: String?
    let project: String?
    let resumed: String?
    let skippedResume: String?  // hello: pick skipped by policy (foreign project)
    let historySession: String? // hello: session whose history follows when not the live one
    let historical: Bool?
    // Additive display-history fields; legacy events omit them unchanged.
    let sourceID: String?
    let recordRevision: String?
    let messageBodyTruncated: Bool?
    let historyPartial: Bool?
    let historyActivityKind: String?
    let stepCount: Int?
    let earlierSteps: Int?
    let historyPage: ChatHistoryPageMetadataEnvelope?
    let noticeCategory: String?
    let elicitation: MCPRequest?
    let confirmID: String?   // confirm: gated-tool request id
    let approvalSource: String?
    let approvalReason: String?
    let toolInput: String?   // tool/confirm: input preview
    let filePath: String?    // tool: absolute path a file tool touched (click-to-open)
    let diff: String?        // confirm: bounded -/+ edit preview
    let elevated: Bool?      // confirm: a normally-denied tool, elevated to a human prompt
    let pattern: String?     // confirm: suggested always-allow pattern ("git push")
    let floor: Bool?         // confirm: a HARD-FLOOR call under an armed override
    let floorNote: String?   // confirm: friendly label of the floor tool
    let elevatedNote: String? // confirm: friendly label of the elevated tool ("git push")
    let usageReported: Bool?
    let promptTokens: Int?    // result: full context sent this turn
    let outputTokens: Int?    // result: output tokens this turn
    let contextWindow: Int?   // result: model's max context
    let toolID: String?      // tool/tool_result: correlation id
    let toolError: Bool?     // tool_result: is_error
    let failureKind: String? // tool_result: closed FailureKind classification (toolfailure.go)
    let images: [ChatImageReference]? // tool_result: bounded transient local images
    let rateStatus: String?  // ratelimit: claude's status (e.g. "allowed")
    let rateType: String?    // ratelimit: window type (e.g. "five_hour")
    let resetsAt: String?    // ratelimit: RFC3339 UTC window reset
    let overage: Bool?       // ratelimit: drawing on overage
    let flagged: Bool?       // result: turn flagged/declined by safety (refusal)
    let stopReason: String?  // result: raw claude stop_reason
    // refusal: the proxy recorded what it actually SENT on a declined turn.
    // refusalPath is the on-disk diagnostic; seedInjected / resumed say which
    // recovery actions are real (offering "retry without the carried summary"
    // when nothing was carried would be a lie).
    let refusalPath: String?
    let seedInjected: Bool?
    let slashCommands: [String]?  // session: claude's advertised slash commands
    let model: String?       // session: the model claude resolved for the session
    let pending: Int?        // queued/accepted_mid_turn: turns still ahead
    let userMessageID: String? // exact Codex correction; nil is legacy positional Claude
    let turnID: String?
    let sidecarID: String?   // sidecar_start/result/error: correlation id
    let incognito: Bool?     // hello: provider accepted ephemeral retention
    let continuityReason: String? // hello/message: confirmed cache-prefix reset cause
    // hello of a tab that picked a Persona (internal/agents/personadelivery.go):
    // the slug, how this engine on this route enforces it (WireVocab
    // PersonaEnforcementVocab) and the plain sentence to show. Absent = no persona.
    let persona: String?
    let personaEnforcement: String?
    let personaLabel: String?
    // error: an INFRASTRUCTURE failure (DNS/connection/timeout/5xx) vs
    // anything about the request itself (auth, refusal, quota, context
    // overflow -- all false). See agents.IsTransientChatError. A terminal
    // error that reaches the UI with this true means reconnection was
    // attempted and genuinely exhausted, not that nothing was tried.
    let transient: Bool?
    /// Additive proxy classification of an `error` event (ChatErrorClassVocab).
    let errorClass: String?
    // reconnecting: the proxy is backing off after a Transient failure
    // before respawning claude to resume this same session. attempt is
    // 1-based; retryInSeconds is this wait's length (render a countdown);
    // maxAttempts names the bound a give-up will cite.
    let attempt: Int?
    let maxAttempts: Int?
    let retryInSeconds: Int?
    let reconnectGeneration: String?

    enum CodingKeys: String, CodingKey {
        case event, ts, text, role, tool, message, privacy, mode, project, resumed
        case privacyOverride = "privacy_override"
        case privacyLabel = "privacy_label"
        case privacyAck = "privacy_ack"
        case privacyRecovery = "privacy_recovery"
        case privacyRecoveryItem = "privacy_recovery_item"
        case skippedResume = "skipped_resume"
        case historySession = "history_session"
        case historical, overage, diff, flagged, pending, elevated, incognito
        case sourceID = "source_id"
        case recordRevision = "record_revision"
        case messageBodyTruncated = "message_body_truncated"
        case errorClass = "error_class"
        case historyPartial = "history_partial"
        case historyActivityKind = "history_activity_kind"
        case stepCount, earlierSteps
        case historyPage = "history_page"
        case noticeCategory = "notice_category"
        case elevatedNote = "elevated_note"
        case pattern, floor
        case floorNote = "floor_note"
        case usageReported = "usage_reported"
        case promptTokens = "prompt_tokens"
        case outputTokens = "output_tokens"
        case contextWindow = "context_window"
        case costUSD = "cost_usd"
        case sessionID = "session_id"
        case userMessageID = "user_message_id"
        case turnID = "turn_id"
        case capabilities, provider, account
        case imagesAvailable = "images_available"
        case schemaVersion = "schema_version"
        case continuityReason = "continuity_reason"
        case persona
        case personaEnforcement = "persona_enforcement"
        case personaLabel = "persona_label"
        case elicitation
        case confirmID = "confirm_id"
        case approvalSource = "approval_source"
        case approvalReason = "approval_reason"
        case toolInput = "tool_input"
        case filePath = "file_path"
        case toolID = "tool_id"
        case toolError = "tool_error"
        case failureKind = "failure_kind"
        case images
        case rateStatus = "rate_status"
        case rateType = "rate_type"
        case resetsAt = "resets_at"
        case stopReason = "stop_reason"
        case refusalPath = "refusal_path"
        case seedInjected = "seed_injected"
        case slashCommands = "slash_commands"
        case model
        // sidecar correlation id. The event's own "id" key (distinct from
        // session_id / tool_id / confirm_id), so it gets its own case.
        case sidecarID = "id"
        case transient
        case attempt
        case maxAttempts = "max_attempts"
        case retryInSeconds = "retry_in_seconds"
        case reconnectGeneration = "reconnect_generation"
    }
}

struct ChatImageReference: Decodable, Hashable, Identifiable {
    let id: String
    let path: String
    let mediaType: String
    let sizeBytes: Int

    var localURL: URL { URL(fileURLWithPath: path) }

    enum CodingKeys: String, CodingKey {
        case id, path
        case mediaType = "media_type"
        case sizeBytes = "size_bytes"
    }
}

// ChatRegistry owns one CommandemChat per project pane and provider, ABOVE
// ProjectDetailView (which SwiftUI destroys/recreates on every
// project switch via .id). Keeping the chat here means a live session
// — its process, transcript, and any in-flight turn — survives
// navigating away to another project and back, instead of being torn
// down and only partially recoverable via replay. Lazily created;
// ChatTranscriptCache holds a few recent sessions' loaded transcripts, keyed by
// session id, so re-opening one (a session switch, or the first open after a
// relaunch) can paint INSTANTLY while the claude proxy spawns, instead of a
// blank pane. In-memory + FIFO-bounded (a handful of sessions); the replay
// remains authoritative and reconciles the preload on `ready`. Distinct from
// claude's own server-side context -- this is display-only.
enum ChatTranscriptCache {
    private static var store: [String: [CommandemChat.ChatMessage]] = [:]
    private static var order: [String] = []
    private static let lock = NSLock()
    // 12 sessions x 120 rows (memory audit, 2026-08-09): this cache is the
    // single largest retained pool -- at 24 x 500 full-cap rows its worst
    // case was ~290MB, it is never purged, AND registry eviction FEEDS it
    // (stop() writes the transcript here), so the 8-chat registry cap
    // relocated memory instead of freeing it. The cache exists only for the
    // instant PRELOAD paint (display clamps at 60 visible rows; the resume
    // replay reconciles the full transcript moments later), so 120 rows per
    // session is generous and the ceiling drops ~10x.
    private static let limit = 12
    static let preloadRowCap = 120

    #if DEBUG
    static func clearForTesting() {
        lock.lock(); defer { lock.unlock() }
        store.removeAll(); order.removeAll()
    }
    #endif

    static func get(_ sid: String) -> [CommandemChat.ChatMessage]? {
        lock.lock(); defer { lock.unlock() }
        return store[sid]
    }

    static func set(_ sid: String, _ msgs: [CommandemChat.ChatMessage]) {
        guard !sid.isEmpty, !msgs.isEmpty else { return }
        // Bound what we cache: the last preloadRowCap rows, each text- AND
        // toolResult-capped, so holding the cached transcripts can't
        // accumulate hundreds of MB when sessions are huge (the same
        // materialization class as the resume freeze; see `limit`).
        let trimmed = msgs.count > Self.preloadRowCap
            ? Array(msgs.suffix(Self.preloadRowCap)) : msgs
        let bounded = trimmed.map(CommandemChat.boundHistorical)
        lock.lock(); defer { lock.unlock() }
        if store[sid] == nil { order.append(sid) }
        store[sid] = bounded
        if store.count > limit {
            let drop = order.removeFirst()
            store.removeValue(forKey: drop)
        }
    }
}

/// Chat breadcrumbs that are actually readable.
///
/// These paths were all NSLog, which does NOT reach a launched app's stderr --
/// so every "the chat disappeared" clue written for exactly this moment was
/// invisible, and the 2026-07-26 field report went undiagnosed twice. Writes
/// to <support>/chat_events.log.
enum ChatTrace {
    // Off under XCTest: the chat unit tests drive real reconcile paths, and
    // their fixture lines ("proj", "sess-r5", ...) were landing in the owner's
    // real chat_events.log, interleaved with genuine events -- the log that
    // diagnoses resume incidents (2026-09-24). The directory follows
    // ThemeStore.supportDir, so a soak's COMMANDEM_SUPPORT_DIR
    // redirect covers this log too.
    static var enabled: Bool {
        if NSClassFromString("XCTestCase") != nil { return false }
        return ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] == nil
    }

    /// Test observer for decision lines (the log itself is off under XCTest).
    nonisolated(unsafe) static var sinkForTesting: ((String) -> Void)?

    /// Serial queue for lines emitted from the render path (registry
    /// eviction runs inside pane body evaluation, during layout): the
    /// timestamp is taken now, the file write happens off main.
    private static let offMainQueue = DispatchQueue(label: "commandem.chattrace", qos: .utility)

    static func noteOffMain(_ msg: String) {
        sinkForTesting?(msg)
        guard enabled else { return }
        let stamp = ISODateCache.string(from: Date())
        offMainQueue.async { append("\(stamp)  \(msg)\n") }
    }

    private static func append(_ line: String) {
        let path = ThemeStore.supportDir.appendingPathComponent("chat_events.log").path
        if let h = FileHandle(forWritingAtPath: path) {
            h.seekToEndOfFile(); h.write(Data(line.utf8)); try? h.close()
        } else {
            try? line.write(toFile: path, atomically: false, encoding: .utf8)
        }
    }

    static func note(_ msg: String) {
        sinkForTesting?(msg)
        guard enabled else { return }
        let path = ThemeStore.supportDir.appendingPathComponent("chat_events.log").path
        let line = "\(ISODateCache.string(from: Date()))  \(msg)\n"
        if let h = FileHandle(forWritingAtPath: path) {
            h.seekToEndOfFile(); h.write(Data(line.utf8)); try? h.close()
        } else {
            try? line.write(toFile: path, atomically: false, encoding: .utf8)
        }
    }
}

// `chats` is intentionally not @Published (mutating it must not
// re-render the window — views observe their specific CommandemChat).
@MainActor
final class ChatRegistry: ObservableObject {
    // App-lifetime singleton so app-termination (AppDelegate) can
    // stopAll() — otherwise a quit with the window open orphaned the
    // claude processes (they only died indirectly via pipe EOF).
    #if DEBUG
    private static let processRegistry = ChatRegistry()
    private static var isolatedRegistryForTesting: ChatRegistry?
    static var shared: ChatRegistry { isolatedRegistryForTesting ?? processRegistry }

    /// The real relaunch entry and census use `.shared`; a fixture owns that registry for its entire
    /// async lifetime, then restores the previous registry and its exact inventory/cohorts untouched.
    static func withIsolatedRegistryForTesting<Result>(
        _ body: @MainActor (ChatRegistry) async throws -> Result
    ) async throws -> Result {
        guard isolatedRegistryForTesting == nil else {
            throw NSError(domain: "ChatRegistryFixture", code: 1,
                          userInfo: [NSLocalizedDescriptionKey: "A registry fixture already owns this worker."])
        }
        // Force the ordinary lazy registry to publish its initial membership BEFORE the snapshot.
        // Otherwise a first isolated scope could restore an inventory that lazy init later clears.
        _ = processRegistry
        return try await RelaunchChatInventory.withRestoredStateForTesting {
            let previousRecovery = LiveChatRelaunchRecovery.active
            LiveChatRelaunchRecovery.active = nil
            let owned = ChatRegistry()
            isolatedRegistryForTesting = owned
            defer {
                // Only the owned registry is retired. Never stop or forget the surrounding worker's
                // intentionally retained application controllers.
                owned.forceFinishQuit()
                owned.stopAll()
                isolatedRegistryForTesting = nil
                LiveChatRelaunchRecovery.active = previousRecovery
            }
            return try await body(owned)
        }
    }
    #else
    static let shared = ChatRegistry()
    #endif
    private init() { RelaunchChatInventory.publish([]) }

    private var chats: [String: CommandemChat] = [:] {
        didSet {
            publishRelaunchGuardInventory()
            // Crash trace (2026-12-11): a pane's chat was torn down and recreated
            // thousands of times with no eviction logged. Name every removal and
            // who made it (rate-limited with the CHATGEN lines).
            if oldValue.count > chats.count || oldValue.keys.contains(where: { chats[$0] == nil }) {
                for (key, chat) in oldValue where chats[key] == nil {
                    RenderWatch.noteChatGen("REMOVE key=\(Self.traceKey(key)) running=\(chat.isRunning) messages=\(chat.hasMessages) by=\(Self.removalCallers())")
                }
            }
            traceSecondaryWrites(old: oldValue)
        }
    }

    /// The frames that removed a chat, for the REMOVE trace (skips this file's didSet frames).
    private static func removalCallers() -> String {
        Thread.callStackSymbols.dropFirst(3).prefix(5).map { line in
            let parts = line.split(separator: " ", omittingEmptySubsequences: true)
            return parts.count > 3 ? String(parts[3]) : line
        }.joined(separator: " <- ")
    }

    /// Logging-only (2026-12-11 remount storm): name who adds, replaces or
    /// removes any registry entry (primary and secondary panes). Rate-capped
    /// inside RenderWatch.
    private func traceSecondaryWrites(old: [String: CommandemChat]) {
        var lines: [String] = []
        for (k, c) in chats {
            if let o = old[k] {
                if o !== c { lines.append("replaced key=\(Self.traceKey(k)) old=\(Self.objID(o)) new=\(Self.objID(c))") }
            } else { lines.append("added key=\(Self.traceKey(k)) new=\(Self.objID(c))") }
        }
        for (k, o) in old where chats[k] == nil {
            lines.append("removed key=\(Self.traceKey(k)) old=\(Self.objID(o))")
        }
        guard !lines.isEmpty else { return }
        let stack = Thread.callStackSymbols.dropFirst(2).prefix(8).map { frame in
            frame.split(separator: " ", omittingEmptySubsequences: true).dropFirst(3).prefix(1).joined()
        }
        for l in lines { RenderWatch.noteRegistryWrite(l, stack: stack) }
    }

    private static func objID(_ c: CommandemChat) -> String {
        String(UInt(bitPattern: ObjectIdentifier(c).hashValue), radix: 16)
    }
    private var startupHistoryTask: Task<Void, Never>?
    private var startupHistoryTaskID: UUID?
    private var didRestoreStartupHistory = false
#if DEBUG
    var startupHistoryIsLoadingForTesting: Bool { startupHistoryTask != nil }
    func resetStartupHistoryForTesting() {
        precondition(chats.isEmpty && startupHistoryTask == nil)
        didRestoreStartupHistory = false
    }
#endif

    /// Bounded passive first pages; deliberately separate from armed continuation.
    func restoreRetainedHistoryOnLaunch(model: CommandemModel) {
        guard !didRestoreStartupHistory, !LiveSoak.enabled, !SeededDemoWorkspace.active,
              let path = model.commandemPath, let executable = ChatHistoryExecutableIdentity.inspect(path) else { return }
        let candidates = ChatStartupHistory.plan(projects: Set(model.projects.map(\.name)))
        guard !candidates.isEmpty else { return }
        didRestoreStartupHistory = true
        let attempt = UUID()
        startupHistoryTaskID = attempt
        startupHistoryTask = Task { [weak self, weak model] in
            defer {
                if self?.startupHistoryTaskID == attempt {
                    self?.startupHistoryTask = nil; self?.startupHistoryTaskID = nil
                }
            }
            for candidate in candidates {
                guard !Task.isCancelled, let self, let model,
                      self.startupHistoryTaskID == attempt, model.commandemPath == path else { return }
                guard model.projects.contains(where: { $0.name == candidate.project }),
                      ChatStartupHistory.isCurrent(candidate) else { continue }
                let chat = self.chat(project: candidate.project, key: candidate.namespace, agent: candidate.provider)
                await chat.restoreStartupHistory(candidate, executable: executable) { [weak self, weak model, weak chat] in
                    guard let self, let model, let chat else { return false }
                    return self.startupHistoryTaskID == attempt && model.commandemPath == path && model.projects.contains(where: { $0.name == candidate.project })
                        && self.existingChat(project: candidate.project, key: candidate.namespace, agent: candidate.provider) === chat
                }
            }
        }
    }
    private weak var recoveryInbox: PrivacyRecoveryInboxStore?
    func bindPrivacyRecoveryInbox(_ store: PrivacyRecoveryInboxStore) {
        recoveryInbox = store
        for chat in chats.values { chat.bindPrivacyRecoveryInbox(store) }
    }
    /// Least-recently-requested first; drives the count bound in chat(for:).
    private var idleOrder: [String] = []
    /// How many chats stay resident. Generous enough that switching among a
    /// working set never re-replays, small enough to bound memory: a
    /// transcript can hold maxRetainedHistory rows at up to 16KB each.
    static let maxRetainedChats = 8

    /// The projects whose chats are CURRENTLY HOSTED in a visible pane
    /// (primary selection + a pinned .project second pane), kept by the window
    /// via setDisplayed. Both eviction paths in chat(for:) spare this set.
    ///
    /// Why (field report 2026-08-09, minutes after the keyed-IsolatedHost
    /// ship): the count cap spared only the REQUESTED project, so a lookup
    /// burst for OTHER projects -- resumeArmedFullAutoOnLaunch staggers a
    /// chat(for:) per armed project at launch -- could evict the on-screen
    /// pane's stopped chat. Before hosts were keyed, the next outer body eval
    /// silently handed the pane a fresh instance (visible as the familiar
    /// EMPTY-REPLAY/REPLACED churn in chat_events.log); after keying, the
    /// pane kept observing the DEAD instance and rendered a blank transcript
    /// under a 6-message session badge. The displayed pane's chat must simply
    /// never be evicted; the ObjectIdentifier key input (CommandemWindow's
    /// pane keys) is the belt-and-braces backstop for any replacement path
    /// this set does not cover.
    private var displayedPanes: Set<String> = []
    private var displayedChatsByPane: [String: String] = [:]
    func setDisplayed(_ panes: Set<String>) {
        displayedPanes = panes
        displayedChatsByPane = displayedChatsByPane.filter { panes.contains($0.key) }
    }
    func setDisplayedChat(project: String, secondary: Bool, agent: String) {
        setDisplayedChat(project: project, key: Self.storageKey(for: project, secondary: secondary),
                         agent: agent)
    }

    func setDisplayedChat(project: String, key namespace: String, agent: String) {
        let pane = Self.basePaneKey(namespace)
        guard displayedPanes.contains(pane), isSelectedNamespace(namespace) else { return }
        displayedChatsByPane[pane] = Self.chatStorageKey(key: namespace, agent: agent)
    }

    /// Stops and forgets every provider for one closed conversation. A root
    /// is admitted only after the tab store closes it; its pane-role view
    /// state remains available for fallback and the surviving selection.
    func closeChatTab(namespace: String) {
        let isNestedTab = Self.isChatTabKey(namespace)
        guard isNestedTab || !ChatTabStore.isOpen(namespace: namespace) else { return }
        let prefix = namespace + "\u{1}agent:"
        for k in chats.keys where k.hasPrefix(prefix) {
            chats[k]?.evidenceStopReason = "chat-tab-closed"
            chats[k]?.endRecoveryLifetime(reason: "chat-tab-closed")
            chats[k]?.stop()
            chats.removeValue(forKey: k)
            idleOrder.removeAll { $0 == k }
        }
        if isNestedTab { viewStates.removeValue(forKey: namespace) }
        displayedChatsByPane = displayedChatsByPane.filter { !$0.value.hasPrefix(prefix) }
    }

    /// Release a provider process that a pane started but never used before
    /// switching to another provider. A blank idle proxy owns no user work,
    /// yet it still holds one of the project's two interactive lock slots.
    /// Keeping it alive can therefore make the provider the user just selected
    /// fail with "busy on another run".
    ///
    /// Chats with any transcript or an in-flight turn remain live. Those are
    /// deliberate background agents, and stopping one on a picker change would
    /// lose work. A stopped blank slot stays in the registry so switching back
    /// can restart it through the normal ChatPane lifecycle.
    func releaseUnusedProviderChat(_ previous: CommandemChat,
                                   replacingWith current: CommandemChat) {
        guard previous !== current,
              previous.registryProject == current.registryProject,
              previous.registryPreferenceKey == current.registryPreferenceKey,
              previous.registryAgent != current.registryAgent,
              previous.isRunning,
              !previous.busy,
              !previous.hasMessages else { return }
        ChatTrace.note("PROVIDER-SLOT-RELEASED \(previous.registryProject) "
            + "pane=\(previous.registryPreferenceKey) agent=\(previous.registryAgent) "
            + "replacement=\(current.registryAgent) reason=idle-empty")
        previous.stop()
    }
    /// Whether `namespace` is the chat its pane is currently SHOWING: the pane
    /// key itself when tab 1 is selected, else the selected tab. Only that
    /// namespace may claim the pane's displayed slot. Without this the window,
    /// which looks up the pane's own chat on every render, re-pointed the slot
    /// at tab 1 while another tab was on screen, leaving the visible tab's
    /// chat unprotected from eviction (caught by the live harness 2026-10-05).
    private func isSelectedNamespace(_ namespace: String) -> Bool {
        let pane = Self.basePaneKey(namespace)
        let selected = ChatTabStore.state(for: pane).selected
        return namespace == ChatTabStore.resolvedNamespace(forLocalID: selected, inPane: pane)
    }

    /// The chat key a displayed pane is hosting (diagnostics and the live
    /// harness): proves which chat namespace a pane actually switched to.
    func displayedChatKey(pane: String) -> String? { displayedChatsByPane[pane] }
    func isDisplayedPane(_ pane: String) -> Bool { displayedPanes.contains(pane) }

    private func isDisplayed(_ key: String) -> Bool {
        displayedChatsByPane.values.contains(key) || chats[key].map {
            // A displayed pane's OWN chat (its tab-1 namespace) stays pinned
            // even while another tab is selected: the pane body still looks
            // it up on every eval (CommandemWindow primaryPane/secondaryPane).
            // Unpinned, the count eviction removed it on every lookup miss
            // once more than maxRetainedChats chats were running, the pane
            // re-created it, and ChatIdentityMemo bumped chatgen -- the
            // remount storm before the 2026-12-10 crashes.
            displayedPanes.contains($0.registryPreferenceKey)
                || OpenChatTabMounts.shared.retainsController(project: $0.registryProject,
                                                              preferenceKey: $0.registryPreferenceKey)
        } == true
    }

    /// One bounded line describing the DISPLAYED chats' content shape, for
    /// the wedge log (RenderWatch calls this on main, post-recovery). Every
    /// send-path fixture has underpriced the field by orders of magnitude
    /// (probes: 2ms/pass where the field wedges 5.5s), so the missing
    /// evidence is WHAT the wedged panes were actually laying out. This
    /// makes the next field wedge self-describe: painted-window row count,
    /// window layout cost (rowCost units), the three heaviest painted rows
    /// (chars/lines), and the live-stream length -- a reproduction recipe,
    /// not a guess. O(window), never O(session).
    func wedgeShapeSummary() -> String {
        var parts: [String] = []
        for key in displayedChatsByPane.values.sorted() {
            guard let c = chats[key] else { continue }
            let shown = ChatTranscriptView.displayedMessages(messages: c.messages,
                                                             showAll: false)
            let costs = shown.map { ChatTranscriptView.rowCost($0) }
            let top = costs.sorted(by: >).prefix(3).map { "\($0)" }.joined(separator: "/")
            parts.append("\(c.registryProject): msgs=\(c.messages.count) painted=\(shown.count)"
                + " windowCost=\(costs.reduce(0, +)) top3=\(top)"
                + " stream=\(c.streaming.count)ch")
        }
        return parts.isEmpty ? "no displayed chats" : parts.joined(separator: "; ")
    }

    /// Every project with a chat instance this session, for the command
    /// center's chats overview (view + override in one place -- the owner's
    /// "one queue of everything agents are doing" decision, 2026-07-27).
    /// Every running chat as a lane (namespace + held session). A pure
    /// in-memory scan. A lane that has not reported its session yet still
    /// holds the one its tab is pinned to.
    func liveLanes() -> [ChatResumeGuard.Lane] {
        chats.values.filter { $0.isRunning }.map { chat in
            let namespace = chat.registryPreferenceKey
            var id = chat.sessionID
            if id == nil, let pick = viewStates[namespace]?.chatPick {
                id = ChatResumeGuard.resumeID(of: pick)
            }
            return ChatResumeGuard.Lane(namespace: namespace, project: chat.registryProject, sessionID: id)
        }
    }

    /// Every open chat, running or idle, for the Guard click resolver.
    func guardLanes() -> [GuardChatLane] {
        chats.values.map { chat in
            let namespace = chat.registryPreferenceKey
            var id = chat.sessionID
            if id == nil, let pick = viewStates[namespace]?.chatPick { id = ChatResumeGuard.resumeID(of: pick) }
            return GuardChatLane(address: chat.announceAddress, sessionID: id, namespace: namespace)
        }
    }

    func allChats() -> [(id: String, project: String, chat: CommandemChat)] {
        chats.map { (id: $0.key, project: $0.value.registryProject, chat: $0.value) }
            .sorted { ($0.project, $0.id) < ($1.project, $1.id) }
    }
    private var viewStates: [String: ProjectViewState] = [:]

    // Per-project view state (tab/mode/model/effort/picked-session)
    // is co-located here because it has the same lifecycle as the
    // chat object: registry-owned, persists across project switches
    // so the ProjectDetailView/ChatPaneView no longer need `.id(p.name)`
    // to scope it. See ProjectViewState's header for the freeze story
    // that motivated lifting it out of @State.
    // secondary=true returns a SEPARATE view state and chat namespace for the
    // same project. The key suffix is a control char, so it cannot collide with
    // a real project name.
    nonisolated static func storageKey(for project: String, secondary: Bool = false) -> String {
        secondary ? project + "\u{1}secondary" : project
    }

    /// The inverse of `storageKey(for:secondary:)`: which project a pane key
    /// belongs to. Mission 667 uses this to refuse a cross-pane tab move
    /// between two panes showing DIFFERENT projects -- the design doc scopes
    /// moves to "the two visible chat strips of the SAME project."
    nonisolated static func projectName(forPaneKey paneKey: String) -> String {
        paneKey.hasSuffix("\u{1}secondary") ? String(paneKey.dropLast("\u{1}secondary".count)) : paneKey
    }

    /// The pane key for `newProject` in the SAME pane role (primary vs
    /// secondary) as `previousPaneKey`. A project-switch handler must build
    /// its keys from this, never from the chat it captured: SwiftUI runs an
    /// `.onChange` action closure built on the PREVIOUS render, so that chat
    /// is the project being left (2026-09-26: ACCOUNT-RESOLVE logged
    /// project=Samplehome key=Commandem, loading the old project's account).
    static func paneKey(switchingTo newProject: String, fromPaneKey previousPaneKey: String) -> String {
        storageKey(for: newProject,
                   secondary: basePaneKey(previousPaneKey).hasSuffix("\u{1}secondary"))
    }

    nonisolated static func chatStorageKey(for project: String, secondary: Bool = false,
                                           agent: String) -> String {
        chatStorageKey(key: storageKey(for: project, secondary: secondary), agent: agent)
    }

    nonisolated static func chatStorageKey(key: String, agent: String) -> String {
        key + "\u{1}agent:" + agent
    }

    // MARK: Chat tabs (Mission 662)
    //
    // A chat tab is a namespace under its pane key, the same way the secondary
    // pane is a namespace under the project: tab 0 IS the pane key, tab N is
    // `<paneKey>\u{1}tab:<N>`. \u{1} never appears in a project name.
    nonisolated static let chatTabMarker = "\u{1}tab:"

    nonisolated static func chatTabKey(paneKey: String, tab: Int) -> String {
        tab == 0 ? paneKey : paneKey + chatTabMarker + String(tab)
    }

    /// The lane key a pane's tab 0 is known by outside the app (the process
    /// ledger, open-tab presence, named-note matching). Storage still uses the
    /// bare pane key (`chatTabKey` tab 0), so no preference migrates; this is
    /// the one place the outward form is assigned. A pane key (the project, or
    /// `<project>\u{1}secondary`) gains `\u{1}tab:0`; a tab key, a panel key such
    /// as `<project>\u{1}admiral` and the empty string are unchanged. Mirrors
    /// Go `announce.CanonicalLaneKey`.
    nonisolated static func laneKey(forNamespace namespace: String) -> String {
        guard !namespace.isEmpty else { return namespace }
        let parts = namespace.split(separator: "\u{1}", omittingEmptySubsequences: false)
        if parts.count > 1, parts.last?.hasPrefix("tab:") == true { return namespace }
        if parts.dropFirst().contains(where: { $0 != "secondary" }) { return namespace }
        return namespace + chatTabMarker + "0"
    }

    /// The storage namespace for a lane key: the inverse of `laneKey(forNamespace:)`.
    nonisolated static func namespace(forLaneKey key: String) -> String {
        let suffix = chatTabMarker + "0"
        guard key.hasSuffix(suffix) else { return key }
        let base = String(key.dropLast(suffix.count))
        return laneKey(forNamespace: base) == key ? base : key
    }

    /// Two keys name the same tab, reading an old bare pane key as tab 0.
    nonisolated static func sameLaneKey(_ a: String, _ b: String) -> Bool {
        Data(laneKey(forNamespace: a).utf8) == Data(laneKey(forNamespace: b).utf8)
    }

    nonisolated static func isChatTabKey(_ key: String) -> Bool {
        splitChatTabKey(key) != nil
    }

    /// (pane key, tab id) for a tab namespace; nil for a pane's own key.
    nonisolated static func splitChatTabKey(_ key: String) -> (pane: String, tab: Int)? {
        guard let r = key.range(of: chatTabMarker, options: .backwards),
              let id = Int(key[r.upperBound...]), id > 0 else { return nil }
        return (String(key[..<r.lowerBound]), id)
    }

    /// The pane a namespace belongs to: itself for a pane key, the owning
    /// pane for a tab namespace. Checks ChatTabStore's ownership index FIRST
    /// (Mission 667: a tab moved to another pane's strip is still shown
    /// there, not at its string-formula home) before falling through to the
    /// formula -- so a never-moved tab (every tab before 667, and every tab
    /// that stays in the pane it was created in) resolves exactly as before,
    /// byte-for-byte. @MainActor because the ownership index lives on
    /// ChatTabModel; every call site already runs on the main actor (view
    /// bodies, ChatRegistry's own @MainActor methods).
    @MainActor static func basePaneKey(_ key: String) -> String {
        ChatTabStore.currentOwner(of: key) ?? (splitChatTabKey(key)?.pane ?? key)
    }

    /// A registry key made printable for chat_events.log (\u{1} separators).
    nonisolated static func traceKey(_ key: String) -> String {
        key.replacingOccurrences(of: "\u{1}", with: "|")
    }

    private func resolvedAgent(project: String, key: String, requested: String?) -> String {
        if let requested, ChatAgentPrefs.all.contains(requested) { return requested }
        return ChatAgentPrefs.agent(for: project, preferenceKey: key)
    }

    func viewState(for project: String, secondary: Bool = false) -> ProjectViewState {
        viewState(project: project, key: Self.storageKey(for: project, secondary: secondary))
    }

    /// Non-creating lookup: returns a ProjectViewState only if one already
    /// exists for this exact key. repinPick uses this to keep a LIVE pane's
    /// in-memory pick in sync with a persisted repin -- allocating one just to
    /// update it would be a pointless side effect for a chat whose pane was
    /// never opened (e.g. a background/mention turn).
    func existingViewState(key: String) -> ProjectViewState? { viewStates[key] }

    /// The view state for any chat namespace: a pane key or a chat tab.
    func viewState(project: String, key: String) -> ProjectViewState {
        if let s = viewStates[key] { return s }
        let s = ProjectViewState(project: project, prefKey: key)
        viewStates[key] = s
        return s
    }

    /// The chat for `project` IF one already exists -- no creation, no reap.
    ///
    /// `chat(for:)` creates on miss AND reaps other projects' chats. That is
    /// correct when a pane is actually being shown, but it is a MUTATION, and
    /// the window's pane-identity keys call it from a computed property during
    /// body evaluation. With the window evaluating 8x/s under load (measured
    /// 2026-08-11), that ran 8 reap scans a second inside render -- a render
    /// path must be pure, and a destructive one can feed the very churn it is
    /// being asked to identify. Identity only needs the EXISTING instance.
    /// Every RUNNING chat for a project, across both panes and every agent
    /// lane. existingChat(for:) resolves ONE lane (the pane's preferred agent),
    /// so an operator announce reached only that lane: on 2026-09-25 a Claude
    /// chat and a Codex chat were both live on the same project and only the
    /// Claude one received the note. Keys are project[+\u{1}secondary]
    /// +\u{1}agent:<agent>, and \u{1} never appears in a project name.
    func runningChats(for project: String) -> [CommandemChat] {
        Self.runningChatKeys(for: project, in: chats.filter { $0.value.isRunning }.map(\.key))
            .compactMap { chats[$0] }
    }

    nonisolated static func runningChatKeys(for project: String, in keys: [String]) -> [String] {
        let prefix = project + "\u{1}"
        return keys.filter { $0.hasPrefix(prefix) }.sorted()
    }

    /// The running chat whose exact lane address is `address`, or nil. A
    /// one-shot scan (no subscription); the address is per-process, so this
    /// only ever matches a lane that is live in THIS app.
    func runningChat(announceAddress address: String) -> CommandemChat? {
        chats.values.first { $0.isRunning && $0.announceAddress == address }
    }

    func existingChat(for project: String, secondary: Bool = false,
                      agent: String? = nil) -> CommandemChat? {
        existingChat(project: project, key: Self.storageKey(for: project, secondary: secondary),
                     agent: agent)
    }

    func existingChat(project: String, key namespace: String,
                      agent: String? = nil) -> CommandemChat? {
        let provider = resolvedAgent(project: project, key: namespace, requested: agent)
        return chats[Self.chatStorageKey(key: namespace, agent: provider)]
    }

    /// A current mount may need a controller before it has a process. Unlike
    /// chat(for:), preparation must not evict or stop another controller before
    /// the note has been claimed. Mount retirement bounds the retained roots.
    func mountedIdleChat(project: String, key namespace: String, agent: String,
                         mounts: OpenChatTabMounts) -> CommandemChat? {
        guard mounts.captureIdle(project: project, preferenceKey: namespace) != nil else { return nil }
        return witnessedIdleChat(project: project, key: namespace, agent: agent)
    }

    /// Prepare the idle controller for a tab a witness has already vouched for
    /// (mounted or persisted-open). Creates a controller; starts nothing.
    func witnessedIdleChat(project: String, key namespace: String, agent: String) -> CommandemChat? {
        let key = Self.chatStorageKey(key: namespace, agent: agent)
        if let existing = chats[key] { return existing }
        let chat = CommandemChat()
        chat.registryProject = project
        chat.registryPreferenceKey = namespace
        chat.registryAgent = agent
        chats[key] = chat
        return chat
    }

    /// A tab's Persona/Role changed: a running CLAUDE chat of that tab is queued
    /// for the existing deferred restart, which resumes the SAME session on the
    /// user's next message (history kept, nothing spent before that). Returns
    /// whether a live chat was queued; a tab with no live process simply picks
    /// the persona up at its next start.
    @discardableResult
    func queuePersonaSwitch(project: String, preferenceKey: String) -> Bool {
        var queued = false
        for c in chats.values where c.registryProject == project && c.registryPreferenceKey == preferenceKey
            && c.isRunning && ChatTabPersonaMenu.restartsForPersona(engine: c.lastStartedAgent ?? "claude") {
            c.pendingModelSwitch = true
            c.notice = ChatTabPersonaMenu.swapsByMessage(engine: c.lastStartedAgent ?? "claude")
                ? "Persona changed. " + ChatTabPersonaMenu.swapNoticeClaude
                : "Persona changed. Applies on your next message."
            queued = true
        }
        return queued
    }

    /// True when a chat of this tab has a provider session to continue (the
    /// persona new-conversation choice is only meaningful then).
    func hasLiveSession(project: String, preferenceKey: String) -> Bool {
        chats.values.contains {
            $0.registryProject == project && $0.registryPreferenceKey == preferenceKey
                && $0.isRunning && !($0.sessionID ?? "").isEmpty
        }
    }

    func relaunchIdleChat(project: String, key namespace: String, agent: String) -> CommandemChat? {
        guard ChatTabStore.isOpen(namespace: namespace) else { return nil }
        let key = Self.chatStorageKey(key: namespace, agent: agent)
        if let existing = chats[key] { return existing }
        let chat = CommandemChat()
        chat.registryProject = project; chat.registryPreferenceKey = namespace; chat.registryAgent = agent
        chats[key] = chat
        return chat
    }

    /// Production asynchronous barrier; task completion alone does not admit
    /// an individual page. Each visible target is checked through its scope.
    func waitForStartupHistoryBeforeAutomaticStart(model: CommandemModel, reopeningDrainedChats: Bool = false) async {
        // A failed relaunch creates replacement chats after the registry was
        // drained. The old chats' history admission cannot cover these objects.
        if reopeningDrainedChats { didRestoreStartupHistory = false }
        restoreRetainedHistoryOnLaunch(model: model)
        await startupHistoryTask?.value
    }

    // MARK: Deferred eviction

    /// Keys looked up since the last eviction pass. Every one is spared by
    /// the next pass, so a chat a pane body just asked for is never reaped
    /// before the pane has rendered it.
    private var touchedSinceEviction: Set<String> = []
    private var evictionPassScheduled = false

    /// Delay of the follow-up pass that finishes enforcing the cap. It must
    /// outlast a render so the on-screen chats are touched again (and
    /// `displayedPanes` is set) before they could be considered idle.
    static let evictionFollowUpDelay: TimeInterval = 0.25

    private func scheduleDeferredEviction(after delay: TimeInterval = 0) {
        guard !evictionPassScheduled else { return }
        evictionPassScheduled = true
        let run: @Sendable () -> Void = { [weak self] in
            MainActor.assumeIsolated { self?.runDeferredEviction() }
        }
        if delay > 0 {
            DispatchQueue.main.asyncAfter(deadline: .now() + delay, execute: run)
        } else {
            DispatchQueue.main.async(execute: run)
        }
    }

    /// The dead-empty and count-cap reap, off the lookup path. Spares every
    /// key touched since the previous pass plus running and displayed chats.
    private func runDeferredEviction() {
        evictionPassScheduled = false
        let touched = touchedSinceEviction
        touchedSinceEviction = []
        // Reap every OTHER project's chat that is NOT currently
        // running. Never-started and stopped/exited chats hold nothing
        // unrecoverable: a revisit re-creates the chat and
        // resume-replays the transcript (the design's own fallback).
        // Only live background sessions (and the requested project)
        // are kept, so the registry is bounded by ACTIVE chats, not by
        // how many projects were browsed. (`everStarted` was the wrong
        // predicate — it's set on the universal start path, so the old
        // reap never fired.) Keys are snapshotted first: mutating
        // `chats` while iterating it is undefined.
        // Keep any chat that still HOLDS something: a loaded transcript is
        // not disposable just because its process has exited.
        //
        // The old predicate reaped on `isRunning` alone, and that was fatal in
        // a SPLIT window showing two projects: each pane's lookup evicted the
        // OTHER pane's chat, so the two reaped each other on every render.
        // The registry handed out a brand-new empty instance each time and
        // orphaned the one that had just replayed 81 messages -- the pane
        // showed "No messages to show yet" while a fully loaded chat sat
        // unreferenced. Confirmed by logging ObjectIdentifier from the empty
        // overlay: a different object every frame, all with msgs=0.
        let dead = chats.keys.filter {
            guard !touched.contains($0), !isDisplayed($0), let c = chats[$0] else { return false }
            // A chat must have HAD its chance before it can be called dead.
            // A freshly-created one has not started yet (start() is async and
            // claude takes ~3s), so without `everStarted` a sibling pane's
            // lookup destroys it in the SAME render pass -- which is exactly
            // what happened in a split window: the two panes reaped each
            // other's chats on every render, so the registry handed out a new
            // empty instance every frame and orphaned the one that had just
            // replayed 81 messages. The pane showed "No messages to show yet"
            // while a fully loaded chat sat unreferenced.
            return c.everStarted && !c.isRunning && !c.hasMessages
        }
        for k in dead {
            ChatTrace.noteOffMain("registry-eviction key=\(Self.traceKey(k)) reason=dead-empty touched=\(touched.count)")
            chats[k]?.endRecoveryLifetime(reason: "registry-eviction")
            chats[k]?.stop()
            chats.removeValue(forKey: k)
        }
        // Bound the registry by COUNT, not just liveness.
        //
        // Sparing chats that hold messages (the split-pane fix) removed the
        // only thing that reclaimed them: browse 30 projects and 30
        // transcripts stay resident, each up to maxRetainedHistory rows with
        // 16KB of historical text apiece. That is a slow, unbounded climb
        // measured at ~398MB after an evening's use -- a leak this fix
        // introduced, traded for correctness without noticing.
        //
        // Keep the most recent idle chats, drop the oldest. A dropped
        // transcript is NOT lost: revisiting the project re-creates the chat
        // and resume-replays it, which is the design's own fallback.
        if chats.count > Self.maxRetainedChats {
            for k in idleOrder where chats.count > Self.maxRetainedChats {
                // Spare running chats, the requested project, and the chats a
                // visible pane is hosting (see `displayedChatsByPane` -- evicting an
                // on-screen chat blanks the pane; the 2026-08-09 field report).
                guard !touched.contains(k), !isDisplayed(k),
                      let c = chats[k], !c.isRunning else { continue }
                ChatTrace.noteOffMain("registry-eviction key=\(Self.traceKey(k)) reason=count-cap count=\(chats.count) touched=\(touched.count)")
                c.endRecoveryLifetime(reason: "registry-eviction")
                c.stop()
                chats.removeValue(forKey: k)
                idleOrder.removeAll { $0 == k }
            }
        }
        // Still over the bound only because this pass spared touched keys:
        // run once more (touched is now empty) so the cap is eventually enforced.
        if !touched.isEmpty, chats.count > Self.maxRetainedChats { scheduleDeferredEviction(after: Self.evictionFollowUpDelay) }
    }

    func chat(for project: String, secondary: Bool = false,
              agent: String? = nil) -> CommandemChat {
        chat(project: project, key: Self.storageKey(for: project, secondary: secondary),
             agent: agent)
    }

    /// The chat for any namespace (a pane key or a chat tab). Displayed-pane
    /// bookkeeping is by the BASE pane key, so the selected tab's chat is the
    /// one protected from eviction while its pane is on screen.
    func chat(project: String, key namespace: String,
              agent: String? = nil) -> CommandemChat {
        let provider = resolvedAgent(project: project, key: namespace, requested: agent)
        let paneKey = Self.basePaneKey(namespace)
        let key = Self.chatStorageKey(key: namespace, agent: provider)
        touchedSinceEviction.insert(key)
        if let c = chats[key] {
            if displayedPanes.contains(paneKey), isSelectedNamespace(namespace) {
                displayedChatsByPane[paneKey] = key
            }
            return c
        }
        // Eviction never runs inside a lookup (2026-12-11 storm: a project
        // switch made the count cap evict the ON-SCREEN secondary chat, the
        // second pane recreated it, and the next lookup evicted it again; the
        // remount ping-pong bumped ChatIdentityMemo's generation 4400 times in
        // 4 minutes and ended in an AppKit update-constraints exception).
        // displayedPanes is only set after render, so a guard at lookup time
        // cannot see the chat a pane is about to show. The lookup records its
        // key and one coalesced pass runs on the next main-queue turn.
        idleOrder.removeAll { $0 == key }
        idleOrder.append(key)
        scheduleDeferredEviction()
        let c = CommandemChat()
        if let recoveryInbox { c.bindPrivacyRecoveryInbox(recoveryInbox) }
        // Attribution from birth: chat_events.log lines used to print an
        // EMPTY project for any instance that traced before start() set
        // startedProject (exactly the churn instances in eviction/launch
        // bursts), which made the 2026-08-09 blank-pane trail untraceable.
        c.registryProject = project
        c.registryAgent = provider
        c.registryPreferenceKey = namespace
        chats[key] = c
        if displayedPanes.contains(paneKey), isSelectedNamespace(namespace) {
            displayedChatsByPane[paneKey] = key
        }
        return c
    }

    // Non-creating lookup: returns the chat if it exists and is running,
    // nil otherwise. Used by the overview to show live streams without
    // lazily creating chats for projects the user hasn't visited.
#if DEBUG
    var liveChatCountForTesting: Int { chats.count }
#endif

    func activeChat(for project: String, secondary: Bool = false,
                    agent: String? = nil) -> CommandemChat? {
        guard let c = existingChat(for: project, secondary: secondary, agent: agent),
              c.isRunning else { return nil }
        return c
    }

    // All running chats, keyed by project name. The overview iterates
    // this to show live stream cards without creating new chats.
    var activeChats: [(project: String, chat: CommandemChat)] {
        chats.compactMap { (_, v) in v.isRunning ? (project: v.registryProject, chat: v) : nil }
            .sorted { $0.project < $1.project }
    }

    /// Resolved at dispatch time, after a staggered launch delay. Kept as
    /// one action boundary so retirement can be checked before allocation.
    func armedLaunchChat(for project: String) -> CommandemChat? {
        guard ChatTabStore.isOpen(namespace: project) else { return nil }
        return chat(for: project)
    }

    // One-shot per process: the launch "resume ALL armed full-auto sessions"
    // pass must run exactly once even though the stream connector (its trigger)
    // can reconnect.
    private static var didResumeArmedOnLaunch = false

    // resumeArmedFullAutoOnLaunch background-starts every project whose chat had
    // full auto armed, so after a relaunch/reboot the work picks back up with no
    // clicks (the aggressive mode the user runs during development). Each start
    // sets the SAME controlKey the pane will compute, so opening the pane later
    // REATTACHES rather than restarting. Spawns are staggered so N claude cold
    // starts don't thundering-herd. No-op unless restartMode == "all".
    func resumeArmedFullAutoOnLaunch(model: CommandemModel) {
        guard !Self.didResumeArmedOnLaunch else { return }
        guard ChatAutoContinuePrefs.shouldResumeAllOnLaunch else { return }
        guard model.commandemPath != nil else { return } // wait until the binary resolved
        // Respect the emergency brake: if `commandem kill` is active, do NOT
        // mass-resume full-auto sessions on launch. (--clear + relaunch resumes.)
        guard !KillSentinel.active else { return }
        Self.didResumeArmedOnLaunch = true
        let projects = ChatAutoContinuePrefs.armedProjects()
        for (i, project) in projects.enumerated() {
            DispatchQueue.main.asyncAfter(deadline: .now() + Double(i) * 1.2) { [weak self] in
                guard let self else { return }
                guard let c = self.armedLaunchChat(for: project) else { return }
                guard !c.isRunning else { return } // already open/running
                let agent = ChatAgentPrefs.agent(for: project)
                let mode = ChatModePrefs.mode(for: project, agent: agent)
                let modelName = ChatModelPrefs.model(for: project, agent: agent)
                let effort = ChatEffortPrefs.effort(for: project, agent: agent)
                let account = AgentAccountPrefs.supports(agent) ? AgentAccountPrefs.account(agent: agent, for: project) : "default"
                let sessionPref = AgentAccountPrefs.sessionPreferenceKey(project, agent: agent,
                                                                          account: account)
                let resume = CommandemChat.resumeID(
                    agent: agent, pick: ChatPickPrefs.pick(for: sessionPref, agent: agent),
                    project: project, preferenceKey: sessionPref)
                let autonomy = ChatAutonomyPrefs.effective(agent: agent, defaults: TestPrefsOverride.defaults)
                let allowElev = TestPrefsOverride.defaults.bool(forKey: "commandem.chatAllowElevated")
                let allowOver = TestPrefsOverride.defaults.bool(forKey: "commandem.chatAllowOverride")
                c.controlKey = CommandemChat.controlKey(
                    project: project, resume: resume, mode: mode, agent: agent, autonomy: autonomy,
                    allowElevated: allowElev, allowOverride: allowOver)
                    + (AgentAccountPrefs.supports(agent) ? "|account:\(account)" : "")
                c.start(commandemPath: model.commandemPath, project: project, mode: mode,
                        resume: resume, model: modelName, effort: effort, agent: agent, account: account,
                        workbench: ChatWorkbenchPrefs.enabled(
                            for: project, prefKey: project, agent: agent))
            }
        }
    }

    // Window/app teardown: stop every live chat so no orphan `commandem
    // chat` / claude processes survive. Idempotent.
    func stopAllForWindowClose() {
        LiveChatRelaunchRecovery.active?.windowClosing()
        stopAll(preserveForRelaunch: true)
    }
    func stopAll(preserveForRelaunch: Bool = false) {
        LiveChatRelaunchRecovery.active?.cancelAutomaticRecovery(discardPending: !preserveForRelaunch)
        startupHistoryTaskID = nil; startupHistoryTask?.cancel(); startupHistoryTask = nil
        for c in chats.values {
            c.endRecoveryLifetime(reason: "registry-closed")
            c.stop(preserveRelaunchSnapshot: preserveForRelaunch, limitResumeCancelSource: .teardown)
        }
        chats.removeAll()
    }

    // Graceful, preference-driven counterpart to stopAll() for app quit and
    // relaunch (mission m-1066c30f). Every idle chat stops immediately, same
    // as stopAll(); every BUSY chat is paused per
    // ChatLifecyclePrefs.pauseOnQuit (bounded wait / drain / stop now), and
    // every chat's unsent/held text is persisted regardless of outcome.
    // `completion` runs exactly once, after every chat has actually torn
    // down -- callers (SnapshotDelegate.applicationShouldTerminate) defer
    // real app termination until then via
    // NSApp.reply(toApplicationShouldTerminate:).
    //
    // `boundSeconds` lets Relaunch use a shorter wait than Quit, and
    // `onWaiting` reports how many BUSY chats are still being waited on, so
    // the wait is visible instead of reading as a press that did nothing.
    //
    // `forRelaunch` (Mission m-60289f3a, task 768.9): passed `true` only by
    // `AppUpdateWatch.relaunch()`, so a transport-capable chat DETACHES
    // instead of fully stopping -- the relaunched instance's reservation
    // step can then reattach it. The default `false` is what
    // `Snapshot.swift`'s plain-Quit `applicationShouldTerminate` still
    // calls, unchanged.
    func stopAllForQuit(boundSeconds: TimeInterval = ChatLifecyclePrefs.boundedWaitSeconds,
                        forRelaunch: Bool = false,
                        onWaiting: ((Int) -> Void)? = nil,
                        completion: @escaping () -> Void) {
        startupHistoryTaskID = nil; startupHistoryTask?.cancel(); startupHistoryTask = nil
        let policy = ChatLifecyclePrefs.pauseOnQuit
        let live = Array(chats.values)
        LiveChatRelaunchRecovery.active?.freezeForQuit(live)
        chats.removeAll()
        let afterSnapshot: () -> Void = {
            if let recovery = LiveChatRelaunchRecovery.active { recovery.finishQuit(completion) }
            else { completion() }
        }
        guard !live.isEmpty else { afterSnapshot(); return }
        var remaining = live.count
        var waiting = live.filter { $0.busy && policy != .never }
        pausingForQuit = waiting
        onWaiting?(waiting.count)
        for c in live {
            c.endRecoveryLifetime(reason: "app-exit")
            c.evidenceStopReason = "quit"
            c.pauseForQuit(policy: policy, boundSeconds: boundSeconds, forRelaunch: forRelaunch) { [weak self] in
                if let i = waiting.firstIndex(where: { $0 === c }) {
                    waiting.remove(at: i)
                    self?.pausingForQuit = waiting
                    onWaiting?(waiting.count)
                }
                remaining -= 1
                if remaining == 0 { afterSnapshot() }
            }
        }
    }

    /// Chats a quit/relaunch is still waiting on (busy mid-turn).
    private var pausingForQuit: [CommandemChat] = []

    /// Stop waiting: finish every pending quit-pause now. Each finish runs the
    /// same stop + persist path the timer would, so nothing is orphaned.
    func forceFinishQuit() {
        let pending = pausingForQuit
        pausingForQuit = []
        for c in pending { c.forceFinishPauseForQuit() }
    }
}

#if DEBUG
// Test seams for ReconcileHistoryTests. The reconcile path decides whether a
// resumed conversation is DISPLAYED at all, and it failed silently and
// permanently once (an empty replay wiped a good transcript, then cached the
// emptiness). That is worth a few lines of exposure to pin.
extension CommandemChat {
    func testSeedPreload(sid: String, messages msgs: [ChatMessage]) {
        messages = msgs
        setPreloadedSIDForTesting(sid)
    }
    func testSetHistoryBuffer(_ b: [ChatMessage]) { setHistoryBufferForTesting(b) }
    func testSetSessionID(_ id: String) { setSessionIDForTesting(id) }
    func testReconcileHistory() { reconcileHistoryForTesting() }
    /// Seeds a live transcript WITHOUT arming a preload -- the state a running
    /// session is in just before a restart.
    func testSetMessages(_ msgs: [ChatMessage]) { messages = msgs }
    /// Drives the start()-side transcript decision (keep vs clear) without
    /// spawning a process -- the seam for the restart-shaped cases.
    func testPrepareForStart(resume: String?, fork: Bool, project: String = "proj") {
        prepareTranscriptForStart(resume: resume, fork: fork, project: project)
    }
    /// Seeds heldSends directly (private(set) elsewhere) -- the graceful
    /// pause-for-quit persistence tests need a held queue without driving a
    /// real quota-hold episode end to end.
    func testSetHeldSends(_ items: [HeldSend]) { heldSends = items }
    func testArmHeldResumeReceipt() { heldResumeDeliveryGeneration = generation }
    /// Drives the exact call a "historical: true" stream event makes --
    /// the seam for pinning discardLateHistoricalReplay without needing a
    /// real stream-json event decoded off a fake process.
    func testAppendHistorical(_ m: ChatMessage) { appendHistory(m) }
    var testHistoryBufferCount: Int { historyBuffer.count }
    /// Observes every `messages` assignment, so a test can prove the array
    /// never transits through empty during a replacement.
    func testObserveMessages(_ cb: @escaping ([ChatMessage]) -> Void) {
        messagesObserverForTesting = cb
    }

    // Mission m-60289f3a, task 768.9: detach-vs-stop relaunch-teardown seams.
    // Seeds the fields `detachForRelaunchIfTransportCapable`'s guard reads,
    // without a real `start()` spawn (a transport host + bridge pair), so
    // the decision itself -- and the real-process proof that no signal ever
    // reaches a transport-capable chat's bridge -- can be driven directly.
    // The real production collector; tests do not install a synthetic cohort.
    func testRecordRelaunchIdleBaseline() async -> Bool { await recordRelaunchIdleBaseline() }
    func testScheduleInitialRelaunchBaseline() { scheduleInitialRelaunchBaseline() }

    func testSeedTransportCapableProcess(_ process: Process, transportDir: String,
                                         stdin: FileHandle? = nil, stdoutRead: FileHandle? = nil) {
        self.process = process
        self.transportDir = transportDir
        self.stdin = stdin
        self.stdoutRead = stdoutRead
    }
    // Finite local stdin receiver for the automatic named-mailbox pipeline.
    // Preserve production's refusal to deliver automatic notes to unix-v1.
    func testSeedLimitResumeStdioProcess(_ process: Process, stdin: FileHandle) {
        self.process = process
        self.stdin = stdin
        self.transportDir = nil
    }
    var testTransportDir: String? { transportDir }
    var testProcessIsSet: Bool { process != nil }
}
#endif

// Exact launch-recovery observations remain owned by this controller. Ledger
// strings and passive open-tab reports never become process authority here.
extension CommandemChat {
    var relaunchPrivacyForbidsRetention: Bool {
        incognitoActive || lastStartArgs?.privacyMode.usesEphemeralRetention == true
    }
    private struct RelaunchQuotaBinding {
        let config: ChatTabStartupConfiguration
        let session: String
        let generation: Int
        let identity: LiveChatSessionIdentity

        func matches(project: String, agent: String, account: String, model: String, resume: String?) -> Bool {
            config.project == project && config.agent == agent && config.model == model
                && LiveChatSessionIdentity.canonicalAccount(config.account) == LiveChatSessionIdentity.canonicalAccount(account)
                && (resume == session || resume == config.resume)
        }
    }

    private func currentRelaunchQuota(_ binding: RelaunchQuotaBinding) -> ChatTabStartupConfiguration? {
        let config = binding.config
        guard !KillSentinel.active, !ownerSentSinceLaunch, relaunchTurnGuard == nil,
              pendingConfirm == nil, pendingPlan == nil, !relaunchPrivacyForbidsRetention,
              generation == binding.generation || (isRunning && generation == binding.generation &+ 1),
              AdmiralTab.isTab(namespace: config.key) || ChatTabStore.isOpen(namespace: config.key),
              ChatRegistry.shared.existingChat(project: config.project, key: config.key, agent: config.agent) === self,
              LiveChatSessionOwnership.shared.owner(of: binding.identity) === self,
              let current = ChatTabStartupConfiguration.read(.init(project: config.project, preferenceKey: config.key,
                agent: config.agent, chatStarted: false, ephemeral: false, fileTab: false, commandemPath: config.path)),
              current.selectionSettings == config.selectionSettings,
              Self.permitsRelaunchQuotaSession(current, session: binding.session) else { return nil }
        return current
    }

    private static func permitsRelaunchQuotaSession(_ config: ChatTabStartupConfiguration, session: String) -> Bool {
        Data((config.resume ?? "").utf8) == Data(session.utf8)
            || (config.pick == ["auto"] && (config.resume == nil || config.resume == "@latest"))
    }

    func restoreRelaunchQuota(_ tab: LiveChatRelaunchPlan.Observed,
                              configuration config: ChatTabStartupConfiguration) async -> String? {
        guard canStartMountedNamedAnnounce, !ownerSentSinceLaunch, relaunchTurnGuard == nil,
              !KillSentinel.active, tab.privacy == "standard", tab.awaitingDecision != true,
              tab.quotaBlocked == true, let session = tab.sessionID,
              Self.permitsRelaunchQuotaSession(config, session: session),
              let identity = LiveChatSessionIdentity(provider: config.agent, account: config.account, session: session)
        else { return nil }
        let epoch = generation
        let account = Self.limitResumeAccount(config.account)
        let snap = unsentStorageKey.flatMap(ChatUnsentPrefs.load(for:))
        let boundHold = snap.flatMap { snapshot -> ChatUnsentPrefs.Snapshot? in
            guard snapshot.holdSessionID == session, snapshot.holdAgent == config.agent,
                  snapshot.holdAccount.map(Self.limitResumeAccount) == account,
                  snapshot.holdModel == config.model, snapshot.holdStartedAt != nil,
                  snapshot.holdResetsAt != nil else { return nil }
            return snapshot
        }
        var client = ChatLimitResumeClient.live(commandemPath: config.path)
        let intent: ChatLimitResumeIntent?
        if boundHold?.holdRequiresUsageGate != false, ["claude", "codex"].contains(config.agent),
           ChatLimitResumePrefs.enabled(for: config.key) {
#if DEBUG
            if let injected = limitResumeClientForTesting { client = injected }
            if let lookup = limitResumeLookupForTesting { intent = await lookup() }
            else {
                intent = try? await ChatLimitResumeTransport.lookup(commandemPath: config.path,
                    project: config.project, preferenceKey: config.key, agent: config.agent,
                    account: account, sessionID: session)
            }
#else
            intent = try? await ChatLimitResumeTransport.lookup(commandemPath: config.path,
                project: config.project, preferenceKey: config.key, agent: config.agent,
                account: account, sessionID: session)
#endif
        } else { intent = nil }
        guard !Task.isCancelled, generation == epoch, canStartMountedNamedAnnounce,
              relaunchTurnGuard == nil, !ownerSentSinceLaunch else { return nil }

        let controller: ChatLimitResumeController?
        if let intent {
            guard intent.spec.project == config.project, intent.spec.preferenceKey == config.key,
                  intent.spec.binding.agent == config.agent, intent.spec.binding.account == account,
                  intent.spec.binding.sessionID == session,
                  intent.spec.resetDate != nil,
                  snap?.holdSessionID == nil || boundHold != nil else { return nil }
            let restored = ChatLimitResumeController(client: client) { [weak self] _, _ in
                guard let self, let binding = self.restoredQuotaBinding else { return false }
                return self.currentRelaunchQuota(binding) != nil && self.process == nil
            }
            guard restored.restore(intent) else { return nil }
            controller = restored
        } else {
            guard let boundHold, boundHold.holdRequiresUsageGate == false,
                  boundHold.holdResetSource == ResumeSource.provider.rawValue else { return nil }
            controller = nil
        }
        if let owner = LiveChatSessionOwnership.shared.reserve(identity, for: self) {
            showSessionOwner(owner)
            return nil
        }
        let binding = RelaunchQuotaBinding(config: config, session: session, generation: epoch, identity: identity)
        guard currentRelaunchQuota(binding) != nil else {
            LiveChatSessionOwnership.shared.release(identity, for: self)
            return nil
        }
        sessionReservation = identity
        restoredQuotaBinding = binding
        lastStartArgs = StartArgs(commandemPath: config.path, project: config.project, mode: config.mode,
            model: config.model, effort: config.effort, agent: config.agent, account: config.account,
            workbench: config.workbench, noSeed: false, privacyMode: config.privacy)
        lastRealTurnAt = tab.lastTurnAt
        if let controller, let intent {
            restoredLimitResumeSpec = intent.spec
            limitResumeSpec = intent.spec
            limitResumeController = controller
        }
        limitResumeControlsAutomaticReset = true
        quotaHold = QuotaHold(kind: boundHold?.holdCredits == true ? .credits : .limit,
            reason: "Provider usage limit", resetsAt: intent?.spec.resetDate ?? boundHold?.holdResetsAt,
            hits: 1, startedAt: boundHold?.holdStartedAt ?? Date(),
            sendAtReset: boundHold?.holdSendAtReset ?? false, midTurn: boundHold?.holdMidTurn ?? tab.midTurn,
            agent: config.agent, account: account, model: config.model, family: boundHold?.holdFamily)
        if controller == nil { scheduleHoldRelease() }
        return session
    }

    func canColdStartLimitResume(_ record: NamedAnnounceRecord) -> Bool {
        guard let binding = record.auto_resume, let parked = restoredQuotaBinding, process == nil,
              generation == parked.generation, currentRelaunchQuota(parked) != nil,
              matchesLimitResume(binding: binding, id: record.id), let reset = limitResumeSpec?.resetDate,
              Date() >= reset else { return false }
        return true
    }

    func mayColdStartLimitResume(_ record: NamedAnnounceRecord) async -> Bool {
        guard canColdStartLimitResume(record), let spec = limitResumeSpec,
              let controller = limitResumeController else { return false }
        return await controller.mayDeliverNamed(spec: spec, id: record.id, now: Date())
            && canColdStartLimitResume(record)
    }

    func startClaimedLimitResume(_ record: NamedAnnounceRecord) -> Bool {
        guard canColdStartLimitResume(record), let parked = restoredQuotaBinding,
              let config = currentRelaunchQuota(parked) else { return false }
        limitResumeInternalLifecycle = true
        defer { limitResumeInternalLifecycle = false }
        config.start(self, exactResume: parked.session, expectedGeneration: parked.generation)
        return generation == parked.generation &+ 1 && isRunning
    }

    func abandonClaimedLimitResume(_ record: NamedAnnounceRecord) {
        guard let binding = record.auto_resume, limitResumeSpec?.binding == binding else { return }
        cancelLimitResume(source: .releaseFailure)
    }

    func claimedLimitResumeReady(_ record: NamedAnnounceRecord) -> Bool {
        guard let binding = record.auto_resume, let parked = restoredQuotaBinding,
              generation == parked.generation &+ 1, currentRelaunchQuota(parked) != nil,
              matchesLimitResume(binding: binding, id: record.id),
              exactResumedSessionReady(binding.sessionID), sessionID == binding.sessionID,
              capabilityProvider == binding.agent, limitResumeObservedAccount == binding.account,
              namedAnnounceTransportReady else { return false }
        return true
    }

    private func retireRestoredQuota(keepSessionOwnership: Bool = false) {
        guard let parked = restoredQuotaBinding else { return }
        restoredQuotaBinding = nil
        holdReleaseItem?.cancel(); holdReleaseItem = nil
        if !keepSessionOwnership {
            LiveChatSessionOwnership.shared.release(parked.identity, for: self)
            if sessionReservation == parked.identity { sessionReservation = nil }
        }
        if let key = unsentStorageKey, let snap = ChatUnsentPrefs.load(for: key) {
            restoredUnsent = [snap.pendingResend].compactMap { $0 } + snap.held
            ChatUnsentPrefs.clear(for: key)
        }
    }

    private func fireRestoredSwiftHold(_ parked: RelaunchQuotaBinding, now: Date = Date()) {
        guard !restoredSwiftClaimInFlight, let hold = quotaHold, let at = hold.resetsAt, at <= now,
              hold.resumeSource == .provider else { return }
        guard let config = currentRelaunchQuota(parked),
              let tab = relaunchObservation, let key = unsentStorageKey else {
            retireRestoredQuota()
            quotaHold = nil
            limitResumeControlsAutomaticReset = false
            return
        }
        let snap = ChatUnsentPrefs.load(for: key)
        let queued = [snap?.pendingResend].compactMap { $0 } + (snap?.held ?? [])
        let continueTurn = queued.isEmpty && hold.midTurn
        guard (continueTurn || (hold.sendAtReset && !queued.isEmpty)),
              !continueTurn || probeAllowsLimitResetContinue(now: now) else {
            retireRestoredQuota()
            quotaHold = nil
            limitResumeControlsAutomaticReset = false
            notice = "The limit reset. The chat is ready to reopen."
            return
        }
        let directory = CommandemSupportDir.resolved.appendingPathComponent("chat_relaunch")
        restoredSwiftClaimInFlight = true
        Task { @MainActor [weak self] in
            let claimed = await Task.detached(priority: .utility) {
                LiveChatRelaunchFile.claimContinuation(tab, directory: directory, quotaEpisode: hold.startedAt)
            }.value
            guard let self else { return }
            self.restoredSwiftClaimInFlight = false
            guard self.restoredQuotaBinding?.identity == parked.identity,
                  self.currentRelaunchQuota(parked) != nil, self.quotaHold == hold else { return }
            self.retireRestoredQuota(keepSessionOwnership: claimed)
            self.quotaHold = nil
            self.limitResumeControlsAutomaticReset = false
            guard claimed else { return }
            config.start(self, exactResume: parked.session, expectedGeneration: parked.generation)
            let deadline = ContinuousClock.now + RelaunchReadinessWatch.deadline
            while ContinuousClock.now < deadline, self.generation == parked.generation &+ 1,
                  self.isRunning, self.currentRelaunchQuota(parked) != nil {
                if self.canAcceptNamedAnnounce, self.exactResumedSessionReady(parked.session),
                   config.agent != "claude" || self.sessionID == parked.session {
                    if continueTurn {
                        self.sendNamedAnnounce(Self.autoContinuePrompt, automaticReason: .quotaResume,
                            authorship: .automatic) { _ in }
                    } else {
                        self.restoredUnsent = []
                        for item in queued {
                            self.send(item.text, images: item.images, wire: item.wire, roadmapRef: item.roadmapRef,
                                      force: true, tierRouted: true, automaticReason: .quotaResume)
                        }
                    }
                    return
                }
                do { try await Task.sleep(for: .milliseconds(200)) } catch { return }
            }
        }
    }

    var relaunchTurnGuard: ChatTurnGuardPrefs.Mark? {
        unsentStorageKey.flatMap { ChatTurnGuardPrefs.mark(for: $0) }
    }

    func rememberRelaunchActivity(_ date: Date?) {
        guard let date, lastRealTurnAt.map({ date > $0 }) ?? true else { return }
        lastRealTurnAt = date
        LiveChatRelaunchRecovery.active?.observed(self)
    }

    var relaunchObservation: LiveChatRelaunchPlan.Observed? {
        let live = process?.isRunning == true
        guard !relaunchSnapshotStopping, live || quotaHold?.resetsAt != nil || limitResumeSpec != nil,
              !isMentionTurn, relaunchTurnGuard != .stopped,
              !relaunchPrivacyForbidsRetention, let args = lastStartArgs,
              !registryPreferenceKey.isEmpty,
              Data(args.project.utf8) == Data(registryProject.utf8),
              Data(args.agent.utf8) == Data(registryAgent.utf8) else { return nil }
        return .init(project: args.project, namespace: registryPreferenceKey, agent: args.agent,
            account: args.account, sessionID: restoredQuotaBinding?.session ?? sessionID ?? confirmedResumeSession, live: live,
            midTurn: busy || providerTurnOpen || quotaHold?.midTurn == true, privacy: "standard",
            awaitingDecision: pendingConfirm != nil || pendingPlan != nil || flaggedTurn != nil || relaunchTurnGuard == .approval,
            quotaBlocked: quotaHold != nil || limitResumeSpec != nil || Self.autoContinueQuotaHalt(rateLimit?.severity),
            lastTurnAt: lastRealTurnAt, workInFlight: relaunchWorkSignals.any)
    }

    /// Read-only view of the private provider-turn flag for the relaunch work-in-flight signals.
    var relaunchProviderTurnOpen: Bool { providerTurnOpen }

    private func releaseSessionOwnership() {
        for identity in [sessionReservation, observedSessionOwnership].compactMap({ $0 }) {
            LiveChatSessionOwnership.shared.release(identity, for: self)
        }
        sessionReservation = nil
        observedSessionOwnership = nil
    }

    /// Provider-selected destinations must be claimed before a wire event
    /// publishes a session ID or updates the persisted resume pick.
    private func admitReportedSession(_ session: String) -> Bool {
        guard let args = lastStartArgs,
              let identity = LiveChatSessionIdentity(provider: args.agent, account: args.account, session: session)
        else { return true }
        if let owner = LiveChatSessionOwnership.shared.reserve(identity, for: self) {
            stop()
            showSessionOwner(owner)
            return false
        }
        if let previous = observedSessionOwnership, previous != identity, previous != sessionReservation {
            LiveChatSessionOwnership.shared.release(previous, for: self)
        }
        observedSessionOwnership = identity
        return true
    }

    private func showSessionOwner(_ owner: CommandemChat) {
        let line = owner.registryProject == registryProject
            ? "This conversation is already open in another tab."
            : "This conversation is already open in a tab in \(owner.registryProject)."
        showRelaunchReattachFailure(line, reopen: { [weak owner] in
            guard let owner else { return }
            if AdmiralTab.isTab(namespace: owner.registryPreferenceKey) {
                AdmiralWakeWiring.openPanel()
                return
            }
            guard ChatTabStore.isOpen(namespace: owner.registryPreferenceKey) else { return }
            let registry = ChatRegistry.shared
            let pane = ChatRegistry.basePaneKey(owner.registryPreferenceKey)
            guard let id = ChatTabStore.state(for: pane).ids.first(where: {
                Data(ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: pane).utf8)
                    == Data(owner.registryPreferenceKey.utf8)
            }) else { return }
            if ChatTabSelection.select(id, inPane: pane, project: owner.registryProject, registry: registry) != .refused {
                registry.viewState(project: owner.registryProject, key: pane).tab = .chat
            }
        })
    }

    /// True when a relaunch continuation went out on an exact `--resume <id>` start and the provider's
    /// own init now names a different session. Claude only reports it after the first input.
    func relaunchSessionMismatch(reported: String) -> Bool {
        guard exactResumeGeneration == generation, relaunchContinuationGeneration == generation,
              let requested = requestedResume, !requested.isEmpty, requested != "@latest" else { return false }
        return Data(requested.utf8) != Data(reported.utf8)
    }

    func showRelaunchInterruption(_ detail: String, awaitingNativeSession session: String? = nil) {
        unconfirmedRelaunch = session.map { ($0, generation, detail) }
        if relaunchReconnectingSince != nil { relaunchResume = nil } // this notice replaces "Reconnecting"
        interruptedNotice = true; notice = detail
    }
    private func clearUnconfirmedRelaunch(session: String) {
        guard let warning = unconfirmedRelaunch, warning.generation == generation,
              Data(warning.session.utf8) == Data(session.utf8) else { return }
        unconfirmedRelaunch = nil
        guard interruptedNotice, notice == warning.detail else { return }
        interruptedNotice = false
        notice = nil
    }

    /// Claude can confirm exact resume in hello and ready without init/session
    /// until input. History-only fallback is deliberately not confirmation.
    func exactResumedSessionReady(_ session: String) -> Bool {
        guard exactResumeGeneration == generation, canAcceptNamedAnnounce,
              Data((confirmedResumeSession ?? "").utf8) == Data(session.utf8) else { return false }
        if let sessionID { return Data(sessionID.utf8) == Data(session.utf8) }
        return lastStartArgs?.agent == "claude"
    }
    func admitsRelaunchHistory(_ candidate: ChatStartupHistory.Candidate, path: String) -> Bool {
        guard ChatStartupHistory.isCurrent(candidate), let executable = ChatHistoryExecutableIdentity.inspect(path),
              let scope = savedHistoryScope(presentationGeneration: 0, commandemIdentity: executable.identity) else { return false }
        return [scope.project, scope.provider, scope.account, scope.session].map { Data($0.utf8) }
            == [candidate.project, candidate.provider, candidate.account, candidate.session].map { Data($0.utf8) }
    }
    static let relaunchResumePrompt = "Continue where you left off; the app restarted during your last reply."

    func relaunchResumeFacts(interrupted: Bool, enabled: Bool, alreadyResumed: Bool = false) -> RelaunchResumeFacts {
        .init(interrupted: interrupted,
              enabled: AdmiralTab.isTab(namespace: registryPreferenceKey)
                  || ProbePrefs.enabled(.restartContinue, chatKey: unsentStorageKey, TestPrefsOverride.defaults, kindBase: enabled),
              quotaHold: quotaHold != nil || Self.autoContinueQuotaHalt(rateLimit?.severity),
              privacyReview: privacyIssue != nil || relaunchPrivacyForbidsRetention,
              pendingApproval: pendingConfirm != nil || pendingPlan != nil || flaggedTurn != nil,
              ownerSentSinceRestart: ownerSentSinceLaunch || !heldSends.isEmpty || pendingResend != nil,
              alreadyResumed: alreadyResumed)
    }

    func showAdmiralLaunchReport(_ line: String) {
        guard AdmiralTab.isTab(namespace: registryPreferenceKey), !relaunchPrivacyForbidsRetention else { return }
        // A preloaded transcript or an earlier recovery pass can already carry a
        // launch report. The current report replaces it at the top of the chat.
        let priorMessages = messages.filter {
            $0.role != "system" || (!$0.text.hasPrefix("Admiral online.") && !$0.text.hasPrefix("Admiral unavailable:"))
        }
        messages = [ChatMessage(role: "system", text: line)] + priorMessages
    }

    var admiralLaunchWakePending: Bool {
        guard admiralLaunchWakeGeneration == generation, case .pending = relaunchResume else { return false }
        return true
    }

    private func canSendAdmiralLaunchWake(session: String?, generation expected: Int) -> Bool {
        guard AdmiralTab.isTab(namespace: registryPreferenceKey), generation == expected,
              exactResumeGeneration == expected, canAcceptNamedAnnounce, !busy,
              !KillSentinel.active, relaunchTurnGuard == nil,
              RelaunchResumePolicy.decide(relaunchResumeFacts(interrupted: true, enabled: true)) == .autoSend
        else { return false }
        if let session { return exactResumedSessionReady(session) }
        return requestedResume == nil && confirmedResumeSession == nil
    }

    @discardableResult
    func scheduleAdmiralLaunchWake(_ text: String, session: String?, expectedGeneration: Int) -> Bool {
        guard relaunchContinuationGeneration != expectedGeneration,
              canSendAdmiralLaunchWake(session: session, generation: expectedGeneration) else { return false }
        relaunchContinuationGeneration = expectedGeneration
        admiralLaunchWakeGeneration = expectedGeneration
        let countdown = RelaunchResumeCountdown(startedAt: Date())
        relaunchResumeCountdown = countdown
        relaunchResume = .pending(deadline: countdown.deadline)
        interruptedNotice = true
        Task { @MainActor [weak self] in
            let wait = countdown.deadline.timeIntervalSinceNow
            if wait > 0 {
                do { try await Task.sleep(for: .seconds(wait)) } catch { return }
            }
            guard let self, self.generation == expectedGeneration,
                  var current = self.relaunchResumeCountdown, current.state == .pending else { return }
            let now = Date()
            guard self.canSendAdmiralLaunchWake(session: session, generation: expectedGeneration) else {
                _ = current.undo(now: now)
                self.relaunchResumeCountdown = current
                self.relaunchResume = nil; self.interruptedNotice = false
                return
            }
            let outcome = current.fire(now: now, facts: self.relaunchResumeFacts(interrupted: true, enabled: true))
            self.relaunchResumeCountdown = current
            self.relaunchResume = nil; self.interruptedNotice = false
            if outcome == .send { self.send(text, auto: true, automaticReason: .reconnect) }
        }
        return true
    }

    /// Opens the undo window for the automatic note. The note is sent only when the window ends and every
    /// rule still holds. Consumed before anything is scheduled, so no later event can schedule it again.
    @discardableResult
    func scheduleRelaunchContinuation(session: String, expectedGeneration: Int, now: Date = Date()) -> Bool {
        ChatTrace.note("RELAUNCH-RESTORE step=schedule-guards project=\(traceProject) gen=\(generation == expectedGeneration) exact=\(exactResumeGeneration == generation) notYetResumed=\(relaunchContinuationGeneration != generation) accepts=\(canAcceptNamedAnnounce) ready=\(exactResumedSessionReady(session)) idle=\(!busy) held=\(heldSends.isEmpty && pendingResend == nil) killed=\(KillSentinel.active)")
        guard generation == expectedGeneration, exactResumeGeneration == generation,
              relaunchContinuationGeneration != generation, canAcceptNamedAnnounce,
              exactResumedSessionReady(session), !busy,
              !KillSentinel.active, heldSends.isEmpty, pendingResend == nil,
              RelaunchResumePolicy.decide(relaunchResumeFacts(interrupted: true, enabled: true)) == .autoSend
        else { return false }
        relaunchContinuationGeneration = generation
        if AdmiralTab.isTab(namespace: registryPreferenceKey) {
            relaunchResumeCountdown = RelaunchResumeCountdown(startedAt: now, window: 0)
            fireRelaunchResume(session: session, generation: expectedGeneration, now: now)
            return true
        }
        let countdown = RelaunchResumeCountdown(startedAt: now)
        relaunchResumeCountdown = countdown
        relaunchResume = .pending(deadline: countdown.deadline)
        interruptedNotice = true
        probeLog("scheduled", .restartContinue, "in=\(Int(countdown.window))s planned=true")
        let ownerGeneration = generation
        Task { @MainActor [weak self] in
            let wait = countdown.deadline.timeIntervalSinceNow
            if wait > 0 { try? await Task.sleep(for: .seconds(wait)) }
            await self?.runRelaunchResumeFire(session: session, generation: ownerGeneration)
        }
        return true
    }

    static let relaunchFireMaxRetries = 3
    static let relaunchFireMargin: TimeInterval = 0.25

    /// Fires the countdown, and when the wake-up lands a hair before the deadline (`.notYet`) waits the
    /// remaining time plus a small margin and fires again, up to `relaunchFireMaxRetries` times. If it still
    /// cannot fire, the pending state is cleared and the one-tap Continue is offered, so a "Continuing in
    /// N s" banner can never be orphaned (chat_events.log 2026-12-11 17:16:52Z: notYet, then nothing).
    func runRelaunchResumeFire(session: String, generation expected: Int, now: () -> Date = { Date() },
                               sleep: (TimeInterval) async -> Void = { try? await Task.sleep(for: .seconds($0)) }) async {
        var retries = 0
        while true {
            guard let outcome = fireRelaunchResume(session: session, generation: expected, now: now()),
                  outcome == .notYet, let countdown = relaunchResumeCountdown, countdown.state == .pending
            else { return }
            guard retries < Self.relaunchFireMaxRetries else { break }
            retries += 1
            let remaining = max(0, countdown.deadline.timeIntervalSince(now()))
            await sleep(remaining + Self.relaunchFireMargin)
            guard generation == expected else { return }
        }
        ChatTrace.note("RELAUNCH-RESTORE step=fire-gave-up project=\(traceProject) retries=\(retries)")
        relaunchResumeCountdown = nil
        offerRelaunchContinue()
    }

    @discardableResult
    func fireRelaunchResume(session: String, generation expected: Int, now: Date = Date()) -> RelaunchResumeCountdown.FireOutcome? {
        guard var countdown = relaunchResumeCountdown, generation == expected else { return nil }
        let outcome = countdown.fire(now: now, facts: relaunchResumeFacts(interrupted: true, enabled: true))
        ChatTrace.note("RELAUNCH-RESTORE step=fire project=\(traceProject) outcome=\(outcome)\(outcome == .notYet ? " remaining=\(String(format: "%.3f", max(0, countdown.deadline.timeIntervalSince(now))))s" : "")")
        relaunchResumeCountdown = countdown
        switch outcome {
        case .notYet: break
        case .skip:
            relaunchResume = nil; interruptedNotice = false
        case .send:
            guard !busy, canAcceptNamedAnnounce,
                  exactResumedSessionReady(session) || (unplannedResumeGeneration == generation && (sessionID ?? session) == session) else {
                relaunchResume = nil; interruptedNotice = false; return outcome
            }
            relaunchResume = .sent
            probeLog("sent", .restartContinue)
            probeLedger.recordSent(now: now)
            send(Self.relaunchResumePrompt, auto: true, automaticReason: .reconnect)
            if AdmiralTab.isTab(namespace: registryPreferenceKey) {
                relaunchResume = nil
                interruptedNotice = false
                return outcome
            }
            interruptedNotice = true // send() clears the notice; the Stop affordance stays for a moment
            Task { @MainActor [weak self] in
                try? await Task.sleep(for: .seconds(RelaunchResumePrefs.undoSeconds))
                guard let self, self.relaunchResume == .sent else { return }
                self.relaunchResume = nil; self.interruptedNotice = false
            }
        }
        return outcome
    }

    /// Undo while pending cancels the send; after it was sent the same button stops the turn.
    func undoRelaunchResume(now: Date = Date()) {
        guard var countdown = relaunchResumeCountdown else { return }
        let outcome = countdown.undo(now: now)
        relaunchResumeCountdown = countdown
        switch outcome {
        case .cancelled:
            probeLog("undone", .restartContinue, "was=pending")
            relaunchResume = nil; interruptedNotice = false
            notice = "Automatic resume cancelled. Nothing was sent."
        case .offerStop:
            probeLog("undone", .restartContinue, "was=sent")
            interrupt()
            relaunchResume = nil; interruptedNotice = false
        case .nothingToUndo: break
        }
    }

    /// Setting off: one tap Continue for a turn the relaunch cut off.
    func offerRelaunchContinue() {
        relaunchResume = .manualOffer
        interruptedNotice = true
    }

    /// A tab waiting for, or doing, its reconnect after a relaunch.
    var relaunchReconnectingSince: Date? {
        if case .reconnecting(let since) = relaunchResume { return since }
        return nil
    }
    func markRelaunchReconnecting(now: Date = Date()) {
        guard relaunchResume == nil else { return }
        relaunchResume = .reconnecting(since: now)
        interruptedNotice = true
    }
    /// Clears only the reconnecting state; a later resume or failure banner is left alone.
    func clearRelaunchReconnecting() {
        guard relaunchReconnectingSince != nil else { return }
        relaunchResume = nil
        interruptedNotice = false
    }

    func showRelaunchReattachFailure(_ line: String, reopen: (() -> Void)?) {
        relaunchResume = .reattachFailed(line)
        relaunchReopenAction = reopen
        interruptedNotice = true
    }
}

// Relaunch admission reads runtime facts before teardown removes the registry.
@MainActor extension CommandemChat {
    fileprivate var relaunchWillDetach: Bool {
        ChatTransportPrefs.enabled && !(transportDir ?? "").isEmpty && (process?.isRunning == true)
            && Array((process?.arguments ?? []).prefix(3)) == ["chat", "--transport=unix-v1", "--transport-attach"]
    }
    fileprivate func updateRelaunchGuardInventory() {
        relaunchIdleStateRevision &+= 1
        RelaunchChatInventory.update(key: String(describing: ObjectIdentifier(self)),
                                    chat: relaunchGuardRow(label: ""))
    }

    /// Record the first idle cohort once this proxy and its direct provider child are up, before any
    /// turn, so every live chat has a baseline and later children can be told apart from resident ones.
    func scheduleInitialRelaunchBaseline() {
        let owned = process
        let ownedGeneration = generation
        Task { @MainActor [weak self] in
            // The provider child may not be up yet: retry a few times, never block, stop on any change.
            for delay in [0.2, 0.5, 1.0, 2.0, 4.0] {
                try? await Task.sleep(for: .seconds(delay))
                guard let self, !Task.isCancelled, self.process === owned,
                      self.generation == ownedGeneration, owned?.isRunning == true else { return }
                if RelaunchChatInventory.idleBaseline(chatID: self.relaunchGuardRow(label: "").id) != nil { return }
                if await self.recordRelaunchIdleBaseline() { return }
            }
        }
    }

    /// Record only an actual idle turn-end cohort of this exact owned proxy.
    /// Native sampling runs off-main. Any intervening busy/queue/process edge
    /// invalidates the receipt, even if its final Boolean becomes idle again.
    @discardableResult
    func recordRelaunchIdleBaseline() async -> Bool {
        guard !Task.isCancelled, !relaunchSnapshotStopping, let owned = process, owned.isRunning else { return false }
        updateRelaunchGuardInventory()
        let before = relaunchGuardRow(label: "")
        guard before.live, !before.busy, let pid = before.pid, pid > 1,
              owned.processIdentifier == pid else { return false }
        let ownerGeneration = generation
        let stateRevision = relaunchIdleStateRevision
        let observed = await RelaunchProcessCensus.observations(of: [pid])
        guard !Task.isCancelled, !relaunchSnapshotStopping, process === owned, owned.isRunning,
              owned.processIdentifier == pid, generation == ownerGeneration,
              relaunchIdleStateRevision == stateRevision,
              relaunchGuardRow(label: "") == before,
              let observation = observed[pid], let baseline = RelaunchIdleBaseline.capture(observation) else { return false }
        // This final synchronous publication shares the main actor with the
        // state checks; Inventory also verifies current registered ownership.
        return RelaunchChatInventory.recordIdleBaseline(chatID: before.id, baseline: baseline)
    }

    fileprivate func relaunchGuardRow(label: String) -> RelaunchGuardChat {
        let live = process?.isRunning == true
        let identity = String(describing: ObjectIdentifier(self)) + ":" +
            (process.map { String(describing: ObjectIdentifier($0)) } ?? "none")
        // The same committed-turn aggregate feeds admission and the runtime
        // idle-cohort store. Unarmed held text and decision drafts are not sends.
        let readyDrainAllowed = limitResumeSpec == nil && privacyReadySuppressionGeneration != generation
        let manualQueuedTurn = tierRoutingPending || !tierRouteQueue.isEmpty
            || (readyDrainAllowed && (pendingResend?.isEmpty == false
                || (pendingHeldDispatch && !heldSends.isEmpty)))
        return .init(id: identity, label: label, agent: lastStartedAgent ?? registryAgent,
                     busy: busy || manualQueuedTurn, live: live,
                     // An attach client cannot certify the separate host's provider tree.
                     pid: live && (transportDir ?? "").isEmpty ? process?.processIdentifier : nil,
                     willDetach: relaunchWillDetach,
                     queued: manualQueuedTurn, turnRunning: busy,
                     awaitingApproval: laneLifecycle?.isAwaitingApproval ?? (pendingConfirm != nil || pendingPlan != nil),
                     turnEverObserved: laneLifecycle?.hasCompletedTurn ?? false,
                     attached: live && !(transportDir ?? "").isEmpty)
    }
}

@MainActor extension ChatRegistry {
    /// One journal row per chat (session id, tab key, busy state, child-process census), walked like
    /// `relaunchGuardChats`. A nil census means the sample could not say, not zero.
    func relaunchJournalRows(census: [Int32: Int]) -> [RelaunchJournal.ChatRow] {
        var rows: [RelaunchJournal.ChatRow] = []
        var seen = Set<ObjectIdentifier>()
        func append(_ chat: CommandemChat) {
            guard seen.insert(ObjectIdentifier(chat)).inserted else { return }
            let row = chat.relaunchGuardRow(label: "")
            rows.append(.init(sessionId: chat.sessionID, tabKey: chat.registryPreferenceKey, busy: row.busy,
                              census: row.pid.flatMap { census[$0] }))
            for key in chat.mentionTurns.keys.sorted() { if let child = chat.mentionTurns[key] { append(child) } }
        }
        for entry in allChats() { append(entry.chat) }
        return rows
    }

    fileprivate func publishRelaunchGuardInventory() {
        var members: [(key: String, chat: RelaunchGuardChat)] = []
        var seen = Set<ObjectIdentifier>()
        func append(_ chat: CommandemChat) {
            guard seen.insert(ObjectIdentifier(chat)).inserted else { return }
            members.append((String(describing: ObjectIdentifier(chat)),
                            chat.relaunchGuardRow(label: "")))
            for child in chat.mentionTurns.values { append(child) }
        }
        for entry in allChats() { append(entry.chat) }
        RelaunchChatInventory.publish(members)
    }
    func relaunchGuardChats() -> [RelaunchGuardChat] {
        var result: [RelaunchGuardChat] = []
        var seen = Set<ObjectIdentifier>()
        func append(_ chat: CommandemChat, parent: String? = nil) {
            guard seen.insert(ObjectIdentifier(chat)).inserted else { return }
            let caption = ChatTabCaptionPrefs.storedCaption(for: chat.registryPreferenceKey)
                ?? ChatAgentPrefs.label(chat.lastStartedAgent ?? chat.registryAgent)
            let label = parent.map { $0 + " / " + caption }
                ?? (chat.registryProject + " · " + caption)
            result.append(chat.relaunchGuardRow(label: label))
            for key in chat.mentionTurns.keys.sorted() {
                if let child = chat.mentionTurns[key] { append(child, parent: label) }
            }
        }
        for entry in allChats() { append(entry.chat) }
        return result
    }
}

// Stuck-turn recovery: a pane that shows "turn in progress" while the provider's own transcript says the turn
// ended. Read-only against the provider's files; never resends anything and never touches the proxy.
@MainActor extension CommandemChat {
    func startStuckTurnWatchdog() {
        stuckWatchTask?.cancel()
        let turn = turnStartedAt
        stuckWatchTask = Task { @MainActor [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(5))
                guard let self, !Task.isCancelled, self.busy, self.turnStartedAt == turn else { return }
                await self.checkStuckTurn(trigger: "silence")
            }
        }
    }

    /// Looks at the provider's transcript off the main thread and recovers if the turn already ended.
    /// `trigger` "silence" waits 30 s without a stream event; "select" (tab selected) waits only 5 s.
    func checkStuckTurn(trigger: String) async {
        let silence = trigger == "select" ? StuckTurnPolicy.selectionSilenceSeconds : StuckTurnPolicy.silenceSeconds
        guard probeEnabled(.stuckTurn),
              StuckTurnPolicy.shouldProbe(busy: busy, lastEventAt: lastStreamEventAt, now: Date(),
                                          probeInFlight: stuckProbeInFlight,
                                          alreadyRecovered: stuckRecoveredTurn != nil && stuckRecoveredTurn == turnStartedAt,
                                          silence: silence),
              pendingConfirm == nil, pendingPlan == nil, flaggedTurn == nil,
              let observation = stuckTurnObservation(),
              let agent = lastStartArgs?.agent, agent == "claude" || agent == "codex" else { return }
        stuckProbeInFlight = true
        defer { stuckProbeInFlight = false }
        let home = FileManager.default.homeDirectoryForCurrentUser
        let account = startedAccount?.account
        let verdict = await Task.detached(priority: .utility) {
            StuckTurnProbe.verdict(agent: agent, sessionID: observation.session, home: home, account: account)
        }.value
        applyStuckTurnVerdict(verdict, observation: observation, trigger: trigger)
    }

    func stuckTurnObservation() -> StuckTurnObservation? {
        guard let sessionID, !sessionID.isEmpty, let turnStartedAt else { return nil }
        return StuckTurnObservation(session: sessionID, generation: generation, startedAt: turnStartedAt,
                                    lastEventAt: lastStreamEventAt)
    }

    /// A completion must belong to the same live session and turn observed before the disk read.
    @discardableResult
    func applyStuckTurnVerdict(_ verdict: StuckTurnVerdict, observation: StuckTurnObservation,
                               trigger: String, now: Date = Date()) -> Bool {
        guard case .ended(let texts, let endedAt?) = verdict, busy,
              stuckTurnObservation() == observation, endedAt >= observation.startedAt,
              pendingConfirm == nil, pendingPlan == nil, flaggedTurn == nil else { return false }
        commitLive() // buffered live rows land before this path reads or mutates messages
        var added = 0
        for text in texts where !text.isEmpty {
            let shown = messages.suffix(8).contains { $0.role == "assistant" && $0.text.contains(text) }
            if !shown { messages.append(ChatMessage(role: "assistant", text: text)); added += 1 }
        }
        stuckRecoveredTurn = turnStartedAt
        busy = false
        probeNoteStuckRecovered()
        ChatTrace.note("STUCK-TURN-RECOVERED session=\(observation.session) gap=\(Int(now.timeIntervalSince(observation.lastEventAt)))s trigger=\(trigger) rows=\(added)")
        return true
    }
}
