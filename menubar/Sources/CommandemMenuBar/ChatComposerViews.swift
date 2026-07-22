import SwiftUI

// ChatPaneView: the composer half -- the input box, chip/reply bars, the
// command (/) menu, usage ring, mode/session controls, and the send/stop
// button. Split verbatim from CommandemChatPane.swift; pure code motion.
extension ChatPaneView {
    // projectWorkingDir backs @-file completion in the composer (its git
    // ls-files listing). Derived from the live project list.
    private var projectWorkingDir: String {
        model.projects.first(where: { $0.name == project })?.workingDir ?? ""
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
            rewindBar
            ComposerField(text: $draft, placeholder: "Message \(project)…",
                          isEnabled: chat.pendingConfirm == nil,
                          slashCommands: chat.slashCommands,
                          workingDir: projectWorkingDir,
                          onSend: submit,
                          onRecall: recallLastUserMessage,
                          focusKey: project) // auto-focus on project switch (VS Code-style)
                // No flex frame here: ComposerField now sizes itself
                // deterministically (sizeThatFits, clamped 24...120). Wrapping
                // it in .frame(minHeight:maxHeight:) re-adds the flex-frame
                // negotiation that stormed (see ComposerField.sizeThatFits).
                .padding(.horizontal, 10)
                .padding(.top, Space.sm)
                .padding(.bottom, Space.xs)

            Divider().opacity(0.6)

            HStack(spacing: 6) {
                attachButton
                commandMenu
                usageRing
                Spacer(minLength: 8)
                // The text-size (zoom) control lives with the bottom-bar
                // controls (where utility buttons belong), left of mode/
                // session; Send stays in the actual bottom-right corner.
                appearanceMenu
                composerControls
                sidecarButton
                composerActionButton(canSend: canSend)
            }
            .padding(.horizontal, Space.sm)
            .padding(.vertical, 6)
        }
        .background(
            RoundedRectangle(cornerRadius: Radius.lg)
                .fill(Color(nsColor: .textBackgroundColor))
                .overlay(
                    RoundedRectangle(cornerRadius: Radius.lg)
                        .strokeBorder(.secondary.opacity(0.25))
                )
        )
        .padding(Space.sm)
    }

    // rewindBar sits atop the composer. In edit-rewind mode it shows which
    // message will be branched, with a Cancel. Otherwise, when the last turn
    // is a finished assistant reply, it surfaces the two inline actions Cursor
    // users expect -- Regenerate, and a hint that Up edits your last message --
    // so they aren't buried in the right-click menu.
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
        } else if !chat.busy, let ex = lastUserExchange(),
                  chat.lastVisibleRole == "assistant" {
            HStack(spacing: 10) {
                Button {
                    editAndRewind(text: ex.text, beforeUserIndex: ex.index)
                } label: {
                    Label("Regenerate", systemImage: "arrow.clockwise")
                }
                .buttonStyle(.borderless)
                Text("↑ to edit your last message")
                    .foregroundStyle(.secondary)
                Spacer(minLength: 4)
            }
            .font(.caption)
            .padding(.horizontal, Space.md)
            .padding(.vertical, Space.xs)
        }
    }

    // "Quick answer" (phase 30): a small secondary action shown ONLY while a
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
                Label("Quick answer", systemImage: "bolt.horizontal")
                    .font(ChatAppearancePrefs.chromeFont(11, weight: .medium))
                    .labelStyle(.titleAndIcon)
                    .padding(.horizontal, Space.sm).frame(height: 26)
                    .contentShape(Rectangle())
            }
            .buttonStyle(HoverFillButtonStyle())
            .foregroundStyle(hasDraft ? Color.accentColor : Color.secondary)
            .disabled(!hasDraft || !chat.connected)
            .accessibilityLabel("Quick answer alongside the running task")
            .help("Answer this now, alongside the running task, with a separate "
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
                .font(ChatAppearancePrefs.chromeFont(15, weight: .medium))
                .frame(width: 26, height: 26)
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

    // The / command menu: chat actions on top, then project commands that
    // dispatch the commandem CLI verbs we already support (open/run/stop/
    // ack/snooze) against this project. Real actions, no dead buttons.
    private var commandMenu: some View {
        Menu {
            Section("Chat") {
                Button { attachImage() } label: { Label("Attach image…", systemImage: "paperclip") }
                Button { pick = .fresh } label: { Label("New conversation", systemImage: "square.and.pencil") }
                // claude's /compact: condense the running conversation to free
                // context. Sends the slash command on the live session (same as
                // typing /compact); only when connected + idle.
                Button { chat.send("/compact") } label: {
                    Label("Compact conversation", systemImage: "arrow.down.right.and.arrow.up.left")
                }
                .disabled(!chat.connected || chat.busy)
                // Branch the current conversation into a new session, leaving
                // the original intact (claude --fork-session). Explore a
                // different direction without losing where you were.
                Button { forkConversation() } label: {
                    Label("Fork conversation", systemImage: "arrow.triangle.branch")
                }
                .disabled((chat.sessionID ?? "").isEmpty || chat.busy)
                // Save the whole transcript to Markdown (client-side -- the
                // messages are already in memory).
                Button { exportConversation() } label: {
                    Label("Export conversation…", systemImage: "square.and.arrow.up")
                }
                .disabled(!chat.hasMessages)
                // Disconnect the claude proxy for this project. Niche -- the
                // session also tears down on window/app close -- so it lives
                // here rather than crowding the header. NOT the same as Stop
                // (which interrupts the current reply but keeps chatting); this
                // ends the session entirely.
                Button(role: .destructive) { chat.stop() } label: {
                    Label("End session", systemImage: "xmark.circle")
                }
                .disabled(!chat.connected)
            }
            // The live slash commands claude advertises (built-in + this
            // project's custom .claude/commands), in a submenu so the list
            // doesn't crowd the menu. Sends the command as a turn.
            if !chat.slashCommands.isEmpty {
                Menu("Slash commands") {
                    ForEach(chat.slashCommands.sorted(), id: \.self) { cmd in
                        Button("/\(cmd)") { chat.send("/\(cmd)") }
                            .disabled(!chat.connected || chat.busy)
                    }
                }
            }
            Section("Agent") {
                Picker("Agent", selection: $chatAgent) {
                    ForEach(ChatAgentPrefs.all, id: \.self) { Text(ChatAgentPrefs.label($0)).tag($0) }
                }
            }
            // Model / effort are claude-only (a claude model id is invalid for
            // codex/gemini, which use their own default), so hide them when a
            // non-claude agent is selected.
            if chatAgent == "claude" {
                Section("Model") {
                    Picker("Model", selection: $chatModel) {
                        ForEach(models, id: \.self) { Text(ChatModelPrefs.label($0)).tag($0) }
                    }
                    Picker("Effort", selection: $chatEffort) {
                        ForEach(efforts, id: \.self) { Text($0).tag($0) }
                    }
                }
            }
            Section("When flagged") {
                Toggle("Switch model when flagged", isOn: $switchOnFlag)
                Picker("Fallback model", selection: $flagFallbackModel) {
                    // "default" excluded: a flagged turn already ran on the
                    // session's model, so falling back to "default" is a no-op.
                    ForEach(models.filter { $0 != "default" }, id: \.self) {
                        Text(ChatModelPrefs.label($0)).tag($0)
                    }
                }
            }
            Section("Project commands") {
                Button { CommandemDispatch.openCode(commandemPath: model.commandemPath, project: project) } label: {
                    Label("Open in VS Code", systemImage: "chevron.left.forwardslash.chevron.right")
                }
                Button { CommandemDispatch.openTerminal(commandemPath: model.commandemPath, project: project) } label: {
                    Label("Open in Terminal", systemImage: "terminal")
                }
                Button { CommandemDispatch.runJob(commandemPath: model.commandemPath, project: project) } label: {
                    Label("Run", systemImage: "play")
                }
                Button { CommandemDispatch.stopJob(commandemPath: model.commandemPath, project: project) } label: {
                    Label("Stop", systemImage: "stop")
                }
                Button { CommandemDispatch.ack(commandemPath: model.commandemPath, project: project) } label: {
                    Label("Ack (mute attention)", systemImage: "bell.slash")
                }
                Button { CommandemDispatch.snooze(commandemPath: model.commandemPath, project: project, duration: "24h") } label: {
                    Label("Snooze 24h", systemImage: "moon.zzz")
                }
            }
        } label: {
            // Match the + attach button's glyph + 26x26 hit area.
            //
            // DO NOT restyle this back to `.menuStyle(.button)` +
            // `.buttonStyle(HoverFillButtonStyle())` to chase hover-fill parity
            // with "+". That combination pegs the main thread at 99% CPU: a
            // custom ButtonStyle on a `.button`-styled Menu makes SwiftUI rebuild
            // the ENTIRE menu item list every layout pass, and because every item
            // here is a Label(systemImage:), each rebuild re-resolves every
            // symbol's localized accessibility description (AXSwiftUIDescription-
            // ForSymbolName -> CoreFoundation string-table lookups) -- a render
            // storm that froze the app (root-caused from a `sample` of the hang;
            // the top frames were AppKitPopUpAdaptor -> PlatformItemList.Item.-
            // update, bottoming out in the symbol AX lookups). `.menuStyle(-
            // .borderlessButton)` is the known-good style that never storms.
            // Consistency with the adjacent "+" is kept by leveling "+" DOWN to
            // `.buttonStyle(.plain)` (see attachButton) so both are plain
            // glyphs -- NOT by making this Menu masquerade as a filled button,
            // which is the pattern that stormed.
            Text("/")
                .font(ChatAppearancePrefs.chromeFont(15, weight: .medium))
                .frame(width: 26, height: 26)
                .contentShape(Rectangle())
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .foregroundStyle(.secondary)
        .help("Commands: chat actions + project commands (commandem CLI)")
        .accessibilityLabel("Command menu")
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

    private var usageRing: some View {
        let frac = min(max(ringPct / 100.0, 0), 1)
        return ZStack {
            Circle().stroke(Color.secondary.opacity(0.22), lineWidth: 2.5)
            Circle()
                .trim(from: 0, to: max(frac, 0.001))
                .stroke(usageColor, style: StrokeStyle(lineWidth: 2.5, lineCap: .round))
                .rotationEffect(.degrees(-90))
        }
        .frame(width: 15, height: 15)
        .opacity(usage?.real == nil && usage?.window == nil && chat.rateLimit == nil ? 0.35 : 1)
        .help(usageHelp)
        .accessibilityLabel("Claude usage \(Int(ringPct)) percent")
    }

    private var usageColor: Color {
        switch chat.rateLimit?.severity {
        case .blocked?: return .red
        case .overage?: return .orange
        case .warning?: return .yellow
        case .silent?, .none: break
        }
        if usage?.window?.overage == true { return .orange }
        let pct = ringPct
        if pct >= 85 { return .orange }
        if pct >= 60 { return .yellow }
        return .green
    }

    private var usageHelp: String {
        // Lead by disambiguating from claude's VS Code ring (which is the
        // conversation-context/compact meter). This ring is subscription quota.
        var parts: [String] = ["Subscription quota; NOT the conversation context (that's the token meter, top-right)."]
        if let r = usage?.real {
            if let f = r.fiveHour { parts.append("Claude usage 5h: \(Int(f.usedPercentage))% (live, from /usage)") }
            if let d = r.sevenDay { parts.append("Claude usage 7d: \(Int(d.usedPercentage))%") }
        } else if let w = usage?.window {
            let pct = w.pctUsed ?? 0
            parts.append("Claude usage ~\(pct)% of the current window "
                         + "(estimate; install `commandem statusline` for the real number)")
        }
        if let rl = chat.rateLimit {
            parts.append("Live limit: \(rl.status)" + (rl.overage ? " (on overage)" : ""))
        }
        return parts.isEmpty ? "Claude usage: no data yet" : parts.joined(separator: "\n")
    }

    // Inline composer controls: just Mode (the Edit-automatically analog)
    // and the session menu. Model + Effort moved into the / command menu's
    // Model section to keep this right cluster from crowding the send button
    // on a narrow window.
    private var composerControls: some View {
        HStack(spacing: 6) {
            ModeMenu(mode: $mode)
                .fixedSize()
            autoContinueToggle
            sessionMenu
        }
        .font(.caption)
        .controlSize(.small)
    }

    // Auto-continue toggle: when ON, the pane keeps the agent going after each
    // turn (bounded) without you sending every message -- the interactive-chat
    // analog of `commandem nudge --watch`. The number is the remaining turn
    // budget; sending a message refills it, and it stops on a question, an
    // approval prompt, or the cap.
    private var autoContinueToggle: some View {
        Button {
            chat.autoContinue.toggle()
        } label: {
            HStack(spacing: 3) {
                Image(systemName: chat.autoContinue ? "infinity.circle.fill" : "infinity")
                if chat.autoContinue { Text("\(chat.autoContinueRemaining)") }
            }
        }
        .buttonStyle(.plain)
        .foregroundStyle(chat.autoContinue ? Color.accentColor : .secondary)
        .fixedSize()
        .help(chat.autoContinue
            ? "Auto-continue ON: the agent keeps going after each turn (\(chat.autoContinueRemaining) left). Sending a message refills it; it stops on a question, an approval, or the cap."
            : "Auto-continue: keep the agent going after each turn without sending every message (bounded by a turn cap).")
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

    private var sessionMenu: some View {
        Menu {
            Button("New conversation") { pick = .fresh }
            if !sessions.isEmpty {
                Divider()
                Section("Resume a session") {
                    ForEach(sessions) { s in
                        Button {
                            pick = .resume(s.id)
                        } label: {
                            Text("\(s.displayTitle)  ·  \(s.lastActivity.prefix(16))  ·  \(s.messages) msgs")
                        }
                    }
                }
            }
        } label: {
            // Icon-only to declutter the composer bar: the resolved session id
            // already shows in the header, so the text label here was
            // redundant. The current pick stays available on hover.
            Label(sessionLabel, systemImage: "bubble.left.and.bubble.right")
                .labelStyle(.iconOnly)
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
        .help("Session: \(sessionLabel)")
    }

    // The primary composer button: a filled rounded square that sends when
    // idle and morphs into a stop square while a turn is in flight. This is
    // the SOLE stop control while busy (the duplicate header Stop was
    // removed in c543132; the upper bar only shows "End" when connected and
    // idle). The filled square with a knocked-out glyph mirrors claude.
    @ViewBuilder
    private func composerActionButton(canSend: Bool) -> some View {
        if chat.busy {
            Button {
                stopGenerating()
            } label: {
                Image(systemName: "stop.fill")
                    .font(ChatAppearancePrefs.chromeFont(11))
                    .foregroundStyle(Color(nsColor: .textBackgroundColor))
                    .frame(width: 26, height: 26)
                    .background(RoundedRectangle(cornerRadius: Radius.md).fill(Color.primary))
                    .contentShape(RoundedRectangle(cornerRadius: Radius.md))
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Stop generating")
            .help("Stop generating (keeps the session; the current reply is abandoned).")
        } else {
            // A clearly-labeled "Send" button (not a bare icon): always
            // visible, dimmed until there's something to send so the affordance
            // is obvious even on an empty composer.
            let glyph: Color = canSend ? Color.white : Color.secondary
            let fill: AnyShapeStyle = canSend
                ? AnyShapeStyle(Color.accentColor)
                : AnyShapeStyle(Color.secondary.opacity(0.20))
            Button(action: submit) {
                HStack(spacing: Space.xs) {
                    Text("Send").font(ChatAppearancePrefs.chromeFont(12, weight: .semibold))
                    Image(systemName: "arrow.up").font(ChatAppearancePrefs.chromeFont(11, weight: .bold))
                }
                .foregroundStyle(glyph)
                .frame(height: 26)
                .padding(.horizontal, 10)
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

    // recallLastUserMessage loads the most recent user turn into the composer
    // and arms an edit-rewind to before it -- so pressing Up on an empty
    // composer, then editing and sending, branches the session at that turn
    // (the shell/Cursor "up to edit" idiom). No-op while a reply is streaming
    // or if there's a non-empty draft to protect.
    private func recallLastUserMessage() {
        guard !chat.busy, draft.isEmpty else { return }
        guard let last = chat.messages.last(where: { $0.role == "user" && !$0.historical }),
              let n = userIndex(of: last) else { return }
        draft = last.text
        rewindBeforeIndex = n
        model.flash("Editing your last message (↑); edit and send to rewind, or Cancel above")
    }

    private func submit() {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty || !chat.pendingImages.isEmpty else { return }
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
        } else {
            chat.send(text, images: chat.pendingImages)
            chat.pendingImages.removeAll()
        }
        draft = ""
        // Clear the persisted draft synchronously: a crash/quit right
        // after sending must not resurrect the just-sent text.
        draftSaveTask?.cancel()
        ChatDraftPrefs.setDraft("", for: project)
        // Drop any pending/live nudge for the sent text (the onChange to an
        // empty draft also clears it; this makes it immediate).
        nudgeTask?.cancel()
        modelNudge = nil
        nudgeDismissedDraft = ""
    }

    // askOnSide sends the current draft as a "quick answer" -- a one-shot
    // agent answers it alongside the running turn (phase 30) without the task
    // seeing it -- and clears the composer. Fired only by the "Quick answer"
    // button. No-op on an empty draft.
    private func askOnSide() {
        guard !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        chat.askSidecar(draft)
        draft = ""
        draftSaveTask?.cancel()
        ChatDraftPrefs.setDraft("", for: project)
    }
}
