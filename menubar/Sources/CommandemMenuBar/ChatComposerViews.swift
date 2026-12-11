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

    var defaultReplyChips: some View {
        DefaultReplyChips(chat: chat, eligible: rewindBeforeIndex == nil && heldBurstPreview == nil
            && draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty) { text, edit in
            guard draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
            cancelHistoryRecallFetch()
            draft = text
            if edit { composerFocusNonce &+= 1 }
            else { submit() }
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
        model.flash("Prompt review is off for Account \(agentAccount). Re-enable it from the / menu.")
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
            // The Probes notice (Undo / More) sits just above the composer, only while one exists.
            ChatProbeStrip(chat: chat)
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
            accessSwitchConfirmBar
            if let preview = heldBurstPreview {
                ChatHeldBurstPreviewBar(
                    count: preview.count,
                    onCancel: { cancelHeldBurstPreview(keepSeparate: false) },
                    onKeepSeparate: { cancelHeldBurstPreview(keepSeparate: true) })
            }
            // Not "Message <project>" -- a project isn't a person, and the
            // composer takes TASKS as much as questions. "What's next" is the
            // product's own vocabulary (rules.Suggest, the suggestion chips).
            ComposerField(text: Binding(
                              get: { draft },
                              set: { value in
                                  if !value.utf8.elementsEqual(draft.utf8) { cancelHistoryRecallFetch() }
                                  // The text view is the only writer through
                                  // this setter: this is the owner typing.
                                  ComposerDraftProvenance.typed(key: chatNamespace, text: value, previous: draft)
                                  draft = value
                              }), placeholder: AdmiralTab.composerPlaceholder(namespace: chatNamespace, project: project),
                          isEnabled: chat.pendingConfirm == nil,
                          slashCommands: chat.slashCommands,
                          workingDir: projectWorkingDir,
                          // Adapter mentions route one turn; Commander retains its Claude summon.
                          agentMention: AgentIdentityPrefs.name,
                          agentMentions: MentionRoute.agents,
                          mentionProject: project,
                          mentionInsideAdmiral: AdmiralTab.isTab(namespace: chatNamespace),
                          onSend: submit,
                          onManualClear: chat.abandonSuggestionOnManualDraftClear,
                          onFocusChange: { composerFocused = $0 },
                          onRecall: historyPrev,
                          onRecallForward: historyNext,
                          onRecallCancel: historyCancel,
                          isRecalling: isRecallingHistory,
                          // project switch (VS Code-style) OR a composer load
                          // (option chip / copy-to-composer) both change the key.
                          focusKey: "\(project)#\(composerFocusNonce)#\(admiralShortcutFocus)",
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
                          },
                          contextMenuScopeKey: chat.composerRecallBinding,
                          onAttachImage: chat.supportsAction("images", agent: chatAgent) ? attachImage : nil,
                          onPasteAttachments: { pasteAttachments(from: $0) },
                          onOpenQuickActions: { quickActionsOpen = true },
                          onDiscoverRecipes: { model.pendingWindowCommand = "discover" })
                // No flex frame here: ComposerField now sizes itself
                // deterministically (sizeThatFits, clamped 24...120). Wrapping
                // it in .frame(minHeight:maxHeight:) re-adds the flex-frame
                // negotiation that stormed (see ComposerField.sizeThatFits).
                .padding(.horizontal, 12)
                .padding(.top, 10)
                .padding(.bottom, 8)
                // Typing "/" as the FIRST character of an empty draft opens
                // Quick Actions (QuickActionsMenu.swift), the same menu the
                // ⚡ button below opens -- UNLESS the connected agent already
                // advertises its own native slash commands, which
                // ComposerField's existing autocomplete owns (see
                // QuickActionsSlashTrigger's doc comment for why this steps
                // aside rather than risk a double-popup).
                .onChange(of: draft) { old, new in
                    if let expected = historyRecallExpectedDraft, !new.utf8.elementsEqual(expected.utf8) {
                        cancelHistoryRecallFetch()
                    }
                    if QuickActionsSlashTrigger.shouldOpen(
                        old: old, new: new, nativeSlashCommandsAvailable: !chat.slashCommands.isEmpty) {
                        draft = ""
                        quickActionsOpen = true
                    }
                }

            // One quiet canvas: toolbar spacing, rather than a second border,
            // separates the writing surface from its actions.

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
                        #if DEBUG
                        // Keep nested AppStorage in the explicit owned test
                        // suite without disabling the default hosting boundary.
                        .defaultAppStorage(TestPrefsOverride.defaults)
                        #endif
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

    // The direct slash control lives in the top strip; attachment keeps its
    // dedicated + action in the isolated input row. Both use their existing
    // implementations, with this shared builder keeping the command bindings
    // and callbacks identical at the new call site.
    var composerCommandControl: some View {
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
    }

    @ViewBuilder func bottomBar(canSend: Bool) -> some View {
        HStack(spacing: 8) {
            attachButton
            // Quick Actions (QuickActionsMenu.swift): frequent prior
            // messages, saved templates, runnable scripts, and insertable
            // context, all fetched lazily when the popover opens (never on
            // a keystroke). Owner request 2026-10-29.
            QuickActionsButton(project: project, workingDir: projectWorkingDir,
                                commandemPath: model.commandemPath,
                                draft: $draft, composerFocusNonce: $composerFocusNonce,
                                isPresented: $quickActionsOpen,
                                onNotice: { model.flash($0) },
                                agent: chatAgent, profile: agentAccount)
            composerCommandControl
            GeometryReader { geo in
                HStack(spacing: 8) {
                    loadoutHeaderControl(availableWidth: geo.size.width)
                    accessBadgeControl()
                    Spacer(minLength: 0)
                }
                .frame(width: geo.size.width, height: geo.size.height, alignment: .leading)
            }
            .frame(height: cd(ComposerRowIcon.hitBase))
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
        "sessionsIdentity",
        "appearanceMode", "accentName", "themeGeneration", "controlDensityName", "loadoutIdentity",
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
    ///
    /// `promptTokens`/`outputTokens`/`tokensReported` REMOVED (owner report
    /// 2026-10-29, "the chat flashed blank temporarily"; render_storms.log
    /// showed repeated "HOST reassign composerBar[canSend]" /
    /// "[promptTokens,outputTokens]" lines every few seconds while a turn
    /// streamed). They were by-value snapshots of `chat.promptTokens`/
    /// `chat.outputTokens`/`chat.tokenUsageReported` -- live @Observable
    /// properties on `chat`, which this file's own contract comment above
    /// already says "stay live inside the host without re-keying." Including
    /// them anyway meant every `usage`/`result` stream event (i.e. during
    /// any active turn) flipped the key and forced `IsolatedHost` to fully
    /// REASSIGN rootView -- rebuilding the bar's eager AppKit menus/pickers,
    /// the exact storm this boundary exists to prevent (see IsolatedHost.swift's
    /// "why updateNSView does NOT push a fresh rootView every tick"). Dead
    /// weight besides: the composer redesign (d895330ce) moved token display
    /// out of `bottomBar` entirely (into the separately-isolated
    /// ChatHeaderTelemetry leaf / the usage popover) -- nothing in
    /// `bottomBar`'s current body reads any of the three, so there was no
    /// freshness need being served, only the unnecessary remount cost.
    /// `canSend` INVESTIGATED and KEPT (owner report 2026-10-29 continued:
    /// "the chat flashed blank temporarily" was fixed above by removing the
    /// three token fields, but `render_storms.log` still shows
    /// "HOST reassign composerBar[canSend]" 2-3 times per send -- every send
    /// still remounts this host). Unlike the removed token fields, `canSend`
    /// is NOT dead weight: `composerActionButton(canSend:)` (below) reads it
    /// for both `.disabled(!canSend)` and the glyph/fill color, so a stale
    /// cached value would show the Send button in the WRONG enabled state --
    /// exactly the failure this boundary's own contract exists to prevent
    /// ("What a stale rootView WOULD freeze is exactly the by-value
    /// captures", IsolatedHost.swift).
    ///
    /// The reason it cannot simply move inside the host the way the token
    /// reads could: three of `canSend`'s four inputs
    /// (`chat.pendingImages`, `chat.connected`, `chat.canSendWhileDisconnected`,
    /// `chat.pendingConfirm`) ARE live `@Observable` reads on `chat` and could
    /// be inlined into `composerActionButton`'s own body for free. But the
    /// remaining input is `draft.trimmingCharacters(...).isEmpty` --
    /// `draft` is a plain `@State var draft` on `ChatPaneView`
    /// (CommandemChatPane.swift), not an `@Observable` property and not
    /// state declared inside this host's own content. A plain `@State`
    /// captured by value (or via a `Binding` built from it) has no
    /// dependency-tracking mechanism that reaches across an `IsolatedHost`
    /// boundary once mounted -- only a reassignment of `host.rootView` can
    /// deliver a new value, which is exactly what the `canSend` key
    /// component exists to trigger. This file already made the identical
    /// call for the OUTER composer-isolation key one level up (see
    /// `draft` in `composerIsolationKey`'s own doc comment,
    /// CommandemChatPane.swift): keying on draft was kept and the
    /// alternative -- "moving draft ownership into the composer" (i.e. onto
    /// `chat`, so it reads live here too) -- was explicitly deferred as "a
    /// real refactor of this file," not attempted piecemeal. Doing that
    /// refactor just for this inner key, without the soak/live-send
    /// verification such a Send-button behavior change deserves, would risk
    /// trading a measured remount cost for an unverified correctness bug.
    /// So `canSend` STAYS in the key; the per-send remount cost it causes is
    /// real but bounded (this one ~32pt button row's AppKit controls, not
    /// the transcript), and is the accepted price of the Send button never
    /// showing a stale enabled/color state.
    static func makeBottomBarKey(project: String, agent: String, account: String, model: String,
                                 effort: String, mode: String, pick: SessionPick,
                                 sessionLabel: String, canSend: Bool,
                                 switchOnFlag: Bool, flagFallback: String,
                                 models: [String], efforts: [String],
                                 sessionsIdentity: String,
                                 appearanceMode: String,
                                 accentName: String, themeGeneration: Int,
                                 controlDensityName: String, loadoutIdentity: String = "") -> [AnyHashable] {
        [project, agent, account, model, effort, mode, pick, sessionLabel,
         canSend, switchOnFlag, flagFallback, models, efforts,
         sessionsIdentity,
         appearanceMode, accentName, themeGeneration, controlDensityName, loadoutIdentity]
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
            appearanceMode: composerAppearanceMode, accentName: composerAccentName,
            themeGeneration: composerThemeGeneration,
            controlDensityName: ControlDensityPrefs.effective(controlDensityName),
            loadoutIdentity: composerLoadoutIdentity)
    }

    @ViewBuilder
    private var accessSwitchConfirmBar: some View {
        if let pending = chat.pendingAccessSwitch {
            HStack(spacing: Space.sm) {
                Image(systemName: "clock")
                    .foregroundStyle(.secondary)
                Text(pending.promptText)
                    .lineLimit(2)
                Spacer(minLength: 4)
                Button("Cancel") {
                    chat.cancelPendingAccessSwitch()
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
            }
            .font(.caption)
            .padding(.horizontal, Space.md)
            .padding(.vertical, 5)
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("chat.access-switch.confirm")
        }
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
                Text("Editing message \(n). Send to rewind the conversation to this message.")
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
        return "Quick Answer runs a separate one-shot agent with the same model. "
            + "The running task continues and won't see this question. "
            + "To give the running agent a follow-up instruction, use plain Send."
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
                .font(ChatAppearancePrefs.chromeFont(cd(ComposerRowIcon.pointBase), weight: .medium))
                .frame(width: cd(ComposerRowIcon.hitBase), height: cd(ComposerRowIcon.hitBase))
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
        let account = meterAccount
        let profileLabel = account == "default" ? "" : " for \(account)"
        model.flash("Harvesting exact Claude usage\(profileLabel) (a brief background session)…")
        usageFetchTask?.cancel()
        usageFetchTask = Task {
            _ = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            CommandemUsage.arguments(account: account,
                                                                     refresh: true))
            let report = await CommandemUsage.fetch(commandemPath: model.commandemPath,
                                                     account: account, force: true)
            refreshingUsage = false
            guard !Task.isCancelled, chatAgent == "claude", meterAccount == account else { return }
            storeComposerUsage(report, for: account)
            if let f = report?.real?.fiveHour, let d = report?.real?.sevenDay {
                model.flash("Exact usage: 5h \(Int(f.usedPercentage))% · 7d \(Int(d.usedPercentage))%")
            } else {
                model.flash("Usage refreshed without an exact percentage. Is Claude logged in?")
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

    private var claudeQuotaWindows: [ProviderQuotaWindow] {
        ClaudeQuotaPresentation.windows(usage: usage, rateLimit: chat.rateLimit)
    }

    // The click-through breakdown: each window labeled with a bar + % + reset,
    // per-model weekly when present, a staleness note, and the refresh action.
    var usageDetailPopover: some View {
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
                Text("Exact usage captured \(r.ageShort). Work in a terminal or another Claude session is not counted here.")
                    .font(.caption2).foregroundStyle(.orange).fixedSize(horizontal: false, vertical: true)
            } else if usage?.real == nil {
                Text("No exact percentage is cached for this Account yet. Refresh runs one minimal provider turn.")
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
        ClaudeQuotaPresentation.help(usage: usage, rateLimit: chat.rateLimit,
                                     promptTokens: chat.promptTokens, outputTokens: chat.outputTokens,
                                     tokenUsageReported: chat.tokenUsageReported)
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


    private func composerSendButton(canSend: Bool) -> some View {
        ComposerSendCircle(canSend: canSend, size: cd(32), glyphSize: cd(14), action: submit)
    }

    // 2026-11-29 (owner, supersedes the 2026-10-20 reversal below): while a turn
    // runs the composer shows Send beside Stop again, because clicking to send a
    // follow-up was impossible (Return only). Send calls the same `submit` Return
    // uses, so queue/steer behavior is unchanged.
    //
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
        // The busy read lives in ComposerBusyGate's OWN body: this method runs
        // while the isolated bar's content is built, outside the host's graph,
        // so a read here is frozen by value until a key change (it never
        // flipped to Stop after a send; owner report 2026-11-28).
        ComposerBusyGate(chat: chat) {
            // Busy: Stop stays at the trailing end and Send sits just before
            // it, so a follow-up can be sent with a click. Send goes through
            // `submit`, the exact path Return uses mid-turn (queued or steering,
            // whatever that does today).
            HStack(spacing: 6) {
                composerSendButton(canSend: canSend)
                ComposerStopCircle(size: cd(32), glyphSize: cd(13), action: stopGenerating)
                    .help("Stop generating (keeps the session; the current reply is abandoned). Type a follow-up and press Return or click Send to send it as the next turn.")
            }
        } idle: {
            composerSendButton(canSend: canSend)
        }
        // The composer bar is deliberately dense, especially when two project
        // panes share the window. SwiftUI otherwise compresses this trailing
        // cluster before several Menu-backed controls; preserve the primary
        // action's intrinsic size, never let it shrink.
        .fixedSize(horizontal: true, vertical: false)
        .layoutPriority(2)
    }

    // Freeze sender identities while cycling. Live transcript appends cannot
    // shift the selection, and only an explicit Up may extend the older edge.
    var isRecallingHistory: Bool { historyIndex != nil || historyRecallRequest != nil }

    // Recall prepares a draft without sending. A running turn may keep
    // reading inputs; busy transitions still invalidate the bound epoch.
    func historyPrev() {
        // The native editor debounces draft publication for 450ms. Flush its
        // exact namespace before capturing the stash; conflicting mirrors
        // refuse rather than choose one draft or discard uncommitted typing.
        guard ComposerFlushRegistry.flushIfMounted(chatNamespace) else {
            model.flash("History recall paused because the draft could not be safely read.")
            return
        }
        if historySnapshotBinding != chat.composerRecallBinding {
            exitHistory(restoreDraft: false)
        }
        // Key repeat coalesces with the admitted read. Down/Escape, typing
        // and a scope change still cancel; holding Up cannot starve recall.
        if historyRecallRequest != nil { return }
        let entering = historyIndex == nil
        if entering {
            historyStash = draft
            historyEntries = chat.composerRecallEntries()
            historySnapshotBinding = chat.composerRecallBinding
        }
        if let index = historyIndex, index > 0 {
            showHistoryEntry(index - 1, announcing: false)
        } else if entering, !historyEntries.isEmpty {
            showHistoryEntry(historyEntries.count - 1, announcing: true)
        } else if !showCachedEarlierHistoryEntry(announcing: entering) {
            loadEarlierHistoryEntry(announcing: entering)
        }
    }

    func historyNext() {
        if historySnapshotBinding != chat.composerRecallBinding {
            exitHistory(restoreDraft: false)
            return
        }
        let wasLoading = historyRecallRequest != nil
        cancelHistoryRecallFetch()
        if wasLoading, historyIndex == nil {
            exitHistory(restoreDraft: true)
            return
        }
        switch ComposerHistoryRing.forward(index: historyIndex, count: historyEntries.count) {
        case .none: return
        case .exitRestore: exitHistory(restoreDraft: true)
        case .show(let index): showHistoryEntry(index, announcing: false)
        }
    }

    func historyCancel() {
        guard isRecallingHistory else { return }
        exitHistory(restoreDraft: historySnapshotBinding == chat.composerRecallBinding)
    }

    private func showHistoryEntry(_ index: Int, announcing: Bool) {
        guard historyEntries.indices.contains(index) else { return }
        let entry = historyEntries[index]
        historyIndex = index
        draft = entry.text
        // Saved-page positions are not full-session ordinals. The model alone
        // supplies a verified rewind target; nil always means send a new turn.
        // A busy recall prepares input for the normal manual Send/queue path,
        // never an edit-rewind that could interrupt the running turn.
        rewindBeforeIndex = !chat.busy && canEditWithRewind ? entry.rewindBeforeIndex : nil
        if announcing {
            model.flash(rewindBeforeIndex != nil
                ? "History (↑/↓ to cycle, Esc to cancel; edit + send to rewind)"
                : "History (↑/↓ to cycle, Esc to cancel; edit + send as a new message)")
        }
    }

    private func loadEarlierHistoryEntry(announcing: Bool) {
        let token = UUID()
        let binding = chat.composerRecallBinding
        let expectedDraft = draft
        let namespace = chatNamespace
        let frozen = historyEntries
        let selectedID = historyIndex.flatMap {
            frozen.indices.contains($0) ? frozen[$0].id : nil
        }
        historyRecallRequest = token
        historyRecallExpectedDraft = expectedDraft
        historyRecallTask = Task { @MainActor in
            _ = await chat.loadOlderComposerRecall()
            // Refuse a retired scope before touching any native editor. The
            // second flush closes the 450ms unpublished-typing window before
            // the final draft fence. A same-byte flush leaves this token live.
            guard !Task.isCancelled, historyRecallRequest == token else { return }
            guard chat.composerRecallBinding == binding, chatNamespace == namespace else {
                exitHistory(restoreDraft: false)
                return
            }
            guard ComposerFlushRegistry.flushIfMounted(namespace) else {
                cancelHistoryRecallFetch()
                model.flash("History recall paused because the draft could not be safely read.")
                return
            }
            guard !Task.isCancelled, historyRecallRequest == token,
                  historySnapshotBinding == binding,
                  chat.composerRecallBinding == binding,
                  draft.utf8.elementsEqual(expectedDraft.utf8),
                  historyIndex.flatMap({
                      historyEntries.indices.contains($0) ? historyEntries[$0].id : nil
                  }) == selectedID else {
                if historyRecallRequest == token {
                    cancelHistoryRecallFetch()
                    if chat.composerRecallBinding != binding {
                        exitHistory(restoreDraft: false)
                    }
                }
                return
            }
            historyRecallRequest = nil
            historyRecallExpectedDraft = nil
            historyRecallTask = nil
            // A previous completion may have cached this page while native
            // draft edits correctly refused its publication. Cache adoption is
            // independent of whether this particular read added another page.
            if !showCachedEarlierHistoryEntry(announcing: announcing) {
                if let status = chat.composerRecallStatus { model.flash(status) }
                if historyIndex == nil { exitHistory(restoreDraft: false) }
            }
        }
    }

    private func showCachedEarlierHistoryEntry(announcing: Bool) -> Bool {
        let frozen = historyEntries
        let refreshed = chat.composerRecallEntries()
        let older: [ComposerRecallHistory.Entry]
        if let first = frozen.first {
            guard let boundary = refreshed.firstIndex(where: { $0.id == first.id }) else {
                model.flash("Earlier-message lookup changed. Press ↑ to try again.")
                return false
            }
            let existingIDs = Set(frozen.map(\.id))
            older = refreshed[..<boundary].filter { !existingIDs.contains($0.id) }
        } else {
            older = refreshed
        }
        guard !older.isEmpty else { return false }
        historyEntries = older + frozen
        showHistoryEntry(older.count - 1, announcing: announcing)
        return true
    }

    func cancelHistoryRecallFetch() {
        historyRecallRequest = nil
        historyRecallExpectedDraft = nil
        historyRecallTask?.cancel()
        historyRecallTask = nil
    }

    func exitHistory(restoreDraft: Bool) {
        cancelHistoryRecallFetch()
        historyIndex = nil
        historyEntries = []
        historySnapshotBinding = ""
        if restoreDraft { draft = historyStash }
        historyStash = ""
        rewindBeforeIndex = nil
    }

    private func recordSentDecision(_ text: String) {
        DecisionCapture.shared.sent(text: text, pane: chatNamespace, project: project,
                                    sessionID: chat.sessionID, privacy: privacyMode.rawValue,
                                    commandemPath: model.commandemPath)
    }

    private func submit() {
        cancelHistoryRecallFetch()
        let typedDraft = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        let text = AdmiralTab.addressed(typedDraft, namespace: chatNamespace)
        guard ComposerSubmissionPolicy.canSubmit(
            trimmedText: text,
            imageCount: chat.pendingImages.count,
            tierRoutingPending: chat.tierRoutingPending
        ) else { return }
        // Context for the BLANK-transcript detector's "did a send just
        // happen" field (RenderWatch.swift). A discrete user action, not a
        // hot per-frame path -- one Date() + lock, same cost class as
        // RenderWatch.mark. Slightly over-inclusive (a few early-return
        // branches below this guard still count as "a send happened"); that
        // is fine for a diagnostic context field that gates nothing.
        RenderWatch.noteSend()
        // Owner-typed, or something else put text in the composer (a teed
        // draft, a restore, a snippet, a quote, voice): decided from the draft
        // as it stands, before any branch below clears it.
        let authorship = ComposerDraftProvenance.authorship(key: chatNamespace, draft: draft)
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
        // "@admiral ..." typed in a project chat goes to the one Admiral chat
        // (the toolbar panel), tagged with this project as context.
        if chat.pendingImages.isEmpty,
           let handoff = AdmiralTab.handoff(text, fromProject: project, namespace: chatNamespace) {
            let original = draft
            draft = ""
            draftSaveTask?.cancel()
            ChatDraftPrefs.setDraft("", for: chat.registryPreferenceKey.isEmpty
                                    ? project : chat.registryPreferenceKey)
            clearPromptQualityReview()
            Task { @MainActor in
                if case .failed(let why) = await AdmiralWakeWiring.sendHandoff(handoff) {
                    chat.notice = "\(AdmiralBranding.name) did not take the message (\(why)). Your draft is back."
                    draft = original
                } else {
                    chat.notice = "Sent to \(AdmiralBranding.name). Open its panel to read the reply."
                }
            }
            return
        }
        // "@admiral ..." typed in the Admiral's own chat is not handed off: it sends
        // below as an ordinary message, with no notice (owner decision 2026-12-01).
        // "@pathem-claude ..." names a live chat in ANOTHER project: relay it
        // through the named announce path (bounded) instead of this chat.
        if chat.pendingImages.isEmpty,
           let relay = CrossProjectMention.parse(
               text, entries: MentionDirectory.shared.crossProjectEntries(
                   currentProject: project, insideAdmiral: AdmiralTab.isTab(namespace: chatNamespace))) {
            let original = draft
            draft = ""
            draftSaveTask?.cancel()
            ChatDraftPrefs.setDraft("", for: chat.registryPreferenceKey.isEmpty
                                    ? project : chat.registryPreferenceKey)
            clearPromptQualityReview()
            chat.notice = "Sending to @\(relay.entry.handle) (\(relay.entry.detail))..."
            let path = model.commandemPath
            Task { @MainActor in
                let r = await CrossProjectMention.send(entry: relay.entry, message: relay.message, commandemPath: path)
                chat.notice = r.notice
                if !r.ok { draft = original }
            }
            return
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
            guard chat.sendMention(text, task: route.remainder, agent: agent, authorship: authorship) else { return }
            recordSentDecision(typedDraft)
            ComposerDraftProvenance.cleared(key: chatNamespace)
            leaveSavedHistoryForOwnSend()
            draft = ""
            exitHistory(restoreDraft: false)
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
        // Only after submission/attachment admission, before actual normal
        // send dispatch. Incoming output never navigates a saved-history view.
        leaveSavedHistoryForOwnSend()
        // Sending consumes the composer -> leave the history ring. Keep any
        // armed rewind: a recalled-then-edited turn SHOULD branch on send (the
        // rewind paths below own clearing rewindBeforeIndex).
        historyIndex = nil
        historyStash = ""
        historyEntries = []
        historySnapshotBinding = ""
        // Send while busy delivers to the RUNNING AGENT (write-through -- runs
        // as the next turn), which is the safe default: a follow-up instruction
        // reaches the task. The "quick answer" aside is the explicit "Quick
        // answer" button only (the magic "? " prefix was removed -- undiscover-
        // able, and it silently diverted real follow-ups away from the task).
        if let n = rewindBeforeIndex {
            rewindBeforeIndex = nil
            editAndRewind(text: text, beforeUserIndex: n, roadmapRef: roadmapRef, authorship: authorship)
            chat.pendingImages.removeAll()
        } else if chat.pendingModelSwitch && !chat.busy {
            // A deferred model/effort switch is pending: restart the proxy on
            // the new settings (resuming this session) and deliver the message
            // once ready. pendingImages ride along -- the ready-drain attaches
            // them to the resend -- so they are NOT cleared here.
            chat.pendingResend = UltracodeKeyword.outgoing(text, agent: chatAgent, enabled: chat.ultracode)
            chat.pendingResendAuthorship = authorship
            chat.pendingResendRoadmapRef = roadmapRef
            restartOnCurrentSettings()
        } else if chatAgent == "claude", CommanderSummon.parse(text, agentName: AgentIdentityPrefs.name) != nil {
            // Addressed to the super-agent by name ("@Commander ..." or spoken
            // "Commander, ..."): the bubble stays as typed, the wire delegates to
            // the orchestrator subagent (claude's documented delegation).
            chat.sendOwnerMessage(text, images: chat.pendingImages,
                      wire: CommanderSummon.outgoing(typed: text, agentName: AgentIdentityPrefs.name,
                                                     inAdmiralTab: AdmiralTab.isTab(namespace: chatNamespace)),
                      roadmapRef: roadmapRef, authorship: authorship)
            chat.pendingImages.removeAll()
        } else {
            chat.sendOwnerMessage(UltracodeKeyword.outgoing(text, agent: chatAgent, enabled: chat.ultracode),
                                  images: chat.pendingImages, roadmapRef: roadmapRef, authorship: authorship)
            chat.pendingImages.removeAll()
        }
        // The send was accepted above: now (not at the tap, and not on an
        // early-returned submit) a staged option pick becomes a decision row.
        recordSentDecision(typedDraft)
        draft = ""
        ComposerDraftProvenance.cleared(key: chatNamespace)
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
        leaveSavedHistoryForOwnSend()
        chat.askSidecar(draft)
        draft = ""
        draftSaveTask?.cancel()
        ChatDraftPrefs.setDraft("", for: chat.registryPreferenceKey.isEmpty
                                ? project : chat.registryPreferenceKey)
        clearPromptQualityReview()
    }
}


/// Observe only idle state. The fixed shortcuts never request generated replies.
private struct DefaultReplyChips: View {
    let chat: CommandemChat
    let eligible: Bool
    let pick: (String, Bool) -> Void

    private let titles = ["Continue", "Status check", "What's next?", "Stop and summarize"]

    private var visible: Bool {
        eligible && chat.connected && !chat.busy && !chat.loading
            && chat.pendingConfirm == nil && chat.pendingPlan == nil
            && chat.pendingDemotion == nil && chat.pendingImages.isEmpty && chat.quotaHold == nil
    }

    var body: some View {
        if visible {
            ChipScrollRow {
                ForEach(titles, id: \.self) { text in
                    Button {
                        guard visible else { return }
                        pick(text, NSEvent.modifierFlags.contains(.option))
                    } label: {
                        Text(text).font(.caption).lineLimit(1)
                            .padding(.horizontal, 9).padding(.vertical, 4)
                            .background(.quaternary, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .help("Send. Option-click to edit first.")
                }
            }
            .padding(.horizontal, Space.md)
            .padding(.bottom, 3)
        }
    }
}

/// Picks Stop or Send from `chat.busy` inside its own body, so the read is a
/// subscription of the view that is actually mounted (inside the composer
/// bar's isolation host) rather than a value captured when the bar's content
/// was built.
private struct ComposerBusyGate<Busy: View, Idle: View>: View {
    let chat: CommandemChat
    @ViewBuilder let busy: () -> Busy
    @ViewBuilder let idle: () -> Idle

    var body: some View {
        if chat.busy { busy() } else { idle() }
    }
}

/// The round Send button. Shared by the idle and busy composer so a snapshot
/// renders the production glyph.
struct ComposerSendCircle: View {
    let canSend: Bool
    let size: CGFloat
    let glyphSize: CGFloat
    let action: () -> Void

    var body: some View {
        let glyph: Color = canSend ? Color.white : Color.secondary
        let fill: AnyShapeStyle = canSend
            ? AnyShapeStyle(Color.accentColor)
            : AnyShapeStyle(Color.secondary.opacity(0.20))
        Button(action: action) {
            Image(systemName: "arrow.up")
                .font(ChatAppearancePrefs.chromeFont(glyphSize, weight: .bold))
                .foregroundStyle(glyph)
                .frame(width: size, height: size)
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

/// The round Stop button shown while a turn runs.
struct ComposerStopCircle: View {
    let size: CGFloat
    let glyphSize: CGFloat
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: "stop.fill")
                .font(ChatAppearancePrefs.chromeFont(glyphSize))
                .foregroundStyle(Color(nsColor: .textBackgroundColor))
                .frame(width: size, height: size)
                .background(Circle().fill(Color.primary))
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Stop generating")
    }
}
