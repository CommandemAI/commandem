import AppKit
import SwiftUI
import UniformTypeIdentifiers

// The chat transcript half of the pane, structured around REAL SwiftUI
// invalidation boundaries (the typing-latency fix):
//
//   ChatPaneView (draft/@State, header, banners, composer)
//     └─ ChatTranscriptView          .equatable()  -- the list boundary
//          ├─ ChatMessageRow          .equatable()  -- one row boundary each
//          ├─ ChatThinkingIndicator   .equatable()
//          └─ ChatStreamingBubble     .equatable()
//
// Before this split, bubble/toolRow/streamingBubble were METHODS on
// ChatPaneView: every keystroke in the composer mutated `draft`, the whole
// pane body re-evaluated, and every visible bubble's view code re-ran
// (MarkdownText reconstruction + layout diffing) -- RenderWatch measured 94
// pane body evals/s while typing. Now a keystroke re-evaluates only the
// pane's cheap chrome: ChatTranscriptView's == sees identical inputs and
// SwiftUI skips the entire transcript subtree, ForEach included. A
// streaming delta re-evaluates the list (it observes the chat object) but
// every settled ChatMessageRow compares equal and is skipped -- only the
// live bubble re-renders.
//
// The remaining ChatPaneView extension below keeps the pane-owned pieces
// (find-in-chat, export, rewind helpers) and builds the row action
// closures. Row/`bubble` view code is otherwise moved verbatim.

// ChatRowActions bundles the per-row action closures ChatPaneView hands to
// ChatMessageRow (via ChatTranscriptView). Deliberately a plain struct of
// closures, EXCLUDED from the views' Equatable comparisons: every closure
// reads the state it acts on (draft, chat.messages, busy) LIVE at tap time
// through the pane's @State wrappers / the chat object reference, so a row
// whose body was skipped by its Equatable boundary can never fire a stale
// action.
struct ChatRowActions {
    let copy: (String) -> Void
    let reply: (String) -> Void
    let editRewind: (CommandemChat.ChatMessage) -> Void
    let copyToComposer: (String) -> Void
    let resend: (String) -> Void
    let retry: () -> Void
    let toggleTool: (UUID) -> Void
    // openFile opens a file a tool call touched (Read/Edit/Write/...) in the
    // editor. Excluded from the row's == like the other closures; the path is
    // read live at tap time. This is the click-to-open half of "view files
    // mentioned in chat" -- the thing VS Code's Claude chat does poorly.
    let openFile: (String) -> Void
    /// A roadmap reference in prose ("mission 4", "#4.2", "C2") was clicked.
    ///
    /// Carried on ChatRowActions rather than as another init parameter on the
    /// transcript view: the chat pane's body is a single enormous expression
    /// that adding one more argument tipped past the type checker's budget
    /// ("unable to type-check this expression in reasonable time"). This
    /// struct is ALREADY passed, and it is built in a computed property, so
    /// the complexity lives outside the body where it costs nothing.
    var openRoadmapRef: ((TranscriptDoc.RoadmapRef) -> Void)?
    var openSquadron: ((String) -> Bool)? = nil
    var recordedMessageInfo: ((UUID) -> ChatTurnMeta?)? = nil
    var messageInfoTranscript: (() -> [CommandemChat.ChatMessage])? = nil
    /// Share this message's content through the system share sheet
    /// (NSSharingServicePicker: Messages, Mail, Notes, AirDrop, ...).
    ///
    /// Optional + defaulted for exactly the reason openRoadmapRef above is:
    /// the chat pane's body sits at the type checker's budget, and every
    /// existing construction site (Snapshot fixtures, tests) keeps compiling
    /// untouched. nil = the hover bar simply omits the Share control, which is
    /// the right behavior for a fixture with no window to anchor a picker to.
    var share: ((String) -> Void)?
    /// Attention feedback on an assistant turn: "Not for me" (label false_flag)
    /// on a flagged one, "Should have flagged me" (missed_ask) on another.
    /// nil in fixtures, so the hover bar omits the control.
    var attentionFeedback: ((AttentionFeedbackLabel, CommandemChat.ChatMessage) -> Void)? = nil
    /// Speak an assistant response through the configured macOS system voice.
    /// Optional so inert fixtures and non-window surfaces do not grow audio
    /// behavior merely by constructing a row action bundle.
    var readAloud: ((String) -> Void)? = nil
    /// Open a tool-result image in Commandem's existing image pane.
    var openImage: ((URL) -> Void)? = nil
    /// Inspect the bounded context manifest captured for this user turn.
    var openContext: ((Int) -> Void)? = nil
    /// Resume this provider's most recent session in a tab that started
    /// fresh (owner request, 2026-10-10: new tabs stay fresh, but offer the
    /// way back). nil on the pane's own tab 0, which already resumes the
    /// latest session by default, and in fixtures.
    var resumeLatest: (() -> Void)? = nil
    /// A multi-select `options-multi` block's checked set changed -- every
    /// checkbox toggle, plus the "Send N selected" tap (a re-affirming call,
    /// never a second write path). Carries the block's full ordered
    /// selection so the pane can live-merge it into the composer draft
    /// (OptionDraftMerge) instead of only writing on an explicit send.
    /// Owner, 2026-10-21: "i select multiple options but they don't
    /// populate or stack in chat. i usually need to copy and paste what i'm
    /// selecting."
    var onOptionsSelectionChanged: (([String]) -> Void)? = nil
    /// An option block was answered (a chip tapped, or "Use N selected"):
    /// the pane reports it to the local decision log. Off the render path;
    /// nil in fixtures.
    var onDecision: ((DecisionPick) -> Void)? = nil
    /// An operator-note card's sender-name link: show the sending tab. Only
    /// offered while that tab is open; nil in fixtures.
    var openSenderTab: ((OperatorNoteSender.TabTarget) -> Void)? = nil
    /// A file reference in a note was clicked ("AppUpdateWatch.swift:140"): resolve it inside the project
    /// and open it, or say it could not be found. nil in fixtures (the plain path opener is used instead).
    var openFileRef: ((String) -> Void)? = nil
    /// An `owner-run` block's Run in Terminal: the pane sanitizes, switches to the Terminal tab and prefills
    /// the prompt. Never executes. nil in fixtures.
    var runInTerminal: ((String) -> Void)? = nil
    /// The chat's project directory: a note's file reference is a link only when it resolves inside it.
    var projectRoot: String? = nil
    /// Puts text at the START of the composer draft, keeping what is already typed (a note's Reply).
    /// nil in fixtures: the plain composer load is used.
    var prefixComposer: ((String) -> Void)? = nil
    /// Says something to the owner (a refused link). nil in fixtures.
    var flash: ((String) -> Void)? = nil
    /// The "Open With" route for links in the transcript (project, pane key and
    /// model live with the pane). nil in fixtures.
    var linkRoute: LinkOpen.Route? = nil
    /// Sends a held "Not sent" message bubble once the owner switches account or model.
    var sendUnsent: ((UUID) -> Void)? = nil
}

private struct ToolResultImagePreview: View {
    let reference: ChatImageReference
    /// The file the agent read, when the tool row names one.
    var name: String? = nil
    let open: (URL) -> Void
    @State private var image: NSImage?
    @State private var failed = false

    var body: some View {
        Group {
            if let image {
                VStack(alignment: .leading, spacing: Space.xs) {
                    Button { open(TranscriptPreviewStore.openableURL(for: reference.localURL)) } label: {
                        Image(nsImage: image)
                            .resizable().scaledToFit()
                            .frame(maxWidth: 320, maxHeight: 200, alignment: .leading)
                            .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Open tool image in image pane")
                    HStack(spacing: Space.xs) {
                        Text(reference.mediaType.replacingOccurrences(of: "image/", with: "").uppercased())
                        Text(ByteCountFormatter.string(fromByteCount: Int64(reference.sizeBytes),
                            countStyle: .file))
                        Spacer()
                        Button("Open in pane") { open(TranscriptPreviewStore.openableURL(for: reference.localURL)) }
                            .buttonStyle(.borderless)
                    }
                    .font(.caption2).foregroundStyle(.secondary)
                }
            } else if failed {
                Label(TranscriptMedia.unavailableToolImageLine(reference, name: name)
                        ?? TranscriptMedia.toolImageUnavailableLine(reference, name: name, failure: nil),
                      systemImage: "photo.badge.exclamationmark")
                    .font(.caption).foregroundStyle(.secondary)
            } else {
                HStack(spacing: Space.xs) {
                    ProgressView().controlSize(.small)
                    Text("Loading image…").font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .task(id: reference) {
            image = nil
            failed = false
            let ref = reference
            let loaded = await TranscriptMedia.toolRowPicture(ref)
            if let loaded { image = loaded } else { failed = true }
        }
    }
}

// ChatMessageRow renders ONE transcript row -- a user/assistant/system
// bubble or a collapsible tool row -- behind an explicit Equatable
// boundary. Stored inputs are VALUE data only (the message plus the
// display prefs and per-row flags its body actually reads), plus the
// action closures.
//
// WHY the explicit `==` excludes the closures: closures are never
// Equatable, so a closure-bearing view defeats SwiftUI's automatic
// memcmp/reflection diffing -- without this conformance every row body
// re-runs on every parent re-evaluation (the exact keystroke/streaming
// amplification this boundary exists to stop). Comparing ONLY the value
// data restores row-skipping; it is safe because everything a closure
// acts on is either part of the comparison (message, userIndex, busy,
// toolExpanded) or read live at tap time (see
// ChatRowActions). Apply with `.equatable()` at the use site.
struct ChatMessageRow: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    @Environment(\.chatAgentName) private var agentName
    @Environment(\.transcriptLook) private var look
    @Environment(\.transcriptPalette) private var palette
    let message: CommandemChat.ChatMessage
    // Global appearance prefs, passed as values so a pref change flows in
    // as a data change (and anything else leaves the row untouched).
    let bubbleColorName: String
    let fontDesignName: String
    let fontSizeName: String
    // Control density (ControlDensityPrefs), same value-threading as the
    // font prefs: the pane observes the key via @AppStorage and passes the
    // name down, so a density change re-renders rows as a DATA change --
    // the row body itself does no UserDefaults read (Equatable-clean).
    // Defaulted so existing call sites (snapshots, tests) stay valid.
    var densityName: String = ControlDensityPrefs.defaultName
    // A turn is in flight (gates Edit & rewind, exactly like
    // the old inline `!chat.busy` checks).
    let busy: Bool
    // expandedTools membership for THIS row, reduced to a Bool so another
    // row expanding doesn't invalidate this one.
    let toolExpanded: Bool
    // 1-based index among the conversation's user messages (nil for
    // non-user rows) -- the rewind anchor, precomputed by the list.
    let userIndex: Int?
    // 1-based turn within this proxy connection's captured context stream.
    // Historical provider messages do not have locally captured manifests.
    var contextTurn: Int? = nil
    // Show the "dot + You/Claude" sender header above this bubble. Precomputed
    // by the list (showSender pref AND this row starts a new speaker group), so
    // the live rows match the document renderer. Defaulted for fixtures/tests.
    var showSenderHeader: Bool = false
    /// Set by the transcript for an ordinary user or assistant message: the row then draws the message
    /// through the DOCUMENT builder (TranscriptFragmentHost), so code cards, quotes, tables, lists and diffs
    /// are the same drawing in the newest rows as in the settled document. nil (fixtures, the legacy note
    /// card, other roles) keeps the SwiftUI bubble.
    var docContext: TranscriptFragmentHost.Single? = nil
    /// True when this row is the message the Needs you pill sits on.
    /// Passed in as data so the row does no marker lookup and == can see it.
    var needsYou: Bool = false
    let actions: ChatRowActions

    // The bubble column's width is no longer a fixed 560: TranscriptLaneLayout
    // applies the same pane-relative rule the settled document's text
    // container uses (TranscriptLane), so a message keeps its shape when it
    // ages from the live rows into the document.
    /// Header-only dim for replayed history (was a whole-row 0.55).
    static let historicalHeaderOpacity: Double = 0.8

    // Over-long bubble content is FOLDED to a preview by default. A huge message
    // -- a big tool dump, a pasted file, a very long response -- otherwise lays
    // out in FULL, and SwiftUI can't virtualize WITHIN a row, so a few outlier
    // messages make a big session lag on load (the render cost VS Code avoids by
    // folding/virtualizing). Folding bounds the per-row layout cost; the full
    // text is one click away and always on the clipboard. Reuses the existing
    // per-message expand flag (toolExpanded) -- a bubble and a tool row are never
    // the same message, so there's no collision.
    static let contentFoldThreshold = 6000

    /// Fold also on LINE COUNT, not just characters.
    ///
    /// Character count is a poor proxy for LAYOUT cost, which is what the
    /// hang budget actually is. A visualization -- a markdown table, an ASCII
    /// chart, a many-line code block -- can sit well under 6000 chars while
    /// being enormously expensive to measure, because MarkdownText lays out
    /// every row and SwiftUI cannot virtualize within a single view. Caught
    /// on 2026-08-07 right after the user asked an agent for visualizations:
    /// main wedged 5.6s inside LazyStack.measureEstimates ->
    /// LazyLayout.sizeThatFits, with NO render storm (the oscillation fix had
    /// already removed that class) -- so this was blocking layout work, not
    /// spinning.
    ///
    /// 120 lines is roughly a screenful at chat sizes: past that a row is
    /// scrolled through rather than read at a glance, so folding costs the
    /// reader nothing and the full text stays one click away.
    static let contentFoldLines = 120

    /// The THIRD fold axis (field wedge 25, 2026-08-13 14:59Z): LAYOUT COST,
    /// the same bytes + 40/line currency the transcript budget uses. The
    /// wedging row -- a 5,640-char, 35-line session-carryover blob whose
    /// bullet bodies run to 1,079 chars and wrap ~15 display lines each --
    /// evaded BOTH existing axes (chars < 6000, lines < 120) yet cost 7050
    /// units: chars and newlines both underprice WRAP. Measured against the
    /// exact field content in the split-reflow reproducer: unfolded, the row
    /// prices a width pass at 32ms; folded to the cost budget, 4ms (8x). The
    /// cost axis is a strict superset of the char axis (cost >= chars), so
    /// nothing that folded before stops folding.
    static func rowFoldCost(_ s: String) -> Int {
        let utf8 = s.utf8
        var lines = 0
        for c in utf8.prefix(ChatTranscriptView.costScanCap) where c == UInt8(ascii: "\n") {
            lines += 1
        }
        return utf8.count + 40 * lines
    }

    /// A tool call's input, bounded for DISPLAY.
    ///
    /// A render cap, not a data cap: the full input stays on the message and
    /// the expanded view still shows it. This exists because `lineLimit(1)`
    /// bounds drawn LINES, never the Text's ideal WIDTH -- so an uncapped
    /// 500-character command asked the layout for 500 characters of room,
    /// which is how a grep one-liner blew the chat pane's width open and left
    /// the composer unusable (field report 2026-08-21).
    ///
    /// Middle-truncated: the head of a command names the program and the tail
    /// names the target, and both matter more than the middle. Newlines are
    /// flattened first -- a multi-line heredoc in a one-line row would
    /// otherwise render its first line only and hide that it was multi-line.
    static let toolInputPreviewCap = 120

    static func toolInputPreview(_ s: String, cap: Int = toolInputPreviewCap) -> String {
        let flat = s.replacingOccurrences(of: "\n", with: " ")
            .replacingOccurrences(of: "\t", with: " ")
        guard flat.count > cap else { return flat }
        let side = max(8, (cap - 1) / 2)
        return String(flat.prefix(side)) + "\u{2026}" + String(flat.suffix(side))
    }

    static func shouldFold(_ s: String) -> Bool {
        if s.count > contentFoldThreshold { return true }
        if rowFoldCost(s) > contentFoldThreshold { return true }
        // Bounded scan: stop at the threshold instead of counting every
        // newline in a huge string.
        var lines = 0
        for ch in s where ch == "\n" {
            lines += 1
            if lines > contentFoldLines { return true }
        }
        return false
    }

    static func foldedPreview(_ s: String) -> String {
        guard shouldFold(s) else { return s }
        // Cut at whichever limit hits first, on a line boundary.
        var idx = s.endIndex
        if s.count > contentFoldThreshold {
            idx = s.index(s.startIndex, offsetBy: contentFoldThreshold)
        }
        var lines = 0
        var lineIdx: String.Index?
        for i in s.indices where s[i] == "\n" {
            lines += 1
            if lines >= contentFoldLines { lineIdx = i; break }
        }
        if let lineIdx, lineIdx < idx { idx = lineIdx }
        // The cost axis cuts at HALF its threshold (the measured V1b scale:
        // a ~3000-cost preview prices at 4ms where the full row cost 32ms).
        // Applied only when the row folds by cost alone, so the two existing
        // preview contracts are byte-identical for everything they covered.
        if s.count <= contentFoldThreshold, lineIdx == nil,
           rowFoldCost(s) > contentFoldThreshold {
            var cost = 0
            var costIdx: String.Index?
            var lineStart = s.startIndex
            for i in s.indices where s[i] == "\n" {
                cost += s.distance(from: lineStart, to: i) + 40
                lineStart = s.index(after: i)
                if cost >= contentFoldThreshold / 2 { costIdx = i; break }
            }
            if let costIdx, costIdx < idx { idx = costIdx }
        }
        let head = String(s[..<idx])
        if let nl = head.lastIndex(of: "\n") { return String(head[...nl]) }
        return head
    }

    // Test-only body-eval probe (ChatMessageRowTests): counts body
    // evaluations so the Equatable boundary is provable in a unit test.
    // nil in production -- one static nil-check per body eval, the same
    // cost class as RenderWatch.tick.
    static var bodyEvalProbe: ((CommandemChat.ChatMessage) -> Void)?

    static func == (l: ChatMessageRow, r: ChatMessageRow) -> Bool {
        l.message == r.message
            && l.bubbleColorName == r.bubbleColorName
            && l.fontDesignName == r.fontDesignName
            && l.fontSizeName == r.fontSizeName
            && l.densityName == r.densityName
            && l.busy == r.busy
            && l.toolExpanded == r.toolExpanded
            && l.userIndex == r.userIndex
            && l.contextTurn == r.contextTurn
            && l.showSenderHeader == r.showSenderHeader
            && l.docContext == r.docContext
            && l.needsYou == r.needsYou
    }

    var body: some View {
        let _ = RenderWatch.tick("ChatMessageRow", context: renderContext)
        let _ = Self.bodyEvalProbe?(message)
        if message.role == "history_activity" {
            // In the look's column, like every other row (it ran full width beside a centred column).
            TranscriptLaneLayout(
                look: TranscriptRowLook.resolve(look: look, bubbleName: bubbleColorName,
                    bodySize: ChatAppearancePrefs.size(fontSizeName), radius: ChatAppearancePrefs.bubbleRadius),
                isUser: false, constrained: false) {
                ChatHistoricalActivityRow(message: message, expanded: toolExpanded,
                    onToggleExcerpt: { actions.toggleTool(message.id) })
                    .equatable()
            }
        } else if message.role == "tool" {
            // Claude's TodoWrite is the agent's live plan -- render it as a real
            // checklist (like the VS Code plan panel), not a generic tool row.
            if message.toolName == "TodoWrite" {
                ChatTodoPanel(input: message.toolInput)
            } else {
                // Confined to the look's column, like every document line.
                TranscriptLaneLayout(
                    look: TranscriptRowLook.resolve(look: look, bubbleName: bubbleColorName,
                        bodySize: ChatAppearancePrefs.size(fontSizeName), radius: ChatAppearancePrefs.bubbleRadius),
                    isUser: false, constrained: false) { toolRow }
            }
        } else if message.role == "sidecar" {
            sidecarRow
        } else if let docContext, message.role == "user" || message.role == "assistant" {
            documentRow(docContext)
        } else {
            bubbleRow
        }
        // The document-built row prints this note itself (TranscriptDoc.buildFragmentRaw).
        if ChatHistoryTranscriptPolicy.showsPreviewDisclosure(message),
           !(docContext != nil && (message.role == "user" || message.role == "assistant")) {
            Text(ChatHistoryRows.previewLimitNote)
                .font(.caption2)
                .foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    // A sidecar Q&A (phase 30): a question asked ALONGSIDE the running
    // turn, answered by a separate one-shot agent. Visually differentiated
    // from the main thread -- a "sidecar" capsule + a secondary background
    // -- so it reads as an aside, not part of the linear conversation. It
    // sits left-aligned (like an assistant bubble) but styled apart. Spins
    // until the answer lands; an error renders inline (never an alert).
    private var sidecarRow: some View {
        let chatFont = look.font(size: ChatAppearancePrefs.size(fontSizeName),
                                design: ChatAppearancePrefs.design(fontDesignName))
        let hasAnswer = message.sidecarAnswer != nil
        return HStack {
            VStack(alignment: .leading, spacing: Space.xs) {
                HStack(spacing: 6) {
                    Image(systemName: "bolt.horizontal")
                        .font(.caption2)
                        .accessibilityHidden(true)
                    Text(message.sidecarAgent.isEmpty ? "Quick answer" : ChatAgentPrefs.label(message.sidecarAgent))
                        .font(ChatAppearancePrefs.chromeFont(10, weight: .semibold))
                    if !hasAnswer {
                        ProgressView().controlSize(.mini)
                            .accessibilityLabel("Answering")
                    }
                    Spacer(minLength: 0)
                }
                .foregroundStyle(.secondary)
                // The question. Audit #15: paste-sized questions fold.
                Text(String(DisplaySlice.head(message.text, cap: DisplaySlice.rowCap).shown)
                     + (message.text.count > DisplaySlice.rowCap ? " …" : ""))
                    .font(chatFont.italic())
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                // The answer (or, when sidecarError, the inline failure).
                if let answer = message.sidecarAnswer {
                    Divider().opacity(0.4)
                    if message.sidecarError {
                        Label(answer, systemImage: "exclamationmark.triangle")
                            .font(.caption)
                            .foregroundStyle(.orange)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    } else {
                        MarkdownText(text: answer, scale: ChatAppearancePrefs.chromeScale)
                            .font(chatFont)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        // The one honest signal: this answer never reached the
                        // running task, so nobody mistakes it for an instruction.
                        Text("Answered on the side; the running task didn't see this.")
                            .font(.caption2).foregroundStyle(.tertiary)
                    }
                }
                sidecarFooter
            }
            .padding(Space.md)
            .background(
                Color.gray.opacity(0.14),
                in: RoundedRectangle(cornerRadius: ChatAppearancePrefs.bubbleRadius))
            Spacer(minLength: 48)
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Sidecar question: \(message.text)"
            + (hasAnswer ? ". \(message.sidecarError ? "Error" : "Answer"): \(message.sidecarAnswer ?? "")"
               : ". Answering."))
    }

    // sidecarFooter: Copy the answer (when present) + a timestamp. Sidecar
    // answers are part of the transcript, so copy/reply must work on them.
    @ViewBuilder
    private var sidecarFooter: some View {
        HStack(spacing: 6) {
            if let answer = message.sidecarAnswer, !message.sidecarError {
                HStack(spacing: 2) {
                    actionBarButton("Copy answer", "doc.on.doc") { actions.copy(answer) }
                    actionBarButton("Reply", "arrowshape.turn.up.left") { actions.reply(answer) }
                    if let readAloud = actions.readAloud {
                        actionBarButton("Read answer aloud", "speaker.wave.2") {
                            readAloud(answer)
                        }
                    }
                }
                .opacity(0.5)
            }
            if message.timestamp != CommandemChat.ChatMessage.noTimestamp {
                Text(Self.chatTimestamp(message.timestamp))
                    .font(.caption2).foregroundStyle(metaColor)
            }
        }
        .padding(.horizontal, Space.xs)
    }

    // A resolved tool call: a compact header (name + input preview +
    // status) that expands to the result. Collapsed by default so a
    // huge tool output never floods the pane (the Go side already
    // caps the body; "expand" reveals up to that cap).
    private var toolRow: some View {
        let expanded = toolExpanded
        let hasResult = message.toolResult != nil
        // AskUserQuestion is auto-declined under Full-auto (no human to answer),
        // which returns an is_error tool_result. That's EXPECTED, not a failure,
        // so don't paint it alarm-red: treat a declined question as a neutral
        // "asked a question" (the agent just carried on). A question that WAS
        // answered (interactive) isn't an error and stays green.
        let declinedQuestion = message.toolName == "AskUserQuestion" && message.toolError
        // Neutral-vs-alarm (CLAUDE.md 2026-10-13 evidence note): an
        // ordinary non-zero exit or a missing PATH binary is not an
        // alarming failure -- see ChatMessage.isNeutralToolFailure.
        let neutralFailure = message.isNeutralToolFailure
        let showError = message.toolError && !declinedQuestion && !neutralFailure
        let agentRow = ToolFamily.agentSummary(name: message.toolName, input: message.toolInput)
        return VStack(alignment: .leading, spacing: Space.xs) {
            Button {
                actions.toggleTool(message.id)
            } label: {
                HStack(spacing: 6) {
                    // Colour layer, same tokens as the settled document: a
                    // family glyph in its hue (Balanced+), else the gear.
                    if let palette, look.colour.atLeast(.balanced),
                       let token = ToolFamily.of(message.toolName).token {
                        Text(ToolFamily.of(message.toolName).glyph)
                            .font(.caption).foregroundStyle(palette.swiftUI(token))
                    } else {
                        Image(systemName: "gearshape.2")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    // An agent start reads as ONE phrase, from the formatter the settled document uses
                    // ("Started agent: <description> (<type>)"), never the tool name beside raw JSON.
                    Text(agentRow.map { ChatMessageRow.toolInputPreview($0) } ?? message.toolName)
                        .font(ChatAppearancePrefs.chromeFont(12, weight: .semibold))
                        .lineLimit(1).truncationMode(.tail)
                    if !message.filePath.isEmpty {
                        // A file tool touched a real path: show the basename as a
                        // click-to-open link (opens the file in the editor)
                        // instead of a dead preview string. The parent Button
                        // still toggles the row; this inner button takes the tap
                        // for the path only (.borderless keeps them independent).
                        Button {
                            actions.openFile(message.filePath)
                        } label: {
                            HStack(spacing: 3) {
                                Image(systemName: "arrow.up.forward.square")
                                    .font(.system(size: 9))
                                Text((message.filePath as NSString).lastPathComponent)
                                    .lineLimit(1).truncationMode(.middle)
                            }
                            .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                            .foregroundStyle(Color.accentColor)
                        }
                        .buttonStyle(.borderless)
                        .help("Open \(message.filePath) in your editor")
                        .accessibilityLabel("Open file \((message.filePath as NSString).lastPathComponent)")
                    } else if agentRow == nil, !message.toolInput.isEmpty {
                        // CAP THE STRING, not just the lines.
                        //
                        // `lineLimit(1)` bounds how many lines are DRAWN; it
                        // does not bound the Text's ideal WIDTH, which stays
                        // the full string's. A long Bash command therefore
                        // demanded hundreds of points of width, pushed the row
                        // past the pane, and corrupted the pane's own width --
                        // the field bug (2026-08-21 screenshot) where a grep
                        // one-liner ran across the roadmap companion AND the
                        // composer stopped accepting input, because the
                        // composer had been pushed out of the usable area.
                        //
                        // The settled document has always capped this at 80
                        // chars (buildFragment); the LIVE row never did, which
                        // is why the bug only appeared mid-turn. Same idea, a
                        // little more generous, and middle-truncated in the
                        // STRING so the tail of a command stays readable.
                        Text(ChatMessageRow.toolInputPreview(message.toolInput))
                            .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.middle)
                            // Belt and braces: even the capped string must not
                            // dictate the row's width on a narrow pane.
                            .frame(maxWidth: 320, alignment: .leading)
                            .layoutPriority(-1)
                    }
                    Spacer()
                    if hasResult {
                        Group {
                            // A neutral failure (ordinary non-zero exit, or a
                            // missing PATH binary) is still a failure -- not
                            // the green checkmark a real success gets -- but
                            // not the red alarm either. A short "exit N"
                            // label in secondary styling says exactly what
                            // happened without crying wolf.
                            if neutralFailure {
                                Text(CommandemChat.ChatMessage.neutralLabel(failureKind: message.failureKind, text: message.toolResult))
                                    .font(.caption2.monospaced())
                                    .foregroundStyle(.secondary)
                            } else {
                                Image(systemName: declinedQuestion ? "questionmark.circle"
                                      : (showError ? "xmark.circle.fill" : "checkmark.circle"))
                                    .foregroundStyle(declinedQuestion ? Color.secondary
                                                     : (showError ? (look.colour != .off ? (palette?.swiftUI(.bad) ?? .red) : .red)
                                                                  : (look.colour != .off ? (palette?.swiftUI(.good) ?? .green) : .green)))
                                    .font(.caption)
                            }
                        }
                        .accessibilityLabel(declinedQuestion ? "Asked a question (auto-continued)"
                                            : (neutralFailure ? CommandemChat.ChatMessage.neutralLabel(failureKind: message.failureKind, text: message.toolResult)
                                               : (showError ? "Tool failed" : "Tool succeeded")))
                    } else {
                        ProgressView().controlSize(.mini)
                            .accessibilityLabel("Tool running")
                    }
                    Image(systemName: expanded ? "chevron.down" : "chevron.right")
                        .font(.caption2).foregroundStyle(.secondary)
                        .accessibilityHidden(true)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Tool: \(agentRow ?? message.toolName), \(hasResult ? (declinedQuestion ? "asked a question" : (neutralFailure ? CommandemChat.ChatMessage.neutralLabel(failureKind: message.failureKind, text: message.toolResult) : (showError ? "failed" : "succeeded"))) : "running")")
            .accessibilityHint(expanded ? "Collapse to hide output" : "Expand to show output")
            if expanded, message.toolResult != nil || !message.toolImages.isEmpty {
                ScrollView {
                    VStack(alignment: .leading, spacing: Space.sm) {
                        let displayText = Self.toolResultDisplayText(
                            message.toolResult ?? "", hasImages: !message.toolImages.isEmpty)
                        if !displayText.isEmpty {
                            Text(displayText)
                                .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                                .textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        } else if message.toolImages.isEmpty {
                            Text("(no output)")
                                .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                        }
                        ForEach(Array(message.toolImages.prefix(4))) { ref in
                            ToolResultImagePreview(reference: ref,
                                                   name: TranscriptMedia.toolImageName(readPath: message.filePath)) { url in
                                actions.openImage?(url)
                            }
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 360)  // bounded: text is 8KB and images are 4 x 8MB max Go-side
                .padding(Space.sm)
                .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                               in: RoundedRectangle(cornerRadius: Radius.sm))
            }
        }
        .padding(Space.sm)
        .background(
            (showError ? Color.red.opacity(0.06)
                : (Surface.elevated.color ?? Color.secondary.opacity(0.05))),
            in: RoundedRectangle(cornerRadius: Radius.md))
        .opacity(message.historical ? 0.85 : 1)
    }

    /// Remove only standalone compatibility markers once richer references are
    /// present. Literal prose containing "[image]" remains untouched.
    static func toolResultDisplayText(_ text: String, hasImages: Bool) -> String {
        guard hasImages else { return text }
        return text.split(separator: "\n", omittingEmptySubsequences: false)
            .filter { $0.trimmingCharacters(in: .whitespaces) != "[image]" }
            .joined(separator: "\n")
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// A user or assistant message in the live tail, drawn by the document builder.
    ///
    /// TRIGGER: re-audit 2026-11-13, 39-chatlook-blocks-live: the newest six messages were drawn by this
    /// row's SwiftUI markdown (grey code card, washed-out syntax ink, a raw "[!WARNING]", a different table,
    /// no palette), so every reply restyled once it aged into the document.
    /// MECHANISM: two body renderers. CHANGE: the header, bubble and body are ONE text view over the
    /// fragment `TranscriptDoc.messageFragment` returns, the function the document's build loop calls.
    /// What stays this row's own: the action bar and its menu, the queued dim, the accessibility label.
    /// One text view replaces the markdown view's stack of blocks; no row is added.
    private func documentRow(_ context: TranscriptFragmentHost.Single) -> some View {
        let isUser = message.role == "user"
        let presentation = ChatAutomaticReason.presentation(role: message.role, known: message.automaticReason,
            historical: message.historical, text: message.text)
        let rowLook = TranscriptRowLook.resolve(look: look, bubbleName: bubbleColorName,
                                                bodySize: ChatAppearancePrefs.size(fontSizeName),
                                                radius: ChatAppearancePrefs.bubbleRadius)
        var one = context
        one.expandedTool = toolExpanded
        return VStack(alignment: .leading, spacing: 0) {
            needsYouMarker
            TranscriptFragmentHost(messages: [message], fontSizeName: fontSizeName, fontDesignName: fontDesignName,
                                   bubbleColorName: bubbleColorName,
                                   expanded: toolExpanded ? [message.id] : [],
                                   onToggleFold: { _ in actions.toggleTool(message.id) },
                                   single: one,
                                   onToggleTool: { _ in actions.toggleTool(message.id) })
            // The action bar under the message, on the message's own side of the look's column.
            TranscriptLaneLayout(look: rowLook, isUser: false, constrained: false) {
                footer.fixedSize()
                    .frame(maxWidth: .infinity, alignment: (isUser && rowLook.userBubbled) ? .trailing : .leading)
            }
        }
        .opacity(message.queued ? 0.55 : 1)
        .contextMenu { menuItems }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(isUser ? (presentation.accessibilityCaption ?? presentation.caption ?? "You") : agentName): \(presentation.body)")
        .accessibilityHint(message.historical ? "Earlier message from history" : (message.queued ? "Queued, not yet sent" : ""))
        .tailSpaced(density: look.densityScale, underFragment: false)
    }

    // Apple-Messages-style bubbles: the user is a solid accent bubble
    // hard-right; claude a gray bubble hard-left; alignment + color
    // (not a label) carries "who said it". A small timestamp sits
    // under each, aligned to its side.
    private var bubbleRow: some View {
        let role = message.role
        let presentation = ChatAutomaticReason.presentation(role: message.role, known: message.automaticReason,
            historical: message.historical, text: message.text)
        let text = presentation.body
        let isUser = role == "user"
        let isSystem = role == "system"
        // Prefs-driven look: solid blue by default; font design/size
        // apply to prose (MarkdownText inherits the ambient font; code
        // blocks stay monospaced by their own design, which is correct).
        let chatFont = look.font(size: ChatAppearancePrefs.size(fontSizeName),
                                design: ChatAppearancePrefs.design(fontDesignName))
        let sentColor = ChatAppearancePrefs.color(bubbleColorName)
        let flat = bubbleColorName == "None"
        // Fold huge content by default (bounds the per-row layout cost that
        // makes big sessions lag). `shown` is the painted text; `text` stays
        // full for copy/select.
        let isLong = Self.shouldFold(text)
        let shown = (isLong && !toolExpanded) ? Self.foldedPreview(text) : text
        // A recognised operator note paints as a card (display only); the
        // document renderer makes the same decision via the same helper.
        let noteCard = OperatorNoteCard.card(for: message)
        // ONE resolved look, shared with the settled document (see
        // TranscriptRowLook): fill, width rule and label size cannot drift
        // between the renderers.
        let rowLook = TranscriptRowLook.resolve(look: look, bubbleName: bubbleColorName,
                                                bodySize: ChatAppearancePrefs.size(fontSizeName),
                                                radius: ChatAppearancePrefs.bubbleRadius)
        let userBubbled = isUser && rowLook.userBubbled
        let constrained = isUser ? rowLook.userBubbled : rowLook.agentLaneLimited
        let userColour = flat ? Color.accentColor : sentColor
        return TranscriptLaneLayout(look: rowLook, isUser: isUser, constrained: constrained) {
            VStack(alignment: userBubbled ? .trailing : .leading, spacing: 2) {
                needsYouMarker
                if noteCard == nil, showSenderHeader || (isUser && presentation.caption != nil) {
                    // A tinted dot + name, matching the document renderer. The
                    // 2pt VStack spacing plus this padding give a little more
                    // breathing room to the bubble than the doc's cramped gap.
                    HStack(spacing: 4) {
                        Circle()
                            .fill(senderDot(isUser: isUser, isSystem: isSystem, userColour: flat || !rowLook.userBubbled ? nil : sentColor))
                            .frame(width: 6, height: 6)
                        Text(isUser ? (presentation.caption ?? "You") : (isSystem ? "System" : agentName))
                            .font(.system(size: rowLook.labelSize, weight: .semibold))
                            .foregroundStyle(senderInk(isUser: isUser, isSystem: isSystem))
                    }
                    // Replayed history dims its HEADER only. The whole row at
                    // 0.55 took white-on-green to ~1.7:1; the body must stay
                    // readable and the "resumed session" divider already marks
                    // the boundary.
                    .opacity(message.historical ? Self.historicalHeaderOpacity : 1)
                    .padding(.bottom, 2)
                    .accessibilityHidden(true)
                }
                Group {
                    if let noteCard, isUser {
                        OperatorNoteCardView(
                            card: noteCard, sender: OperatorNoteSender.resolve(card: noteCard),
                            automaticCaption: noteCard.isSystem ? presentation.caption : nil,
                            timestamp: message.timestamp, expanded: toolExpanded,
                            bodySize: ChatAppearancePrefs.size(fontSizeName),
                            design: ChatAppearancePrefs.design(fontDesignName),
                            onToggle: { actions.toggleTool(message.id) },
                            onReply: { actions.copyToComposer(noteCard.replyDraft) },
                            onOpenTab: actions.openSenderTab,
                            onOpenPath: actions.openFile)
                    } else if isSystem {
                        Text(shown)
                            .textSelection(.enabled)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .padding(6)
                    } else if isUser {
                        MarkdownText(text: shown, scale: ChatAppearancePrefs.chromeScale,
                                     menu: { AnyView(self.menuItems) })
                            .font(chatFont)
                            .foregroundStyle(rowLook.userTextInverse ? Color.white : Color.primary)
                            .padding(EdgeInsets(top: Space.sm * look.densityScale, leading: Space.md,
                                                bottom: Space.sm * look.densityScale, trailing: Space.md))
                            .modifier(UserFillModifier(look: rowLook, colour: userColour))
                    } else {
                        MarkdownText(text: (isLong && !toolExpanded) ? shown
                                        : InferredSectionTitles.rewrite(
                                            InferredOptionChips.rewrite(shown, role: role), role: role),
                                     scale: ChatAppearancePrefs.chromeScale,
                                     menu: { AnyView(self.menuItems) },
                                     options: ChatOptionActions(
                                        load: actions.copyToComposer,
                                        selectionChanged: actions.onOptionsSelectionChanged),
                                     runInTerminal: actions.runInTerminal)
                            .font(chatFont)
                            .padding(EdgeInsets(top: Space.sm * look.densityScale, leading: Space.md,
                                                bottom: Space.sm * look.densityScale, trailing: Space.md))
                            .background(rowLook.agentSoft ? Color.gray.opacity(rowLook.agentFillAlpha) : Color.clear,
                                        in: RoundedRectangle(cornerRadius: ChatAppearancePrefs.bubbleRadius))
                    }
                }
                .contextMenu {
                    menuItems
                }
                // Sender rail (Balanced+, document looks): the same 3pt bar the
                // settled document draws, one overlay on this bubble only.
                .overlay(alignment: .leading) {
                    if let palette, look.colour.atLeast(.balanced), !rowLook.lane.bubbled, !isSystem,
                       !(isUser && rowLook.user != .plain) {
                        RoundedRectangle(cornerRadius: 1.5)
                            .fill(isUser ? AnyShapeStyle(palette.swiftUI(.you).opacity(0.9))
                                : ProviderIdentityPalette.identity(named: agentName) == .gemini
                                    ? ProviderIdentityPalette.fill("gemini", dark: palette.dark,
                                        level: look.colour, background: palette.background).style
                                    : AnyShapeStyle(palette.swiftUI(palette.agent(named: agentName)).opacity(0.55)))
                            .frame(width: 3)
                            .offset(x: -8)
                    }
                }
                if isLong, noteCard == nil {
                    Button(toolExpanded ? "Show less" : "Show full message") {
                        actions.toggleTool(message.id)
                    }
                    .font(.caption2)
                    .buttonStyle(.borderless)
                    .foregroundStyle(.secondary)
                }
            }
            // Cap the bubble column and give it a CONCRETE width so the
            // text inside (fixedSize horizontal:false) always has a bound
            // to wrap into. Without this, a USER bubble -- whose HStack is
            // `Spacer(); bubble` -- hit the SwiftUI leading-Spacer trap: the
            // spacer claims width first, the text is never proposed a bound,
            // so it stays one line and overflowed past the pane's right edge
            // (clipped). The assistant side (`bubble; Spacer()`) happened to
            // wrap, so the fix restores symmetry AND caps line length in a
            // very wide single-chat pane.
            .frame(maxWidth: constrained ? nil : .infinity,
                   alignment: userBubbled ? .trailing : .leading)
            // Dim replayed history (context, not the live thread) and
            // queued turns (held by the proxy, not sent yet) so both
            // read as "not the active conversation".
            .opacity(message.queued ? 0.55 : 1)
            .accessibilityElement(children: .combine)
            .accessibilityLabel("\(isUser ? (presentation.accessibilityCaption ?? presentation.caption ?? "You") : (isSystem ? "System" : agentName)): \(text)")
            .accessibilityHint(message.historical ? "Earlier message from history" : (message.queued ? "Queued, not yet sent" : ""))
            // The footer rides the CHILD (not the pane-wide row), so with a
            // centred column it stays under its own bubble.
            .padding(.bottom, footerReserve)
            .overlay(alignment: isUser ? .bottomTrailing : .bottomLeading) {
                // Its own natural size: under a very short bubble the overlay was proposed the bubble's
                // width, and the timestamp wrapped one character per line across the reply
                // (39-chatlook-blocks render, 2026-11-13).
                if !isSystem { footer.fixedSize() }
            }
        }
        // The footer (action bar + timestamp) is an OVERLAY, not a VStack
        // sibling (phase 146). As a sibling it participated in the bubble
        // column's size negotiation: ~15 layout nodes (two HStacks, four
        // padded button frames, the overflow menu) re-measured on every
        // candidate width the ancestor chain proposes -- and the wedge class
        // this campaign is closing is exactly that re-proposal recursion
        // (views=none, nested StackLayout sizeThatFits). An overlay's
        // secondary is measured against the already-chosen primary size, so
        // the footer no longer participates in the fan-out at all. The
        // bottom padding reserves its visual slot (the 2pt seam matches the
        // old VStack spacing); alignment keeps it under the message's own
        // side. System rows reserve nothing -- their footer renders nothing
        // (no bar, no timestamp), exactly as before.
    }

    /// Sender name ink: the palette's `you` / per-engine hue at Calm and up
    /// (AA, solved per appearance), else the original accent / primary.
    private func senderInk(isUser: Bool, isSystem: Bool) -> AnyShapeStyle {
        guard let palette, look.colour != .off, !isSystem else { return AnyShapeStyle(isUser ? Color.accentColor : Color.primary) }
        let normal = isUser ? palette.swiftUI(.you) : palette.swiftUI(palette.agent(named: agentName))
        return isUser ? AnyShapeStyle(normal) : ProviderIdentityPalette.textFill(agentName, dark: palette.dark,
            level: look.colour, background: palette.background, normal: normal).style
    }

    private func senderDot(isUser: Bool, isSystem: Bool, userColour: Color?) -> AnyShapeStyle {
        guard let palette, look.colour != .off, !isSystem else {
            return AnyShapeStyle(isUser ? (userColour ?? Color.accentColor) : Color.secondary)
        }
        if isUser { return AnyShapeStyle(userColour ?? palette.swiftUI(.you)) }
        guard ProviderIdentityPalette.identity(named: agentName) == .gemini else {
            return AnyShapeStyle(palette.swiftUI(palette.agent(named: agentName)))
        }
        return ProviderIdentityPalette.fill("gemini", dark: palette.dark,
            level: look.colour, background: palette.background).style
    }

    /// Metadata ink at AA contrast. `.secondary` is 5.7:1 on dark but 3.98:1 on
    /// white (fails); the palette's meta token is solved per appearance.
    private var metaColor: Color { palette?.swiftUI(.meta) ?? Color.secondary }

    // The reserved height for the overlaid footer: the action bar's padded
    // hit frame plus the 2pt seam the old VStack spacing provided. Density-
    // scaled with the bar itself so the reserve never clips it.
    private var footerReserve: CGFloat {
        message.role == "system" ? 0 : actionHitSize + 2
    }

    // Both context-menu renderers and the deferred ellipsis use one typed
    // action list. Only the known speech-role admission difference varies by
    // entry point; canonical callback values are dispatched in one place.
    private var messageMenuSnapshot: ChatMessageMenu.Snapshot {
        .init(role: message.role, busy: busy, userIndex: userIndex,
              contextTurn: contextTurn, actions: actions, attentionFlagged: needsYou)
    }

    private func messageMenuEntries(for entryPoint: ChatMessageMenu.EntryPoint)
        -> [ContextMenuEntry<ChatMessageMenu.Action>] {
        ChatMessageMenu.entries(snapshot: messageMenuSnapshot, entryPoint: entryPoint,
                                dispatch: performMessageMenuAction)
    }

    private func performMessageMenuAction(_ action: ChatMessageMenu.Action) {
        ChatMessageMenu.perform(action, message: message, contextTurn: contextTurn, actions: actions)
    }

    private var menuItems: some View {
        ContextMenuItems(entries: messageMenuEntries(for: .contextMenu))
    }

    /// The same marker the document paints on the flagged turn: an orange
    /// "Needs you" pill and, when attention feedback is wired, "Not for me".
    @ViewBuilder
    private var needsYouMarker: some View {
        if needsYou, message.role == "assistant" {
            HStack(spacing: 4) {
                Text("Needs you")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(.white)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 1)
                    .background(Color(nsColor: .systemOrange), in: Capsule())
                    .accessibilityIdentifier("chat.needsYou.pill")
                if actions.attentionFeedback != nil {
                    Button("Not for me") { performMessageMenuAction(.notForMe) }
                        .font(.system(size: 10, weight: .medium))
                        .buttonStyle(.plain)
                        .foregroundStyle(Color(nsColor: .systemOrange))
                        .accessibilityLabel("Not for me")
                }
            }
            .padding(.bottom, 2)
        }
    }

    // footer is the row under a bubble: an ALWAYS-VISIBLE action bar
    // (Claude-chat style -- Copy / Reply / a primary action as distinct icon
    // buttons, plus an overflow menu) and the timestamp. Deliberately NOT
    // hover-gated: a shared hovered-message @State forced every row in the
    // message ForEach to re-evaluate on each hover, and an implicit
    // .animation(value:) on that, inside a recycling LazyVStack, self-
    // perpetuated into a 100%-CPU render storm when scrolling chat history with
    // several chats live. A fixed low opacity keeps the bar quiet-but-visible
    // with ZERO per-hover invalidation.
    @ViewBuilder
    private var footer: some View {
        let isSystem = message.role == "system"
        let isUser = message.role == "user"
        HStack(spacing: 6) {
            if !isSystem {
                // Spacing 2, not Space.sm: each control now carries its own
                // padded hit frame (see actionBarButton), so the visual gap
                // between glyphs comes mostly from the padding -- a 2pt seam
                // keeps adjacent hit areas from merging without doubling up.
                HStack(spacing: 2) {
                    actionBarButton("Copy", "doc.on.doc") { performMessageMenuAction(.copy) }
                    actionBarButton("Reply", "arrowshape.turn.up.left") { performMessageMenuAction(.reply) }
                    if isUser {
                        if contextTurn != nil, actions.openContext != nil {
                            actionBarButton("What did the model get?", "books.vertical") {
                                performMessageMenuAction(.inspectContext)
                            }
                        }
                        if userIndex != nil, !busy {
                            actionBarButton("Edit & rewind to here", "pencil") {
                                performMessageMenuAction(.editRewind)
                            }
                        }
                    } else {
                        actionBarButton("Retry", "arrow.clockwise") { performMessageMenuAction(.retry) }
                    }
                    if let attention = ChatMessageMenu.attentionAction(
                        role: message.role, flagged: needsYou, wired: actions.attentionFeedback != nil) {
                        let icon = attention.action == .notForMe ? "bell.slash" : "exclamationmark.bubble"
                        actionBarButton(attention.title, icon) {
                            performMessageMenuAction(attention.action)
                        }
                    }
                    // DEFERRED, not a SwiftUI Menu: one of these renders per
                    // painted row, and a Menu is an eager AppKitPopUpAdaptor
                    // whose item list re-materializes (with per-item AX text
                    // resolution) on every subtree update -- multiplied by
                    // every visible row of a streaming transcript (the
                    // 2026-08-12 16:46Z field wedge's pop-up branches).
                    // While closed this is ONE NSButton per row; the items
                    // build at click time from the same live-state closures.
                    DeferredMenu(symbolName: "ellipsis",
                                 accessibilityLabel: "More actions",
                                 tint: .secondaryLabelColor) {
                        ContextMenuPresentation.deferredItems(messageMenuEntries(for: .moreActions))
                    }
                    .frame(width: actionHitSize, height: actionHitSize)
                    .help("More actions")
                }
                .opacity(0.5)
            }
            if let docContext, message.steering || (message.queued && docContext.headerShown)
                || (!message.queued && docContext.headerShowsStamp) {
                // The document-built header above already carries this (steering, queued, or the time).
                EmptyView()
            } else if message.steering {
                // Phase 29: this send-while-busy message was DELIVERED INTO
                // the running turn (steering), not held. A subtle bolt +
                // accent "steering" caption, distinct from the muted grey
                // "queued". Clears when the turn's result consumes it.
                Label("steering", systemImage: "bolt.horizontal.fill")
                    .font(.caption2.weight(.medium))
                    .foregroundStyle(Color.accentColor)
                    .help("Delivered into the running turn (steering), not queued.")
                    .accessibilityLabel("Delivered mid-turn, steering the running reply")
            } else if message.notSent {
                HStack(spacing: 6) {
                    Label("Not sent", systemImage: "exclamationmark.circle")
                        .font(.caption2.weight(.medium))
                        .foregroundStyle(StatusPalette.warn)
                    Button("Send") {
                        if let sendUnsent = actions.sendUnsent {
                            sendUnsent(message.id)
                        } else {
                            actions.resend(ChatAutomaticReason.payloadBody(message.text, known: message.automaticReason))
                        }
                    }
                    .font(.caption2.weight(.semibold))
                    .buttonStyle(.borderless)
                    .foregroundStyle(Color.accentColor)
                    .accessibilityLabel("Send held message")
                }
            } else if message.queued {
                Label("queued", systemImage: "clock")
                    .font(.caption2).foregroundStyle(.secondary)
            } else if !isSystem, message.timestamp != CommandemChat.ChatMessage.noTimestamp {
                Text(Self.chatTimestamp(message.timestamp))
                    .font(.caption2).foregroundStyle(metaColor)
            }
            // The same quiet chip the settled document shows, in this row's
            // existing caption line. Hover says why; a click opens the setting.
            if isUser, let label = message.privacyLabel {
                Text(label.chipText)
                    .font(.caption2).foregroundStyle(metaColor)
                    .underline(pattern: .dot, color: .secondary.opacity(0.6))
                    .help(label.explanation)
                    .accessibilityLabel(label.chipText)
                    .accessibilityHint("Opens \(ChatPrivacyLabel.settingsPath)")
                    .accessibilityIdentifier("chat.privacy.label")
                    .onTapGesture {
                        NotificationCenter.default.post(name: ChatPrivacyLabel.openSettingsNotification, object: nil)
                    }
            }
        }
        .padding(.horizontal, Space.xs)
    }

    // Message-action control geometry: a ~13pt glyph (at Regular density)
    // inside a ~24pt padded hit frame, both density- AND zoom-scaled (the
    // glyph rides chromeFont so the whole pane zooms together). The old bar
    // was bare .caption glyphs (~10pt) whose hit area was the glyph bounds --
    // the owner's "buttons over chat messages are too small". contentShape
    // makes the padding clickable. Computed from the threaded densityName
    // value, never a body-time pref read (the Equatable contract).
    private var actionGlyphSize: CGFloat {
        ControlDensityPrefs.scaled(13, for: densityName)
    }
    private var actionHitSize: CGFloat {
        ControlDensityPrefs.scaled(24, for: densityName)
    }

    // actionBarButton is one visible icon action in the message action bar.
    private func actionBarButton(_ label: String, _ icon: String,
                                 _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: icon)
                .font(ChatAppearancePrefs.chromeFont(actionGlyphSize))
                .frame(width: actionHitSize, height: actionHitSize)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(.secondary)
        .help(label)
        .accessibilityLabel(label)
    }

    // Short time for same-day messages, abbreviated date+time for
    // older (resumed transcripts span days). Internal: the TextKit settled
    // document (TranscriptDoc) renders the same stamps.
    static func chatTimestamp(_ d: Date) -> String {
        if d == CommandemChat.ChatMessage.noTimestamp { return "" } // no recorded time: show none
        return Calendar.current.isDateInToday(d)
            ? d.formatted(date: .omitted, time: .shortened)
            : d.formatted(date: .abbreviated, time: .shortened)
    }
}

// Live reasoning - distinct dimmed/italic block so the user plainly sees
// the command IS being processed (not the final answer). Equatable so a
// streaming-text delta doesn't re-render it (and vice versa).
// LiveTextCap bounds what the LIVE streaming/thinking views LAY OUT. The
// settled transcript already folds rows past contentFoldThreshold, but the
// live bubble rendered chat.streaming UNBOUNDED -- one Text SwiftUI re-lays
// out in FULL on every coalesced flush, under the detail split's
// GeometryReader proposal fan-out. A long agent reply therefore wedged main
// for seconds-to-tens-of-seconds mid-turn (the 2026-07-26T23:20 freeze +
// auto-restart: 1,328/1,337 samples inside ONE flushTransactions, the
// GeometryReader->StackLayout->FlexFrame signature of the Files-preview
// hang, pane=detail:Chat). Doctrine: a stream cap is a LAYOUT budget --
// the user watches the leading edge anyway, and the full text lands
// (foldable) when the message settles.
enum LiveTextCap {
    static let cap = 6000
    /// tail returns the last `cap` characters snapped forward to a line
    /// boundary, plus how many characters were hidden. Pure, for tests.
    static func tail(_ s: String, cap: Int = cap) -> (shown: Substring, hidden: Int) {
        guard s.count > cap else { return (Substring(s), 0) }
        var slice = s.suffix(cap)
        if let nl = slice.firstIndex(of: "\n"), slice.index(after: nl) < slice.endIndex {
            slice = slice[slice.index(after: nl)...]
        }
        return (slice, s.count - slice.count)
    }
}

/// Shared presentation contract for live and settled reasoning rows. Thinking
/// is intentionally italic rather than a miniature Markdown document. Codex
/// exposes consecutive progress updates as separate, fully bold Markdown
/// paragraphs; after removing the markers those used to look like unrelated
/// prose. Preserve that provider-authored structure as a compact bullet list,
/// while a single summary stays prose. Stored transcripts remain byte-exact,
/// existing lists and fenced code stay intact, and unmatched/literal stars
/// remain visible.
enum ThinkingPresentation {
    static let title = "Thinking"

    static func text(_ text: String) -> String {
        let paragraphs = text.components(separatedBy: "\n\n")
        if paragraphs.count > 1 {
            let summaries = paragraphs.compactMap(completeStrongSummary)
            if summaries.count == paragraphs.count {
                return summaries.map { "• \($0)" }.joined(separator: "\n")
            }
        }

        var insideFence: Character?
        return text.split(separator: "\n", omittingEmptySubsequences: false).map { rawLine in
            let line = String(rawLine)
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if let fence = fenceMarker(trimmed), insideFence == nil || insideFence == fence {
                insideFence = insideFence == nil ? fence : nil
                return line
            }
            guard insideFence == nil else { return line }
            return stripStrongMarkers(line)
        }.joined(separator: "\n")
    }

    private static func completeStrongSummary(_ paragraph: String) -> String? {
        guard !paragraph.contains("\n"),
              paragraph.hasPrefix("**"), paragraph.hasSuffix("**"),
              paragraph.count > 4 else { return nil }
        let inner = String(paragraph.dropFirst(2).dropLast(2))
        guard inner.first?.isWhitespace == false,
              inner.last?.isWhitespace == false else { return nil }
        return inner
    }

    private static func stripStrongMarkers(_ line: String) -> String {
        line.replacingOccurrences(
            of: #"\*\*(?=\S)(.+?)(?<=\S)\*\*"#,
            with: "$1",
            options: .regularExpression
        )
    }

    private static func fenceMarker(_ trimmedLine: String) -> Character? {
        if trimmedLine.hasPrefix("```") { return "`" }
        if trimmedLine.hasPrefix("~~~") { return "~" }
        return nil
    }
}

struct ChatThinkingIndicator: View, Equatable {
    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.text == rhs.text && lhs.provider == rhs.provider
    }
    @Environment(\.chatAgentName) private var agentName
    let text: String
    let provider: String

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Label(ThinkingPresentation.title, systemImage: "brain")
                .font(.caption2)
                .foregroundStyle(.secondary)
            let readable = CommandemChat.readableThinkingText(text, provider: provider)
            let t = LiveTextCap.tail(ThinkingPresentation.text(readable))
            if t.hidden > 0 {
                Text("… earlier thinking hidden (\(t.hidden) chars)")
                    .font(.caption2).foregroundStyle(.tertiary)
            }
            Text(t.shown)
                .font(.caption).italic()
                .foregroundStyle(.secondary)
                .textSelection(.enabled)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(10)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.08))
        .clipShape(RoundedRectangle(cornerRadius: Radius.lg))
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(agentName) is thinking")
    }
}

/// The live assistant tail, styled as a SETTLED assistant turn (document-seam
/// polish #1). The settled document renders an assistant message as BARE page
/// text -- an optional "\u{25CF} Claude" header, then the body, NO bubble
/// (BubbleDecoration fill: .clear in buildFragment) -- but this view drew a
/// gray rounded bubble, so every reply visibly changed chrome the instant it
/// settled: the bubble vanished, a header appeared, and the wrap width shifted
/// (the old 560pt cap matched the RETIRED SwiftUI rows, not the doc's
/// full-width-minus-tailIndent). Chrome now matches the doc exactly: the same
/// header treatment (dot at bodySize-5 systemGray + semibold name at
/// bodySize-2, 7pt of air -- buildFragment's values), bare text, natural
/// alignment, and the doc's own trailing inset (TranscriptDoc.bubbleInset).
///
/// Deliberately STILL plain Text -- no markdown parse while tokens arrive at
/// flush rate (the documented per-flush cost choice; the full MarkdownText
/// render happens once at commit). So the one remaining, disclosed seam is
/// content FORMATTING (fences/bold materialize at settle), not chrome.
/// Structurally CHEAPER than before: the background fill + clip shape are
/// gone and the header is constant across flushes. Equatable so a
/// thinking-only delta (or any other transcript change) skips it.
struct ChatStreamingBubble: View, Equatable {
    @Environment(\.transcriptLook) private var look
    /// The sender dot and name take the palette's engine hue, like the document's header (nil = colour off).
    @Environment(\.transcriptPalette) private var palette
    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.text == rhs.text && lhs.fontDesignName == rhs.fontDesignName
            && lhs.fontSizeName == rhs.fontSizeName && lhs.groupedWithPrevious == rhs.groupedWithPrevious
            && lhs.flat == rhs.flat
    }
    @Environment(\.chatAgentName) private var agentName
    let text: String
    let fontDesignName: String
    let fontSizeName: String
    /// Suppress the header when the previous settled message is also an
    /// assistant turn -- the doc's grouped-turn rule, so a continuation
    /// doesn't repeat "Claude" mid-conversation.
    var groupedWithPrevious: Bool = false
    // Capture this preference as a value so the Equatable gate sees a style
    // change even when the current streaming text and font are unchanged.
    var flat: Bool = ChatAppearancePrefs.flat

    /// The engine hue the document's header uses, or nil with the colour layer off.
    static func senderColour(_ palette: TranscriptPalette?, look: TranscriptLookPrefs.Values, agent: String) -> Color? {
        guard let palette, look.colour != .off else { return nil }
        return palette.swiftUI(palette.agent(named: agent))
    }

    private func liveSenderStyle(normal: Color, text: Bool) -> AnyShapeStyle {
        let prior = Self.senderColour(palette, look: look, agent: agentName) ?? normal
        guard let palette, look.colour != .off,
              ProviderIdentityPalette.identity(named: agentName) == .gemini else { return AnyShapeStyle(prior) }
        return text ? ProviderIdentityPalette.textFill(agentName, dark: palette.dark,
            level: look.colour, background: palette.background, normal: prior).style
            : ProviderIdentityPalette.fill("gemini", dark: palette.dark, level: look.colour,
                background: palette.background).style
    }

    var body: some View {
        let size = ChatAppearancePrefs.size(fontSizeName)
        let chatFont = look.font(size: size,
                                design: ChatAppearancePrefs.design(fontDesignName))
        let t = LiveTextCap.tail(text)
        return HStack(alignment: .top, spacing: 0) {
            VStack(alignment: .leading, spacing: 7) {
                if !groupedWithPrevious, ChatAppearancePrefs.showSender {
                    HStack(spacing: 4) {
                        Text("\u{25CF}")
                            .font(.system(size: max(size - 5, 7)))
                            .foregroundStyle(liveSenderStyle(normal: Color(nsColor: .systemGray), text: false))
                        Text(agentName)
                            .font(.system(size: max(size - 2, 10), weight: .semibold))
                            .foregroundStyle(liveSenderStyle(normal: Color(nsColor: .labelColor), text: true))
                    }
                    .accessibilityHidden(true)
                }
                if t.hidden > 0 {
                    Text("… streaming (\(t.hidden) earlier chars land when the reply completes)")
                        .font(.caption2).foregroundStyle(.tertiary)
                }
                Text(t.shown)
                    .lineSpacing(look.lineSpacingPoints)
                    .font(chatFont)
                    .textSelection(.enabled)
            }
            // The settled doc constrains assistant text with a trailing
            // tailIndent of bubbleInset (12pt for flat text); mirror it so
            // the wrap width stays the same when the reply settles.
            Spacer(minLength: flat ? 12 : TranscriptDoc.bubbleInset)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

// ChatTranscriptView is the transcript LIST boundary: the ScrollViewReader +
// ForEach over the displayed messages + the scroll/throttle logic, extracted
// from ChatPaneView's body so composer keystrokes don't even rebuild the
// ForEach's row values. It observes the chat object directly (a
// message/streaming publish re-evaluates THIS body, where the Equatable rows
// then skip everything that didn't change), while parent-driven re-renders
// are gated by `==` below.
//
// `==` compares the parent-owned VALUE inputs only. Chat-owned data
// (messages/streaming/thinking/busy/loading) is deliberately NOT compared:
// those updates arrive through the @ObservedObject subscription, which
// invalidates this view directly regardless of the parent. The chat is
// compared by OBJECT IDENTITY so a registry swap (stop + revisit creates a
// fresh CommandemChat) re-installs the view -- and with it fresh action
// closures. The closures are excluded for the same reason as
// ChatMessageRow's (documented there).
// ChatTodoPanel renders a Claude TodoWrite tool call as the agent's live PLAN:
// a checklist with per-item status (done / in-progress / to-do), matching the
// Claude-Code plan panel. The tool input is {"todos":[{content,status,
// activeForm}]}. Decode is tolerant -- a shape it can't parse falls back to a
// one-line marker, never a crash or a raw JSON dump.
struct ChatTodoPanel: View {
    let input: String

    private struct Todo: Decodable {
        let content: String
        let status: String
        var activeForm: String?
    }
    private struct Wrapper: Decodable { let todos: [Todo] }

    private var todos: [Todo] {
        guard let data = input.data(using: .utf8),
              let w = try? JSONDecoder().decode(Wrapper.self, from: data)
        else { return [] }
        return w.todos
    }

    private func glyph(_ status: String) -> (String, Color) {
        switch status {
        case "completed": return ("checkmark.circle.fill", StatusPalette.good)
        case "in_progress": return ("circle.lefthalf.filled", StatusPalette.info)
        default: return ("circle", .secondary) // pending
        }
    }

    var body: some View {
        let ts = todos
        if ts.isEmpty {
            // Unparseable / empty -> a quiet marker (never the raw JSON).
            Label("Updated plan", systemImage: "checklist")
                .font(.caption2).foregroundStyle(.secondary)
                .padding(.vertical, 2)
        } else {
            let done = ts.filter { $0.status == "completed" }.count
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    Image(systemName: "checklist").font(.caption).foregroundStyle(.secondary)
                    Text("Plan").font(ChatAppearancePrefs.chromeFont(12, weight: .semibold))
                    Text("\(done)/\(ts.count)").font(.caption2).foregroundStyle(.secondary)
                    Spacer(minLength: 2)
                }
                ForEach(ts.indices, id: \.self) { i in
                    let t = ts[i]
                    let g = glyph(t.status)
                    // .top, not .firstTextBaseline: same layout-cliff as the
                    // markdown list (baseline over wrapping text -> StackLayout
                    // resize loop). This plan panel also renders in the
                    // transcript, so it shares the hazard.
                    HStack(alignment: .top, spacing: 6) {
                        Image(systemName: g.0).font(.caption2).foregroundStyle(g.1)
                        // Show the present-tense activeForm for the in-progress
                        // item (what claude is doing NOW), the content otherwise.
                        Text(t.status == "in_progress" ? (t.activeForm ?? t.content) : t.content)
                            .font(.caption)
                            .strikethrough(t.status == "completed")
                            .foregroundStyle(t.status == "completed" ? .secondary : .primary)
                            .fontWeight(t.status == "in_progress" ? .semibold : .regular)
                        Spacer(minLength: 2)
                    }
                }
            }
            .padding(Space.sm)
            .frame(maxWidth: .infinity, alignment: .leading)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                           in: RoundedRectangle(cornerRadius: Radius.sm))
            .overlay(RoundedRectangle(cornerRadius: Radius.sm)
                .strokeBorder(StatusPalette.info.opacity(0.18), lineWidth: 1))
            .accessibilityElement(children: .combine)
            .accessibilityLabel("Plan, \(done) of \(ts.count) done")
        }
    }
}


struct ChatTranscriptView: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    @Environment(\.transcriptLook) private var look
    @Environment(\.transcriptPalette) private var palette
    @Environment(\.chatHistoryContextMenuRoutes) private var chatHistoryContextMenuRoutes
    @AppStorage(ChatAutoScrollPrefs.key) private var autoScrollMode = ChatAutoScrollPrefs.defaultMode
    let project: String
    var chat: CommandemChat
    let bubbleColorName: String
    let fontDesignName: String
    let fontSizeName: String
    // Control density, threaded through to each row (see ChatMessageRow's
    // densityName). Defaulted so non-pane call sites stay valid.
    var densityName: String = ControlDensityPrefs.defaultName
    // Sender-name header pref, threaded from the pane so a toggle flows in as a
    // data change -- and so the SwiftUI live rows honor it EXACTLY like the
    // document renderer (the fix for names on old messages but not the newest).
    // Defaulted so snapshot/test call sites stay valid.
    var showSender: Bool = true
    let showAllHistory: Bool
    /// Extra messages pulled in by scrolling up (infinite scroll). Owned by the
    /// pane so it survives a transcript re-render; only ever grows.
    var historyExtra: Int = 0
    var onLoadMoreHistory: (() -> Void)?
    let expandedTools: Set<UUID>
    let findScrollTarget: UUID?
    // Whether the pane is resuming a prior session (drives the loading
    // overlay's wording; was `effectiveResume != nil` inline).
    let isResume: Bool
    let onShowAllHistory: () -> Void
    let actions: ChatRowActions
    /// The message the Needs you pill sits on in this chat. nil hides it.
    /// Part of == so a marker change redraws the flagged row and the settled document.
    var needsYouMessage: UUID? = nil
    // One shared navigation reference arrives from FIRST mount; nil preserves
    // inert/default callers. These are references, not body-time owner reads.
    var history: ChatHistoryPresentation? = nil
    var navigation: ChatHistoryNavigationGate? = nil

    static func == (l: ChatTranscriptView, r: ChatTranscriptView) -> Bool {
        l.project == r.project
            && l.chat === r.chat
            && l.bubbleColorName == r.bubbleColorName
            && l.fontDesignName == r.fontDesignName
            && l.fontSizeName == r.fontSizeName
            && l.densityName == r.densityName
            && l.showSender == r.showSender
            && l.showAllHistory == r.showAllHistory
            && l.historyExtra == r.historyExtra
            && l.expandedTools == r.expandedTools
            && l.findScrollTarget == r.findScrollTarget
            && l.isResume == r.isResume
            && l.needsYouMessage == r.needsYouMessage
            && l.history === r.history
            && l.navigation === r.navigation
    }

    // showAllHistory clamps the painted transcript to the last maxVisibleCount
    // messages by default; the banner expands to all. Shared statics so
    // ChatPaneView's find-in-chat sees the SAME clamp.
    //
    // This caps the TOTAL count, not just the historical prefix (the old
    // behavior). A huge session -- resumed OR a long ACTIVE conversation --
    // otherwise lays out every row: SwiftUI's LazyVStack can't stay lazy because
    // the transcript scrolls to the last message on load, forcing top-to-bottom
    // layout. Cutting the count is what wins the perf. claude keeps full
    // server-side context; this is display-only.
    static let maxVisibleCount = 60

    // At/above this displayed-message count the jump-to-latest pill is shown
    // unconditionally (the atBottom sentinel is unreliable under the forced
    // full layout -- see the overlay). ~a screenful, so short chats that
    // don't scroll don't get a redundant button.
    private var strictSeededCapture: Bool {
        #if DEBUG
        return LiveSnapshot.seededHistoryCaptureEnabled
        #else
        return false
        #endif
    }
    static let jumpButtonMinMessages = 12
    static func showsLatestPill(browsing: Bool, neverAutoScroll: Bool,
                                messageCount: Int, atBottom: Bool, captureOnly: Bool = false) -> Bool {
        !captureOnly && !browsing && ((neverAutoScroll && messageCount > 0)
            || !atBottom || messageCount >= jumpButtonMinMessages)
    }


    /// Layout budget for the painted window, in the cost units rowCost returns.
    ///
    /// maxVisibleCount alone counts ROWS, and a row is not a fixed cost: 60
    /// one-line bubbles lay out for free, while 60 markdown replies -- each
    /// expanding into list items, table rows and code lines, ~14 nested
    /// containers apiece -- wedge main for 5.5s. That is the 2026-08-11
    /// detail:Chat freeze, whose sample showed views=none with ~905
    /// StackLayout and ~835 explicitAlignment frames: pure layout of an
    /// already-built tree, no body evals at all.
    ///
    /// MEASURED, not guessed. Once the soak was taught to seed field-shaped
    /// transcripts, 60 heavy rows FAIL (HANG + auto-restart) and 25 heavy rows
    /// PASS at otherwise identical load. So the real budget is layout COST, not
    /// row count -- the same correction the Diff pane needed when its line cap
    /// turned out to be a byte problem. Calibrated with headroom under the
    /// measured failure point: a heavy row costs ~1.3k, so this admits ~25 of
    /// them, while ordinary one-line messages still show the full 60.
    // STOPGAP at 16k (was 34k), 2026-08-12: the depth class (phase 146)
    // wedges a fresh process within minutes of mounting a heavy resumed
    // transcript -- a LIVE sample during user-reported lag put main ~78%
    // inside one RootGeometry -> nested StackLayout re-proposal of the
    // painted rows. Depth x rows is superlinear, so halving the painted
    // heavy rows (~25 -> ~12) buys back well over half the cost; light
    // transcripts still paint the full 60 (a short row costs ~tens of
    // units against this budget). Restore toward 34k only after the
    // phase-146 row-flattening ships and the gate proves the depth gone.
    // 8k (2026-08-12, second cut in one day): 16k still painted ~12 of the
    // heaviest field rows (table+code+list markdown from a 270MB resumed
    // session) and the pane re-wedged within 5 minutes of a fresh launch --
    // live-sampled both times, pure StackLayout depth churn. ~5-6 such rows
    // is what current row DEPTH affords. This is TRIAGE: the budget shrinks
    // until the phase-146 flattening removes the per-row depth, then it
    // grows back. Light transcripts still paint the full 60-row window.
    // 12k, not 8k: the first triage cut went to 8k and the budget's own
    // guard test refused it (4 heavy rows visible = a gutted transcript).
    // The floor encodes a promise to the user; the wedge does not get to
    // override it. 12k is the deepest cut the guard admits.
    // HELD at 12k after the phase-146 flattening (2026-08-12), stated
    // honestly: with the row flattening in, the fat-title roadmap soak
    // passed 3/3 at a 34k budget -- but the SAME gate also passed at 34k
    // WITHOUT the flattening on that machine/day, so the gate cannot
    // prove the depth class is gone at the higher budget; only the
    // owner's field workload (the 270MB resumed session) can. The
    // release bar already sequences the 12k -> 34k restoration AFTER the
    // quiet week, so that is where it stays. The 3/3-at-34k result is
    // recorded as evidence FOR that restoration, not as the restoration.
    // DEV MEASUREMENT KNOB (default unchanged at 12k, so the guard test and
    // shipped behavior are untouched): COMMANDEM_LAYOUT_BUDGET overrides the
    // budget for a harness run. This is the ONLY knob that bounds SUSTAINED
    // painted rows -- COMMANDEM_SOAK_SEED_ROWS sets the transcript's STARTING
    // length, which the soak's own churn then refills, so a seed sweep cannot
    // measure content scale (learned the hard way, 2026-08-14: a 60/30/15/5/1
    // seed sweep came back perfectly flat because every level converged to the
    // same budget-clamped painted window).
    static let layoutBudget = Int(
        ProcessInfo.processInfo.environment["COMMANDEM_LAYOUT_BUDGET"] ?? "") ?? 12_000

    /// Bound on how much of a message rowCost inspects. Without it, a 256KB
    /// tool dump would be rescanned on every transcript render -- trading a
    /// layout wedge for a scanning one.
    static let costScanCap = 8_000

    /// Approximate what a row costs SwiftUI's layout pass. Bytes carry the text
    /// measurement; newlines carry the STRUCTURE, since MarkdownText turns each
    /// block into its own container, and containers are what the wedge was made
    /// of. utf8.count is O(1); String.count would not be.
    static func rowCost(_ m: CommandemChat.ChatMessage) -> Int {
        let utf8 = m.text.utf8
        let bytes = utf8.count
        var lines = 0
        for c in utf8.prefix(costScanCap) where c == UInt8(ascii: "\n") { lines += 1 }
        return bytes + 40 * lines
    }

    /// visibleCount walks BACK from the newest message, admitting rows until it
    /// hits either the row ceiling or the layout budget. At least one row is
    /// always admitted, so a single enormous message still renders -- its own
    /// content fold is what bounds that case.
    static func visibleCount(_ messages: [CommandemChat.ChatMessage], compactSavedActivities: Bool = true) -> Int {
        if compactSavedActivities, messages.contains(where: { SavedHistoryReadingUnits.activity($0) != nil }) {
            let entries = messages.map { HistoryReadingWindow.Entry(id: $0.id, cost: rowCost($0), activity: SavedHistoryReadingUnits.activity($0)) }
            if let range = SavedHistoryReadingUnits.window(entries, newest: true, unitLimit: maxVisibleCount, budget: layoutBudget) { return range.count }
        }
        var budget = layoutBudget
        var n = 0
        for m in messages.reversed() {
            if n >= maxVisibleCount { break }
            budget -= rowCost(m)
            if budget < 0 && n > 0 { break }
            n += 1
        }
        return max(1, n)
    }

    /// How many more messages one scroll-to-top pulls in.
    ///
    /// INFINITE SCROLL, and it is safe here for a reason that did not hold
    /// before: the settled transcript is now ONE TextKit document, where more
    /// content is linear typesetting, not another N nested SwiftUI rows
    /// re-proposed by the layout system. The budget above exists for the row
    /// world and still governs the FIRST window (and the live tail, which
    /// stays SwiftUI). Growth on top of it is document-only -- older messages
    /// are settled by definition -- which is why loadMore is wired to the
    /// AppKit renderer and the SwiftUI path keeps the banner.
    static let historyPageSize = 40

    /// The painted window, widened by however many pages the reader has pulled
    /// in. `extra` only ever grows, so a scroll-up can never repaint fewer
    /// messages than are already on screen (which would yank the view).
    static func windowCount(_ messages: [CommandemChat.ChatMessage],
                            extra: Int, compactSavedActivities: Bool = true) -> Int {
        if extra > 0, compactSavedActivities, messages.contains(where: { SavedHistoryReadingUnits.activity($0) != nil }) {
            let entries = messages.map { HistoryReadingWindow.Entry(id: $0.id, cost: rowCost($0), activity: SavedHistoryReadingUnits.activity($0)) }
            if let range = SavedHistoryReadingUnits.window(entries, newest: true,
                unitLimit: maxVisibleCount + extra, budget: layoutBudget) { return range.count }
        }
        return min(messages.count, visibleCount(messages, compactSavedActivities: compactSavedActivities) + max(0, extra))
    }

    static func hiddenHistoryCount(messages: [CommandemChat.ChatMessage],
                                   showAll: Bool, extra: Int = 0) -> Int {
        if showAll { return 0 }
        return max(0, messages.count - windowCount(messages, extra: extra))
    }

    // displayedMessages is the slice actually painted: the last maxVisibleCount
    // messages by default (the banner shows the rest).
    static func displayedMessages(messages: [CommandemChat.ChatMessage],
                                  showAll: Bool,
                                  extra: Int = 0) -> [CommandemChat.ChatMessage] {
        let hidden = hiddenHistoryCount(messages: messages, showAll: showAll, extra: extra)
        if hidden == 0 { return messages }
        return Array(messages.dropFirst(hidden))
    }

    // userIndexByID precomputes each user message's 1-based position among
    // the conversation's user messages (the rewind anchor) in ONE pass,
    // replacing the per-row O(n) userIndex(of:) scans of the method era.
    static func userIndexByID(_ messages: [CommandemChat.ChatMessage]) -> [UUID: Int] {
        var n = 0
        var out: [UUID: Int] = [:]
        for m in messages where m.role == "user" {
            n += 1
            out[m.id] = n
        }
        return out
    }

    /// How many of the newest displayed messages keep the FULL SwiftUI row
    /// path (action bars, tool expansion, edit/rewind targets, the streaming
    /// tail's neighbors). Everything older in the painted window renders
    /// through the TextKit settled document (TranscriptDoc) -- the phase-146
    /// endgame: the 2026-08-13 auto-restart loop proved the depth class fires
    /// on the MOUNT pass over heavy resumed transcripts even with flattened
    /// rows, so settled history stops being SwiftUI stacks at all.
    // DEV MEASUREMENT KNOB (default unchanged at 6): COMMANDEM_LIVE_TAIL sets
    // how many rows stay SwiftUI, so the AX gate can answer "how much of the
    // tail must convert?" BEFORE the conversion is built. 6 = today, 1 = the
    // newest message only (keeps its action bar / approval card), 0 = fully
    // doc-hosted. The affordance cost is per-row, so the measured answer sets
    // how much is actually at stake.
    // A settable static (not a `let`) ONLY so a probe can sweep it in one
    // process: ProcessInfo.environment is a snapshot, so an env-only knob
    // cannot be A/B'd within a run, and the question this knob exists to
    // answer ("how much of the tail must convert?") is exactly an A/B. The
    // env default is unchanged; nothing in the app ever writes it.
    static var liveTailCount = Int(
        ProcessInfo.processInfo.environment["COMMANDEM_LIVE_TAIL"] ?? "") ?? 6

    /// The index splitting the displayed window into [settled doc | live
    /// SwiftUI rows]. 0 = no doc (short transcripts keep full affordances).
    static func settledSplit(_ displayed: [CommandemChat.ChatMessage], boundary: Int? = nil,
                             expanded: Set<UUID> = []) -> Int {
        var split = max(0, displayed.count - liveTailCount)
        // Never cut a thinking run in two: a run is ONE timeline block, so one that straddles the seam moves
        // whole into the live tail (it is one view there, however many steps it has).
        if split > 0, split < displayed.count {
            while split > 0, TranscriptDoc.isTimelineThinking(displayed[split]),
                  TranscriptDoc.isTimelineThinking(displayed[split - 1]) { split -= 1 }
        }
        // And never cut a group of saved activity: the document folds it into one summary line, while the
        // live rows would print one row per saved record below it (seen in the 39-chatlook-steps-failure
        // render: "10 saved steps" in the document, then five loose "Saved tool call" rows). That group moves
        // whole into the document, where it is one line however many records it has.
        if HarnessLookSwitch.think != .today, split > 0 {
            while split < displayed.count, TranscriptDoc.isSavedActivityGroupMember(displayed[split]),
                  TranscriptDoc.isSavedActivityGroupMember(displayed[split - 1]) { split += 1 }
        }
        // Closed status notes are immutable whole updates. If a native paragraph flow crosses the
        // cut, keep it in the existing document: separate 1x views cannot preserve its half-point phase.
        // Advance only (never enlarge the tail), never across New/open/card/ordinary/queued boundaries.
        if split > 0 {
            while split < displayed.count, split != boundary,
                  isClosedTailStatus(displayed[split - 1], expanded: expanded),
                  isClosedTailStatus(displayed[split], expanded: expanded) { split += 1 }
        }
        return split
    }

    /// Whether the live-tail row at `idx` carries the exchange hairline. It is the settled document's own
    /// rule, so a user message does not gain a line the moment it ages out of the tail.
    static func tailExchangeRule(_ displayed: [CommandemChat.ChatMessage], at idx: Int,
                                 style: TranscriptDoc.Style) -> Bool {
        displayed.indices.contains(idx) && displayed[idx].role == "user"
            && TranscriptDoc.exchangeRule(displayed, at: idx, style: style)
    }

    /// The spacing the transcript's stack puts between rows (times the look's density). A hosted
    /// document fragment cancels it, because the fragment carries the document's own gap (`tailSpaced`).
    static let tailRowSpacing: CGFloat = 10

    /// Whether the row at `idx` continues the previous speaker's turn: the document's own rule.
    static func tailGrouped(_ displayed: [CommandemChat.ChatMessage], at idx: Int, boundary: Int?) -> Bool {
        idx > 0 && idx != boundary && displayed.indices.contains(idx)
            && TranscriptDoc.continuesPrevious(displayed[idx - 1], displayed[idx])
    }

    /// What the document's build loop would decide for the tail row at `idx`, or nil when the row keeps
    /// the SwiftUI bubble (another role, the legacy note card, or the harness switch for the old look).
    /// The final-answer step count stays nil: only the settled document names a closed turn, as before.
    static func tailDocContext(_ displayed: [CommandemChat.ChatMessage], at idx: Int, boundary: Int?,
                               style: TranscriptDoc.Style) -> TranscriptFragmentHost.Single? {
        guard HarnessLookSwitch.tailBodies == .document, displayed.indices.contains(idx) else { return nil }
        let m = displayed[idx]
        guard m.role == "user" || m.role == "assistant", OperatorNoteCard.card(for: m) == nil else { return nil }
        let grouped = tailGrouped(displayed, at: idx, boundary: boundary)
        let showSender = ChatAppearancePrefs.showSender, showStamp = ChatAppearancePrefs.showTimestamp
        return .init(grouped: grouped, rule: TranscriptDoc.exchangeRule(displayed, at: idx, style: style),
                     headerShowsStamp: !grouped && showStamp, headerShown: !grouped && (showSender || showStamp))
    }

    private func tailStyle() -> TranscriptDoc.Style {
        var style = TranscriptDoc.Style(bodySize: ChatAppearancePrefs.size(fontSizeName), designName: fontDesignName,
                                        bubbleName: bubbleColorName)
        style.apply(look: look)
        style.providerSeeds = palette?.providerSeeds ?? .production
        return style
    }

    /// One live-tail row. A run of thinking rows draws ONCE, at its first row, through the settled
    /// document's own builder (TranscriptFragmentHost), so the tail shows the same Timeline the document
    /// does; the run that ends the transcript is drawn by StreamingTail, joined to the thought in progress.
    /// Everything else is the ordinary equatable ChatMessageRow.
    @ViewBuilder
    private func tailRow(_ idx: Int, _ m: CommandemChat.ChatMessage, displayed: [CommandemChat.ChatMessage],
                         split: Int, boundaryIdx: Int?, busy: Bool, userIdx: [UUID: Int],
                         historicalUserCount: Int, browsing: Bool) -> some View {
        if HarnessLookSwitch.note != .today, OperatorNoteCard.card(for: m) != nil {
            switch Self.tailStatus(displayed, at: idx, split: split, boundary: boundaryIdx, expanded: docExpanded) {
            case .member:
                EmptyView()
            case .head(let statuses):
                // One existing native host, same document builder and per-note link IDs/actions.
                // Native paragraph baselines keep fractional pitch without per-row 1x grid snapping.
                TranscriptFragmentHost(messages: statuses, fontSizeName: fontSizeName, fontDesignName: fontDesignName,
                                       bubbleColorName: bubbleColorName, expanded: docExpanded,
                                       onToggleFold: { toggleDocFold($0) })
                    .tailSpaced(density: look.densityScale)
                    .id(m.id)
            case .none:
                TranscriptFragmentHost(messages: [m], fontSizeName: fontSizeName, fontDesignName: fontDesignName,
                                       bubbleColorName: bubbleColorName, expanded: docExpanded,
                                       onToggleFold: { toggleDocFold($0) },
                                       single: .init(grouped: Self.tailGrouped(displayed, at: idx, boundary: boundaryIdx)))
                    .tailSpaced(density: look.densityScale)
                    .id(m.id)
            }
        } else {
        switch Self.tailThinking(displayed, at: idx, split: split, boundary: boundaryIdx,
                                 streamOwnsTrailing: !browsing) {
        case .member:
            EmptyView()
        case .head(let run):
            TranscriptFragmentHost(messages: run, fontSizeName: fontSizeName, fontDesignName: fontDesignName,
                                   bubbleColorName: bubbleColorName,
                                   expanded: docExpanded, expandedRuns: docExpandedRuns,
                                   onToggleFold: { toggleDocFold($0) },
                                   onToggleRun: { toggleTailRun($0, run: run) })
                .tailSpaced(density: look.densityScale)
                .id(m.id)
        case .none:
            let document = Self.tailDocContext(displayed, at: idx, boundary: boundaryIdx, style: tailStyle())
            if document == nil, m.role == "user", Self.tailExchangeRule(displayed, at: idx, style: tailStyle()) {
                // The exchange hairline (Console and Page, after an assistant reply): the same rule and the
                // same ink as the document's, inside the look's column.
                TranscriptLaneLayout(
                    look: TranscriptRowLook.resolve(look: look, bubbleName: bubbleColorName,
                        bodySize: ChatAppearancePrefs.size(fontSizeName), radius: ChatAppearancePrefs.bubbleRadius),
                    isUser: false, constrained: false) {
                    Rectangle().fill((palette?.swiftUI(.ink) ?? Color.primary).opacity(0.14)).frame(height: 1)
                }
                .accessibilityHidden(true)
            }
            ChatMessageRow(message: m,
                           bubbleColorName: bubbleColorName,
                           fontDesignName: fontDesignName,
                           fontSizeName: fontSizeName,
                           densityName: densityName,
                           busy: busy,
                           toolExpanded: expandedTools.contains(m.id),
                           userIndex: userIdx[m.id],
                           contextTurn: m.role == "user" && !m.historical && !m.queued
                               ? userIdx[m.id].map { max(1, $0 - historicalUserCount) }
                               : nil,
                           // Header on the FIRST message of each
                           // speaker group (same rule as the doc's
                           // `grouped`), gated on the pref + skipped
                           // right after the "New" divider.
                           showSenderHeader: showSender
                               && (idx == 0 || idx == boundaryIdx
                                   || !TranscriptDoc.continuesPrevious(displayed[idx - 1], m)),
                           docContext: document,
                           needsYou: m.id == needsYouMessage,
                           actions: actions)
                .equatable()
                .id(m.id)
                .background {
                    if AutoScrollLiveProbe.enabled {
                        AutoScrollReaderProbe(messageID: m.id)
                    }
                    if AutoScrollLiveProbe.enabled, m.id == chat.messages.last?.id {
                        AutoScrollBottomProbe(lastRowID: m.id)
                    }
                }
        }
        }
    }

    /// A run click in the settled document: a plain click toggles the run in place; a window key (the
    /// "Show all N in a window" link, TranscriptDoc.windowKey) opens the bounded reader for that run.
    private func settledRunClick(_ id: UUID, messages: [CommandemChat.ChatMessage], marker: Date?) {
        if let rows = TranscriptDoc.legacyWindowRows(id, messages: messages, newMarker: marker) {
            let record = TranscriptDoc.runClickTarget(id, messages: messages)
            if let fragment = SavedToolDetails.Fragment(messages: rows, initialRecordID: record) {
                savedToolDetails = fragment
            } else { savedToolDetailsUnavailable = true }
            return
        }
        docExpandedRuns = TranscriptDoc.togglingRunExpansion(id, messages: messages, newMarker: marker,
                                                             expandedRuns: docExpandedRuns)
    }

    private func toggleDocFold(_ id: UUID) {
        if docExpanded.contains(id) { docExpanded.remove(id) } else { docExpanded.insert(id) }
    }

    private func toggleTailRun(_ id: UUID, run: [CommandemChat.ChatMessage]) {
        docExpandedRuns = TranscriptDoc.togglingRunExpansion(id, messages: run, newMarker: nil,
                                                             expandedRuns: docExpandedRuns)
    }

    /// What StreamingTail needs to draw the live Timeline: how many trailing rows are its run, and the
    /// transcript-owned expansion state (so a run keeps its state when it ages out of the leaf).
    private func liveTimeline(_ displayed: [CommandemChat.ChatMessage], split: Int,
                              boundaryIdx: Int?) -> StreamingTail.Timeline {
        .init(bubbleColorName: bubbleColorName, density: look.densityScale,
              trailing: Self.trailingThinkingCount(displayed, split: split, boundary: boundaryIdx),
              expanded: docExpanded, expandedRuns: docExpandedRuns,
              onToggleFold: { toggleDocFold($0) },
              onToggleRun: { id, run in toggleTailRun(id, run: run) })
    }

    // fastFirstPaint clamps the FIRST painted frame after a project switch to
    // the last firstPaintCount rows. The 60-row clamp bounds the transcript,
    // but scroll-to-bottom materializes the whole clamp on the way down --
    // measured as the dominant per-switch layout cost (round-3 census: the
    // rows' padding/flex/stack nodes). Painting a short tail first makes the
    // switch frame cheap; the rest arrives a beat later ABOVE the viewport,
    // where LazyVStack laziness actually holds. The hidden-history banner
    // keeps reporting the TRUE count throughout.
    @State private var fastFirstPaint = true
    @State private var hasInitialContent = false
    static let firstPaintCount = 12

    // Pin-to-bottom follow state. TRUE while the bottom sentinel is realized
    // (the user is at/near the latest message): every growth -- new rows,
    // streaming text, a tool result filling in -- keeps the view pinned.
    // Scrolling UP releases the pin (reading history must never be yanked
    // away); the floating "Latest" button re-pins. Fresh per project via the
    // transcript's .id(project) identity.
    @State private var atBottom = true
    // Find and the explicit Latest wrapper already own their scroll target.
    @State private var readingExitHasScrollRoute = false
    // Guards the atBottom feedback loop (see setAtBottom). Wall-clock of the
    // last accepted flip; a reversal inside the window is ignored.
    @State private var atBottomChangedAt = Date.distantPast
    // The real enclosing NSScrollView, resolved by the inside-scroll stack's
    // persistent EnclosingScrollViewReader (Mission 658 task 1). A follow drives this
    // directly -- the document renderer's own reliable mechanism -- so a
    // bounded re-assert schedule can converge on the TRUE bottom even when a
    // single ScrollViewProxy.scrollTo call lands short against a lazy
    // container's stale height estimate. A reference box so capturing it in
    // a deferred follow closure never invalidates this view.
    @State private var scrollHandle = FallbackScrollHandle()

    /// Applies an atBottom transition, refusing reversals that arrive too fast.
    ///
    /// This breaks a real, measured feedback loop. The bottom sentinel reports
    /// its visibility via onAppear/onDisappear, and the floating "Latest"
    /// button is shown whenever !atBottom -- with an animation. Showing the
    /// button changes layout, which can push the sentinel back across the
    /// visibility boundary, which flips atBottom, which toggles the button...
    /// forever. Captured mid-freeze on 2026-08-07: ChatPaneView and
    /// ComposerCommandMenu both pinned at 208/s with the transcript at exactly
    /// 416/s (locked ratios = ONE driver), and main wedged inside
    /// +[NSAnimationContext runAnimationGroup:] -> NSHostingView.layout().
    /// It fired on a plain project switch, when the first layout happens to
    /// land on the boundary.
    ///
    /// A settled scroll changes this at human speed, so a reversal within the
    /// window is never a real user action -- only the oscillation.
    private func setAtBottom(_ v: Bool) {
        guard v != atBottom else { return }
        // ASYMMETRIC on purpose. Debouncing BOTH directions broke follow mode:
        // a new message shifts layout, the sentinel briefly leaves the
        // realized window (atBottom = false, accepted), it returns ~100ms
        // later, and that recovery was REFUSED inside the window -- so
        // atBottom latched false and the transcript stopped auto-scrolling.
        // Reported as "chats not automatically showing the newest messages",
        // and it was this fix that caused it.
        //
        // Losing the pin is the direction worth debouncing: an oscillation
        // needs a fast flip in BOTH directions to sustain, so refusing only
        // the fast FALSE still breaks the loop. Regaining the pin is always
        // accepted immediately -- being at the bottom is never something to
        // second-guess, and a false negative there silently kills follow.
        if v {
            atBottomChangedAt = Date()
            atBottom = true
            RenderWatch.FollowChurn.noteAccepted()
            return
        }
        let now = Date()
        if now.timeIntervalSince(atBottomChangedAt) < Self.atBottomDebounce {
            // Counted, not silent: the debounce rate-limits the OBSERVABLE, it
            // does not remove the oscillation underneath. A high debounced
            // count next to a low accepted one is the churn-still-running case.
            RenderWatch.FollowChurn.noteDebounced()
            return
        }
        atBottomChangedAt = now
        atBottom = false
        RenderWatch.FollowChurn.noteAccepted()
    }

    static let atBottomDebounce: TimeInterval = 0.25
    // The Slack-style "New" divider anchor: the stored last-read timestamp,
    // captured ONCE per project visit (before markRead starts advancing the
    // store), then frozen so the divider doesn't chase the bottom while you
    // read. nil = captured-nothing-yet or no unread boundary.
    @State private var newMarkerTS: Date?
    @State private var markerCaptured = false
    /// Over-fold settled-doc messages the user expanded via the elision line's
    /// "Show full message" link. Session-scoped display state (like a tool
    /// expansion), owned here so toggling re-runs the doc's updateNSView.
    @State private var docExpanded: Set<UUID> = []
    @State private var docExpandedRuns: Set<UUID> = []
    @State private var savedToolDetails: SavedToolDetails.Fragment?
    @State private var savedToolDetailsUnavailable = false

    private func markRead() {
        if !markerCaptured {
            markerCaptured = true
            newMarkerTS = ChatLastRead.get(project)
        }
        if let last = chat.messages.last {
            ChatLastRead.set(project, last.timestamp)
        }
    }

    /// Scroll to the live bottom, then RE-ASSERT across a bounded schedule. A
    /// message settling into the settled NSTextView document (TranscriptDocView)
    /// reports its new typeset height a frame AFTER this scroll, so a single
    /// scrollTo can land short of the grown content -- the "chat stopped
    /// following the newest message" report.
    ///
    /// The Task + main-queue scrollTo pair below fires almost immediately (both
    /// land within the same runloop tick), which is NOT enough margin for a
    /// lazy container to re-measure: the real-window acceptance script
    /// (scripts/verify-chat-autoscroll.sh) proved that pair alone can leave the
    /// reader's distance from the true bottom essentially UNCHANGED after an
    /// append while reading, even after a full settle (Mission 658 task 1,
    /// receipts commandem-autoscroll.AxtFYv / .RwMgET). So this ALSO drives the
    /// REAL enclosing NSScrollView -- the document renderer's own reliable
    /// mechanism -- across FallbackScrollConverge's bounded, time-spaced
    /// schedule, so a later pass lands once SwiftUI has actually re-measured.
    /// Bounded and self-terminating by construction: never an unbounded loop.
    private func reassertBottom(_ proxy: ScrollViewProxy, openingConversation: Bool,
                                realizeSettledDocument: Bool = false) {
        let handle = scrollHandle
        let delivery = ChatHistoryTranscriptDelivery(historyNavigation)
        let observationID = FallbackScrollConverge.observationID()
        let permitted = delivery.permitted
        FallbackScrollConverge.observe("reassert_requested", id: observationID, handle: handle, permitted: permitted)
        guard permitted else { return }
        if realizeSettledDocument {
            // After a long saved window shrinks, a lazy stack can still have
            // only an offscreen estimate for the new settled document. Make
            // that document visible before converging on the live bottom.
            DispatchQueue.main.async {
                guard delivery.permitted else { return }
                proxy.scrollTo("settledDoc", anchor: .top)
                DispatchQueue.main.async {
                    guard delivery.permitted else { return }
                    reassertBottom(proxy, openingConversation: openingConversation)
                }
            }
            return
        }
        Task { @MainActor in
            let permitted = delivery.permitted
            FallbackScrollConverge.observe("task_entered", id: observationID, handle: handle, permitted: permitted)
            guard permitted else { return }
            DeferredChatFollow.deliver(openingConversation: openingConversation) {
                guard delivery.permitted else { return }
                AutoScrollLiveProbe.didDeliverAutomaticFollow("task")
                AutoScrollLiveProbe.traceAutomaticFollow("count-task") {
                    FallbackScrollConverge.observe("task_proxy_before", id: observationID, handle: handle, permitted: delivery.permitted)
                    proxy.scrollTo("chatBottom", anchor: .bottom)
                    FallbackScrollConverge.observe("task_proxy_after", id: observationID, handle: handle, permitted: delivery.permitted)
                }
            }
        }
        DispatchQueue.main.async {
            let permitted = delivery.permitted
            FallbackScrollConverge.observe("main_queue_entered", id: observationID, handle: handle, permitted: permitted)
            guard permitted else { return }
            DeferredChatFollow.deliver(openingConversation: openingConversation) {
                guard delivery.permitted else { return }
                AutoScrollLiveProbe.didDeliverAutomaticFollow("main-queue")
                AutoScrollLiveProbe.traceAutomaticFollow("count-main-queue") {
                    FallbackScrollConverge.observe("main_queue_proxy_before", id: observationID, handle: handle, permitted: delivery.permitted)
                    proxy.scrollTo("chatBottom", anchor: .bottom)
                    FallbackScrollConverge.observe("main_queue_proxy_after", id: observationID, handle: handle, permitted: delivery.permitted)
                }
            }
        }
        FallbackScrollConverge.schedule(handle, observationID: observationID) {
            delivery.permitted && (openingConversation || ChatAutoScrollPrefs.mode() != .never)
        }
        AutoScrollLiveProbe.didQueueAutomaticFollow()
    }

    private var historyNavigation: ChatHistoryNavigationGate? { navigation ?? history?.navigation }

    private func leaveSavedHistory() {
        if history?.hasPagedWindow == true { history?.jumpLatest() }
        else { historyNavigation?.latest() }
    }

    private func historyMenuRoutes(using proxy: ScrollViewProxy) -> ChatHistoryContextMenu.Routes? {
        guard let routes = chatHistoryContextMenuRoutes else { return nil }
        // Nil history is valid for live chats. Its canonical proxy route still
        // works; native callback identity retires an old nil-history menu when
        // the existing presentation object is subsequently installed/replaced.
        return routes.withLatest(presentation: history) { jumpToLatest(proxy) }
    }

    private func jumpToLatest(_ proxy: ScrollViewProxy) {
        let wasBrowsing = history?.hasPagedWindow == true
        let observationID = FallbackScrollConverge.observationID()
        FallbackScrollConverge.observe(wasBrowsing ? "latest_reading_entry" : "latest_live_entry",
                                      id: observationID, handle: scrollHandle)
        if wasBrowsing { readingExitHasScrollRoute = true }
        leaveSavedHistory()
        FallbackScrollConverge.observe("latest_after_leave", id: observationID, handle: scrollHandle,
                                      permitted: ChatHistoryTranscriptDelivery(historyNavigation).permitted)
        setAtBottom(true)
        if wasBrowsing {
            // The current-live branch must first replace the reading document.
            // Opening=true preserves explicit navigation even in Never mode.
            reassertBottom(proxy, openingConversation: true, realizeSettledDocument: true)
        } else {
            let delivery = ChatHistoryTranscriptDelivery(historyNavigation)
            guard delivery.permitted else { return }
            withAnimation(Motion.animation(.default)) {
                AutoScrollLiveProbe.traceAutomaticFollow("manual-latest") {
                    if delivery.permitted { proxy.scrollTo("chatBottom", anchor: .bottom) }
                }
            }
        }
    }

    /// True when the "New" divider belongs directly above displayed[idx].
    /// Static + pure so the boundary contract is unit-testable: a divider
    /// appears exactly where the last-read timestamp splits the list, never
    /// at the very top (everything-new needs no divider to find), never
    /// with no marker.
    static func isNewBoundary(_ displayed: [CommandemChat.ChatMessage],
                              _ idx: Int, marker: Date?) -> Bool {
        guard let mk = marker, idx > 0, idx < displayed.count else { return false }
        return displayed[idx - 1].timestamp <= mk && displayed[idx].timestamp > mk
    }

    /// The SINGLE divider position: the FIRST boundary crossing only.
    /// Transcript timestamps are not strictly monotonic (tool rows, replay
    /// interleavings), so the crossing predicate can fire more than once --
    /// which rendered multiple "New" lines (field report 2026-07-27). One
    /// marker per project is the contract.
    static func firstNewBoundary(_ displayed: [CommandemChat.ChatMessage],
                                 marker: Date?) -> Int? {
        guard marker != nil else { return nil }
        return displayed.indices.first { isNewBoundary(displayed, $0, marker: marker) }
    }

    var body: some View {
        // The document-built blocks (the settled document, the live tail's fragment hosts) reach the pane's
        // row actions through the environment: the transcript expression below sits at the type checker's
        // ceiling, and one more argument inside it does not compile.
        transcript.environment(\.transcriptRowActions, actions)
    }

    private var transcript: some View {
        let _ = RenderWatch.tick("ChatTranscript[\(project)]", context: renderContext)
        let _ = SwitchProbe.markBody(project)
        let browsing = history?.hasPagedWindow == true
        let modelCountHint = chat.messages.count
        let displayed = ChatHistoryTranscriptPolicy.messages(
            saved: browsing ? history?.displayedMessages : nil,
            latest: Self.displayedMessages(messages: chat.messages, showAll: showAllHistory, extra: historyExtra),
            fastFirstPaint: fastFirstPaint, firstPaintCount: Self.firstPaintCount)
        // BLANK TRANSCRIPT DETECTOR (owner report 2026-10-29: the chat pane
        // sometimes goes blank briefly then recovers). `chat.messages` is
        // the session's own live @Observable source of truth; `displayed`
        // is what this exact frame is about to paint. Both are already
        // computed above for other reasons, so this adds only a stat/compare
        // -- not a new traversal -- on a render path, exactly like the
        // `RenderWatch.tick` call one line up. Skipped while browsing SAVED
        // history: that view legitimately shows a different set than
        // `chat.messages`, so comparing the two there would be a false
        // positive, not a blank.
        if !browsing {
            let _ = RenderWatch.noteBlankTranscript(pane: "ChatTranscript[\(project)]",
                                                    sessionHasMessages: modelCountHint > 0,
                                                    renderedCount: displayed.count)
        }
        let hiddenCount = browsing ? 0 : Self.hiddenHistoryCount(messages: chat.messages,
                                                  showAll: showAllHistory,
                                                  extra: historyExtra)
        let busy = browsing ? false : chat.busy
        // Both were O(n) per render (userIndexByID also allocated a dict and
        // hashed every user message). They are now maintained on mutation --
        // same values, computed once per change instead of once per frame.
        let userIdx: [UUID: Int] = browsing ? [:] : chat.userIndexByID
        let historicalUserCount = browsing ? 0 : chat.messages.reduce(into: 0) { count, message in
            if message.role == "user" && message.historical { count += 1 }
        }
        return ScrollViewReader { proxy in
            VStack(spacing: 0) {
                if let history, !history.pagesInPlace,
                   history.isAvailable || history.isBrowsing || history.failure != nil {
                    ChatSavedHistoryControls(history: history, onLatest: { jumpToLatest(proxy) })
                }
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 10 * look.densityScale) {
                    // Earlier-history expander: rendering 150
                    // historical messages on initial load was the
                    // user's "still laggy for certain projects"
                    // complaint. Clamp to last N visible by
                    // default; the rest are one click away. claude
                    // still has full server-side context.
                    if !browsing && hiddenCount > 0 {
                        Button {
                            if history?.isAvailable == true { history?.browseSavedHistory() }
                            else { onShowAllHistory() }
                        } label: {
                            Label(history?.isAvailable == true ? "Browse saved history"
                                  : "Show \(hiddenCount) earlier message\(hiddenCount == 1 ? "" : "s")",
                                  systemImage: "arrow.up")
                                .font(.caption)
                                .frame(maxWidth: .infinity)
                                .padding(.vertical, 6)
                        }
                        .buttonStyle(.borderless)
                        .foregroundStyle(.secondary)
                    } else if !browsing && showAllHistory && history?.batch?.loading == true {
                        // Owner screenshot (2026-10-30): this branch used to show
                        // a STATIC "Older messages aren't loaded" banner whenever
                        // the in-memory replay buffer had trimmed old rows -- but
                        // older pages already load automatically on scroll-up
                        // (ChatHistoryViewport.userScrolled's near-top threshold
                        // calls requestOlder itself), so the banner was simply
                        // WRONG the moment paging was available: scrolling up IS
                        // the affordance that loads more. Show, at most, a tiny
                        // indicator while a page is actually in flight; nothing
                        // otherwise.
                        HStack(spacing: 4) {
                            ProgressView().controlSize(.small)
                            Text("Loading older history\u{2026}")
                        }
                        .font(.caption2)
                        .foregroundStyle(.tertiary)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 6)
                    }
                    // THE SETTLED DOCUMENT (phase 146 endgame): everything in
                    // the painted window except the live tail renders through
                    // ONE TextKit view -- no per-row SwiftUI stacks for the
                    // mount pass to re-propose. The budget/clamp math above
                    // is untouched; this only changes HOW the older part of
                    // the same displayed window is drawn. Dividers ("New",
                    // resumed-session) that fall inside the doc are rendered
                    // BY the doc with the same placement logic.
                    let boundaryIdx = Self.firstNewBoundary(displayed, marker: newMarkerTS)
                    let split = ChatHistoryTranscriptPolicy.settledCount(browsing: browsing,
                        count: displayed.count, latest: Self.settledSplit(displayed, boundary: boundaryIdx, expanded: docExpanded))
                    if split > 0 {
                        let runMessages = Array(displayed.prefix(split))
                        let runGeneration = chat.generation
                        let runSession = chat.sessionID
                        let runPresentation = history?.bindingID
                        let runMarker = newMarkerTS
                        TranscriptDocView(messages: Array(displayed.prefix(split)),
                                          fontSizeName: fontSizeName,
                                          fontDesignName: fontDesignName,
                                          newMarker: newMarkerTS,
                                          bubbleColorName: bubbleColorName,
                                          expanded: docExpanded,
                                          onToggleFold: { id in
                                              if docExpanded.contains(id) { docExpanded.remove(id) }
                                              else { docExpanded.insert(id) }
                                          },
                                          expandedRuns: docExpandedRuns,
                                          onToggleRun: { id in
                                              guard chat.generation == runGeneration, chat.sessionID == runSession,
                                                    history?.bindingID == runPresentation else { return }
                                              settledRunClick(id, messages: runMessages, marker: runMarker)
                                          },
                                          // Route the doc's filename link through the
                                          // SAME action the hover bar's "open" uses, so
                                          // the settled region and the live tail behave
                                          // identically instead of one silently no-oping.
                                          onOpenFile: { actions.openFile($0) },
                                          onOpenImage: { actions.openImage?($0) },
                                          // An options chip (single-select, or multi-
                                          // select "Use N selected") loads its text into
                                          // the SAME composer the live tail's chips use --
                                          // the fix for a settled-region checkbox or send
                                          // silently no-oping (owner report 2026-10-12).
                                          onCopyToComposer: actions.copyToComposer,
                                          // The settled region's checkbox toggles live-merge
                                          // into the composer draft too (owner, 2026-10-21),
                                          // through the SAME closure the live tail uses.
                                          onOptionsSelectionChanged: actions.onOptionsSelectionChanged,
                                          historyViewport: (browsing || history?.isAvailable == true) ? history?.viewport : nil,
                                          historyPublication: history?.publication ?? 0,
                                          historyPresentation: (browsing || history?.isAvailable == true) ? history?.bindingID : nil,
                                          onInstalledHistoryDocument: { messages, marker, folds in
                                              history?.recordInstalledDocument(messages: messages,
                                                  newMarker: marker, foldSteps: folds)
                                          },
                                          historyUnfoldToolRuns: browsing && !(history?.preservesFoldedRuns ?? false),
                                          historyReadingReserve: browsing ? history?.readingReserve : nil,
                                          historyPagesInPlace: history?.pagesInPlace == true,
                                          historyLeadingInset: hiddenCount == 0 ? Space.md : 0,
                                          continuesInLiveTail: split < displayed.count,
                                          needsYouMessage: needsYouMessage)
                            // This is the actual proxy-owning scope. Reuse the
                            // existing explicit Latest policy and bottom target.
                            .environment(\.chatHistoryContextMenuRoutes,
                                historyMenuRoutes(using: proxy))
                            .id(history?.bindingID)
                            .id("settledDoc")
                            // Match the tail hosts: keep native bottom-edge paint room without adding
                            // that paint allowance to the inter-message slot. Reading/whole Doc is unchanged.
                            .padding(.bottom, split < displayed.count
                                ? -ceil(TranscriptFragmentHost.bottomRoom(density: look.densityScale)) : 0)
                        // The seam between the doc's last message and the
                        // first SwiftUI row (the doc can only check seams
                        // inside its own slice).
                        // split == displayed.count means the doc holds the WHOLE
                        // window (no SwiftUI rows) -- there is no seam to label,
                        // and displayed[split] would be out of range. The guard
                        // was implicit while liveTailCount was a hard-coded 6.
                        if split < displayed.count,
                           displayed[split - 1].historical, !displayed[split].historical {
                            Label("resumed session - earlier messages above",
                                  systemImage: "arrow.uturn.backward")
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity)
                                .padding(.vertical, Space.xs)
                                .accessibilityLabel("Resumed session. Earlier messages are above.")
                        }
                    }
                    // Rows are DIRECT children of the LazyVStack (not wrapped in a
                    // subview) so the LazyVStack lazily lays out ONLY the visible
                    // bubbles -- wrapping them in one child forced eager layout of
                    // all ~60 clamped rows on every open/switch, which a CPU
                    // profile (sizeThatFits/placeChildren) showed as the dominant
                    // switch-lag cost. Per-row `.equatable()` skips the unchanged
                    // rows on a streaming re-eval.
                    ForEach(Array(displayed.enumerated().dropFirst(split)), id: \.element.id) { idx, m in
                        if idx == boundaryIdx, idx >= split {
                            // "New" divider: where this project's unseen
                            // messages begin (sibling of the rows, so the
                            // per-row Equatable boundaries are untouched).
                            HStack(spacing: Space.sm) {
                                Rectangle().fill(Color.accentColor.opacity(0.5)).frame(height: 1)
                                Text("New")
                                    .font(.caption2.weight(.semibold))
                                    .foregroundStyle(Color.accentColor)
                                Rectangle().fill(Color.accentColor.opacity(0.5)).frame(height: 1)
                            }
                            .padding(.vertical, Space.xs)
                            .accessibilityLabel("New messages below")
                        }
                        tailRow(idx, m, displayed: displayed, split: split, boundaryIdx: boundaryIdx, busy: busy,
                                userIdx: userIdx, historicalUserCount: historicalUserCount, browsing: browsing)
                        if m.historical,
                           idx + 1 < displayed.count,
                           !displayed[idx + 1].historical {
                            Label("resumed session - earlier messages above",
                                  systemImage: "arrow.uturn.backward")
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity)
                                .padding(.vertical, Space.xs)
                                .accessibilityLabel("Resumed session. Earlier messages are above.")
                        }
                    }
                    // The token-rate tail lives in its OWN leaf (StreamingTail):
                    // under @Observable, only the view whose body READS
                    // chat.streaming/chat.thinking re-evaluates on a token
                    // flush. This transcript body must never read them -- that
                    // was the freeze (enforced by RenderStormGuardTests).
                    if !browsing {
                        StreamingTail(chat: chat,
                                      fontDesignName: fontDesignName,
                                      fontSizeName: fontSizeName,
                                      timeline: liveTimeline(displayed, split: split, boundaryIdx: boundaryIdx))
                        if let retry = chat.apiRetryNotice {
                            Text(retry)
                                .font(.caption)
                                .foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(.vertical, Space.xs)
                        }
                        // Bottom sentinel: its presence in the lazy container's
                        // realized window IS the at-bottom signal (the classic
                        // technique; no scroll-geometry API on macOS 14). Also
                        // the stable scroll target for every follow/jump.
                        // 12pt, not 1pt: a 1-point sentinel frequently never
                        // entered the LazyVStack's realized window, so atBottom
                        // latched false and follow mode silently died ("chat
                        // doesn't jump to the latest message like VS Code",
                        // 2026-07-28). A row-height sentinel realizes reliably.
                        Color.clear.frame(height: 12)
                            .id("chatBottom")
                            .background {
                                if AutoScrollLiveProbe.enabled { AutoScrollBottomProbe(isSentinel: true) }
                            }
                            .onAppear {
                                let delivery = ChatHistoryTranscriptDelivery(historyNavigation)
                                guard delivery.permitted else { return }
                                RenderWatch.FollowChurn.noteAppear()
                                setAtBottom(true); markRead()
                            }
                            .onDisappear {
                                let delivery = ChatHistoryTranscriptDelivery(historyNavigation)
                                guard delivery.permitted else { return }
                                RenderWatch.FollowChurn.noteDisappear()
                                setAtBottom(false)
                            }
                    }
                    // The in-list "thinking" indicator was moved
                    // out to the composer area (anchored below the
                    // ScrollView in ChatPaneView), where it's always
                    // visible.
                }
                .padding(Space.md)
                // The native follow port must survive reading mode and a lazy
                // bottom that has not realized yet. Keep the SAME resolver on
                // the persistent inside-scroll content, rather than on the
                // latest-only sentinel that reading removes from the tree.
                .background(EnclosingScrollViewReader { scrollHandle.scroll = $0 })
                .background(TranscriptPaintProbe(chat: chat, renderedCount: displayed.count,
                    modelCountHint: modelCountHint, reading: browsing, look: look, scroll: { scrollHandle.scroll }))
            }
            .sheet(item: $savedToolDetails) { SavedToolDetailsView(fragment: $0) }
            .alert("Saved details unavailable", isPresented: $savedToolDetailsUnavailable) {
                Button("OK") { savedToolDetailsUnavailable = false }
            } message: {
                Text("These saved records exceed the bounded details limit. Move to another saved window.")
            }
            .onChange(of: project) { _ in savedToolDetails = nil; savedToolDetailsUnavailable = false }
            .onChange(of: ObjectIdentifier(chat)) { _ in savedToolDetails = nil; savedToolDetailsUnavailable = false }
            .onChange(of: chat.generation) { _ in savedToolDetails = nil; savedToolDetailsUnavailable = false }
            .onChange(of: chat.sessionID) { _ in savedToolDetails = nil; savedToolDetailsUnavailable = false }
            .onChange(of: history?.bindingID) { _ in savedToolDetails = nil; savedToolDetailsUnavailable = false }
            .onChange(of: chat.messages.count) { _ in
                let delivery = ChatHistoryTranscriptDelivery(historyNavigation)
                guard delivery.permitted else { return } // incoming output never exits reading
                AutoScrollLiveProbe.noteAutomaticFollowRequest(pin: atBottom, mode: autoScrollMode)
                // The marker is DYNAMIC: your own activity dismisses it.
                // Sending a message means you're caught up (even if
                // scrolled elsewhere); so does watching a new message
                // arrive while pinned at the bottom. It never nags a
                // conversation you're actively in.
                if let last = chat.messages.last, last.role == "user", !last.historical {
                    newMarkerTS = nil
                }
                // History now arrives as ONE batch (CommandemChat
                // buffers it until "ready"), so this fires once.
                // Defer the scroll a tick so the LazyVStack has
                // laid out the new rows - otherwise it lands short
                // and visibly corrects (the "awkward jump").
                // Opening/replay is navigation, even when automatic activity
                // following is disabled. Preserve the fallback's existing
                // own-send jump in its default mode; Never suppresses it.
                let firstContent = !hasInitialContent && !chat.messages.isEmpty
                hasInitialContent = hasInitialContent || !chat.messages.isEmpty
                let ownSend = chat.messages.last.map { $0.role == "user" && !$0.historical } ?? false
                guard autoScrollMode.followsFallbackCount(opening: firstContent, ownSend: ownSend,
                                                         wasAtBottom: atBottom) else { return }
                if ownSend, autoScrollMode != .never { setAtBottom(true) }
                newMarkerTS = nil
                markRead()
                reassertBottom(proxy, openingConversation: firstContent)
            }
            // Two-phase first paint (see fastFirstPaint): the id-keyed task
            // cancels on a project switch and re-arms for the new pane, so
            // every switch gets the cheap 12-row frame, then the full clamp
            // 120ms later with the bottom anchor re-asserted.
            .onDisappear {
                savedToolDetails = nil; savedToolDetailsUnavailable = false
                // Vanish breadcrumb (see CommandemChat.start's): a transcript
                // leaving the hierarchy OUTSIDE a project switch is the
                // identity-churn signature -- this plus the clear logs
                // separate "view torn down" from "messages emptied".
                NSLog("commandem-chat: transcript view for %@ left the hierarchy", project)
            }
            .task(id: project) {
                let delivery = ChatHistoryTranscriptDelivery(historyNavigation)
                guard delivery.permitted else { return }
                fastFirstPaint = true
                try? await Task.sleep(nanoseconds: 120_000_000)
                guard !Task.isCancelled, delivery.permitted else { return }
                fastFirstPaint = false
                hasInitialContent = hasInitialContent || !chat.messages.isEmpty
                let id = chat.messages.last?.id
                Task { @MainActor in
                    guard delivery.permitted else { return }
                    proxy.scrollTo(id, anchor: .bottom)
                }
            }
            // Follow-along scroll now lives in StreamScrollDriver: onChange's
            // value read would otherwise make THIS body observe the hot
            // properties under @Observable, re-creating the freeze.
            .background {
                if !browsing {
                    StreamScrollDriver(chat: chat, proxy: proxy, atBottom: atBottom,
                        autoScrollMode: autoScrollMode, scrollHandle: scrollHandle,
                        historyNavigation: historyNavigation)
                }
            }
            .onChange(of: browsing) { reading in
                if reading { readingExitHasScrollRoute = false; return }
                if readingExitHasScrollRoute { readingExitHasScrollRoute = false; return }
                guard let history, history.isAvailable, !history.hasPagedWindow else { return }
                let delivery = ChatHistoryTranscriptDelivery(historyNavigation)
                guard delivery.permitted else { return }
                // Controller and owned-bottom exits also replace a large lazy
                // reading document. Converge just as the explicit Latest route
                // does, including its existing navigation rule in Never mode.
                setAtBottom(true)
                reassertBottom(proxy, openingConversation: true, realizeSettledDocument: true)
            }
            .onChange(of: findScrollTarget) { target in
                guard let target else { return }
                let wasBrowsing = history?.hasPagedWindow == true
                if wasBrowsing { readingExitHasScrollRoute = true }
                leaveSavedHistory()
                let delivery = ChatHistoryTranscriptDelivery(historyNavigation)
                guard delivery.permitted else { return }
                // A find hit inside the settled document has no row id to
                // scroll to; jump to the document block instead (approximate
                // by design -- the affordance simplification, stated in
                // TranscriptDoc's header).
                let displayed = Self.displayedMessages(messages: chat.messages,
                                                       showAll: showAllHistory)
                let split = Self.settledSplit(displayed,
                    boundary: Self.firstNewBoundary(displayed, marker: newMarkerTS), expanded: docExpanded)
                let inDoc = displayed.prefix(split).contains { $0.id == target }
                let deliver = {
                    guard delivery.permitted else { return }
                    withAnimation(Motion.animation(.default)) {
                        if inDoc { proxy.scrollTo("settledDoc", anchor: .top) }
                        else { proxy.scrollTo(target, anchor: .center) }
                    }
                }
                if wasBrowsing { DispatchQueue.main.async { deliver() } }
                else { deliver() }
            }
            .onChange(of: chat.busy) { _ in
                // Defer a tick: the "thinking" row is added in the
                // same state mutation, so a synchronous scrollTo
                // would target a not-yet-realized LazyVStack row and
                // no-op (same lesson as the messages.count scroll).
                let delivery = ChatHistoryTranscriptDelivery(historyNavigation)
                guard delivery.permitted, chat.busy,
                      autoScrollMode.followsActivity(wasAtBottom: atBottom) else { return }
                DispatchQueue.main.async {
                    guard delivery.permitted else { return }
                    DeferredChatFollow.deliver {
                        guard delivery.permitted else { return }
                        AutoScrollLiveProbe.didDeliverAutomaticFollow("busy-main-queue")
                        proxy.scrollTo("thinking", anchor: .bottom)
                    }
                }
                AutoScrollLiveProbe.didQueueAutomaticFollow("busy")
            }
            // TAIL sub-region beacon (wedge 41): the LazyVStack row region of
            // the transcript, inside the scroll content by construction.
            // Names `tail:` when the rows are the sub-region laying out.
            .background(LayoutBeaconProbe(sub: .tail))
            .onAppear {
                let delivery = ChatHistoryTranscriptDelivery(historyNavigation)
                guard delivery.permitted else { return }
                // Returning to the Chat tab with a loaded
                // transcript: jump straight to the newest message
                // (after layout, so it lands exactly at bottom).
                hasInitialContent = hasInitialContent || !chat.messages.isEmpty
                let id = chat.messages.last?.id
                DispatchQueue.main.async {
                    guard delivery.permitted else { return }
                    proxy.scrollTo(id, anchor: .bottom)
                }
            }
            // SCROLL-level structural beacon (wedge 43): the ScrollView
            // CONTAINER, outside the LazyVStack the tail probe covers -- so a
            // wedge in the scroll container's own sizing names `scroll:`
            // instead of only reading as "not a leaf".
            .background(LayoutBeaconProbe(sub: .scroll))
            .overlay {
                // The initial-load / empty-state overlay lives in its OWN leaf
                // view. Its indeterminate ProgressView animates continuously;
                // inline in this body it re-evaluated the whole transcript ~40x/s
                // for the entire load window (a measured render storm on opening a
                // conversation). Isolated, the spinner's animation stays contained.
                if !browsing {
                    TranscriptEmptyOverlay(chat: chat, isResume: isResume,
                                           project: project,
                                           onResumeLatest: actions.resumeLatest)
                }
            }
                // Keep the jump control below the viewport so it cannot cover
                // a message in a short or narrow pane.
                if Self.showsLatestPill(browsing: history?.isBrowsing == true, neverAutoScroll: autoScrollMode == .never,
                                        messageCount: displayed.count, atBottom: atBottom && history?.pagesInPlace != true,
                                        captureOnly: strictSeededCapture) {
                    Button {
                        jumpToLatest(proxy)
                    } label: {
                        Label("Latest", systemImage: "arrow.down.to.line")
                            .font(.caption.weight(.medium))
                            .padding(.horizontal, 10).padding(.vertical, 5)
                            .background(.thinMaterial, in: Capsule())
                            .overlay(Capsule().strokeBorder(.separator, lineWidth: 0.5))
                    }
                    .buttonStyle(.plain)
                    .background {
                        if AutoScrollLiveProbe.enabled { AutoScrollLatestProbe() }
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.bottom, Space.sm)
                    .transition(.opacity)
                }
            } // saved status is outside the measured native scroll viewport
        }
        // The live tail uses SwiftUI Text while settled messages use the
        // TextKit document above. Override local Markdown links here so both
        // render paths open `/absolute/file.md` through the same in-app file
        // pane. External and commandem:// links retain their normal handlers.
        .environment(\.linkOpenRoute, actions.linkRoute)
        .environment(\.openURL, OpenURLAction { url in
            if FileLinkOpen.routeMarkdownURL(url, open: actions.openFile) {
                return .handled
            }
            // LinkOpen's one decision: web default and modifiers, a prompt
            // for a custom scheme, a refusal with its reason.
            // A link that is not one LinkOpen opens (an internal action or a
            // relative reference) is dropped, never handed to the system.
            return LinkOpen.openURLResult(url, flash: actions.linkRoute?.flash)
        })
    }

}

// ChatPaneView: the pane-owned transcript pieces -- the row action
// closures, find-in-chat, rewind index helpers, and conversation export.
extension ChatPaneView {
    // transcriptRowActions builds the closures ChatMessageRow fires. They
    // are recreated on every pane body eval (cheap) and excluded from the
    // Equatable comparisons; each acts on live state at tap time (e.g.
    // Retry re-derives the last user turn when tapped, so a
    // skipped row can't replay a stale exchange).
    var transcriptRowActions: ChatRowActions {
        ChatRowActions(
            copy: { copyMessage($0) },
            reply: { replyTo($0) },
            editRewind: { m in
                // True edit + rewind: load the text to edit, mark this
                // message as the rewind point; the next send branches the
                // session to before here and re-sends the edit.
                guard let n = userIndex(of: m) else { return }
                draft = m.text
                rewindBeforeIndex = canEditWithRewind ? n : nil
                model.flash(ChatEditPolicy.notice(message: n, canRewind: canEditWithRewind))
            },
            copyToComposer: { traceLinkEvent("copyToComposer closure invoked with \"\($0)\" "
                + "(draft was \"\(draft)\")"); draft = $0; composerFocusNonce += 1 },
            // The owner's click resends text already in the transcript.
            resend: { chat.send($0, authorship: .ownerRelayed) },
            retry: { if let last = lastUserText() { chat.send(last, authorship: .ownerRelayed) } },
            toggleTool: { id in
                if expandedTools.contains(id) { expandedTools.remove(id) }
                else { expandedTools.insert(id) }
            },
            openFile: { path in
                FileLinkOpen.open(absPath: path, project: project, model: model,
                                  paneKey: chatNamespace)
            },
            // A roadmap reference in prose was clicked: show the Roadmap tab
            // and hand it the row to focus. The roadmap owns the scroll and
            // selection (it already does for the pulse stats), so this only
            // names the target.
            openRoadmapRef: { ref in
                // A Mission or task link opens that Mission in its own window,
                // so it works from a popped-out window too. Campaigns keep the
                // Roadmap tab.
                if MissionWindowRouting.open(ref: ref, project: project, model: model) { return }
                if let openRoadmapRef {
                    openRoadmapRef(ref)
                    return
                }
                let vs = ChatRegistry.shared.viewState(for: project)
                vs.roadmapFocus = ref
                vs.tab = .roadmap
            },
            openSquadron: { SquadronStore.shared.present($0, for: chat) },
            recordedMessageInfo: { chat.recordedMessageInfo(for: $0) },
            messageInfoTranscript: { chat.messages },
            share: { text in
                ShareContent.present(text)
            },
            attentionFeedback: { label, m in
                let provenance = NeedsYouChatMarkers.shared.pillProvenance(for: project,
                    session: chat.sessionID, turn: m.id, in: chat.messages)
                let sourceItemKind = label == .missedAsk ? "unanchored" : (provenance?.sourceItemKind ?? "unknown")
                let rule = label == .missedAsk ? "no_pill" : (provenance?.rule ?? "unobserved")
                AttentionFeedback.shared.submit(
                    AttentionFeedbackRequest(label: label, turnID: NeedsYouChatMarkers.turnKey(session: chat.sessionID, message: m),
                                             agent: chatAgent, project: project,
                                             privacy: privacyMode.rawValue, text: m.text,
                                             sourceItemKind: sourceItemKind, rule: rule),
                    messageID: m.id, commandemPath: model.commandemPath)
            },
            readAloud: { text in
                SpeechPlaybackController.shared.speak(
                    text, project: project, surface: "response", action: "read_aloud")
            },
            openImage: { url in
                model.openImageRequest = url
            },
            openContext: { turn in
                model.pendingContextOwner = chat.contextOwnerID
                model.pendingContextTurn = turn
                model.pendingWindowCommand = "context"
            },
            resumeLatest: chatNamespace == project ? nil : { resumeLatestSession() },
            onOptionsSelectionChanged: { applyOptionsSelection($0) },
            onDecision: { pick in
                DecisionCapture.shared.record(pick, project: project, sessionID: chat.sessionID,
                                              privacy: privacyMode.rawValue, commandemPath: model.commandemPath)
            },
            openSenderTab: { openSenderTab($0) },
            openFileRef: { ref in
                NoteFileRefs.open(ref, project: project, model: model, paneKey: chatNamespace)
            },
            runInTerminal: { raw in
                // Prefill only: the sanitizer runs here and again at the pty write; Return stays the owner's.
                switch OwnerRunPrefill.request(project: project, raw: raw) {
                case .rejected(let why): model.flash(why)
                case .queued:
                    UserDefaults.standard.set("terminal", forKey: ShellTab.modeKey)
                    ChatRegistry.shared.viewState(for: project).tab = .shell
                }
            },
            projectRoot: model.projects.first(where: { $0.name == project })?.workingDir,
            prefixComposer: { prefix in
                // Never replace a draft in progress: the prefix goes in front of it (ComposerPrefill).
                draft = ComposerPrefill.prefixed(prefix, draft: draft)
                composerFocusNonce += 1
            },
            flash: { model.flash($0) },
            linkRoute: LinkOpen.Route(
                openFile: { path, choice in
                    FileLinkOpen.open(absPath: path, project: project, model: model,
                                      paneKey: chatNamespace, choice: choice, modifiers: [])
                },
                projectRoots: { LinkOpen.projectRoots(model: model, first: project) },
                flash: { model.flash($0) },
                ownProjectRoots: { LinkOpen.ownProjectRoots(model: model, project: project) }),
            sendUnsent: { _ = chat.sendUnsentMessage($0) })
    }

    /// Select the sender's tab (the card header link). Same pane or another
    /// pane of this project; a sender in another project is named, not
    /// followed (switching project from a chat row is not this link's job).
    func openSenderTab(_ target: OperatorNoteSender.TabTarget) {
        guard target.project == project else {
            model.flash("That tab belongs to \(target.project).")
            return
        }
        let pane = ChatTabStore.currentOwner(of: target.preferenceKey)
            ?? ChatRegistry.basePaneKey(target.preferenceKey)
        let tabs = ChatTabStore.state(for: pane)
        guard let id = tabs.ids.first(where: {
            ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: pane) == target.preferenceKey
        }) else {
            model.flash("The sender's tab is no longer open.")
            return
        }
        guard ComposerFlushRegistry.flushIfMounted(chatNamespace) else {
            model.flash("Preserve conflicting editor drafts before switching tabs.")
            return
        }
        ChatTabStore.select(id, in: pane)
    }

    /// Live-merges one `options-multi` block's current checked selection into
    /// the composer draft (OptionDraftMerge), called on every checkbox toggle
    /// AND the "Send N selected" tap (a re-affirming call, never a second
    /// write path -- see `optionChips`'s trailer comment). Owner, 2026-10-21
    /// (screenshot of the old plain-link trailer): "i select multiple
    /// options but they don't populate or stack in chat. i usually need to
    /// copy and paste what i'm selecting."
    ///
    /// `optionDraftManagedBlock` tracks the EXACT text this last wrote, so a
    /// later toggle can find and replace it in place (preserving whatever
    /// else the user typed, byte for byte) rather than re-appending. If the
    /// user hand-edited inside that exact text since, OptionDraftMerge stops
    /// managing it (never clobber a hand edit) and says so once via a flash
    /// -- EXCEPT when the whole draft is simply empty (the ordinary case
    /// right after sending a turn), which is normal, not an edit, and stays
    /// silent.
    func applyOptionsSelection(_ selected: [String]) {
        let result = OptionDraftMerge.apply(draft: draft, lastManaged: optionDraftManagedBlock,
                                            selected: selected)
        optionDraftManagedBlock = result.managedBlock
        if let newDraft = result.draft { draft = newDraft }
        // Same "something just loaded the composer" focus-bump every other
        // copyToComposer call site already does (ComposerField focuses on
        // any focusKey CHANGE), so the caret is ready for Return immediately
        // after a tap.
        composerFocusNonce += 1
        if result.editedExternally {
            model.flash("Kept your edited text -- stopped auto-filling the checked options here.")
        }
    }

    // lastUserText is the most recent user turn's text, for Retry.
    private func lastUserText() -> String? {
        chat.messages.last(where: { $0.role == "user" })?.text
    }

    // exportConversation renders the transcript to Markdown and writes it via
    // a save panel. Pure client-side; skips empty/whitespace-only bubbles.
    func exportConversation() {
        let body = chat.messages.compactMap { m -> String? in
            let t = m.text.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !t.isEmpty else { return nil }
            let who: String
            switch m.role {
            case "user": who = "You"
            case "system": who = "System"
            default: who = ChatAgentPrefs.label(chatAgent)
            }
            return "**\(who):**\n\n\(t)"
        }.joined(separator: "\n\n---\n\n")
        let md = "# \(project): conversation\n\n\(body)\n"
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "\(project)-chat.md"
        if let mdType = UTType(filenameExtension: "md") { panel.allowedContentTypes = [mdType] }
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do {
            try md.write(to: url, atomically: true, encoding: .utf8)
            model.flash("Exported conversation")
        } catch {
            model.flash("Export failed: \(error.localizedDescription)")
        }
    }

    // findMatches are the message ids containing the (lowercased) query.
    // Searches the FULL transcript (chat.messages), not just the painted
    // window -- a match in clamped-away history is still findable (findStep
    // expands the history so it can scroll into view).
    // MEMOIZED (sweep #4): this ran from the pane BODY while find was open,
    // lowercasing EVERY message in the whole transcript -- ~2MB of string
    // allocation per keystroke at 500 messages, twice per keystroke (the
    // onChange forces a second eval), plus once per tool event during a
    // live turn. Keyed by (query, message count) in a reference box so the
    // memo itself never publishes.
    private static let findMemo = FindMemo()

    final class FindMemo {
        var query = "\u{0}"
        var count = -1
        var result: [UUID] = []
    }

    private var findMatches: [UUID] {
        let q = findQuery.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return [] }
        let memo = Self.findMemo
        let n = chat.messages.count
        if memo.query == q && memo.count == n { return memo.result }
        let hits = chat.messages.filter { $0.text.lowercased().contains(q) }.map { $0.id }
        memo.query = q
        memo.count = n
        memo.result = hits
        return hits
    }

    private func findStep(_ delta: Int) {
        let m = findMatches
        guard !m.isEmpty else { return }
        findIndex = ((findIndex + delta) % m.count + m.count) % m.count
        let target = m[findIndex]
        // If the match sits in the clamped-away historical prefix, expand the
        // history so the scroll target actually exists in the rendered list.
        if !displayedMessages.contains(where: { $0.id == target }) {
            showAllHistory = true
        }
        findScrollTarget = target
    }

    // ChatFindScope: where the find bar searches. .conversation stays the
    // original local, in-memory behavior; .project / .allProjects route to
    // `chatsearch` (owner request, 2026-10-10 -- reach cross-conversation
    // search from inside a chat, not only the command palette's `?` scope).
    enum ChatFindScope: String, CaseIterable, Identifiable {
        case conversation, project, allProjects
        var id: String { rawValue }
        var label: String {
            switch self {
            case .conversation: return "Chat"
            case .project: return "Project"
            case .allProjects: return "All"
            }
        }
        var placeholder: String {
            switch self {
            case .conversation: return "Find in conversation"
            case .project: return "Search this project's conversations"
            case .allProjects: return "Search all conversations"
            }
        }
    }

    // scheduleCrossSearch debounces a chatsearch call for the "This project" /
    // "All projects" scopes (the palette's conversationScope pattern, reused
    // so the two entry points share one debounce feel). A no-op while scope
    // is .conversation -- that path stays the original local, in-memory
    // match/scroll logic below, unchanged.
    func scheduleCrossSearch() {
        crossSearchTask?.cancel()
        guard findScope != .conversation else {
            crossSearchResults = []
            crossSearching = false
            return
        }
        let q = findQuery.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else {
            crossSearchResults = []
            crossSearching = false
            return
        }
        let scopeProject = findScope == .project ? project : nil
        crossSearching = true
        crossSearchTask = Task {
            try? await Task.sleep(nanoseconds: 250_000_000)
            if Task.isCancelled { return }
            let report = await CommandemChatsearch.fetch(
                commandemPath: model.commandemPath, query: q, project: scopeProject)
            if Task.isCancelled { return }
            crossSearchResults = report?.results ?? []
            crossSearching = false
        }
    }

    struct CrossSearchRow: Equatable, Identifiable {
        let project: String
        let source: String
        let sessionID: String
        let label: String
        var id: String { sessionID }
    }

    // One flattened, bounded row per matched session, newest-ranked-first
    // (the Go side's own ordering) -- a short list, not a document (see the
    // render-perf doctrine's "short and shallow" exception). A static pure
    // function, like rateLimitBanner above: extracted so the flattening,
    // per-project cap, and label wording are testable without mounting a
    // view (ChatPaneViewTests).
    static func crossSearchRows(from results: [CommandemChatsearch.ProjectResult],
                                perProjectCap: Int = 3, totalCap: Int = 20) -> [CrossSearchRow] {
        var rows: [CrossSearchRow] = []
        for pr in results {
            for s in pr.sessions.prefix(perProjectCap) {
                let src = s.source ?? "claude"
                let snippet = s.matches?.first?.text ?? (s.title ?? "")
                rows.append(CrossSearchRow(project: pr.project, source: src, sessionID: s.session_id,
                                           label: "[\(src)] \(pr.project): \(snippet)"))
            }
        }
        return Array(rows.prefix(totalCap))
    }

    private var crossSearchRows: [CrossSearchRow] {
        Self.crossSearchRows(from: crossSearchResults)
    }

    // findBar is the search strip (toggled by the header magnifier or Cmd+F).
    // "This conversation" is the original local, in-memory match/scroll
    // behavior; "This project" / "All projects" shell out to `chatsearch`
    // (the command palette's `?` scope, now reachable mid-conversation) and
    // list matched sessions to jump into.
    var findBar: some View {
        let matches = findMatches
        return VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: Space.sm) {
                Picker("", selection: $findScope) {
                    ForEach(ChatFindScope.allCases) { scope in
                        Text(scope.label).tag(scope)
                    }
                }
                .pickerStyle(.segmented).labelsHidden()
                .onChange(of: findScope) { _ in scheduleCrossSearch() }
                Spacer(minLength: 0)
                Button { showFind = false; findQuery = "" } label: { Image(systemName: "xmark") }
                    .buttonStyle(.borderless)
                    .help("Close find")
            }
            HStack(spacing: Space.sm) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField(findScope.placeholder, text: $findQuery)
                    .textFieldStyle(.plain)
                    .focused($findFieldFocused)
                    .onChange(of: findQuery) { _ in
                        findIndex = 0
                        findScrollTarget = matches.first
                        scheduleCrossSearch()
                    }
                    .onSubmit { if findScope == .conversation { findStep(1) } }
                if findScope == .conversation {
                    if !findQuery.isEmpty {
                        Text(matches.isEmpty ? "no matches" : "\(findIndex + 1)/\(matches.count)")
                            .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                    }
                    Button { findStep(-1) } label: { Image(systemName: "chevron.up") }
                        .disabled(matches.isEmpty)
                        .help("Previous match")
                    Button { findStep(1) } label: { Image(systemName: "chevron.down") }
                        .disabled(matches.isEmpty)
                        .help("Next match")
                } else if crossSearching {
                    ProgressView().controlSize(.small)
                } else if !findQuery.isEmpty {
                    Text(crossSearchRows.isEmpty ? "no matches" : "\(crossSearchRows.count) match(es)")
                        .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                }
            }
            .buttonStyle(.borderless)
            if findScope != .conversation, !findQuery.isEmpty, !crossSearching {
                ForEach(crossSearchRows) { row in
                    Button {
                        onOpenCrossSearchResult?(row.project, row.source, row.sessionID)
                    } label: {
                        Text(row.label).font(.caption).lineLimit(1).truncationMode(.tail)
                    }
                    .buttonStyle(.borderless)
                }
            }
        }
        .padding(EdgeInsets(top: 6, leading: 10, bottom: 6, trailing: 10))
        .themedSurface(.surface, fallback: .bar)
    }

    // userIndex returns the 1-based position of `message` among the user
    // messages in the full conversation (the order the session's user records
    // are in), or nil if it isn't a user message. This is the index the
    // rewind engine truncates BEFORE.
    func userIndex(of message: CommandemChat.ChatMessage) -> Int? {
        guard message.role == "user" else { return nil }
        var n = 0
        for m in chat.messages {
            if m.role == "user" { n += 1 }
            if m.id == message.id { return n }
        }
        return nil
    }

    // copyMessage puts a message's full text on the clipboard (the one-click
    // "grab the agent's output" path) and confirms it.
    private func copyMessage(_ text: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
        model.flash("Copied to clipboard")
    }

    // replyTo quotes a message (capped) into the composer as a markdown
    // blockquote so you can respond to a specific earlier message; your reply
    // goes below the quote, and sent inline the quote gives claude the context.
    private func replyTo(_ text: String) {
        let snippet = text.count > 400 ? String(text.prefix(400)) + "…" : text
        let quoted = snippet
            .split(separator: "\n", omittingEmptySubsequences: false)
            .map { "> \($0)" }
            .joined(separator: "\n")
        draft = draft.isEmpty ? quoted + "\n\n" : quoted + "\n\n" + draft
        model.flash("Quoted; type your reply below the quote")
    }
}


/// The user turn's fill, drawn as view attributes only (background and a
/// stripe overlay); the document draws the same shapes in drawBackground.
struct UserFillModifier: ViewModifier {
    let look: TranscriptRowLook
    let colour: Color

    func body(content: Content) -> some View {
        switch look.user {
        case .solid:
            content.background(colour, in: RoundedRectangle(cornerRadius: look.radius))
        case .tint:
            content.background(colour.opacity(look.userFillAlpha), in: RoundedRectangle(cornerRadius: look.radius))
        case .stripe:
            content
                .background(colour.opacity(look.userFillAlpha), in: RoundedRectangle(cornerRadius: 6))
                .overlay(alignment: .leading) { stripe }
        case .rule:
            content.overlay(alignment: .leading) { stripe }
        case .plain:
            content
        }
    }

    private var stripe: some View {
        RoundedRectangle(cornerRadius: 1.5).fill(colour.opacity(0.7)).frame(width: 3)
    }
}
