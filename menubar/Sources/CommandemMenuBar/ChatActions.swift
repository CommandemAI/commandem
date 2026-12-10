import AppKit
import SwiftUI
import UniformTypeIdentifiers

// One decision for document labels, mouse edits, keyboard recall and send.
// A resend does not create the retained session branch forbidden by privacy.
enum ChatEditPolicy {
    static func canRewind(privacy: PrivacyMode, supportsFork: Bool) -> Bool {
        !privacy.usesEphemeralRetention && supportsFork
    }

    static func notice(message: Int, canRewind: Bool) -> String {
        canRewind
            ? "Editing message \(message); send to rewind the conversation to here"
            : "Editing message \(message); send as a new message. Earlier history is unchanged."
    }
}

// ChatPaneView: session/turn actions (reconnect, stop, fork, edit-rewind,
// flagged-turn retry) and image attachment plumbing (drop / paste / picker).
// Split verbatim from CommandemChatPane.swift; pure code motion.
extension ChatPaneView {
    var suggestionProducerContext: SuggestionProducerContext {
        .init(project: project, provider: chatAgent, account: agentAccount,
              model: chatModel, privacy: privacyMode)
    }
    var canEditWithRewind: Bool {
        ChatEditPolicy.canRewind(privacy: privacyMode,
                                supportsFork: chat.supportsAction("fork", agent: chatAgent))
    }
    /// Ask the provider-neutral transition contract for a bounded Matrix
    /// preview before changing pane identity. The provider is not changed and
    /// no context is sent while retrieval/review is pending.
    func beginAgentHandoff(to targetAgent: String) {
        guard targetAgent != chatAgent else { return }
        let base = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        let targetAccount = AgentAccountPrefs.supports(targetAgent)
            ? AgentAccountPrefs.account(agent: targetAgent, for: project, preferenceKey: base)
            : "default"
        let sourceSession = chat.sessionID ?? effectiveResume ?? ""
        let request = MatrixBridgePreview.Request(
            project: project,
            sourceProvider: chatAgent,
            sourceAccount: agentAccount,
            sourceModel: chatModel,
            sourceEffort: chatEffort,
            sourceSession: sourceSession,
            targetProvider: targetAgent,
            targetAccount: targetAccount,
            targetModel: ChatModelPrefs.model(for: project, agent: targetAgent),
            targetEffort: ChatEffortPrefs.effort(for: project, agent: targetAgent),
            workbench: chatWorkbench,
            privacy: privacyMode)
        guard !sourceSession.isEmpty else {
            matrixBridgePreview = .blocked(
                request, message: "This chat has no indexed session yet. Start clean is still available.")
            return
        }
        cancelMatrixSuggestion()
        let context = SuggestionProducerContext(
            project: request.project, provider: request.targetProvider,
            account: request.targetAccount, model: request.targetModel, privacy: request.privacy)
        let matrix = SuggestionProducerEvidence(
            family: "matrix_context", context: context, path: "matrix",
            source: "bridge_review", scorer: "matrix_preview")
        let transition = SuggestionProducerEvidence(
            family: "transition", context: context, path: "transition_plan",
            source: "agent_change", scorer: "transition_plan")
        matrixSuggestionEvidence = matrix
        transitionSuggestionEvidence = transition
        matrixBridgePreview = .loading(request)
        Task { @MainActor in
            let result = await MatrixBridgePreview.load(
                commandemPath: model.commandemPath, request: request)
            guard matrixBridgePreview?.request == request,
                  matrixSuggestionEvidence === matrix,
                  transitionSuggestionEvidence === transition else {
                matrix.complete(candidateIDs: [], failure: "superseded")
                transition.complete(candidateIDs: [], failure: "superseded")
                return
            }
            switch result {
            case .success(let pending): matrixBridgePreview = pending
            case .failure(let failure):
                matrixBridgePreview = .blocked(request, message: failure.message)
            }
            let ready = matrixBridgePreview?.phase == .ready
            matrix.complete(candidateIDs: ready ? [UUID().uuidString.lowercased()] : [],
                            failure: ready ? nil : "preview")
            transition.complete(candidateIDs: ready ? [UUID().uuidString.lowercased()] : [],
                                failure: ready ? nil : "preview")
        }
    }

    func toggleMatrixBridgeSelection(_ id: String) {
        matrixBridgePreview?.toggleSelection(id)
    }

    func toggleMatrixBridgeExpanded(_ id: String) {
        matrixBridgePreview?.toggleExpanded(id)
    }

    func continueWithMatrixBridge() {
        guard let pending = matrixBridgePreview, case .ready = pending.phase else { return }
        let matrix = matrixSuggestionEvidence
        let transition = transitionSuggestionEvidence
        // Display progress without changing the ready snapshot admitted by
        // the review transport. A sealing snapshot fails its ready-only guard.
        var sealing = pending
        sealing.phase = .sealing
        matrixBridgePreview = sealing
        Task { @MainActor in
            let result = await MatrixBridgePreview.seal(
                commandemPath: model.commandemPath, pending: pending)
            guard matrixBridgePreview?.request == pending.request,
                  matrixSuggestionEvidence === matrix,
                  transitionSuggestionEvidence === transition else { return }
            switch result {
            case .success(let sealed):
                insertMatrixSuggestion(payload: sealed.payload)
                applyMatrixTransition(
                    pending.request, capsule: sealed.payload,
                    delivery: MatrixBridgeDelivery.Pending(
                        transitionID: pending.preview?.transitionID ?? "",
                        payload: sealed.payload, payloadRevision: sealed.payloadRevision,
                        reviewArtifact: sealed.reviewArtifact,
                        project: pending.request.project,
                        provider: pending.request.targetProvider,
                        account: pending.request.targetAccount,
                        model: pending.request.targetModel,
                        effort: pending.request.targetEffort))
            case .failure(let failure):
                var failed = pending
                failed.phase = .blocked(failure.message)
                matrixBridgePreview = failed
            }
        }
    }

    /// Zero context crosses this boundary. This remains available even when
    /// Matrix is missing or stale, so the safe escape is always one click.
    func startMatrixTransitionClean() {
        guard let pending = matrixBridgePreview else { return }
        matrixSuggestionEvidence?.dismissed()
        transitionSuggestionEvidence?.dismissed()
        applyMatrixTransition(pending.request, capsule: "", delivery: nil)
    }

    func cancelMatrixSuggestion() {
        matrixSuggestionEvidence?.complete(candidateIDs: [], failure: "cancelled")
        transitionSuggestionEvidence?.complete(candidateIDs: [], failure: "cancelled")
        matrixSuggestionEvidence?.dismissed()
        transitionSuggestionEvidence?.dismissed()
        matrixBridgePreview = nil
    }

    func insertMatrixSuggestion(payload: String) {
        guard let seed = matrixSuggestionEvidence?.insert(
            text: payload, linked: transitionSuggestionEvidence) else { return }
        // ChatTabHost changes chat objects when the provider changes. Bind
        // the reviewed destination's exact namespace before selecting it;
        // the departing source cannot resolve the destination's later Send.
        let destination = ChatRegistry.shared.chat(
            project: project, key: chatNamespace, agent: seed.provider)
        destination.bindSuggestionSeed(seed)
        #if DEBUG
        observeMatrixSeedOwnerForTesting(destination)
        #endif
    }

    private func applyMatrixTransition(_ request: MatrixBridgePreview.Request,
                                       capsule: String,
                                       delivery: MatrixBridgeDelivery.Pending?) {
        pendingAgentHandoff = request.handoff(capsule: capsule, delivery: delivery)
        matrixBridgePreview = nil
        chatAgent = request.targetProvider
    }

    // Switch to the fallback model and re-ask the flagged prompt. Setting
    // pendingResend BEFORE chatModel makes queueModelSwitch take its
    // immediate-restart branch (the retry must be delivered now, not deferred
    // to a send that may never come); the chat drains pendingResend on
    // `ready`. No-op when already on the fallback, so a fallback that also
    // refuses cannot loop.
    func retryFlaggedOnFallback(fallbackModel: String? = nil, automaticReason: ChatAutomaticReason? = nil) {
        guard let flagged = chat.flaggedTurn else { return }
        let fallback = fallbackModel ?? flagFallbackModel
        guard fallback != chatModel else { return }
        chat.flaggedTurn = nil
        chat.pendingResend = flagged.text
        chat.pendingResendAuthorship = .ownerRelayed // the owner's Retry resends it; an automatic reason weakens it
        chat.pendingResendAutomaticReason = automaticReason ?? flagged.automaticReason
        chat.pendingResendRoadmapRef = nil
        chatModel = fallback
    }

    /// Retry a provider-rejected prompt on an explicitly selected alternative.
    /// The original user bubble is already in the transcript, so retain its
    /// text only as the one pending delivery drained after the resumed proxy is
    /// ready; the provider never accepted the failed turn.
    func retryAfterModelCapacity(on targetModel: String) {
        guard targetModel != chatModel, chat.prepareModelCapacityRetry() else { return }
        chatModel = targetModel
    }

    /// Retry a prompt a per-model limit refused, on the owner's chosen model.
    /// The chat restarts itself and resends once; the picker follows it.
    func retryAfterModelLimit(on targetModel: String) {
        guard targetModel != chatModel else { return }
        if chat.retryAfterModelLimit(on: targetModel) { return }
        // Account-switch fix-it: no refused message is held, so select the
        // model directly (the picker change restarts the chat as usual).
        guard chat.modelLimit?.preflight == true else { return }
        chat.modelLimit = nil
        chat.lastError = nil
        chatModel = targetModel
    }

    /// Switch to the account that offers the requested model and send the held message once.
    func switchAccountAfterModelLimit(to targetAccount: String) {
        guard targetAccount != agentAccount else { return }
        _ = chat.switchAccountAfterModelLimit(to: targetAccount)
    }

    // Refusal recovery: resend the SAME prompt on a session carrying nothing.
    // A refusal that repeats on every retry is usually reacting to context the
    // user cannot see -- the resumed transcript (retries reattach to it by
    // default) or an invisible carried summary. This drops both and re-asks,
    // which either clears the refusal (the carried context was the trigger) or
    // proves it wasn't. Either outcome ends the guessing.
    func retryFlaggedClean() {
        guard let flagged = chat.flaggedTurn else { return }
        chat.flaggedTurn = nil
        chat.pendingResend = flagged.text
        chat.pendingResendAuthorship = .ownerRelayed // the owner's Retry resends it; an automatic reason weakens it
        chat.pendingResendAutomaticReason = flagged.automaticReason
        chat.pendingResendRoadmapRef = nil
        chat.stop()
        let restartGen = chat.generation  // superseded-restart guard (m-b8e348b0)
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 300_000_000)
            chat.start(commandemPath: model.commandemPath, project: project,
                       mode: mode, resume: nil,
                       model: chatModel, effort: chatEffort, agent: chatAgent,
                       account: agentAccount,
                       workbench: chatWorkbench, noSeed: true,
                       privacyMode: privacyMode, expectedGeneration: restartGen)
        }
    }

    // Start a genuinely new conversation. The session picker defaults to the
    // most recent session, so "try again" normally reattaches to the very
    // transcript that was refused; this is the explicit escape from it.
    func startFreshAfterRefusal() {
        chat.endRecoveryLifetime(reason: "new-conversation")
        chat.flaggedTurn = nil
        chat.lastError = nil
        chat.stop()
        let restartGen = chat.generation  // superseded-restart guard (m-b8e348b0)
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 300_000_000)
            chat.start(commandemPath: model.commandemPath, project: project,
                       mode: mode, resume: nil,
                       model: chatModel, effort: chatEffort, agent: chatAgent,
                       account: agentAccount,
                       workbench: chatWorkbench, noSeed: true,
                       privacyMode: privacyMode, expectedGeneration: restartGen)
        }
    }

    // queueModelSwitch handles a mid-session model/effort change. Restarting
    // the proxy on the spot replays the WHOLE session history (claude --resume
    // re-emits every message) -- on a long transcript that read as "the chat
    // reloaded and the app froze" just for touching the picker. So: if nothing
    // is queued for delivery, only MARK the switch pending -- the next send
    // applies it (restart + deliver in one step, when a reload is expected).
    // A queued pendingResend (flagged-retry) still restarts immediately.
    /// Decides whether a chatModel/chatEffort onChange firing is a genuine
    /// user-initiated change or the SIDE EFFECT of a project/agent switch
    /// (chatAgent's own didSet in ChatPrefs.swift reassigns chatModel AND
    /// chatEffort to the new agent's remembered values, synchronously, every
    /// time the agent changes; a project switch does the same for that
    /// project's own remembered values) -- with no way to distinguish the
    /// two from inside a bare `.onChange(of: chatModel)`/`chatEffort`
    /// closure without tracking the last settled combination explicitly.
    ///
    /// ROOT CAUSE, confirmed 2026-09-26 via live trace + a direct
    /// reproduction (switch agent to Codex -> banner reads the OLD Claude
    /// model "Opus"; switch back -> banner reads the OLD Codex model): NOT
    /// a stale-self/cross-project bug (project == chatRegistryProject held
    /// throughout) -- the notice was accurate about WHICH values were live,
    /// it just fired for a switch the user never asked the model to make.
    ///
    /// Always returns a settled tuple to store, whether or not this firing
    /// is genuine, so BOTH sibling properties' onChange firing for the SAME
    /// transition settle correctly regardless of which SwiftUI fires first:
    /// whichever fires first snapshots the full new tuple as settled, so the
    /// other sees no further mismatch on its own dimension either. A pure
    /// function (extracted, not restyled, matching rateLimitBanner above) so
    /// this SwiftUI-coordination class of bug is unit-testable without
    /// instantiating a live view.
    static func modelSwitchSettlement(
        previous: (project: String, agent: String, model: String, effort: String)?,
        project: String, agent: String, model: String, effort: String
    ) -> (settled: (project: String, agent: String, model: String, effort: String), isGenuine: Bool) {
        let next = (project, agent, model, effort)
        guard let previous, previous.project == project, previous.agent == agent,
              previous.model != model || previous.effort != effort else {
            return (next, false)
        }
        return (next, true)
    }

    func queueModelSwitch() {
        let (settled, isGenuine) = Self.modelSwitchSettlement(
            previous: settledModelWatch, project: project, agent: chatAgent,
            model: chatModel, effort: chatEffort)
        settledModelWatch = settled
        guard isGenuine else { return }
        if chat.pendingResend != nil {
            restartOnCurrentSettings()
            return
        }
        // A hold that does not cover the new target no longer blocks it: restart
        // on the new model now so the held messages go out (a held send never
        // reaches the "applies on your next message" path).
        if chat.quotaHold != nil,
           !chat.quotaHoldStillCovers(agent: chatAgent, account: agentAccount, model: chatModel) {
            restartOnCurrentSettings()
            return
        }
        if chat.modelLimit != nil {
            chat.modelLimit = nil
            chat.lastError = nil
        }
        guard chat.isRunning else { return } // not live: the next start picks it up
        chat.pendingModelSwitch = true
        chat.notice = "Model set to \(ChatProviderModels.label(chatModel, agent: chatAgent)). Applies on your next message."
        ChatTrace.note("MODEL-SWITCH-QUEUED project=\(project) chatRegistryProject=\(chat.registryProject) "
                       + "agent=\(chatAgent) model=\(chatModel) effort=\(chatEffort) chatKey=\(chat.registryPreferenceKey)")
    }

    // restartOnCurrentSettings respawns the proxy on the CURRENT model/effort,
    // resuming this same conversation. The brief delay lets the stopped
    // process flush its session file so the resume finds the latest state.
    func restartOnCurrentSettings() {
        let account = startupAccount
        let resume = privacyMode.usesEphemeralRetention ? nil
            : chat.restartResume(agent: chatAgent, pick: pick, project: project,
                                 account: account) ?? effectiveResume
        chat.stop()
        let restartGen = chat.generation  // superseded-restart guard (m-b8e348b0)
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 300_000_000)
            chat.start(commandemPath: model.commandemPath, project: project,
                       mode: mode, resume: resume,
                       model: chatModel, effort: chatEffort, agent: chatAgent,
                       account: account,
                       workbench: chatWorkbench,
                       privacyMode: privacyMode, expectedGeneration: restartGen)
        }
    }

    // stopGenerating halts the current turn but keeps the conversation:
    // it ends the claude process (abandoning the in-flight reply), then
    // restarts resuming this project's own last session (@latest). A
    // brief delay lets the stopped session flush so the resume succeeds.
    // reconnectChat respawns the proxy after a session-ended error, resuming the
    // latest conversation -- the recovery path the error message promises but had
    // no button for.
    func reconnectChat() {
        chat.lastError = nil
        // MUST carry the current agent + its resume semantics: reconnect fires on
        // ANY agent's error (codex/gemini share the ChatEvent protocol), and
        // omitting agent: defaulted to claude while "@latest" is a claude-only
        // session concept -- so reconnecting a failed codex/gemini chat silently
        // respawned it as Claude. effectiveResume returns nil for non-claude.
        chat.start(commandemPath: model.commandemPath, project: project,
                   mode: mode, resume: effectiveResume,
                   model: chatModel, effort: chatEffort, agent: chatAgent,
                   account: startupAccount,
                   workbench: chatWorkbench,
                   privacyMode: privacyMode)
    }

    func stopGenerating() {
        // Fast path: cancel the turn in-band, keeping the session alive (no
        // kill + respawn). The terminal event clears `busy`.
        chat.interrupt()
        // Fallback: if claude doesn't terminate the turn shortly (interrupt
        // ignored / older CLI), hard-stop the old way so stop is never a
        // no-op. When the interrupt worked, busy has cleared and this is a
        // no-op -- so the common case pays no respawn cost at all.
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 1_800_000_000)
            guard chat.busy else { return }
            chat.stop()
            let restartGen = chat.generation  // superseded-restart guard (m-b8e348b0)
            try? await Task.sleep(nanoseconds: 300_000_000)
            // Respect the current agent (same bug class as reconnectChat): this
            // fallback fires for any agent, so it must not default to claude.
            chat.start(commandemPath: model.commandemPath, project: project,
                       mode: mode, resume: effectiveResume,
                       model: chatModel, effort: chatEffort, agent: chatAgent,
                       account: startupAccount,
                       workbench: chatWorkbench,
                       privacyMode: privacyMode, expectedGeneration: restartGen)
        }
    }

    // forkConversation branches the live session into a new one
    // (claude --fork-session): stop the current proxy, then restart resumed
    // from this session's id with fork=true. The original session is left on
    // disk untouched; the chat continues in the new branch.
    func forkConversation() {
        guard !privacyMode.usesEphemeralRetention else {
            chat.notice = "Fork is unavailable in (privacyMode.label) because it would retain or reload conversation state."
            return
        }
        guard chat.supportsAction("fork", agent: chatAgent) else {
            chat.notice = "Fork is not supported by this chat agent."; return
        }
        guard let sid = chat.sessionID, !sid.isEmpty else { return }
        chat.stop()
        let restartGen = chat.generation  // superseded-restart guard (m-b8e348b0)
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 300_000_000)
            chat.start(commandemPath: model.commandemPath, project: project,
                       mode: mode, resume: sid, fork: true,
                       model: chatModel, effort: chatEffort, agent: chatAgent,
                       account: agentAccount,
                       workbench: chatWorkbench,
                       privacyMode: privacyMode, expectedGeneration: restartGen)
            model.flash("Forked conversation; original kept")
        }
    }

    // editAndRewind rewinds the live session to before the edited message,
    // then resumes the branched session and re-sends the edited text. The
    // original session is untouched; on any failure it degrades to a normal
    // send so the message is never lost.
    func editAndRewind(text: String, beforeUserIndex: Int, roadmapRef: String? = nil,
                       authorship: ChatPrivacyAuthorship = .ownerRelayed) {
        leaveSavedHistoryForOwnSend()
        guard canEditWithRewind else {
            chat.notice = "Rewind is unavailable for this provider or privacy mode; sent as a new message. Earlier history is unchanged."
            chat.send(text, roadmapRef: roadmapRef, authorship: authorship); return
        }
        guard let sid = chat.sessionID, !sid.isEmpty else {
            chat.send(text, roadmapRef: roadmapRef, authorship: authorship); return
        }
        guard let target = Self.rewindTarget(chat.messages, beforeUserIndex: beforeUserIndex) else {
            chat.actionFailure = "Couldn't locate that message in the session; sent as a new message instead"
            chat.send(text, roadmapRef: roadmapRef, authorship: authorship); return
        }
        let commandemPath = model.commandemPath
        Task { @MainActor in
            guard let newID = await CommandemRewind.rewind(
                commandemPath: commandemPath, project: project,
                session: sid, fromEnd: target.fromEnd, expect: target.expect) else {
                chat.actionFailure = "Couldn't rewind; sent as a new message instead"
                chat.send(text, roadmapRef: roadmapRef, authorship: authorship)
                return
            }
            chat.stop()
            let restartGen = chat.generation  // superseded-restart guard (m-b8e348b0)
            // pendingResend is drained once the resumed session is ready.
            chat.pendingResend = text
            chat.pendingResendAuthorship = authorship
            chat.pendingResendRoadmapRef = roadmapRef
            try? await Task.sleep(nanoseconds: 300_000_000)
            chat.start(commandemPath: commandemPath, project: project,
                       mode: mode, resume: newID,
                       model: chatModel, effort: chatEffort, agent: chatAgent,
                       account: agentAccount,
                       workbench: chatWorkbench,
                       privacyMode: privacyMode, expectedGeneration: restartGen)
            model.flash("Rewound to message \(beforeUserIndex); original kept")
        }
    }

    // branchFromAskingMessage is "Branch from here" on an owner step: fork the
    // conversation at the message that asked, reusing the existing rewind and
    // fork transports. Gated by canEditWithRewind (privacy, agent support).
    func branchFromAskingMessage(_ askID: UUID?) {
        guard let askID else {
            chat.notice = "That message is not in the loaded chat, so there is nothing to branch from."
            return
        }
        switch StepBranch.plan(messages: chat.messages, askID: askID, canRewind: canEditWithRewind) {
        case .unavailable(let why):
            chat.notice = why
        case .fork:
            forkConversation()
        case .rewind(let fromEnd, let expect):
            guard let sid = chat.sessionID, !sid.isEmpty else {
                chat.notice = "This chat has no saved session to branch from."; return
            }
            let commandemPath = model.commandemPath
            Task { @MainActor in
                guard let newID = await CommandemRewind.rewind(
                    commandemPath: commandemPath, project: project,
                    session: sid, fromEnd: fromEnd, expect: expect) else {
                    chat.actionFailure = "Couldn't branch from that message; the chat is unchanged"
                    return
                }
                chat.stop()
                let restartGen = chat.generation  // superseded-restart guard (m-b8e348b0)
                try? await Task.sleep(nanoseconds: 300_000_000)
                chat.start(commandemPath: commandemPath, project: project,
                           mode: mode, resume: newID,
                           model: chatModel, effort: chatEffort, agent: chatAgent,
                           account: agentAccount,
                           workbench: chatWorkbench,
                           privacyMode: privacyMode, expectedGeneration: restartGen)
                model.flash("Branched from the asking message; original kept")
            }
        }
    }

    // rewindTarget converts the pane's 1-based user-message index into the
    // form the session file can be addressed by: a position counted from the
    // END among messages the transcript actually holds (queued bubbles have
    // not reached claude yet), plus that message's original text for the
    // CLI's match check. Nil when the target is itself unsent.
    static func rewindTarget(_ messages: [CommandemChat.ChatMessage],
                             beforeUserIndex: Int) -> (fromEnd: Int, expect: String)? {
        let users = messages.filter { $0.role == "user" }
        guard beforeUserIndex >= 1, beforeUserIndex <= users.count else { return nil }
        let target = users[beforeUserIndex - 1]
        guard !target.queued else { return nil }
        let fromEnd = users[(beforeUserIndex - 1)...].filter { !$0.queued }.count
        return (fromEnd, target.text)
    }

    // handleChatDrop is the Finder/app drop entry point. NSItemProvider
    // loads are async on a background queue, so every @State mutation
    // (addImages / pendingImages) is hopped to the main actor.
    //
    // Image-ness is decided SYNCHRONOUSLY (registeredContentTypes /
    // canLoadObject(NSImage)) before `accepted` is set, so the OS
    // accept-vs-reject cursor is honest: image files & in-app image
    // drags accept; folders, PDFs, text, etc. reject (their registered
    // UTIs - public.folder/com.adobe.pdf/public.plain-text - do not
    // conform to .image). Conservative edge: a Finder image delivered
    // ONLY as public.file-url with no concrete type would also reject
    // (under-accept), which is the honest failure direction - never
    // accept-then-silently-drop. addImages is a second image-only guard.
    private func providerIsImage(_ p: NSItemProvider) -> Bool {
        if p.registeredContentTypes.contains(where: { $0.conforms(to: .image) }) {
            return true
        }
        return p.canLoadObject(ofClass: NSImage.self)
    }

    func handleChatDrop(_ providers: [NSItemProvider]) -> Bool {
        guard chat.supportsAction("images", agent: chatAgent) else {
            if chat.negotiatedImages == false { chat.notice = CommandemChat.imagesDeclinedNotice }
            return false
        }
        var accepted = false
        for p in providers where providerIsImage(p) {
            accepted = true
            if p.canLoadObject(ofClass: URL.self) {
                _ = p.loadObject(ofClass: URL.self) { url, _ in
                    guard let url, url.isFileURL else { return }
                    DispatchQueue.main.async { _ = addImages(from: [url]) }
                }
            } else if p.canLoadObject(ofClass: NSImage.self) {
                _ = p.loadObject(ofClass: NSImage.self) { obj, _ in
                    guard let img = obj as? NSImage,
                          let b64 = Self.pngBase64(img) else { return }
                    DispatchQueue.main.async { chat.pendingImages.append(b64) }
                }
            }
        }
        return accepted
    }

    // attachImage grabs an image off the clipboard if present, else
    // opens a file picker; encodes it to base64 PNG for the next send.
    // addImages appends every loadable IMAGE among `urls` (non-image
    // files are silently skipped - chat attachments are image-only,
    // see claudeUserMessage). Shared by the file picker and Finder
    // drag-drop. Returns how many it added.
    @discardableResult
    private func addImages(from urls: [URL]) -> Int {
        guard chat.supportsAction("images", agent: chatAgent) else { return 0 }
        var n = 0
        for url in urls {
            if let img = NSImage(contentsOf: url),
               let b64 = Self.pngBase64(img) {
                chat.pendingImages.append(b64)
                n += 1
            }
        }
        return n
    }

    // addClipboardImages: the paperclip button and the pane's Edit>Paste
    // route. Images, image files and file promises on the general pasteboard
    // attach through ComposerPaste, the same path as the composer's own Cmd-V.
    @discardableResult
    func addClipboardImages() -> Bool {
        guard chat.supportsAction("images", agent: chatAgent) else { return false }
        switch ComposerPaste.handle(NSPasteboard.general, supportsImages: true, add: { chat.pendingImages.append($0) }) {
        case .attached: return true
        case .readTempImage(let url): attachTempImage(url); return true
        case .failed(let why): chat.notice = why; return false
        case .unsupported, .notAttachment: return false
        }
    }

    private func attachTempImage(_ url: URL) {
        ComposerPaste.loadTempImage(url) { [chat] b64 in
            if let b64 { chat.pendingImages.append(b64) } else {
                chat.notice = "The pasted screenshot is gone already (\(url.lastPathComponent)). Paste the image itself."
            }
        }
    }

    /// Cmd-V in the composer. True when the pasteboard held an image and the
    /// paste was handled here (attached, promised, or refused with a notice
    /// saying why); false hands a text paste to the text view.
    func pasteAttachments(from pb: NSPasteboard) -> Bool {
        switch ComposerPaste.handle(pb, supportsImages: chat.supportsAction("images", agent: chatAgent),
                                    add: { chat.pendingImages.append($0) }) {
        case .notAttachment:
            ChatTrace.note("COMPOSER-ATTACH outcome=not_attachment images_supported=\(chat.supportsAction("images", agent: chatAgent)) agent=\(chatAgent) admiral=\(AdmiralTab.isTab(namespace: chat.registryPreferenceKey)) \(ComposerPaste.diagnose(pb))")
            return false
        case .attached(let count):
            ChatTrace.note("COMPOSER-ATTACH outcome=attached count=\(count)")
            return true
        case .readTempImage(let url):
            ChatTrace.note("COMPOSER-ATTACH outcome=temp_image_pending")
            attachTempImage(url)
            return true
        case .unsupported:
            ChatTrace.note("COMPOSER-ATTACH outcome=unsupported")
            chat.notice = chat.negotiatedImages == false
                ? CommandemChat.imagesDeclinedNotice
                : "This chat agent cannot take image attachments, so the pasted image was not attached."
            return true
        case .failed(let why):
            ChatTrace.note("COMPOSER-ATTACH outcome=read_failed")
            chat.notice = why
            return true
        }
    }

    func attachImage() {
        guard chat.supportsAction("images", agent: chatAgent) else {
            chat.notice = "Image attachments are unavailable for this chat agent."; return
        }
        if addClipboardImages() { return }
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = true
        panel.allowedContentTypes = [.png, .jpeg, .tiff, .gif, .image]
        if panel.runModal() == .OK {
            addImages(from: panel.urls)
        }
    }

    private static func pngBase64(_ image: NSImage) -> String? {
        guard let tiff = image.tiffRepresentation,
              let rep = NSBitmapImageRep(data: tiff),
              let png = rep.representation(using: .png, properties: [:])
        else { return nil }
        return png.base64EncodedString()
    }

    // PendingAnnounceCard's Send action. The lane may not be running yet --
    // that is exactly why it arrived as a card rather than a live delivery --
    // so this mirrors the pane's own start-if-needed path (the fallback
    // respawn a few lines up in this file): resumed if a session id is
    // known, otherwise a fresh start, with the note queued via pendingResend
    // so the `ready` handler delivers it the moment the session comes up
    // (the same mechanism a queued model switch or a flagged retry uses).
    func sendPendingAnnounceNote(_ note: AnnounceWatch.PendingAnnounceNote) {
        leaveSavedHistoryForOwnSend()
        chat.pendingAnnounceNote = nil
        if chat.isRunning {
            // The owner pressed Send on another lane's note.
            chat.send(note.sendText, force: true, authorship: .ownerRelayed)
            return
        }
        chat.pendingResend = note.sendText
        chat.pendingResendAuthorship = .ownerRelayed
        chat.start(commandemPath: model.commandemPath, project: project,
                   mode: mode, resume: effectiveResume,
                   model: chatModel, effort: chatEffort, agent: chatAgent,
                   account: startupAccount,
                   workbench: chatWorkbench,
                   privacyMode: privacyMode)
    }
}
