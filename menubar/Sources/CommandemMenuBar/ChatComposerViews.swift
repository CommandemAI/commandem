import SwiftUI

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
        // The cheaper-model nudge takes over the single chip row when it's
        // showing, so we never stack two competing rows (point 4): a live
        // nudge > smart-replies > draft-aware suggestions.
        if modelNudgeEnabled, let nudge = modelNudge, rewindBeforeIndex == nil {
            ChatModelNudgeChip(suggestion: nudge,
                               onUse: { applyNudge(nudge) },
                               onDismiss: dismissNudge)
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
        .help("Generate quick tap-to-send replies to the agent's last message (on-device model, ~1-2s).")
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
            let r = await CommandemExec.capture(commandemPath: path,
                                              ["complexity", "--json", "--", trimmed])
            if Task.isCancelled { return }
            guard r.ok, let data = r.output.data(using: .utf8),
                  let est = try? JSONDecoder().decode(ComplexityEstimate.self, from: data)
            else { return }
            // The draft may have moved on (or been dismissed) while we awaited
            // the subprocess; only publish against the still-live draft, and
            // decide against the CURRENT model/effort (the user may have just
            // changed it), so we never nudge stale.
            let live = draft.trimmingCharacters(in: .whitespacesAndNewlines)
            guard live == trimmed, live != nudgeDismissedDraft else { return }
            modelNudge = ChatModelNudge.decide(estimate: est,
                                               currentModel: chatModel,
                                               currentEffort: chatEffort)
        }
    }

    // applyNudge switches this project's model and/or effort to the cheaper
    // suggestion, then clears the nudge. The new selection is no longer heavier
    // than the hint, so it won't re-fire. The nudge only shows on a FRESH
    // conversation, so the switch applies to the session about to start -- no
    // restart, no replay (a mid-session change would go through the lazy
    // queueModelSwitch path instead).
    func applyNudge(_ nudge: ChatModelNudge.Suggestion) {
        if let m = nudge.model { chatModel = m }
        if let e = nudge.effort { chatEffort = e }
        nudgeTask?.cancel()
        modelNudge = nil
        model.flash(nudge.appliedNotice)
    }

    // dismissNudge hides the nudge for the CURRENT draft; it re-appears only if
    // the draft changes materially (its trimmed text differs).
    func dismissNudge() {
        nudgeDismissedDraft = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        nudgeTask?.cancel()
        modelNudge = nil
    }

    private var showReplyBar: Bool {
        rewindBeforeIndex == nil
            && !chat.smartReplies.isEmpty
            && draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    // Smart-reply chips: tap loads the reply into the composer (editable before
    // sending, the safe default for steering real work) and clears the row.
    private var replyBar: some View {
        ChatReplyBar(replies: chat.smartReplies,
                     onPick: { picked in
                         draft = picked
                         chat.clearSmartReplies()
                     })
    }

    // Draft-aware suggestion chips: adapt to what you're typing (the draft
    // becomes the retrieval query) and step aside during a rewind edit.
    private var suggestionBar: some View {
        ChatSuggestionBar(project: project, commandemPath: model.commandemPath,
                          draft: draft, active: rewindBeforeIndex == nil,
                          onPick: { picked in draft = picked },
                          onNotice: { model.flash($0) })
    }

    var composerBox: some View {
        let canSend = !((draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                         && chat.pendingImages.isEmpty) || !chat.connected
                        || chat.pendingConfirm != nil)
        return VStack(spacing: 0) {
            ChatProviderPicker(agent: $chatAgent, model: $chatModel,
                               commandemPath: model.commandemPath, effort: $chatEffort)
            rewindBar
            // Not "Message <project>" -- a project isn't a person, and the
            // composer takes TASKS as much as questions. "What's next" is the
            // product's own vocabulary (rules.Suggest, the suggestion chips).
            ComposerField(text: $draft, placeholder: "What's next for \(project)?",
                          isEnabled: chat.pendingConfirm == nil,
                          slashCommands: chat.slashCommands,
                          workingDir: projectWorkingDir,
                          // "@Commander" typeahead in the native @-completion:
                          // armed only where submit actually routes a summon
                          // (the chatAgent == "claude" branch below).
                          agentMention: chatAgent == "claude" ? AgentIdentityPrefs.name : "",
                          onSend: submit,
                          onRecall: historyPrev,
                          onRecallForward: historyNext,
                          onRecallCancel: historyCancel,
                          isRecalling: isRecallingHistory,
                          // project switch (VS Code-style) OR a composer load
                          // (option chip / copy-to-composer) both change the key.
                          focusKey: "\(project)#\(composerFocusNonce)")
                // No flex frame here: ComposerField now sizes itself
                // deterministically (sizeThatFits, clamped 24...120). Wrapping
                // it in .frame(minHeight:maxHeight:) re-adds the flex-frame
                // negotiation that stormed (see ComposerField.sizeThatFits).
                .padding(.horizontal, 10)
                .padding(.top, Space.sm)
                .padding(.bottom, Space.xs)

            Divider().opacity(0.6)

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
        .background(
            RoundedRectangle(cornerRadius: Radius.lg)
                // The composer is the chat pane's largest persistent inset.
                // Reading the palette directly also works across the nested
                // IsolatedHost boundaries, whose SwiftUI environment does not
                // inherit the window root's theme modifiers.
                .fill(Surface.inset.color ?? Color(nsColor: .textBackgroundColor))
                .overlay(
                    RoundedRectangle(cornerRadius: Radius.lg)
                        .strokeBorder(.secondary.opacity(0.25))
                )
        )
        .padding(Space.sm)
    }

    // The composer's bottom bar, extracted whole so it can render behind the
    // isolation boundary above (or inline, pref off) without duplication.
    @ViewBuilder func bottomBar(canSend: Bool) -> some View {
        HStack(spacing: 6) {
            attachButton
            SharedPermissionsButton(commandemPath: model.commandemPath)
            ComposerCommandMenu(project: project, chat: chat,
                                state: ComposerChatState(chat), model: model,
                                chatAgent: $chatAgent, chatModel: $chatModel,
                                chatEffort: $chatEffort, switchOnFlag: $switchOnFlag,
                                flagFallbackModel: $flagFallbackModel, pick: $pick,
                                models: models, efforts: efforts,
                                attachImage: attachImage,
                                forkConversation: forkConversation,
                                exportConversation: exportConversation, mode: $mode, sessions: sessions)
                .equatable()
            if chatAgent == "claude" {
                usageIndicator
            } else if chatAgent == "codex" {
                CodexQuotaIndicator(commandemPath: model.commandemPath,
                                    inputTokens: chat.promptTokens, outputTokens: chat.outputTokens,
                                    tokensReported: chat.tokenUsageReported)
            } else {
                Text("\(ChatAgentPrefs.label(chatAgent)): \(chat.promptTokens) in · \(chat.outputTokens) out")
                    .font(.caption2).foregroundStyle(.secondary)
                    .help("Tokens reported for the latest turn. Subscription quota is not available from this chat connection.")
            }
            Spacer(minLength: 8)
            // The text-size (zoom) control lives with the bottom-bar
            // controls (where utility buttons belong), left of mode/
            // session; Send stays in the actual bottom-right corner.
            appearanceMenu
            ComposerControlsCluster(chat: chat, model: model, mode: $mode, pick: $pick,
                                    sessions: sessions.filter { ($0.provider ?? "claude") == chatAgent }, sessionLabel: sessionLabel, chatAgent: chatAgent)
                .equatable()
            sidecarButton
            // Mic sits HERE, not in the left utility cluster (owner:
            // "i don't like the positioning of the mic button"). Dictation
            // produces the draft you are about to send, so it belongs
            // beside the send action rather than next to attach/commands.
            VoiceInputButton(draft: $draft)
            composerActionButton(canSend: canSend)
        }
        .padding(.horizontal, Space.sm)
        .padding(.vertical, 6)
    }

    /// Names for the boundary key's components, index-matched -- the doctrine:
    /// an index-matched instrument asserts its count against the thing it
    /// names (ComposerBarKeyTests pins key.count == names.count and that each
    /// component actually moves the key).
    static let bottomBarKeyNames: [String] = [
        "project", "agent", "model", "effort", "mode", "pick", "sessionLabel",
        "canSend", "switchOnFlag", "flagFallback", "models", "efforts",
        "sessionsIdentity", "promptTokens", "outputTokens", "tokensReported",
        "appearanceMode", "accentName", "themeGeneration",
    ]

    /// Every BY-VALUE capture the bar's content reads from the outer view --
    /// a stale one would freeze on screen (the IsolatedHost contract), so
    /// each is a key component. chat/model are observable REFERENCES and stay
    /// live inside the host without re-keying. Pure builder, unit-testable.
    static func makeBottomBarKey(project: String, agent: String, model: String,
                                 effort: String, mode: String, pick: SessionPick,
                                 sessionLabel: String, canSend: Bool,
                                 switchOnFlag: Bool, flagFallback: String,
                                 models: [String], efforts: [String],
                                 sessionsIdentity: String,
                                 promptTokens: Int, outputTokens: Int,
                                 tokensReported: Bool, appearanceMode: String,
                                 accentName: String, themeGeneration: Int) -> [AnyHashable] {
        [project, agent, model, effort, mode, pick, sessionLabel,
         canSend, switchOnFlag, flagFallback, models, efforts,
         sessionsIdentity, promptTokens, outputTokens, tokensReported,
         appearanceMode, accentName, themeGeneration]
    }

    private func bottomBarKey(canSend: Bool) -> [AnyHashable] {
        // The sessions identity mirrors ComposerControlsCluster's own menu
        // identity (membership/order/titles -- never lastActivity/messages,
        // which tick during streaming and would defeat the boundary).
        let ident = sessions.map { "\($0.id)|\($0.provider ?? "")|\($0.title ?? "")" }
            .joined(separator: "\u{1F}")
        return Self.makeBottomBarKey(
            project: project, agent: chatAgent, model: chatModel,
            effort: chatEffort, mode: mode, pick: pick,
            sessionLabel: sessionLabel, canSend: canSend,
            switchOnFlag: switchOnFlag, flagFallback: flagFallbackModel,
            models: models, efforts: efforts, sessionsIdentity: ident,
            promptTokens: chat.promptTokens, outputTokens: chat.outputTokens,
            tokensReported: chat.tokenUsageReported,
            appearanceMode: composerAppearanceMode, accentName: composerAccentName,
            themeGeneration: composerThemeGeneration)
    }

    // rewindBar sits atop the composer. In edit-rewind mode it shows which
    // message will be branched, with a Cancel. Otherwise, when the last turn
    // is a finished assistant reply, it shows a hint that Up edits your last
    // message. It also carried a Regenerate button until 2026-09-06; see the
    // note at the branch itself for why that was removed.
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
        } else if !chat.busy, chat.lastVisibleRole == "assistant" {
            // Regenerate REMOVED (owner, 2026-09-06: "what is the point of that
            // stupid feature? i've never used it"). It fails the power-user test
            // -- plain claude re-rolls a turn, so it was a pure convenience
            // import from mass-market chat UX, where conversations are short and
            // throwaway. Here a session runs for weeks (28k lines), so
            // re-rolling the last turn is almost never wanted, and the control
            // sat one position from Copy: a mis-click forked a month-long
            // session into a near-empty branch that rendered blank, which read
            // as total data loss. The rewind ENGINE stays -- Edit still uses
            // editAndRewind, deliberately, because that one is chosen.
            HStack(spacing: 10) {
                Text("↑ to edit your last message")
                    .foregroundStyle(.secondary)
                Spacer(minLength: 4)
            }
            .font(.caption)
            .padding(.horizontal, Space.md)
            .padding(.vertical, Space.xs)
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
            .foregroundStyle(hasDraft ? Color.accentColor : Color.secondary)
            .disabled(!hasDraft || !chat.connected)
            .accessibilityLabel("Quick Answer alongside the running task")
            .help("Quick Answer \u{2014} answer this now, alongside the running task, with a separate "
                  + "one-shot agent (same model). It does NOT interrupt the task and "
                  + "the task will NOT see this message -- use plain Send to give the "
                  + "running agent a follow-up instruction.")
        }
    }

    // The + attach button (clipboard image, else file picker; drag/paste
    // also work). Extracted so composerBox stays under the type-checker's
    // complexity budget.
    private var attachButton: some View {
        Button {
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
        .accessibilityLabel("Attach image")
        .help("Attach an image; clipboard image if there is one, else pick a file. You can also drag image files onto the chat or paste (⌘V).")
    }


    // Color-coded subscription-usage ring. The FILL is commandem's
    // observed-activity estimate (the only source of a smooth percentage --
    // claude's real /usage numbers are not exposed to the CLI), while the
    // COLOR escalates off the AUTHORITATIVE rate_limit_event the claude
    // stream delivers (chat.rateLimit), so a real warning/overage turns the
    // ring amber/red even when the estimate lags. The tooltip is explicit
    // about which number is an estimate.
    // The 5-hour usage % the ring shows: the REAL number from
    // `commandem statusline` (Claude's own /usage) when present, else
    // commandem's activity-derived estimate.
    private var ringPct: Double {
        if let real = usage?.real?.fiveHour?.usedPercentage { return real }
        return Double(usage?.window?.pctUsed ?? 0)
    }
    private var ringIsReal: Bool { usage?.real?.fiveHour != nil }

    // Harvest the EXACT usage % on demand: `usage --refresh` runs one brief
    // interactive claude turn (in a probe session) so its statusLine reports
    // rate_limits -- the only way to get exact % (statusLine is terminal-only).
    // Costs a tiny Haiku turn; that's why it's an explicit action, not
    // automatic. On completion we re-fetch (force) to show the fresh numbers.
    func refreshExactUsage() {
        guard !refreshingUsage else { return }
        refreshingUsage = true
        model.flash("Harvesting exact Claude usage (a brief background session)…")
        usageFetchTask?.cancel()
        usageFetchTask = Task {
            _ = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["usage", "--refresh", "--json"])
            let report = await CommandemUsage.fetch(commandemPath: model.commandemPath, force: true)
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
    private var usageIndicator: some View {
        Button { showUsageDetail.toggle() } label: {
            HStack(spacing: 6) {
                usageChip("5h", exact: usage?.real?.fiveHour?.usedPercentage, win: lightWindow("five_hour"))
                usageChip("7d", exact: usage?.real?.sevenDay?.usedPercentage, win: lightWindow("seven_day"))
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
        usage?.windows?.first { $0.type == type }
    }

    // A window's status color (green/yellow/orange/red), secondary when stale.
    private func windowColor(_ w: CommandemUsage.LightWindow?) -> Color {
        guard let w, !w.stale else { return .secondary }
        if w.status == "rejected" { return .red }
        if w.overage { return .orange }
        if w.status == "allowed_warning" { return .yellow }
        return .green
    }

    // One window's compact chip: tag + exact % (if harvested) else a status dot.
    private func usageChip(_ tag: String, exact: Double?, win: CommandemUsage.LightWindow?) -> some View {
        let color = windowColor(win)
        return HStack(spacing: 3) {
            Text(tag).font(.system(size: 9, weight: .semibold)).foregroundStyle(.secondary)
            if let p = exact {
                Text("\(Int(p.rounded()))%")
                    .font(.system(size: 10, weight: .semibold)).monospacedDigit()
                    .foregroundStyle(color)
            } else {
                Circle().fill(color).frame(width: 6, height: 6)
            }
        }
    }

    // The click-through breakdown: each window labeled with a bar + % + reset,
    // per-model weekly when present, a staleness note, and the refresh action.
    private var usageDetailPopover: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Claude subscription quota").font(.headline)
            Text("Not the conversation context (that's the token meter, top-right).")
                .font(.caption2).foregroundStyle(.secondary)
            Divider()
            usageWindowRow("Session (5h)", exact: usage?.real?.fiveHour?.usedPercentage, win: lightWindow("five_hour"))
            usageWindowRow("Weekly (7d)", exact: usage?.real?.sevenDay?.usedPercentage, win: lightWindow("seven_day"))
            if let o = usage?.real?.sevenDayOpus?.usedPercentage {
                Text("Weekly by model: Opus \(Int(o.rounded()))% · Sonnet \(Int((usage?.real?.sevenDaySonnet?.usedPercentage ?? 0).rounded()))%")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            if let r = usage?.real, r.isStale {
                Text("Exact % captured \(r.ageShort) — may be stale; run a chat/terminal to refresh.")
                    .font(.caption2).foregroundStyle(.orange).fixedSize(horizontal: false, vertical: true)
            } else if usage?.real == nil {
                Text("Exact % needs an interactive terminal (statusLine). Showing live status only.")
                    .font(.caption2).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }
            Divider()
            Button(refreshingUsage ? "Harvesting exact %…" : "Refresh exact %") { refreshExactUsage() }
                .disabled(refreshingUsage)
        }
        .padding(14)
        .frame(width: 300)
    }

    private func usageWindowRow(_ label: String, exact: Double?, win: CommandemUsage.LightWindow?) -> some View {
        let color = windowColor(win)
        return VStack(alignment: .leading, spacing: 3) {
            HStack {
                Text(label).font(.subheadline.weight(.semibold))
                Spacer()
                if let p = exact {
                    Text("\(Int(p.rounded()))%").font(.subheadline.weight(.semibold)).monospacedDigit().foregroundStyle(color)
                } else if let w = win {
                    Text(usageStatusWords(w.status)).font(.caption).foregroundStyle(color)
                }
            }
            if let p = exact {
                GeometryReader { g in
                    ZStack(alignment: .leading) {
                        Capsule().fill(Color.secondary.opacity(0.2))
                        Capsule().fill(color).frame(width: g.size.width * min(max(p / 100, 0), 1))
                    }
                }.frame(height: 5)
            }
            if let w = win {
                let r = usageResetPhrase(w.resetsAt, stale: w.stale)
                if !r.isEmpty { Text(r).font(.caption2).foregroundStyle(.secondary) }
            }
        }
    }

    private var usageColor: Color {
        switch chat.rateLimit?.severity {
        case .blocked?: return .red
        case .overage?: return .orange
        case .warning?: return .yellow
        case .silent?, .none: break
        }
        // Escalate off the LIVE windows too, so the weekly (7d) limit colours
        // the ring even when the 5h estimate looks calm (a stale window can't).
        if let ws = usage?.windows {
            if ws.contains(where: { $0.status == "rejected" && !$0.stale }) { return .red }
            if ws.contains(where: { $0.overage && !$0.stale }) { return .orange }
            if ws.contains(where: { $0.status == "allowed_warning" && !$0.stale }) { return .yellow }
        }
        if usage?.window?.overage == true { return .orange }
        let pct = ringPct
        if pct >= 85 { return .orange }
        if pct >= 60 { return .yellow }
        return .green
    }

    private func usageWindowLabel(_ type: String) -> String {
        switch type {
        case "five_hour": return "Session (5h)"
        case "seven_day": return "Weekly (7d)"
        default: return type
        }
    }

    private func usageStatusWords(_ s: String) -> String {
        switch s {
        case "allowed", "": return "OK"
        case "allowed_warning": return "approaching limit"
        case "rejected": return "limit reached"
        default: return s
        }
    }

    // "resets in 2h13m" / "resets in 45m" / "stale" -- the live reset countdown.
    private func usageResetPhrase(_ iso: String, stale: Bool) -> String {
        if stale { return "stale (run a chat to refresh)" }
        guard let d = ISO8601DateFormatter().date(from: iso) else { return "" }
        let secs = d.timeIntervalSinceNow
        if secs <= 0 { return "resetting" }
        let h = Int(secs) / 3600, m = (Int(secs) % 3600) / 60
        return h > 0 ? "resets in \(h)h\(String(format: "%02d", m))m" : "resets in \(m)m"
    }

    private func usageWindowLine(_ w: CommandemUsage.LightWindow) -> String {
        // A STALE window rolled since the last event, so its stored status is a
        // PRE-RESET reading -- showing "approaching limit" post-reset read as
        // near-the-limit when there was headroom (owner: "we're not close to the
        // weekly limit"). Say it reset instead of repeating a dead status.
        if w.stale {
            return "\(usageWindowLabel(w.type)): reset since last check (run a chat to refresh)"
        }
        var s = "\(usageWindowLabel(w.type)): \(usageStatusWords(w.status))"
        if w.overage { s += " (overage)" }
        let r = usageResetPhrase(w.resetsAt, stale: w.stale)
        if !r.isEmpty { s += " · \(r)" }
        return s
    }

    private var usageHelp: String {
        // Lead by disambiguating from claude's VS Code ring (which is the
        // conversation-context/compact meter). This ring is subscription quota.
        var parts: [String] = ["Subscription quota; NOT the conversation context (that's the token meter, top-right)."]
        // The live traffic light for BOTH windows (headless-available signal).
        if let ws = usage?.windows, !ws.isEmpty {
            for w in ws { parts.append(usageWindowLine(w)) }
        }
        // Exact percentages when a terminal + `commandem statusline` provide them.
        if let r = usage?.real {
            let asOf = r.isStale && !r.ageShort.isEmpty ? " (as of \(r.ageShort))" : ""
            let live = r.isStale ? "" : " (live, from /usage)"
            if let f = r.fiveHour { parts.append("Exact 5h: \(Int(f.usedPercentage))%\(live)\(asOf)") }
            if let d = r.sevenDay { parts.append("Exact 7d: \(Int(d.usedPercentage))%\(asOf)") }
            if r.isStale {
                parts.append("⚠︎ usage is \(r.ageShort) old and may be wrong — real % only "
                             + "refreshes when claude renders its statusLine in a terminal "
                             + "(the app's chat is headless). Open claude in a terminal to refresh.")
            }
        } else if usage?.windows?.isEmpty ?? true, let w = usage?.window {
            let pct = w.pctUsed ?? 0
            parts.append("~\(pct)% of the current window "
                         + "(estimate; install `commandem statusline` for exact %)")
        } else if usage?.real == nil {
            parts.append("Exact % needs an interactive terminal + `commandem statusline`.")
        }
        if let rl = chat.rateLimit {
            parts.append("Live limit: \(rl.status)" + (rl.overage ? " (on overage)" : ""))
        }
        return parts.isEmpty ? "Claude usage: no data yet" : parts.joined(separator: "\n")
    }



    // Upper-bar text-size (zoom) control: shows the current size, scroll
    // over it to step, click to pick. Bound to the same per-app @AppStorage
    // the Settings sheet uses, so the two stay in lockstep. (Font DESIGN
    // stays in Settings -- the composer control is just the zoom the user
    // reaches for.)
    private var appearanceMenu: some View {
        ZoomControl(sizeName: $fontSizeName, sizes: ChatAppearancePrefs.fontSizes)
            .fixedSize()
            .accessibilityLabel("Chat text size")
    }


    // The primary composer button: a filled rounded square that sends when
    // idle and morphs into a stop square while a turn is in flight. This is
    // the SOLE stop control while busy (the duplicate header Stop was
    // removed in c543132; the upper bar only shows "End" when connected and
    // idle). The filled square with a knocked-out glyph mirrors claude.
    // Send is ALWAYS present, to the RIGHT of Stop (owner request
    // 2026-07-29). They used to swap, so mid-turn the composer offered no
    // send affordance at all -- even though claude queues a mid-turn
    // message as the next turn, which is exactly the "type your follow-up
    // while it works" flow. Stop now appears only while busy, and Send
    // sits beside it permanently.
    @ViewBuilder
    private func composerActionButton(canSend: Bool) -> some View {
        HStack(spacing: 6) {
            if chat.busy { stopButton }
            sendButton(canSend: canSend)
        }
    }

    @ViewBuilder
    private var stopButton: some View {
        Group {
            Button {
                stopGenerating()
            } label: {
                Image(systemName: "stop.fill")
                    .font(ChatAppearancePrefs.chromeFont(cd(13)))
                    .foregroundStyle(Color(nsColor: .textBackgroundColor))
                    .frame(width: cd(30), height: cd(30))
                    .background(RoundedRectangle(cornerRadius: Radius.md).fill(Color.primary))
                    .contentShape(RoundedRectangle(cornerRadius: Radius.md))
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Stop generating")
            .help("Stop generating (keeps the session; the current reply is abandoned).")
        }
    }

    @ViewBuilder
    private func sendButton(canSend: Bool) -> some View {
        Group {
            // A clearly-labeled "Send" button (not a bare icon): always
            // visible, dimmed until there's something to send so the affordance
            // is obvious even on an empty composer.
            let glyph: Color = canSend ? Color.white : Color.secondary
            let fill: AnyShapeStyle = canSend
                ? AnyShapeStyle(Color.accentColor)
                : AnyShapeStyle(Color.secondary.opacity(0.20))
            Button(action: submit) {
                HStack(spacing: Space.xs) {
                    Text("Send").font(ChatAppearancePrefs.chromeFont(cd(14), weight: .semibold))
                    Image(systemName: "arrow.up").font(ChatAppearancePrefs.chromeFont(cd(13), weight: .bold))
                }
                .foregroundStyle(glyph)
                .frame(height: cd(30))
                .padding(.horizontal, cd(12))
                .background(RoundedRectangle(cornerRadius: Radius.md).fill(fill))
                .contentShape(RoundedRectangle(cornerRadius: Radius.md))
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Send message")
            .help("⏎ send · ⇧⏎ newline")
            .keyboardShortcut(.return, modifiers: .command)
            .disabled(!canSend)
        }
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
            rewindBeforeIndex = userIndex(of: users[i]) // nil for an unresolved historical turn
            if entering {
                model.flash("History (↑/↓ to cycle, Esc to cancel; edit + send to rewind)")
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
            rewindBeforeIndex = userIndex(of: users[i])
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
        guard !text.isEmpty || !chat.pendingImages.isEmpty else { return }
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
            editAndRewind(text: text, beforeUserIndex: n)
            chat.pendingImages.removeAll()
        } else if chat.pendingModelSwitch {
            // A deferred model/effort switch is pending: restart the proxy on
            // the new settings (resuming this session) and deliver the message
            // once ready. pendingImages ride along -- the ready-drain attaches
            // them to the resend -- so they are NOT cleared here.
            chat.pendingResend = text
            restartOnCurrentSettings()
        } else if chatAgent == "claude", let task = CommanderSummon.parse(text, agentName: AgentIdentityPrefs.name) {
            // Addressed to the super-agent by name ("@Commander ..." or spoken
            // "Commander, ..."): the bubble stays as typed, the wire delegates to
            // the orchestrator subagent (claude's documented delegation).
            chat.send(text, images: chat.pendingImages,
                      wire: CommanderSummon.delegationPrompt(task: task, agentName: AgentIdentityPrefs.name))
            chat.pendingImages.removeAll()
        } else {
            chat.send(text, images: chat.pendingImages)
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
    }

    // askOnSide sends the current draft as a "quick answer" -- a one-shot
    // agent answers it alongside the running turn (phase 30) without the task
    // seeing it -- and clears the composer. Fired only by the "Quick Answer"
    // button. No-op on an empty draft.
    private func askOnSide() {
        guard !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        chat.askSidecar(draft)
        draft = ""
        draftSaveTask?.cancel()
        ChatDraftPrefs.setDraft("", for: chat.registryPreferenceKey.isEmpty
                                ? project : chat.registryPreferenceKey)
    }
}
