import SwiftUI

// StreamingTail + StreamScrollDriver: the token-rate leaves of the transcript.
//
// Under @Observable, a view re-evaluates only when a property its BODY READS
// changes. These two views are deliberately the ONLY places that read
// chat.streaming / chat.thinking inside the transcript tree, so a token flush
// re-evaluates a two-view tail (and re-lays one Text) instead of the whole
// O(session) transcript. RenderStormGuardTests bans hot-property reads in the
// pane/transcript files to keep it that way.
//
// House pattern: same leaf-isolation as ReplyingIndicatorBar and
// TranscriptEmptyOverlay (both extracted after measured ~40x/s storms).
// The transcript's ROWS stay direct children of the LazyVStack (a recorded
// switch-lag regression forbids wrapping them); only this tail is a subview.

// The thinking indicator + streaming bubble, rendered at the transcript's end.
struct StreamingTail: View {
    @Environment(\.renderContext) private var renderContext
    var chat: CommandemChat
    let fontDesignName: String
    let fontSizeName: String

    /// What the transcript hands this leaf for the live Timeline. `trailing` is how many rows at the end
    /// of the transcript are the thinking run this leaf draws (the transcript skips them); the expansion
    /// state is the transcript's, passed by value.
    struct Timeline {
        var bubbleColorName = "Blue"
        /// The look's density, for the row spacing the hosted block cancels.
        var density: CGFloat = 1
        var trailing = 0
        var expanded: Set<UUID> = []
        var expandedRuns: Set<UUID> = []
        var onToggleFold: ((UUID) -> Void)? = nil
        var onToggleRun: ((UUID, [CommandemChat.ChatMessage]) -> Void)? = nil
    }
    var timeline = Timeline()

    /// The rows of the live Timeline: the transcript's trailing thinking run, then the thought in progress
    /// as its latest step (under a fixed id, tail-capped like every live text). Pure, for tests.
    static func timelineRun(settled: [CommandemChat.ChatMessage], thinking: String,
                            provider: String) -> [CommandemChat.ChatMessage] {
        // Only an unbroken run of thinking rows: a stale count can never pull another row in.
        var run = Array(settled.reversed().prefix(while: { $0.role == "thinking" }).reversed())
        if !thinking.isEmpty {
            let readable = CommandemChat.readableThinkingText(thinking, provider: provider)
            var step = CommandemChat.ChatMessage(role: "thinking", text: String(LiveTextCap.tail(readable).shown))
            step.id = TranscriptDoc.streamingStepID
            step.timestamp = Date(timeIntervalSince1970: 0)
            run.append(step)
        }
        return run
    }

    var body: some View {
        let _ = RenderWatch.tick("ChatStreamingTail", context: renderContext)
        if HarnessLookSwitch.think == .today {
            // The legacy look: one grey card for the thought in progress.
            if !chat.thinking.isEmpty, ChatAppearancePrefs.showThinking {
                ChatThinkingIndicator(text: chat.thinking, provider: chat.thinkingProvider)
                    .equatable()
                    .id("thinking")
                    .background {
                        if AutoScrollLiveProbe.enabled { AutoScrollThinkingProbe() }
                    }
            }
        } else {
            // The Timeline while it streams: the same block the settled document draws, through the same
            // builder, with the thought in progress as its latest step. Both hot reads (chat.thinking and
            // the transcript's last rows) happen here, in the sanctioned leaf.
            let run = Self.timelineRun(
                settled: timeline.trailing > 0 ? Array(chat.messages.suffix(timeline.trailing)) : [],
                thinking: ChatAppearancePrefs.showThinking ? chat.thinking : "",
                provider: chat.thinkingProvider)
            if !run.isEmpty {
                TranscriptFragmentHost(messages: run, fontSizeName: fontSizeName, fontDesignName: fontDesignName,
                                       bubbleColorName: timeline.bubbleColorName,
                                       expanded: timeline.expanded, expandedRuns: timeline.expandedRuns,
                                       onToggleFold: timeline.onToggleFold,
                                       onToggleRun: { id in timeline.onToggleRun?(id, run) })
                    .tailSpaced(density: timeline.density)
                    .id("thinking")
                    .background {
                        if AutoScrollLiveProbe.enabled { AutoScrollThinkingProbe() }
                    }
            }
        }
        if !chat.streaming.isEmpty {
            // groupedWithPrevious mirrors the settled doc's grouped-turn rule
            // (no repeated "Claude" header right under an assistant turn). The
            // messages read is a hot-property read, so it lives HERE in the
            // sanctioned tail leaf, at the same flush cadence the streaming
            // read already re-evaluates this body at -- net-new cost: none.
            ChatStreamingBubble(text: chat.streaming,
                                fontDesignName: fontDesignName,
                                fontSizeName: fontSizeName,
                                groupedWithPrevious: chat.messages.last?.role == "assistant")
                .equatable()
                .id("streaming")
        }
    }
}

// Drives the follow-along scroll during a live turn WITHOUT making the
// transcript body observe the hot properties: the onChange value reads happen
// in THIS zero-size view's body. The throttle stamp lives in a reference-type
// box so bumping it never invalidates anything (it's bookkeeping, not display
// state).
struct StreamScrollDriver: View {
    var chat: CommandemChat
    let proxy: ScrollViewProxy
    // The transcript's pin state: follow only while the user is at the
    // bottom. Passed by value -- a flip re-inits this zero-size leaf, which
    // costs nothing and keeps the gate out of the transcript's own body.
    var atBottom: Bool = true
    var autoScrollMode: ChatAutoScrollMode = .atBottomOnly
    // The transcript's resolved real NSScrollView handle (Mission 658 task 1).
    // Optional + defaulted nil so a fixture/preview that never wires one keeps
    // compiling; nil just skips the extra bounded reassert below.
    var scrollHandle: FallbackScrollHandle? = nil
    // Default nil keeps existing fixture callers unchanged. The real fallback
    // passes one reference from its FIRST mount, before source paging is ready.
    var historyNavigation: ChatHistoryNavigationGate? = nil

    @State private var throttle = ScrollThrottle()

    final class ScrollThrottle {
        var last = Date.distantPast
    }

    var body: some View {
        Color.clear
            .frame(width: 0, height: 0)
            .onChange(of: chat.streaming) { _, _ in scroll("streaming") }
            .onChange(of: chat.thinking) { _, _ in scroll("thinking") }
            // Content GROWTH without a count change -- a tool row's result
            // filling in, a coalesced flush editing the tail row -- used to
            // escape follow entirely (the "chat waits for me to scroll"
            // report): count-based scrolls never fired and streaming was
            // empty. Observing the array itself catches every mutation; the
            // compare runs at the coalesced flush rate, not token rate.
            .onChange(of: chat.messages) { _, _ in scroll("chatBottom") }
    }

    private func scroll(_ id: String) {
        AutoScrollLiveProbe.noteStreamFollow(id: id, pin: atBottom, mode: autoScrollMode, delivered: false)
        // A pending (ticked, unsent) multi-select option must not have the
        // page moved out from under the reader by new activity arriving
        // below it -- see TranscriptDoc.hasPendingOptionSelection.
        guard autoScrollMode.followsActivity(wasAtBottom: atBottom),
              !TranscriptDoc.hasPendingOptionSelection else { return }
        let navigation = historyNavigation
        let navigationLease = navigation?.capture()
        guard navigation == nil || navigationLease != nil else { return }
        let canDeliver: () -> Bool = {
            guard let navigation else { return true }
            return navigationLease.map(navigation.permits) == true
        }
        let now = Date()
        guard now.timeIntervalSince(throttle.last) >= 0.25 else { return }
        throttle.last = now
        AutoScrollLiveProbe.noteStreamFollow(id: id, pin: atBottom, mode: autoScrollMode, delivered: true)
        AutoScrollLiveProbe.traceAutomaticFollow("stream-direct-\(id)") {
            proxy.scrollTo(id, anchor: .bottom)
        }
        // Re-assert one runloop later. When a message settles into the settled
        // NSTextView document (TranscriptDocView), the document's NEW typeset
        // height propagates to the enclosing ScrollView a frame AFTER this
        // scroll, so the first scrollTo can land short of the grown content and
        // the transcript appears to stop following. A single deferred re-scroll
        // catches the true bottom once the host has re-measured. Bounded: this
        // path is already throttled to <=4x/s, so it is one extra scrollTo per
        // accepted follow, not per token.
        DispatchQueue.main.async {
            guard canDeliver(), ChatAutoScrollPrefs.mode().followsActivity(wasAtBottom: atBottom),
                  !TranscriptDoc.hasPendingOptionSelection else { return }
            AutoScrollLiveProbe.traceAutomaticFollow("stream-reassert-\(id)") {
                proxy.scrollTo(id, anchor: .bottom)
            }
        }
        // Mission 658 task 1: the two scrollTo calls above fire within the
        // same runloop tick, which is not enough margin for a lazy container
        // to re-measure a just-grown settled region (the real-window
        // acceptance script reproduced exactly this on the count-change path
        // reassertBottom also drives; this path shares the same chatBottom
        // target, so it shares the same fix). Scoped to "chatBottom" only --
        // the content-growth path, not the streaming/thinking tail leaf,
        // which already has its own bounded cadence and a different target.
        if id == "chatBottom", let handle = scrollHandle {
            FallbackScrollConverge.schedule(handle) {
                canDeliver() && ChatAutoScrollPrefs.mode().followsActivity(wasAtBottom: atBottom)
                    && !TranscriptDoc.hasPendingOptionSelection
            }
        }
    }
}

// MARK: - Hot-property leaves moved here so the pane/transcript files stay
// free of token-rate reads (RenderStormGuardTests bans them file-wide).

// ReplyingIndicatorBar isolates the animated "claude is replying" indicator (an
// indeterminate ProgressView + a one-Hz ChatElapsedClock) into its own leaf
// view. When activity animations lived inline in ChatPaneView.body, they
// re-evaluated the whole pane + transcript ~40x/second (a
// measured RenderWatch storm that made even project switching lag). As a
// separate view whose inputs are plain values, their animation invalidations
// stay contained here. A fixed row height keeps the outer tree shape constant
// across the busy flip (so the ScrollView + sibling pane don't re-measure -- the
// reason this was opacity-toggled rather than `if`-gated originally).
struct ReplyingIndicatorBar: View {
    var chat: CommandemChat
    // This is Commandem's activity indicator, independent of model reasoning
    // and answer deltas. Those buffers can remain populated between tool calls.
    var show: Bool {
        chat.busy && chat.pendingConfirm == nil
    }
    private var startedAt: Date? { chat.turnStartedAt }
    // A rotating whimsical status word (Claude-Code style) instead of a static
    // "replying". SAFE here only because this is an isolated leaf view: the
    // rotation timer re-renders THIS ~nothing view, never the pane/transcript.
    @State private var wordIndex = 0
    // User-customizable flavor text (Settings -> Chat messages). Empty overrides
    // fall back to the built-in defaults, so a blank field never breaks the UI.
    // @AppStorage in this ISOLATED leaf is safe: a pref change re-renders only
    // this tiny view, never the pane/transcript.
    @AppStorage(CustomMessages.thinkingWordsKey) private var thinkingRaw = ""
    @AppStorage(CustomMessages.replyingLabelKey) private var replyingRaw = ""
    private var words: [String] {
        CustomMessages.words(thinkingRaw, fallback: CustomMessages.defaultThinkingWords)
    }

    var body: some View {
        let words = self.words
        return HStack(spacing: 6) {
            // Mount the spinner ONLY while shown -- an unmounted ProgressView
            // doesn't animate. A same-size placeholder holds the row height.
            if show {
                // The user's chosen glyph, or the system spinner. A custom
                // icon pulses gently so the row still reads as "in progress".
                let icon = ChatAppearancePrefs.thinkingIcon
                if icon.isEmpty {
                    ProgressView().controlSize(.small)
                } else {
                    ThinkingGlyph(icon: icon)
                }
            } else {
                Color.clear.frame(width: 16, height: 16)
            }
            Text(show ? "\(words[wordIndex % words.count])…"
                      : CustomMessages.line(replyingRaw, fallback: CustomMessages.defaultReplyingLabel(agent: chat.registryAgent)))
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.tail)
            // Keep word changes unanimated: in the constraint-quiet host an
            // opacity transition can retain the old word while moving the
            // clock to the new word's width, painting the two on top of each
            // other. Size from the current word; don't reserve a widest slot.
            if show, let startedAt {
                ChatElapsedClock(startedAt: startedAt)
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.tertiary)
                    .fixedSize(horizontal: true, vertical: false)
            }
            Spacer()
        }
        .padding(.horizontal, Space.sm)
        .padding(.top, 6)
        .opacity(show ? 1 : 0)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(AgentIdentityPrefs.name) is working")
        .accessibilityHidden(!show)
        .allowsHitTesting(false)
        // Rotate the word every ~2.4s WHILE replying. The task is keyed on `show`
        // so it starts on a fresh turn and cancels the instant the turn ends --
        // no timer runs at rest. One @State bump per cycle; leaf-contained.
        .task(id: show) {
            guard show else { return }
            wordIndex = Int.random(in: 0..<max(1, words.count))
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 2_400_000_000)
                if Task.isCancelled { break }
                wordIndex &+= 1
            }
        }
    }
}

// TranscriptEmptyOverlay is the load / empty-conversation overlay as an isolated
// leaf: its indeterminate ProgressView animates continuously, so keeping it out
// of ChatTranscriptView.body prevents that animation from re-evaluating the
// transcript ~40x/s during the load window (a measured render storm on open).
struct TranscriptEmptyOverlay: View {
    var chat: CommandemChat
    let isResume: Bool
    let project: String
    /// Set only on a tab that started fresh; shows "Resume latest <agent>
    /// session" under the empty-state text. nil hides it.
    var onResumeLatest: (() -> Void)? = nil
    // The gates READ hot properties (streaming/thinking), so they are computed
    // HERE, in the leaf's body -- not in the transcript body, which must not
    // observe token-rate state under @Observable.
    private var loading: Bool {
        chat.loading && chat.messages.isEmpty && chat.streaming.isEmpty
    }
    private var empty: Bool {
        !chat.loading && chat.messages.isEmpty && chat.streaming.isEmpty
            && chat.thinking.isEmpty && chat.lastError == nil
    }
    var body: some View {
        if loading || empty {
            let copy = TranscriptEmptyCopy.make(
                loading: loading, isResume: isResume,
                agent: ChatAgentPrefs.label(chat.registryAgent), project: project,
                canResumeLatest: onResumeLatest != nil)
            // ONE layout for loading, new and resumed-empty: icon (or spinner),
            // title, one hint, at most one button. Three branches with three
            // different structures was the review's "three empty states".
            VStack(spacing: Space.sm) {
                if loading {
                    ProgressView()
                } else {
                    Image(systemName: "bubble.left.and.bubble.right")
                        .font(.largeTitle).foregroundStyle(.secondary)
                }
                Text(copy.title)
                    .font(.callout).foregroundStyle(.primary)
                Text(copy.hint)
                    .font(.caption).foregroundStyle(.secondary)
                if copy.showsResumeLatest, let onResumeLatest {
                    Button(copy.resumeTitle, action: onResumeLatest)
                        .controlSize(.small)
                        .padding(.top, Space.xs)
                        .help("Continue this project's most recent \(ChatAgentPrefs.label(chat.registryAgent)) conversation in this tab")
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityLabel("\(copy.title). \(copy.hint)")
        }
    }
}

/// The words of the one empty-state layout, as a pure value so the copy is
/// testable without a view. Title names the ENGINE and the project; the
/// orchestration identity name ("Commander", or a stored value) is not in this
/// line -- it read as a stray name ("Chat with First").
struct TranscriptEmptyCopy: Equatable {
    var title: String
    var hint: String
    var showsResumeLatest: Bool
    var resumeTitle: String

    static func make(loading: Bool, isResume: Bool, agent: String, project: String,
                     canResumeLatest: Bool) -> TranscriptEmptyCopy {
        let title = "\(agent) \u{00B7} \(project)"
        let hint: String
        if loading {
            hint = isResume ? "Loading conversation\u{2026}" : "Starting \(agent)\u{2026}"
        } else if isResume {
            hint = "This session has no saved messages. Send one to continue it."
        } else {
            hint = "Type below to start. / for commands, drop an image to attach."
        }
        return .init(title: title, hint: hint,
                     showsResumeLatest: !loading && !isResume && canResumeLatest,
                     resumeTitle: "Resume latest session")
    }
}


/// A custom thinking glyph with a slow opacity pulse -- the motion that says
/// "working" without a spinner. Isolated leaf; the animation re-renders only
/// this ~nothing view (the ReplyingIndicatorBar discipline).
struct ThinkingGlyph: View {
    let icon: String
    @State private var dim = false
    var body: some View {
        Text(icon)
            .font(.system(size: 13))
            .frame(width: 16, height: 16)
            .opacity(dim ? 0.35 : 1)
            .animation(Motion.animation(.easeInOut(duration: 0.9).repeatForever(autoreverses: true)),
                       value: dim)
            .onAppear { dim = true }
            .accessibilityHidden(true)
    }
}
