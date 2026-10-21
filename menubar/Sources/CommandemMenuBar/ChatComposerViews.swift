import SwiftUI

/// Decides whether Enter/Send has content to hand to `CommandemChat.send`.
/// Tier routing deliberately does not veto submission: the chat owns an
/// ordered routing queue, so suppressing the composer here would discard the
/// keystroke before that queue can preserve it.
enum ComposerSubmissionPolicy {
    static func canSubmit(trimmedText: String, imageCount: Int,
                          tierRoutingPending _: Bool) -> Bool {
        !trimmedText.isEmpty || imageCount > 0
    }
}

// ChatPaneView: the composer half -- the input box, chip/reply bars, the
// command (/) menu, usage ring, mode/session controls, and the send/stop
// button. Split verbatim from CommandemChatPane.swift; pure code motion.
extension ChatPaneView {
    var composerColorScheme: ColorScheme? {
        _ = composerThemeGeneration
        if let theme = ThemeStore.current { return theme.isDark ? .dark : .light }
        return AppearanceMode(rawValue: composerAppearanceMode)?.colorScheme
    }

    var composerAccent: Color? {
        _ = composerThemeGeneration
        if let theme = ThemeStore.current { return Color(hex: theme.accent) }
        return AccentChoice(rawValue: composerAccentName)?.color
    }

    // projectWorkingDir backs @-file completion in the composer (its git
    // ls-files listing). Derived from the live project list.
    private var projectWorkingDir: String {
        model.projects.first(where: { $0.name == project })?.workingDir ?? ""
    }

    // cd maps a REGULAR-density base dimension through the pane's observed
    // control-density pref (ControlDensityPrefs). The composer's control
    // heights/glyphs were fixed at Compact's sizes (26pt boxes, 11-15pt
    // glyphs); bases below are chosen so Compact reproduces them within a
    // point while Regular/Large grow the click targets.
    private func cd(_ base: CGFloat) -> CGFloat {
        ControlDensityPrefs.scaled(base, for: ControlDensityPrefs.effective(controlDensityName))
    }

    // Claude-chat composer: ONE clean rounded box. The text input spans the
    // full width on top; below a hairline divider sits the action bar --
    // LEFT: attach (+), the / command menu, and the color-coded usage ring;
    // RIGHT: the mode/model/effort/session controls (moved down out of the
    // old header row) and the send/stop button.
    // The chip row above the composer. Right after the agent replies (composer
    // empty, replies available), show tap-to-send SMART REPLIES to what it just
    // said -- the Messages-style reactive suggestions. The moment you start
    // typing (or after you send), fall back to the draft-aware NEXT-message
    // suggestion bar. One row at a time, never both -- avoids a stacked clutter.
    @ViewBuilder var chipBar: some View {
        // A pending "ask"-mode demotion decision takes over the row outright
        // -- it is a send about to happen, the single most urgent thing the
        // composer can show (ahead of the cheaper-model nudge / smart
        // replies / draft suggestions below). DemotionCountdownBanner owns
        // its own per-second tick in a leaf view; nothing here re-renders
        // on the countdown (render-storm doctrine).
        if let pending = chat.pendingDemotion {
            DemotionCountdownBanner(pending: pending,
                                     onKeepSuper: chat.keepSuperForPendingDemotion,
                                     onSendNow: chat.confirmPendingDemotion,
                                     onExpire: chat.confirmPendingDemotion,
                                     onCancel: chat.cancelPendingDemotion)
        } else if let label = chat.tierDemotionText {
            // "auto"-mode post-send chip. Persists until the user's own next
            // routed send resolves (finishTierDecision replaces/clears it)
            // or this explicit dismiss -- never on a timer (see the start()
            // comment in CommandemChat.swift for the fix this chip needed).
            // reaskOnSuper() forces the super binding directly with the
            // original draft and records an escalation -- it must NOT go
            // through send("@super " + text), which re-entered ordinary tier
            // routing on a mangled draft and recorded nothing (owner report
            // 2026-10-12, "the reask button isn't working").
            HStack(spacing: 6) {
                Button(label) { chat.reaskOnSuper() }
                    .buttonStyle(.borderless).font(.caption).disabled(chat.busy)
                Button {
                    chat.dismissDemotionChip()
                } label: {
                    Image(systemName: "xmark.circle.fill")
                }
                .buttonStyle(.plain).font(.caption2).foregroundStyle(.secondary)
                .accessibilityLabel("Dismiss")
            }
        } else if let warning = promptQualityWarning, rewindBeforeIndex == nil {
            ChatPromptQualityChip(warning: warning, project: project,
                                  profile: agentAccount,
                                  onImprove: { applyPromptQualityImprovement(warning) },
                                  onDismiss: dismissPromptQualityReview,
                                  onDisableProject: disablePromptQualityForProject,
                                  onDisableProfile: disablePromptQualityForProfile)
                .suggestionImpression(qualityEvidence)
        } else if modelNudgeEnabled, let nudge = modelNudge, rewindBeforeIndex == nil {
            ChatModelNudgeChip(suggestion: nudge,
                               onUse: { applyNudge(nudge) },
                               onDismiss: dismissNudge)
                .suggestionImpression(nudgeEvidence)
        } else if let prompt = chat.matrixBridgeFeedbackPrompt,
                  !chat.busy,
                  draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            MatrixBridgeFeedbackBar(
                prompt: prompt,
                onRate: chat.rateLastMatrixBridge,
                onDismiss: chat.dismissMatrixBridgeFeedback)
        } else if chat.suggestionRatingSeed != nil,
                  draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            ChatSuggestionRatingBar(
                onRate: chat.rateLastSuggestion,
                onDismiss: chat.dismissSuggestionRating)
        } else if showReplyBar {
            replyBar
        } else if canRequestReplies {
            // The agent just replied and the composer is empty: offer to
            // GENERATE tap-reply chips on demand. The on-device model (~1-2s) is
            // fair to run on an explicit tap, vs the per-turn tax that made it
            // off-by-default. Once generated, showReplyBar takes over.
            suggestRepliesButton
        } else {
            suggestionBar
        }
    }

    // Shown when a reply is possible but not yet generated: composer empty, the
    // last visible turn is the assistant's, no chips yet, idle.
    private var canRequestReplies: Bool {
        rewindBeforeIndex == nil
            && chat.smartReplies.isEmpty
            && chat.lastVisibleRole == "assistant"
            && !chat.busy
            && draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private var suggestRepliesButton: some View {
        Button { chat.requestSmartReplies() } label: {
            HStack(spacing: 5) {
                if chat.generatingReplies {
                    ProgressView().controlSize(.mini)
                } else {
                    Image(systemName: "sparkles").font(.caption2)
                }
                Text(chat.generatingReplies ? "Suggesting replies…" : "Suggest replies")
                    .font(.caption)
            }
            .foregroundStyle(.secondary)
        }
        .buttonStyle(.borderless)
        .disabled(chat.generatingReplies)
        .padding(.horizontal, Space.md)
        .padding(.bottom, 3)
        .help("Generate quick, editable replies to the agent's last message using the suggestion model.")
    }

    // scheduleNudge debounces draft edits into ONE `commandem complexity`
    // estimate ~700ms after typing stops. It NEVER fires per-keystroke, and
    // short-circuits (clearing any live nudge) for: the pref being off, edit-
    // rewind mode, a too-short draft, a draft already dismissed, or a selection
    // with no cheaper room (couldNudge). Each call cancels the prior in-flight
    // estimate, so only the latest draft is ever evaluated.
    func scheduleNudge() {
        nudgeTask?.cancel()
        // The cheaper-model nudge suggests claude models; irrelevant for codex/gemini.
        guard modelNudgeEnabled, rewindBeforeIndex == nil, chatAgent == "claude" else {
            modelNudge = nil; return
        }
        // Only nudge on a FRESH conversation -- the moment the model choice
        // actually defines the session and switching costs nothing. A message
        // INSIDE a live conversation is not a standalone task: the estimator
        // can't see the session context (a "simple" follow-up rides a complex
        // task), and a mid-session switch restarts + replays the transcript.
        // Nudging every draft was the "keeps pushing haiku on every message"
        // failure; per-message routing is claude's own job mid-session.
        // hasMessages, not `messages`: this runs in a body-evaluated path, and
        // subscribing to the array would re-render the composer (and rebuild the
        // command Menu's Pickers) on every streamed flush.
        guard !chat.hasMessages else {
            modelNudge = nil; return
        }
        let trimmed = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard ChatModelNudge.wordCount(trimmed) >= ChatModelNudge.minWords else {
            modelNudge = nil; return
        }
        // Dismissed for this exact draft -> stay hidden until it changes.
        if trimmed == nudgeDismissedDraft { return }
        // Already on the cheapest reachable setting -> nothing to suggest; skip
        // the subprocess entirely.
        guard ChatModelNudge.couldNudge(currentModel: chatModel,
                                        currentEffort: chatEffort) else {
            modelNudge = nil; return
        }
        let path = model.commandemPath
        nudgeTask = Task {
            try? await Task.sleep(nanoseconds: 700_000_000)
            if Task.isCancelled { return }
            let evidence = SuggestionProducerEvidence.modelEffortEvidence(suggestionProducerContext)
            let r = await CommandemExec.capture(commandemPath: path,
                                              ["complexity", "--json", "--", trimmed])
            if Task.isCancelled { evidence.complete(candidateIDs: [], failure: "cancelled"); return }
            guard r.ok, let data = r.output.data(using: .utf8),
                  let est = try? JSONDecoder().decode(ComplexityEstimate.self, from: data)
            else { evidence.complete(candidateIDs: [], failure: "classification"); return }
            // The draft may have moved on (or been dismissed) while we awaited
            // the subprocess; only publish against the still-live draft, and
            // decide against the CURRENT model/effort (the user may have just
            // changed it), so we never nudge stale.
            let live = draft.trimmingCharacters(in: .whitespacesAndNewlines)
            guard live == trimmed, live != nudgeDismissedDraft else {
                evidence.complete(candidateIDs: [], failure: "superseded"); return
            }
            chat.cacheComplexity(est, draft: trimmed)
            modelNudge = evidence.completeModel(est, model: chatModel, effort: chatEffort)
            nudgeEvidence = evidence
        }
    }

    // applyNudge switches this project's model and/or effort to the cheaper
    // suggestion, then clears the nudge. The new selection is no longer heavier
    // than the hint, so it won't re-fire. The nudge only shows on a FRESH
    // conversation, so the switch applies to the session about to start -- no
    // restart, no replay (a mid-session change would go through the lazy
    // queueModelSwitch path instead).
    func applyNudge(_ nudge: ChatModelNudge.Suggestion) {
        if let seed = nudgeEvidence?.insert(text: draft.trimmingCharacters(in: .whitespacesAndNewlines)) {
            chat.bindSuggestionSeed(seed)
        }
        if let m = nudge.model { chatModel = m }
        if let e = nudge.effort { chatEffort = e }
        nudgeTask?.cancel()
        modelNudge = nil
        model.flash(nudge.appliedNotice)
    }

    // dismissNudge hides the nudge for the CURRENT draft; it re-appears only if
    // the draft changes materially (its trimmed text differs).
    func dismissNudge() {
        nudgeEvidence?.dismissed()
        nudgeDismissedDraft = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        nudgeTask?.cancel()
        modelNudge = nil
    }

    // Debounced, provider-neutral, and free: the Go core owns the calibrated
    // classifier; the app publishes a result only if the same draft is still
    // live. A dismissal sticks to that exact trimmed draft.
    func schedulePromptQualityReview() {
        promptQualityTask?.cancel()
        // Never leave a result for the prior draft visible while the new one
        // is inside the debounce window or its subprocess is running.
        promptQualityWarning = nil
        guard rewindBeforeIndex == nil,
              ChatPromptQualityPrefs.effective(agent: chatAgent, account: agentAccount,
                                               project: project) else {
            return
        }
        let trimmed = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard ChatPromptQuality.wordCount(trimmed) >= ChatPromptQuality.minimumWords else {
            promptQualityWarning = nil
            return
        }
        if trimmed == promptQualityDismissedDraft { return }
        let path = model.commandemPath
        promptQualityTask = Task {
            try? await Task.sleep(nanoseconds: 700_000_000)
            if Task.isCancelled { return }
            let evidence = SuggestionProducerEvidence.promptQualityEvidence(suggestionProducerContext)
            let result = await CommandemExec.capture(commandemPath: path,
                                                      ["complexity", "--json", "--", trimmed])
            if Task.isCancelled { evidence.complete(candidateIDs: [], failure: "cancelled"); return }
            guard result.ok, let data = result.output.data(using: .utf8),
                  let estimate = try? JSONDecoder().decode(SpecificityEstimate.self, from: data)
            else { evidence.complete(candidateIDs: [], failure: "classification"); return }
            let live = draft.trimmingCharacters(in: .whitespacesAndNewlines)
            guard live == trimmed, live != promptQualityDismissedDraft else {
                evidence.complete(candidateIDs: [], failure: "superseded"); return
            }
            promptQualityWarning = evidence.completeQuality(estimate)
            qualityEvidence = evidence
        }
    }

    func dismissPromptQualityReview() {
        qualityEvidence?.dismissed()
        promptQualityDismissedDraft = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        promptQualityTask?.cancel()
        promptQualityWarning = nil
    }

    func disablePromptQualityForProject() {
        ChatPromptQualityPrefs.setProject(false, project: project)
        clearPromptQualityReview()
        model.flash("Prompt review is off for \(project). Re-enable it from the / menu.")
    }

    func disablePromptQualityForProfile() {
        ChatPromptQualityPrefs.setProfile(false, agent: chatAgent, account: agentAccount)
        clearPromptQualityReview()
        model.flash("Prompt review is off for Profile \(agentAccount). Re-enable it from the / menu.")
    }

    func applyPromptQualityImprovement(_ warning: ChatPromptQuality.Warning) {
        let improved = ChatPromptQuality.improvedDraft(draft, warning: warning)
        if let seed = qualityEvidence?.insert(text: improved.trimmingCharacters(in: .whitespacesAndNewlines)) {
            chat.bindSuggestionSeed(seed)
        }
        promptQualityTask?.cancel()
        promptQualityWarning = nil
        // Treat the scaffold as reviewed until the user edits it. That avoids
        // immediately warning about deliberately blank fields while keeping
        // the exact-draft dismissal rule: any material edit can be rechecked.
        promptQualityDismissedDraft = improved.trimmingCharacters(in: .whitespacesAndNewlines)
        draft = improved
        composerFocusNonce &+= 1
    }

    private func clearPromptQualityReview() {
        promptQualityTask?.cancel()
        promptQualityWarning = nil
        promptQualityDismissedDraft = ""
    }

    private var showReplyBar: Bool {
        rewindBeforeIndex == nil
            && !chat.smartReplies.isEmpty
            && draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    // Smart-reply chips: tap loads the reply into the composer (editable before
    // sending, the safe default for steering real work) and clears the row.
    private var replyBar: some View {
        ChatReplyBar(replies: chat.smartReplies, project: project,
                     evidence: chat.smartReplyEvidence,
                     provider: chatAgent, account: agentAccount,
                     model: chatModel, privacyMode: privacyMode,
                     onPick: { picked, seed in
                         draft = picked
                         chat.bindSuggestionSeed(seed)
                         chat.clearSmartReplies()
                     })
    }

    // Draft-aware suggestion chips: adapt to what you're typing (the draft
    // becomes the retrieval query) and step aside during a rewind edit.
    private var suggestionBar: some View {
        ChatSuggestionBar(project: project, commandemPath: model.commandemPath,
                          provider: chatAgent, account: agentAccount,
                          model: chatModel, privacyMode: privacyMode,
                          draft: draft, active: rewindBeforeIndex == nil,
                          onPick: { picked, seed in
                              draft = picked
                              chat.bindSuggestionSeed(seed)
                          },
                          onNotice: { model.flash($0) })
    }

    var composerBox: some View {
        let canSend = !((draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                         && chat.pendingImages.isEmpty)
                        || !(chat.connected || chat.canSendWhileDisconnected)
                        || chat.pendingConfirm != nil)
        return VStack(spacing: 0) {
            // The one per-conversation configuration row (Loadout / privacy /
            // Profile / workbench / Agent / Model / Effort / live telemetry /
            // session) -- formerly a separate banner above the transcript,
            // consolidated here (owner, 2026-10-05).
            chatContextHeader
            if let bridge = matrixBridgePreview {
                MatrixBridgeReviewCard(
                    pending: bridge,
                    matrixEvidence: matrixSuggestionEvidence,
                    transitionEvidence: transitionSuggestionEvidence,
                    onToggleSelection: toggleMatrixBridgeSelection,
                    onToggleExpanded: toggleMatrixBridgeExpanded,
                    onContinue: continueWithMatrixBridge,
                    onStartClean: startMatrixTransitionClean,
                    onCancel: cancelMatrixSuggestion)
            }
            rewindBar
            if let preview = heldBurstPreview {
                ChatHeldBurstPreviewBar(
                    count: preview.count,
                    onCancel: { cancelHeldBurstPreview(keepSeparate: false) },
                    onKeepSeparate: { cancelHeldBurstPreview(keepSeparate: true) })
            }
            // Not "Message <project>" -- a project isn't a person, and the
            // composer takes TASKS as much as questions. "What's next" is the
            // product's own vocabulary (rules.Suggest, the suggestion chips).
            ComposerField(text: $draft, placeholder: "What's next for \(project)?",
                          isEnabled: chat.pendingConfirm == nil,
                          slashCommands: chat.slashCommands,
                          workingDir: projectWorkingDir,
                          // Adapter mentions route one turn; Commander retains its Claude summon.
                          agentMention: AgentIdentityPrefs.name,
                          agentMentions: MentionRoute.agents,
                          onSend: submit,
                          onManualClear: chat.abandonSuggestionOnManualDraftClear,
                          onFocusChange: { composerFocused = $0 },
                          onRecall: historyPrev,
                          onRecallForward: historyNext,
                          onRecallCancel: historyCancel,
                          isRecalling: isRecallingHistory,
                          // project switch (VS Code-style) OR a composer load
                          // (option chip / copy-to-composer) both change the key.
                          focusKey: "\(project)#\(composerFocusNonce)",
                          flushKey: chatNamespace,
                          allowsMirroredTransfer: !privacyMode.usesEphemeralRetention,
                          onFlushPersist: {
                              // The SECOND debounce layer (design doc: "cancel
                              // both"). Read `draft` fresh -- flush() above has
                              // already pushed the live NSTextView text into it
                              // synchronously, so this persists exactly what was
                              // just typed, not a stale 400ms-old value.
                              draftSaveTask?.cancel()
                              if !privacyMode.usesEphemeralRetention {
                                  ChatDraftPrefs.setDraft(draft, for: chatNamespace)
                              } else if !draft.isEmpty {
                                  // Design doc: "Carry an ephemeral draft in
                                  // memory only, consumed by the arriving
                                  // composer; never write it to defaults." A
                                  // cross-pane move tears THIS host down and
                                  // mounts a FRESH ChatPaneView for the same
                                  // namespace in the other pane; that mount's
                                  // onAppear resets draft to "" for an
                                  // ephemeral chat (nothing persisted to load).
                                  // `chat` is the one thing that does NOT
                                  // change across the move (ChatRegistry keeps
                                  // the same CommandemChat for an unchanged
                                  // namespace), so its existing pendingDraft
                                  // tee -- built for the roadmap "work on it
                                  // in chat" handoff -- is the in-memory
                                  // carrier: the arriving pane's own
                                  // onAppear -> consumePendingDraft() reads it
                                  // straight back, still never touching disk.
                                  chat.pendingDraft = draft
                              }
                          })
                // No flex frame here: ComposerField now sizes itself
                // deterministically (sizeThatFits, clamped 24...120). Wrapping
                // it in .frame(minHeight:maxHeight:) re-adds the flex-frame
                // negotiation that stormed (see ComposerField.sizeThatFits).
                .padding(.horizontal, 12)
                .padding(.top, Space.sm)
                .padding(.bottom, Space.xs)

            Divider().opacity(0.25).padding(.horizontal, 12)

            // The bottom bar behind an ISOLATION BOUNDARY (phase 18,
            // probe-convicted): its Menus/Pickers are eager AppKit pop-ups
            // whose layout rode every stream tick's outer pass -- 3.0x the
            // tick cost, 81% recovered by this boundary (quiet-machine A/B,
            // reps non-overlapping). The key carries every BY-VALUE capture
            // (count-pinned against bottomBarKeyNames by test, the
            // index-matched-instrument doctrine); chat/model references stay
            // live inside the host's own graph. Height travels out as a
            // number (the arm-F plumbing the synthetic probe measured).
            if ChatAppearancePrefs.isolateComposerBar {
                IsolatedHost(key: bottomBarKey(canSend: canSend), label: "composerBar",
                             names: Self.bottomBarKeyNames,
                             colorScheme: composerColorScheme,
                             onHeight: { h in
                                 if h > 0, abs(h - composerBarHeight) > 0.5 { composerBarHeight = h }
                             }) {
                    bottomBar(canSend: canSend)
                        .themedForeground()
                        .tint(composerAccent)
                        .preferredColorScheme(composerColorScheme)
                }
                .frame(height: composerBarHeight)
            } else {
                bottomBar(canSend: canSend)
            }
        }
        .background(ComposerChromeBackground(focused: $composerFocused))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("chat.composer.surface")
        .padding(Space.sm)
    }

    // The composer's bottom bar -- THE CLEAN INPUT ROW (composer redesign,
    // Mission: composer glass-dock + two-tier strip, owner 2026-10-20):
    // the combined "+" (attach + commands) menu, mic, and the round Send/
    // Stop button. Everything that moved UP into the top strip
    // (`chatContextHeader`): Shared permissions (redundant with the "+"
    // menu's own "Permissions > Shared permissions…" entry -- removed
    // outright, not moved, since that menu already carried it), usage/
    // quota telemetry, the text-size zoom control, and the Mode/auto-
    // continue/session cluster. The standalone attach ("+") icon button is
    // ALSO gone (coordinator review round 2, clutter-budget item): its
    // action is now the FIRST entry inside the combined menu below, which
    // took over the "+" glyph itself. Extracted whole so it can render
    // behind the isolation boundary above (or inline, pref off) without
    // duplication.
    @ViewBuilder func bottomBar(canSend: Bool) -> some View {
        HStack(spacing: 6) {
            ComposerCommandMenu(project: project, chat: chat,
                                state: ComposerChatState(chat), model: model,
                                chatAgent: $chatAgent, chatModel: $chatModel,
                                chatEffort: $chatEffort, agentAccount: agentAccount,
                                switchOnFlag: $switchOnFlag,
                                flagFallbackModel: $flagFallbackModel, pick: $pick,
                                models: models, efforts: efforts,
                                attachImage: attachImage,
                                forkConversation: forkConversation,
                                exportConversation: exportConversation, mode: $mode, sessions: sessions)
                .equatable()
            Spacer(minLength: 8)
            // Quick Answer stays beside Send/Stop (not a "configuration"
            // control the top strip owns, and not one of the redesign's
            // named four input-row items either) -- it is a conditional
            // ACTION alternative to Send that only ever appears mid-turn,
            // so it belongs in the action cluster it modifies. Disclosed
            // deviation from the literal "attach, /, mic, Send/Stop only"
            // phrasing; see the Mission notes.
            sidecarButton
            // Mic shows only while the draft is empty (control-count
            // reduction item 4): Send already always owns the primary
            // action slot once there is text to send, so a mic icon beside
            // a non-empty draft was a control with nothing left to say.
            // Dictation still reaches the SAME draft via the slash menu's
            // existing affordances if dictation is wanted mid-edit.
            if draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                VoiceInputButton(draft: $draft,
                                 spokenLoopArmed: $spokenTurnLoop,
                                 listenTrigger: $spokenListenTrigger,
                                 project: project,
                                 commandemPath: model.commandemPath) {
                    model.openSettings(.audio)
                }
            }
            composerActionButton(canSend: canSend)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
    }

    /// Names for the boundary key's components, index-matched -- the doctrine:
    /// an index-matched instrument asserts its count against the thing it
    /// names (ComposerBarKeyTests pins key.count == names.count and that each
    /// component actually moves the key).
    static let bottomBarKeyNames: [String] = [
        "project", "agent", "account", "model", "effort", "mode", "pick", "sessionLabel",
        "canSend", "switchOnFlag", "flagFallback", "models", "efforts",
        "sessionsIdentity", "promptTokens", "outputTokens", "tokensReported",
        "appearanceMode", "accentName", "themeGeneration", "controlDensityName",
    ]

    /// Every BY-VALUE capture the bar's content reads from the outer view --
    /// a stale one would freeze on screen (the IsolatedHost contract), so
    /// each is a key component. chat/model are observable REFERENCES and stay
    /// live inside the host without re-keying. Pure builder, unit-testable.
    ///
    /// `controlDensityName` ADDED by the composer redesign: the shrunk bottom
    /// row still scales attach/mic/Send via `cd()` (ControlDensityPrefs), and
    /// this key was missing it even before the redesign -- a density change
    /// while the isolated bottom bar was mounted left those controls stale
    /// until some OTHER key field happened to change. Fixed here, alongside
    /// the row this bar now renders actually needing it.
    static func makeBottomBarKey(project: String, agent: String, account: String, model: String,
                                 effort: String, mode: String, pick: SessionPick,
                                 sessionLabel: String, canSend: Bool,
                                 switchOnFlag: Bool, flagFallback: String,
                                 models: [String], efforts: [String],
                                 sessionsIdentity: String,
                                 promptTokens: Int, outputTokens: Int,
                                 tokensReported: Bool, appearanceMode: String,
                                 accentName: String, themeGeneration: Int,
                                 controlDensityName: String) -> [AnyHashable] {
        [project, agent, account, model, effort, mode, pick, sessionLabel,
         canSend, switchOnFlag, flagFallback, models, efforts,
         sessionsIdentity, promptTokens, outputTokens, tokensReported,
         appearanceMode, accentName, themeGeneration, controlDensityName]
    }

    private func bottomBarKey(canSend: Bool) -> [AnyHashable] {
        // The sessions identity mirrors ComposerControlsCluster's own menu
        // identity (membership/order/titles -- never lastActivity/messages,
        // which tick during streaming and would defeat the boundary).
        let ident = sessions.map { "\($0.id)|\($0.provider ?? "")|\($0.title ?? "")" }
            .joined(separator: "\u{1F}")
        return Self.makeBottomBarKey(
            project: project, agent: chatAgent, account: agentAccount, model: chatModel,
            effort: chatEffort, mode: mode, pick: pick,
            sessionLabel: sessionLabel, canSend: canSend,
            switchOnFlag: switchOnFlag, flagFallback: flagFallbackModel,
            models: models, efforts: efforts, sessionsIdentity: ident,
            promptTokens: chat.promptTokens, outputTokens: chat.outputTokens,
            tokensReported: chat.tokenUsageReported,
            appearanceMode: composerAppearanceMode, accentName: composerAccentName,
            themeGeneration: composerThemeGeneration,
            controlDensityName: ControlDensityPrefs.effective(controlDensityName))
    }

    // rewindBar appears only while edit-rewind is active. It shows which
    // message will be branched, with a Cancel; the idle keyboard hint was
    // removed because it permanently consumed composer space for a shortcut
    // already listed in Keyboard Shortcuts.
    @ViewBuilder
    private var rewindBar: some View {
        if let n = rewindBeforeIndex {
            HStack(spacing: Space.sm) {
                Image(systemName: "pencil.and.outline")
                Text("Editing message \(n) — send to rewind the conversation to here")
                    .lineLimit(1)
                Spacer(minLength: 4)
                Button("Cancel") {
                    rewindBeforeIndex = nil
                    draft = ""
                }
                .buttonStyle(.borderless)
            }
            .font(.caption)
            .foregroundStyle(.orange)
            .padding(.horizontal, Space.md)
            .padding(.vertical, 5)
        }
    }

    // "Quick Answer" (phase 30): a small secondary action shown ONLY while a
    // turn is running. Send (the primary action while busy) delivers your
    // message to the RUNNING AGENT -- it runs as the next turn, so a follow-up
    // instruction actually reaches the task. This button instead answers your
    // message NOW, alongside the running turn, WITHOUT the task seeing it --
    // for a quick side question you don't want to queue or interrupt with. The
    // tooltip is explicit about that difference because it is the one thing a
    // user must not be surprised by (a "quick answer" cannot instruct the
    // task). Rendered only when busy so the idle composer is unchanged.
    @ViewBuilder
    private var sidecarButton: some View {
        if chat.busy {
            let hasDraft = !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            let supported = chat.supportsAction("quick_answer", agent: chatAgent)
            Button {
                askOnSide()
            } label: {
                // ICON ONLY, name on hover (owner). The visible "Quick answer"
                // text crowded the bar and pushed the PRIMARY action toward
                // losing its own "Send" label -- and between the two, the
                // primary one is the label worth spending width on. The name
                // still exists, in the tooltip and to VoiceOver; it is the
                // pixels that are gone, not the affordance.
                //
                // Kept as a Label (not a bare Image) with .iconOnly so the
                // accessible title travels with it by construction.
                Label("Quick Answer", systemImage: "bolt.horizontal")
                    .font(ChatAppearancePrefs.chromeFont(cd(13), weight: .medium))
                    .labelStyle(.iconOnly)
                    .frame(width: cd(30), height: cd(30))
                    .contentShape(Rectangle())
            }
            .buttonStyle(HoverFillButtonStyle())
            .foregroundStyle(hasDraft && supported ? Color.accentColor : Color.secondary)
            .disabled(!hasDraft || !chat.connected || !supported)
            .accessibilityLabel("Quick Answer alongside the running task")
            .help(Self.quickAnswerHelp(supported: supported,
                                       provider: ChatAgentPrefs.label(chatAgent)))
        }
    }

    static func quickAnswerHelp(supported: Bool, provider: String) -> String {
        guard supported else {
            return "Quick Answer is unavailable for \(provider). Use Send to queue the question for the running agent."
        }
        return "Quick Answer — answer this now, alongside the running task, with a separate "
            + "one-shot agent (same model). It does NOT interrupt the task and "
            + "the task will NOT see this message — use plain Send to give the "
            + "running agent a follow-up instruction."
    }

    // The + attach button (clipboard image, else file picker; drag/paste
    // also work). Extracted so composerBox stays under the type-checker's
    // complexity budget.
    private var attachButton: some View {
        let supported = chat.supportsAction("images", agent: chatAgent)
        return Button {
            attachImage()
        } label: {
            Image(systemName: "plus")
                .font(ChatAppearancePrefs.chromeFont(cd(18), weight: .medium))
                .frame(width: cd(30), height: cd(30))
                .contentShape(Rectangle())
        }
        // Plain (borderless) to MATCH the adjacent "/" command Menu, which must
        // stay `.menuStyle(.borderlessButton)` (a custom ButtonStyle on a Menu
        // storms -- see commandMenu). The two sit side by side in the composer,
        // so they share one style: consistent by leveling to plain, NOT by
        // making the Menu masquerade as a filled button. Do not reintroduce
        // HoverFillButtonStyle here in isolation -- it desyncs the pair again.
        .buttonStyle(.plain)
        .foregroundStyle(.secondary)
        .disabled(!supported)
        .accessibilityLabel("Attach image")
        .help(supported
              ? "Attach an image; clipboard image if there is one, else pick a file. You can also drag image files onto the chat or paste (⌘V)."
              : "Images are unavailable for \(ChatAgentPrefs.label(chatAgent)). Switch to an agent that accepts image input.")
    }


    // Harvest the selected Profile's exact usage on demand. Current Claude
    // versions report unified windows on one brief headless Haiku turn; older
    // builds fall back to a PTY statusLine probe. The explicit action keeps
    // that provider turn visible and attributable.
    func refreshExactUsage() {
        guard !refreshingUsage else { return }
        refreshingUsage = true
        let profileLabel = agentAccount == "default" ? "" : " for \(agentAccount)"
        model.flash("Harvesting exact Claude usage\(profileLabel) (a brief background session)…")
        usageFetchTask?.cancel()
        usageFetchTask = Task {
            _ = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            CommandemUsage.arguments(account: agentAccount,
                                                                     refresh: true))
            let report = await CommandemUsage.fetch(commandemPath: model.commandemPath,
                                                     account: agentAccount, force: true)
            guard !Task.isCancelled else { refreshingUsage = false; return }
            usage = report
            refreshingUsage = false
            if let f = report?.real?.fiveHour, let d = report?.real?.sevenDay {
                model.flash("Exact usage: 5h \(Int(f.usedPercentage))% · 7d \(Int(d.usedPercentage))%")
            } else {
                model.flash("Usage refresh finished (no exact % returned — is claude logged in?)")
            }
        }
    }

    // BOTH quota windows at a glance (session 5h + weekly 7d), replacing the
    // single cryptic ring that showed one number with no reset (owner: the
    // indicator was "abysmal", "the info is not useful"). Exact % when harvested,
    // else a traffic-light dot; a click opens the full breakdown with resets.
    // internal (not private): moved into chatContextHeader's top strip
    // (CommandemChatPane.swift, a different file/extension of ChatPaneView)
    // by the composer redesign.
    var usageIndicator: some View {
        let windows = claudeQuotaWindows
        return Button { showUsageDetail.toggle() } label: {
            HStack(spacing: 6) {
                ForEach(windows) { ProviderQuotaChip(window: $0) }
            }
        }
        .buttonStyle(.plain)
        .opacity(hasUsageData ? 1 : 0.35)
        .overlay { if refreshingUsage { ProgressView().controlSize(.mini).scaleEffect(0.5) } }
        .help(usageHelp)
        .accessibilityLabel("Claude quota. \(usageHelp)")
        .popover(isPresented: $showUsageDetail, arrowEdge: .bottom) { usageDetailPopover }
    }

    private var hasUsageData: Bool {
        usage?.real != nil || usage?.window != nil
            || !(usage?.windows?.isEmpty ?? true) || chat.rateLimit != nil
    }

    private func lightWindow(_ type: String) -> CommandemUsage.LightWindow? {
        if let cached = usage?.windows?.first(where: { $0.type == type }) {
            return cached
        }
        guard let live = chat.rateLimit, live.type == type else { return nil }
        return .init(type: type, status: live.status, overage: live.overage,
                     resetsAt: live.resetsAt.map { ISO8601DateFormatter().string(from: $0) } ?? "",
                     stale: live.resetsAt.map { $0 < Date() } ?? false)
    }

    private func quotaWindow(tag: String, title: String, exact: Double?,
                             live: CommandemUsage.LightWindow?) -> ProviderQuotaWindow {
        let reset = live.flatMap { ISO8601DateFormatter().date(from: $0.resetsAt) }
        return ProviderQuotaWindow(tag: tag, title: title, usedPercentage: exact,
                                   status: live?.status ?? "", overage: live?.overage ?? false,
                                   stale: (live?.stale ?? false) || (usage?.real?.isStale ?? false),
                                   resetsAt: reset)
    }

    private var claudeQuotaWindows: [ProviderQuotaWindow] {
        [quotaWindow(tag: "5h", title: "Session (5h)",
                     exact: usage?.real?.fiveHour?.usedPercentage,
                     live: lightWindow("five_hour")),
         quotaWindow(tag: "7d", title: "Weekly (7d)",
                     exact: usage?.real?.sevenDay?.usedPercentage,
                     live: lightWindow("seven_day"))]
    }

    // The click-through breakdown: each window labeled with a bar + % + reset,
    // per-model weekly when present, a staleness note, and the refresh action.
    private var usageDetailPopover: some View {
        let now = Date()
        return VStack(alignment: .leading, spacing: 10) {
            Text("Claude subscription quota").font(.headline)
            Text("Not the conversation context (that's the token meter, top-right).")
                .font(.caption2).foregroundStyle(.secondary)
            Divider()
            ForEach(claudeQuotaWindows) { ProviderQuotaWindowRow(window: $0, now: now) }
            if let o = usage?.real?.sevenDayOpus?.usedPercentage {
                Text("Weekly by model: Opus \(Int(o.rounded()))% · Sonnet \(Int((usage?.real?.sevenDaySonnet?.usedPercentage ?? 0).rounded()))%")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            if let r = usage?.real, r.isStale || r.isSessionStale {
                Text("Exact % captured \(r.ageShort) — commandem only sees turns it drives, so work in a terminal or another Claude session is not counted here.")
                    .font(.caption2).foregroundStyle(.orange).fixedSize(horizontal: false, vertical: true)
            } else if usage?.real == nil {
                Text("No exact percentage is cached for this Profile yet. Refresh runs one minimal provider turn.")
                    .font(.caption2).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }
            Divider()
            Text(ProviderQuotaPresentation.tokenDetail(input: chat.promptTokens,
                                                       output: chat.outputTokens,
                                                       reported: chat.tokenUsageReported))
                .font(.caption2).foregroundStyle(.secondary)
            Button(refreshingUsage ? "Harvesting exact %…" : "Refresh exact %") { refreshExactUsage() }
                .disabled(refreshingUsage)
        }
        .padding(14)
        .frame(width: 300)
    }

    private var usageHelp: String {
        var footer: [String] = []
        if let r = usage?.real {
            if r.isStale {
                footer.append("Exact percentages are \(r.ageShort) old and may be stale; refresh them from an interactive terminal.")
            }
        } else if usage?.windows?.isEmpty ?? true, let w = usage?.window {
            let pct = w.pctUsed ?? 0
            footer.append("Activity estimate: ~\(pct)% of the current window; exact percentages need an interactive terminal.")
        } else if usage?.real == nil {
            footer.append("No exact percentage is cached for this Profile yet; Refresh exact % runs one minimal provider turn.")
        }
        if let rl = chat.rateLimit {
            footer.append("Live limit: \(rl.status)" + (rl.overage ? " (on overage)" : ""))
        }
        return ProviderQuotaPresentation.help(provider: "Claude", windows: claudeQuotaWindows,
                                              now: Date(), inputTokens: chat.promptTokens,
                                              outputTokens: chat.outputTokens,
                                              tokensReported: chat.tokenUsageReported,
                                              footer: footer)
    }



    // Upper-bar text-size (zoom) control: shows the current size, scroll
    // over it to step, click to pick. Bound to the same per-app @AppStorage
    // the Settings sheet uses, so the two stay in lockstep. (Font DESIGN
    // stays in Settings -- the composer control is just the zoom the user
    // reaches for.)
    // internal (not private): moved into chatContextHeader's top strip
    // (CommandemChatPane.swift, a different file/extension of ChatPaneView)
    // by the composer redesign.
    var appearanceMenu: some View {
        ZoomControl(sizeName: $fontSizeName, sizes: ChatAppearancePrefs.fontSizes)
            .fixedSize()
            .accessibilityLabel("Chat text size")
    }


    // The primary composer button (composer redesign, control-count
    // reduction item 4): ONE round, icon-only button -- Send when idle,
    // Stop while a turn is in flight -- never both side by side. This is a
    // DELIBERATE, EXPLICIT reversal of the 2026-07-29 "Send is ALWAYS
    // present, to the right of Stop" decision recorded below (kept for the
    // historical record), made by the same owner on 2026-10-20: typing a
    // mid-turn follow-up and pressing plain Return still delivers it as the
    // next turn exactly as before (`ComposerField`'s own Return handling,
    // untouched by this button) -- what's gone is only the SEPARATE visible
    // Send glyph sitting beside Stop, and with it the standalone ⌘-Return
    // global shortcut while busy (Return inside the field is unaffected).
    //
    // Historical note (2026-07-29, superseded above): "They used to swap,
    // so mid-turn the composer offered no send affordance at all -- even
    // though claude queues a mid-turn message as the next turn." That
    // concern is addressed differently now (the keyboard path, not a
    // second button) rather than reopened blind.
    @ViewBuilder
    private func composerActionButton(canSend: Bool) -> some View {
        Group {
            if chat.busy {
                Button {
                    stopGenerating()
                } label: {
                    Image(systemName: "stop.fill")
                        .font(ChatAppearancePrefs.chromeFont(cd(13)))
                        .foregroundStyle(Color(nsColor: .textBackgroundColor))
                        .frame(width: cd(32), height: cd(32))
                        .background(Circle().fill(Color.primary))
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Stop generating")
                .help("Stop generating (keeps the session; the current reply is abandoned). Type a follow-up and press Return to send it as the next turn.")
            } else {
                let glyph: Color = canSend ? Color.white : Color.secondary
                let fill: AnyShapeStyle = canSend
                    ? AnyShapeStyle(Color.accentColor)
                    : AnyShapeStyle(Color.secondary.opacity(0.20))
                Button(action: submit) {
                    Image(systemName: "arrow.up")
                        .font(ChatAppearancePrefs.chromeFont(cd(14), weight: .bold))
                        .foregroundStyle(glyph)
                        .frame(width: cd(32), height: cd(32))
                        .background(Circle().fill(fill))
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Send message")
                .help("⏎ send · ⇧⏎ newline")
                .keyboardShortcut(.return, modifiers: .command)
                .disabled(!canSend)
            }
        }
        // The composer bar is deliberately dense, especially when two project
        // panes share the window. SwiftUI otherwise compresses this trailing
        // cluster before several Menu-backed controls; preserve the primary
        // action's intrinsic size, never let it shrink.
        .fixedSize(horizontal: true, vertical: false)
        .layoutPriority(2)
    }

    // The history RING (shell/Cursor idiom). Up (historyPrev) walks BACK through
    // your prior user messages, Down (historyNext) walks forward, Escape
    // (historyCancel) restores the in-progress draft. The ring derives from the
    // transcript's user turns (HISTORICAL included -- so it works on a resumed
    // session, where every turn is historical until you send). Landing on a turn
    // arms an edit-rewind to before it, generalising the old "Up to edit the
    // last message" behaviour: edit a recalled turn and send to branch there.
    private var historyUsers: [CommandemChat.ChatMessage] {
        chat.messages.filter { $0.role == "user" }
    }

    var isRecallingHistory: Bool { historyIndex != nil }

    // Up: enter the ring (stashing the current draft) or step to an older turn.
    private func historyPrev() {
        guard !chat.busy else { return }
        let users = historyUsers
        let entering = historyIndex == nil
        switch ComposerHistoryRing.back(index: historyIndex, count: users.count) {
        case .none, .exitRestore:
            return
        case .show(let i):
            if entering { historyStash = draft }  // protect the in-progress draft (Esc restores)
            historyIndex = i
            draft = users[i].text
            rewindBeforeIndex = canEditWithRewind ? userIndex(of: users[i]) : nil
            if entering {
                model.flash(canEditWithRewind
                    ? "History (↑/↓ to cycle, Esc to cancel; edit + send to rewind)"
                    : "History (↑/↓ to cycle, Esc to cancel; edit + send as a new message)")
            }
        }
    }

    // Down: step to a newer turn, or past the newest -> restore the draft + exit.
    private func historyNext() {
        let users = historyUsers
        switch ComposerHistoryRing.forward(index: historyIndex, count: users.count) {
        case .none:
            return
        case .exitRestore:
            exitHistory(restoreDraft: true)
        case .show(let i):
            historyIndex = i
            draft = users[i].text
            rewindBeforeIndex = canEditWithRewind ? userIndex(of: users[i]) : nil
        }
    }

    // Escape: leave the ring, restoring the draft you were typing.
    private func historyCancel() {
        guard historyIndex != nil else { return }
        exitHistory(restoreDraft: true)
    }

    private func exitHistory(restoreDraft: Bool) {
        historyIndex = nil
        if restoreDraft { draft = historyStash }
        historyStash = ""
        rewindBeforeIndex = nil
    }

    private func submit() {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard ComposerSubmissionPolicy.canSubmit(
            trimmedText: text,
            imageCount: chat.pendingImages.count,
            tierRoutingPending: chat.tierRoutingPending
        ) else { return }
        if let preview = heldBurstPreview {
            guard chat.consumeHeldBurst(preview) else {
                heldBurstPreview = nil
                heldBurstOriginalDraft = ""
                chat.notice = "The held queue changed while you edited. Your draft is kept; review it before sending."
                return
            }
            heldBurstPreview = nil
            heldBurstOriginalDraft = ""
            heldBurstOriginalRewind = nil
            heldBurstSuppressedFingerprint = ""
        }
        let roadmapRef = CommandemWeek.workRef(in: text)
        let summon = CommanderSummon.parse(text, agentName: AgentIdentityPrefs.name)
        let route = MentionRoute.parse(text, knownAgents: MentionRoute.agents)
        if let agent = route.agent, summon == nil {
            // Mentioned turns are independent of rewind and deferred settings.
            // Keep attachments/draft on rejection rather than silently dropping them.
            guard chat.pendingImages.isEmpty else {
                chat.notice = "Send attachments in a regular agent turn; your draft is kept."
                return
            }
            guard chat.sendMention(text, task: route.remainder, agent: agent) else { return }
            draft = ""
            historyIndex = nil
            historyStash = ""
            rewindBeforeIndex = nil
            draftSaveTask?.cancel()
            ChatDraftPrefs.setDraft("", for: chat.registryPreferenceKey.isEmpty
                                    ? project : chat.registryPreferenceKey)
            nudgeTask?.cancel()
            modelNudge = nil
            nudgeDismissedDraft = ""
            clearPromptQualityReview()
            return
        }
        guard chat.pendingImages.isEmpty || chat.supportsAction("images", agent: chatAgent) else {
            chat.notice = "This agent cannot receive images. Remove the attachments or switch agents; your draft is kept."
            return
        }
        // Sending consumes the composer -> leave the history ring. Keep any
        // armed rewind: a recalled-then-edited turn SHOULD branch on send (the
        // rewind paths below own clearing rewindBeforeIndex).
        historyIndex = nil
        historyStash = ""
        // Send while busy delivers to the RUNNING AGENT (write-through -- runs
        // as the next turn), which is the safe default: a follow-up instruction
        // reaches the task. The "quick answer" aside is the explicit "Quick
        // answer" button only (the magic "? " prefix was removed -- undiscover-
        // able, and it silently diverted real follow-ups away from the task).
        if let n = rewindBeforeIndex {
            rewindBeforeIndex = nil
            editAndRewind(text: text, beforeUserIndex: n, roadmapRef: roadmapRef)
            chat.pendingImages.removeAll()
        } else if chat.pendingModelSwitch && !chat.busy {
            // A deferred model/effort switch is pending: restart the proxy on
            // the new settings (resuming this session) and deliver the message
            // once ready. pendingImages ride along -- the ready-drain attaches
            // them to the resend -- so they are NOT cleared here.
            chat.pendingResend = text
            chat.pendingResendRoadmapRef = roadmapRef
            restartOnCurrentSettings()
        } else if chatAgent == "claude", let task = CommanderSummon.parse(text, agentName: AgentIdentityPrefs.name) {
            // Addressed to the super-agent by name ("@Commander ..." or spoken
            // "Commander, ..."): the bubble stays as typed, the wire delegates to
            // the orchestrator subagent (claude's documented delegation).
            chat.send(text, images: chat.pendingImages,
                      wire: CommanderSummon.delegationPrompt(task: task, agentName: AgentIdentityPrefs.name),
                      roadmapRef: roadmapRef)
            chat.pendingImages.removeAll()
        } else {
            chat.send(text, images: chat.pendingImages, roadmapRef: roadmapRef)
            chat.pendingImages.removeAll()
        }
        draft = ""
        // Clear the persisted draft synchronously: a crash/quit right
        // after sending must not resurrect the just-sent text.
        draftSaveTask?.cancel()
        ChatDraftPrefs.setDraft("", for: chat.registryPreferenceKey.isEmpty
                                ? project : chat.registryPreferenceKey)
        // Drop any pending/live nudge for the sent text (the onChange to an
        // empty draft also clears it; this makes it immediate).
        nudgeTask?.cancel()
        modelNudge = nil
        nudgeDismissedDraft = ""
        clearPromptQualityReview()
    }

    // askOnSide sends the current draft as a "quick answer" -- a one-shot
    // agent answers it alongside the running turn (phase 30) without the task
    // seeing it -- and clears the composer. Fired only by the "Quick Answer"
    // button. No-op on an empty draft.
    private func askOnSide() {
        guard !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        guard chat.supportsAction("quick_answer", agent: chatAgent) else {
            chat.notice = Self.quickAnswerHelp(supported: false,
                                               provider: ChatAgentPrefs.label(chatAgent))
            return
        }
        chat.askSidecar(draft)
        draft = ""
        draftSaveTask?.cancel()
        ChatDraftPrefs.setDraft("", for: chat.registryPreferenceKey.isEmpty
                                ? project : chat.registryPreferenceKey)
        clearPromptQualityReview()
    }
}
