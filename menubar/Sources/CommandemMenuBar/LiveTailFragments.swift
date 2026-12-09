import AppKit
import SwiftUI

// The live tail's document-built rows (Mission "Agent notes and thinking runs fit the chat look").
//
// TRIGGER: batch 22 audit, 2026-11-13. The default renderer is the settled document plus the newest few
// messages as SwiftUI rows, and those rows had their own drawing: a run of thinking rows stacked as one
// bubble each, and the in-progress thought was a grey card, so the Timeline the owner chose was only ever
// seen on OLD messages.
// MECHANISM: two renderers, two builders. The settled document went through TranscriptDoc; the tail did not.
// CHANGE: a tail row that the document draws as a block (a thinking run, an agent note) is hosted here as ONE
// non-scrolling text view over the fragment the SAME builder returns, so the live tail and the settled
// document cannot say different things. One view per run (it replaces N composed rows; it never adds any),
// no history seam, no preference access beyond what the document view already reads.
// RULES KEPT: the token-rate read (chat.thinking) stays in StreamingTail; this view only receives values.

/// One block of the live tail, built by the document builder and drawn by the document's own layout
/// manager. Every link goes through the document's dispatch (TranscriptLinkRouter.clicked).
///
/// SPACING (native TextKit measurement, 2026-11-13): deleting the terminating newline made a status
/// line 20pt instead of 22/24pt and dropped a card's final paragraph spacing. Keep that closed paragraph;
/// size through its last REAL glyph line, excluding only TextKit's empty extra line. TextKit ignores the
/// first paragraph's spacingBefore at the container start, so the host applies that authored gap as its
/// text-container origin. The stack's own spacing is cancelled by `tailSpaced`.
struct TranscriptFragmentHost: NSViewRepresentable {
    @Environment(\.renderContext) private var renderContext
    @Environment(\.chatAgentName) private var agentName
    @Environment(\.transcriptLook) private var look
    @Environment(\.transcriptPalette) private var providerPalette
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.transcriptRowActions) private var rowActions
    /// The chat's project directory: local Markdown media renders only from inside it (TranscriptMedia).
    @Environment(\.transcriptMediaRoot) private var mediaRoot
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @ThemeGeneration private var themeGeneration
    /// A landed file index re-keys the notes (NoteFileRefs.Epoch).
    @ObservedObject private var fileRefEpoch = NoteFileRefs.Epoch.shared
    @StateObject private var mediaEpoch = TranscriptMedia.EpochFollower()
    let messages: [CommandemChat.ChatMessage]
    let fontSizeName: String
    let fontDesignName: String
    var bubbleColorName: String = "Blue"
    var expanded: Set<UUID> = []
    var expandedRuns: Set<UUID> = []
    var onToggleFold: ((UUID) -> Void)? = nil
    var onToggleRun: ((UUID) -> Void)? = nil
    /// Set for ONE ordinary message: what its neighbours decide in the document (see `Single`).
    var single: Single? = nil
    var onToggleTool: ((UUID) -> Void)? = nil

    /// The context the document's build loop gives one message. The transcript computes it from the
    /// displayed window, so the tail's row and the settled document draw the same header and hairline.
    struct Single: Hashable {
        /// Continues the previous speaker's turn: no header.
        var grouped = false
        /// Carries the exchange hairline.
        var rule = false
        /// The final answer of a closed turn: the header's step count.
        var answerSteps: Int? = nil
        /// The message's second disclosure (the reply route) is open.
        var expandedTool = false
        /// The fragment's header shows the time / shows anything at all (the row's footer then does not repeat it).
        var headerShowsStamp = false
        var headerShown = false
    }

    private var style: TranscriptDoc.Style {
        mediaEpoch.root = mediaRoot
        let base = TranscriptDoc.Style.chat(fontSizeName: fontSizeName, designName: fontDesignName, bubbleName: bubbleColorName,
              agentName: agentName, look: look, dark: colorScheme == .dark, accentName: accentName,
              providerSeeds: providerPalette?.providerSeeds ?? .production)
            .inProject(rowActions?.projectRoot)
            .withMediaRoot(mediaRoot, epochMatters: false)
        // Only a row that holds a media reference depends on the epoch; every
        // other row keeps its key when a picture is answered.
        guard messages.contains(where: { TranscriptMedia.mayHoldMedia($0.text, style: base) }) else { return base }
        return base.withMediaRoot(mediaRoot)
    }

    @MainActor
    final class Coordinator: NSObject, NSTextViewDelegate {
        var key = 0
        var heights: [CGFloat: CGFloat] = [:]
        /// The space the document would put under this fragment (see `hosted`).
        var trail: CGFloat = 0
        /// Preserve the authored fractional gap independently of AppKit's text-container origin.
        var leading: CGFloat = 0
        var bottomRoom: CGFloat = 0
        var onToggleFold: ((UUID) -> Void)?
        var onToggleRun: ((UUID) -> Void)?
        var onToggleTool: ((UUID) -> Void)?
        var onNoteAction: ((String, UUID) -> Bool)?
        var onOpenFileRef: ((String) -> Void)?
        var onRunInTerminal: ((String) -> Void)?
        var onOpenRoadmapRef: ((TranscriptDoc.RoadmapRef) -> Void)?
        var onOpenSquadron: ((String) -> Bool)?
        /// What a refused link says (the pane's flash).
        var onFlash: ((String) -> Void)?
        var onOpenPath: ((String) -> Void)?
        var onProjectRoots: (() -> [String])?
        var onOpenTable: ((UUID, Int) -> Void)?
        var onCopyToComposer: ((String) -> Void)?
        var onOptionsSelectionChanged: (([String]) -> Void)?
        /// Redraws this host's text in place (a copy checkmark, a ticked option).
        var rebuild: (() -> Void)?
        #if DEBUG
        /// How this host wrote its storage, newest last (a probe and the tests read it; capped).
        var writesForTesting: [Write] = []
        #endif

        var linkSinks: TranscriptLinkRouter.Sinks {
            .init(toggleRun: onToggleRun, toggleFold: onToggleFold, toggleTool: onToggleTool,
                  openRoadmapRef: onOpenRoadmapRef, openSquadron: onOpenSquadron, openPath: onOpenPath,
                  noteAction: onNoteAction, openFileRef: onOpenFileRef, openTable: onOpenTable,
                  runInTerminal: onRunInTerminal,
                  copyToComposer: onCopyToComposer, optionsSelectionChanged: onOptionsSelectionChanged,
                  rebuild: { [weak self] in self?.rebuild?() }, flash: onFlash,
                  projectRoots: onProjectRoots)
        }

        /// The SAME dispatch as the settled document (TranscriptLinkRouter.clicked): this host used to
        /// return false for every link that was not its own, which handed a `file://`, web or
        /// `javascript:` link in a note to NSTextView's default open.
        func textView(_ tv: NSTextView, willDisplayToolTip tooltip: String, forCharacterAt index: Int) -> String? {
            (tv as? TranscriptTextView)?.messageInfoTooltip(at: index) ?? tooltip
        }

        func textView(_ tv: NSTextView, clickedOnLink link: Any, at charIndex: Int) -> Bool {
            if (tv as? TranscriptTextView)?.openMessageInfoLink(link, at: charIndex) == true { return true }
            return TranscriptLinkRouter.clicked(link, sinks: linkSinks)
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    /// Export actual selected content through AppKit, excluding only our tagged display spacer.
    /// All original body newlines, attributes and native supported formats remain selected/exported.
    private final class HostedTextView: TranscriptTextView {
        override func writeSelection(to pasteboard: NSPasteboard, types: [NSPasteboard.PasteboardType]) -> Bool {
            writeContentSelection { super.writeSelection(to: pasteboard, types: types) }
        }
        override func writeSelection(to pasteboard: NSPasteboard, type: NSPasteboard.PasteboardType) -> Bool {
            writeContentSelection { super.writeSelection(to: pasteboard, type: type) }
        }
        private func writeContentSelection(_ export: () -> Bool) -> Bool {
            guard let storage = textStorage, storage.length > 0,
                  storage.attribute(TranscriptFragmentHost.leadingSpacerAttribute, at: 0, effectiveRange: nil) != nil else {
                return export()
            }
            let original = selectedRanges
            var changed = false
            let content = original.compactMap { value -> NSValue? in
                var range = value.rangeValue
                if range.location == 0, range.length > 0 {
                    changed = true
                    range.location += 1
                    range.length -= 1
                    if range.length == 0 { return nil }
                }
                return NSValue(range: range)
            }
            // A super batch can dispatch into the single-type override. Its ranges
            // already start after the marker, so this guard prevents a second shift.
            guard changed else { return export() }
            guard !content.isEmpty else { return false }
            selectedRanges = content
            defer { selectedRanges = original }
            return export()
        }
    }

    /// The text view every host draws with: the document's layout manager and lane container.
    static func makeTextView() -> NSTextView {
        let storage = NSTextStorage()
        let layout = BubbleLayoutManager()
        layout.bubbleRadius = ChatAppearancePrefs.bubbleRadius
        let container = TranscriptBubbleTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let tv = HostedTextView(frame: .zero, textContainer: container)
        tv.isEditable = false
        tv.isSelectable = true
        tv.drawsBackground = false
        tv.linkTextAttributes = [.cursor: NSCursor.pointingHand]
        tv.textContainerInset = .zero
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.autoresizingMask = []
        return tv
    }

    func makeNSView(context: Context) -> NSTextView {
        let tv = Self.makeTextView()
        tv.delegate = context.coordinator
        return tv
    }

    /// How many rows, newest last, the key reads.
    static let keyRows = NoteLookCaps.allSteps + 4

    /// Keys only potentially drawn rows, using the bounded source the thinking scanner consumes.
    /// Copy/options state is relevant only to Markdown message bodies, never plain thinking text.
    static func key(_ messages: [CommandemChat.ChatMessage], style: TranscriptDoc.Style,
                    expanded: Set<UUID>, expandedRuns: Set<UUID>, single: Single? = nil) -> Int {
        var h = Hasher()
        h.combine(messages.count)
        h.combine(messages.first?.id) // run links use its head even when only the suffix is drawn
        // Only the rows a block can draw are read (a timeline draws at most NoteLookCaps.allSteps of a
        // run); the count above covers the rest, which cannot change once later rows follow them.
        for m in messages.suffix(keyRows) {
            h.combine(m.id); h.combine(m.recordRevision); h.combine(m.role)
            let utf8 = m.text.utf8
            h.combine(utf8.count)
            h.combine(String(decoding: utf8.suffix(96), as: UTF8.self))
            if m.role == "thinking" {
                // Hash the SAME bounded source the timeline scanner consumes, including explicit
                // expansion. The legacy row still draws the whole expanded record and keys it fully.
                h.combine(style.thinkLook == .today && expanded.contains(m.id) ? m.text
                    : TranscriptDoc.thinkingScanSource(m, fromEnd: m.id == TranscriptDoc.streamingStepID).source)
            } else {
                h.combine(m.text)
            }
            h.combine(m.toolInput.utf8.count); h.combine(m.toolResult?.utf8.count ?? -1)
            h.combine(m.queued); h.combine(m.steering); h.combine(m.timestamp)
            h.combine(m.stepCount); h.combine(m.earlierSteps)
            h.combine(m.privacyLabel?.cacheToken)
        }
        h.combine(style)
        h.combine(TranscriptDoc.paletteCacheKey(messages.suffix(keyRows), style: style))
        h.combine(expanded); h.combine(expandedRuns); h.combine(single)
        if messages.suffix(keyRows).contains(where: { $0.role != "thinking" && $0.text.contains("```") }) {
            // Display state of a code card's copy control and of option boxes (the document keys on both).
            h.combine(TranscriptDoc.copyKeyComponent()); h.combine(TranscriptDoc.optionKeyComponent())
        }
        return h.finalize()
    }

    /// The fragment this host draws: the document builder's own output for these rows.
    static func fragment(_ messages: [CommandemChat.ChatMessage], style: TranscriptDoc.Style,
                         expanded: Set<UUID>, expandedRuns: Set<UUID>, single: Single? = nil) -> NSAttributedString {
        if let single, messages.count == 1, let m = messages.first {
            return TranscriptDoc.messageFragment(m, style: style, grouped: single.grouped, rule: single.rule,
                answerSteps: single.answerSteps,
                policy: .init(canRetry: false, expanded: expanded, expandedTools: single.expandedTool ? [m.id] : [],
                              expandedRuns: expandedRuns))
        }
        // A homogeneous live thinking run has no message grouping, saved-history projection or
        // message ranges. Call the exact builder the document loop calls, without rebuilding those maps.
        if style.thinkLook != .today, let head = messages.first?.id,
           messages.allSatisfy({ $0.role == "thinking" }) {
            let open = HarnessLookSwitch.expandAllRuns || messages.contains { expandedRuns.contains($0.id) }
            return TranscriptDoc.thinkRunFragment(messages, head: head, open: open, expanded: expanded, style: style)
        }
        return TranscriptDoc.buildWithRanges(messages, style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: expanded, expandedTools: [], expandedRuns: expandedRuns)).text
    }

    private static let leadingSpacerAttribute = NSAttributedString.Key("commandemHostedLeadingSpacer")

    /// Preserve every closed paragraph and its terminal LF. Keep authored leading inside TextKit's
    /// container rather than an NSTextView inset, so decorations above their glyph baseline remain
    /// within the native drawing origin. The spacer carries no message, decoration or link attributes.
    static func hosted(_ fragment: NSAttributedString) -> (text: NSAttributedString, trail: CGFloat, leading: CGFloat) {
        guard fragment.length > 0, fragment.string.contains(where: { !$0.isWhitespace }) else {
            return (NSAttributedString(), 0, 0)
        }
        if let existing = fragment.attribute(leadingSpacerAttribute, at: 0, effectiveRange: nil) as? NSNumber {
            return (fragment, 0, CGFloat(existing.doubleValue))
        }
        let first = fragment.attribute(.paragraphStyle, at: 0, effectiveRange: nil) as? NSParagraphStyle
        let leading = first?.paragraphSpacingBefore ?? 0
        guard leading > 0, leading.isFinite else { return (fragment, 0, 0) }
        let body = NSMutableAttributedString(attributedString: fragment)
        if let first {
            let paragraph = first.mutableCopy() as! NSMutableParagraphStyle
            paragraph.paragraphSpacingBefore = 0
            body.addAttribute(.paragraphStyle, value: paragraph,
                range: (body.string as NSString).paragraphRange(for: NSRange(location: 0, length: 0)))
        }
        let spacer = NSMutableParagraphStyle()
        spacer.minimumLineHeight = leading
        spacer.maximumLineHeight = leading
        spacer.paragraphSpacingBefore = 0
        spacer.paragraphSpacing = 0
        spacer.lineSpacing = 0
        let text = NSMutableAttributedString(string: "\n", attributes: [
            .font: NSFont.systemFont(ofSize: 0.1), .foregroundColor: NSColor.clear,
            .paragraphStyle: spacer, leadingSpacerAttribute: NSNumber(value: Double(leading))])
        text.append(body)
        return (text, 0, leading)
    }

    /// How a storage write was done.
    enum Write: Equatable {
        case unchanged
        /// Only the characters from `from` on were replaced (the rows before it did not change).
        case tail(from: Int)
        case full
    }

    #if DEBUG
    /// Probe control: always rewrite the whole storage (the pre-fix behaviour).
    nonisolated(unsafe) static var fullWritesForTesting = false
    /// Explicit diagnostic only; never enabled by a render path or a timing arm.
    nonisolated(unsafe) static var diagnoseWritesForTesting = false
    nonisolated(unsafe) static var lastWriteDiagnosticForTesting = ""
    #endif

    /// Puts `text` in `storage`, replacing only what changed. A thinking flush changes the LAST step of a
    /// run, so the paragraphs before it keep their layout: the common prefix is found on the characters,
    /// snapped back to a paragraph start, and trusted only when its attributes are equal too (the timeline
    /// reuses its decoration object per run so that they are, see TranscriptDoc.runDecoration).
    @discardableResult
    static func write(_ text: NSAttributedString, to storage: NSTextStorage) -> Write {
        #if DEBUG
        if diagnoseWritesForTesting { lastWriteDiagnosticForTesting = "" }
        if fullWritesForTesting {
            if diagnoseWritesForTesting { lastWriteDiagnosticForTesting = "forced-full" }
            storage.setAttributedString(text); return .full
        }
        #endif
        // Compare like with like: a text storage fixes its attributes (a glyph the font lacks gets a
        // fallback font, a paragraph takes one paragraph style), so the incoming text is fixed the same way
        // before it is compared with what is installed.
        let incoming = NSMutableAttributedString(attributedString: text)
        incoming.fixAttributes(in: NSRange(location: 0, length: incoming.length))
        storage.ensureAttributesAreFixed(in: NSRange(location: 0, length: storage.length))
        let old = storage.string as NSString, new = incoming.string as NSString
        let limit = min(old.length, new.length)
        var p = 0
        while p < limit, old.character(at: p) == new.character(at: p) { p += 1 }
        if p == old.length, p == new.length, storage.isEqual(to: incoming) {
            #if DEBUG
            if diagnoseWritesForTesting { lastWriteDiagnosticForTesting = "unchanged" }
            #endif
            return .unchanged
        }
        // Back to the start of the paragraph the first difference falls in.
        while p > 0, new.character(at: p - 1) != 0x0A { p -= 1 }
        guard p > 0 else {
            #if DEBUG
            if diagnoseWritesForTesting { lastWriteDiagnosticForTesting = "no-paragraph-prefix old=\(old.length) new=\(new.length)" }
            #endif
            storage.setAttributedString(text)
            return .full
        }
        guard storage.attributedSubstring(from: NSRange(location: 0, length: p))
                .isEqual(to: incoming.attributedSubstring(from: NSRange(location: 0, length: p))) else {
            #if DEBUG
            if diagnoseWritesForTesting {
                var at = 0, mismatch = "unknown"
                while at < p {
                    var leftRange = NSRange(), rightRange = NSRange()
                    let left = storage.attributes(at: at, effectiveRange: &leftRange)
                    let right = incoming.attributes(at: at, effectiveRange: &rightRange)
                    if let key = Set(left.keys).union(right.keys).sorted(by: { $0.rawValue < $1.rawValue }).first(where: { key in
                        let a: [String: Any] = left[key].map { ["value": $0] } ?? [:]
                        let b: [String: Any] = right[key].map { ["value": $0] } ?? [:]
                        return !NSDictionary(dictionary: a).isEqual(to: b)
                    }) {
                        mismatch = "at=\(at) key=\(key.rawValue) old=\(String(describing: left[key])) new=\(String(describing: right[key]))"
                        break
                    }
                    at = min(p, min(NSMaxRange(leftRange), NSMaxRange(rightRange)))
                }
                lastWriteDiagnosticForTesting = "attribute-prefix p=\(p) " + String(mismatch.prefix(1200))
            }
            #endif
            storage.setAttributedString(text)
            return .full
        }
        #if DEBUG
        if diagnoseWritesForTesting { lastWriteDiagnosticForTesting = "tail p=\(p) old=\(old.length) new=\(new.length)" }
        #endif
        storage.replaceCharacters(in: NSRange(location: p, length: old.length - p),
                                  with: incoming.attributedSubstring(from: NSRange(location: p, length: new.length - p)))
        return .tail(from: p)
    }

    func updateNSView(_ tv: NSTextView, context: Context) {
        let _ = RenderWatch.tick("LiveTailFragment", context: renderContext)
        let coordinator = context.coordinator
        coordinator.onToggleFold = onToggleFold
        coordinator.onToggleRun = onToggleRun
        coordinator.onToggleTool = onToggleTool
        let rows = messages, noteActions = rowActions
        (tv as? TranscriptTextView)?.infoMessages = { rows }
        (tv as? TranscriptTextView)?.infoRecorded = noteActions?.recordedMessageInfo
        (tv as? TranscriptTextView)?.infoLiveTranscript = noteActions?.messageInfoTranscript
        // The newest rows use the SAME on-demand Open With host as the settled document.
        // No application list is queried here: the route/resolver are read only on a menu action.
        (tv as? TranscriptTextView)?.linkOpenRoute = noteActions?.linkRoute
        (tv as? TranscriptTextView)?.linkTargetResolver = LinkOpen.toolRowResolver(
            messages: rows, route: noteActions?.linkRoute)
        coordinator.onNoteAction = { action, id in
            guard let noteActions, let m = rows.first(where: { $0.id == id }) else { return false }
            return OperatorNoteCard.perform(action, message: m, actions: noteActions)
        }
        // A file reference has ONE opener (NoteFileRefs.open, through the pane): a host without it cannot
        // check the project boundary, so it opens nothing.
        coordinator.onOpenFileRef = { ref in noteActions?.openFileRef?(ref) }
        coordinator.onRunInTerminal = noteActions?.runInTerminal
        coordinator.onOpenPath = noteActions?.openFile
        coordinator.onProjectRoots = noteActions?.linkRoute?.ownProjectRoots
        coordinator.onOpenRoadmapRef = noteActions?.openRoadmapRef
        coordinator.onOpenSquadron = noteActions?.openSquadron
        coordinator.onFlash = noteActions?.flash
        coordinator.onCopyToComposer = noteActions?.copyToComposer
        coordinator.onOptionsSelectionChanged = noteActions?.onOptionsSelectionChanged
        coordinator.onOpenTable = { id, ordinal in
            guard let m = rows.first(where: { $0.id == id }),
                  let table = TranscriptDoc.tableAt(m.text, ordinal: ordinal) else { return }
            FullTableWindow.show(table: table)
        }
        let style = self.style
        let pad = Self.bottomRoom(density: style.densityScale)
        (tv.layoutManager as? BubbleLayoutManager)?.bubbleVerticalPad = pad
        (tv.layoutManager as? BubbleLayoutManager)?.bubbleRadius = ChatAppearancePrefs.bubbleRadius
        (tv.textContainer as? TranscriptBubbleTextContainer)?.lane = style.rowLook.lane
        let folds = expanded, runs = expandedRuns, one = single
        let install: () -> Void = { [weak tv, weak coordinator] in
            guard let tv, let coordinator, let storage = tv.textStorage else { return }
            let ready = Self.hosted(Self.fragment(rows, style: style, expanded: folds, expandedRuns: runs, single: one))
            let oldLeading = coordinator.leading
            tv.textContainerInset = .zero
            let how = Self.write(ready.text, to: storage)
            (tv.layoutManager as? BubbleLayoutManager)?.transcriptPaintRole = "tail"
            (tv.layoutManager as? BubbleLayoutManager)?.transcriptPaintSourceCount = ready.text.length > 0 ? rows.count : 0
            coordinator.trail = ready.trail
            coordinator.leading = ready.leading
            coordinator.bottomRoom = pad
            if how != .unchanged || oldLeading != ready.leading { coordinator.heights = [:] }
            #if DEBUG
            coordinator.writesForTesting.append(how)
            if coordinator.writesForTesting.count > 256 { coordinator.writesForTesting.removeFirst(128) }
            #endif
        }
        coordinator.rebuild = install
        let key = Self.key(messages, style: style, expanded: expanded, expandedRuns: expandedRuns, single: single)
        guard coordinator.key != key else { return }
        coordinator.key = key
        install()
    }

    /// The view's height at `width`: the text, the space the document would put under it, and room for a
    /// bubble's bottom edge (the layout manager draws it `bottomRoom` below the last line; `tailSpaced`
    /// takes that room back out of the row's slot).
    static func height(_ tv: NSTextView, width w: CGFloat, trail: CGFloat, bottomRoom: CGFloat, leading: CGFloat? = nil) -> CGFloat? {
        guard let container = tv.textContainer, let lm = tv.layoutManager else { return nil }
        container.size = NSSize(width: w, height: .greatestFiniteMagnitude)
        lm.ensureLayout(for: container)
        // usedRect includes extraLineFragmentRect after a terminating LF. Only actual glyph lines
        // belong to this row; the next row supplies its own paragraph's leading gap.
        let realBottom = lm.numberOfGlyphs > 0
            ? lm.lineFragmentRect(forGlyphAt: lm.numberOfGlyphs - 1, effectiveRange: nil).maxY : 0
        // The embedded authored gap is already part of realBottom. Exclude it from pixel rounding
        // and add it once, retaining fractional Console leading without another view-origin offset.
        let embeddedLeading: CGFloat
        if let storage = tv.textStorage, storage.length > 0,
           let value = storage.attribute(leadingSpacerAttribute, at: 0, effectiveRange: nil) as? NSNumber {
            embeddedLeading = CGFloat(value.doubleValue)
        } else { embeddedLeading = 0 }
        if embeddedLeading > 0 {
            return ceil(realBottom - embeddedLeading) + embeddedLeading + trail + bottomRoom
        }
        return ceil(realBottom) + (leading ?? tv.textContainerInset.height) + trail + bottomRoom
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView tv: NSTextView, context: Context) -> CGSize? {
        defer { (tv.layoutManager as? BubbleLayoutManager)?.transcriptPaintLayoutAt = ProcessInfo.processInfo.systemUptime }
        guard let w = proposal.width, w > 0, w.isFinite else { return nil }
        let coordinator = context.coordinator
        if let cached = coordinator.heights[w] { return CGSize(width: w, height: cached) }
        guard let h = Self.height(tv, width: w, trail: coordinator.trail, bottomRoom: coordinator.bottomRoom, leading: coordinator.leading) else { return nil }
        coordinator.heights[w] = h
        return CGSize(width: w, height: h)
    }
}

extension TranscriptFragmentHost {
    /// Room kept under the text for a bubble's bottom edge (BubbleLayoutManager.bubbleVerticalPad).
    static func bottomRoom(density: CGFloat) -> CGFloat { 5 * density }

    /// How a hosted fragment's slot differs from its view: the stack's own spacing is cancelled above
    /// (the fragment carries the document's leading gap), and a row with nothing of its own under the
    /// fragment gives the bottom room back. ONE function for the view modifier and the spacing tests.
    static func slotInsets(density: CGFloat, underFragment: Bool) -> (top: CGFloat, bottom: CGFloat) {
        return (-(ChatTranscriptView.tailRowSpacing * density), underFragment ? -bottomRoom(density: density) : 0)
    }
}

extension View {
    /// A hosted document fragment as a row of the transcript's stack (see `slotInsets`): with it, two
    /// hosted rows sit as far apart as the document puts the same two fragments.
    func tailSpaced(density: CGFloat, underFragment: Bool = true) -> some View {
        let insets = TranscriptFragmentHost.slotInsets(density: density, underFragment: underFragment)
        return self.padding(.top, insets.top).padding(.bottom, insets.bottom)
    }
}

extension ChatTranscriptView {
    /// Adjacent closed status banners share the document's native paragraph flow. Separate 1x
    /// representables snap their origins to whole pixels (R30:30/29pt instead of29.5pt in Console).
    /// Ordinary/card/open/queued/New boundaries remain separate; stored rows and actions stay intact.
    enum TailStatus: Equatable { case none, member, head([CommandemChat.ChatMessage]) }
    static func tailStatus(_ displayed: [CommandemChat.ChatMessage], at idx: Int, split: Int,
                           boundary: Int?, expanded: Set<UUID> = []) -> TailStatus {
        guard idx >= split, displayed.indices.contains(idx), isClosedTailStatus(displayed[idx], expanded: expanded) else { return .none }
        func closed(_ index: Int) -> Bool { isClosedTailStatus(displayed[index], expanded: expanded) }
        var start = idx, end = idx + 1
        while start > split, start != boundary, closed(start - 1) { start -= 1 }
        while end < displayed.count, end != boundary, closed(end) { end += 1 }
        guard end - start > 1 else { return .none }
        return idx == start ? .head(Array(displayed[start..<end])) : .member
    }

    static func isClosedTailStatus(_ m: CommandemChat.ChatMessage, expanded: Set<UUID>) -> Bool {
        guard !HarnessLookSwitch.expandAllNotes,
              HarnessLookSwitch.note == .shipped || HarnessLookSwitch.note == .dispatch,
              !m.queued, !expanded.contains(m.id), let card = OperatorNoteCard.card(for: m) else { return false }
        return OperatorNoteKind.classify(card.message).kind == .status
    }

    /// How a live-tail row takes part in a thinking run.
    enum TailThinking: Equatable {
        /// Not a timeline row: the ordinary SwiftUI row draws it.
        case none
        /// Inside a run another view draws (the run's head, or StreamingTail for the trailing run).
        case member
        /// The first row of a run: draws the whole run as one block.
        case head([CommandemChat.ChatMessage])
    }

    /// The run a tail row belongs to. Runs are strictly adjacent thinking rows, never crossing the "New"
    /// divider (the settled document splits there too). The run that ends the transcript belongs to
    /// StreamingTail when it is on screen, so the in-progress thought joins it as its latest step.
    static func tailThinking(_ displayed: [CommandemChat.ChatMessage], at idx: Int, split: Int,
                             boundary: Int?, streamOwnsTrailing: Bool) -> TailThinking {
        guard displayed.indices.contains(idx), TranscriptDoc.isTimelineThinking(displayed[idx]) else { return .none }
        var start = idx
        while start > split, start != boundary, TranscriptDoc.isTimelineThinking(displayed[start - 1]) { start -= 1 }
        var end = idx + 1
        while end < displayed.count, end != boundary, TranscriptDoc.isTimelineThinking(displayed[end]) { end += 1 }
        if end == displayed.count, streamOwnsTrailing { return .member }
        return idx == start ? .head(Array(displayed[start..<end])) : .member
    }

    /// How many rows at the end of the live tail are the trailing thinking run (0 when the transcript ends
    /// in anything else, or when the whole window is in the settled document).
    static func trailingThinkingCount(_ displayed: [CommandemChat.ChatMessage], split: Int, boundary: Int?) -> Int {
        var start = displayed.count
        while start > split, start != boundary, TranscriptDoc.isTimelineThinking(displayed[start - 1]) { start -= 1 }
        return displayed.count - start
    }
}

private struct TranscriptRowActionsKey: EnvironmentKey {
    static let defaultValue: ChatRowActions? = nil
}

extension EnvironmentValues {
    /// The pane's row actions, for the transcript's document-built blocks (see ChatTranscriptView.body).
    var transcriptRowActions: ChatRowActions? {
        get { self[TranscriptRowActionsKey.self] }
        set { self[TranscriptRowActionsKey.self] = newValue }
    }
}

/// The line between the transcript and the composer.
///
/// Owner, 2026-11-13 ("the placement of this horizontal line is kinda awkward"): it was a system `Divider`,
/// brighter than anything the chat look draws, sitting directly under the last reply. It is the composer's
/// top edge, so it takes the transcript palette's hairline tone (the same ink and strength as the exchange
/// hairline); with the colour layer off it stays the system divider. It carries its own breathing room
/// (`gap`, about what two messages have between them) ABOVE the line, outside the scrolled content: growing
/// the transcript's bottom sentinel instead moved the saved-history reader's geometry and broke two of its
/// mounted acceptance tests (ChatHistoryMountedShortFoldedAcceptanceTests, 2026-11-13).
struct TranscriptComposerEdge: View {
    let palette: TranscriptPalette?
    static let strength = 0.14
    static let gap: CGFloat = 10

    var body: some View {
        if let palette {
            Rectangle().fill(palette.swiftUI(.ink).opacity(Self.strength)).frame(height: 1)
                .padding(.top, Self.gap)
                .accessibilityHidden(true)
        } else {
            Divider().padding(.top, Self.gap)
        }
    }
}
