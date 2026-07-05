import AppKit
import SwiftUI
import UniformTypeIdentifiers

// ChatPaneView core: stored state, conversation identity (chatKey /
// effectiveResume), and the body. The transcript rows live in
// ChatTranscriptViews.swift, the composer + its controls in
// ChatComposerViews.swift, session/turn + attachment actions in
// ChatActions.swift, and the pref stores in ChatPrefs.swift -- a pure
// file split of the former single-file PolarisChatPane.

struct ChatPaneView: View {
    let project: String
    @ObservedObject var model: PolarisModel
    // chat is owned by ProjectDetailView (persists across tab
    // switches); the view is recreated on every tab toggle but the
    // session + transcript are not.
    @ObservedObject var chat: PolarisChat
    @Binding var mode: String
    @Binding var chatModel: String
    @Binding var chatEffort: String
    @Binding var pick: SessionPick

    // Global chat-appearance prefs (Settings). @AppStorage so the
    // bubbles re-render the instant a pref changes.
    @AppStorage(ChatAppearancePrefs.colorKey) var bubbleColorName = "Blue"
    @AppStorage(ChatAppearancePrefs.designKey) var fontDesignName = "System"
    @AppStorage(ChatAppearancePrefs.sizeKey) var fontSizeName = "100"
    @AppStorage(ChatAppearancePrefs.speedKey) private var animationSpeed = "Normal"
    // Flagged-message handling (global, like claude's "switch models when a
    // message is flagged"): when on, a turn the safety system declines
    // auto-retries on the fallback model; when off, the flag banner offers
    // a one-click retry. The fallback defaults to opus (most capable).
    @AppStorage("polaris.switchModelOnFlag") var switchOnFlag = false
    @AppStorage("polaris.flagFallbackModel") var flagFallbackModel = "opus"

    @State var draft = ""
    @State var draftSaveTask: Task<Void, Never>?
    // Set when the user picks "Edit & rewind to here" on a message: the
    // 1-based user-message index to rewind the session to BEFORE on the next
    // send. Cleared after that send (or a fresh compose).
    @State var rewindBeforeIndex: Int?
    // Find-in-chat state: the visible find bar, the query, the current
    // match index, and the message id to scroll to (watched inside the
    // ScrollViewReader so navigation re-centers the match).
    @State var showFind = false
    @State var findQuery = ""
    @State var findIndex = 0
    @State var findScrollTarget: UUID?
    // Tracks the project this view's @State was loaded for. With the
    // freeze fix, ChatPaneView persists across project switches (no
    // more `.id(p.name)`) instead of being torn down. So per-project
    // @State (draft text, showAllHistory toggle, expanded tool rows)
    // has to be migrated by hand when `project` changes. This anchor
    // is the OLD project — captured here so we can flush its unsent
    // draft synchronously before swapping in the new project's state.
    @State private var loadedProject: String = ""
    // pendingImages now lives on `chat` (the per-project model that
    // outlives this view) so an async drop/paste completion can't be
    // lost on a tab switch. Accessed as chat.pendingImages below.
    @State var sessions: [PolarisSessions.SessionInfo] = []
    // GLOBAL Claude usage (polaris usage --json sums across all registered
    // projects -- it takes no project arg) backing the color-coded quota
    // ring in the composer bar. The ring shows global quota because that is
    // the only smooth percentage obtainable; refreshed opportunistically on
    // project switch and whenever a rate-limit event arrives mid/post-turn.
    @State var usage: PolarisUsage.Report?
    // In-flight handle for the rate-limit-driven usage refresh, so a new
    // fetch cancels the previous one (no last-writer-wins on stale data).
    @State private var usageFetchTask: Task<Void, Never>?
    // Which tool rows are expanded (by message id) - collapsed by
    // default so big tool output never floods the transcript.
    @State var expandedTools: Set<UUID> = []
    // Throttle streaming scroll-to-bottom: chat.streaming/thinking publish
    // at the 120Hz render throttle, and an unconditional scrollTo on each
    // forced up to ~120 layout passes/sec on the main actor -- the
    // dominant render cost of a streaming turn. Cap to ~10Hz; turn
    // boundaries (messages.count / final message) still scroll immediately.
    @State private var lastStreamScrollAt = Date.distantPast
    // showAllHistory clamps the rendered historical buffer to the
    // last historyVisibleCap by default; user can click the banner
    // to expand. Resets per project visit -- "show all" is a
    // deliberate per-conversation action, not a global preference.
    @State var showAllHistory = false
    private let historyVisibleCap = 30
    // displayedMessages is the slice we actually paint. Live messages
    // ALWAYS render in full; only the historical PREFIX is clamped.
    // SwiftUI lays out everything in the ForEach (the LazyVStack's
    // scrollTo-to-last forces top-to-bottom), so cutting the count
    // is what wins the perf -- not lazy realization.
    private var hiddenHistoryCount: Int {
        if showAllHistory { return 0 }
        let histCount = chat.messages.prefix(while: { $0.historical }).count
        return max(0, histCount - historyVisibleCap)
    }
    var displayedMessages: [PolarisChat.ChatMessage] {
        if hiddenHistoryCount == 0 { return chat.messages }
        return Array(chat.messages.dropFirst(hiddenHistoryCount))
    }

    let models = ChatModelPrefs.all
    let efforts = ChatEffortPrefs.all

    private var effectiveResume: String? {
        switch pick {
        case .fresh: return nil
        case .resume(let id): return id
        case .auto:
            // "@latest": the proxy resolves the project's newest
            // session cheaply (file mtime, no parse) so chat starts
            // immediately - instead of blocking here on a full
            // session-list scan just to learn the recent id.
            return "@latest"
        }
    }

    var sessionLabel: String {
        switch pick {
        case .auto: return "Most recent"
        case .fresh: return "New conversation"
        case .resume(let id): return "Session " + id.prefix(8)
        }
    }

    // Identity of the conversation this pane drives. Must be
    // REPRODUCIBLE across re-binds so the start task reattaches to
    // the registry's live chat instead of restarting it: every
    // component is either constant (project), persisted per-project
    // (mode/model/effort), or a stable default (pick=.auto ->
    // "@latest"). Used to be hashed with a `seeded` bool to suppress
    // the pre-seeding transient default; now mode/model/effort/pick
    // arrive pre-seeded from ProjectViewState (registry-init reads
    // from prefs), so the gate is gone.
    private var chatKey: String {
        "\(project)|\(effectiveResume ?? "")|\(mode)|\(chatModel)|\(chatEffort)"
    }

    var body: some View {
        let _ = RenderWatch.tick("ChatPaneView")
        VStack(spacing: 0) {
            HStack(spacing: Space.sm) {
                // Upper bar (claude-chat style): the conversation title on
                // the left, then status + appearance/actions on the right.
                // Mode/Model/Effort/session live in the composer bar now.
                Image(systemName: "bubble.left.and.bubble.right")
                    .font(.caption).foregroundStyle(.secondary)
                Text(project)
                    .font(.callout.weight(.semibold))
                    .lineLimit(1).truncationMode(.tail)
                Text(sessionLabel)
                    .font(.caption).foregroundStyle(.secondary)
                    .lineLimit(1).truncationMode(.tail)
                Spacer()
                if chat.contextWindow > 0 {
                    let pct = Int((Double(chat.promptTokens) / Double(chat.contextWindow) * 100).rounded())
                    Text("\(fmtTokens(chat.promptTokens))/\(fmtTokens(chat.contextWindow)) · \(pct)%")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(pct >= 80 ? .orange : .secondary)
                        .help("Context: \(chat.promptTokens) of \(chat.contextWindow) tokens used. Last turn ↑\(chat.promptTokens) in, ↓\(chat.outputTokens) out.\nCondense it via the / menu → Compact conversation (or send /compact).")
                }
                if chat.costUSD > 0 {
                    Text(String(format: "$%.4f", chat.costUSD))
                        .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                }
                Button {
                    showFind.toggle()
                    if !showFind { findQuery = "" }
                } label: {
                    Image(systemName: "magnifyingglass")
                }
                // ⌘F toggles find; only registered while the chat pane is on
                // screen, so it doesn't clash with the source editor's own find.
                .keyboardShortcut("f", modifiers: .command)
                .help("Find in conversation (⌘F)")
                // "End session" moved off the header into the / menu (Chat
                // section): it's a niche teardown (the session also tears down
                // on window/app close) and was crowding the header. Stop-while-
                // busy still lives on the composer's send/stop square.
                // The live resolved Claude session id (authoritative for
                // --resume), selectable/copyable. sessionLabel reflects the
                // *pick* (e.g. "Most recent"), not the actual running id, so
                // without this the default @latest case showed no real id.
                if let sid = chat.sessionID, !sid.isEmpty {
                    Text(sid.prefix(8))
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .help("Claude session \(sid)")
                }
                Circle()
                    .fill(chat.connected ? Color.green : Color.secondary)
                    .frame(width: 8, height: 8)
                    .accessibilityLabel(chat.connected ? "Chat connected" : "Chat disconnected")
            }
            .padding(Space.sm)

            if let flagged = chat.flaggedTurn {
                flaggedBanner(flagged)
            }

            if let err = chat.lastError {
                HStack(spacing: Space.sm) {
                    Text(err).font(.caption).foregroundStyle(.red)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .accessibilityLabel("Chat error: \(err)")
                    Button("Reconnect") { reconnectChat() }
                        .font(.caption)
                        .help("Restart the chat session, resuming the latest conversation")
                }
                .padding(.horizontal, Space.sm)
            } else if let n = chat.notice {
                Text(n).font(.caption).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Space.sm)
                    .accessibilityLabel("Notice: \(n)")
            }

            // Live headroom from claude's own rate_limit_event. Only
            // shown when actionable; the normal "allowed, no overage"
            // state is silent (see RateLimit.Severity for why
            // allowed_warning is NOT "rate limited").
            if let rl = chat.rateLimit, rl.severity != .silent {
                let window = humanRateWindow(rl.type)
                let resetStr: String = rl.resetsAt.map {
                    " · resets \(formatRateReset($0))"
                } ?? ""
                let (icon, label, color): (String, String, Color) = {
                    switch rl.severity {
                    case .blocked:
                        return ("exclamationmark.triangle.fill", "rate limited\(resetStr)", .red)
                    case .warning:
                        return ("exclamationmark.circle", "approaching \(window)\(resetStr)", .orange)
                    default: // .overage
                        return ("bolt.fill", "on overage · \(window)\(resetStr)", .orange)
                    }
                }()
                HStack(spacing: 6) {
                    Image(systemName: icon)
                        .accessibilityHidden(true)
                    Text(label)
                }
                .font(.caption)
                .foregroundStyle(color)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, Space.sm)
                .accessibilityElement(children: .combine)
                .accessibilityLabel(label)
            }

            if let proj = model.projects.first(where: { $0.name == project }),
               proj.vscodeOpen == true {
                HStack(spacing: 6) {
                    Image(systemName: "chevron.left.forwardslash.chevron.right")
                        .accessibilityHidden(true)
                    Text("Open in VS Code. A Claude session there may edit the same files.")
                    Spacer()
                    Button("View sessions") {
                        pick = .auto
                    }
                    .font(.caption)
                }
                .font(.caption)
                .foregroundStyle(.secondary)
                .padding(.horizontal, Space.sm).padding(.vertical, Space.xs)
                .background(Color.blue.opacity(0.08))
                .accessibilityElement(children: .combine)
                .accessibilityLabel("Project is open in VS Code. A Claude session there may edit the same files.")
            }

            if showFind { findBar }

            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 10) {
                        // Earlier-history expander: rendering 150
                        // historical messages on initial load was the
                        // user's "still laggy for certain projects"
                        // complaint. Clamp to last N visible by
                        // default; the rest are one click away. claude
                        // still has full server-side context.
                        if hiddenHistoryCount > 0 {
                            Button {
                                showAllHistory = true
                            } label: {
                                Label("Show \(hiddenHistoryCount) earlier message\(hiddenHistoryCount == 1 ? "" : "s")",
                                      systemImage: "arrow.up")
                                    .font(.caption)
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, 6)
                            }
                            .buttonStyle(.borderless)
                            .foregroundStyle(.secondary)
                        }
                        ForEach(Array(displayedMessages.enumerated()), id: \.element.id) { idx, m in
                            if m.role == "tool" {
                                toolRow(m).id(m.id)
                            } else {
                                bubble(role: m.role, text: m.text,
                                       historical: m.historical,
                                       timestamp: m.timestamp,
                                       queued: m.queued, message: m).id(m.id)
                            }
                            if m.historical,
                               idx + 1 < displayedMessages.count,
                               !displayedMessages[idx + 1].historical {
                                Label("resumed session - earlier messages above",
                                      systemImage: "arrow.uturn.backward")
                                    .font(.caption2)
                                    .foregroundStyle(.secondary)
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, Space.xs)
                                    .accessibilityLabel("Resumed session. Earlier messages are above.")
                            }
                        }
                        if !chat.thinking.isEmpty {
                            // Live reasoning - distinct dimmed/italic
                            // block so the user plainly sees the command
                            // IS being processed (not the final answer).
                            VStack(alignment: .leading, spacing: Space.xs) {
                                Label("thinking", systemImage: "brain")
                                    .font(.caption2)
                                    .foregroundStyle(.secondary)
                                Text(chat.thinking)
                                    .font(.caption).italic()
                                    .foregroundStyle(.secondary)
                                    .textSelection(.enabled)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(10)
                            .background(Color.secondary.opacity(0.08))
                            .clipShape(RoundedRectangle(cornerRadius: Radius.lg))
                            .accessibilityElement(children: .combine)
                            .accessibilityLabel("Claude is thinking")
                            .id("thinking")
                        }
                        if !chat.streaming.isEmpty {
                            streamingBubble(text: chat.streaming)
                                .id("streaming")
                        }
                        // The in-list "thinking" indicator was moved
                        // out to the composer area (see below the
                        // ScrollView), where it's always visible.
                    }
                    .padding(Space.md)
                }
                .onChange(of: chat.messages.count) { _ in
                    // History now arrives as ONE batch (PolarisChat
                    // buffers it until "ready"), so this fires once.
                    // Defer the scroll a tick so the LazyVStack has
                    // laid out the new rows - otherwise it lands short
                    // and visibly corrects (the "awkward jump").
                    let id = chat.messages.last?.id
                    Task { @MainActor in proxy.scrollTo(id, anchor: .bottom) }
                }
                .onChange(of: chat.streaming) { _ in
                    throttledScroll(proxy, "streaming")
                }
                .onChange(of: chat.thinking) { _ in
                    throttledScroll(proxy, "thinking")
                }
                .onChange(of: findScrollTarget) { target in
                    if let target { withAnimation(Motion.animation(.default)) { proxy.scrollTo(target, anchor: .center) } }
                }
                .onChange(of: chat.busy) { _ in
                    // Defer a tick: the "thinking" row is added in the
                    // same state mutation, so a synchronous scrollTo
                    // would target a not-yet-realized LazyVStack row and
                    // no-op (same lesson as the messages.count scroll).
                    guard chat.busy else { return }
                    DispatchQueue.main.async {
                        proxy.scrollTo("thinking", anchor: .bottom)
                    }
                }
                .onAppear {
                    // Returning to the Chat tab with a loaded
                    // transcript: jump straight to the newest message
                    // (after layout, so it lands exactly at bottom).
                    let id = chat.messages.last?.id
                    DispatchQueue.main.async {
                        proxy.scrollTo(id, anchor: .bottom)
                    }
                }
                .overlay {
                    // Initial load: spawn + connect + (on resume) replay
                    // the transcript. Covers the otherwise-blank pane
                    // until the proxy's `ready` boundary.
                    if chat.loading && chat.messages.isEmpty
                        && chat.streaming.isEmpty {
                        VStack(spacing: 10) {
                            ProgressView()
                            Text(effectiveResume == nil
                                 ? "Starting Claude…"
                                 : "Loading conversation…")
                                .font(.callout)
                                .foregroundStyle(.secondary)
                        }
                        .accessibilityElement(children: .combine)
                        .accessibilityLabel(effectiveResume == nil
                                            ? "Starting Claude" : "Loading conversation")
                    } else if !chat.loading && chat.messages.isEmpty
                                && chat.streaming.isEmpty && chat.thinking.isEmpty
                                && chat.lastError == nil {
                        // Ready, but no messages yet: invite the first turn so a
                        // fresh session doesn't read as broken/blank.
                        VStack(spacing: Space.sm) {
                            Image(systemName: "bubble.left.and.bubble.right")
                                .font(.largeTitle).foregroundStyle(.tertiary)
                            Text("Start a conversation with \(project)")
                                .font(.callout).foregroundStyle(.secondary)
                            Text("Type below. Use / for commands, or drag an image to attach.")
                                .font(.caption).foregroundStyle(.tertiary)
                        }
                        .accessibilityElement(children: .combine)
                        .accessibilityLabel("Start a conversation with \(project)")
                    }
                }
            }

            Divider()
            if let pc = chat.pendingConfirm {
                // A gated tool is waiting on the user. Deny is the safe
                // choice: Esc denies; Allow is click-only (no Return
                // binding) so a reflexive keypress can't auto-approve.
                // The Go proxy fails closed on its own timeout if the
                // window never answers.
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 6) {
                        Image(systemName: "hand.raised.fill")
                            .foregroundStyle(.orange)
                            .accessibilityHidden(true)
                        Text("Allow \(pc.tool)?")
                            .font(ChatAppearancePrefs.chromeFont(12, weight: .semibold))
                        Spacer()
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityLabel("Permission request: allow \(pc.tool)?")
                    if !pc.preview.isEmpty {
                        Text(pc.preview)
                            .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(pc.diff.isEmpty ? 3 : 1)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    if !pc.diff.isEmpty {
                        DiffPreview(diff: pc.diff)
                            .frame(maxHeight: 150)
                    }
                    HStack {
                        Spacer()
                        Button("Deny") { chat.decide(pc.id, allow: false) }
                            .keyboardShortcut(.cancelAction)
                        Button("Allow") { chat.decide(pc.id, allow: true) }
                    }
                }
                .padding(10)
                .background(Color.orange.opacity(0.08))
                .overlay(RoundedRectangle(cornerRadius: Radius.md)
                    .stroke(Color.orange.opacity(0.4)))
                .padding(.horizontal, Space.sm).padding(.top, 6)
            }
            if let plan = chat.pendingPlan {
                // A plan-mode turn finished (ExitPlanMode). "Approve &
                // proceed" switches the chat to acceptEdits and prefills
                // the composer with the plan inline, so the next turn has
                // both write permission AND the plan (robust regardless of
                // whether the restart resumes the plan session). You still
                // press Return to send, keeping the final call yours.
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 6) {
                        Image(systemName: "checklist")
                            .foregroundStyle(.blue)
                            .accessibilityHidden(true)
                        Text("Plan ready")
                            .font(ChatAppearancePrefs.chromeFont(12, weight: .semibold))
                        Spacer()
                    }
                    ScrollView {
                        Text(plan)
                            .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(maxHeight: 160)
                    HStack {
                        Spacer()
                        Button("Keep planning") { chat.pendingPlan = nil }
                            .keyboardShortcut(.cancelAction)
                        Button("Approve & proceed") {
                            // Auto-send: queue the plan as the next turn, then flip
                            // to acceptEdits. Changing mode restarts the proxy
                            // resuming the session (chatKey includes mode), and
                            // pendingResend fires on the new session's `ready` -- so
                            // the plan is sent WITH write permission, no mode-switch
                            // race, no manual Return.
                            chat.pendingPlan = nil
                            chat.pendingResend = "Approved. Proceed with implementing this plan:\n\n" + plan
                            mode = "acceptEdits"
                        }
                        .buttonStyle(.borderedProminent)
                    }
                }
                .padding(10)
                .background(Color.blue.opacity(0.06))
                .overlay(RoundedRectangle(cornerRadius: Radius.md)
                    .stroke(Color.blue.opacity(0.4)))
                .padding(.horizontal, Space.sm).padding(.top, 6)
            }
            if !chat.pendingImages.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: Space.sm) {
                        ForEach(Array(chat.pendingImages.enumerated()),
                                id: \.offset) { idx, b64 in
                            if let data = Data(base64Encoded: b64),
                               let img = NSImage(data: data) {
                                ZStack(alignment: .topTrailing) {
                                    Image(nsImage: img)
                                        .resizable().scaledToFill()
                                        .frame(width: 56, height: 56)
                                        .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
                                    Button {
                                        chat.pendingImages.remove(at: idx)
                                    } label: {
                                        Image(systemName: "xmark.circle.fill")
                                            .font(.caption)
                                    }
                                    .buttonStyle(.plain)
                                    .offset(x: 4, y: -4)
                                    .accessibilityLabel("Remove image \(idx + 1)")
                                }
                            }
                        }
                        Text("\(chat.pendingImages.count) image\(chat.pendingImages.count == 1 ? "" : "s")")
                            .font(.caption).foregroundStyle(.secondary)
                        Button("Clear all") { chat.pendingImages.removeAll() }
                            .font(.caption)
                    }
                    .padding(.horizontal, Space.sm)
                }
                .padding(.top, 6)
            }
            // Always-visible 'claude is replying' indicator. The
            // version that lived at the bottom of the LazyVStack was
            // OFTEN OFF-SCREEN after a send (the auto-scroll to the
            // just-sent user bubble parks the viewport above it), so
            // the user perceived dead air. Anchoring it to the
            // composer instead means it's visible the instant
            // chat.busy flips, regardless of scroll position.
            //
            // Render UNCONDITIONALLY and toggle opacity instead of
            // gating with `if`. The `if` form added/removed a child of
            // the outer VStack on every busy flip, which forced the
            // ScrollView (and, with the secondary pane open, the
            // sibling ProjectDetailView) to re-measure on every turn
            // boundary. Under rapid project-switching + a streaming
            // turn the main-thread layout queue could fall behind
            // unboundedly and the window appeared frozen. Keeping the
            // tree shape constant is the standard SwiftUI fix.
            HStack(spacing: 6) {
                ProgressView().controlSize(.small)
                Text("claude is replying…")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                // Live elapsed counter: proves the wait is moving (not frozen)
                // and, since Opus 4.8 hides thinking text, that a silent turn is
                // still genuinely in flight. A long count is the cue to Stop.
                if let started = chat.turnStartedAt {
                    Text(started, style: .timer)
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(.tertiary)
                }
                Spacer()
            }
            .padding(.horizontal, Space.sm)
            .padding(.top, 6)
            .opacity(chat.busy && chat.streaming.isEmpty
                     && chat.thinking.isEmpty ? 1 : 0)
            .accessibilityElement(children: .combine)
            .accessibilityLabel("Claude is replying")
            .accessibilityHidden(!(chat.busy && chat.streaming.isEmpty
                                   && chat.thinking.isEmpty))
            .allowsHitTesting(false)
            // Reactive smart-replies to the agent's last message, or (once you
            // type) draft-aware next-message suggestions. Extracted to a
            // property to keep the body's type-check tractable.
            chipBar
            composerBox
        }
        // Finder drag-drop: drop image files anywhere on the chat
        // pane -> attached (non-image files ignored). Uses AppKit
        // NSItemProvider via .onDrop, NOT .dropDestination(for:
        // URL.self) - the latter does not reliably receive Finder
        // file drops (Finder delivers public.file-url / file
        // promises that the URL Transferable path drops). Item loads
        // run on a background queue; @State is mutated on main only.
        .onDrop(of: [.fileURL, .image], isTargeted: nil) { providers in
            handleChatDrop(providers)
        }
        // ⌘V / Edit>Paste: pull image(s) off the clipboard. Best-
        // effort - a focused TextField consumes ⌘V for text, so the
        // paperclip button stays the reliable clipboard route and
        // drag-drop the reliable drop route.
        .onPasteCommand(of: [UTType.image, UTType.fileURL]) { _ in
            _ = addClipboardImages()
        }
        .task(id: chatKey) {
            // Reattach, don't restart: the chat is owned by
            // ChatRegistry and survives tab AND project switches. If
            // it's already the same conversation running, leave it
            // (that teardown is what dropped messages). Restart only
            // on a real change (mode / model / effort / picked
            // session / New). mode/model/effort/pick now arrive
            // pre-seeded from ProjectViewState's init, so there's no
            // transient-default phase to gate against.
            if chat.controlKey == chatKey && chat.everStarted
                && chat.isRunning { return }
            chat.stop()
            chat.controlKey = chatKey
            chat.start(polarisPath: model.polarisPath, project: project,
                       mode: mode, resume: effectiveResume,
                       model: chatModel, effort: chatEffort)
        }
        .task(id: project) {
            // Picker menu only - no longer on the chat-start path, so
            // a slow full session scan never delays opening a chat.
            let loaded = await PolarisSessions.list(
                polarisPath: model.polarisPath, project: project)
            guard !Task.isCancelled else { return }
            sessions = loaded ?? []   // picker convenience; nil (failure) -> empty
        }
        .task(id: project) {
            // Seed the composer usage ring (estimate). The live color
            // escalation comes from chat.rateLimit, refreshed below.
            let report = await PolarisUsage.fetch(polarisPath: model.polarisPath)
            guard !Task.isCancelled else { return }
            usage = report
        }
        .onChange(of: chat.rateLimit) { _ in
            // A real rate-limit event just arrived (mid/post-turn) - the
            // estimate has likely moved too, so re-pull it. Cancel any
            // in-flight fetch first so two rapid distinct events can't
            // resolve out of order and write stale data.
            usageFetchTask?.cancel()
            usageFetchTask = Task {
                let report = await PolarisUsage.fetch(polarisPath: model.polarisPath)
                guard !Task.isCancelled else { return }
                usage = report
            }
        }
        .onChange(of: chat.flaggedTurn) { newValue in
            // A turn was just flagged. If "switch model when flagged" is on,
            // auto-retry on the fallback model (mirrors claude). Otherwise
            // the banner offers a manual retry. retryFlaggedOnFallback() is
            // a no-op if we're already on the fallback, so it can't loop.
            guard newValue != nil, switchOnFlag else { return }
            retryFlaggedOnFallback()
        }
        // Persistence of mode/chatModel/chatEffort/chatPick to
        // UserDefaults now lives in ProjectViewState's didSet
        // observers (set there because it co-locates per-project view
        // state with its persistence). The .onChange writes that used
        // to live here are gone — double-writing the same value to
        // UserDefaults is harmless but redundant.
        // Restore the per-project draft when this view (re)appears OR
        // when the project changes (this view used to be recreated per
        // project via .id; now it persists across switches, so we have
        // to migrate the per-project @State by hand). Persist DEBOUNCED
        // (~400ms) instead of per-keystroke so typing doesn't hammer
        // UserDefaults on the chat actor; flush immediately on a
        // project swap (and on disappear) so a switch can't lose it.
        .onAppear {
            if loadedProject != project {
                draft = ChatDraftPrefs.draft(for: project)
                loadedProject = project
            }
        }
        .onChange(of: project) { newProject in
            // Flush the OLD project's debounced draft synchronously
            // before swapping, then load the new project's draft and
            // reset the transient per-conversation UI state. Tool-row
            // expansion is keyed by message UUID, which won't collide
            // across projects, so leaving expandedTools intact is safe
            // — but clear it anyway to match the pre-freeze behavior
            // (each project visit starts with collapsed tools).
            draftSaveTask?.cancel()
            if !loadedProject.isEmpty {
                ChatDraftPrefs.setDraft(draft, for: loadedProject)
            }
            draft = ChatDraftPrefs.draft(for: newProject)
            showAllHistory = false
            expandedTools.removeAll()
            loadedProject = newProject
        }
        .onChange(of: draft) { v in
            draftSaveTask?.cancel()
            draftSaveTask = Task { [project] in
                try? await Task.sleep(nanoseconds: 400_000_000)
                if Task.isCancelled { return }
                ChatDraftPrefs.setDraft(v, for: project)
            }
        }
        .onDisappear {
            draftSaveTask?.cancel()
            ChatDraftPrefs.setDraft(draft, for: project)
        }
    }

    // fmtTokens renders a token count compactly: 18342 -> "18k".
    private func fmtTokens(_ n: Int) -> String {
        n >= 1000 ? "\(n / 1000)k" : "\(n)"
    }

    // throttledScroll caps streaming scroll-to-bottom to ~10Hz so a fast
    // token stream doesn't drive ~120 layout passes/sec. The final
    // message append and turn-boundary changes scroll immediately on
    // their own onChange, so the bottom is always reached when the turn
    // settles.
    private func throttledScroll(_ proxy: ScrollViewProxy, _ id: String) {
        let now = Date()
        guard now.timeIntervalSince(lastStreamScrollAt) >= 0.1 else { return }
        lastStreamScrollAt = now
        proxy.scrollTo(id, anchor: .bottom)
    }

    // Banner shown when the safety system flags/declines a turn. Offers a
    // one-click retry on the fallback model (hidden when already on it).
    @ViewBuilder
    private func flaggedBanner(_ flagged: PolarisChat.FlaggedTurn) -> some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "exclamationmark.shield.fill").foregroundStyle(.orange)
            Text("This message was flagged by Claude's safety system.")
                .font(.caption)
            Spacer()
            if flagFallbackModel != chatModel {
                Button("Retry on \(ChatModelPrefs.label(flagFallbackModel))") {
                    retryFlaggedOnFallback()
                }
                .font(.caption)
            }
            Button { chat.flaggedTurn = nil } label: {
                Image(systemName: "xmark")
            }
            .buttonStyle(HoverFillButtonStyle())
            .foregroundStyle(.secondary)
            .accessibilityLabel("Dismiss flag")
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.orange.opacity(0.12))
    }
}
