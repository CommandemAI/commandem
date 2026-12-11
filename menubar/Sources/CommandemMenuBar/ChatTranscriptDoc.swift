import AppKit
import SwiftUI

// The TextKit-backed SETTLED-transcript surface (phase 146's endgame lever).
//
// WHY THIS EXISTS: after the row flattening (merged markdown runs, overlay
// footer), the mono table fallback, and the pop-up deferrals, the app STILL
// wedged on the mount pass over a heavy resumed transcript -- 2026-08-13
// 04:23Z + 04:25Z on build 1118, an auto-restart LOOP, and the capture is
// pure stack machinery: explicitAlignment 1188 / StackLayout 782, views=none,
// zero pop-up frames. The residual is the ARCHITECTURE: a LazyVStack of
// deep per-row SwiftUI trees re-proposed under the pane's fan-out. Making
// rows cheaper bounded the class; it could not eliminate it.
//
// So settled history stops being SwiftUI rows at all. Everything painted
// EXCEPT the live tail renders through ONE NSTextView as a styled document
// (the FilesPane-editor precedent: TextKit's sizeThatFits is a cheap,
// cache-friendly answer, not a stack recursion). The live tail -- the last
// few messages, the streaming bubble, the composer -- keeps the full SwiftUI
// path and every interactive affordance.
//
// AFFORDANCE CHANGES, stated plainly (the settled region only):
//   - No per-message action bar / ellipsis / Edit&rewind / Reply targets.
//     Copy works BETTER (native selection across the whole history); the
//     History tab and the live tail keep the full affordances.
//   - Tool rows are one-line summaries; they do not expand in place.
//   - Over-fold content renders folded, and the elision line itself carries
//     the "Show full message" link (an expanded body carries "Fold") -- the
//     toggle routes through the same "fold" dispatch as the hover bar, so a
//     fold is expandable in place even where the bar is absent or flaky.
//   - Settled history reads as a document (role-labeled turns), not bubbles.
//   - Find-in-chat jumps to the settled block, not the exact old message.
//
// DISPLAY CONTRACTS HONORED: layoutBudget (12k) still bounds what is
// painted; contentFold bounds each message's text; the show-earlier banner
// and hidden-history math are untouched (the doc renders a SLICE of the same
// displayed window the rows rendered).
enum TranscriptDoc {

    // MARK: - Style

    /// Marks a range as sitting inside a chat bubble; the value is a
    /// `BubbleDecoration`. Drawn by BubbleLayoutManager -- an ATTRIBUTE costs
    /// no layout, which is the whole doctrine of this renderer.
    static let bubbleAttr = NSAttributedString.Key("commandemBubble")

    /// Inner block decoration (code / quote), a SEPARATE key on purpose: a
    /// second value on `bubbleAttr` would split the message run and shatter one
    /// bubble into three. Different keys nest cleanly.
    /// Code-fence payloads for the per-block copy control, addressed by index.
    ///
    /// Copy payloads keyed by CONTENT HASH, not a per-build index.
    ///
    /// This is the fix for "the copy button behaves oddly." The old design was a
    /// global `[String]` indexed by registration order and RESET at the start of
    /// every build -- so an id embedded in an on-screen URL was only valid until
    /// the NEXT build of ANY transcript. With the pinned second pane (two
    /// TranscriptDoc instances sharing this static), or a rebuild between
    /// mouse-down and click, one build's reset reindexed the other's live ids:
    /// a click then copied the WRONG block or failed outright. A content hash is
    /// stable across rebuilds AND collision-free across panes (same content ->
    /// same id; different content -> different id), so an on-screen id always
    /// resolves to its own block. The checkmark state (recentCopy) was already
    /// hash-keyed for exactly this reason; the payload lookup now matches it.
    private static let copyLock = NSLock()
    private static var copyPayloads: [Int: String] = [:]

    static func resetCopyPayloads() {
        copyLock.lock(); copyPayloads.removeAll(); copyLock.unlock()
    }

    static func registerCopyPayload(_ s: String) -> Int {
        let h = s.hashValue
        copyLock.lock(); defer { copyLock.unlock() }
        copyPayloads[h] = s
        // Bounded by DISTINCT block contents across the session (each already
        // held in the message model). A generous cap guards a pathological
        // session; visible blocks re-register on the next build, so a trim
        // only ever drops off-screen entries -- EXCEPT one: `optionChecked`
        // (below) holds ids independent of any rebuild, surviving until the
        // user sends or clears them, so a CHECKED multi-select option is
        // "on-screen" by that definition even between rebuilds. The old
        // `copyPayloads = [h: s]` wipe didn't know that and could evict a
        // just-checked option's payload the moment enough OTHER content
        // (a busy session streaming new code blocks) crossed the cap --
        // `optionIsChecked` stayed true (a separate, unbounded store), so the
        // checkbox kept showing checked, but `optionsend`'s `compactMap {
        // copyPayload($0) }` silently dropped it, so "Use N selected" did
        // nothing: no error, no composer text, no rebuild (owner report,
        // 2026-10-08, "I've seen this issue multiple times" -- exactly what a
        // busy multi-agent session streaming lots of distinct blocks would
        // trigger repeatedly). Protect currently-checked entries from the
        // trim; only truly idle ones are dropped.
        if copyPayloads.count > 4096 {
            let protect = optionChecked
            copyPayloads = copyPayloads.filter { protect.contains($0.key) }
            copyPayloads[h] = s
        }
        return h
    }

    /// Run in Terminal links carry an opaque random token, never the content-hash index. A token is minted
    /// when the card's chip is drawn and maps to that block's text only; an agent cannot write a working
    /// link because it cannot know a token (security review, Mission m-a169a43c).
    private static var runTokens: [String: String] = [:]
    private static var runTokenOrder: [String] = []

    static func registerRunToken(_ command: String) -> String {
        let token = UUID().uuidString
        copyLock.lock(); defer { copyLock.unlock() }
        runTokens[token] = command
        runTokenOrder.append(token)
        // Old renders' tokens go on a bounded FIFO; only on-screen cards need a live one.
        if runTokenOrder.count > 512 {
            for old in runTokenOrder.prefix(128) { runTokens.removeValue(forKey: old) }
            runTokenOrder.removeFirst(128)
        }
        return token
    }

    static func runPayload(token: String) -> String? {
        copyLock.lock(); defer { copyLock.unlock() }
        return runTokens[token]
    }

    static func copyPayload(_ i: Int) -> String? {
        copyLock.lock(); defer { copyLock.unlock() }
        return copyPayloads[i]
    }

    /// Option id -> the ordered ids of the block it belongs to, so a tap can
    /// report the whole question (DecisionCapture). Same hash keys and lock as
    /// copyPayloads; cleared with them, bounded by the same session content.
    private static var optionBlockIDs: [Int: [Int]] = [:]
    private static var optionBlockMulti = Set<Int>()

    static func registerOptionBlock(_ ids: [Int], multi: Bool) {
        copyLock.lock(); defer { copyLock.unlock() }
        if optionBlockIDs.count > 4096 { optionBlockIDs.removeAll(); optionBlockMulti.removeAll() }
        for id in ids { optionBlockIDs[id] = ids; if multi { optionBlockMulti.insert(id) } }
    }

    /// The decision a tap on option `i` (single-select) records, or nil.
    static func decisionPick(forOption i: Int) -> DecisionPick? {
        copyLock.lock(); defer { copyLock.unlock() }
        guard let ids = optionBlockIDs[i], let pos = ids.firstIndex(of: i) else { return nil }
        return DecisionPick(options: ids.compactMap { copyPayloads[$0] }, chosen: [pos], multi: false)
    }

    /// The decision "Use N selected" records for a multi-select block spec.
    static func decisionPick(blockSpec: String) -> DecisionPick? {
        let ids = blockSpec.split(separator: ",").compactMap { Int($0) }
        copyLock.lock(); defer { copyLock.unlock() }
        let chosen = ids.enumerated().filter { optionChecked.contains($0.element) }.map(\.offset)
        guard !ids.isEmpty, !chosen.isEmpty else { return nil }
        return DecisionPick(options: ids.compactMap { copyPayloads[$0] }, chosen: chosen, multi: true)
    }

    /// Transient per-block copy feedback (owner: "when the copy button is
    /// clicked it changes to a checkmark unless there's an error"). Keyed by
    /// payload CONTENT HASH, not the copyIndex -- indices are reassigned on
    /// every build (resetCopyPayloads); the content hash is stable within the
    /// process, which is all the ~1.5s confirmation window needs. Written by the
    /// click handler, read by the .code control below, cleared by time window.
    private static var recentCopy: (hash: Int, ok: Bool)?

    static func noteCopyResult(hash: Int, ok: Bool) {
        copyLock.lock(); recentCopy = (hash, ok); copyLock.unlock()
    }

    static func clearCopyResult() {
        copyLock.lock(); recentCopy = nil; copyLock.unlock()
    }

    /// nil = show the normal copy control; true = checkmark; false = error mark.
    /// Deliberately TIME-INDEPENDENT: timing is owned by the caller (set on
    /// click, clear on a timer), so this pure lookup can back the fragment
    /// cache key without a Date() that would bust the cache every render.
    static func copyResult(forHash h: Int) -> Bool? {
        copyLock.lock(); defer { copyLock.unlock() }
        guard let rc = recentCopy, rc.hash == h else { return nil }
        return rc.ok
    }

    /// The fragment-cache-key fragment for the current copy state. Empty when
    /// nothing is confirmed (the common case -- the cache is undisturbed);
    /// it changes when a block is copied or the confirmation clears, which is
    /// what lets a CACHED code fragment rebuild to show or hide the checkmark
    /// (the fragment cache is keyed by content+style, which a copy does not
    /// change, so without this the flip would never repaint).
    static func copyKeyComponent() -> String {
        copyLock.lock(); defer { copyLock.unlock() }
        guard let rc = recentCopy else { return "" }
        return "\(rc.hash):\(rc.ok)"
    }

    static let blockAttr = NSAttributedString.Key("commandemBlock")
    static let carriedSummaryBackgroundAttr = NSAttributedString.Key("commandemCarriedSummaryBackground")
    /// Coloured line bands and pills (BandDecoration); a separate key from the
    /// block/bubble ones because an attribute holds one value per range.
    static let bandAttr = NSAttributedString.Key("commandemBand")

    /// Interior text padding. Pane-relative lane width and side placement
    /// belong to TranscriptBubbleTextContainer, not a fixed opposite gutter.
    static let bubbleInset: CGFloat = 12
    /// Where a timeline dot's ink is centred, measured from its own origin (an advance box that starts at 0).
    static func timelineDotInkCentre(_ dot: Unicode.Scalar, font: NSFont) -> CGFloat {
        var glyph = CGGlyph(0)
        var unit = UniChar(dot.value)
        guard CTFontGetGlyphsForCharacters(font, &unit, &glyph, 1) else { return 0 }
        var ink = CGRect.zero
        CTFontGetBoundingRectsForGlyphs(font, .horizontal, &glyph, &ink, 1)
        return ink.midX
    }

    /// Every timeline dot is centred on one x: the latest step's 9pt dot is the reference, and each smaller
    /// bullet (and the "N more" row's dot) starts that much further right on its first line. The text still
    /// starts at the tab stop and wraps at the head indent, so the indent of the text does not change.
    static func timelineDotPara(_ base: NSParagraphStyle, dot: Unicode.Scalar, font: NSFont) -> NSParagraphStyle {
        let target = timelineDotInkCentre("\u{25CF}", font: NSFont.systemFont(ofSize: 9))
        let shift = max(0, target - timelineDotInkCentre(dot, font: font))
        guard shift > 0, let p = base.mutableCopy() as? NSMutableParagraphStyle else { return base }
        p.firstLineHeadIndent = base.firstLineHeadIndent + shift
        return p
    }
    /// The dots a timeline step list starts its paragraphs with: latest, earlier, and the "N more" row's.
    static let timelineDotScalars: Set<Unicode.Scalar> = ["\u{25CF}", "\u{2022}", "\u{00B7}"]

    /// The pref palette, mirrored from ChatAppearancePrefs.color (SwiftUI
    /// side). Kept in the same order so the Settings picker maps 1:1.
    static func bubbleNSColor(_ name: String) -> NSColor {
        switch name {
        case "None": return .clear
        case "Green": return .systemGreen
        case "Indigo": return .systemIndigo
        case "Purple": return .systemPurple
        case "Pink": return .systemPink
        case "Teal": return .systemTeal
        case "Orange": return .systemOrange
        case "Gray": return .systemGray
        case "Accent": return .controlAccentColor
        default: return .systemBlue
        }
    }

    struct Style: Hashable {
        var bodySize: CGFloat
        var designName: String
        /// The user's bubble-color pref (ChatAppearancePrefs vocabulary).
        var bubbleName: String = "Blue"
        /// Header prefs: either half can be turned off independently, and with
        /// both off a turn carries no header line at all.
        var showSender: Bool = true
        var showStamp: Bool = true
        var showInfoDot: Bool = false
        /// Bubble corner radius (the "rectangular boxes" complaint made a
        /// preference): one number for BOTH renderers, so the settled document
        /// and the live SwiftUI tail stop disagreeing (doc drew 12 beside the
        /// tail's 16, and the seam read as boxy).
        var bubbleRadius: CGFloat = 14
        /// The old always-visible action line under each message. OFF by
        /// default since the hover bar landed -- the owner's ask verbatim: "a
        /// menu that appears on mouseover instead of the row of text below
        /// each message". The row survives as an opt-in for anyone who wants
        /// tap targets without hovering.
        var inlineActions: Bool = false
        var agentName: String = "Assistant"
        /// Fold 2+ step runs to one line (the owner's default); the Settings
        /// toggle turns it off for always-expanded rows. Rides Style so a
        /// flip re-keys the document.
        var foldSteps: Bool = true
        /// Read on each style construction, so one-shot presets take effect
        /// without a relaunch and fragment caches distinguish long-message styles.
        var longUserStyle: LongUserBubbleStyle = .current
        /// U2 global transcript values (TranscriptLookPrefs). They ride Style so a
        /// change re-keys the document and every cached fragment. Defaults are the
        /// pre-U2 look so non-chat users of Style (roadmap) are unchanged.
        var familyName: String? = nil
        var lineSpacing: CGFloat = 0
        var densityScale: CGFloat = 1
        /// The structural look (design review 11). Defaults are today's look.
        var userFill: TranscriptLookPrefs.UserFill = .solid
        var agentFill: TranscriptLookPrefs.AgentFill = .none
        var measure: CGFloat = 0
        var column: TranscriptLookPrefs.Column = .leading
        /// Colour layer (review 14). `off` for every non-chat surface.
        var colour: ChatColourLevel = .off
        /// Harness-only design variants (ChatNoteLookVariants.swift); today's look unless the harness switch is set.
        var noteLook: NoteLookVariant = HarnessLookSwitch.note
        var thinkLook: ThinkLookVariant = HarnessLookSwitch.think
        /// The chat's project directory and the file-index epoch (NoteFileRefs): a file reference in a note
        /// is a link only when it resolves inside this directory. nil on every surface without a project.
        var fileRoot: String? = nil
        var fileRefEpoch: Int = 0
        /// Appearance and accent the palette is resolved for; the palette key
        /// rides the fragment key, so a light/dark, theme, accent or status
        /// palette change rebuilds fragments instead of serving stale colours.
        var dark: Bool = true
        var providerSeeds: ProviderSeedContext = .production
        var accentName: String = "system"
        /// The chat's project directory (TranscriptMedia): local Markdown
        /// media renders only from inside it. nil on every non-chat surface.
        var mediaRoot: String? = nil
        /// TranscriptMedia.epoch when the root was set: an answered reference rebuilds the rows that showed a reserved box.
        var mediaEpoch: Int = 0
        var flat: Bool { bubbleName == "None" }
        /// Headings follow chat zoom (review 14 defect 4: `scale: 1` was
        /// hard-coded, so at 120% the body grew and the headings did not).
        /// Other surfaces that share this builder (the roadmap draws at a
        /// 12pt body) keep their fixed heading sizes.
        var headingScale: CGFloat {
            colour == .off ? 1 : bodySize / ChatAppearancePrefs.basePointSize
        }
        /// Tokens for this style. A dictionary lookup (cached by palette key).
        var palette: TranscriptPalette { TranscriptPalette.current(dark: dark, accentName: accentName, providerSeeds: providerSeeds) }
        /// Identity of the palette inputs, for cache keys. Cheap (no palette build).
        var paletteKey: String {
            TranscriptPalette.makeKey(.init(dark: dark, accent: TranscriptPalette.accent(named: accentName, dark: dark),
                                            status: StatusPalette.style, theme: ThemeStore.current, providerSeeds: providerSeeds))
        }

        var body: NSFont {
            TranscriptDoc.nsFont(size: bodySize, designName: designName, family: familyName)
        }

        /// Apply the U2 look from the pane-supplied typed value.
        mutating func apply(look: TranscriptLookPrefs.Values) {
            familyName = look.family
            lineSpacing = look.lineSpacingPoints
            densityScale = look.densityScale
            userFill = look.userFill
            agentFill = look.agentFill
            measure = look.measure
            column = look.column
            colour = look.colour
        }
        var mono: NSFont { NSFont.monospacedSystemFont(ofSize: max(bodySize - 1, 9), weight: .regular) }
        var chrome: NSFont { NSFont.systemFont(ofSize: 10, weight: .semibold) }
    }

    static func nsFont(size: CGFloat, designName: String,
                       weight: NSFont.Weight = .regular, family: String? = nil) -> NSFont {
        // A selected, installed family supersedes the font design; an
        // unavailable one falls through to the design at the same size.
        if let family, let f = TranscriptLookPrefs.FamilyResolver.nsFont(
            family: family, size: size, bold: weight.rawValue >= NSFont.Weight.semibold.rawValue) {
            return f
        }
        let base = NSFont.systemFont(ofSize: size, weight: weight)
        let design: NSFontDescriptor.SystemDesign?
        switch designName {
        case "Monospaced": design = .monospaced
        case "Rounded": design = .rounded
        case "Serif": design = .serif
        default: design = nil
        }
        guard let design,
              let desc = base.fontDescriptor.withDesign(design),
              let f = NSFont(descriptor: desc, size: size) else { return base }
        return f
    }

    private static func bolded(_ f: NSFont) -> NSFont {
        NSFontManager.shared.convert(f, toHaveTrait: .boldFontMask)
    }
    private static func italicized(_ f: NSFont) -> NSFont {
        NSFontManager.shared.convert(f, toHaveTrait: .italicFontMask)
    }

    private static func paragraph(spacing: CGFloat = 0, headIndent: CGFloat = 0) -> NSParagraphStyle {
        let p = NSMutableParagraphStyle()
        p.paragraphSpacing = spacing
        p.headIndent = headIndent
        // A small inter-line gap so inline-code `.backgroundColor` fills on
        // consecutive lines don't ABUT into one grey column that reads as
        // overlapping lines on a code-dense message (owner report). No
        // line-height compression exists, so this only separates, never shrinks.
        p.lineSpacing = 2
        return p
    }

    // MARK: - Inline resolution

    /// Resolve an AttributedString (Foundation inline intents from
    /// inlineMarkdown, or SwiftUI foregroundColor runs from SyntaxHighlight)
    /// into concrete NSFont/NSColor attributes an NSTextView renders.
    /// SwiftUI resolves these intents inside Text; TextKit does not, so the
    /// doc builder must.
    enum InlineLinkPolicy {
        case message
        case note(root: String?)
    }

    static func resolveInline(_ a: AttributedString, base: NSFont,
                              color: NSColor = .labelColor,
                              codeColor: NSColor? = nil,
                              linkPolicy: InlineLinkPolicy = .message) -> NSAttributedString {
        let out = NSMutableAttributedString()
        for run in a.runs {
            let text = String(a.characters[run.range])
            var font = base
            var attrs: [NSAttributedString.Key: Any] = [:]
            if let intent = run.inlinePresentationIntent {
                if intent.contains(.stronglyEmphasized) { font = bolded(font) }
                if intent.contains(.emphasized) { font = italicized(font) }
                if intent.contains(.code) {
                    font = NSFont.monospacedSystemFont(ofSize: base.pointSize - 1,
                                                       weight: .regular)
                    attrs[.backgroundColor] = NSColor.adaptive(.secondaryLabelColor, alpha: 0.12)
                }
            }
            var fg = color
            if let codeColor, run.inlinePresentationIntent?.contains(.code) == true { fg = codeColor }
            if let c = run.foregroundColor { fg = NSColor(c) }
            let link: URL?
            switch linkPolicy {
            case .message:
                // Agent text can never carry a Run in Terminal link: only the card's own chip may.
                if let authored = run.link, authored.scheme == "commandem-chat",
                   authored.host?.lowercased() == "runterminal" { link = nil } else { link = run.link }
            case .note(let root):
                if let authored = run.link {
                    // Temporary: the note's bare-reference pass must not turn a
                    // rejected Markdown label such as README.md back into a link.
                    attrs[noteMarkdownLinkAttr] = true
                    link = admittedNoteMarkdownLink(authored, root: root)
                } else { link = nil }
            }
            if let link {
                attrs[.link] = link
                fg = NSColor.linkColor
                // Explicit now that the view's default link styling is
                // neutralized to cursor-only (see makeNSView).
                attrs[.underlineStyle] = NSUnderlineStyle.single.rawValue
            }
            attrs[.font] = font
            attrs[.foregroundColor] = fg
            out.append(NSAttributedString(string: text, attributes: attrs))
        }
        return out
    }

    // MARK: - Fragments (one message -> one attributed chunk, cached)

    private static var fragCache: [String: NSAttributedString] = [:]
    private static var fragOrder: [String] = []
    private static let fragLock = NSLock()
    private static let fragLimit = 2000

    /// The note sender's identity (role, provider, profile, tab-open) folded
    /// into the key so a change repaints the card. Main-thread only: off main
    /// the live lookup is skipped and the card's own header facts still key it.
    private static func operatorSenderToken(_ m: CommandemChat.ChatMessage) -> String {
        guard Thread.isMainThread else { return "-" }
        return MainActor.assumeIsolated { OperatorNoteSender.resolve(for: m)?.cacheToken ?? "-" }
    }

    /// Notes and step blocks use solved palette inks even when ordinary transcript colour is Off.
    /// Keep that identity through both the inner fragment cache and its document/host owners.
    /// Ordinary Off messages retain their existing appearance-following system-colour cache path.
    static func paletteCacheKey<Messages: Collection>(_ messages: Messages, style: Style) -> String
        where Messages.Element == CommandemChat.ChatMessage {
        if style.colour != .off { return style.paletteKey }
        let hasPaletteConsumer = messages.contains { message in
            if style.noteLook != .today, message.role == "user",
               message.automaticReason == .operatorNote
                || (message.historical && message.text.hasPrefix(ChatAutomaticReason.operatorNote.wirePrefix)) {
                return true
            }
            return style.thinkLook != .today
                && (message.role == "thinking" || isSavedActivityGroupMember(message))
        }
        return hasPaletteConsumer ? style.paletteKey : "-"
    }

    static func fragmentKey(_ m: CommandemChat.ChatMessage, style: Style,
                            grouped: Bool = false, rule: Bool = false) -> String {
        let noteStamp = m.role == "user" && (m.text.contains("[operator") || m.text.contains("[note"))
            ? ":rel=" + OperatorNoteCard.relativeStamp(m.timestamp, now: Date()) + ":who=" + operatorSenderToken(m)
                + ":root=" + (style.fileRoot ?? "-") + ":fe=\(style.fileRefEpoch)" : ""
        // A picture reference renders differently with and without a media
        // root (a remote one is a link only where a root exists).
        let mediaScope = (m.text.contains("![") ? ":mr=" + (style.mediaRoot ?? "-") : "")
            + (m.text.contains("@") ? ":le=\(ChatRefCache.shared.laneEpoch)" : "")
        let base = noteStamp + mediaScope + "\(m.automaticReason?.rawValue ?? ""):\(m.historical):\(m.toolImages.hashValue):\(style.agentName):\(m.id):\(m.role):\(m.text.count):\(m.text.hashValue):\(m.toolName):\(m.toolResult?.count ?? -1):\(m.toolProgress.hashValue):\(m.toolError):\(m.sidecarAnswer?.count ?? -1):\(m.queued):\(m.notSent):\(m.steering):\(m.timestamp.timeIntervalSince1970):\(style.bodySize):\(style.designName):\(style.familyName ?? "-"):\(style.lineSpacing):\(style.densityScale):\(style.bubbleName):\(style.showSender):\(style.showStamp):\(style.longUserStyle.rawValue):\(grouped):rule=\(rule):look=\(style.userFill.rawValue)/\(style.agentFill.rawValue)/\(style.measure)/\(style.column.rawValue)/\(style.colour.rawValue):pal=\(paletteCacheKey([m], style: style)):nl=\(style.noteLook.rawValue)/\(style.thinkLook.rawValue)"
        // A privacy label repaints only its own message.
        let source = (m.privacyLabel.map { ":pl=" + $0.cacheToken } ?? "") + ":source=\(m.sourceID):revision=\(m.recordRevision):bodyLimited=\(m.messageBodyTruncated):partial=\(m.historyPartial):kind=\(m.historyActivityKind):reportedError=\(m.historyReportedError)"
        let sourceBase = base + source + ":info=\(style.showInfoDot):steps=\(m.stepCount):earlier=\(m.earlierSteps)"
        // Fold the copy-confirmation state into the key ONLY for messages that
        // contain a fence -- so a copy busts just those fragments and leaves
        // every prose fragment's cache entry untouched.
        if m.text.contains("```") {
            var k = sourceBase + ":copy=" + copyKeyComponent()
            // Multi-select boxes are DISPLAY STATE too: a toggle rebuilds the
            // document, and without the checked set in the key the rebuild
            // served this fragment's CACHED unchecked rendering -- so the box
            // never visibly checked (owner, 2026-09-16: "i couldn't select any
            // of those boxes"). Same class of bug the copy checkmark had, same
            // fix. Scoped to messages that carry an options fence so ordinary
            // code blocks never rebuild on a toggle elsewhere.
            if m.text.contains("```options") {
                k += ":opts=" + optionKeyComponent()
            }
            return k
        }
        return sourceBase
    }

    static func fragment(_ m: CommandemChat.ChatMessage, style: Style,
                         grouped: Bool = false, rule: Bool = false) -> NSAttributedString {
        // The small thumbnail cache owns image reuse; the 2,000 text-fragment
        // cache must not retain thousands of attachments after eviction.
        if !m.toolImages.isEmpty || TranscriptMedia.mayHoldMedia(m.text, style: style) {
            return buildFragment(m, style: style, grouped: grouped, rule: rule)
        }
        let key = fragmentKey(m, style: style, grouped: grouped, rule: rule)
        fragLock.lock()
        if let hit = fragCache[key] { fragLock.unlock(); return hit }
        fragLock.unlock()
        let built = buildFragment(m, style: style, grouped: grouped, rule: rule)
        fragLock.lock()
        fragCache[key] = built
        fragOrder.append(key)
        if fragCache.count > fragLimit {
            fragCache.removeValue(forKey: fragOrder.removeFirst())
        }
        fragLock.unlock()
        return built
    }

    /// Real paragraph spacing instead of tiny-font blank lines. `before` is
    /// the inter-message gap (on the header line), `spacing` the intra-block
    /// gap, `indent` a body inset so a turn reads as a block, not a wall.
    static func para(before: CGFloat = 0, spacing: CGFloat = 0,
                     indent: CGFloat = 0, tail: CGFloat = 0,
                     align: NSTextAlignment = .natural) -> NSParagraphStyle {
        let ps = NSMutableParagraphStyle()
        ps.paragraphSpacingBefore = before
        ps.paragraphSpacing = spacing
        ps.headIndent = indent
        ps.firstLineHeadIndent = indent
        ps.tailIndent = tail
        ps.alignment = align
        return ps
    }

    private static func chrome(_ s: String, style: Style,
                               color: NSColor = .secondaryLabelColor) -> NSAttributedString {
        NSAttributedString(string: s, attributes: [
            .font: style.chrome, .foregroundColor: color,
        ])
    }

    private static func buildFragment(_ m: CommandemChat.ChatMessage,
                                      style: Style,
                                      expandedBody: Bool = false,
                                      expandedTool: Bool = false,
                                      grouped: Bool = false, rule: Bool = false) -> NSAttributedString {
        applyLook(buildFragmentRaw(m, style: style, expandedBody: expandedBody,
                                   expandedTool: expandedTool, grouped: grouped, rule: rule), style: style)
    }

    /// U2 post-pass over one finished fragment: the global line spacing on
    /// every paragraph (prose and code alike) and the transcript density on the
    /// inter-message gap (the first paragraph's leading space). Typography,
    /// intra-block spacing and raw text are untouched, so Copy/Export bytes and
    /// selection offsets cannot move. A no-op for the pre-U2 look.
    static func applyLook(_ fragment: NSAttributedString, style: Style) -> NSAttributedString {
        guard fragment.length > 0, style.lineSpacing != 0 || style.densityScale != 1 else { return fragment }
        let out = NSMutableAttributedString(attributedString: fragment)
        let full = NSRange(location: 0, length: out.length)
        out.enumerateAttribute(.paragraphStyle, in: full) { v, r, _ in
            let ps = ((v as? NSParagraphStyle) ?? NSParagraphStyle.default).mutableCopy() as! NSMutableParagraphStyle
            if style.lineSpacing != 0 { ps.lineSpacing = max(ps.lineSpacing, style.lineSpacing) }
            if r.location == 0 { ps.paragraphSpacingBefore *= style.densityScale }
            out.addAttribute(.paragraphStyle, value: ps, range: r)
        }
        return out
    }

    private static func buildFragmentRaw(_ m: CommandemChat.ChatMessage,
                                      style: Style,
                                      expandedBody: Bool = false,
                                      expandedTool: Bool = false,
                                      grouped: Bool = false, rule: Bool = false) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let ts = ChatMessageRow.chatTimestamp(m.timestamp)

        if m.earlierSteps > 0, m.role == "assistant" || m.role == "user" {
            out.append(chrome("\(m.earlierSteps) earlier steps not shown\n", style: style))
        }

        switch m.role {
        case "history_activity":
            out.append(ChatHistoryDocument.fragment(m, style: style, expanded: expandedBody))
        case "tool":
            // One-line summary: name, input, outcome. No in-place expansion
            // in the settled region (the affordance simplification).
            let declined = m.toolName == "AskUserQuestion" && m.toolError
            // Neutral-vs-alarm (CLAUDE.md 2026-10-13 evidence note): an
            // ordinary non-zero exit (or a missing PATH binary) renders as
            // a short "exit N" label in secondary styling, never the red
            // "✕" treatment real blocked/denied/sandbox/timeout/error
            // failures keep. See ChatMessage.isNeutralToolFailure.
            let neutralFailure = m.isNeutralToolFailure
            let mark = m.toolResult == nil ? "…"
                : (declined ? "?" : (neutralFailure ? CommandemChat.ChatMessage.neutralLabel(failureKind: m.failureKind, text: m.toolResult)
                                     : (m.toolError ? "✕" : "✓")))
            // Built from RUNS so the FILENAME is itself the clickable open-link
            // (underlined), not a separate "Open file" text action, and the
            // expand toggle is a down/up arrowhead right after it (owner:
            // "filenames underlined instead of an open-file link ... change
            // expand to a down arrow after the filename").
            let toolFont = NSFont.monospacedSystemFont(ofSize: 10, weight: .regular)
            // Colour layer: the row stays meta, the family glyph carries a hue
            // (Balanced+), and ONLY the outcome mark is coloured; a real
            // failure no longer reddens the whole row. `.off` keeps the
            // original single-ink row.
            let pal: TranscriptPalette? = style.colour == .off ? nil : style.palette
            let outcome: ToolOutcome = m.toolResult == nil ? .running
                : (declined ? .declined : (neutralFailure ? .neutral(mark)
                                           : (m.toolError ? .failed : .ok)))
            let toolColor: NSColor = pal?.color(.meta) ?? (declined || !m.toolError || m.toolResult == nil || neutralFailure
                ? .secondaryLabelColor : .systemRed)
            let rowPara = para(before: 8, spacing: 2)
            func toolRun(_ s: String, link: URL? = nil, underline: Bool = false,
                         color: NSColor? = nil, font: NSFont? = nil) -> NSAttributedString {
                var a: [NSAttributedString.Key: Any] = [
                    .font: font ?? toolFont, .foregroundColor: color ?? toolColor, .paragraphStyle: rowPara]
                if let link { a[.link] = link }
                if underline { a[.underlineStyle] = NSUnderlineStyle.single.rawValue }
                return NSAttributedString(string: s, attributes: a)
            }
            // An agent start is ONE phrase at every colour level: "Started agent: <description> (<type>)".
            let agentRow = ToolFamily.agentSummary(name: m.toolName, input: m.toolInput)
            if let pal, style.colour.atLeast(.balanced) {
                let family = ToolFamily.of(m.toolName)
                out.append(toolRun(family.glyph + " ", color: family.token.map { pal.color($0) }))
                if let agentRow {
                    let verb = ToolFamily.agentStartVerb
                    if agentRow.hasPrefix(verb + " ") {
                        out.append(toolRun(verb, color: outcome == .failed ? pal.color(.bad) : pal.color(.ink),
                                           font: NSFont.monospacedSystemFont(ofSize: 10, weight: .semibold)))
                        out.append(toolRun(String(agentRow.dropFirst(verb.count))))
                    } else {
                        out.append(toolRun(agentRow))
                    }
                } else if let verb = ToolFamily.verb(m.toolName) {
                    // Verb in ink (semibold); a failed run reddens ONLY the verb.
                    out.append(toolRun(verb, color: outcome == .failed ? pal.color(.bad) : pal.color(.ink),
                                       font: NSFont.monospacedSystemFont(ofSize: 10, weight: .semibold)))
                } else {
                    out.append(toolRun(m.toolName))
                }
            } else {
                out.append(toolRun("\u{2699} \(agentRow ?? m.toolName)"))
            }
            if !m.filePath.isEmpty {
                out.append(toolRun("  "))
                let name = (m.filePath as NSString).lastPathComponent
                out.append(toolRun(String(name.prefix(80)),
                                   link: linkURL(action: "open", message: m.id), underline: true))
            } else if agentRow == nil, !m.toolInput.isEmpty {
                out.append(toolRun("  " + String(m.toolInput.prefix(80))))
            }
            if let result = m.toolResult, !result.isEmpty {
                // ▾ collapsed / ▴ expanded -- click to toggle the result in place.
                out.append(toolRun(expandedTool ? "  \u{25B4}" : "  \u{25BE}",
                                   link: linkURL(action: "tool", message: m.id)))
            }
            if let pal {
                out.append(toolRun("  "))
                out.append(toolRun("\(mark)\n", color: pal.color(outcome.token)))
            } else {
                out.append(toolRun("  \(mark)\n"))
            }
            // A running Agent call: one continuation line with the sub-agent's
            // latest step (from `tool_progress`). Plain text in the same
            // document run, no extra view.
            if m.toolResult == nil, !m.toolProgress.isEmpty {
                out.append(toolRun("    \u{21B3} " + String(m.toolProgress.prefix(160)) + "\n"))
            }
            TranscriptImage.append(m.toolImages, to: out, style: style,
                                   name: TranscriptMedia.toolImageName(readPath: m.filePath))
            // EXPANDED tool result: the affordance the settled document used to
            // drop ("no in-place expansion in the settled region"). A link run
            // gives it back, and the output is capped like every other text
            // sink -- a 256KB tool dump is exactly the case a render cap exists
            // for.
            if expandedTool, let result = m.toolResult, !result.isEmpty {
                let slice = DisplaySlice.head(result, cap: DisplaySlice.rowCap)
                out.append(NSAttributedString(string: String(slice.shown) + "\n", attributes: [
                    .font: NSFont.monospacedSystemFont(ofSize: max(style.bodySize - 2, 9),
                                                       weight: .regular),
                    .foregroundColor: pal?.color(.meta) ?? NSColor.secondaryLabelColor,
                ]))
                if slice.hidden > 0 {
                    out.append(chrome("… +\(slice.hidden) more chars (open the file or History for all)\n",
                                      style: style, color: .tertiaryLabelColor))
                }
            }

        case "thinking":
            // Extended-thinking as VISIBLE record (owner, two calibrations:
            // first "kept in history", then "i want to SEE the thinking
            // messages displayed... separated from the other steps that are
            // less meaningful"). So the content shows by default -- a dim
            // italic PREVIEW, distinct from both the folded tool noise and
            // the reply prose. Explicit expansion opts into the whole stored
            // update; only the collapsed preview has a layout cap.
            let headPara = para(before: 8, spacing: 2)
            let headFont = NSFont.systemFont(ofSize: 10, weight: .semibold)
            func thinkRun(_ s: String, link: URL? = nil) -> NSAttributedString {
                var a: [NSAttributedString.Key: Any] = [
                    .font: headFont, .foregroundColor: NSColor.tertiaryLabelColor,
                    .paragraphStyle: headPara]
                if let link { a[.link] = link }
                return NSAttributedString(string: s, attributes: a)
            }
            let displayText = ThinkingPresentation.text(m.text)
            let overPreview = displayText.count > thinkingPreviewCap
            let expandedThinking = expandedBody || expandedTool
            out.append(thinkRun("\u{2733} Thinking"))
            if overPreview {
                // The settled document routes body folds, not tool toggles.
                // Its former tool link never reached expansion state.
                out.append(thinkRun(expandedThinking ? "  \u{25B4} Collapse thinking" : "  \u{25BE} Show full thinking",
                                    link: linkURL(action: "fold", message: m.id)))
            }
            out.append(thinkRun("\n"))
            let bodyAttrs: [NSAttributedString.Key: Any] = [
                .font: italicized(NSFont.systemFont(ofSize: max(style.bodySize - 1, 9))),
                .foregroundColor: NSColor.secondaryLabelColor,
                .paragraphStyle: para(spacing: 2),
            ]
            if expandedThinking || !overPreview {
                out.append(NSAttributedString(string: displayText + "\n", attributes: bodyAttrs))
            } else {
                // Preview slices at a word boundary near the cap so the
                // visible thought reads as prose, not a mid-word chop.
                var cut = displayText.index(displayText.startIndex, offsetBy: thinkingPreviewCap)
                if let sp = displayText[..<cut].lastIndex(of: " ") { cut = sp }
                out.append(NSAttributedString(string: String(displayText[..<cut]) + " \u{2026}\n",
                                              attributes: bodyAttrs))
            }

        case "system" where ChatRestartRequest.isDivider(m.text):
            // The kept earlier conversation ends here; a slim rule line, not a row of its own look.
            let p = NSMutableParagraphStyle()
            p.alignment = .center
            p.paragraphSpacingBefore = 12
            p.paragraphSpacing = 12
            out.append(NSAttributedString(string: "\u{2500}\u{2500} " + m.text + " \u{2500}\u{2500}\n", attributes: [
                .font: style.chrome, .foregroundColor: NSColor.secondaryLabelColor, .paragraphStyle: p,
            ]))

        case "system":
            out.append(NSAttributedString(string: String(m.text.prefix(2000)) + "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 10),
                .foregroundColor: NSColor.secondaryLabelColor,
            ]))

        case "sidecar":
            out.append(chrome("\(m.sidecarAgent.isEmpty ? "Quick answer" : ChatAgentPrefs.label(m.sidecarAgent))  \(ts)\n", style: style))
            let q = String(DisplaySlice.head(m.text, cap: DisplaySlice.rowCap).shown)
            out.append(NSAttributedString(string: q + "\n", attributes: [
                .font: italicized(style.body), .foregroundColor: NSColor.secondaryLabelColor,
            ]))
            if let a = m.sidecarAnswer {
                if m.sidecarError {
                    out.append(NSAttributedString(string: a + "\n", attributes: [
                        .font: style.body, .foregroundColor: NSColor.systemOrange,
                    ]))
                } else {
                    appendMarkdown(a, into: out, style: style, message: m.id, allowsInferredCallouts: true)
                }
            }

        default: // user / assistant bubbles -> role-labeled document turns
            let isUser = m.role == "user"
            let presentation = ChatAutomaticReason.presentation(role: m.role, known: m.automaticReason,
                historical: m.historical, text: m.text)
            // Reply-route plumbing is folded below the bubble (ReplyRoute).
            let routeSplit = ReplyRoute.split(presentation.body)
            let displayText = routeSplit.body
            // A resume-injected context summary stays collapsed until opened.
            let isBrief = isUser && ChatRestartRequest.isBrief(m.text)
            if isUser, Self.isCarriedSummary(m.text) || isBrief {
                out.append(NSAttributedString(
                    string: isBrief ? "\u{27F2} Restart brief (context carried into this new session)\n"
                                    : "\u{27F2} Context carried from a previous session\n",
                    attributes: [
                        .font: NSFont.systemFont(ofSize: max(style.bodySize - 2, 10),
                                                 weight: .semibold),
                        .foregroundColor: NSColor.secondaryLabelColor,
                        .paragraphStyle: para(before: grouped ? 8 : 14, spacing: 4),
                    ]))
                let disclosure = expandedBody ? "Show less" : (isBrief ? "Show brief" : "Show summary")
                out.append(NSAttributedString(
                    string: disclosure + "\n",
                    attributes: [
                        .font: NSFont.systemFont(ofSize: max(style.bodySize - 3, 9)),
                        .foregroundColor: NSColor.controlAccentColor,
                        .link: linkURL(action: "body", message: m.id),
                        .paragraphStyle: para(spacing: 8),
                    ]))
                if expandedBody {
                    appendCarriedSummary(m, into: out, style: style)
                }
                break
            }
            // A relayed fleet item (an owner step the app posted in the Admiral's
            // chat) is an inset accent card, not an owner bubble.
            if isUser, let relay = FleetRelayCard.parse(presentation.body) {
                out.append(fleetRelayFragment(relay, m: m, style: style, grouped: grouped, expanded: expandedBody))
                break
            }
            // Operator notes paint as a compact card; the model input is
            // untouched (display only). Unrecognised shapes fall through.
            // Parse the FULL body: the reply hint ReplyRoute peels is what
            // the card reads its Reply command from.
            if isUser, presentation.reason == .operatorNote,
               let card = OperatorNoteCard.parseMarked(presentation.body) {
                out.append(operatorNoteFragment(card, m: m, style: style, grouped: grouped,
                                                expanded: expandedBody,
                                                automaticCaption: card.isSystem ? presentation.caption : nil))
                break
            }
            let name = isUser ? (presentation.caption ?? "You") : style.agentName
            // Colour layer: sender identity. `you` for the user, a fixed hue per
            // ENGINE for the agent (review 14), each forced AA. Off = legacy.
            let pal: TranscriptPalette? = style.colour == .off ? nil : style.palette
            let nameColor: NSColor = pal.map { isUser ? $0.color(.you) : $0.color($0.agent(named: style.agentName)) }
                ?? (isUser ? .controlAccentColor : .labelColor)
            // Parity with ChatMessageRow: user turns sit on the TRAILING edge
            // in a solid pref-colored bubble with white text; assistant turns
            // on the leading edge in a quiet neutral bubble. Alignment is a
            // paragraph attribute and the bubble is a drawing attribute --
            // neither costs layout.
            // A LONG user message (a pasted diff/plan/commit) as a full
            // saturated bubble is an ugly WALL (owner 2026-09-05) -- the same
            // problem the carried-summary path above already dodges. Over a
            // threshold it gets a subtle treatment (style.longUserStyle);
            // `document` also LEFT-aligns it (a shared document, not a bubble).
            let isLongUser = isUser && displayText.count > 500
            // One resolved look, shared with the live rows (TranscriptRowLook).
            let rowLook = style.rowLook
            let documentLook = style.documentLook
            // Prose reads naturally inside its lane. The TextKit container
            // anchors the lane, so short and wrapped user messages share an edge.
            let align: NSTextAlignment = .natural
            // THE HEADER, and when there ISN'T one (owner 2026-08-19: "weird
            // how it says who sent the message repeatedly"). Three rules:
            //   - GROUPED turns (same speaker, inside the window) carry NO
            //     header -- standard chat behaviour, and the direct answer to
            //     the repetition;
            //   - sender name and timestamp are INDEPENDENT prefs;
            //   - with everything suppressed the line is dropped entirely
            //     rather than left as an empty row.
            // spacing (paragraphSpacing after the header) is the gap between the
            // "You"/"Claude" label and the bubble below it. At 3pt the label sat
            // right on the box and read as part of it (owner: "the You label
            // blends into the message box") -- more so for a user turn, where the
            // accent-tinted label sits directly above the same-tinted bubble. 7pt
            // gives the label clear air above the box. Paint/paragraph attribute
            // only -- no layout-structure change.
            // The label stays on the bubble's trailing side even when the text
            // inside a multi-line bubble reads left-aligned.
            let headerAlign: NSTextAlignment =
                (documentLook || (isLongUser && style.longUserStyle == .document)) ? .natural
                : (isUser ? .right : .natural)
            let headerPara = para(before: grouped ? 8 : rowLook.turnGap, spacing: 7, align: headerAlign)
            let header = NSMutableAttributedString()
            if !grouped || (isUser && presentation.caption != nil) {
                if style.showSender || (isUser && presentation.caption != nil) {
                    // A tinted dot as the role marker -- the avatar the old
                    // rows never had, at the cost of one glyph.
                    if !isUser, style.agentName == AdmiralBranding.name {
                        // The Admiral's own badge replaces the dot.
                        let att = NSTextAttachment()
                        att.image = AdmiralBadge.image(side: 16)
                        let side = max(style.bodySize + 3, 14)
                        att.bounds = CGRect(x: 0, y: -3, width: side, height: side)
                        let badge = NSMutableAttributedString(attachment: att)
                        badge.addAttribute(.paragraphStyle, value: headerPara, range: NSRange(location: 0, length: badge.length))
                        header.append(badge)
                        header.append(NSAttributedString(string: " ", attributes: [.paragraphStyle: headerPara]))
                    } else {
                    header.append(NSAttributedString(string: "\u{25CF} ", attributes: [
                        .font: NSFont.systemFont(ofSize: max(style.bodySize - 5, 7)),
                        .foregroundColor: pal.map { p in
                            isUser ? (style.flat || !rowLook.userBubbled ? p.color(.you) : bubbleNSColor(style.bubbleName))
                                   : p.color(p.agent(named: style.agentName))
                        } ?? (isUser ? (style.flat ? .controlAccentColor : bubbleNSColor(style.bubbleName))
                                     : NSColor.systemGray),
                        .paragraphStyle: headerPara,
                    ]))
                    }
                    header.append(NSAttributedString(string: name, attributes: [
                        .font: NSFont.systemFont(ofSize: max(style.bodySize - 2, 10), weight: .semibold),
                        .foregroundColor: nameColor,
                        .paragraphStyle: headerPara,
                    ]))
                }
                if style.showStamp, !ts.isEmpty {
                    header.append(NSAttributedString(string: header.length > 0 ? "  " + ts : ts,
                                                     attributes: [
                        .font: NSFont.systemFont(ofSize: max(style.bodySize - 3, 9)),
                        // tertiaryLabel is 2.3:1 dark and 1.9:1 light (fails AA);
                        // the chat uses the legible meta token instead.
                        .foregroundColor: style.colour == .off ? NSColor.tertiaryLabelColor
                                                               : style.palette.color(.meta),
                        .paragraphStyle: headerPara,
                    ]))
                }
            }
            if style.showInfoDot, header.length > 0, MessageInfo.supports(m) {
                header.append(infoDot(m.id, automatic: presentation.caption != nil, style: style, paragraph: headerPara))
            }
            if m.steering {
                header.append(NSAttributedString(
                    string: header.length == 0 ? "⌁ steering" : "  ⌁ steering",
                    attributes: [
                        .font: NSFont.systemFont(ofSize: 10, weight: .semibold),
                        .foregroundColor: NSColor.controlAccentColor,
                        .paragraphStyle: headerPara,
                    ]))
            } else if m.notSent {
                header.append(NSAttributedString(
                    string: header.length == 0 ? "Not sent" : "  Not sent",
                    attributes: [
                        .font: NSFont.systemFont(ofSize: 10, weight: .semibold),
                        .foregroundColor: style.palette.color(.warn),
                        .paragraphStyle: headerPara,
                    ]))
            } else if m.queued, header.length > 0 {
                header.append(chrome("  queued", style: style))
            }
            // One quiet chip when the gate labelled this message: a run in
            // the header line, never a row of its own. Hover says why; a
            // click opens the setting. Shown even on a grouped turn, which
            // otherwise has no header.
            if isUser, let label = m.privacyLabel {
                header.append(Self.privacyChip(label, message: m.id, style: style,
                                               paragraph: headerPara, leading: header.length > 0))
            }
            if header.length > 0 {
                // An exchange separator (Balanced+): a hairline above a USER
                // header, once per exchange. Not a line per message.
                if let pal, style.colour.atLeast(.balanced), isUser, rule {
                    header.addAttribute(bandAttr, value: BandDecoration(kind: .hairlineTop,
                        color: pal.color(.ink), alpha: 0.14), range: NSRange(location: 0, length: header.length))
                }
                header.append(NSAttributedString(string: "\n"))
                out.append(header)
            }
            // contentFold contract: settled content past the fold renders the
            // folded preview plus a named elision (no expand affordance here).
            let folded = ChatMessageRow.shouldFold(displayText) && !expandedBody
            // Uniform choices across providers: an assistant message that ends
            // in a short list of choices but has no ```options fence (Codex,
            // Gemini CLI, Antigravity) gets the same chips Claude's fence does.
            // Document-build time, pure, committed messages only; folded
            // previews are left alone.
            let shown = folded ? ChatMessageRow.foldedPreview(displayText)
                : InferredSectionTitles.rewrite(
                    InferredOptionChips.rewrite(displayText, role: m.role), role: m.role)
            // Build the body separately so the bubble + alignment can be
            // applied to exactly the body range (the header and action line
            // stay outside the bubble, like the old row).
            let bodyBuf = NSMutableAttributedString()
            // The owner's OWN typed message keeps no commit/branch/lane links; an
            // assistant turn or an automatic (announce, lane note) user turn gets them.
            let ownerTyped = isUser && presentation.reason == nil && presentation.caption == nil
            appendMarkdown(shown, into: bodyBuf, style: style, message: m.id,
                           allowsInferredCallouts: m.role == "assistant", chatRefLinks: !ownerTyped)
            // Never beside the message's own inferred chips: two chip blocks would compete.
            if m.role == "assistant", ChatTierRouting.escalationQuestion(m.text) != nil,
               InferredOptionChips.infer(displayText, role: m.role) == nil {
                bodyBuf.append(optionChips("Summon super", style: style, multi: false))
            }
            // Exclude trailing newlines so the bubble hugs its last line
            // instead of stretching into the next fragment.
            let bodyRange = trimmedTrailingNewlines(
                bodyBuf.string, NSRange(location: 0, length: bodyBuf.length))
            if bodyRange.length > 0 {
                let constrained = !documentLook && !(isLongUser && style.longUserStyle == .document)
                let intrinsicWidth: CGFloat? = constrained ? ceil(bodyBuf.size().width) : nil
                if isUser {
                    // Long messages get a subtle treatment + normal label text
                    // (see isLongUser above); short ones keep the iMessage pop
                    // (white on the saturated gradient).
                    let userFillColour = style.flat ? NSColor.controlAccentColor : bubbleNSColor(style.bubbleName)
                    let treatment: BubbleDecoration.Treatment
                    switch rowLook.user {
                    case .tint: treatment = .tint
                    case .stripe: treatment = .stripe
                    case .rule: treatment = .rule
                    case .solid, .plain: treatment = .legacy
                    }
                    bodyBuf.addAttributes([
                        bubbleAttr: BubbleDecoration(fill: treatment == .legacy ? bubbleNSColor(style.bubbleName) : userFillColour,
                                                     isUser: true, messageID: m.id,
                                                     foldable: ChatMessageRow.shouldFold(m.text),
                                                     long: isLongUser,
                                                     longUserStyle: style.longUserStyle,
                                                     intrinsicTextWidth: intrinsicWidth,
                                                     treatment: treatment,
                                                     rail: (pal != nil && style.colour.atLeast(.balanced) && documentLook && treatment == .legacy)
                                                         ? pal!.color(.you).withAlphaComponent(0.9) : nil),
                        .foregroundColor: (rowLook.userTextInverse && !isLongUser) ? NSColor.white : NSColor.labelColor,
                    ], range: bodyRange)
                } else {
                    bodyBuf.addAttribute(bubbleAttr,
                                         value: BubbleDecoration(fill: rowLook.agentSoft ? .systemGray : .clear, isUser: false,
                                                                 messageID: m.id,
                                                                 foldable: ChatMessageRow.shouldFold(m.text),
                                                                 intrinsicTextWidth: intrinsicWidth,
                                                                 treatment: rowLook.agentSoft ? .soft : .legacy,
                                                                 rail: (pal != nil && style.colour.atLeast(.balanced) && documentLook)
                                                                     ? pal!.color(pal!.agent(named: style.agentName)).withAlphaComponent(0.55) : nil,
                                                                 providerGradient: pal.flatMap {
                                                                     ProviderIdentityPalette.decoration(style.agentName,
                                                                         level: style.colour, background: $0.background, paintsWash: false)
                                                                 }),
                                         range: bodyRange)
                }
                // Re-align every paragraph AND constrain the bubble's width to
                // the opposite edge -- the old layout's Spacer(48), as a
                // paragraph indent. Existing indents (a code block's 8pt) are
                // preserved by taking the max rather than overwriting.
                // GROUPED same-speaker messages carry no header, so the only gap
                // above them was the previous body's ~7pt paragraphSpacing --
                // less than the bubble's 10pt vertical expansion (dy: -5 each
                // way in BubbleLayoutManager), so consecutive bubbles OVERLAPPED
                // (owner report 2026-08-27). A leading gap on the first paragraph
                // of a grouped message clears the bubbles while keeping the turns
                // visually grouped. A headered (non-grouped) message already has
                // the 16pt header gap above it, so it needs nothing here.
                var needGroupGap = grouped
                // A code card inside a USER bubble: clip its fill to the
                // bubble's text band (the pane-wide enclosing rect ran past
                // the bubble both sides, owner screenshot
                // user-bubble-code-overflow). Document/flat styles keep the
                // full-width card.
                // A soft AGENT bubble clips its code cards to the bubble the same way a user bubble does.
                let bubbledUser = isUser ? !(documentLook || (isLongUser && style.longUserStyle == .document))
                                         : (rowLook.agentSoft && !documentLook)
                if bubbledUser {
                    var cards: [(NSRange, BlockDecoration)] = []
                    bodyBuf.enumerateAttribute(blockAttr, in: bodyRange) { v, r, _ in
                        if let d = v as? BlockDecoration, d.kind == .code { cards.append((r, d)) }
                    }
                    for (r, d) in cards {
                        // Clipped to the bubble; the card keeps its own colours (tint, bar, wash).
                        bodyBuf.addAttribute(blockAttr,
                                             value: BlockDecoration(kind: .code, bandLead: bubbleInset, bandTrail: 12,
                                                                    tint: d.tint, bar: d.bar, wash: d.wash, fill: d.fill),
                                             range: r)
                    }
                }
                bodyBuf.enumerateAttribute(.paragraphStyle, in: bodyRange) { v, r, _ in
                    let ps = ((v as? NSParagraphStyle) ?? NSParagraphStyle.default)
                        .mutableCopy() as! NSMutableParagraphStyle
                    if needGroupGap {
                        ps.paragraphSpacingBefore = max(ps.paragraphSpacingBefore, 11)
                        needGroupGap = false
                    }
                    // A table cell is laid out inside its own text block: an indent on the cell
                    // paragraph would shrink the cell's text area (a 37pt column left 9pt and wrapped
                    // "Build" one letter per line). The lane inset becomes the table's own margin.
                    if insetTable(ps, lead: bubbleInset, trail: 12) {
                        bodyBuf.addAttribute(.paragraphStyle, value: ps, range: r)
                        return
                    }
                    // A block that opted into RIGHT alignment upstream (the code
                    // fence / table copy control) keeps it -- this message-level
                    // re-align must not drag the copy affordance back to the left
                    // edge. Only such control headers arrive already right-aligned.
                    if ps.alignment == .right { return }
                    // CODE is never prose: left-aligned in every bubble, never
                    // inheriting the user bubble's right alignment (a shell
                    // line with a trailing comment became ragged-right
                    // fragments). Wrapped lines hang 12pt under the first.
                    let isCode = (bodyBuf.attribute(blockAttr, at: r.location, effectiveRange: nil)
                        as? BlockDecoration)?.kind == .code
                    if isCode {
                        ps.alignment = .left
                        if bubbledUser {
                            let lead = bubbleInset + ps.firstLineHeadIndent
                            ps.firstLineHeadIndent = lead
                            ps.headIndent = lead + 12
                            ps.tailIndent = -(12 + 8)
                        } else {
                            ps.headIndent = max(ps.headIndent, ps.firstLineHeadIndent + 12)
                            if documentLook || (isLongUser && style.longUserStyle == .document) {
                                ps.tailIndent = -12
                            } else {
                                ps.tailIndent = -bubbleInset
                            }
                        }
                        bodyBuf.addAttribute(.paragraphStyle, value: ps, range: r)
                        return
                    }
                    ps.alignment = align
                    if documentLook || (isLongUser && style.longUserStyle == .document) {
                        // Document style: full-width, left-aligned (a shared
                        // document, not a right-column bubble). Only a small
                        // tail indent to clear the scroller.
                        ps.tailIndent = -12
                    } else if isUser {
                        ps.headIndent = max(ps.headIndent, bubbleInset)
                        ps.firstLineHeadIndent = max(ps.firstLineHeadIndent, bubbleInset)
                        // Stop the TEXT short of the container edge so the
                        // BUBBLE (which is inset 9pt further out) still clears
                        // the scroller. Without this the bubble sat flush
                        // against the scrollbar at full pane width -- visible
                        // only in a capture of the real window, never in the
                        // 640pt fixture.
                        ps.tailIndent = -12
                    } else {
                        ps.headIndent = max(ps.headIndent, bubbleInset)
                        ps.firstLineHeadIndent = max(ps.firstLineHeadIndent, bubbleInset)
                        ps.tailIndent = -12
                    }
                    bodyBuf.addAttribute(.paragraphStyle, value: ps, range: r)
                }
            }
            out.append(bodyBuf)
            if folded {
                // The elision line IS the expand affordance (owner report
                // 2026-08-28: "I keep seeing folded chats and can't expand
                // them"). The hover bar carries a fold toggle too, but it is
                // hover-only and was reported flaky -- a fold the user is
                // LOOKING AT must be expandable where it sits. The link routes
                // through the same "fold" dispatch as the bar, which needs no
                // action wiring, so this works in every doc context.
                let elide = NSMutableAttributedString(
                    string: "… folded (\(m.text.count) chars) · ",
                    attributes: [
                        .font: NSFont.systemFont(ofSize: 10),
                        .foregroundColor: NSColor.tertiaryLabelColor,
                        .paragraphStyle: para(align: align),
                    ])
                elide.append(NSAttributedString(
                    string: "Show full message\n",
                    attributes: [
                        .font: NSFont.systemFont(ofSize: 10),
                        .link: linkURL(action: "fold", message: m.id),
                        .foregroundColor: NSColor.linkColor,
                        .underlineStyle: NSUnderlineStyle.single.rawValue,
                        .paragraphStyle: para(align: align),
                    ]))
                out.append(elide)
            } else if expandedBody && ChatMessageRow.shouldFold(m.text) {
                // Symmetric fold-back for an expanded over-fold body, so
                // collapsing doesn't depend on the hover bar either.
                out.append(NSAttributedString(
                    string: "Fold\n",
                    attributes: [
                        .font: NSFont.systemFont(ofSize: 10),
                        .link: linkURL(action: "fold", message: m.id),
                        .foregroundColor: NSColor.linkColor,
                        .underlineStyle: NSUnderlineStyle.single.rawValue,
                        .paragraphStyle: para(before: 2, align: align),
                    ]))
            }
        }
        // A recognised operator-note card already carries its own reply-route
        // disclosure; the generic "Reply route" line would double it.
        if m.role == "user", OperatorNoteCard.card(for: m) == nil, let route = ReplyRoute.split(
            ChatAutomaticReason.presentation(role: m.role, known: m.automaticReason,
                                             historical: m.historical, text: m.text).body).route {
            let dim = NSColor.tertiaryLabelColor
            // Sit under the bubble on its own side (matching the "You" label),
            // not at the far left of the pane. Flat/document styles stay natural.
            let doc = presentationIsDocument(m, style: style)
            let routeAlign: NSTextAlignment = doc ? .natural : .right
            let routeTail: CGFloat = doc ? 0 : -12
            out.append(NSAttributedString(
                string: expandedTool ? "\u{21B3} Reply route \u{25B4}\n" : "\u{21B3} Reply route \u{25BE}\n",
                attributes: [
                    .font: NSFont.systemFont(ofSize: 10),
                    .foregroundColor: dim,
                    .link: linkURL(action: "tool", message: m.id),
                    .paragraphStyle: para(before: 2, spacing: 2, tail: routeTail, align: routeAlign),
                ]))
            if expandedTool {
                out.append(NSAttributedString(string: route + "\n", attributes: [
                    .font: NSFont.monospacedSystemFont(ofSize: 10, weight: .regular),
                    .foregroundColor: dim,
                    .paragraphStyle: para(spacing: 6, indent: doc ? 10 : bubbleInset, tail: routeTail, align: routeAlign),
                ]))
            }
        }
        if m.messageBodyTruncated, m.role != "history_activity" {
            out.append(chrome(ChatHistoryRows.previewLimitNote + "\n", style: style,
                              color: .tertiaryLabelColor))
        }
        return out
    }

    /// Markdown blocks -> attributed runs, reusing the SAME pure pieces the
    /// SwiftUI path uses (cachedBlocks, inlineMarkdown, SyntaxHighlight,
    /// monoGrid) so the two renderings cannot drift on content.
    /// The single line of a ONE-LINE fence, else nil.
    ///
    /// Drives the compact code card (no header row), where the copy chip
    /// TRAILS the code on its own line.
    ///
    /// The cap exists because a line that wraps drags that chip into the middle
    /// of the card -- which the original comment said, but 88 was never checked
    /// against the chip's own width. 88 mono characters is already about a full
    /// pane wide, so the chip had nowhere to go and wrapped (owner screenshot,
    /// 2026-09-08: a 66-character line broke the pill in half). The budget is
    /// the whole line: code + separator + chip, and the chip costs roughly
    /// `oneLineChipBudget` characters' worth of width. Anything longer takes the
    /// header layout instead, which right-aligns the chip on a line of its OWN
    /// and is therefore correct at ANY pane width -- the property a character
    /// cap can only ever approximate.
    static let oneLineFenceCap = 60
    /// Width the trailing chip + its separator occupy, in mono-character
    /// equivalents (a ~10.5pt semibold pill against a ~12pt mono line).
    static let oneLineChipBudget = 12
    static func oneLineFence(_ s: String) -> String? {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty, !t.contains("\n"), t.count <= oneLineFenceCap else { return nil }
        return t
    }

    /// The language of an UNLABELED fence, inferred from its content.
    ///
    /// Deliberately CONSERVATIVE: it claims a language only when the first
    /// token is a command it recognizes (or the block is bracketed JSON), so a
    /// mislabel is unlikely and anything unrecognized renders exactly as it
    /// does today. Cheap -- one split of the first line, no regex.
    static func inferFenceLanguage(_ s: String) -> String? {
        let first = s.split(separator: "\n").first(where: {
            !$0.trimmingCharacters(in: .whitespaces).isEmpty
        })
        var head = first?.trimmingCharacters(in: .whitespaces) ?? ""
        if head.hasPrefix("$ ") { head = String(head.dropFirst(2)) }  // a pasted prompt
        let cmd = head.split(separator: " ").first.map(String.init) ?? ""
        if TranscriptDoc.shellCommands.contains(cmd) { return "bash" }
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        if (t.hasPrefix("{") && t.hasSuffix("}")) || (t.hasPrefix("[") && t.hasSuffix("]")) {
            return "json"
        }
        return nil
    }

    /// First tokens that mark a block as shell. Extend freely -- a miss costs
    /// only the status quo (an unlabeled, uncoloured block).
    static let shellCommands: Set<String> = [
        "npm", "npx", "pnpm", "yarn", "brew", "git", "go", "cd", "ls", "make",
        "curl", "wget", "pip", "pip3", "python3", "swift", "cargo", "docker",
        "gh", "sudo", "export", "chmod", "mkdir", "rm", "cp", "mv", "open",
        "commandem", "claude", "codex", "gemini", "launchctl", "defaults",
        "echo", "cat", "grep", "source", "bash", "sh", "zsh", "./build.sh",
        "swiftc", "xcodebuild", "pre-commit", "gofmt", "kill", "ps", "tail",
    ]

    /// A table cell's lane inset, as the table's margin (never an indent on the cell paragraph, which
    /// would narrow the cell's own text area). Raises, never lowers, so it is idempotent when a cached
    /// fragment passes through more than one pass. False for a paragraph that is not a table cell.
    static let tableCellPadding: CGFloat = 8

    static func insetTable(_ ps: NSParagraphStyle, lead: CGFloat, trail: CGFloat) -> Bool {
        guard let block = ps.textBlocks.first as? NSTextTableBlock else { return false }
        let table = block.table
        func raise(_ edge: NSRectEdge, _ value: CGFloat) {
            if table.width(for: .margin, edge: edge) < value {
                table.setWidth(value, type: .absoluteValueType, for: .margin, edge: edge)
            }
        }
        // The cell's own 8pt padding already insets the text, so the margin is the lane inset less that
        // padding: the table's text then lines up with the prose above it.
        raise(.minX, max(0, lead - tableCellPadding))
        // The trailing inset goes in the last column's cell padding: TextKit honors a table's leading margin
        // but neither its trailing margin nor a table-level trailing padding (measured twice: the last
        // column's text overran the lane by exactly that inset). The band then runs to the pane's edge.
        if block.startingColumn + block.columnSpan >= table.numberOfColumns,
           block.width(for: .padding, edge: .maxX) < trail {
            block.setWidth(trail, type: .absoluteValueType, for: .padding, edge: .maxX)
        }
        return true
    }

    private static func appendCarriedSummary(_ message: CommandemChat.ChatMessage,
                                             into out: NSMutableAttributedString, style: Style) {
        let summary = NSMutableAttributedString()
        let excerpt = message.text.prefix(DisplaySlice.rowCap)
        appendMarkdown(String(excerpt), into: summary, style: style, message: message.id,
                       restrictNoteLinks: true, allowsOptionChips: false)
        if excerpt.endIndex != message.text.endIndex {
            summary.append(chrome("More summary text is available in the session history.\n", style: style))
        }

        let range = NSRange(location: 0, length: summary.length)
        summary.enumerateAttribute(.link, in: range) { link, run, _ in
            if link == nil { summary.addAttribute(.foregroundColor, value: NSColor.secondaryLabelColor, range: run) }
        }
        summary.enumerateAttribute(.paragraphStyle, in: range) { value, run, _ in
            let p = (value as? NSParagraphStyle)?.mutableCopy() as? NSMutableParagraphStyle
                ?? NSMutableParagraphStyle()
            if insetTable(p, lead: 16, trail: 16) {
                summary.addAttribute(.paragraphStyle, value: p, range: run)
                return
            }
            p.firstLineHeadIndent += 16
            p.headIndent += 16
            p.tailIndent = min(0, p.tailIndent) - 16
            summary.addAttribute(.paragraphStyle, value: p, range: run)
        }
        summary.addAttribute(carriedSummaryBackgroundAttr, value: NSColor.secondaryLabelColor.withAlphaComponent(0.10),
                             range: trimmedTrailingNewlines(summary.string, range))
        out.append(summary)
    }

    static func appendMarkdown(_ text: String, into out: NSMutableAttributedString,
                               style: Style, message: UUID? = nil, restrictNoteLinks: Bool = false,
                               allowsInferredCallouts: Bool = false, allowsOptionChips: Bool = true,
                               chatRefLinks: Bool = true, noteRefLinks: Bool = false) {
        let linkPolicy: InlineLinkPolicy = restrictNoteLinks ? .note(root: style.fileRoot) : .message
        let bodyStart = out.length
        var tableOrdinal = -1
        let blocks = MarkdownText.cachedBlocks(text)
        // Colour layer. `pal` is nil for surfaces that opt out (colour .off).
        let level = style.colour
        let pal: TranscriptPalette? = level == .off ? nil : style.palette
        let vivid = level == .vivid
        let lastProse = blocks.lastIndex { if case .prose = $0 { return true } else { return false } }
        for (bi, blk) in blocks.enumerated() {
            switch blk {
            case .prose(let s):
                // A file link alone on its line to a local in-project video
                // becomes a poster; false (the usual case) changes nothing.
                if TranscriptMedia.appendProse(s, into: out, style: style, message: message) { continue }
                let pr = NSMutableAttributedString(
                    attributedString: resolveInline(MarkdownText.inlineMarkdown(s), base: style.body,
                                                    codeColor: vivid ? pal?.color(.codeInk) : nil, linkPolicy: linkPolicy))
                // Not fences or table cells: a "#4" there is far more likely
                // to be a literal than a roadmap reference. Headings, list
                // items and quotes are prose, so they name bare ids too.
                if !restrictNoteLinks {
                    linkRoadmapRefs(pr)   // bare #4 / mission 4 -> current project
                    linkMissionRefs(pr)   // <project>#4 -> that project (cross-project)
                    ChatOpenRoute.linkify(pr) // commandem://chat/open?lane=... -> that lane's tab
                    linkBareMissionIDs(pr) // bare m-/t- ids -> their Mission, named
                    if chatRefLinks { linkChatRefs(pr) } // commits, branches, known @lanes -> hover cards
                } else if noteRefLinks {
                    // An incoming lane note: only KNOWN ids and lanes become links, and
                    // they open nothing the note chose (roadmap deep link, copy, a card).
                    linkBareMissionIDs(pr)
                    linkChatRefs(pr)
                }
                if let pal, vivid {
                    tintStatusWords(pr, context: .prose, palette: pal)
                    tintFigures(pr, palette: pal)
                }
                // A CALLOUT on the deterministic triggers: the question right
                // before an options block, an ESCALATE question; at Vivid also
                // a final paragraph ending in "?" (heuristic, not scored).
                // Inferred prompts belong to assistant answers, not user prose or notes.
                // Explicit quoted alerts below keep their authored treatment for every role.
                let callout = allowsInferredCallouts && pal != nil && (ChatTierRouting.escalationQuestion(s) != nil
                    || Callout.precedesOptions(blocks, at: bi)
                    || (vivid && bi == lastProse && Callout.endsWithQuestion(s)))
                pr.addAttribute(.paragraphStyle, value: para(spacing: 7, indent: callout ? 10 : 0),
                                range: NSRange(location: 0, length: pr.length))
                if callout, let pal {
                    pr.addAttribute(blockAttr, value: BlockDecoration(kind: .callout, tint: pal.color(.you)),
                                    range: trimmedTrailingNewlines(pr.string, NSRange(location: 0, length: pr.length)))
                }
                out.append(pr)
                out.append(NSAttributedString(string: "\n"))
            case .heading(let hLevel, let s):
                let f = nsFont(size: MarkdownText.headingSize(hLevel, scale: style.headingScale),
                               designName: style.designName, weight: .bold, family: style.familyName)
                let hd = NSMutableAttributedString(
                    attributedString: resolveInline(MarkdownText.inlineMarkdown(s), base: f, linkPolicy: linkPolicy))
                // A heading needs air ABOVE it (it opens a section) and less
                // below (it belongs to what follows).
                hd.addAttribute(.paragraphStyle, value: para(before: 10, spacing: 4),
                                range: NSRange(location: 0, length: hd.length))
                if let pal, vivid, hLevel <= 2 {
                    hd.addAttribute(.foregroundColor, value: pal.color(.heading),
                                    range: NSRange(location: 0, length: hd.length))
                }
                // After the heading color, so the link color stays on the id
                // and the appended name. The name copies the heading's font.
                if !restrictNoteLinks { linkBareMissionIDs(hd) }
                out.append(hd)
                out.append(NSAttributedString(string: "\n"))
            case .list(let items):
                for (li, it) in items.enumerated() {
                    // Items sit TIGHT to each other and the list as a whole
                    // gets air, so a list reads as one object rather than as
                    // loose lines. The hanging indent keeps wrapped text
                    // aligned under the item, not under the bullet.
                    let depth = CGFloat(it.indent) * 16
                    // The preceding prose already contributes its ordinary
                    // block gap; a first-item before margin would add it twice.
                    let followsProse: Bool = bi > 0 && {
                        if case .prose = blocks[bi - 1] { return true }
                        return false
                    }()
                    let ps = para(before: li == 0 && !followsProse ? 5 : 0,
                                  spacing: li == items.count - 1 ? 7 : 2,
                                  indent: depth + 16)
                    let mps = (ps.mutableCopy() as! NSMutableParagraphStyle)
                    mps.firstLineHeadIndent = depth
                    out.append(NSAttributedString(string: it.marker + " ", attributes: [
                        .font: style.body,
                        // Balanced+: the marker takes the accent (a cheap vertical rhythm).
                        .foregroundColor: (pal != nil && level.atLeast(.balanced)) ? pal!.color(.you)
                            : (pal?.color(.meta) ?? NSColor.secondaryLabelColor),
                        .paragraphStyle: mps,
                    ]))
                    let body = NSMutableAttributedString(
                        attributedString: resolveInline(MarkdownText.inlineMarkdown(it.body),
                                                        base: style.body,
                                                        codeColor: vivid ? pal?.color(.codeInk) : nil, linkPolicy: linkPolicy))
                    if let pal, vivid { tintStatusWords(body, context: .listItem, palette: pal) }
                    // Before the paragraph style, so the hanging indent covers
                    // the appended name as well as the item body.
                    if !restrictNoteLinks { linkBareMissionIDs(body) }
                    body.addAttribute(.paragraphStyle, value: mps,
                                      range: NSRange(location: 0, length: body.length))
                    out.append(body)
                    out.append(NSAttributedString(string: "\n"))
                }
            case .quote(let s):
                // GitHub alert quotes (`> [!NOTE]`, `[!WARNING]`...) are a
                // deterministic callout trigger.
                let alert = pal != nil ? Callout.alertKind(s) : nil
                var qs = s
                if let alert {
                    var lines = s.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
                    if !lines.isEmpty { lines[0] = alert.capitalized }
                    qs = lines.joined(separator: "\n")
                }
                let quote = NSMutableAttributedString(
                    attributedString: resolveInline(MarkdownText.inlineMarkdown(qs),
                                                    base: style.body,
                                                    // meta, not secondaryLabel: 3.95:1 on light fails AA.
                                                    color: pal?.color(.meta) ?? .secondaryLabelColor, linkPolicy: linkPolicy))
                // Before the callout decoration, so its range covers the name.
                if !restrictNoteLinks { linkBareMissionIDs(quote) }
                if let alert, let pal {
                    let warn = alert == "WARNING" || alert == "CAUTION"
                    let tint = warn ? pal.color(.warn) : pal.color(.you)
                    quote.addAttributes([
                        blockAttr: BlockDecoration(kind: .callout, tint: tint),
                        .paragraphStyle: para(before: 6, spacing: 8, indent: 10),
                    ], range: trimmedTrailingNewlines(quote.string, NSRange(location: 0, length: quote.length)))
                    if quote.length >= alert.count {
                        quote.addAttributes([.foregroundColor: tint,
                            .font: bolded(style.body)], range: NSRange(location: 0, length: alert.count))
                    }
                } else {
                quote.addAttributes([
                    blockAttr: BlockDecoration(kind: .quote, tint: (pal != nil && level.atLeast(.balanced))
                        ? pal!.color(.you).withAlphaComponent(0.55) : nil),
                    .paragraphStyle: para(before: 6, spacing: 8, indent: 12),
                ], range: trimmedTrailingNewlines(
                    quote.string, NSRange(location: 0, length: quote.length)))
                }
                out.append(quote)
                out.append(NSAttributedString(string: "\n"))
            case .rule:
                out.append(chrome("\u{2500}\u{2500}\u{2500}\n", style: style,
                                  color: .tertiaryLabelColor))
            case .code(let s, let lang):
                // A ```options FENCE IS A CHOICE, NOT CODE. The standing
                // directive asks the agent to emit its choices in a machine-
                // readable block; rendering that as a code card with a Copy
                // button (owner screenshot 2026-09-06: "is that how the next
                // step options are supposed to look?") buries the affordance --
                // the whole point is that a decision costs ONE TAP, not a
                // select-and-retype. Render each line as a tappable chip that
                // loads that option into the composer to send or edit.
                if allowsOptionChips, let l = lang?.lowercased(), l == "options" || l == "options-multi" {
                    out.append(optionChips(s, style: style, multi: l == "options-multi"))
                    continue
                }
                // PER-BLOCK COPY (owner: "better parsing of chat sessions like
                // when there's a message that's supposed to be copied").
                //
                // A code fence is the one thing in a transcript that exists to
                // be taken somewhere else, and selecting it by hand is the
                // worst way to do that -- drag-select in a scrolling document
                // is fiddly and easy to get wrong at the edges. A copy control
                // ON the block is the pattern every editor and chat UI has
                // converged on for good reason.
                //
                // It costs nothing here: the fence already renders a header
                // line for its language, and a copy control is a LINK RUN in
                // that line. Registering the payload by index keeps the URL
                // short and avoids escaping a whole code block into it.
                let copyIndex = TranscriptDoc.registerCopyPayload(s)
                // A BARE FENCE STILL HAS A LANGUAGE (owner screenshot,
                // 2026-09-06: "isn't there a more standard highlighting for
                // code blocks too?"). Agents label fences inconsistently, and a
                // shell command very often arrives in an unlabeled ``` -- which
                // meant BOTH no syntax colouring AND an empty top-left corner,
                // since the header row then carried nothing but a right-floating
                // Copy chip. Inferring the language fixes both at once.
                let effLang = OwnerRunCommand.isOwnerRun(lang: lang) ? "bash" : (lang ?? TranscriptDoc.inferFenceLanguage(s))
                // The control flips to a checkmark (or an error mark) for ~1.5s
                // after a click, matching the live-tail CodeBlockView. State is
                // keyed by content hash so it survives the rebuild that paints
                // the flip. The link stays regardless, so a second click
                // re-copies.
                // BUTTON-CHIP styling (owner: "i expected the bash commands to
                // have a copy button next to them"). A 9pt gray text-link read
                // as prose, not an affordance. A filled chip -- a padded label on
                // an accent (or green/red) fill -- reads as the copy button every
                // editor puts on a code block. It stays a LINK RUN, so the click
                // handler + payload registry are untouched; only the paint
                // changes, which is a decoration cost, not a layout one.
                // One builder for the code and table copy controls (palette colours when the colour
                // layer is on; the fixed system colours when it is off).
                // The chip is tinted over the card it sits on (a diff keeps the neutral card, see below).
                let chipSurface = pal.map { ["diff", "patch"].contains(effLang?.lowercased() ?? "") ? $0.cardBackground : $0.codeCardFill(level) }
                let copyChip = NSMutableAttributedString(attributedString:
                    TranscriptDoc.copyChip(payload: s, index: copyIndex, noun: nil, style: style, on: chipSurface))
                // OWNER-RUN: only this fence tag gets Run in Terminal, placed before Copy (one document, link runs).
                if OwnerRunCommand.isOwnerRun(lang: lang) {
                    let run = NSMutableAttributedString(attributedString: TranscriptDoc.runChip(
                        command: s, style: style, on: chipSurface))
                    run.append(NSAttributedString(string: " "))
                    copyChip.insert(run, at: 0)
                }
                // The isDark overload, guarded: xctest has no NSApplication
                // (the documented reason SyntaxHighlightTests use it too).
                let isDark = (NSApp as NSApplication?)?.effectiveAppearance
                    .bestMatch(from: [.darkAqua, .aqua]) != .aqua
                let highlighted = { (src: String) -> NSMutableAttributedString in
                    // Chat colours code with the active theme's tokens, forced
                    // AA against the card (review 14 defects 1 and 2). Only
                    // surfaces that opt out of the colour layer keep the fixed
                    // dark/light sets, so they are byte-identical.
                    if style.colour != .off {
                        return paletteCode(src, language: effLang, style: style)
                    }
                    return NSMutableAttributedString(
                        attributedString: resolveInline(SyntaxHighlight.highlight(code: src,
                                                                                  language: effLang,
                                                                                  isDark: isDark),
                                                        base: style.mono))
                }
                let card = NSMutableAttributedString()
                // A ONE-LINER GETS NO HEADER ROW (owner: "why is it split across
                // 2 lines?"). The header is RIGHT-aligned and the code is
                // left-indented, so for a single short command the card's rect
                // unions a chip at the far right with ~30 characters at the far
                // left -- a pane-wide, two-line box around one command, which is
                // what the screenshot showed. Trailing the chip on the command's
                // own line keeps the card one line tall and tight to its content.
                // A MULTI-line block still gets the header bar, where the row
                // costs no extra height relative to the block and reads as a
                // title (language left, copy right) the way every editor draws it.
                if !OwnerRunCommand.isOwnerRun(lang: lang), let oneLine = TranscriptDoc.oneLineFence(s) {
                    let code = highlighted(oneLine)
                    code.append(NSAttributedString(string: "\u{00A0}\u{00A0}"))
                    code.append(copyChip)
                    code.addAttribute(.paragraphStyle,
                                      value: para(before: 6, spacing: 2, indent: 14),
                                      range: NSRange(location: 0, length: code.length))
                    card.append(code)
                } else {
                    let header = NSMutableAttributedString()
                    if let effLang {
                        header.append(NSAttributedString(string: effLang.uppercased(), attributes: [
                            .font: NSFont.systemFont(ofSize: 9, weight: .semibold),
                            // The palette accent, legible on the card it sits on (was the system accent
                            // whatever the theme).
                            .foregroundColor: pal.map { legible($0.color(.you), on: $0.codeCardFill(level)) }
                                ?? NSColor.controlAccentColor.withAlphaComponent(0.8),
                        ]))
                        header.append(NSAttributedString(string: "   "))
                    }
                    header.append(copyChip)
                    header.append(NSAttributedString(string: "\n"))
                    // Right-align the header (language chip + copy control) to the
                    // card's trailing edge -- the copy affordance belongs on the
                    // RIGHT of the block it copies, the convention every editor/chat
                    // UI uses (owner request). tail mirrors the code's left indent so
                    // the control sits inset symmetrically, not flush to the border.
                    header.addAttribute(.paragraphStyle,
                                        value: para(before: 8, indent: 14, tail: -14, align: .right),
                                        range: NSRange(location: 0, length: header.length))
                    let code = highlighted(s)
                    code.addAttribute(.paragraphStyle, value: para(spacing: 2, indent: 14),
                                      range: NSRange(location: 0, length: code.length))
                    card.append(header)
                    card.append(code)
                }
                // The card: the accent bar is the palette's at every colour level; Balanced and Vivid also
                // wash the card faintly with it (Calm stays neutral). A diff keeps the neutral card: its
                // own add and delete bands are the colour there.
                let isDiff = ["diff", "patch"].contains(effLang?.lowercased() ?? "")
                let wash = (pal == nil || isDiff) ? 0 : TranscriptPalette.codeCardWash(level)
                card.addAttribute(blockAttr, value: BlockDecoration(kind: .code,
                                      tint: wash > 0 ? pal?.color(.you) : nil,
                                      bar: pal?.color(.you).withAlphaComponent(0.6), wash: wash, fill: chipSurface),
                                  range: trimmedTrailingNewlines(
                                      card.string, NSRange(location: 0, length: card.length)))
                out.append(card)
                out.append(NSAttributedString(string: "\n"))
                out.append(blockSpacer())
            case .table(let tbl):
                tableOrdinal += 1
                out.append(tableDoc(tbl, style: style, message: message, ordinal: tableOrdinal,
                                    restrictNoteLinks: restrictNoteLinks))
                out.append(blockSpacer())
            case .image(let alt, let src):
                // A local in-project file renders as a picture, a remote URL
                // as a link (never fetched); anything else keeps the text.
                if !TranscriptMedia.appendMarkdownImage(alt: alt, src: src, into: out, style: style) {
                    out.append(chrome("[image: \(alt.isEmpty ? src : alt)]\n", style: style))
                }
            }
        }
        if text.contains("sq-") { linkSquadronRefs(out, startingAt: bodyStart) }
    }

    private static let squadronRefPattern = try? NSRegularExpression(pattern: #"\bsq-[0-9a-f]{8}\b"#)

    /// One pass across the message, including copied command output in fences.
    /// Work stays on the attributed text and existing links keep their targets.
    private static func linkSquadronRefs(_ out: NSMutableAttributedString, startingAt start: Int) {
        guard let pattern = squadronRefPattern, start < out.length else { return }
        let range = NSRange(location: start, length: out.length - start)
        let body = (out.string as NSString).substring(with: range) as NSString
        var linked = 0
        pattern.enumerateMatches(in: body as String, range: NSRange(location: 0, length: body.length)) { match, _, stop in
            guard let match else { return }
            let target = NSRange(location: start + match.range.location, length: match.range.length)
            var occupied = false
            let marked = out.attribute(noteMarkdownLinkAttr, at: target.location, effectiveRange: nil) != nil
            out.enumerateAttribute(.link, in: target) { value, _, end in
                if value != nil { occupied = true; end.pointee = true }
            }
            guard !occupied, !marked, let url = BridgeDoc.squadronURL(body.substring(with: match.range)) else { return }
            out.addAttributes([.link: url, .foregroundColor: NSColor.linkColor,
                               .underlineStyle: NSUnderlineStyle.single.rawValue], range: target)
            linked += 1
            if linked == 50 { stop.pointee = true }
        }
    }

    /// A markdown table as REAL COLUMNS, not ASCII art.
    ///
    /// OWNER: "table formatting looks bad still". It was a space-padded
    /// monospace grid -- which only aligns if every glyph is the same width,
    /// forces mono type on prose content, and re-wraps into nonsense the
    /// moment the pane is narrower than the widest row. A document can do
    /// better with the tools it already has: TAB STOPS. Each column gets a
    /// left tab stop at its measured width, the header is bold with a rule
    /// under it, and body rows are the ordinary body font -- so a table reads
    /// as a table and still costs one paragraph style per row.
    ///
    /// Widths are measured in POINTS from the actual font (not character
    /// counts), which is what makes proportional type line up at all.
    /// The width budget past which a table earns the "open full table" chip
    /// (phase 385): the fold class ported to WIDTH -- a wide feature matrix
    /// clipped at the pane edge with no browse path was the trigger. The doc
    /// is built width-independent, so this is a fixed budget calibrated to
    /// the chat pane's typical content width, not a live container query.
    static let tableWideBudget: CGFloat = 560

    /// The widest a table may draw before any column is clamped: the look's whole text lane.
    ///
    /// TRIGGER: re-audit 2026-11-13, a cell cut with room beside it. EVIDENCE: the budget was the look's
    /// measure minus 36 points, or a fixed 604 when the look has no measure, while the lane the text is
    /// set in is the measure (or, with no measure, up to the 840-point automatic cap) minus the 12-point
    /// trailing inset every paragraph carries. CHANGE: the budget IS that lane. No column is clamped while
    /// the table fits it; when it does not, the narrow columns keep their natural width and the widest
    /// share the rest (the water-fill below), and "Open full table" stays.
    /// LIMIT, stated: the document is built width-independent (width is a layout concern, not a render
    /// input, so a resize never rebuilds or re-seals history). A pane narrower than the look's lane
    /// therefore ends an over-wide row at the pane's edge with the text system's ellipsis; a look with no
    /// measure in a pane wider than about 880 points still clamps a table wider than 828.
    static func tableLaneBudget(_ style: Style) -> CGFloat {
        let lane = style.measure > 0 ? Swift.min(style.measure, 1200) : 840
        return Swift.max(240, lane - 12)
    }


    static func tableDoc(_ tbl: MarkdownText.ParsedTable, style: Style,
                         message: UUID? = nil, ordinal: Int = 0,
                         restrictNoteLinks: Bool = false) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let cap = MarkdownText.TableBlockView.displayRowCap
        let plain = { (s: String) -> String in String(MarkdownText.inlineMarkdown(s).characters) }
        let headers = tbl.headers.map(plain)
        let rows = tbl.rows.prefix(cap).map { $0.map(plain) }
        let body = style.body
        let bold = bolded(body)

        // Natural (one-line) width of each column. It no longer decides any column's width -- TextKit does,
        // from the container's CURRENT width, on every layout pass (see the NSTextTable below). It only
        // decides whether the table earns the "Open full table" route.
        var natural: [CGFloat] = headers.map { $0.size(withAttributes: [.font: bold]).width }
        for r in rows {
            for (i, c) in r.enumerated() where i < natural.count {
                natural[i] = max(natural[i], c.size(withAttributes: [.font: body]).width)
            }
        }
        let pal: TranscriptPalette? = style.colour == .off ? nil : style.palette
        let gutter: CGFloat = 18
        let shortColumnMax: CGFloat = 96
        let naturalTableWidth = natural.reduce(0, +) + gutter * CGFloat(max(0, natural.count - 1))

        // A REAL TEXT TABLE (owner screenshot: a narrowed Admiral pane gave "#" half the width, ran the
        // headers together and cut every row). The chat document is built once and reflows on resize, so a
        // column width baked into tab stops at build time can never follow the pane. NSTextTable with the
        // automatic layout algorithm is decided by the layout manager at layout time from the container's
        // current width: short columns take what their content needs, the text columns share the rest and
        // WRAP, nothing is cut. One document, no subviews, no per-resize rebuild.
        let textTable = NSTextTable()
        textTable.numberOfColumns = max(1, headers.count)
        // Fixed layout: a short column (an id, a count) is given exactly its content width; every other column
        // is left unspecified, and TextKit shares what remains between them at layout time. The automatic
        // algorithm gave the "#" column a large share of the spare room.
        textTable.layoutAlgorithm = .fixedLayoutAlgorithm
        textTable.collapsesBorders = true
        textTable.hidesEmptyCells = false
        // No explicit table width: a 100% width ignored the table margins and overran the pane edge.

        func align(_ i: Int) -> NSTextAlignment {
            switch (i < tbl.alignments.count ? tbl.alignments[i] : .leading) {
            case .leading: return .left
            case .center: return .center
            case .trailing: return .right
            }
        }

        func cell(_ text: String, source: String, row: Int, col: Int, font: NSFont, color: NSColor,
                  fill: NSColor?, header: Bool) -> NSAttributedString {
            let block = NSTextTableBlock(table: textTable, startingRow: row, rowSpan: 1,
                                         startingColumn: col, columnSpan: 1)
            for edge in [NSRectEdge.minX, .maxX] { block.setWidth(tableCellPadding, type: .absoluteValueType, for: .padding, edge: edge) }
            for edge in [NSRectEdge.minY, .maxY] { block.setWidth(2, type: .absoluteValueType, for: .padding, edge: edge) }
            if let fill { block.backgroundColor = fill }
            if natural[col] <= shortColumnMax {
                block.setContentWidth(natural[col] + 4, type: .absoluteValueType)
            }
            if header {
                block.setWidth(1, type: .absoluteValueType, for: .border, edge: .maxY)
                block.setBorderColor(pal?.color(.meta) ?? NSColor.separatorColor, for: .maxY)
            }
            let ps = NSMutableParagraphStyle()
            ps.textBlocks = [block]
            ps.alignment = align(col)
            ps.lineBreakMode = .byWordWrapping
            let attributed = NSMutableAttributedString(string: text + "\n", attributes: [
                .font: font, .foregroundColor: color, .paragraphStyle: ps,
            ])
            if restrictNoteLinks {
                // Tables draw plain cell text. Preserve only the provenance of authored link labels, so the
                // note's later bare-file pass cannot reinterpret a rejected target as a project file.
                var runOffset = 0
                for run in MarkdownText.inlineMarkdown(source).runs {
                    let length = String(MarkdownText.inlineMarkdown(source).characters[run.range]).utf16.count
                    defer { runOffset += length }
                    guard run.link != nil, runOffset < (text as NSString).length else { continue }
                    attributed.addAttribute(noteMarkdownLinkAttr, value: true,
                        range: NSRange(location: runOffset, length: min(length, (text as NSString).length - runOffset)))
                }
            }
            if let pal, style.colour == .vivid, !header {
                for run in StatusWords.runs(in: text, context: .tableCell) {
                    attributed.addAttribute(.foregroundColor, value: pal.color(run.token), range: run.range)
                }
            }
            return attributed
        }

        let balanced = pal != nil && style.colour.atLeast(.balanced)
        let bodyInk: NSColor = pal?.color(.ink) ?? .labelColor
        let columns = headers.count
        for (c, h) in headers.enumerated() {
            out.append(cell(h, source: tbl.headers[c], row: 0, col: c, font: bold,
                            color: balanced ? pal!.color(.meta) : bodyInk,
                            fill: bodyInk.withAlphaComponent(0.06), header: true))
        }
        for (ri, r) in rows.enumerated() {
            // Zebra at every colour level: a faint tint of the ink, structure rather than colour.
            let fill: NSColor? = ri % 2 == 1 ? bodyInk.withAlphaComponent(0.04) : nil
            for c in 0..<columns {
                out.append(cell(c < r.count ? r[c] : "", source: c < tbl.rows[ri].count ? tbl.rows[ri][c] : "",
                                row: ri + 1, col: c, font: body, color: bodyInk, fill: fill, header: false))
            }
        }
        if tbl.rows.count > rows.count {
            out.append(chrome("+\(tbl.rows.count - rows.count) more rows\n", style: style,
                              color: .tertiaryLabelColor))
        }
        // ONE control line under the table: "Open full table" when the table cannot render faithfully here
        // (columns clamped or rows capped), and the one copy control beside it (TSV: it pastes into a
        // spreadsheet or back into markdown intact). The line carries no vertical spacing: a background
        // fill paints the whole line fragment, spacing included.
        // A table wider than the narrowest lane the chat is used at can still meet the pane's edge (the row
        // then ends in the text system's own ellipsis), so it keeps the route to the full table as well.
        let overflows = tbl.rows.count > rows.count || naturalTableWidth > tableWideBudget
        let tsv = ([headers] + tbl.rows.map { $0.map(plain) })
            .map { $0.joined(separator: "\t") }.joined(separator: "\n")
        let footer = NSMutableAttributedString()
        if let mid = message, overflows {
            footer.append(NSAttributedString(string: "\u{2922} Open full table", attributes: [
                .font: style.chrome, .foregroundColor: pal?.color(.link) ?? NSColor.linkColor,
                .link: linkURL(action: "table-\(ordinal)", message: mid),
            ]))
            footer.append(NSAttributedString(string: "   ", attributes: [.font: style.chrome]))
        }
        footer.append(copyChip(payload: tsv, index: registerCopyPayload(tsv), noun: "table", style: style))
        footer.append(NSAttributedString(string: "\n", attributes: [.font: style.chrome]))
        footer.addAttribute(.paragraphStyle, value: para(), range: NSRange(location: 0, length: footer.length))
        out.append(footer)
        return out
    }

    /// The copy control of a code card or a table: a link run on a filled chip. With the colour layer on it
    /// is a quiet tint of the palette accent (good or bad for Copied and Failed), with legible ink.
    /// With the layer off it keeps the fixed system colours.
    static func copyChip(payload: String, index: Int, noun: String?, style: Style,
                         on surface: NSColor? = nil) -> NSAttributedString {
        let state = copyResult(forHash: payload.hashValue)
        let label: String
        // NBSP inside the label: a background-filled run that breaks at a space paints the rest of the line.
        switch state {
        case .some(true): label = "\u{2713}\u{00A0}Copied"
        case .some(false): label = "\u{26A0}\u{00A0}Failed"
        case .none: label = "\u{29C9}\u{00A0}Copy" + (noun.map { "\u{00A0}" + $0 } ?? "")
        }
        let fill: NSColor, ink: NSColor
        if style.colour == .off {
            fill = state == .some(true) ? .systemGreen
                : (state == .some(false) ? .systemRed : NSColor.controlAccentColor.withAlphaComponent(0.9))
            ink = .white
        } else {
            // A QUIET chip that belongs to its card (re-audit 2026-11-13: it was the full-strength `you`
            // token, the same saturated blue in every look). The fill is a tint of the palette's accent over
            // the surface the chip sits on (the code card, or the pane under a table), so it follows the
            // look and the appearance; the label is the accent itself, solved to 4.6:1 on that fill.
            let pal = style.palette
            let token: TranscriptPalette.Token = state == .some(true) ? .good : (state == .some(false) ? .bad : .you)
            let chip = copyChipColours(pal, token: token, on: surface ?? pal.background)
            fill = chip.fill; ink = chip.ink
        }
        return NSAttributedString(string: "\u{00A0}" + label + "\u{00A0}", attributes: [
            .font: NSFont.systemFont(ofSize: 10.5, weight: .semibold),
            .foregroundColor: ink,
            .backgroundColor: fill,
            .link: URL(string: "commandem-chat://copyblock/\(index)")!,
        ])
    }

    /// The Run in Terminal control of an `owner-run` card: a link run beside Copy, from the same chip colours.
    /// It prefills a terminal prompt and never executes (the owner's Return is the approval). A block the
    /// sanitizer rejects gets an inert chip (no link) whose tooltip names the reason, so Copy stays the way out.
    static func runChip(command: String, style: Style, on surface: NSColor? = nil) -> NSAttributedString {
        let verdict = OwnerRunCommand.sanitize(command)
        let enabled = verdict.command != nil
        let label = "\u{25B6}\u{00A0}Run\u{00A0}in\u{00A0}Terminal"
        let fill: NSColor, ink: NSColor
        if style.colour == .off {
            fill = enabled ? NSColor.controlAccentColor.withAlphaComponent(0.9) : NSColor.tertiaryLabelColor.withAlphaComponent(0.25)
            ink = enabled ? .white : .secondaryLabelColor
        } else {
            let pal = style.palette
            let chip = copyChipColours(pal, token: enabled ? .you : .meta, on: surface ?? pal.background)
            fill = chip.fill; ink = chip.ink
        }
        var attrs: [NSAttributedString.Key: Any] = [
            .font: NSFont.systemFont(ofSize: 10.5, weight: .semibold),
            .foregroundColor: ink,
            .backgroundColor: fill,
        ]
        if enabled {
            attrs[.link] = URL(string: "commandem-chat://runterminal/\(registerRunToken(command))")!
            attrs[.toolTip] = "Type this at a Commandem terminal prompt without running it. You press Return."
        } else {
            attrs[.toolTip] = verdict.reason ?? "This command cannot be prefilled."
        }
        return NSAttributedString(string: "\u{00A0}" + label + "\u{00A0}", attributes: attrs)
    }

    static let copyChipTint: CGFloat = 0.20

    /// The copy control's fill and label on `surface`: a tint of `token`, and `token` made legible on it.
    static func copyChipColours(_ pal: TranscriptPalette, token: TranscriptPalette.Token,
                                on surface: NSColor) -> (fill: NSColor, ink: NSColor) {
        let fill = TranscriptContrast.blend(pal.color(token), over: surface, alpha: copyChipTint)
        return (fill, legible(pal.color(token), on: fill, min: 4.6))
    }

    /// Renders a ```options block as one tappable chip per option.
    ///
    /// Same button-chip vocabulary as the code-fence / table copy controls (a
    /// LINK RUN with a pill fill), so there is one affordance language in the
    /// transcript. Tapping routes to copyToComposer, which loads the option into
    /// the draft -- select OR edit before sending, per the directive.
    ///
    /// NB the chip lines carry NO vertical paragraph spacing: `.backgroundColor`
    /// fills the whole line fragment INCLUDING paragraphSpacing, so spacing here
    /// paints dead pill below the label (the lesson the table chip records).
    /// Which option payload indices are currently CHECKED (multi-select blocks).
    /// Static + rebuild-on-toggle, the same pattern the copy-flash and tool
    /// expansion toggles use -- the transcript is a document, so a click mutates
    /// this and re-renders rather than mutating a composed view's @State.
    nonisolated(unsafe) private static var optionChecked = Set<Int>()
    static func toggleOption(_ i: Int) {
        if optionChecked.contains(i) { optionChecked.remove(i) } else { optionChecked.insert(i) }
    }
    static func optionIsChecked(_ i: Int) -> Bool { optionChecked.contains(i) }
    /// The checked set as a stable cache-key component (see fragmentKey).
    static func optionKeyComponent() -> String {
        optionChecked.sorted().map(String.init).joined(separator: ",")
    }
    static func clearOptionChecks() { optionChecked.removeAll() }

    /// True while the reader has ticked at least one multi-select option and
    /// not yet sent it (clearOptionChecks happens only on a successful
    /// optionsend, or an explicit clear).
    ///
    /// THE FIX for "options followed by text/more messages don't send" (owner
    /// report 2026-10-15, linked to bug 2's subagent-message flood): both
    /// transcript renderers auto-scroll to follow new content when the
    /// reader was already pinned to the bottom (AppKitTranscriptView's
    /// `updateNSView` / the SwiftUI path's `StreamScrollDriver`). The options
    /// block the owner was looking at WAS the bottom message when it
    /// rendered -- so the next arriving message (originally subagent
    /// chatter the main chat should never have shown at all; still possible
    /// from the coordinator's own ordinary multi-step replies) auto-scrolled
    /// the viewport to follow it, carrying the checkbox/"Use N selected" row
    /// out from under the reader's eyes between the tick and the tap. The
    /// resulting click lands on whatever now occupies that screen position
    /// -- ordinary text, not the link -- which is indistinguishable from "it
    /// did nothing": no error, no composer text, no rebuild. A reader
    /// mid-decision on a pending selection must not have the page moved out
    /// from under them, so both auto-follow call sites gate on this being
    /// false. Cleared the same way optionChecked itself clears (a successful
    /// send, or an explicit reset), so normal auto-follow resumes immediately
    /// once the decision is no longer pending.
    static var hasPendingOptionSelection: Bool { !optionChecked.isEmpty }

    /// Renders a ```options block as a clear NUMBERED list, each row tappable.
    ///
    /// Owner 2026-09-06: pills were tried first and looked wrong -- `.background
    /// Color` fills the whole LINE FRAGMENT, so a long option became a ragged
    /// full-width bar that read as highlighted text. A numbered list is both
    /// clearer AND immune to that class: no fill, so nothing can flood the line.
    /// The number carries the accent; the text is an ordinary link run. Tapping
    /// routes to copyToComposer so the option can be edited before sending.
    /// A blank line closing a BLOCK (code fence, table, options).
    ///
    /// OWNER: "why isn't there a line space after the code block or table" --
    /// prose started flush against the card's bottom edge. It must be a real
    /// blank LINE, not paragraphSpacing on the block's last paragraph: spacing
    /// there lands inside that paragraph's line fragment, and a decorated block
    /// draws its card from those fragments, so it would GROW THE CARD instead
    /// of separating it. The roadmap card separator records the same fact.
    ///
    /// Shared by all three block kinds so they cannot drift apart again -- the
    /// options block got this fix on its own earlier and the other two did not.
    static func blockSpacer() -> NSAttributedString {
        NSAttributedString(string: "\n", attributes: [.font: NSFont.systemFont(ofSize: 8)])
    }

    /// The ONE parser for an options / options-multi fence body: one option
    /// per non-empty line, a leading bullet or "1." / "a)" marker stripped.
    /// Shared by the document renderer (`optionChips`) and the SwiftUI row
    /// path (`ChatOptionChoices`) so the two can never disagree on what the
    /// choices are.
    static func optionLines(_ body: String) -> [String] {
        var opts: [String] = []
        for raw in body.split(separator: "\n", omittingEmptySubsequences: false) {
            var line = raw.trimmingCharacters(in: .whitespaces)
            if let r = line.range(of: "^\\s*(?:[-*]\\s+|\\(?[0-9a-zA-Z][.)]\\s+)",
                                  options: .regularExpression) {
                line = String(line[r.upperBound...]).trimmingCharacters(in: .whitespaces)
            }
            if !line.isEmpty { opts.append(line) }
        }
        return opts
    }

    static func optionChips(_ body: String, style: Style, multi: Bool = false) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let opts = optionLines(body)
        guard !opts.isEmpty else { return out }

        // The header SAYS what to do. "Pick one" alone described the situation
        // without naming the affordance (owner: "it's not really obvious that a
        // choice can be selected"), and a document has no hover state to teach
        // it, so the instruction has to be written down.
        out.append(NSAttributedString(
            string: (multi ? "Pick any" : "Pick one")
                + (multi ? "  \u{00B7}  tap a box to check, then send\n"
                         : "  \u{00B7}  tap \u{2116} or \u{203A} to load it  \u{00B7}  text is selectable\n"),
            attributes: [
                .font: NSFont.systemFont(ofSize: 10, weight: .semibold),
                .foregroundColor: NSColor.secondaryLabelColor,
                .paragraphStyle: para(before: 8, spacing: 4, indent: 14),
            ]))
        // Computed BEFORE the row loop (registerCopyPayload's id IS the
        // option text's content hash -- see its doc comment -- so this
        // needs no two-pass registration-order dependency). Every row's
        // toggle link carries the WHOLE block's id order, comma-joined
        // (never a hyphen -- see the trailer's own note below on why a
        // hyphen silently corrupts a negative id), so a single checkbox
        // click can resolve "every option in THIS block, in order" without
        // the click handler needing to re-derive which rows belong
        // together. This is what lets a toggle live-merge the checked
        // selection into the composer draft (checkedOptionTexts / the
        // OptionDraftMerge-backed pane handler), not only the explicit
        // "Send N selected" tap.
        let ids = opts.map { registerCopyPayload($0) }
        registerOptionBlock(ids, multi: multi)
        let blockSpec = ids.map(String.init).joined(separator: ",")
        for (i, o) in opts.enumerated() {
            let idx = ids[i]
            // multi: a toggle that checks the box; single: load it straight in.
            let link = URL(string: multi
                ? "commandem-chat://optiontoggle/\(idx)/\(blockSpec)"
                : "commandem-chat://option/\(idx)")!
            let row = NSMutableAttributedString()
            let marker = multi
                ? (optionIsChecked(idx) ? "\u{2611} " : "\u{2610} ")
                : "\(i + 1). "
            row.append(NSAttributedString(string: marker, attributes: [
                .font: NSFont.monospacedDigitSystemFont(ofSize: 12, weight: .bold),
                .foregroundColor: NSColor.controlAccentColor,
                .link: link,
            ]))
            // DELIBERATELY NOT A LINK. NSTextView treats a drag that begins
            // inside a .link range as a link-drag, never a text selection, so
            // while the label carried .link the option text could not be
            // selected or copied by hand (owner report). The marker and the
            // chevron stay links, so the row is still tap-to-load; only the
            // prose in between becomes ordinary selectable text.
            row.append(NSAttributedString(string: o, attributes: [
                .font: NSFont.systemFont(ofSize: 12, weight: .regular),
                .foregroundColor: NSColor.controlAccentColor,
            ]))
            // A trailing chevron: the same "this goes somewhere" glyph every
            // list row uses, so the row reads as actionable at a glance.
            row.append(NSAttributedString(string: "  \u{203A}\n", attributes: [
                .font: NSFont.systemFont(ofSize: 12, weight: .semibold),
                .foregroundColor: NSColor.controlAccentColor.withAlphaComponent(0.7),
                .link: link,
            ]))
            row.addAttribute(.paragraphStyle,
                             value: para(before: 5, spacing: 3, indent: 30, tail: -14),
                             range: NSRange(location: 0, length: row.length))
            // A DISTINCT decoration instance per row -- fullAttributeRange
            // merges by object identity, so sharing one would fuse every option
            // into a single tall chip.
            row.addAttribute(blockAttr, value: BlockDecoration(kind: .option),
                             range: trimmedTrailingNewlines(
                                row.string, NSRange(location: 0, length: row.length)))
            out.append(row)
        }
        // Breathing room BELOW the block (owner: "there should be line spacing
        // after the choices"). A blank line, not paragraphSpacing on the last
        // row: spacing there lands inside that row's line fragment, so it would
        // grow the last chip instead of separating the block from what follows
        // -- the same distinction the roadmap card separator records.
        defer { out.append(blockSpacer()) }
        if multi {
            let n = ids.filter { optionIsChecked($0) }.count
            // "," NOT "-": ids are `String.hashValue`, which is routinely
            // NEGATIVE (Swift hashes with a per-PROCESS random seed, so
            // whether a given option's text hashes negative is effectively a
            // coin flip that re-flips on every relaunch). A hyphen separator
            // is ambiguous with a leading minus sign -- "-42-17".split(by:
            // "-") silently drops the sign and returns [42, 17], so a
            // negative-hashed checked option could never match
            // `optionIsChecked` on the parsing side and got dropped from
            // `picked` with no error (the bug behind "Use N selected does
            // nothing", owner report 2026-10-12, worse right after a
            // relaunch because the new process's hash seed can flip a
            // previously-positive id negative). A comma cannot appear inside
            // an Int's textual form, so it round-trips every sign. (Same
            // `blockSpec` the per-row toggle links above now carry.)
            let joined = blockSpec
            // A REAL, FILLED, button-looking control -- not a colored link.
            //
            // Owner, 2026-10-21 (screenshot of the old plain-text trailer):
            // "i select multiple options but they don't populate or stack in
            // chat. i usually need to copy and paste what i'm selecting."
            // Checking a box now live-writes the selection into the composer
            // draft directly (every `optiontoggle` click -- see
            // `checkedOptionTexts` and the pane's `applyOptionsSelection`,
            // OptionDraftMerge-backed), so THIS control is no longer the only
            // path to a populated composer. The owner's immediate follow-up
            // ("that option wasn't prominent enough and not visible enough")
            // asked for both at once: keep the control, but give it the same
            // visual weight as the composer's own primary Send button
            // (ChatComposerViews.composerActionButton: a filled accent
            // circle, white bold glyph, muted/gray when disabled) instead of
            // small colored text easy to miss at the bottom of a card.
            //
            // Reuses the exact pill-fill recipe already proven in this file
            // for the code-fence/table "Copy" chips: NBSP padding so the
            // `.backgroundColor` fill reads as a pill rather than a raw text
            // highlight (a bare space breaks the run across lines and paints
            // the fill across the rest of the line fragment -- the
            // 2026-09-08 owner report on those chips), and the trailing
            // newline carries NO `.link`/`.backgroundColor` of its own (the
            // 2026-10-13 "Use N selected renders but never reaches the
            // composer" fix this trailer already needed once, for the exact
            // same "a linked/filled run ending in \n balloons its hit-rect
            // to the full line width" mechanism).
            let labelStyle = para(before: 6, spacing: 4, indent: 30)
            let trailer = NSMutableAttributedString()
            // The FILL is drawn by BubbleLayoutManager.drawBackground via a
            // BlockDecoration (.optionSendActive/.optionSendDisabled, added
            // below the `.option` case), NEVER `.backgroundColor` -- that
            // attribute fills the whole LINE FRAGMENT, the exact bug class
            // `OptionBlockRenderTests.testNoBackgroundFillAnywhere` exists to
            // catch (the `.option` row chips were already fixed this way
            // once; see that case's own comment). The NBSP padding below
            // still matters: `bubblePath` sizes the drawn pill off the
            // GLYPH bounds, and non-breaking spaces widen those.
            let label: String
            if n > 0 {
                label = "\u{00A0}\u{2191}\u{00A0}Send \(n) selected\u{00A0}"
            } else {
                label = "\u{00A0}\u{2191}\u{00A0}check one or more\u{00A0}"
            }
            let run = NSMutableAttributedString(string: label, attributes: [
                .font: NSFont.systemFont(ofSize: 11.5, weight: n > 0 ? .bold : .semibold),
                .foregroundColor: n > 0 ? NSColor.white : NSColor.tertiaryLabelColor,
                .paragraphStyle: labelStyle,
            ])
            // Tapping this RE-AFFIRMS the live merge (the draft should
            // already hold these lines from every toggle above) and focuses
            // the composer -- never a second, competing write path. See
            // AppKitTranscriptView/TranscriptDocView's `optionsend` handling:
            // both now route through the SAME onOptionsSelectionChanged
            // closure a checkbox toggle uses. Disabled (nothing checked):
            // genuinely inert -- no `.link` at all, so there is nothing to
            // tap, matching the muted fill.
            if n > 0 {
                run.addAttribute(.link, value: URL(string: "commandem-chat://optionsend/\(joined)")!,
                                 range: NSRange(location: 0, length: run.length))
            }
            // The SAME pill shape either way, so the control does not change
            // SIZE the instant it becomes active -- a second "wasn't visible
            // enough" failure mode beyond the owner's first report.
            run.addAttribute(blockAttr,
                             value: BlockDecoration(kind: n > 0 ? .optionSendActive : .optionSendDisabled),
                             range: NSRange(location: 0, length: run.length))
            trailer.append(run)
            trailer.append(NSAttributedString(string: "\n", attributes: [.paragraphStyle: labelStyle]))
            out.append(trailer)
        }
        return out
    }

    /// Given an `optiontoggle`/`optionsend` URL's block-spec path component
    /// (the comma-joined copy-payload ids for ONE options-multi block, in
    /// the block's original on-screen order -- see `optionChips`), returns
    /// the text of every option in that block that is CURRENTLY checked, in
    /// that same order. Shared by both transcript renderers (AppKitTranscript
    /// and the settled TranscriptDocView) so a checkbox toggle and the
    /// "Send N selected" tap resolve the live selection identically.
    static func checkedOptionTexts(blockSpec: String) -> [String] {
        blockSpec.split(separator: ",").compactMap { Int($0) }
            .filter { optionIsChecked($0) }
            .compactMap { copyPayload($0) }
    }

    /// PLAIN-CLICK OPTION RESOLUTION -- the pure, testable core of "a click
    /// anywhere on an option chip loads it, like a button" (owner: "why do i
    /// need to click the numbers instead of anywhere within the options as if
    /// they're buttons on a website or app?").
    ///
    /// The marker ("1. ") and trailing chevron carry the `.link`; the label
    /// text between them deliberately does NOT (NSTextView turns a drag begun
    /// inside a `.link` range into a link-drag, so a linked label could never be
    /// selected -- a prior owner report). That left the LABEL, most of the
    /// chip's area, inert to a click. This resolves the row's option link for a
    /// click that lands ANYWHERE in the option row, so the hosting text view can
    /// fire the same handler a marker click fires.
    ///
    /// Returns nil (do NOT fire) when the click is not a plain option load:
    ///  - `index` is out of range,
    ///  - the character already carries a `.link` (the link machinery handles
    ///    it; firing here too would double-fire -- and for a multi-select
    ///    `optiontoggle` a second fire would silently cancel the toggle), or
    ///  - the character is not inside an option `BlockDecoration` row.
    ///
    /// Single-select rows resolve their `option` link; multi-select rows resolve
    /// their `optiontoggle` link identically, so a plain click checks the box.
    ///
    /// Pure + static so click-vs-fire is unit-tested (OptionChipClickTests)
    /// rather than only observable through a live mouse event.
    static func optionURLForPlainClick(in text: NSAttributedString, at index: Int) -> URL? {
        guard index >= 0, index < text.length else { return nil }
        // On an actual link run: leave it to the link machinery (no double-fire).
        if text.attribute(.link, at: index, effectiveRange: nil) != nil { return nil }
        // The character must sit inside an option row. Each row carries its OWN
        // BlockDecoration(kind: .option) instance, so the longest effective
        // range of blockAttr at this index is exactly that one row.
        var rowRange = NSRange(location: 0, length: 0)
        guard let deco = text.attribute(blockAttr, at: index,
                                        longestEffectiveRange: &rowRange,
                                        in: NSRange(location: 0, length: text.length))
                as? BlockDecoration, deco.kind == .option else { return nil }
        // The row's marker/chevron carry the option (or optiontoggle) link.
        var found: URL?
        text.enumerateAttribute(.link, in: rowRange) { value, _, stop in
            guard let u = value as? URL, u.scheme == "commandem-chat",
                  u.host == "option" || u.host == "optiontoggle" else { return }
            found = u
            stop.pointee = true
        }
        return found
    }

    // MARK: - Whole document

    // MARK: - Roadmap references as LINK RUNS
    //
    // OWNER (2026-08-21): "can we make it so that when phases and sub-phases
    // and milestones are mentioned in chat that they can be clicked to access
    // their roadmap views?"
    //
    // This is the cheapest kind of feature to add to a DOCUMENT and would have
    // been genuinely awkward as views: a reference is just a range of text
    // with a URL, so it costs one attribute and zero layout. Same mechanism
    // the per-message actions and the diff's Stage/Discard already ride.
    //
    // WHAT COUNTS AS A REFERENCE, deliberately narrow. An agent writing about
    // this roadmap says "mission 4", "#4", "4.2", or "C2" -- so those are the
    // forms matched, and ONLY when they read as a reference:
    //   - "mission 4" / "Mission 4.2" (the current product vocabulary)
    //   - "phase 4" / "Phase 4.2"  (legacy vocabulary, kept for old chats)
    //   - "#4" / "#4.2"            (the hash form the pane itself prints)
    //   - "C2" / "Campaign 2"      (campaign, the pane's own badge)
    //   - "M2" / "Milestone 2"     (legacy campaign vocabulary)
    // A bare "4.2" is NOT matched: version numbers, ratios, timings and
    // measurements all look like that, and turning "0.18s" or "4.2x" into a
    // link would be worse than the feature is worth. False links in prose are
    // more annoying than missing ones.
    static let roadmapRefPattern = try? NSRegularExpression(
        pattern: #"(?<![\w#])(?:(?:[Pp]hases?|[Mm]issions?)\s+#?(\d{1,3})(?:\.(\d{1,3}))?|#(\d{1,3})(?:\.(\d{1,3}))?|(?:(?:[Cc]ampaigns?|[Mm]ilestones?)\s+#?|\b[CMcm])(\d{1,2})\b)"#)

    /// A parsed reference. Legacy phase/milestone spellings remain accepted by
    /// the parser, while the in-memory contract uses Mission/Campaign names.
    struct RoadmapRef: Equatable {
        var mission: Int?
        var missionID: String?
        var task: Int?
        var campaign: Int?
    }

    static func roadmapRefURL(_ r: RoadmapRef) -> URL? {
        if let m = r.campaign { return URL(string: "commandem-roadmap://campaign/\(m)") }
        guard let p = r.mission else { return nil }
        if let t = r.task { return URL(string: "commandem-roadmap://task/\(p)/\(t)") }
        return URL(string: "commandem-roadmap://mission/\(p)")
    }

    static func parseRoadmapRef(_ url: URL) -> RoadmapRef? {
        guard url.scheme == "commandem-roadmap" else { return nil }
        let parts = url.pathComponents.filter { $0 != "/" }
        switch url.host {
        case "campaign", "milestone":
            return parts.first.flatMap(Int.init).map { RoadmapRef(campaign: $0) }
        case "mission", "phase":
            return parts.first.flatMap(Int.init).map { RoadmapRef(mission: $0) }
        case "task":
            guard parts.count >= 2, let p = Int(parts[0]), let t = Int(parts[1]) else { return nil }
            return RoadmapRef(mission: p, task: t)
        default: return nil
        }
    }

    /// Link every roadmap reference in `out`, in place.
    ///
    /// Skips ranges that already carry a link -- a reference inside a code
    /// fence or an action run must not be hijacked, and a fence is exactly
    /// where "#4" is likely to mean something else entirely.
    // The registered project names, snapshotted by the model (projects.didSet)
    // so the static doc builder can validate a <project>#<n> mission ref without
    // threading the registry through build(). Lock-guarded: read on the build
    // thread, written on the main thread. Display-only, like copyPayloads.
    private static let projNamesLock = NSLock()
    private static var _knownProjectNames = Set<String>()
    static var knownProjectNames: Set<String> {
        get { projNamesLock.lock(); defer { projNamesLock.unlock() }; return _knownProjectNames }
        set { projNamesLock.lock(); _knownProjectNames = newValue; projNamesLock.unlock() }
    }

    // <project>@m-xxxxxxxx is the durable cross-project Mission identity;
    // <project>#<n> remains a readable legacy alias. A project prefix keeps both
    // forms distinct from the current-project prose links above.
    static let missionRefPattern = try? NSRegularExpression(
        pattern: #"(?<![\w#/])([A-Za-z][\w.-]{0,40})(?:#(\d{1,4})\b|@(m-[0-9a-f]{8})\b)"#)

    // Linkify <project>#<n> where <project> is a REGISTERED project, to the
    // commandem://roadmap deep link (cross-project; opens that project's Roadmap
    // tab + mission N). Clicks fall through to the OS -> the app's onOpenURL, so no
    // click-handler wiring is needed here. Unknown names are left as plain text.
    static func linkMissionRefs(_ out: NSMutableAttributedString) {
        guard let re = missionRefPattern else { return }
        let known = knownProjectNames
        guard !known.isEmpty else { return }
        let full = NSRange(location: 0, length: out.length)
        let text = out.string
        var hits: [(NSRange, String, String)] = []
        re.enumerateMatches(in: text, range: full) { m, _, _ in
            guard let m else { return }
            if out.attribute(.link, at: m.range.location, effectiveRange: nil) != nil { return }
            guard let pr = Range(m.range(at: 1), in: text) else { return }
            let numberRange = m.range(at: 2)
            let idRange = m.range(at: 3)
            let token: String
            if numberRange.location != NSNotFound, let nr = Range(numberRange, in: text),
               let n = Int(text[nr]), n >= 1 {
                token = String(n)
            } else if idRange.location != NSNotFound, let ir = Range(idRange, in: text) {
                token = String(text[ir])
            } else { return }
            let proj = String(text[pr])
            // Exact match first, else case-insensitive -- link the CANONICAL name.
            guard let canonical = known.first(where: { $0 == proj })
                ?? known.first(where: { $0.caseInsensitiveCompare(proj) == .orderedSame })
            else { return }
            hits.append((m.range, canonical, token))
        }
        for (range, proj, token) in hits {
            let enc = proj.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? proj
            guard let url = URL(string: "commandem://roadmap/\(enc)/\(token)") else { continue }
            out.addAttributes([.link: url,
                               .foregroundColor: NSColor.linkColor,
                               .underlineStyle: NSUnderlineStyle.single.rawValue,
                               .underlineColor: NSColor.tertiaryLabelColor], range: range)
        }
    }

    static func linkRoadmapRefs(_ out: NSMutableAttributedString) {
        guard let re = roadmapRefPattern else { return }
        let full = NSRange(location: 0, length: out.length)
        let text = out.string
        // Collect first, mutate after: editing attributes while enumerating
        // matches over the same string is asking for trouble.
        var hits: [(NSRange, RoadmapRef)] = []
        re.enumerateMatches(in: text, range: full) { m, _, _ in
            guard let m else { return }
            if out.attribute(.link, at: m.range.location, effectiveRange: nil) != nil { return }
            func grp(_ i: Int) -> Int? {
                let r = m.range(at: i)
                guard r.location != NSNotFound, let rr = Range(r, in: text) else { return nil }
                return Int(text[rr])
            }
            var ref = RoadmapRef()
            if let ms = grp(5) { ref.campaign = ms }
            else if let p = grp(1) { ref.mission = p; ref.task = grp(2) }
            else if let p = grp(3) { ref.mission = p; ref.task = grp(4) }
            guard ref != RoadmapRef() else { return }
            hits.append((m.range, ref))
        }
        for (range, ref) in hits {
            guard let url = roadmapRefURL(ref) else { continue }
            out.addAttributes([.link: url,
                               .foregroundColor: NSColor.linkColor,
                               .underlineStyle: NSUnderlineStyle.single.rawValue,
                               .underlineColor: NSColor.tertiaryLabelColor], range: range)
        }
    }

    // MARK: - Per-message actions as LINK RUNS
    //
    // How a DOCUMENT keeps per-item actions -- the DiffDoc precedent, where
    // Stage/Discard ride link runs per hunk. This is what closes the false
    // choice the campaign had been stuck in: the 229x document path could not
    // carry an action bar, so the fast renderer cost you every per-message
    // control. It does not have to. A link run is a range of text with a URL,
    // and NSTextView reports the click with the character index -- which is
    // per-message targeting inside a single laid-out document, at zero layout
    // cost (a link is an ATTRIBUTE, not a view).
    //
    // The affordances are DELIBERATELY the row's own vocabulary (Copy, Reply,
    // Edit, Resend, Retry, tool expand, open file), so switching
    // renderers is not a re-learn.

    /// tableAt re-extracts the Nth table from a message's markdown -- the
    /// chip link carries only (ordinal, message id), so the handler re-parses
    /// with the SAME cachedBlocks the doc rendered from (ordinals agree by
    /// construction for tables inside the rendered prefix).
    static func tableAt(_ text: String, ordinal: Int) -> MarkdownText.ParsedTable? {
        var n = -1
        for blk in MarkdownText.cachedBlocks(text) {
            if case .table(let tbl) = blk {
                n += 1
                if n == ordinal { return tbl }
            }
        }
        return nil
    }

    /// tableMarkdown regenerates GFM from a parsed table (headers, alignment
    /// row with the colon syntax, body rows) -- the copy-as-markdown payload.
    /// Pure; round-trip pinned by a test so copied output re-parses.
    static func tableMarkdown(_ tbl: MarkdownText.ParsedTable) -> String {
        func row(_ cells: [String]) -> String {
            "| " + cells.map { $0.replacingOccurrences(of: "|", with: "\\|") }.joined(separator: " | ") + " |"
        }
        var alignRow: [String] = []
        for i in tbl.headers.indices {
            switch i < tbl.alignments.count ? tbl.alignments[i] : .leading {
            case .leading: alignRow.append("---")
            case .center: alignRow.append(":---:")
            case .trailing: alignRow.append("---:")
            }
        }
        var lines = [row(tbl.headers), "| " + alignRow.joined(separator: " | ") + " |"]
        lines += tbl.rows.map(row)
        return lines.joined(separator: "\n")
    }

    /// The link action a privacy chip carries (see privacyChip).
    static let privacyLabelAction = "privacylabel"

    /// The label chip as an attributed run. Meta-sized and meta-coloured so it
    /// reads as chrome beside the timestamp; the tooltip carries the reason.
    static func privacyChip(_ label: ChatPrivacyLabel, message id: UUID, style: Style,
                            paragraph: NSParagraphStyle, leading: Bool) -> NSAttributedString {
        let out = NSMutableAttributedString()
        if leading {
            out.append(NSAttributedString(string: "  ", attributes: [
                .font: NSFont.systemFont(ofSize: max(style.bodySize - 3, 9)), .paragraphStyle: paragraph,
            ]))
        }
        out.append(NSAttributedString(string: label.chipText, attributes: [
            .font: NSFont.systemFont(ofSize: max(style.bodySize - 3, 9)),
            .foregroundColor: style.colour == .off ? NSColor.secondaryLabelColor : style.palette.color(.meta),
            .underlineStyle: NSUnderlineStyle.patternDot.union(.single).rawValue,
            .underlineColor: NSColor.tertiaryLabelColor,
            .toolTip: label.explanation,
            .link: linkURL(action: privacyLabelAction, message: id),
            .paragraphStyle: paragraph,
        ]))
        return out
    }

    static func infoDot(_ id: UUID, automatic: Bool, style: Style,
                        paragraph: NSParagraphStyle, ink: NSColor? = nil) -> NSAttributedString {
        let size = NSFont.systemFont(ofSize: max(style.bodySize - 3, 9))
        let out = NSMutableAttributedString(string: "  ", attributes: [.font: size, .paragraphStyle: paragraph])
        out.append(NSAttributedString(string: automatic ? "◦" : "·", attributes: [
            .font: size,
            .foregroundColor: ink ?? (style.colour == .off ? NSColor.secondaryLabelColor : style.palette.color(.meta)),
            .toolTip: MessageInfo.title,
            .link: linkURL(action: MessageInfo.action, message: id),
            .paragraphStyle: paragraph,
        ]))
        return out
    }

    static func linkURL(action: String, message id: UUID) -> URL {
        URL(string: "commandem-msg://\(action)/\(id.uuidString)")!
    }

    // A resume-injected context summary, NOT a genuine user turn. claude
    // prepends it as a role=user message when a session is continued past its
    // context window; it is thousands of chars of plumbing that must not render
    // as a user bubble (the "giant blue block" field bug). The opening line is
    // a stable claude marker; matched case-insensitively after leading space.
    static func isCarriedSummary(_ text: String) -> Bool {
        let head = text.trimmingCharacters(in: .whitespacesAndNewlines)
            .prefix(120).lowercased()
        return head.hasPrefix("this session is being continued from a previous conversation")
    }

    static func parseLink(_ url: URL) -> (action: String, id: UUID)? {
        guard url.scheme == "commandem-msg", let action = url.host else { return nil }
        let raw = url.path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard let id = UUID(uuidString: raw) else { return nil }
        return (action, id)
    }

    /// What the document is allowed to offer. `nil` = no action runs at all,
    /// which is the SETTLED-region contract the split path relies on (those
    /// messages have live SwiftUI rows elsewhere, and two action bars for one
    /// message would be worse than none).
    struct ActionPolicy {
        var canRetry: Bool
        /// Whether editing a user message can rewind the session onto a
        /// branch (claude --resume plus a session-file rewind). false for an
        /// agent without the "fork" capability, or an ephemeral-retention
        /// privacy mode -- editAndRewind (ChatActions.swift) already degrades
        /// to a plain resend in that case, but the action LABEL must say so
        /// up front (task 607.6's "edit/rewind presentation" gap: the
        /// mechanism degraded silently while the link still read "Edit").
        var canRewind: Bool = true
        /// Messages whose folded body is currently expanded.
        var expanded: Set<UUID>
        /// Tool rows currently expanded.
        var expandedTools: Set<UUID>
        /// Collapsed tool-call RUNS currently expanded, keyed by the run
        /// head's message id. A separate set from expandedTools on purpose:
        /// the head row's own result arrowhead must keep toggling ITS result,
        /// not fold the whole run back.
        var expandedRuns: Set<UUID> = []
    }

    /// A decoration range with trailing newlines removed.
    ///
    /// WHY (caught in a real-window capture, 2026-08-19): a card drawn over a
    /// range that ENDS in a newline unions in the NEXT line fragment's used
    /// rect, so every code card bled a gray band across the paragraph beneath
    /// it. The glyph for a trailing newline lives on the following line.
    static func trimmedTrailingNewlines(_ text: String, _ range: NSRange) -> NSRange {
        var r = range
        let ns = text as NSString
        while r.length > 0,
              ns.substring(with: NSRange(location: r.location + r.length - 1, length: 1)) == "\n" {
            r.length -= 1
        }
        return r
    }

    private static func actionRun(_ title: String, _ action: String, _ id: UUID,
                                  style: Style, align: NSTextAlignment) -> NSAttributedString {
        NSAttributedString(string: title, attributes: [
            .font: NSFont.systemFont(ofSize: max(style.bodySize - 4, 9)),
            .link: linkURL(action: action, message: id),
            // Explicit blue + underline now that the view's default link styling
            // is neutralized to cursor-only (see makeNSView).
            .foregroundColor: NSColor.linkColor,
            .underlineStyle: NSUnderlineStyle.single.rawValue,
            .paragraphStyle: para(before: 2, spacing: 4, align: align),
        ])
    }

    private static func actionSeparator(_ style: Style) -> NSAttributedString {
        chrome("  \u{00B7}  ", style: style, color: .tertiaryLabelColor)
    }

    /// The action line under one message. Kept to ONE line so the document's
    /// height cost per message is a single line fragment.
    static func actionLine(_ m: CommandemChat.ChatMessage, style: Style,
                           policy: ActionPolicy) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let align: NSTextAlignment = m.role == "user" ? .right : .natural
        var first = true
        func add(_ title: String, _ action: String) {
            if !first { out.append(actionSeparator(style)) }
            first = false
            out.append(actionRun(title, action, m.id, style: style, align: align))
        }
        add("Copy", "copy")
        add("Reply", "reply")
        if m.role == "user" {
            add(policy.canRewind ? "Edit" : "Edit (resend)", "edit")
            add("Resend", "resend")
        } else {
            if policy.canRetry { add("Retry", "retry") }
            // Regenerate removed from the action line, and ActionPolicy no
            // longer carries canRegenerate at all (owner, 2026-09-06).
        }
        if ChatMessageRow.shouldFold(m.text) {
            add(policy.expanded.contains(m.id) ? "Fold" : "Show full message", "fold")
        }
        out.append(NSAttributedString(string: "\n"))
        return out
    }

    // The tool row's affordances -- open-the-file (the underlined FILENAME link)
    // and expand (the ▾/▴ arrowhead after it) -- are now inline on the row
    // itself (see buildMessage, case "tool"), not a separate action line. The
    // owner wanted the filename to BE the open link ("filenames underlined
    // instead of an open-file link"), so the standalone toolActionLine was
    // removed.

    /// Divider runs for the "New" marker and the resumed-session boundary,
    /// placed by the SAME timestamp/flag logic the row path uses.
    static func build(_ messages: [CommandemChat.ChatMessage], style: Style,
                      newMarker: Date?, policy: ActionPolicy? = nil) -> NSAttributedString {
        buildWithRanges(messages, style: style, newMarker: newMarker, policy: policy).text
    }

    /// The same document, plus WHERE each message landed in it. A document has
    /// no per-message view to scroll to, so find/jump needs the character
    /// range -- which the assembly already knows and would otherwise throw
    /// away. Returning it here is what lets the fast renderer keep
    /// find-in-chat instead of listing it as a casualty.
    /// Grouping window: same speaker, within five minutes, both real turns (a
    /// tool or system row between them breaks the group, because the
    /// conversation visibly changed hands).
    static func continuesPrevious(_ prev: CommandemChat.ChatMessage,
                                  _ m: CommandemChat.ChatMessage) -> Bool {
        let roles: Set<String> = ["user", "assistant"]
        guard roles.contains(prev.role), roles.contains(m.role),
              prev.role == m.role, !m.steering, !prev.steering,
              ChatAutomaticReason.presentation(role: prev.role, known: prev.automaticReason, historical: prev.historical, text: prev.text).caption == nil,
              ChatAutomaticReason.presentation(role: m.role, known: m.automaticReason, historical: m.historical, text: m.text).caption == nil else { return false }
        return m.timestamp.timeIntervalSince(prev.timestamp) < 300
    }

    /// Flat style, or a long user message rendered as a full-width document:
    /// no trailing-side bubble to align under.
    static func presentationIsDocument(_ m: CommandemChat.ChatMessage, style: Style) -> Bool {
        let body = ReplyRoute.split(ChatAutomaticReason.presentation(role: m.role, known: m.automaticReason,
            historical: m.historical, text: m.text).body).body
        return style.documentLook || (body.count > 500 && style.longUserStyle == .document)
    }

    /// How much of a thinking row shows WITHOUT expanding -- enough to read
    /// the thought, small enough that reasoning-heavy turns don't dominate
    /// the transcript. Short thoughts render whole (no arrow, nothing hidden);
    /// anything over the cap also uses it as the collapsed-preview slice
    /// length, so raising the cap enlarges that preview too.
    ///
    /// Owner report: "why is codex thinking still truncated?" Codex emits a
    /// reasoning SUMMARY for only ~5% of reasoning items (the rest are
    /// encrypted-only, nothing Commandem can show); across 12 recent
    /// ~/.codex/sessions, those real summaries measured ~440-550 chars
    /// median, max ~1,670. The old 280-char cap folded essentially every one
    /// of them behind "Show full thinking" -- not reasoning-heavy turns
    /// dominating the transcript, just the normal case rendering truncated.
    /// 1,200 comfortably fits a single median summary (~2.4x headroom) AND
    /// two consecutive ones back to back (~1,080 at the median), while still
    /// folding the rare near-max (~1,670) outlier -- so typical Codex
    /// thinking now shows whole and only genuinely long reasoning folds.
    static let thinkingPreviewCap = 1200

    /// A run with at least this many TOOL calls folds to one summary line
    /// ("⚙ 12 steps · Bash ×10, Read ×2 ▾"). Two owner calibrations, same
    /// day: 4 first, then "include the bash calls that aren't useful along
    /// with the tool calls" -- so any run of 2+ consolidates and only a
    /// SINGLE call keeps its own row (folding one row into one row buys
    /// nothing).
    static let toolRunFoldThreshold = 2

    /// An assistant narration row this short, SANDWICHED between two tool
    /// calls in the same run, does not break the fold either (see
    /// `toolRunHeads`'s doc comment for the full trigger/evidence).
    ///
    /// Trigger: owner report 2026-10-30, "why is codex not condensing steps
    /// similarly to claude?" Mechanism, CONVICTED against real transcripts
    /// (redacted event-type sequences only, never raw text, extracted from
    /// `~/.codex/sessions/2026/10/18/rollout-...-4647-7601-...jsonl` via the
    /// existing codex history reader shape, `internal/sources/codex/
    /// history_page.go`'s `agent_message`/`custom_tool_call` mapping):
    /// Codex narrates in short bursts BETWEEN tool calls within one turn far
    /// more than Claude does, and the old `toolRunHeads` broke the run on
    /// ANY non-tool row, so every narrated step read as its own 1-tool run
    /// -- always below `toolRunFoldThreshold` -- and nothing ever condensed.
    /// Measured over that session's 12 real multi-tool-call tasks: 41
    /// genuinely SANDWICHED narration rows (a tool call immediately before
    /// AND, skipping only reasoning, another tool call after) measured
    /// 174-581 chars; the 10 TRAILING rows (after a task's LAST tool call --
    /// i.e. the actual answer) measured 348-2303 chars. 600 covers every
    /// measured sandwiched row with headroom and leaves anything longer
    /// breaking the run, so a message long enough to plausibly BE the
    /// answer is never at risk from the cap alone -- and separately, the
    /// POSITION requirement in `toolRunHeads` (another tool call must
    /// actually follow) already excludes a trailing final answer by
    /// construction, regardless of its length.
    static let toolRunNarrationCap = 600

    /// A genuine member of a foldable tool run: the tool itself (unchanged
    /// from the original design -- a tool result carrying an image stays
    /// its own row, never folds).
    ///
    /// REFINED (owner screenshot 2026-10-30, "why is a resumed Codex chat's
    /// PAGED older history never condensing -- it alternates "Tool call: exec
    /// (partial history)" / "Tool output (partial history)" / "Thinking
    /// (partial history)" one row per step forever"). CONVICTED mechanism:
    /// this predicate matched only `role == "tool"` -- the LIVE tool-row
    /// shape -- never `role == "history_activity"`, the role EVERY paged
    /// Codex history row gets (`ChatHistoryRows.message()` forces that role
    /// for an `event == "history_activity"` wire row regardless of its
    /// `historyActivityKind`). So a `tool_call`/`tool_output` paged-history
    /// row could never become a run member, and f4edd38ef's parity fix
    /// (which only touched this same predicate) never reached it either.
    /// `thinking`-kind paged rows are handled by `isRunPassThrough` below,
    /// not here (mirroring how live `thinking` is a pass-through, not a
    /// member).
    private static func isToolRunMember(_ m: CommandemChat.ChatMessage) -> Bool {
        if m.role == "tool" { return m.toolImages.isEmpty }
        if m.role == "history_activity" {
            return ["tool_call", "tool_output"].contains(m.historyActivityKind)
        }
        return false
    }

    /// A run member that counts toward the visible "N steps" total and the
    /// fold threshold. Live tool rows combine a call AND its result into ONE
    /// `ChatMessage` (one step); paged Codex history splits them into TWO
    /// separate records (`internal/sources/codex/history_page.go`'s
    /// `tool_call`/`tool_output` rows), so counting both would double the
    /// reported step count. Saved pairs deliberately fold even when they contain
    /// only one call: two saved records are still one user-visible step. A
    /// `tool_output` record still folds (it is a run MEMBER, hidden the same
    /// as any other), it just never adds its own step to the count.
    private static func isToolRunStep(_ m: CommandemChat.ChatMessage) -> Bool {
        isToolRunMember(m) && !(m.role == "history_activity" && m.historyActivityKind == "tool_output")
    }

    /// A row that does not itself belong to the run (never hidden, never
    /// counted -- it keeps rendering its own line exactly as it always has)
    /// but does not BREAK the run either: the scan looking for the run's
    /// next tool call treats it as transparent. Reasoning/thinking
    /// continues UNCONDITIONALLY (length is irrelevant -- the owner's own
    /// thinking-stays-visible decision below is unaffected either way,
    /// since this only changes run-COUNTING, never thinking's own
    /// rendering). A short assistant narration is only a CANDIDATE here --
    /// `toolRunHeads` commits it to the run only when a tool call is
    /// actually found afterward (the "sandwiched" requirement), so this
    /// predicate alone never decides position, only shape.
    private static func isRunPassThrough(_ m: CommandemChat.ChatMessage) -> Bool {
        if m.role == "thinking" { return true }
        // A paged-history "thinking" record (empty or with real text) is the
        // history_activity analog of the live `role == "thinking"` row just
        // above: it must not break a surrounding tool run, same as live.
        // It is ALSO separately folded (empty always, readable at 2+) into
        // its own "N reasoning steps" line by `thinkingRunHeads` (checked
        // first in `buildWithRanges`, before this function's range is
        // consulted), so there is no double-handling -- this only decides
        // whether the SCAN treats it as transparent, never how it renders.
        if m.role == "history_activity", m.historyActivityKind == "thinking" { return true }
        if m.role == "assistant", !m.steering, m.toolImages.isEmpty,
           m.text.count <= toolRunNarrationCap { return true }
        return false
    }

    /// Maps each index of a collapsible tool run to the run head's message
    /// id.
    ///
    /// HISTORY, recorded so it is not re-litigated: the first cut (2026-09-13)
    /// chained thinking INTO the blocks ("chain successive tool calls into a
    /// single collapsed element"); the owner then drew a different line the
    /// same day -- "i want to see the thinking messages displayed in chat
    /// histories and separated from the other steps that are less
    /// meaningful" -- so thinking broke a run and rendered its own VISIBLE
    /// preview between the folds, and only tool noise condensed.
    ///
    /// REFINEMENT (2026-10-30, owner: "why is codex not condensing steps
    /// similarly to claude?" -- see `toolRunNarrationCap`'s doc comment for
    /// the full mechanism). The 2026-09-13 decision stands for thinking's
    /// own RENDERING (it still always displays its own visible row, never
    /// absorbed into a summary) but is refined for run-COUNTING: a run of
    /// tool calls now continues ACROSS an intervening reasoning/thinking
    /// row and across a SHORT assistant narration row that turns out to sit
    /// between two tool calls, agent-neutral (no provider check anywhere in
    /// this function) -- it breaks only on a real user/assistant message
    /// (long, or not followed by another tool call), an image-bearing tool
    /// result, or the New-marker boundary. Approval prompts and plan cards
    /// never reach this function at all (they are separate overlay state,
    /// `pendingConfirm`/`pendingPlan`, never a `ChatMessage` row), and an
    /// error becomes `role == "system"`, which already is not a run member
    /// and not a pass-through candidate -- both already break by
    /// construction, unchanged.
    static let maximumSavedToolFragmentRows = SavedHistoryReadingUnits.maximumFragmentRows
    static func isSavedToolGroupMember(_ message: CommandemChat.ChatMessage) -> Bool {
        message.historical && message.role == "history_activity"
            && ["tool_call", "tool_output"].contains(message.historyActivityKind)
    }

    static func isSavedActivityGroupMember(_ message: CommandemChat.ChatMessage) -> Bool {
        isSavedToolGroupMember(message) || (message.historical && ChatHistoryRows.isHistoricalThinking(message))
    }

    /// Shared bounded activity parts for BOTH tool and reasoning folds. Counting
    /// all source records prevents overlapping aliases from joining two400-row
    /// parts into an unbounded reading unit. Real conversation always breaks a
    /// saved part; short live narration keeps its existing separate policy.
    /// Parts align from the newest end so prepending older records does not move
    /// complete newer parts. A part is source coverage, never whole-run proof.
    static func savedActivityGroupParts(_ messages: [CommandemChat.ChatMessage], boundary: Int = -1) -> [Range<Int>] {
        var parts: [Range<Int>] = [], at = 0
        while at < messages.count {
            guard isSavedActivityGroupMember(messages[at]) else { at += 1; continue }
            var end = at + 1
            while end < messages.count, end != boundary, isSavedActivityGroupMember(messages[end]) { end += 1 }
            var count = (end - at - 1) % maximumSavedToolFragmentRows + 1
            while at < end {
                let next = at + count
                parts.append(at..<next); at = next; count = maximumSavedToolFragmentRows
            }
        }
        return parts
    }

    /// Tool runs cross saved reasoning, which retains its own visible fold.
    /// Leading/trailing reasoning is not assigned to the tool header.
    static func savedToolGroupParts(_ messages: [CommandemChat.ChatMessage], boundary: Int = -1) -> [Range<Int>] {
        savedActivityGroupParts(messages, boundary: boundary).compactMap { part in
            guard let first = part.first(where: { isSavedToolGroupMember(messages[$0]) }),
                  let last = part.last(where: { isSavedToolGroupMember(messages[$0]) }) else { return nil }
            return first..<(last + 1)
        }
    }

    static func toolRunHeads(_ messages: [CommandemChat.ChatMessage],
                             boundary: Int = -1) -> [Int: UUID] {
        var out: [Int: UUID] = [:]
        for part in savedToolGroupParts(messages, boundary: boundary)
            where part.filter({ isSavedToolGroupMember(messages[$0]) }).count >= 2 {
            let head = messages[part.lowerBound].id
            for index in part { out[index] = head }
        }
        var i = 0
        while i < messages.count {
            guard isToolRunMember(messages[i]), !isSavedActivityGroupMember(messages[i]) else { i += 1; continue }
            var j = i + 1
            var lastTool = i
            var toolCount = isToolRunStep(messages[i]) ? 1 : 0
            while j < messages.count, j != boundary {
                if isSavedActivityGroupMember(messages[j]) { break }
                if isToolRunMember(messages[j]) {
                    lastTool = j
                    if isToolRunStep(messages[j]) { toolCount += 1 }
                    j += 1; continue
                }
                guard isRunPassThrough(messages[j]) else { break }
                j += 1
            }
            if toolCount >= toolRunFoldThreshold {
                let head = messages[i].id
                for k in i...lastTool { out[k] = head }
            }
            i = lastTool + 1
        }
        return out
    }

    /// A real saved run link names exactly one bounded source part. Resolve
    /// from the immutable rendered messages, never from the mutable live model.
    static func savedRunDetailsMessages(_ id: UUID, messages: [CommandemChat.ChatMessage],
                                        newMarker: Date?) -> [CommandemChat.ChatMessage]? {
        let boundary = ChatTranscriptView.firstNewBoundary(messages, marker: newMarker) ?? -1
        guard let index = messages.firstIndex(where: { $0.id == id }),
              let part = savedActivityGroupParts(messages, boundary: boundary).first(where: { $0.contains(index) }) else { return nil }
        let toolHeads = toolRunHeads(messages, boundary: boundary)
        if isSavedToolGroupMember(messages[index]), toolHeads[index] == id { return Array(messages[part]) }
        let reasoningHeads = thinkingRunHeads(messages, boundary: boundary)
        let run = messages.enumerated().compactMap { offset, message in reasoningHeads[offset] == id ? message : nil }
        guard reasoningHeads[index] == id, savedReasoningNeedsDetails(run) else { return nil }
        return Array(messages[part])
    }

    static func savedReasoningNeedsDetails(_ run: [CommandemChat.ChatMessage]) -> Bool {
        // Every folded readable saved-reasoning group uses the same single
        // bounded details resource. Many small inline expansions must not
        // multiply past the main document budget. Live thinking and singleton
        // readable saved rows retain their ordinary rendering.
        !run.isEmpty && run.allSatisfy({ $0.historical && ChatHistoryRows.isHistoricalThinking($0) })
            && run.contains(where: { !ChatHistoryRows.isEmptyThinking($0) })
    }

    private static func toolRunLine(_ label: String, arrow: String, head: UUID,
                                    failed: Bool) -> NSAttributedString {
        let font = NSFont.monospacedSystemFont(ofSize: 10, weight: .regular)
        let p = para(before: 8, spacing: 2)
        let s = NSMutableAttributedString()
        s.append(NSAttributedString(string: label, attributes: [
            .font: font, .paragraphStyle: p,
            .foregroundColor: failed ? NSColor.systemRed : NSColor.secondaryLabelColor,
        ]))
        s.append(NSAttributedString(string: "  " + arrow + "\n", attributes: [
            .font: font, .paragraphStyle: p,
            .foregroundColor: NSColor.secondaryLabelColor,
            .link: linkURL(action: "toolrun", message: head),
        ]))
        return s
    }

    /// The same line as `toolRunLine`, built from colour runs: the words stay
    /// meta, a family glyph carries its hue, and only a "failed" segment is
    /// red (the original reddened the WHOLE label when anything failed).
    private static func colouredToolRunLine(_ runs: [(String, NSColor)], arrow: String, head: UUID,
                                            palette: TranscriptPalette) -> NSAttributedString {
        let font = NSFont.monospacedSystemFont(ofSize: 10, weight: .regular)
        let p = para(before: 8, spacing: 2)
        let s = NSMutableAttributedString()
        for (text, colour) in runs {
            s.append(NSAttributedString(string: text, attributes: [
                .font: font, .paragraphStyle: p, .foregroundColor: colour]))
        }
        s.append(NSAttributedString(string: "  " + arrow + "\n", attributes: [
            .font: font, .paragraphStyle: p, .foregroundColor: palette.color(.meta),
            .link: linkURL(action: "toolrun", message: head),
        ]))
        return s
    }

    private static func toolRunSummary(_ run: [CommandemChat.ChatMessage],
                                       head: UUID, style: Style) -> NSAttributedString {
        if !run.isEmpty, run.allSatisfy(isSavedToolGroupMember) {
            let calls = run.filter { $0.historyActivityKind == "tool_call" }.count
            let outputs = run.count - calls
            var label = calls > 0 ? "⚙ \(calls) saved step\(calls == 1 ? "" : "s")" : "⚙ \(outputs) saved output records"
            var names: [String] = [], counts: [String: Int] = [:]
            for record in run where record.historyActivityKind == "tool_call" && !record.toolName.isEmpty {
                let name = String(record.toolName.prefix(32))
                if counts[name] == nil { names.append(name) }
                counts[name, default: 0] += 1
            }
            let tools = names.prefix(4).map { name in
                let n = counts[name] ?? 0
                return n > 1 ? "\(name) ×\(n)" : name
            }
            if !tools.isEmpty { label += " · " + tools.joined(separator: ", ") }
            if run.count == maximumSavedToolFragmentRows { label += " · bounded part" }
            let errors = run.filter(\.historyReportedError).count
            if errors > 0 { label += " · \(errors) source error record\(errors == 1 ? "" : "s")" }
            label += HarnessLookSwitch.think == .today ? " · View saved steps" : " · Show steps"
            let text = NSMutableAttributedString(attributedString: toolRunLine(label, arrow: HarnessLookSwitch.think == .today ? "›" : "\u{25BE}", head: head, failed: errors > 0))
            text.addAttribute(.link, value: linkURL(action: "toolrun", message: head), range: NSRange(location: 0, length: text.length - 1))
            text.addAttribute(.toolTip, value: ChatHistoryRows.savedToolRecordNote, range: NSRange(location: 0, length: text.length))
            return text
        }
        var counts: [String: Int] = [:]
        var order: [String] = []
        for r in run where !r.toolName.isEmpty {
            if counts[r.toolName] == nil { order.append(r.toolName) }
            counts[r.toolName, default: 0] += 1
        }
        // Owner report, verbatim: a collapsed group reading "⚙ 6 steps ·
        // Bash ×6 · 1 failed" when in fact one grep call exited 1 and
        // nothing else was wrong. Count toward "failed" only the REAL
        // failure kinds (blocked/denied/sandbox/timeout/error, and an
        // unclassified toolError -- fail-safe); an ordinary non-zero exit
        // or a missing-binary not_found never contributes (see
        // ChatMessage.isNeutralToolFailure), so a group of all-ordinary
        // exits shows no "failed" suffix at all. A paged-history record has
        // no live `toolError`/classification (ChatHistoryRows.message()
        // deliberately never populates it -- see its own doc comment); its
        // SOURCE-REPORTED `historyReportedError` is the only signal it
        // carries, so it is counted fail-safe (unclassified, like an empty
        // live failureKind) rather than silently never showing as failed.
        let failed = run.filter {
            ($0.toolError && $0.toolName != "AskUserQuestion" && !$0.isNeutralToolFailure)
                || ($0.role == "history_activity" && $0.historyReportedError)
        }.count
        // "steps", not "tool calls" (owner rename). Thinking never rides in
        // a block (it displays as its own visible row). A live run's
        // members are each one step (run.count); a paged-history run can
        // hold a tool_output alongside its tool_call (see `isToolRunStep`'s
        // doc comment), so the step count filters those out rather than
        // trusting run.count directly.
        let stepCount = run.filter(isToolRunStep).count
        var label = "\u{2699} \(stepCount) step\(stepCount == 1 ? "" : "s")"
        let parts = order.prefix(4).map { name -> String in
            let n = counts[name] ?? 0
            return n > 1 ? "\(name) \u{00D7}\(n)" : name
        }
        if style.colour != .off {
            let pal = style.palette
            let sep = "  \u{00B7}  "
            if style.colour.atLeast(.balanced) {
                // ◇ Read 4 files · ✎ Edited 2 · ❯ Ran 3 commands · ✕ 1 failed
                let segs = StepSummary.segments(toolNames: run.filter(isToolRunStep).map(\.toolName), failed: failed)
                var runs: [(String, NSColor)] = []
                for (i, seg) in segs.enumerated() {
                    if i > 0 { runs.append((sep, pal.color(.meta))) }
                    let isFail = seg.token == .bad
                    if let g = seg.glyph { runs.append((g + " ", seg.token.map { pal.color($0) } ?? pal.color(.meta))) }
                    runs.append((seg.text, isFail ? pal.color(.bad) : pal.color(.meta)))
                }
                if runs.isEmpty { runs = [(label, pal.color(.meta))] }
                return colouredToolRunLine(runs, arrow: "\u{25BE}", head: head, palette: pal)
            }
            // Calm: today's wording, but only the failed part is red.
            var runs: [(String, NSColor)] = []
            var base = label
            if !parts.isEmpty { base += sep + parts.joined(separator: ", ") }
            runs.append((base, pal.color(.meta)))
            if failed > 0 { runs.append((sep + "\(failed) failed", pal.color(.bad))) }
            return colouredToolRunLine(runs, arrow: "\u{25BE}", head: head, palette: pal)
        }
        if !parts.isEmpty { label += "  \u{00B7}  " + parts.joined(separator: ", ") }
        if failed > 0 { label += "  \u{00B7}  \(failed) failed" }
        return toolRunLine(label, arrow: "\u{25BE}", head: head, failed: failed > 0)
    }

    private static func toolRunHeader(_ head: UUID, style: Style) -> NSAttributedString {
        toolRunLine("\u{2699} steps", arrow: "\u{25B4}", head: head, failed: false)
    }

    /// Consecutive `history_activity`/`thinking` records fold to ONE quiet
    /// line -- originally only the EMPTY ones (Codex stores the reasoning
    /// body as `encrypted_content` only -- see `ChatHistoryRows.
    /// isEmptyThinking`; owner report 2026-10-29: a resumed Codex session
    /// repeated "This source record contains no display text." once per
    /// reasoning step, burying the real messages between dozens of them).
    ///
    /// GENERALIZED (owner report 2026-10-30/31): once paged tool_call/
    /// tool_output runs started condensing (this file's `toolRunHeads`),
    /// the owner's NEXT report named the remaining noise: a resumed Codex
    /// session with READABLE thinking summaries (a real "**Checking source
    /// documentation**" string, not encrypted-only) still printed one
    /// "Thinking (partial history)" row per record, six in a row in the
    /// reported case, each with its literal unstripped `**` markers visible
    /// -- condensing had covered tool noise and EMPTY reasoning, but not a
    /// run of READABLE reasoning. A run of thinking records -- empty or
    /// readable, in any mix -- now folds together into the same compact
    /// "N reasoning steps" treatment.
    ///
    /// The FOLD-ELIGIBILITY rule differs by content, preserving two
    /// deliberate, already-shipped design decisions: (1) unlike
    /// `toolRunHeads`, a run of just ONE EMPTY-thinking record still folds
    /// (`thinkingRunFoldThreshold` does not apply to it) -- it has nothing
    /// more to show even unfolded, so there is no "fold one row into one
    /// row" cost to avoid; (2) a single READABLE thinking record does NOT
    /// fold alone -- it has real content, and the owner's 2026-09-13
    /// decision ("i want to see the thinking messages displayed... separated
    /// from the other steps") already established that thinking shows its
    /// own visible row by default. A run containing a readable record folds
    /// only once it reaches `thinkingRunFoldThreshold` (2+), mirroring
    /// `toolRunHeads`' own "fold one row into one row buys nothing" bar.
    /// A MIXED run (any empty + any readable) folds as one
    /// group the moment either sub-rule is satisfied -- they are adjacent
    /// noise regardless of which kind dominates.
    ///
    /// Unlike tool runs, this fold is still never gated by the
    /// `foldSteps`/`historyUnfoldToolRuns` preference: an all-empty run has
    /// no content to trade away for compactness, and a readable run's own
    /// expand affordance (see `thinkingRunSummary`) already gives that
    /// choice back per-run.
    static let thinkingRunFoldThreshold = 2

    static func thinkingRunHeads(_ messages: [CommandemChat.ChatMessage],
                                 boundary: Int = -1) -> [Int: UUID] {
        var out: [Int: UUID] = [:]
        // The same source-part boundary used by tools must constrain reasoning
        // aliases too; otherwise their overlapping intervals reconnect parts.
        let savedPartEnds = Dictionary(uniqueKeysWithValues: savedActivityGroupParts(messages, boundary: boundary)
            .flatMap { part in part.map { ($0, part.upperBound) } })
        var i = 0
        while i < messages.count {
            guard ChatHistoryRows.isHistoricalThinking(messages[i]) else { i += 1; continue }
            // Paged Codex records interleave reasoning with calls/results.
            // Those tool records have their own fold; they must not split
            // an otherwise continuous reasoning group into singleton rows.
            // Real messages, images and the New marker still end the group.
            var members = [i]
            var j = i + 1
            while j < messages.count, j != boundary, j < (savedPartEnds[i] ?? messages.count) {
                if ChatHistoryRows.isHistoricalThinking(messages[j]) {
                    members.append(j)
                } else if !isToolRunMember(messages[j]) || !messages[j].toolImages.isEmpty {
                    break
                }
                j += 1
            }
            let anyEmpty = members.contains { ChatHistoryRows.isEmptyThinking(messages[$0]) }
            guard anyEmpty || reasoningStepCount(members.map { messages[$0] }) >= thinkingRunFoldThreshold else { i = j; continue }
            let head = messages[i].id
            for k in members { out[k] = head }
            i = j
        }
        return out
    }

    /// An all-empty run has nothing behind the line to reveal (no link, no
    /// expand, unchanged from the original design). A run holding at least
    /// one READABLE record gets a real expand affordance, matching a folded
    /// tool run -- `thinkingRunHeader` is its fold-back counterpart.
    static func reasoningStepCount(_ run: [CommandemChat.ChatMessage]) -> Int {
        run.reduce(0) { total, message in
            let (sum, overflow) = total.addingReportingOverflow(max(1, message.stepCount))
            return overflow ? Int.max : sum
        }
    }

    /// Design review 2026-11-11 (macOS #2): consecutive LIVE Thinking rows
    /// printed one "Thinking" header each, stacking as noise between the
    /// messages the user reads. Two or more adjacent live (non-historical)
    /// thinking rows now share one expandable "N thinking steps" line, the
    /// same disclosure idiom as the "N steps" tool group; expansion rides the
    /// existing expandedRuns set keyed by the run's head. Saved-history
    /// reasoning keeps its own fold (`thinkingRunHeads`); a lone row is
    /// unchanged. Rows are strictly adjacent: a tool or message between them
    /// ends the group.
    static func liveThinkingRunHeads(_ messages: [CommandemChat.ChatMessage],
                                     boundary: Int = -1,
                                     includeRestored: Bool = HarnessLookSwitch.think != .today) -> [Int: UUID] {
        // The Timeline draws a lone step too (one look while a run grows from one step to many); the legacy
        // look keeps its rule that only 2+ adjacent rows group.
        let minimum = includeRestored ? 1 : 2
        // Harness variants also group RESTORED thinking rows (role "thinking", historical), which
        // today stack one header each (the owner capture).
        func isLive(_ m: CommandemChat.ChatMessage) -> Bool {
            m.role == "thinking" && (!m.historical || includeRestored)
        }
        var out: [Int: UUID] = [:]
        var i = 0
        while i < messages.count {
            guard isLive(messages[i]) else { i += 1; continue }
            var j = i + 1
            while j < messages.count, j != boundary, isLive(messages[j]) { j += 1 }
            if j - i >= minimum { for k in i..<j { out[k] = messages[i].id } }
            i = j
        }
        return out
    }

    private static func liveThinkingSummary(count: Int, head: UUID) -> NSAttributedString {
        toolRunLine("\u{2733} \(count) thinking steps", arrow: "\u{25BE}", head: head, failed: false)
    }

    private static func liveThinkingHeader(_ head: UUID) -> NSAttributedString {
        toolRunLine("\u{2733} thinking", arrow: "\u{25B4}", head: head, failed: false)
    }

    private static func thinkingRunSummary(_ run: [CommandemChat.ChatMessage],
                                           head: UUID, allEmpty: Bool) -> NSAttributedString {
        let n = reasoningStepCount(run)
        let base = "\u{1F4AD} \(n) reasoning step\(n == 1 ? "" : "s")"
        if !allEmpty, savedReasoningNeedsDetails(run) {
            let text = NSMutableAttributedString(attributedString: toolRunLine(base + (HarnessLookSwitch.think == .today ? " · View saved activity" : " · Show steps"), arrow: HarnessLookSwitch.think == .today ? "›" : "\u{25BE}", head: head, failed: false))
            text.addAttribute(.link, value: linkURL(action: "toolrun", message: head), range: NSRange(location: 0, length: text.length - 1))
            return text
        }
        guard !allEmpty else {
            return NSAttributedString(string: base + "\n", attributes: [
                .toolTip: ChatHistoryRows.reasoningUnavailableNote,
                .font: NSFont.monospacedSystemFont(ofSize: 10, weight: .regular),
                .foregroundColor: NSColor.tertiaryLabelColor,
                .paragraphStyle: para(before: 8, spacing: 2),
            ])
        }
        return toolRunLine(base, arrow: "\u{25BE}", head: head, failed: false)
    }

    private static func thinkingRunHeader(_ head: UUID) -> NSAttributedString {
        toolRunLine("\u{1F4AD} reasoning", arrow: "\u{25B4}", head: head, failed: false)
    }

    /// Issued while the renderer emits blocks. Equal character ranges do not
    /// create membership: only an actual fold branch may name another source
    /// as a representative. The installed native receipt seals this mapping
    /// together with the exact render inputs and body.
    final class SourceProjection {
        let allSourceIDs: [UUID]
        let orderedPaintedRepresentativeIDs: [UUID]
        let aliasMembershipBySource: [UUID: UUID]
        fileprivate let ranges: [UUID: NSRange]
        fileprivate let renderedString: String
        fileprivate let renderedLength: Int
        fileprivate let binding: SourceRenderBinding

        fileprivate init(messages: [CommandemChat.ChatMessage], representatives: [UUID],
                         membership: [UUID: UUID], ranges: [UUID: NSRange], body: NSAttributedString,
                         binding: SourceRenderBinding) {
            allSourceIDs = messages.map(\.id)
            orderedPaintedRepresentativeIDs = representatives
            aliasMembershipBySource = membership
            self.ranges = ranges
            renderedString = body.string
            renderedLength = body.length
            self.binding = binding
        }

        var isBoundedReadingDocument: Bool {
            binding.messages.count <= HistoryReadingWindow.maximumPaintedSourceRows
                && SavedHistoryReadingUnits.make(binding.messages.map { .init(id: $0.id, cost: 0, activity: SavedHistoryReadingUnits.activity($0)) }).count <= HistoryReadingWindow.maximumPaintedRows
                && renderedLength <= HistoryReadingWindow.maximumPaintedCost
                && orderedPaintedRepresentativeIDs.count <= HistoryReadingWindow.maximumPaintedRows * 2
        }

        func representativeID(forSource id: UUID) -> UUID? { aliasMembershipBySource[id] }

        func canonicalRanges(matching actual: [UUID: NSRange]) -> [UUID: NSRange]? {
            guard actual == ranges, Set(allSourceIDs).count == allSourceIDs.count,
                  Set(ranges.keys) == Set(allSourceIDs),
                  Set(aliasMembershipBySource.keys) == Set(allSourceIDs),
                  Set(orderedPaintedRepresentativeIDs).count == orderedPaintedRepresentativeIDs.count,
                  Set(aliasMembershipBySource.values) == Set(orderedPaintedRepresentativeIDs) else { return nil }
            var result: [UUID: NSRange] = [:]
            var end = 0
            for id in orderedPaintedRepresentativeIDs {
                guard aliasMembershipBySource[id] == id, let range = ranges[id],
                      range.location >= end, range.length > 0,
                      range.location <= renderedLength, range.length <= renderedLength - range.location else { return nil }
                result[id] = range
                end = range.location + range.length
            }
            for id in allSourceIDs {
                guard let representative = aliasMembershipBySource[id],
                      ranges[id] == result[representative] else { return nil }
            }
            return result
        }

        @MainActor fileprivate func matches(_ inputs: HistoryRenderInputs) -> Bool {
            binding.messages == inputs.messages && binding.style == inputs.style && binding.marker == inputs.marker
                && binding.canRetry == inputs.canRetry && binding.canRewind == inputs.canRewind
                && binding.expanded == inputs.expanded && binding.expandedTools == inputs.expandedTools
                && binding.expandedRuns == inputs.expandedRuns && binding.copyState == inputs.copyState
                && binding.optionState == inputs.optionState
        }
    }

    fileprivate struct SourceRenderBinding {
        let messages: [CommandemChat.ChatMessage]
        let style: Style
        let marker: Date?
        let canRetry: Bool
        let canRewind: Bool
        let expanded: Set<UUID>
        let expandedTools: Set<UUID>
        let expandedRuns: Set<UUID>
        let copyState: String
        let optionState: String
    }

    struct BuiltDocument {
        let text: NSAttributedString
        let ranges: [UUID: NSRange]
        let sourceProjection: SourceProjection
        fileprivate init(text: NSAttributedString, ranges: [UUID: NSRange], sourceProjection: SourceProjection) {
            self.text = text; self.ranges = ranges; self.sourceProjection = sourceProjection
        }
    }

    /// Expansion keys are source identities. A page prepend can give a run a
    /// new head while its old expanded head remains a member of that same run.
    /// Only actual members participate; pass-through narration never expands
    /// an unrelated tool group merely because it lies between its tools.
    private static func runMembers(_ messages: [CommandemChat.ChatMessage],
                                   boundary: Int, foldSteps: Bool) -> [UUID: Set<UUID>] {
        let tools = foldSteps ? toolRunHeads(messages, boundary: boundary) : [:]
        let thinking = thinkingRunHeads(messages, boundary: boundary)
        let liveThinking = liveThinkingRunHeads(messages, boundary: boundary)
        var groups: [UUID: Set<UUID>] = [:]
        for (index, message) in messages.enumerated() {
            if let head = liveThinking[index] { groups[head, default: []].insert(message.id) }
            if let head = thinking[index] { groups[head, default: []].insert(message.id) }
            if let head = tools[index], isToolRunMember(message) {
                groups[head, default: []].insert(message.id)
            }
        }
        return groups
    }

    static func togglingRunExpansion(_ id: UUID, messages: [CommandemChat.ChatMessage],
                                     newMarker: Date?, expandedRuns: Set<UUID>) -> Set<UUID> {
        let boundary = ChatTranscriptView.firstNewBoundary(messages, marker: newMarker) ?? -1
        let members = runMembers(messages, boundary: boundary, foldSteps: true)[id] ?? [id]
        var result = expandedRuns
        if members.isDisjoint(with: result) { result.insert(id) }
        else { result.subtract(members) }
        return result
    }

    /// For each CLOSED turn (user ... next user), the index of its last
    /// assistant message mapped to the turn's step count. A turn still open at
    /// the end of the slice is never labelled (no "turn finished" signal
    /// exists here), so a live answer is not tagged early. Empty when the turn
    /// ran no tools: "answer" then adds nothing.
    static func finalAnswerSteps(_ messages: [CommandemChat.ChatMessage]) -> [Int: Int] {
        var out: [Int: Int] = [:]
        var lastAssistant: Int?
        var steps = 0
        var inTurn = false
        for (i, m) in messages.enumerated() {
            if m.role == "user" {
                if inTurn, let a = lastAssistant, steps > 0 { out[a] = steps }
                inTurn = true; lastAssistant = nil; steps = 0
            } else if m.role == "assistant" {
                lastAssistant = i
            } else if m.role == "tool" || (m.role == "history_activity" && m.historyActivityKind == "tool_call") {
                steps += 1
            }
        }
        return out
    }

    /// Insert " · answer · N steps" before the header's line break. A no-op
    /// when the fragment has no header line (a grouped or sender-less turn).
    static func withAnswerSuffix(_ fragment: NSAttributedString, steps: Int, style: Style) -> NSAttributedString {
        guard style.colour != .off, steps > 0, fragment.length > 0 else { return fragment }
        let ns = fragment.string as NSString
        let nl = ns.range(of: "\n")
        guard nl.location != NSNotFound, nl.location > 0 else { return fragment }
        // Only a header line: it starts with the sender dot.
        guard ns.substring(to: 1) == "\u{25CF}" else { return fragment }
        let out = NSMutableAttributedString(attributedString: fragment)
        var attrs = fragment.attributes(at: nl.location - 1, effectiveRange: nil)
        attrs[.font] = NSFont.systemFont(ofSize: max(style.bodySize - 3, 9))
        attrs[.foregroundColor] = style.palette.color(.meta)
        out.insert(NSAttributedString(string: "  \u{00B7} answer \u{00B7} \(steps) step\(steps == 1 ? "" : "s")",
                                      attributes: attrs), at: nl.location)
        return out
    }

    static func buildWithRanges(_ messages: [CommandemChat.ChatMessage], style: Style,
                                newMarker: Date?, policy: ActionPolicy? = nil)
        -> BuiltDocument {
        let sourceBinding = SourceRenderBinding(messages: messages, style: style, marker: newMarker,
            canRetry: policy?.canRetry ?? false, canRewind: policy?.canRewind ?? true,
            expanded: policy?.expanded ?? [], expandedTools: policy?.expandedTools ?? [],
            expandedRuns: policy?.expandedRuns ?? [], copyState: copyKeyComponent(), optionState: optionKeyComponent())
        var representatives: [UUID] = []
        var sourceMembership: [UUID: UUID] = [:]
        // Payloads are keyed by content hash and accumulate (see copyPayloads):
        // a build must NOT reset the store, or a second pane's rebuild would
        // invalidate this pane's on-screen copy ids -- the bug this fixes.
        var ranges: [UUID: NSRange] = [:]
        let out = NSMutableAttributedString()
        let boundary = ChatTranscriptView.firstNewBoundary(messages, marker: newMarker)
        let answerSteps = style.colour.atLeast(.balanced) ? finalAnswerSteps(messages) : [:]
        // Runs of consecutive tool rows COLLAPSE to one summary line (owner,
        // 2026-09-13: "the bash commands in message histories can be kinda
        // excessive... condense blocks of them into a collapsed message").
        // headOf[i] names the run's first message when the run is long enough
        // to fold; the head's id keys the expand state (ActionPolicy's
        // expandedRuns -- its own set, so the head row's result arrowhead
        // keeps its own meaning when the run is open).
        let headOf = style.foldSteps ? toolRunHeads(messages, boundary: boundary ?? -1) : [:]
        // Thinking runs fold unconditionally for the empty case, at 2+ for
        // the readable case (see `thinkingRunHeads`' doc comment) -- never
        // gated by style.foldSteps, and disjoint from headOf by construction
        // (that keys on role == "tool"/tool_call/tool_output; this keys on
        // historyActivityKind == "thinking").
        let thinkingHeadOf = thinkingRunHeads(messages, boundary: boundary ?? -1)
        let expandedKeys = policy?.expandedRuns ?? []
        let expandAll = HarnessLookSwitch.expandAllRuns
        let expandedRunHeads = Set(runMembers(messages, boundary: boundary ?? -1, foldSteps: style.foldSteps)
            .compactMap { head, members in (expandAll || !members.isDisjoint(with: expandedKeys)) ? head : nil })
        // Membership is noncontiguous when tool records intervene. Collect
        // only reasoning members, in source order, once for this build.
        var thinkingRuns: [UUID: [CommandemChat.ChatMessage]] = [:]
        for (i, message) in messages.enumerated() {
            if let head = thinkingHeadOf[i] { thinkingRuns[head, default: []].append(message) }
        }
        let liveThinkHeadOf = liveThinkingRunHeads(messages, boundary: boundary ?? -1)
        var liveThinkRuns: [UUID: [CommandemChat.ChatMessage]] = [:]
        for (i, message) in messages.enumerated() {
            if let head = liveThinkHeadOf[i] { liveThinkRuns[head, default: []].append(message) }
        }
        let savedDetailReasoning = Set(thinkingRuns.compactMap { head, run in savedReasoningNeedsDetails(run) ? head : nil })
        // Populated the moment each run's HEAD is visited (always before any
        // of its later members, since iteration is sequential); a non-head
        // member looks its run's verdict up here rather than re-scanning.
        var thinkingRunAllEmpty: [UUID: Bool] = [:]
        for (i, m) in messages.enumerated() {
            // Fold heads may finish this iteration early. Emit the boundary
            // first so a collapsed group cannot swallow the New divider.
            if i == boundary {
                out.append(NSAttributedString(string: "\u{2500}\u{2500} New \u{2500}\u{2500}\n", attributes: [
                    .font: NSFont.systemFont(ofSize: 10, weight: .semibold),
                    .foregroundColor: NSColor.controlAccentColor,
                    .paragraphStyle: para(before: 10, spacing: 6),
                ]))
            }
            if let head = liveThinkHeadOf[i], style.thinkLook != .today {
                if m.id == head {
                    let run = liveThinkRuns[head] ?? [m]
                    let start = out.length
                    out.append(thinkRunFragment(run, head: head, open: expandedRunHeads.contains(head),
                                                expanded: policy?.expanded ?? [], style: style))
                    representatives.append(head)
                    for r in run {
                        ranges[r.id] = NSRange(location: start, length: out.length - start)
                        sourceMembership[r.id] = head
                    }
                }
                continue
            }
            if let head = thinkingHeadOf[i], style.thinkLook != .today, expandedRunHeads.contains(head),
               savedDetailReasoning.contains(head) {
                if m.id == head {
                    let run = thinkingRuns[head] ?? [m]
                    let start = out.length
                    out.append(savedInlineFragment(run, head: head, tools: false, style: style))
                    representatives.append(head)
                    for r in run {
                        ranges[r.id] = NSRange(location: start, length: out.length - start)
                        sourceMembership[r.id] = head
                    }
                }
                continue
            }
            if let head = liveThinkHeadOf[i] {
                let open = expandedRunHeads.contains(head)
                if m.id == head {
                    if !open {
                        let run = liveThinkRuns[head] ?? [m]
                        let start = out.length
                        out.append(liveThinkingSummary(count: run.count, head: head))
                        representatives.append(head)
                        for r in run {
                            ranges[r.id] = NSRange(location: start, length: out.length - start)
                            sourceMembership[r.id] = head
                        }
                        continue
                    }
                    out.append(liveThinkingHeader(head))
                } else if !open {
                    continue // non-head member of a collapsed live thinking group
                }
            }
            if let head = thinkingHeadOf[i] {
                let expanded = expandedRunHeads.contains(head) && !savedDetailReasoning.contains(head)
                if m.id == head {
                    let run = thinkingRuns[head] ?? [m]
                    let allEmpty = run.allSatisfy { ChatHistoryRows.isEmptyThinking($0) }
                    thinkingRunAllEmpty[head] = allEmpty
                    if allEmpty || !expanded {
                        let start = out.length
                        out.append(thinkingRunSummary(run, head: head, allEmpty: allEmpty))
                        representatives.append(head)
                        for r in run {
                            ranges[r.id] = NSRange(location: start, length: out.length - start)
                            sourceMembership[r.id] = head
                        }
                        continue // collapsed, or nothing more to show even open
                    }
                    // Expanded + has real content: a fold-back header above
                    // the rows, then fall through so the head's OWN row
                    // still renders below (mirrors toolRunHeader's pattern).
                    out.append(thinkingRunHeader(head))
                } else {
                    let allEmpty = thinkingRunAllEmpty[head] ?? true
                    if allEmpty || !expanded {
                        continue // non-head member of a collapsed (or all-empty) run: nothing of its own
                    }
                    // Expanded readable-run non-head member: falls through below.
                }
            }
            // `headOf[i]` is also set on a PASS-THROUGH row (thinking, or a
            // short sandwiched narration -- see toolRunHeads) that sits
            // inside an otherwise-folded run: `isToolRunMember` excludes
            // those here, so they fall through to ordinary rendering below,
            // exactly as if they were never part of a run at all. Only an
            // actual tool/history-activity-tool_call/tool_output row is ever
            // hidden or counted.
            if let head = headOf[i], isToolRunMember(m) {
                if style.thinkLook != .today, isSavedToolGroupMember(m), expandedRunHeads.contains(head) {
                    if m.id == head {
                        var run: [CommandemChat.ChatMessage] = []
                        var k = i
                        while k < messages.count, headOf[k] == head {
                            if isToolRunMember(messages[k]) { run.append(messages[k]) }
                            k += 1
                        }
                        let start = out.length
                        out.append(savedInlineFragment(run, head: head, tools: true, style: style))
                        representatives.append(head)
                        for r in run {
                            ranges[r.id] = NSRange(location: start, length: out.length - start)
                            sourceMembership[r.id] = head
                        }
                    }
                    continue
                }
                if isSavedToolGroupMember(m) || !expandedRunHeads.contains(head) {
                    if m.id == head {
                        var run: [CommandemChat.ChatMessage] = []
                        var k = i
                        while k < messages.count, headOf[k] == head {
                            if isToolRunMember(messages[k]) { run.append(messages[k]) }
                            k += 1
                        }
                        let start = out.length
                        out.append(toolRunSummary(run, head: head, style: style))
                        representatives.append(head)
                        for r in run {
                            ranges[r.id] = NSRange(location: start, length: out.length - start)
                            sourceMembership[r.id] = head
                        }
                    }
                    continue // non-head TOOL rows of a folded run render nothing
                }
                if m.id == head {
                    // Expanded: a fold-back line above the rows.
                    out.append(toolRunHeader(head, style: style))
                }
            }
            let start = out.length
            // Consecutive turns from the same speaker, close in time, form ONE
            // block with ONE header -- what every chat client does, and what
            // the per-message header was failing to do.
            let grouped = i > 0 && i != boundary
                && continuesPrevious(messages[i - 1], m)
            let rule = Self.exchangeRule(messages, at: i, style: style)
            out.append(messageFragment(m, style: style, grouped: grouped, rule: rule,
                                       answerSteps: answerSteps[i], policy: policy))
            ranges[m.id] = NSRange(location: start, length: out.length - start)
            representatives.append(m.id)
            sourceMembership[m.id] = m.id
            if m.historical, i + 1 < messages.count, !messages[i + 1].historical {
                out.append(chrome("\u{21A9} resumed session - earlier messages above\n", style: style))
            }
        }
        let projection = SourceProjection(messages: messages, representatives: representatives,
            membership: sourceMembership, ranges: ranges, body: out, binding: sourceBinding)
        return BuiltDocument(text: out, ranges: ranges, sourceProjection: projection)
    }

    /// What the document appends for ONE ordinary message: its fragment (header, bubble, body), the
    /// final-answer header suffix, and the opt-in action line. The build loop above and the live tail's
    /// rows (TranscriptFragmentHost) both call this, so a message is drawn by the same code before and
    /// after it ages out of the tail. `grouped` and `rule` are the caller's, computed from the neighbours.
    static func messageFragment(_ m: CommandemChat.ChatMessage, style: Style, grouped: Bool, rule: Bool,
                                answerSteps: Int?, policy: ActionPolicy?) -> NSAttributedString {
        // An EXPANDED message bypasses the fragment cache on purpose: the
        // cache is keyed by content and style, expansion is neither, and
        // an expansion is a rare user-initiated act. Keeping it out of the
        // key keeps the common path's cache hit rate at 100%.
        let expandedBody = (policy?.expanded.contains(m.id) ?? false)
            || (HarnessLookSwitch.expandAllNotes && OperatorNoteCard.card(for: m) != nil)
        let expandedTool = policy?.expandedTools.contains(m.id) ?? false
        let body: NSAttributedString
        if expandedBody || expandedTool {
            body = buildFragment(m, style: style, expandedBody: expandedBody, expandedTool: expandedTool,
                                 grouped: grouped, rule: rule)
        } else if let steps = answerSteps, !grouped {
            // The FINAL answer of a closed turn: one header suffix,
            // "· answer · 9 steps". The body never changes.
            body = withAnswerSuffix(fragment(m, style: style, grouped: grouped, rule: rule), steps: steps, style: style)
        } else {
            body = fragment(m, style: style, grouped: grouped, rule: rule)
        }
        // The hover bar carries the message actions now; the inline row is the opt-in fallback
        // (Settings > Chat). The open link and expand arrow of a tool row are inline on the row itself.
        guard let policy, style.inlineActions, m.role == "user" || m.role == "assistant" else { return body }
        let out = NSMutableAttributedString(attributedString: body)
        out.append(actionLine(m, style: style, policy: policy))
        return out
    }

    struct HistoryRenderInputs: Equatable {
        let messages: [CommandemChat.ChatMessage]
        let style: Style
        let marker: Date?
        let canRetry: Bool
        let canRewind: Bool
        let expanded: Set<UUID>
        let expandedTools: Set<UUID>
        let expandedRuns: Set<UUID>
        let copyState: String
        let optionState: String

        @MainActor init(messages: [CommandemChat.ChatMessage], style: Style,
                        marker: Date?, policy: ActionPolicy) {
            self.messages = messages; self.style = style; self.marker = marker
            canRetry = policy.canRetry; canRewind = policy.canRewind
            expanded = policy.expanded; expandedTools = policy.expandedTools
            expandedRuns = policy.expandedRuns
            copyState = TranscriptDoc.copyKeyComponent()
            optionState = TranscriptDoc.optionKeyComponent()
        }

        @MainActor var fitsNativeReadingBudget: Bool {
            let entries = SavedHistoryReadingUnits.entries(messages)
            if !style.foldSteps {
                guard messages.count <= HistoryReadingWindow.maximumPaintedRows else { return false }
                var cost = 0
                for entry in entries {
                    guard entry.cost >= 0, entry.cost <= HistoryReadingWindow.maximumPaintedCost - cost else { return false }
                    cost += entry.cost
                }
            }
            guard SavedHistoryReadingUnits.bounded(entries) else { return false }
            // Compact saved runs ignore retained inline expansion keys; their
            // actual closed output is independently bounded on the ALREADY
            // BUILT projection below. Never build attributed output here.
            return true
        }

    }

    /// One stable key for the whole settled slice; the representable rebuilds
    /// the storage only when this changes (a new settled message, a tool
    /// result landing, a pref change) -- never per token.
    static func docKey(_ messages: [CommandemChat.ChatMessage], style: Style,
                       newMarker: Date?) -> Int {
        var h = Hasher()
        h.combine(messages.count)
        for m in messages {
            h.combine(m.id)
            h.combine(m.sourceID); h.combine(m.recordRevision)
            h.combine(m.messageBodyTruncated); h.combine(m.historyPartial)
            h.combine(m.historyActivityKind); h.combine(m.historyReportedError)
            h.combine(m.stepCount); h.combine(m.earlierSteps)
            h.combine(m.text.count)
            h.combine(m.toolResult?.count ?? -1)
            h.combine(m.toolProgress)
            h.combine(m.toolImages)
            h.combine(m.queued); h.combine(m.steering)
            h.combine(m.sidecarAnswer?.count ?? -1)
            h.combine(m.privacyLabel?.cacheToken)
        }
        h.combine(style)
        h.combine(paletteCacheKey(messages, style: style))
        h.combine(newMarker)
        return h.finalize()
    }
}

extension TranscriptDoc.Style {
    /// The chat's style from the pane's values: ONE construction for the settled document and the live
    /// tail's document-built blocks (TranscriptFragmentHost), so the two cannot resolve different looks.
    static func chat(fontSizeName: String, designName: String, bubbleName: String, agentName: String,
                     look: TranscriptLookPrefs.Values, dark: Bool, accentName: String,
                     foldSteps: Bool = true,
                     longUserStyle: LongUserBubbleStyle = .current,
                     providerSeeds: ProviderSeedContext = .production) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: ChatAppearancePrefs.size(fontSizeName),
              designName: designName,
              bubbleName: bubbleName,
              showSender: ChatAppearancePrefs.showSender,
              showStamp: ChatAppearancePrefs.showTimestamp,
              showInfoDot: true,
              bubbleRadius: ChatAppearancePrefs.bubbleRadius,
              agentName: agentName,
              foldSteps: foldSteps,
              longUserStyle: longUserStyle)
        s.apply(look: look)
        s.dark = dark
        s.accentName = accentName
        s.providerSeeds = providerSeeds
        return s
    }

    /// The same style with the project directory local media may render from.
    func withMediaRoot(_ root: String?, epochMatters: Bool = true) -> TranscriptDoc.Style {
        var s = self
        s.mediaRoot = root
        s.mediaEpoch = root == nil || !epochMatters ? 0 : TranscriptMedia.epoch(forRoot: root)
        return s
    }

    /// The same style with the chat's project directory, so a note's file references can resolve.
    func inProject(_ root: String?) -> TranscriptDoc.Style {
        var s = self
        s.fileRoot = root
        s.fileRefEpoch = root == nil ? 0 : NoteFileRefs.epoch
        return s
    }
}

/// How a LONG user message renders, so a pasted diff/plan doesn't become an
/// ugly saturated-blue WALL (owner 2026-09-05). Short user messages always keep
/// the full gradient pop. Selected via the `commandem.longUserBubbleStyle` pref;
/// the snapshot harness sets it per render to preview the choices.
enum LongUserBubbleStyle: String {
    case pills, block, document
    static var current: Self {
        TestPrefsOverride.defaults.string(forKey: ChatAppearancePrefs.longUserStyleKey)
            .flatMap(Self.init(rawValue:)) ?? .block
    }
}

/// One message's bubble treatment. An NSObject so it can ride as an attribute
/// value; identity comparison is DESIRED -- two adjacent user messages hold
/// distinct instances, so they stay distinct runs and draw as two bubbles.
final class BubbleDecoration: NSObject {
    let fill: NSColor
    let isUser: Bool
    /// Which message this bubble belongs to -- the hover action bar's target.
    /// REQUIRES the fragment cache to key on m.id (it now does): a cached
    /// fragment shared between two identical-text messages would hand the
    /// second message the FIRST one's id, and the bar would copy/edit the
    /// wrong turn -- the same key-collision class as the roadmap editor's
    /// head/tail memo bug.
    let messageID: UUID?
    let foldable: Bool
    /// A LONG user message: drawn with a subtle tint instead of the full
    /// saturated gradient, so a pasted diff/plan doesn't become an ugly blue
    /// wall (owner, 2026-09-05). Short bubbles keep the iMessage pop.
    let long: Bool
    let longUserStyle: LongUserBubbleStyle
    let intrinsicTextWidth: CGFloat?
    /// How this turn is painted (design review 11). `legacy` is the original
    /// drawing, kept byte-for-byte; the rest are the new looks.
    enum Treatment { case legacy, tint, stripe, rule, soft, hairline, accentCard, accentLine }
    let treatment: Treatment
    /// A 3pt sender rail drawn beside the turn (review 14), nil = none.
    let rail: NSColor?
    /// Immutable cached paints; text remains in this single attributed document.
    let providerGradient: ProviderIdentityPalette.DecorationPaint?
    init(fill: NSColor, isUser: Bool, messageID: UUID? = nil, foldable: Bool = false,
         long: Bool = false, longUserStyle: LongUserBubbleStyle = .block,
         intrinsicTextWidth: CGFloat? = nil, treatment: Treatment = .legacy, rail: NSColor? = nil,
         providerGradient: ProviderIdentityPalette.DecorationPaint? = nil) {
        self.treatment = treatment
        self.rail = rail
        self.providerGradient = providerGradient
        self.fill = fill
        self.isUser = isUser
        self.messageID = messageID
        self.foldable = foldable
        self.long = long
        self.longUserStyle = longUserStyle
        self.intrinsicTextWidth = intrinsicTextWidth
    }
}

/// An inner block (code fence, block quote) drawn INSIDE a message bubble.
final class BlockDecoration: NSObject {
    enum Kind {
        case code, quote, option
        /// A call-out band: the one place the owner must look (a question
        /// before choices, an alert quote). Tint at 0.08 and a 3pt bar.
        case callout
        /// The multi-select "Send N selected" trailer, enabled (something is
        /// checked) -- a REAL filled pill, matching the composer's own
        /// primary Send button's visual weight. See `optionChips`'s trailer
        /// and `BubbleLayoutManager.drawBackground`'s `.option` case comment
        /// for why this is a drawn decoration, never `.backgroundColor`.
        case optionSendActive
        /// The same trailer, disabled (nothing checked yet) -- same pill
        /// shape, muted fill, genuinely inert (no `.link`).
        case optionSendDisabled
    }
    let kind: Kind
    /// Container-space x band the card may occupy, as distances from the
    /// container's leading/trailing edges. nil = the card spans the enclosing
    /// line rects (the full text column). A code card inside a USER bubble
    /// sets this so its fill stays within the bubble's text insets instead of
    /// spanning the whole pane (owner screenshot user-bubble-code-overflow).
    let bandLead: CGFloat?
    let bandTrail: CGFloat?
    /// Colour layer: the bar/fill colour for a quote bar or callout; nil keeps
    /// the original neutral drawing.
    let tint: NSColor?
    /// Code card only: the leading bar's colour (nil keeps the system accent), and how strongly `tint`
    /// washes the card (0 = the neutral card).
    let bar: NSColor?
    let wash: CGFloat
    /// Code card's final opaque palette surface, also used by its syntax solver. nil keeps legacy paint.
    let fill: NSColor?
    init(kind: Kind, bandLead: CGFloat? = nil, bandTrail: CGFloat? = nil, tint: NSColor? = nil,
         bar: NSColor? = nil, wash: CGFloat = 0, fill: NSColor? = nil) {
        self.kind = kind
        self.bandLead = bandLead
        self.bandTrail = bandTrail
        self.tint = tint
        self.bar = bar
        self.wash = wash
        self.fill = fill
    }
}

/// A coloured band behind whole lines (table header, zebra rows, diff lines,
/// the exchange hairline) or hugging a short run (the diff file pill). Its OWN
/// attribute key, because the code card and the message bubble already use
/// theirs and an attribute holds one value per range. Drawn in
/// `drawBackground`, never `.backgroundColor` (that fills the whole line
/// fragment, the hazard the option chips already document).
final class BandDecoration: NSObject {
    enum Kind { case line, pill, hairlineTop }
    let kind: Kind
    let color: NSColor
    let alpha: CGFloat
    /// The table header band (explicit, so nothing compares a float alpha).
    let isHeader: Bool
    /// A `.line` band of a table: the table's width, so the header and zebra bands are one strip across
    /// every column instead of ending where that row's text ends. nil = hug the line's text.
    let span: CGFloat?
    let providerGradient: ProviderIdentityPalette.GradientPaint?
    init(kind: Kind, color: NSColor, alpha: CGFloat, isHeader: Bool = false, span: CGFloat? = nil,
         providerGradient: ProviderIdentityPalette.GradientPaint? = nil) {
        self.kind = kind
        self.color = color
        self.alpha = alpha
        self.isHeader = isHeader
        self.span = span
        self.providerGradient = providerGradient
    }
}

/// Draws the chat's chrome -- bubbles, code cards, quote bars, hover and
/// find-flash highlights -- behind ranges tagged with decoration attributes.
///
/// WHY THIS IS THE FANCY PATH, not the compromise: `drawBackground` runs
/// during DRAWING, over the damaged glyph range only, and never during layout.
/// So gradients, rounded cards, tails, borders and accent bars cost PAINT on a
/// viewport-sized region -- while the SwiftUI equivalent needed a composed view
/// per bubble, which is precisely the cost that wedged this app for five weeks.
/// Decoration is free here and expensive there; that inversion is why the
/// AppKit renderer can be both faster AND richer.
///
/// DELIBERATELY NOT DRAWN: shadows. NSShadow under a scroll view re-blurs every
/// bubble on every tick and is the classic AppKit scroll-perf killer -- exactly
/// the trade this campaign exists to refuse. Gradient + hairline border reads
/// as depth at a fraction of the cost.
final class BubbleLayoutManager: NSLayoutManager {
    // Content-free passive native paint instrumentation. Sampling never forces layout.
    var transcriptPaintRole: String?
    var transcriptPaintSourceCount = 0
    var transcriptPaintLayoutAt: Double?
    private(set) var transcriptPaintRevision: UInt64 = 0
    struct TranscriptPaintGlyphReceipt {
        let revision: UInt64
        let at: Double
        let containerSize: NSSize
        let origin: NSPoint
        let rects: [NSRect]
    }
    private(set) var transcriptPaintGlyphReceipt: TranscriptPaintGlyphReceipt?
    #if DEBUG
    /// Exact native geometry-query ranges, not source text; receiving controls inspect the bound.
    private(set) var transcriptPaintGeometryRangesForTesting: [NSRange] = []
    #endif

    override func processEditing(for textStorage: NSTextStorage, edited editMask: NSTextStorageEditActions,
                                 range newCharRange: NSRange, changeInLength delta: Int,
                                 invalidatedRange invalidatedCharRange: NSRange) {
        transcriptPaintRevision &+= 1
        transcriptPaintGlyphReceipt = nil
        super.processEditing(for: textStorage, edited: editMask, range: newCharRange,
                             changeInLength: delta, invalidatedRange: invalidatedCharRange)
    }

    override func drawGlyphs(forGlyphRange glyphsToShow: NSRange, at origin: NSPoint) {
        super.drawGlyphs(forGlyphRange: glyphsToShow, at: origin)
        guard transcriptPaintRole != nil, glyphsToShow.length > 0,
              let graphics = NSGraphicsContext.current?.cgContext else { return }
        #if DEBUG
        transcriptPaintGeometryRangesForTesting.removeAll(keepingCapacity: true)
        #endif
        let clip = graphics.boundingBoxOfClipPath
        var rectangles: [NSRect] = [], lines = 0, glyphBudget = 256
        var containerSize: NSSize?
        // Native draw already laid out these glyphs. Limit passive inspection to64 lines;
        // no text/attributes leave the view and no parser or renderer is invoked here.
        enumerateLineFragments(forGlyphRange: glyphsToShow) { [self] _, _, container, lineGlyphs, stop in
            lines += 1
            if lines > 64 { stop.pointee = true; return }
            let drawn = NSIntersectionRange(lineGlyphs, glyphsToShow)
            // Classify native glyph properties, not source strings. Zero-width spacers,
            // null/control glyphs are not a receipt. Total work is<=256 glyphs per draw.
            let end = min(drawn.location + drawn.length, drawn.location + min(16, glyphBudget))
            guard drawn.location < end else { stop.pointee = true; return }
            for index in drawn.location..<end {
                glyphBudget -= 1
                let properties = propertyForGlyph(at: index)
                guard !properties.contains(.null), !properties.contains(.controlCharacter), glyph(at: index) != 0 else { continue }
                // Inspect one already-drawn glyph, never the whole potentially huge line.
                let boundedGlyph = NSRange(location: index, length: 1)
                #if DEBUG
                transcriptPaintGeometryRangesForTesting.append(boundedGlyph)
                #endif
                let rect = boundingRect(forGlyphRange: boundedGlyph, in: container).offsetBy(dx: origin.x, dy: origin.y)
                let painted = rect.intersection(clip)
                guard !painted.isNull, !painted.isEmpty else { continue }
                rectangles.append(painted)
                containerSize = container.size
                break
            }
        }
        guard let size = containerSize, !rectangles.isEmpty else { return }
        transcriptPaintGlyphReceipt = .init(revision: transcriptPaintRevision,
            at: ProcessInfo.processInfo.systemUptime, containerSize: size, origin: origin, rects: rectangles)
    }

    /// Character range of the message under the cursor. Kept for the hover
    /// BAR's anchoring; it no longer paints anything -- the fill/stroke that
    /// used to appear on hover was an affordance that led nowhere (the menu
    /// it was meant to anchor had not been built), and the owner called it
    /// out as weird. The bar is the affordance now.
    var hoveredRange: NSRange?
    /// One radius for every bubble, from the ChatAppearancePrefs slider.
    var bubbleRadius: CGFloat = 14
    /// Vertical bubble expansion (the message-container padding); scaled by the
    /// U2 transcript density. 5 is the pre-U2 value.
    var bubbleVerticalPad: CGFloat = 5
    /// Character range to flash after a find/jump lands.
    var flashRange: NSRange?
    /// The message a Needs you item points at (YourSteps.swift). Paint-only: an
    /// accent bar and a small "Needs you" label, drawn here during drawBackground
    /// so the transcript stays one document and the text storage is never touched.
    var needsYouRange: NSRange?
    /// The clickable "Not for me" segment of the Needs you pill, in text-view
    /// coordinates, set while drawing (nil when no pill is painted). Read by
    /// HoverTextView.mouseDown; paint-only state, never part of the document.
    var needsYouActionRect: NSRect?
    /// Draw origin captured in drawBackground, so fillBackgroundRectArray can
    /// compare the rects AppKit hands it against layout-space geometry.
    private var lastDrawOrigin: NSPoint = .zero

    #if DEBUG
    /// Passive native-draw receipt. No graphics context or source text escapes;
    /// only an owned receiving test installs this per-instance observer.
    struct BackgroundPaintReceipt {
        let characters: NSRange
        let origin: NSPoint
        let bubble: NSRect
        let clip: CGRect
        let transform: CGAffineTransform
    }
    var backgroundPaintObserverForTesting: ((BackgroundPaintReceipt) -> Void)?
    #endif

    /// How wide a table band draws: the table's width plus the band's 6pt outset each side, never narrower
    /// than the row's own text, never past the container. Pure, for tests.
    static func bandWidth(text: CGFloat, span: CGFloat, room: CGFloat) -> CGFloat {
        Swift.max(0, Swift.min(Swift.max(text, span + 12), room))
    }

    /// Clamp an AppKit background fill to the glyphs it belongs to.
    ///
    /// THE BUG (owner screenshot 2026-09-08: "highlighting that goes beyond
    /// message bubble edges"). `.backgroundColor` is filled PER LINE FRAGMENT,
    /// and a run that WRAPS is filled out to the fragment's edges -- to the
    /// trailing edge on the line it leaves, from the leading edge on the line it
    /// continues onto. A fragment spans the whole text container, but a bubble
    /// is drawn around the text's USED width, so on a right-aligned user bubble
    /// the fill ran left past the bubble border into empty margin.
    ///
    /// This is the third appearance of one hazard. The `.option` chip shipped as
    /// ragged full-width bars TWICE for the same reason and was fixed by drawing
    /// it here instead of using `.backgroundColor`; the code-fence copy chip
    /// smeared its fill across a line for it too. Inline code cannot take the
    /// same escape -- it is a text run, not a block -- so the fill is clamped
    /// instead: intersect with the line's used rect, which hugs the glyphs.
    ///
    /// Pure + static so the geometry is testable without a text system.
    static func clampFill(_ fill: NSRect, toLineUsed used: NSRect) -> NSRect {
        let r = fill.intersection(used)
        // An empty intersection means the fill sat entirely outside the glyphs
        // (pure fragment padding) -- drop it rather than drawing a stray band.
        return r.isNull ? .zero : r
    }

    /// Fill background runs clamped to their line's used rect.
    override func fillBackgroundRectArray(_ rectArray: UnsafePointer<NSRect>, count rectCount: Int,
                                          forCharacterRange charRange: NSRange, color: NSColor) {
        guard rectCount > 0 else { return }
        // A text-table cell fill is a block background, not a glyph run: clamping it to the words left a
        // wrapped zebra row painted behind the words only. Let AppKit fill the cell as laid out.
        if let storage = textStorage, charRange.location < storage.length,
           let ps = storage.attribute(.paragraphStyle, at: charRange.location, effectiveRange: nil) as? NSParagraphStyle,
           !ps.textBlocks.isEmpty {
            return super.fillBackgroundRectArray(rectArray, count: rectCount,
                                                 forCharacterRange: charRange, color: color)
        }
        let glyphs = glyphRange(forCharacterRange: charRange, actualCharacterRange: nil)
        guard glyphs.length > 0 else {
            return super.fillBackgroundRectArray(rectArray, count: rectCount,
                                                 forCharacterRange: charRange, color: color)
        }
        // The used rects for every line this run touches, in the SAME translated
        // space as the rects AppKit passed us.
        var used: [NSRect] = []
        var g = glyphs.location
        while g < NSMaxRange(glyphs) {
            var eff = NSRange(location: 0, length: 0)
            var u = lineFragmentUsedRect(forGlyphAt: g, effectiveRange: &eff)
            u.origin.x += lastDrawOrigin.x
            u.origin.y += lastDrawOrigin.y
            used.append(u)
            if eff.length == 0 { break }
            g = NSMaxRange(eff)
        }
        guard !used.isEmpty else {
            return super.fillBackgroundRectArray(rectArray, count: rectCount,
                                                 forCharacterRange: charRange, color: color)
        }
        // BATCHED, like the implementation this overrides. The first version
        // allocated an NSBezierPath per rect per draw, which is real work on a
        // draw path -- inline code is dense in agent output, so this runs many
        // times per scroll tick. NSRectFillListWithColor is what AppKit itself
        // uses and costs one call for the whole run.
        var clamped: [NSRect] = []
        clamped.reserveCapacity(rectCount)
        for i in 0..<rectCount {
            let fill = rectArray[i]
            // THE BUG (owner report 2026-10-15: "when i select text it
            // doesn't select text the way that would be expected" -- a
            // multi-paragraph drag selection painted as ONE fixed-width
            // block, wrapped lines spilling text past its right edge).
            //
            // `rectArray` is NOT one rect per visual line: for a multi-line
            // selection AppKit merges every CONSECUTIVE fully-selected line
            // into one tall "ribbon" rect (continuous highlighting instead
            // of stacked stripes), and only a genuinely partial line (the
            // selection's own first/last line) gets its own rect. Matching
            // ONLY the first `used` line that intersects such a rect --
            // this override's original logic, correct for the inline-code
            // case it was built for, where a short run never spans more
            // than one line -- and clamping the WHOLE ribbon to that one
            // line's width collapses every other line's own measured width
            // into it. A short first paragraph followed by a longer wrapped
            // one reproduces exactly the reported shape: everything below
            // the short line clamps to the short line's width until the
            // selection's true last (unmerged) line.
            //
            // Fix: split each fill rect across EVERY line it intersects,
            // clamping each resulting band to that line's own width within
            // the vertical slice where the two overlap -- so a 5-line
            // ribbon becomes 5 independently-clamped bands instead of 1.
            let intersecting = used.filter { $0.intersects(fill) }
            let lines = intersecting.isEmpty
                ? used.min(by: { abs($0.midY - fill.midY) < abs($1.midY - fill.midY) }).map { [$0] } ?? []
                : intersecting
            for line in lines {
                let bandMinY = max(fill.minY, line.minY)
                let bandMaxY = min(fill.maxY, line.maxY)
                guard bandMaxY > bandMinY else { continue }
                let band = NSRect(x: fill.minX, y: bandMinY, width: fill.width, height: bandMaxY - bandMinY)
                let r = Self.clampFill(band, toLineUsed: NSRect(x: line.minX, y: bandMinY,
                                                                width: line.width, height: bandMaxY - bandMinY))
                if !r.isEmpty { clamped.append(r) }
            }
        }
        guard !clamped.isEmpty else { return }
        color.setFill()
        clamped.withUnsafeBufferPointer { buf in
            guard let base = buf.baseAddress else { return }
            __NSRectFillListUsingOperation(base, buf.count, .sourceOver)
        }
    }

    override func drawBackground(forGlyphRange glyphsToShow: NSRange, at origin: NSPoint) {
        lastDrawOrigin = origin
        if let ts = textStorage, let tc = textContainers.first {
            let chars = characterRange(forGlyphRange: glyphsToShow, actualGlyphRange: nil)

            ts.enumerateAttribute(TranscriptDoc.carriedSummaryBackgroundAttr, in: chars) { value, clipped, _ in
                guard let fill = value as? NSColor else { return }
                let range = fullAttributeRange(ts, TranscriptDoc.carriedSummaryBackgroundAttr, clipped)
                guard let bounds = self.rect(for: range, in: tc, origin: origin, dx: -8, dy: -3) else { return }
                fill.setFill()
                NSBezierPath(roundedRect: bounds, xRadius: 6, yRadius: 6).fill()
            }

            // Pass 1: message bubbles.
            // Expand to the FULL bubble range: drawBackground is called per
            // draw BATCH and enumerateAttribute clips to what you pass, so a
            // bubble straddling a batch boundary was painted as two partial
            // rounded rects -- the stray block beside a long message in the
            // owner's 2026-08-21 screenshot. See fullAttributeRange.
            ts.enumerateAttribute(TranscriptDoc.bubbleAttr, in: chars) { value, clipped, _ in
                guard let deco = value as? BubbleDecoration else { return }
                let range = fullAttributeRange(ts, TranscriptDoc.bubbleAttr, clipped)
                // HUG THE TEXT PER LINE. rect(for:) unions the per-line rects
                // into ONE bounding box, which is full WIDTH the moment the
                // message wraps (a fully-filled line reaches the right edge and
                // a short trailing line starts at the left, so the union spans
                // the column) -- the owner's "the highlighting extends past the
                // text" on a wrapped message. bubblePath instead builds the fill
                // from each line's tight usedRect, so a short last line draws a
                // short bubble. Right-aligned bodies share one right edge, so the
                // per-line rects step only on the LEFT and read as one bubble.
                guard let path = self.bubblePath(for: range, in: tc, origin: origin,
                                                 dx: -9, dy: -bubbleVerticalPad) else { return }
                #if DEBUG
                if let observer = self.backgroundPaintObserverForTesting,
                   let context = NSGraphicsContext.current?.cgContext {
                    observer(BackgroundPaintReceipt(characters: range, origin: origin, bubble: path.bounds,
                        clip: context.boundingBoxOfClipPath, transform: context.ctm))
                }
                #endif
                // Sender rail (review 14 section 2.2): a 3pt bar beside the
                // turn from the path pass 1 already computed. Zero extra
                // enumeration; paint only.
                if let rail = deco.rail {
                    let b = path.bounds
                    let shape = NSBezierPath(roundedRect: NSRect(x: b.minX - 8, y: b.minY, width: 3, height: b.height),
                                             xRadius: 1.5, yRadius: 1.5)
                    if let gradient = deco.providerGradient { gradient.rail.draw(in: shape) }
                    else { rail.setFill(); shape.fill() }
                }
                self.drawBubble(path, deco: deco, range: range, origin: origin)
            }

            // Pass 2: inner blocks (a SEPARATE key, so a code fence inside a
            // message does not shatter that message's bubble into three runs).
            ts.enumerateAttribute(TranscriptDoc.blockAttr, in: chars) { value, clipped, _ in
                guard let deco = value as? BlockDecoration else { return }
                let range = fullAttributeRange(ts, TranscriptDoc.blockAttr, clipped)
                guard let rect = self.blockRect(for: range, deco: deco, in: tc, origin: origin) else { return }
                switch deco.kind {
                case .code:
                    // The card's corners follow the look: never rounder than the look's own bubbles (a
                    // square look gets a near-square card), never rounder than the original 6.
                    let radius = Swift.min(6, Swift.max(2, self.bubbleRadius))
                    let cardPath = NSBezierPath(roundedRect: rect, xRadius: radius, yRadius: radius)
                    // Palette code inks were solved against this exact surface. Stacking a
                    // system-grey underlay over a message bubble changes that contrast again.
                    (deco.fill ?? NSColor.secondaryLabelColor.withAlphaComponent(0.13)).setFill()
                    cardPath.fill()
                    if deco.fill == nil, let tint = deco.tint, deco.wash > 0 {
                        tint.withAlphaComponent(deco.wash).setFill()
                        cardPath.fill()
                    }
                    (deco.bar ?? NSColor.controlAccentColor.withAlphaComponent(0.55)).setFill()
                    NSBezierPath(roundedRect: NSRect(x: rect.minX, y: rect.minY,
                                                     width: 3, height: rect.height),
                                 xRadius: 1.5, yRadius: 1.5).fill()
                case .option:
                    // A real BUTTON outline (owner: "it's not really obvious
                    // that a choice can be selected"). Deliberately a STROKE
                    // plus a faint fill rather than `.backgroundColor`: a text
                    // background fills the whole LINE FRAGMENT, which is what
                    // made this block ship as ragged full-width bars twice.
                    //
                    // HUG THE WIDEST LINE, not the column. `rect` comes from
                    // rect(for:), which unions per-line ENCLOSING rects -- and a
                    // wrapped first line's enclosing rect reaches the container's
                    // right edge, so a TWO-LINE option drew a full-width box whose
                    // border ran past the short second line (owner: "the border
                    // extends past the line on multi-line options"). bubblePath
                    // collects each visual line's TIGHT used rect -- the same fix
                    // pass 1 uses for message bubbles -- and its bounds is
                    // max-line-width x full-height: a button box sized to the text,
                    // not the pane. Falls back to the enclosing-union rect only if
                    // the tight path can't be built.
                    let optBase = self.bubblePath(for: range, in: tc, origin: origin,
                                                  dx: -6, dy: -3)?.bounds ?? rect
                    let r = optBase.insetBy(dx: -2, dy: 0)
                    NSColor.controlAccentColor.withAlphaComponent(0.10).setFill()
                    NSBezierPath(roundedRect: r, xRadius: 7, yRadius: 7).fill()
                    NSColor.controlAccentColor.withAlphaComponent(0.55).setStroke()
                    let outline = NSBezierPath(roundedRect: r.insetBy(dx: 0.5, dy: 0.5),
                                               xRadius: 7, yRadius: 7)
                    outline.lineWidth = 1
                    outline.stroke()
                case .optionSendActive, .optionSendDisabled:
                    // The "Send N selected" trailer -- a FULLY filled pill
                    // (not the thin outline above), the same visual weight
                    // as the composer's own primary Send button
                    // (ChatComposerViews.composerActionButton: a filled
                    // accent circle when enabled, muted/gray when not).
                    // Owner, 2026-10-21: the old plain-colored-text trailer
                    // "wasn't prominent enough and not visible enough".
                    let sendBase = self.bubblePath(for: range, in: tc, origin: origin,
                                                   dx: -6, dy: -3)?.bounds ?? rect
                    let pill = sendBase.insetBy(dx: -5, dy: -3)
                    let radius = pill.height / 2
                    if deco.kind == .optionSendActive {
                        NSColor.controlAccentColor.setFill()
                    } else {
                        NSColor.tertiaryLabelColor.withAlphaComponent(0.16).setFill()
                    }
                    NSBezierPath(roundedRect: pill, xRadius: radius, yRadius: radius).fill()
                case .quote:
                    (deco.tint ?? NSColor.secondaryLabelColor.withAlphaComponent(0.45)).setFill()
                    NSBezierPath(roundedRect: NSRect(x: rect.minX, y: rect.minY,
                                                     width: 2, height: rect.height),
                                 xRadius: 1, yRadius: 1).fill()
                case .callout:
                    let tint = deco.tint ?? NSColor.controlAccentColor
                    tint.withAlphaComponent(0.08).setFill()
                    NSBezierPath(roundedRect: rect, xRadius: 6, yRadius: 6).fill()
                    tint.setFill()
                    NSBezierPath(roundedRect: NSRect(x: rect.minX, y: rect.minY, width: 3, height: rect.height),
                                 xRadius: 1.5, yRadius: 1.5).fill()
                }
            }

            // Pass 2b: bands (own key). Viewport-bounded like every pass here;
            // only the ranges in this draw batch are enumerated.
            ts.enumerateAttribute(TranscriptDoc.bandAttr, in: chars) { value, clipped, _ in
                guard let deco = value as? BandDecoration else { return }
                let range = fullAttributeRange(ts, TranscriptDoc.bandAttr, clipped)
                switch deco.kind {
                case .line:
                    guard let rect = self.lineBandRect(for: range, deco: deco, in: tc, origin: origin) else { return }
                    deco.color.withAlphaComponent(deco.alpha).setFill()
                    NSBezierPath(roundedRect: rect, xRadius: 3, yRadius: 3).fill()
                case .pill:
                    guard let base = self.bubblePath(for: range, in: tc, origin: origin, dx: -4, dy: -1)?.bounds
                    else { return }
                    let rect = self.pillPaintRect(base, for: range, in: tc, origin: origin)
                    let shape = NSBezierPath(roundedRect: rect, xRadius: rect.height / 2, yRadius: rect.height / 2)
                    if let gradient = deco.providerGradient { gradient.draw(in: shape, alpha: deco.alpha) }
                    else { deco.color.withAlphaComponent(deco.alpha).setFill(); shape.fill() }
                case .hairlineTop:
                    // Once per exchange, never above the first turn. Inset to
                    // the text column, one device-pixel thick.
                    guard range.location > 0,
                          let rect = self.rect(for: range, in: tc, origin: origin, dx: 0, dy: 0) else { return }
                    let col = (tc as? TranscriptBubbleTextContainer)?.column
                    let x0 = origin.x + (col?.x ?? 0), w = col?.width ?? tc.size.width
                    deco.color.withAlphaComponent(deco.alpha).setFill()
                    NSRect(x: x0, y: rect.minY + 2, width: w, height: 1).fill()
                }
            }

            // Pass 3: the find flash, over everything.
            if let f = flashRange, NSIntersectionRange(f, chars).length > 0,
               let rect = rect(for: f, in: tc, origin: origin, dx: -9, dy: -bubbleVerticalPad) {
                NSColor.controlAccentColor.withAlphaComponent(0.22).setFill()
                NSBezierPath(roundedRect: rect, xRadius: 10, yRadius: 10).fill()
            }

            // Pass 4: the Needs you marker. Stays until the item is done or snoozed.
            if let n = needsYouRange, NSIntersectionRange(n, chars).length > 0,
               let rect = rect(for: n, in: tc, origin: origin, dx: -9, dy: -bubbleVerticalPad) {
                let accent = NSColor.systemOrange
                accent.setFill()
                NSBezierPath(roundedRect: NSRect(x: max(rect.minX + 1, 22), y: rect.minY, width: 3, height: rect.height),
                             xRadius: 1.5, yRadius: 1.5).fill()
                let label = "Needs you" as NSString
                let attrs: [NSAttributedString.Key: Any] = [
                    .font: NSFont.systemFont(ofSize: 10, weight: .semibold), .foregroundColor: NSColor.white]
                let size = label.size(withAttributes: attrs)
                let pill = NSRect(x: max(rect.minX + 1, 22), y: rect.minY - size.height - 4,
                                  width: size.width + 12, height: size.height + 2)
                NSBezierPath(roundedRect: pill, xRadius: pill.height / 2, yRadius: pill.height / 2).fill()
                label.draw(at: NSPoint(x: pill.minX + 6, y: pill.minY + 1), withAttributes: attrs)
                // The action segment: "Not for me" clears this flag (the owner's
                // verdict is recorded by Go; see AttentionFeedback.swift).
                let action = "Not for me" as NSString
                let aAttrs: [NSAttributedString.Key: Any] = [
                    .font: NSFont.systemFont(ofSize: 10, weight: .medium), .foregroundColor: accent]
                let aSize = action.size(withAttributes: aAttrs)
                let seg = NSRect(x: pill.maxX + 4, y: pill.minY, width: aSize.width + 12, height: pill.height)
                NSColor.textBackgroundColor.setFill()
                NSBezierPath(roundedRect: seg, xRadius: seg.height / 2, yRadius: seg.height / 2).fill()
                accent.setStroke()
                let ring = NSBezierPath(roundedRect: seg.insetBy(dx: 0.5, dy: 0.5), xRadius: seg.height / 2, yRadius: seg.height / 2)
                ring.lineWidth = 1
                ring.stroke()
                action.draw(at: NSPoint(x: seg.minX + 6, y: seg.minY + 1), withAttributes: aAttrs)
                needsYouActionRect = seg
            } else if needsYouRange == nil {
                needsYouActionRect = nil
            }
        }
        super.drawBackground(forGlyphRange: glyphsToShow, at: origin)
    }

    /// The TIGHT rect around a range's glyphs.
    ///
    /// NOT `boundingRect(forGlyphRange:in:)`: for a multi-line range that
    /// returns the union of LINE FRAGMENT rects, and a fragment always spans
    /// the full container width -- so every multi-line bubble drew edge to
    /// edge regardless of its text (caught in the rendered snapshot, not in
    /// review). The union of each fragment's USED rect is the actual extent,
    /// which is what a bubble must hug.
    // internal (from private) for the option-hug geometry guard, OptionBoxHugTests.
    /// The full message-bubble range covering `location`, if any.
    func bubbleRange(containing location: Int) -> NSRange? {
        guard let ts = textStorage, location < ts.length,
              ts.attribute(TranscriptDoc.bubbleAttr, at: location, effectiveRange: nil) != nil
        else { return nil }
        return fullAttributeRange(ts, TranscriptDoc.bubbleAttr, NSRange(location: location, length: 1))
    }

    /// The rect an inner block (a code card, a quote, a callout) is drawn in: its lines' enclosing rects,
    /// clipped to the message bubble when the block sits inside one.
    func blockRect(for range: NSRange, deco: BlockDecoration, in tc: NSTextContainer, origin: NSPoint) -> NSRect? {
        guard var rect = self.rect(for: range, in: tc, origin: origin, dx: -6, dy: -3) else { return nil }
        if let lead = deco.bandLead, let trail = deco.bandTrail {
            // Clip to the bubble's text band (+ the card's own 6pt
            // outset) so the fill never leaves the bubble.
            let minX = origin.x + lead - 6
            let maxX = origin.x + tc.size.width - trail + 6
            var lo = max(rect.minX, minX), hi = min(rect.maxX, maxX)
            // The message bubble HUGS its widest line, so also stay
            // within the drawn bubble's own bounds (2pt inside).
            if let bubbleRange = self.bubbleRange(containing: range.location),
               let b = self.bubblePath(for: bubbleRange, in: tc, origin: origin,
                                       dx: -9, dy: -5)?.bounds {
                lo = max(lo, b.minX + 2)
                hi = min(hi, b.maxX - 2)
            }
            rect = NSRect(x: lo, y: rect.minY, width: max(0, hi - lo), height: rect.height)
        }
        return rect
    }

    /// The rect a line band (a table's header or zebra strip, a diff's add or delete line) is drawn in.
    ///
    /// A diff band is CLIPPED TO ITS CARD (re-audit 2026-11-13, 39-chatlook-blocks-conversation: the delete
    /// band ran about 12pt past the card's right edge). MECHANISM: a diff line's band range includes the
    /// line's newline, and the enclosing rect of a newline runs to the end of the line fragment, which is
    /// the lane's edge; the card is clipped to the message bubble (`blockRect`) and the band was not. The
    /// last line has no newline inside the card, which is why only the lines above it overran.
    func lineBandRect(for range: NSRange, deco: BandDecoration, in tc: NSTextContainer, origin: NSPoint) -> NSRect? {
        guard var rect = self.rect(for: range, in: tc, origin: origin, dx: -6, dy: 0) else { return nil }
        if let span = deco.span {
            rect.size.width = Self.bandWidth(text: rect.width, span: span,
                                             room: origin.x + tc.size.width - rect.minX)
        }
        if let ts = textStorage, range.location < ts.length,
           let block = ts.attribute(TranscriptDoc.blockAttr, at: range.location, effectiveRange: nil) as? BlockDecoration,
           block.kind == .code {
            let blockRange = fullAttributeRange(ts, TranscriptDoc.blockAttr, NSRange(location: range.location, length: 1))
            if let card = blockRect(for: blockRange, deco: block, in: tc, origin: origin) {
                // Both add and delete rows fill the same card interior. The final row
                // lacks a newline, so merely clipping its tight glyph rect leaves a short band.
                rect.origin.x = card.minX + 3
                rect.size.width = Swift.max(0, card.width - 3)
            }
        }
        return rect.width > 0 ? rect : nil
    }

    /// A band inside a card: between the card's accent bar and its trailing edge. Pure, for tests.
    static func clipBand(_ band: NSRect, toCard card: NSRect) -> NSRect {
        let lo = Swift.max(band.minX, card.minX + 3), hi = Swift.min(band.maxX, card.maxX)
        return NSRect(x: lo, y: band.minY, width: Swift.max(0, hi - lo), height: band.height)
    }

    func rect(for charRange: NSRange, in tc: NSTextContainer,
                      origin: NSPoint, dx: CGFloat, dy: CGFloat) -> NSRect? {
        let glyphs = glyphRange(forCharacterRange: charRange, actualCharacterRange: nil)
        guard glyphs.length > 0 else { return nil }
        var union = NSRect.zero
        enumerateEnclosingRects(forGlyphRange: glyphs,
                                withinSelectedGlyphRange: NSRange(location: NSNotFound, length: 0),
                                in: tc) { r, _ in
            union = union.isEmpty ? r : union.union(r)
        }
        guard union.width > 1, union.height > 1 else { return nil }
        return union.offsetBy(dx: origin.x, dy: origin.y).insetBy(dx: dx, dy: dy)
    }

    /// A neighbouring 30pt attachment can enlarge the line bounds returned for
    /// a 10pt kind pill. Clamp that paint only; typography and hanging layout
    /// stay untouched. Healthy pills and wrapped unions retain their old rect.
    private func pillPaintRect(_ base: NSRect, for range: NSRange,
                               in container: NSTextContainer, origin: NSPoint) -> NSRect {
        guard let storage = textStorage, range.length > 0 else { return base }
        var fontRange = NSRange()
        guard let font = storage.attribute(.font, at: range.location, effectiveRange: &fontRange) as? NSFont,
              NSIntersectionRange(fontRange, range).length == range.length else { return base }
        let height = ceil(font.ascender - font.descender) + 2
        guard base.height > height else { return base }
        // Preserve unusual mixed-baseline bands rather than clipping their ink.
        var offsetRange = NSRange()
        let offset = storage.attribute(.baselineOffset, at: range.location, effectiveRange: &offsetRange) as? NSNumber
        guard NSIntersectionRange(offsetRange, range).length == range.length,
              (offset?.doubleValue ?? 0) == 0 else { return base }
        let glyphs = glyphRange(forCharacterRange: range, actualCharacterRange: nil)
        guard glyphs.length > 0 else { return base }
        var lines = 0
        enumerateLineFragments(forGlyphRange: glyphs) { _, _, _, lineGlyphs, stop in
            if NSIntersectionRange(glyphs, lineGlyphs).length > 0 { lines += 1 }
            if lines > 1 { stop.pointee = true }
        }
        guard lines == 1 else { return base }
        let line = lineFragmentRect(forGlyphAt: glyphs.location, effectiveRange: nil)
        let baseline = origin.y + line.minY + location(forGlyphAt: glyphs.location).y
        return NSRect(x: base.minX, y: baseline - font.ascender - 1, width: base.width, height: height)
    }

    /// A text-hugging fill path: one rounded rect per visual line, from each
    /// line's TIGHT usedRect (not the selection-style enclosing rects, which
    /// come back full-width for a wrapped line). Consecutive rects are expanded
    /// by `dy` and therefore overlap vertically, so they read as one connected
    /// bubble rather than stacked pills; a right-aligned body shares one right
    /// edge, so only the left steps in against a short trailing line.
    func bubblePath(for charRange: NSRange, in tc: NSTextContainer,
                            origin: NSPoint, dx: CGFloat, dy: CGFloat) -> NSBezierPath? {
        let glyphs = glyphRange(forCharacterRange: charRange, actualCharacterRange: nil)
        guard glyphs.length > 0 else { return nil }
        // Natural prose keeps ragged line ends, but the whole user bubble
        // shares its lane's trailing edge. Inner option/code subranges keep
        // their own tight paths; flat/document styles have no constrained lane.
        let trailingEdge: CGFloat?
        if tc is TranscriptBubbleTextContainer,
           let whole = bubbleRange(containing: charRange.location), NSEqualRanges(whole, charRange),
           let deco = textStorage?.attribute(TranscriptDoc.bubbleAttr, at: charRange.location,
               effectiveRange: nil) as? BubbleDecoration,
           (deco.isUser && deco.intrinsicTextWidth != nil) || (deco.treatment == .stripe && !deco.isUser)
               || (deco.treatment == .accentCard && deco.intrinsicTextWidth == nil) {
            let col = (tc as? TranscriptBubbleTextContainer)?.column
            trailingEdge = origin.x + (col.map { $0.x + $0.width } ?? tc.size.width) - 12 - dx
        } else { trailingEdge = nil }
        var rects: [NSRect] = []
        enumerateLineFragments(forGlyphRange: glyphs) { [weak self] _, usedRect, _, lineGlyphs, _ in
            // Clip the line's used rect to the glyphs actually in THIS range
            // (a line shared with out-of-range content would otherwise widen
            // the bubble), then keep the tight extent.
            guard let self else { return }
            let inRange = NSIntersectionRange(lineGlyphs, glyphs)
            guard inRange.length > 0 else { return }
            var used = usedRect
            if !NSEqualRanges(inRange, lineGlyphs) {
                used = self.boundingRect(forGlyphRange: inRange, in: tc)
            }
            var e = used.offsetBy(dx: origin.x, dy: origin.y).insetBy(dx: dx, dy: dy)
            if let trailingEdge { e.size.width = max(e.width, trailingEdge - e.minX) }
            if e.width > 1, e.height > 1 { rects.append(e) }
        }
        guard !rects.isEmpty else { return nil }
        let path = NSBezierPath()
        for r in rects {
            path.append(NSBezierPath(roundedRect: r, xRadius: bubbleRadius, yRadius: bubbleRadius))
        }
        path.windingRule = .nonZero
        return path
    }

    /// Pure: the vertical extent of the timeline line, from the first dot's centre to the last dot's centre.
    /// One dot (or none) has no line. Dot centres are in any one coordinate space; the result is in it too.
    static func timelineLineSpan(dotCentres: [CGFloat]) -> (top: CGFloat, bottom: CGFloat)? {
        guard dotCentres.count >= 2, let top = dotCentres.min(), let bottom = dotCentres.max() else { return nil }
        return (top, bottom)
    }

    /// The backing scale of the context being drawn into (1 when there is none).
    static func deviceScale() -> CGFloat {
        guard let ctx = NSGraphicsContext.current else { return 1 }
        return max(1, abs(ctx.cgContext.convertToDeviceSpace(CGSize(width: 1, height: 1)).width))
    }

    /// The left edge of the 1pt line so it covers whole device pixels and stays within one device pixel of
    /// `centre`. A 1pt line is `scale` device pixels wide, so it starts on a pixel boundary.
    static func snappedLineX(centre: CGFloat, scale: CGFloat) -> CGFloat {
        let s = max(scale, 1)
        return ((centre - 0.5) * s).rounded() / s
    }

    /// The timeline line for a `.hairline` run (the step list below a "Thinking" header): 1pt wide, through
    /// the centre of every dot (their glyph centres share one x), from the first dot's centre to the last
    /// dot's centre, or nil when there is one step. Each step is one paragraph that starts with its dot, so a
    /// wrapped step contributes its first line only. `scale` is the backing scale at draw time. Reads layout
    /// the draw pass already ran; no new layout is forced.
    func timelineLineRect(for range: NSRange, origin: NSPoint, scale: CGFloat) -> NSRect? {
        guard let storage = textStorage, range.length > 0, NSMaxRange(range) <= storage.length else { return nil }
        let text = storage.string as NSString
        var ys: [CGFloat] = [], xs: [CGFloat] = []
        var at = range.location
        while at < NSMaxRange(range) {
            let para = text.paragraphRange(for: NSRange(location: at, length: 0))
            defer { at = max(NSMaxRange(para), at + 1) }
            guard let dot = text.substring(with: NSRange(location: para.location, length: 1)).unicodeScalars.first,
                  TranscriptDoc.timelineDotScalars.contains(dot),
                  let font = storage.attribute(.font, at: para.location, effectiveRange: nil) as? NSFont
            else { continue }
            var glyph = CGGlyph(0)
            var unit = UniChar(dot.value)
            guard CTFontGetGlyphsForCharacters(font, &unit, &glyph, 1) else { continue }
            var ink = CGRect.zero
            CTFontGetBoundingRectsForGlyphs(font, .horizontal, &glyph, &ink, 1)
            let g = glyphIndexForCharacter(at: para.location)
            let frag = lineFragmentRect(forGlyphAt: g, effectiveRange: nil)
            let pen = location(forGlyphAt: g)
            // The font's y axis points up from the baseline; the document's points down.
            ys.append(frag.minY + pen.y - ink.midY + origin.y)
            xs.append(frag.minX + pen.x + ink.midX + origin.x)
        }
        guard let span = Self.timelineLineSpan(dotCentres: ys), !xs.isEmpty else { return nil }
        let centre = xs.reduce(0, +) / CGFloat(xs.count)
        return NSRect(x: Self.snappedLineX(centre: centre, scale: scale), y: span.top, width: 1,
                      height: span.bottom - span.top)
    }

    private func drawBubble(_ path: NSBezierPath, deco: BubbleDecoration, range: NSRange, origin: NSPoint) {
        // Clear decorations retain hover/action targeting without painting a fill.
        // Skip before blending a gradient: blending clear with white creates a fill.
        guard deco.fill.alphaComponent > 0 else { return }
        if let gradient = deco.providerGradient {
            let b = path.bounds
            switch deco.treatment {
            case .soft, .tint:
                guard gradient.paintsWash else { break }
                let alpha = deco.treatment == .soft ? TranscriptRowLook.softAgentAlpha : TranscriptRowLook.tintAlpha
                gradient.wash.draw(in: NSBezierPath(roundedRect: b, xRadius: bubbleRadius, yRadius: bubbleRadius), alpha: alpha)
                return
            case .accentCard, .accentLine:
                let shape = NSBezierPath(roundedRect: b, xRadius: min(bubbleRadius, b.height / 2), yRadius: min(bubbleRadius, b.height / 2))
                // A decorative wash is intentionally translucent, not a claimed
                // 3:1 mark. The opaque identity rail fits its composite ground.
                gradient.wash.draw(in: shape, alpha: deco.treatment == .accentCard ? TranscriptRowLook.stripeAlpha : 0.05)
                NSGraphicsContext.saveGraphicsState()
                shape.addClip()
                gradient.rail.draw(in: NSBezierPath(rect: NSRect(x: b.minX, y: b.minY, width: 3, height: b.height)))
                NSGraphicsContext.restoreGraphicsState()
                return
            case .stripe, .rule:
                if deco.treatment == .stripe {
                    gradient.wash.draw(in: NSBezierPath(roundedRect: b, xRadius: 6, yRadius: 6), alpha: TranscriptRowLook.stripeAlpha)
                }
                gradient.rail.draw(in: NSBezierPath(roundedRect: NSRect(x: b.minX, y: b.minY, width: 3, height: b.height), xRadius: 1.5, yRadius: 1.5))
                return
            case .legacy, .hairline: break // 1px document hairlines keep fitted blue ink.
            }
        }
        switch deco.treatment {
        case .legacy: break
        case .tint:
            // One rounded rect, no gradient (review 11 variant B).
            deco.fill.withAlphaComponent(TranscriptRowLook.tintAlpha).setFill()
            NSBezierPath(roundedRect: path.bounds, xRadius: bubbleRadius, yRadius: bubbleRadius).fill()
            return
        case .soft:
            deco.fill.withAlphaComponent(TranscriptRowLook.softAgentAlpha).setFill()
            NSBezierPath(roundedRect: path.bounds, xRadius: bubbleRadius, yRadius: bubbleRadius).fill()
            return
        case .accentCard, .accentLine:
            // A rounded tinted card in the chat's bubble radius with a leading accent that follows the
            // rounded shape (clipped to it: no square bar past the corners).
            let b = path.bounds
            let r = min(bubbleRadius, b.height / 2)
            let shape = NSBezierPath(roundedRect: b, xRadius: r, yRadius: r)
            deco.fill.withAlphaComponent(deco.treatment == .accentCard ? TranscriptRowLook.stripeAlpha : 0.05).setFill()
            shape.fill()
            NSGraphicsContext.saveGraphicsState()
            shape.addClip()
            deco.fill.withAlphaComponent(0.85).setFill()
            NSRect(x: b.minX, y: b.minY, width: 3, height: b.height).fill()
            NSGraphicsContext.restoreGraphicsState()
            return
        case .hairline:
            // Timeline: a 1pt vertical line through the step dots, drawn behind the text.
            deco.fill.withAlphaComponent(0.55).setFill()
            if let line = timelineLineRect(for: range, origin: origin, scale: Self.deviceScale()) { line.fill() }
            return
        case .stripe, .rule:
            let b = path.bounds
            if deco.treatment == .stripe {
                deco.fill.withAlphaComponent(TranscriptRowLook.stripeAlpha).setFill()
                NSBezierPath(roundedRect: b, xRadius: 6, yRadius: 6).fill()
            }
            deco.fill.withAlphaComponent(0.7).setFill()
            NSBezierPath(roundedRect: NSRect(x: b.minX, y: b.minY, width: 3, height: b.height),
                         xRadius: 1.5, yRadius: 1.5).fill()
            return
        }
        // (see the no-tail note below)
        if deco.isUser {
            // A LONG user message (pasted diff/plan): a SUBTLE tint, not a
            // saturated gradient wall (owner 2026-09-05). Still yours -- tinted
            // + right-aligned -- but it reads as text, not a blue block. Paired
            // with label-color text at build time (the white-on-gradient text
            // would vanish on a faint fill).
            if deco.long {
                let b = path.bounds
                switch deco.longUserStyle {
                case .pills:
                    // Per-line hug (the shared bubble path), subtle tint.
                    deco.fill.withAlphaComponent(0.16).setFill()
                    path.fill()
                case .block:
                    // ONE cohesive rounded rect over the whole message.
                    deco.fill.withAlphaComponent(0.16).setFill()
                    NSBezierPath(roundedRect: b, xRadius: bubbleRadius, yRadius: bubbleRadius).fill()
                case .document:
                    // A faint block + an accent LEFT stripe -- a shared document,
                    // not a chat bubble (paired with left alignment at build).
                    deco.fill.withAlphaComponent(0.08).setFill()
                    NSBezierPath(roundedRect: b, xRadius: 6, yRadius: 6).fill()
                    deco.fill.withAlphaComponent(0.7).setFill()
                    NSBezierPath(roundedRect: NSRect(x: b.minX, y: b.minY, width: 3, height: b.height),
                                 xRadius: 1.5, yRadius: 1.5).fill()
                }
                return
            }
            // ONE cohesive rounded rect over the whole message, NOT the per-line
            // path. The per-line hug drew a rect per visual LINE and expanded them
            // to overlap; on a wrapped right-aligned bubble that reads as two
            // OVERLAPPING bubbles with a stepped edge (owner screenshot
            // 2026-09-06: "overlapping bubbles"). A messaging bubble is a single
            // shape sized to its longest line -- shorter lines just carry trailing
            // space, exactly like iMessage. The union bounds give that directly.
            let b = path.bounds
            let bubble = NSBezierPath(roundedRect: b, xRadius: bubbleRadius, yRadius: bubbleRadius)
            // A vertical gradient reads as depth without a shadow's cost.
            let top = deco.fill.blended(withFraction: 0.12, of: .white) ?? deco.fill
            let bottom = deco.fill.blended(withFraction: 0.16, of: .black) ?? deco.fill
            NSGradient(starting: top, ending: bottom)?.draw(in: bubble, angle: -90)
            // NO TAIL, and that is a measured-against-pixels decision, not an
            // omission: TextKit clips background drawing to the text
            // container, and a right-aligned bubble's text runs flush to that
            // edge -- so a wedge past it is invisible at every inset tried
            // (16/22/34pt, all rendered and read). Shipping a flourish that
            // clips is worse than not shipping it, and the gradient + radius +
            // trailing alignment already read as a chat bubble.
        }
        // ASSISTANT TURNS DRAW NOTHING, hover included -- the reply IS the
        // page, only YOUR messages are objects on it (2026-08-19, corrected
        // against a real-window capture). The hover paints that briefly lived
        // here are gone with the hover BAR's arrival: a highlight that leads
        // nowhere reads as broken, and the bar itself now marks the target.
    }
}

/// An NSTextView that reports which message the cursor is over, so the layout
/// manager can lift that bubble. Hover is PAINT-ONLY: it never touches the text
/// storage, so it cannot invalidate layout -- it invalidates DISPLAY for two
/// ranges and nothing else.
/// What the hover bar offers for one message. Built by the transcript's
/// Coordinator (it owns the policy + expansion state); rendered by
/// HoverActionBar; dispatched through the SAME path as the document's link
/// runs, so the two affordances can never drift apart in behavior.
struct HoverBarSpec {
    struct Item {
        let symbol: String   // SF Symbol
        let title: String    // tooltip; also the accessibility label
        let action: String   // the commandem-msg action verb
    }
    let id: UUID
    let items: [Item]
    // Per-message timestamp, shown as a leading label on hover ONLY when the
    // always-on stamp pref is off -- so the settled header stays clean while the
    // data is one gesture away (phase: document-seam polish #2). nil = omit.
    var stamp: String? = nil
}

/// The mouseover action menu -- the affordance the hover highlight was always
/// meant to anchor (VS Code's copy-on-hover, generalized).
///
/// DESIGN (revised 2026-08-21 after the owner saw v1: "it's working but needs
/// to be formatted and designed better"). v1 was a flat rounded rect of
/// borderless buttons -- functional, and it read as a debug affordance rather
/// than a control. What a floating macOS control actually needs, and now has:
///
///  - VIBRANCY, not a flat fill. NSVisualEffectView in the `.popover` material
///    is what every floating chrome in the OS uses, and it keeps the bar
///    legible over both a coloured user bubble and bare page.
///  - A SHADOW, so it reads as floating ABOVE the text rather than as a box
///    drawn into it. This is the single change that makes it look intentional.
///  - PER-BUTTON HOVER. A control that doesn't respond to the pointer feels
///    dead; each button now lights its own rounded cell, so the target you
///    are about to hit is unambiguous before you click.
///  - CONSISTENT ICONS at a real size (13pt, medium) in secondary ink that
///    goes full-strength on hover -- quiet at rest, definite under the mouse.
///  - A SEPARATOR before destructive-ish/rewind actions (Edit onward), so
///    "copy this" and "rewrite history" are not adjacent identical buttons.
final class HoverActionBar: NSView {
    private weak var blurView: NSVisualEffectView?
    private let spec: HoverBarSpec
    private let onAction: (String, UUID) -> Void

    /// Visual constants, named so the bar is tunable in one place.
    private enum Metrics {
        static let corner: CGFloat = 8
        static let cell: CGFloat = 24        // button hit box (square)
        static let icon: CGFloat = 13
        static let inset: CGFloat = 4
        static let gap: CGFloat = 1
    }

    /// The border is a fixed CGColor; re-resolve it against this view's own appearance.
    private func applyBorderColor() {
        effectiveAppearance.performAsCurrentDrawingAppearance {
            blurView?.layer?.borderColor = NSColor.separatorColor.withAlphaComponent(0.6).cgColor
        }
    }
    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        applyBorderColor()
    }

    init(spec: HoverBarSpec, onAction: @escaping (String, UUID) -> Void) {
        self.spec = spec
        self.onAction = onAction
        super.init(frame: .zero)
        wantsLayer = true

        // Vibrancy backing. Clipped to the corner radius by the effect view
        // itself (maskImage would cost a redraw per resize; the layer mask is
        // free and this view never animates its bounds).
        let blur = NSVisualEffectView()
        blur.material = .popover
        blur.blendingMode = .withinWindow
        blur.state = .active
        blur.wantsLayer = true
        blur.layer?.cornerRadius = Metrics.corner
        blur.layer?.borderWidth = 1
        blurView = blur
        applyBorderColor()
        blur.translatesAutoresizingMaskIntoConstraints = false
        addSubview(blur)

        // The shadow lives on the CONTAINER, not the blur: a shadow on a
        // masked layer is clipped away by its own mask.
        shadow = NSShadow()
        layer?.shadowColor = NSColor.black.cgColor
        layer?.shadowOpacity = 0.22
        layer?.shadowRadius = 6
        layer?.shadowOffset = NSSize(width: 0, height: -1)

        let stack = NSStackView()
        stack.orientation = .horizontal
        stack.spacing = Metrics.gap
        stack.edgeInsets = NSEdgeInsets(top: Metrics.inset, left: Metrics.inset,
                                        bottom: Metrics.inset, right: Metrics.inset)
        stack.translatesAutoresizingMaskIntoConstraints = false

        // Leading timestamp label (polish #2): shown when the always-on stamp is
        // off, so hovering a message reveals its time without cluttering the
        // header. A hairline separates it from the action buttons.
        if let stamp = spec.stamp, !stamp.isEmpty {
            let label = NSTextField(labelWithString: stamp)
            label.font = .systemFont(ofSize: 11)
            label.textColor = .secondaryLabelColor
            label.translatesAutoresizingMaskIntoConstraints = false
            label.setContentHuggingPriority(.required, for: .horizontal)
            label.setContentCompressionResistancePriority(.required, for: .horizontal)
            stack.addArrangedSubview(label)
            let sep = NSBox()
            sep.boxType = .separator
            sep.translatesAutoresizingMaskIntoConstraints = false
            sep.heightAnchor.constraint(equalToConstant: Metrics.cell - 8).isActive = true
            stack.addArrangedSubview(sep)
        }
        for (i, item) in spec.items.enumerated() {
            // A hairline before the rewind/destructive group, so Copy and Edit
            // are not two identical adjacent squares.
            if item.action == "edit" {
                let sep = NSBox()
                sep.boxType = .separator
                sep.translatesAutoresizingMaskIntoConstraints = false
                sep.heightAnchor.constraint(equalToConstant: Metrics.cell - 8).isActive = true
                stack.addArrangedSubview(sep)
            }
            let b = HoverBarButton(item: item, index: i, size: Metrics.cell,
                                   iconSize: Metrics.icon) { [weak self] idx in
                guard let self, idx < self.spec.items.count else { return }
                self.onAction(self.spec.items[idx].action, self.spec.id)
            }
            stack.addArrangedSubview(b)
        }
        addSubview(stack)

        NSLayoutConstraint.activate([
            blur.leadingAnchor.constraint(equalTo: leadingAnchor),
            blur.trailingAnchor.constraint(equalTo: trailingAnchor),
            blur.topAnchor.constraint(equalTo: topAnchor),
            blur.bottomAnchor.constraint(equalTo: bottomAnchor),
            stack.leadingAnchor.constraint(equalTo: leadingAnchor),
            stack.trailingAnchor.constraint(equalTo: trailingAnchor),
            stack.topAnchor.constraint(equalTo: topAnchor),
            stack.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
    }

    required init?(coder: NSCoder) { nil }

    // MARK: Dragging
    //
    // The bar is a floating control, so it moves like one: press anywhere on
    // its CHROME (not on a button -- those handle their own clicks) and drag.
    // The position persists, because a control you placed once should stay
    // placed. `onMoved` reports the new FRAME (parent coords); the OWNER
    // translates it into its own offset semantics -- anchor-delta for the
    // per-message placement, corner-relative for the fallback. The bar used
    // to bake in corner-relative reporting while updateBar applied the value
    // as an anchor delta: one drag near the bottom of a tall transcript
    // stored a ~1979pt "fine-tune" that pinned every later bar to the pane
    // corner (owner report 2026-09-13).
    var onMoved: ((NSRect) -> Void)?
    private var dragOrigin: NSPoint?

    override func mouseDown(with event: NSEvent) {
        dragOrigin = convert(event.locationInWindow, from: nil)
    }

    override func mouseDragged(with event: NSEvent) {
        guard let dragOrigin, let parent = superview else { return }
        let p = parent.convert(event.locationInWindow, from: nil)
        var f = frame
        f.origin = NSPoint(x: p.x - dragOrigin.x, y: p.y - dragOrigin.y)
        // Clamp inside the pane: a bar dragged off the edge is a bar you
        // cannot get back without editing defaults by hand.
        f.origin.x = min(max(0, f.origin.x), max(0, parent.bounds.width - f.width))
        f.origin.y = min(max(0, f.origin.y), max(0, parent.bounds.height - f.height))
        frame = f
        onMoved?(f)
    }

    override func mouseUp(with event: NSEvent) { dragOrigin = nil }
}

/// One button in the hover bar: an icon cell that lights up under the pointer.
///
/// A plain NSButton gives no hover feedback when borderless, which is what
/// made v1 feel dead. This tracks the pointer itself and paints a rounded
/// cell -- the same affordance every macOS toolbar popover uses.
final class HoverBarButton: NSView {
    private let item: HoverBarSpec.Item
    private let index: Int
    private let iconSize: CGFloat
    private let onTap: (Int) -> Void
    private var hot = false { didSet { if hot != oldValue { needsDisplay = true } } }
    private var tracking: NSTrackingArea?

    init(item: HoverBarSpec.Item, index: Int, size: CGFloat, iconSize: CGFloat,
         onTap: @escaping (Int) -> Void) {
        self.item = item
        self.index = index
        self.iconSize = iconSize
        self.onTap = onTap
        super.init(frame: NSRect(x: 0, y: 0, width: size, height: size))
        translatesAutoresizingMaskIntoConstraints = false
        widthAnchor.constraint(equalToConstant: size).isActive = true
        heightAnchor.constraint(equalToConstant: size).isActive = true
        toolTip = item.title
        setAccessibilityRole(.button)
        setAccessibilityLabel(item.title)
    }

    required init?(coder: NSCoder) { nil }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let t = tracking { removeTrackingArea(t) }
        let t = NSTrackingArea(rect: bounds,
                               options: [.mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect],
                               owner: self, userInfo: nil)
        addTrackingArea(t)
        tracking = t
    }

    override func mouseEntered(with event: NSEvent) { hot = true }
    override func mouseExited(with event: NSEvent) { hot = false }
    override func mouseUp(with event: NSEvent) {
        guard bounds.contains(convert(event.locationInWindow, from: nil)) else { return }
        onTap(index)
    }

    override func draw(_ dirtyRect: NSRect) {
        if hot {
            NSColor.controlAccentColor.withAlphaComponent(0.22).setFill()
            NSBezierPath(roundedRect: bounds.insetBy(dx: 1, dy: 1),
                         xRadius: 5, yRadius: 5).fill()
        }
        let cfg = NSImage.SymbolConfiguration(pointSize: iconSize, weight: .medium)
        guard let img = NSImage(systemSymbolName: item.symbol,
                                accessibilityDescription: item.title)?
            .withSymbolConfiguration(cfg) else { return }
        let tint: NSColor = hot ? .controlAccentColor : .secondaryLabelColor
        let box = NSRect(x: (bounds.width - img.size.width) / 2,
                         y: (bounds.height - img.size.height) / 2,
                         width: img.size.width, height: img.size.height)
        img.isTemplate = true
        tint.set()
        img.draw(in: box)
        box.fill(using: .sourceAtop)
    }
}

/// Pure geometry for the hover bar: where to put it so it never covers a code
/// card's header (the Copy control). Flipped coordinates (y grows downward,
/// as in NSTextView). Testable without a text view.
enum HoverBarPlacement {
    /// Design review 2026-11-11 (macOS #1): the bar used to sit vertically
    /// centered on the bubble's right edge, which put it on top of the last
    /// words of the message it acts on. It now floats OUTSIDE the bubble --
    /// right-aligned just above its top edge, or just below when there is no
    /// room above (the first message) -- so no bubble text is ever covered.
    /// `gap` clears the bubble fill, which extends ~5pt past the glyph rect.
    /// Flipped coordinates (y grows downward).
    static func outside(size: CGSize, bubble: NSRect, bounds: NSRect, gap: CGFloat = 6) -> NSRect {
        let x = min(max(bounds.minX, bubble.maxX - size.width), max(bounds.minX, bounds.maxX - size.width))
        var y = bubble.minY - gap - size.height
        if y < bounds.minY { y = bubble.maxY + gap }
        y = min(y, max(bounds.minY, bounds.maxY - size.height))
        return NSRect(x: x, y: y, width: size.width, height: size.height)
    }

    /// Returns `bar` unchanged when it overlaps no header; otherwise the same
    /// rect moved to sit just BELOW the lowest overlapped header (the code body
    /// beneath has no controls), clamped to `bounds`. If that would leave the
    /// bounds, it moves ABOVE the header instead.
    static func avoidingHeaders(bar: NSRect, headers: [NSRect], bounds: NSRect, gap: CGFloat = 4) -> NSRect {
        let hits = headers.filter { $0.intersects(bar) }
        guard let lowest = hits.max(by: { $0.maxY < $1.maxY }) else { return bar }
        var moved = bar
        moved.origin.y = lowest.maxY + gap
        if moved.maxY <= bounds.maxY { return moved }
        moved.origin.y = max(bounds.minY, lowest.minY - gap - bar.height)
        return moved
    }
}

// Not final: HistoryMountTextView subclasses this so the settled
// message-view document can show the attention action on hover.
class HoverTextView: TranscriptTextView {
    private var tracking: NSTrackingArea?

    /// The newest message's text, for the empty-selection copy.
    var latestMessageText: (() -> String?)?

    /// COMMAND-C WITH NOTHING SELECTED copies the latest message.
    ///
    /// Owner's ask, including its own guard: "if no text is selected" and "if
    /// the app window is currently focused, so this doesn't happen while other
    /// apps are focused". The focus half is FREE and structural rather than a
    /// check we remember to write: this is a first-responder key path, so it
    /// only runs when this text view is the responder of the KEY window. A
    /// background app cannot route ⌘C here.
    ///
    /// A real selection always wins -- overriding that would break the most
    /// basic thing a text view does.
    override func copy(_ sender: Any?) {
        if selectedRange().length == 0 {
            if let text = latestMessageText?(), !text.isEmpty {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(text, forType: .string)
                onEmptyCopy?()
            }
            // Nothing selected and nothing to fall back to: DO NOTHING. Not
            // super.copy -- an empty-selection copy clears the pasteboard,
            // which silently destroys whatever the user had on it (caught by
            // testEmptyCopyWithNoMessagesDoesNothingSurprising, not by hand).
            return
        }
        super.copy(sender)
    }

    /// Confirmation hook, so an empty-selection copy flashes like the
    /// per-block one -- a copy with no feedback is the thing that makes people
    /// press it twice and paste twice.
    var onEmptyCopy: (() -> Void)?

    /// The hover bar's data + dispatch, wired by the transcript Coordinator.
    var barSpecProvider: ((UUID) -> HoverBarSpec?)?
    var onBarAction: ((String, UUID) -> Void)?
    private var bar: HoverActionBar?
    private var barID: UUID?

    /// Show the bar for the hovered message, anchored to THAT message.
    ///
    /// POSITION MODEL (owner, 2026-08-21: "I meant for it to display relative
    /// to each chat message"; refined 2026-08-29: "aligned horizontally right
    /// but vertically center on the text it's supposed to apply to"). It
    /// anchors to the hovered bubble's RIGHT edge, VERTICALLY CENTERED on the
    /// message, and is hosted in the TEXT VIEW, so it points at the message it
    /// acts on and tracks that message as the transcript scrolls. It only moves
    /// when you hover a DIFFERENT message, not as the pointer wanders within
    /// one. The stored offset stays a draggable global fine-tune.
    private func updateBar(range: NSRange?) {
        guard let ts = textStorage else { return }
        guard let range, range.location < ts.length,
              let deco = ts.attribute(TranscriptDoc.bubbleAttr, at: range.location,
                                      effectiveRange: nil) as? BubbleDecoration,
              let id = deco.messageID,
              let spec = barSpecProvider?(id),
              let host = enclosingScrollView else {
            bar?.removeFromSuperview(); bar = nil; barID = nil
            return
        }
        guard id != barID else { return }   // already showing this message's bar
        bar?.removeFromSuperview()
        let b = HoverActionBar(spec: spec) { [weak self] action, id in
            self?.onBarAction?(action, id)
        }
        let size = b.fittingSize
        let off = ChatAppearancePrefs.hoverBarOffset
        // PER-MESSAGE anchor: float the bar at the hovered bubble's RIGHT edge,
        // vertically centered on the message, so it points AT the message it
        // acts on instead of a fixed pane corner. Hosted in the TEXT VIEW (not
        // the scroll view) so it tracks its message as the transcript scrolls.
        // The stored offset stays a draggable global fine-tune.
        var full = NSRange(location: range.location, length: 1)
        _ = ts.attribute(TranscriptDoc.bubbleAttr, at: range.location,
                         longestEffectiveRange: &full,
                         in: NSRange(location: 0, length: ts.length))
        if let bubble = bubbleTightRect(for: full) {
            // OUTSIDE the bubble, right-aligned above its top edge (below for
            // the first message): the bar must never cover message text
            // (design review 2026-11-11). The stored offset is now a
            // horizontal-only fine-tune: a vertical nudge could push the bar
            // back over the text, so y always comes from the placement.
            let anchor = HoverBarPlacement.outside(size: size, bubble: bubble, bounds: bounds)
            let anchorX = anchor.origin.x
            let anchorY = anchor.origin.y
            let x = min(max(0, anchorX + off.x), max(0, bounds.width - size.width))
            let y = anchorY
            b.frame = NSRect(x: x, y: y, width: size.width, height: size.height)
            // A drag stores the DELTA FROM THE ANCHOR (the setter clamps it to
            // the fine-tune band) -- never a corner-relative distance, which is
            // what pinned the bar to the pane corner (see onMoved's doc).
            b.onMoved = { f in
                ChatAppearancePrefs.setHoverBarOffset(
                    CGPoint(x: f.origin.x - anchorX, y: 0))
            }
            addSubview(b)
        } else {
            // Rect unavailable (rare): fall back to the pane-corner placement,
            // where a drag keeps the historical corner-relative meaning (the
            // setter's band clamp bounds it either way).
            b.frame = Self.barFrame(size: size, in: host.bounds, offset: off)
            b.onMoved = { [weak host] f in
                guard let hb = host?.bounds else { return }
                ChatAppearancePrefs.setHoverBarOffset(
                    CGPoint(x: hb.width - f.maxX, y: hb.height - f.maxY))
            }
            host.addSubview(b)
        }
        bar = b
        barID = id
    }

    /// The TIGHT rect (text-view coords) hugging a bubble's glyphs, so the
    /// hover bar can anchor to the message's real top-right edge rather than the
    /// full container width. Same union-of-enclosing-rects basis the bubble fill
    /// uses (BubbleLayoutManager.rect), plus the container origin.
    /// The on-screen rect of each code card's HEADER LINE (language chip +
    /// Copy control) within a message range: the first line of every
    /// blockAttr(kind: .code) run. Used to keep the hover bar off the only
    /// control a bubble's content carries.
    private func codeHeaderRects(in charRange: NSRange) -> [NSRect] {
        guard let ts = textStorage, let lm = layoutManager, let tc = textContainer else { return [] }
        var rects: [NSRect] = []
        let o = textContainerOrigin
        ts.enumerateAttribute(TranscriptDoc.blockAttr, in: charRange) { value, clipped, _ in
            guard let deco = value as? BlockDecoration, deco.kind == .code, clipped.length > 0 else { return }
            let nsText = ts.string as NSString
            let headerLine = nsText.lineRange(for: NSRange(location: clipped.location, length: 0))
            let glyphs = lm.glyphRange(forCharacterRange: headerLine, actualCharacterRange: nil)
            guard glyphs.length > 0 else { return }
            var union = NSRect.zero
            lm.enumerateEnclosingRects(forGlyphRange: glyphs,
                                       withinSelectedGlyphRange: NSRange(location: NSNotFound, length: 0),
                                       in: tc) { r, _ in union = union.isEmpty ? r : union.union(r) }
            if union.height > 1 { rects.append(union.offsetBy(dx: o.x, dy: o.y)) }
        }
        return rects
    }

    private func bubbleTightRect(for charRange: NSRange) -> NSRect? {
        guard let lm = layoutManager, let tc = textContainer, charRange.length > 0 else { return nil }
        let glyphs = lm.glyphRange(forCharacterRange: charRange, actualCharacterRange: nil)
        guard glyphs.length > 0 else { return nil }
        var union = NSRect.zero
        lm.enumerateEnclosingRects(forGlyphRange: glyphs,
                                   withinSelectedGlyphRange: NSRange(location: NSNotFound, length: 0),
                                   in: tc) { r, _ in
            union = union.isEmpty ? r : union.union(r)
        }
        guard union.width > 1, union.height > 1 else { return nil }
        let o = textContainerOrigin
        return union.offsetBy(dx: o.x, dy: o.y)
    }

    /// Where the bar goes: `offset` points in from the TOP-RIGHT corner, with
    /// a default margin when unset. Pure, so the placement is unit-pinned
    /// rather than eyeballed -- including the clamp that keeps a bar dragged
    /// toward an edge from leaving the pane.
    static func barFrame(size: NSSize, in bounds: NSRect, offset: CGPoint,
                         margin: CGFloat = 10) -> NSRect {
        let dx = offset == .zero ? margin : offset.x
        let dy = offset == .zero ? margin : offset.y
        // AppKit origin is bottom-left; "top-right" is max-x, max-y.
        var x = bounds.width - size.width - dx
        var y = bounds.height - size.height - dy
        x = min(max(0, x), max(0, bounds.width - size.width))
        y = min(max(0, y), max(0, bounds.height - size.height))
        return NSRect(x: x, y: y, width: size.width, height: size.height)
    }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let t = tracking { removeTrackingArea(t) }
        let t = NSTrackingArea(rect: bounds,
                               options: [.mouseMoved, .mouseEnteredAndExited,
                                         .activeInKeyWindow, .inVisibleRect],
                               owner: self, userInfo: nil)
        addTrackingArea(t)
        tracking = t
    }

    override func mouseMoved(with event: NSEvent) {
        super.mouseMoved(with: event)
        guard let lm = layoutManager as? BubbleLayoutManager,
              let ts = textStorage else { return }
        let p = convert(event.locationInWindow, from: nil)
        // Pointing at the bar itself must not re-derive the hover from the
        // TEXT under the bar -- that text may belong to a different bubble
        // (or none), and swapping the bar away mid-reach makes it unclickable.
        if let bar, bar.frame.insetBy(dx: -6, dy: -6).contains(p) { return }
        updateRefHover(at: p, event: event)
        let idx = characterIndexForInsertion(at: p)
        var found: NSRange?
        if idx >= 0 && idx < ts.length {
            var eff = NSRange(location: 0, length: 0)
            if ts.attribute(TranscriptDoc.bubbleAttr, at: idx, effectiveRange: &eff) != nil {
                found = eff
            }
        }
        guard found != lm.hoveredRange else { return }
        lm.hoveredRange = found
        // No display invalidation: hover no longer PAINTS anything (the
        // dead-end highlight is gone); it only anchors the bar.
        //
        // KEEP-ACROSS-THE-GAP (owner report 2026-08-29: "when i move the cursor
        // towards the quick menu it disappears"). The bar floats ABOVE the
        // bubble's top-right with a gap, so reaching it means crossing EMPTY
        // space -- where `found` is nil. Dismissing then made the bar
        // unreachable. So a nil hover (empty space) LEAVES the current bar
        // alone; only landing on a DIFFERENT message swaps it, and only leaving
        // the transcript (mouseExited) removes it. This is how anchored hover
        // toolbars behave everywhere.
        if found != nil {
            updateBar(range: found)
        }
    }

    /// Hover card for a Mission, commit, branch or lane link. Paint-only: it
    /// reads the link attribute under the pointer and asks a floating panel to
    /// show cached facts. No layout, no display invalidation, no preference.
    private func updateRefHover(at p: NSPoint, event: NSEvent) {
        var target: ChatRefTarget?
        if let ts = textStorage, let lm = layoutManager, let tc = textContainer, ts.length > 0 {
            let o = textContainerOrigin
            let pt = NSPoint(x: p.x - o.x, y: p.y - o.y)
            let glyph = lm.glyphIndex(for: pt, in: tc)
            if glyph < lm.numberOfGlyphs {
                let rect = lm.boundingRect(forGlyphRange: NSRange(location: glyph, length: 1), in: tc)
                let ci = lm.characterIndexForGlyph(at: glyph)
                if rect.contains(pt), ci < ts.length,
                   let url = ts.attribute(.link, at: ci, effectiveRange: nil) as? URL {
                    target = ChatRefDetector.target(of: url)
                }
            }
        }
        let screen = window?.convertPoint(toScreen: event.locationInWindow) ?? .zero
        // Instrument only: why a card will not show, once per hover.
        if target == nil || window?.isKeyWindow != true {
            ChatRefHoverTrace.note(ChatRefHoverTrace.reason(hasRef: target != nil, windowKey: window?.isKeyWindow == true,
                                                            suppressed: false, kind: target?.kind, missionKnown: true),
                                   target: target)
        }
        ChatRefHoverController.shared.hover(target, root: linkOpenRoute?.ownProjectRoots?().first, at: screen)
    }

    override func mouseExited(with event: NSEvent) {
        super.mouseExited(with: event)
        guard let lm = layoutManager as? BubbleLayoutManager else { return }
        lm.hoveredRange = nil
        ChatRefHoverController.shared.hide()
        ChatRefHoverTrace.reset()
        updateBar(range: nil)
    }

    /// PLAIN CLICK ANYWHERE ON AN OPTION CHIP -> LOAD IT (owner: "why do i need
    /// to click the numbers instead of anywhere within the options as if they're
    /// buttons on a website or app?").
    ///
    /// The chip's marker and chevron are links; its LABEL is deliberately plain
    /// text so it stays selectable (a linked label becomes an unselectable
    /// link-drag). That made a click on the label -- most of the chip -- do
    /// nothing. Here a PLAIN single click anywhere in an option row fires the
    /// row's link exactly as a marker click does, while a drag still selects
    /// text and a double/triple click still selects a word or paragraph.
    ///
    /// DISCRIMINATION WITHOUT A HAND-ROLLED TRACKING LOOP: super.mouseDown runs
    /// NSTextView's own selection/link modal tracking and returns on mouse-up.
    /// AFTER it, a DRAG has left a non-empty selection and a word/paragraph
    /// select (clickCount > 1) has too, so a plain click is exactly
    /// "clickCount == 1 and the selection is empty". A click that hit a real
    /// link (marker/chevron) already fired via super, and optionURLForPlainClick
    /// returns nil on a `.link` character, so this never double-fires -- which
    /// matters for a multi-select toggle, where a second fire would cancel it.
    ///
    /// The character is resolved by the GLYPH under the point (AppKit's own link
    /// hit-test basis via glyphIndex), not characterIndexForInsertion, so the
    /// `.link` check agrees with the decision super already made at the
    /// marker/label boundary.
    /// "Not for me" on the Needs you pill (wired by the transcript Coordinator).
    var onNeedsYouNotForMe: (() -> Void)?

    override func mouseDown(with event: NSEvent) {
        let downPoint = convert(event.locationInWindow, from: nil)
        if let rect = (layoutManager as? BubbleLayoutManager)?.needsYouActionRect,
           rect.contains(downPoint), let tap = onNeedsYouNotForMe {
            tap()
            return
        }
        let clicks = event.clickCount
        super.mouseDown(with: event)
        guard clicks == 1, selectedRange().length == 0, let ts = textStorage,
              let idx = characterIndexForClick(downPoint),
              let url = TranscriptDoc.optionURLForPlainClick(in: ts, at: idx) else { return }
        _ = delegate?.textView?(self, clickedOnLink: url, at: idx)
    }

    /// The character index under a point, via the glyph nearest the point --
    /// the same basis AppKit uses to decide a link click, so the `.link` guard
    /// in optionURLForPlainClick agrees with what super already handled. Returns
    /// nil only when the document is empty.
    private func characterIndexForClick(_ point: NSPoint) -> Int? {
        guard let lm = layoutManager, let tc = textContainer, lm.numberOfGlyphs > 0 else { return nil }
        let origin = textContainerOrigin
        let p = NSPoint(x: point.x - origin.x, y: point.y - origin.y)
        var frac: CGFloat = 0
        let glyph = lm.glyphIndex(for: p, in: tc, fractionOfDistanceThroughGlyph: &frac)
        return lm.characterIndexForGlyph(at: glyph)
    }
}

// MARK: - The representable

/// ONE NSTextView hosting the settled document. Selection + copy are native;
/// layout is TextKit's own (no SwiftUI stacks to re-propose). Height answers
/// come from a per-width cache over layoutManager.usedRect -- the cheap
/// sizeThatFits that made the FilesPane editor immune to the wedge class.
struct TranscriptDocView: NSViewRepresentable {
    @Environment(\.renderContext) private var renderContext
    @Environment(\.transcriptPalette) private var providerPalette
    @Environment(\.chatAgentName) private var agentName
    @Environment(\.openChatAppearanceSettings) private var openChatAppearanceSettings
    @Environment(\.chatHistoryContextMenuRoutes) private var chatHistoryContextMenuRoutes
    @Environment(\.linkOpenRoute) private var linkOpenRoute
    @Environment(\.transcriptMediaRoot) private var mediaRoot
    @Environment(\.transcriptLook) private var look
    @Environment(\.colorScheme) private var colorScheme
    /// The pane's row actions (note buttons, file references). nil in fixtures: those links are consumed.
    @Environment(\.transcriptRowActions) private var rowActions
    /// A landed file index re-keys the notes (NoteFileRefs.Epoch): rare, once per project and refresh.
    @ObservedObject private var fileRefEpoch = NoteFileRefs.Epoch.shared
    @StateObject private var mediaEpoch = TranscriptMedia.EpochFollower()
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @ThemeGeneration private var themeGeneration
    // Observe the setting here: the enclosing transcript can compare equal
    // after a long-message-only edit, while this existing document must repaint.
    @AppStorage(ChatAppearancePrefs.longUserStyleKey) private var longUserStyle = "block"
    let messages: [CommandemChat.ChatMessage]
    let fontSizeName: String
    let fontDesignName: String
    let newMarker: Date?
    var bubbleColorName: String = "Blue"
    /// Over-fold messages currently expanded, owned by the SwiftUI parent so
    /// expansion re-runs updateNSView (a pure AppKit-side storage swap would
    /// never re-trigger SwiftUI's sizeThatFits, and an expanded body CHANGES
    /// height). The elision line's "Show full message" link calls back via
    /// onToggleFold (owner report 2026-08-28: folds were un-expandable here --
    /// this leaf renderer consumed the link and had no fold state at all).
    var expanded: Set<UUID> = []
    var onToggleFold: ((UUID) -> Void)? = nil
    /// Run expansion has separate state from an individual long message.
    /// The native run link must publish through SwiftUI to remeasure height.
    var expandedRuns: Set<UUID> = []
    var onToggleRun: ((UUID) -> Void)? = nil
    /// A tool row's underlined FILENAME was clicked. The document has always
    /// painted that filename as a link run, but this leaf renderer consumed the
    /// click ("file links aren't wired into this leaf renderer yet"), so the
    /// affordance looked live and did nothing -- the same class of bug as the
    /// un-expandable folds above (owner report 2026-09-06: "why can't i click
    /// on this link within the chat to open it"). Carries the PATH, not the id:
    /// updateNSView resolves id -> filePath where `messages` is in scope, so
    /// the call site matches the existing `openFile: (String) -> Void` action.
    var onOpenFile: ((String) -> Void)? = nil
    /// A tool image was double-clicked: open the ORIGINAL in Commandem's image
    /// pane, which zooms (owner report 2026-09-23: images "can't be double
    /// clicked to zoom").
    var onOpenImage: ((URL) -> Void)? = nil
    /// An option chip (single-select `option`, or multi-select `optionsend`)
    /// was tapped: load the chosen text into the composer to send or edit.
    ///
    /// THE FIX for "tapping a checkbox or Use N selected does nothing" in the
    /// settled document (owner report, 2026-10-12): `optionChips()` renders
    /// the same `commandem-chat://option(toggle|send)` links this leaf's
    /// sibling renderer (AppKitTranscriptView) already wires up, but this
    /// Coordinator's `clickedOnLink` never had a case for them -- they fell
    /// through to the catch-all "consume so it never leaks to the OS" return,
    /// which swallows the click with NO error, NO state change, NO rebuild.
    /// That is indistinguishable from a dead button, and it hits every
    /// options-multi message old enough to have scrolled past the live tail
    /// (so ANY resumed/historical conversation, which is exactly when a
    /// relaunch makes the gap visible). The checkbox TOGGLE itself
    /// (`optiontoggle`) needs no action -- it is pure `TranscriptDoc` state --
    /// but `optionsend`/`option` hand text to the composer, which only this
    /// pane-owned closure can do.
    var onCopyToComposer: ((String) -> Void)? = nil
    /// A multi-select block's checked set changed -- EVERY `optiontoggle`
    /// click, and the "Send N selected" tap (a re-affirming call, not a
    /// second write path; see `optionChips`'s trailer). Carries the FULL
    /// ordered selection for that one block, so the pane can live-merge it
    /// into the composer draft (OptionDraftMerge) instead of waiting for an
    /// explicit send. Owner, 2026-10-21: "i select multiple options but they
    /// don't populate or stack in chat."
    var onOptionsSelectionChanged: (([String]) -> Void)? = nil
    // Optional native history seam. Root owns controller/default-renderer wiring.
    // No pixel value or per-token state enters SwiftUI through these defaults.
    var historyViewport: ChatHistoryViewport? = nil
    var historyPublication: UInt64 = 0
    // Immutable presentation provenance captured alongside publication in the
    // parent view. Never default this from the current reusable viewport.
    var historyPresentation: UUID? = nil
    /// Actual native installation receipt, never a desired body snapshot.
    /// The adapter stores this without publishing SwiftUI state. A later owned
    /// native intent must still qualify current geometry/token/identities.
    var onInstalledHistoryDocument: (([CommandemChat.ChatMessage], Date?, Bool) -> Void)? = nil

    // A reading handoff preserves its installed fold policy when the native
    // renderer proof qualifies folded source membership.
    var historyUnfoldToolRuns: Bool = false
    // A fixed, admitted stability allowance, not a measured minimum. Its
    // private allocation receipt is separate from the installed text seal.
    var historyReadingReserve: ChatHistoryViewport.ReadingReserve? = nil
    var historyPagesInPlace = false
    // Declared only by the renderer owning the first scroll-content inset.
    var historyLeadingInset: CGFloat = 0
    /// The normal prefix continues in native live-tail rows. Whole/saved-reading documents retain
    /// their existing allocation; only a continued prefix excludes its empty terminal TextKit line.
    var continuesInLiveTail = false
    /// The message the Needs you pill sits on. nil clears it. The live tail
    /// paints its own pill when the message is not in this document.
    var needsYouMessage: UUID? = nil

    static func renderDeliveryAllowed(viewport: ChatHistoryViewport?, presentation: UUID?) -> Bool {
        guard let viewport else { return presentation == nil } // exact absent-seam legacy behavior
        return viewport.renderPresentationMatches(presentation)
    }

    private var style: TranscriptDoc.Style {
        mediaEpoch.root = mediaRoot
        return .chat(fontSizeName: fontSizeName, designName: fontDesignName, bubbleName: bubbleColorName,
              agentName: agentName, look: look, dark: colorScheme == .dark, accentName: accentName,
              foldSteps: !historyUnfoldToolRuns,
              longUserStyle: LongUserBubbleStyle(rawValue: longUserStyle) ?? .block,
              providerSeeds: providerPalette?.providerSeeds ?? .production)
            .inProject(rowActions?.projectRoot)
            .withMediaRoot(mediaRoot, epochMatters: TranscriptMedia.epochMatters(messages, root: mediaRoot))
    }

    /// Created only at this representable's actual write sites. A copied
    /// mapping, a render key, or caller-created equal ranges cannot issue one.
    @MainActor final class SourceProjectionInstallation {
        private(set) weak var owner: Coordinator?
        private(set) weak var view: NSTextView?
        private(set) weak var storage: NSTextStorage?
        let installationID = UUID()
        let projection: TranscriptDoc.SourceProjection
        let inputs: TranscriptDoc.HistoryRenderInputs
        let key: Int
        private let sealedBody: NSAttributedString
        let readingReserve: ChatHistoryViewport.ReadingReserve?
        let publication: UInt64
        private let leadingInset: CGFloat

        fileprivate init?(owner: Coordinator, view: NSTextView,
                          built: TranscriptDoc.BuiltDocument,
                          inputs: TranscriptDoc.HistoryRenderInputs, key: Int,
                          reserve: ChatHistoryViewport.ReadingReserve?, publication: UInt64,
                          leadingInset: CGFloat) {
            #if DEBUG
            owner.sourceProjectionBodyDifferenceForTesting = nil
            #endif
            func record(_ phase: String) {
                #if DEBUG
                owner.sourceProjectionInstallationPhaseForTesting = phase
                #endif
            }
            if let reserve {
                guard owner.historyViewport?.authorizes(reserve, view: view, owner: owner, publication: publication) == true else { return nil }
            }
            record("storage")
            guard let storage = view.textStorage else { return nil }
            record("readingBudget")
            guard (leadingInset == 0 || leadingInset == Space.md), leadingInset == owner.historyLeadingInset else { return nil }
            guard inputs.fitsNativeReadingBudget else { return nil }
            record("renderBinding")
            guard built.sourceProjection.matches(inputs), built.sourceProjection.isBoundedReadingDocument else { return nil }
            record("canonicalRendererRanges")
            guard built.sourceProjection.canonicalRanges(matching: owner.ranges) != nil else { return nil }
            #if DEBUG
            // Retain the observed raw-renderer/native attribute difference as
            // structural evidence; it is not a future body-comparison waiver.
            if let rendererSeal = ChatHistoryViewport.sealNativeBody(built.text) {
                owner.sourceProjectionBodyDifferenceForTesting = ChatHistoryViewport.nativeBodyComparisonForTesting(
                    rendererSeal, storage, builtText: built.text)
            }
            #endif
            record("rendererTextMatchesStorage")
            guard storage.length == built.sourceProjection.renderedLength,
                  storage.string == built.sourceProjection.renderedString else { return nil }
            record("nativeWriteBindingBeforeSeal")
            guard view.delegate === owner, !owner.dismantled, owner.key == key,
                  owner.lastStyle == inputs.style,
                  owner.historyMessageIDs == built.sourceProjection.allSourceIDs else { return nil }
            // NSTextStorage finalizes missing/font/paragraph attributes during
            // setAttributedString. Actual mounted controls observed unchanged
            // text/ranges but ten raw attribute differences for both folded
            // and expanded documents. Seal the actual post-write attributes,
            // retaining the original exact-body contract for every later use.
            record("sealInstalledBody")
            let sealing = ChatHistoryViewport.sealNativeBodyReporting(storage)
            guard let sealed = sealing.sealed else {
                // Name the refusal (attribute key and type), never a silent nil.
                record("sealInstalledBody refused: " + (sealing.rejection ?? "unknown"))
                return nil
            }
            record("nativeWriteBindingAfterSeal")
            guard view.textStorage === storage, view.delegate === owner, !owner.dismantled,
                  owner.key == key, owner.lastStyle == inputs.style,
                  owner.historyMessageIDs == built.sourceProjection.allSourceIDs,
                  built.sourceProjection.matches(inputs),
                  built.sourceProjection.canonicalRanges(matching: owner.ranges) != nil,
                  storage.length == built.sourceProjection.renderedLength,
                  storage.string == built.sourceProjection.renderedString,
                  reserve == nil || owner.historyViewport?.authorizes(reserve!, view: view, owner: owner, publication: publication) == true,
                  ChatHistoryViewport.nativeBodyMatches(sealed, storage) else { return nil }
            self.owner = owner; self.view = view; self.storage = storage
            projection = built.sourceProjection; self.inputs = inputs; self.key = key
            sealedBody = sealed
            self.readingReserve = reserve; self.publication = publication; self.leadingInset = leadingInset
            record("issued")
        }

        /// The text seal authenticates content; this separate receipt credits
        /// only space actually allocated by this representable's layout pass.
        func readingGeometry(view: NSTextView, document: NSView) -> (body: NSRect, reserveEnd: Double?, leadingStart: Double?)? {
            guard let owner, matches(view: view, owner: owner),
                  let scroll = view.enclosingScrollView, scroll.documentView === document else { return nil }
            let full = view.convert(view.bounds, to: document)
            // The declaration alone cannot credit a hole: require the exact
            // current native origin to equal the owned outer-document inset.
            let leadingStart = leadingInset == Space.md && full.minY == document.bounds.minY + leadingInset
                ? Double(document.bounds.minY) : nil
            guard let reserve = readingReserve else { return (full, nil, leadingStart) }
            guard owner.historyViewport?.authorizes(reserve, view: view, owner: owner, publication: publication) == true,
                  let allocation = owner.readingAllocation,
                  allocation.installation === self, allocation.reserve === reserve,
                  allocation.width == view.bounds.width,
                  allocation.bodyHeight.isFinite, allocation.bodyHeight > 0,
                  view.bounds.height == allocation.bodyHeight + reserve.height,
                  full.height == view.bounds.height,
                  full.maxY <= document.bounds.maxY else { return nil }
            let body = view.convert(NSRect(x: view.bounds.minX, y: view.bounds.minY,
                width: view.bounds.width, height: allocation.bodyHeight), to: document)
            guard body.minY == full.minY, body.maxY <= full.maxY,
                  full.maxY - body.maxY == reserve.height else { return nil }
            return (body, full.maxY, leadingStart)
        }

        #if DEBUG
        /// Passive comparison of this installation's exact retained seal with
        /// its own current native storage. No builder, layout, match issuance,
        /// proof mutation or raw text/attribute values enter the diagnostic.
        func installedBodyComparisonForTesting() -> [String: Any]? {
            guard let actual = view?.textStorage else { return nil }
            let difference = ChatHistoryViewport.nativeBodyComparisonForTesting(
                sealedBody, actual, builtText: sealedBody)
            // There is no separate raw-builder sample here; intentionally omit
            // that formatter's built-text fields rather than imply one exists.
            return ["sealed_length": difference.sealedLength, "actual_length": difference.actualLength,
                "strings_equal": difference.stringsEqual,
                "sealed_attribute_runs": difference.sealedAttributeRunCount,
                "actual_attribute_runs": difference.actualAttributeRunCount,
                "compared_segments": difference.comparedSegments, "mismatch_count": difference.mismatchCount,
                "mismatches": difference.mismatches.map {
                    ["key": $0.key, "sealed_type": $0.sealedType,
                     "actual_type": $0.actualType, "reason": $0.reason]
                }]
        }
        #endif

        func matches(view: NSTextView, owner: Coordinator) -> Bool {
            func refuses(_ phase: String) -> Bool {
                #if DEBUG
                owner.sourceProjectionMatchPhaseForTesting = phase
                #endif
                return false
            }
            if let readingReserve {
                guard owner.historyViewport?.authorizes(readingReserve, view: view, owner: owner,
                    publication: publication) == true else { return refuses("readingReserveBinding") }
            }
            guard self.owner === owner, leadingInset == owner.historyLeadingInset else { return refuses("ownerIdentity") }
            guard self.view === view else { return refuses("viewIdentity") }
            guard storage === view.textStorage else { return refuses("storageIdentity") }
            guard view.delegate === owner else { return refuses("delegateIdentity") }
            guard !owner.dismantled else { return refuses("dismantled") }
            guard owner.key == key else { return refuses("key") }
            guard owner.lastStyle == inputs.style else { return refuses("style") }
            guard owner.historyMessageIDs == projection.allSourceIDs else { return refuses("installedSourceIDs") }
            guard inputs.messages.map(\.id) == projection.allSourceIDs else { return refuses("inputSourceIDs") }
            guard owner.sourceProjectionInstallation === self else { return refuses("installationIdentity") }
            guard projection.matches(inputs) else { return refuses("renderBinding") }
            guard projection.canonicalRanges(matching: owner.ranges) != nil else { return refuses("canonicalRendererRanges") }
            guard view.textStorage.map({ ChatHistoryViewport.nativeBodyMatches(sealedBody, $0) }) == true else {
                return refuses("sealedBodyMatchesStorage")
            }
            #if DEBUG
            owner.sourceProjectionMatchPhaseForTesting = "matched"
            #endif
            return true
        }
    }

    @MainActor
    final class Coordinator: NSObject, NSTextViewDelegate {
        // Monotonic lifetime guard for already queued legacy anchor passes.
        // A retained old text view may still be attached after dismantle.
        private(set) var dismantled = false
        weak var historyViewport: ChatHistoryViewport?
        var historyMessageIDs: [UUID] = []
        #if DEBUG
        // Bounded content-free facts for the actual mounted write/receipt path.
        // No source text, UUID, key value, body attribute or account is retained.
        var sourceProjectionInstallationPhaseForTesting = "notAttempted"
        var sourceProjectionMatchPhaseForTesting = "notAttempted"
        var nativeInstallationPhaseForTesting = "notAttempted"
        var nativeDocumentMatchPhaseForTesting = "notAttempted"
        var sourceProjectionBodyDifferenceForTesting: ChatHistoryViewport.NativeBodyComparisonForTesting?
        // One bounded passive record at the original native write boundaries.
        // Keep the first refusal even when later updates replace the last stage.
        private var historyLastNativeWriteForTesting = "phase=notAttempted"
        private var historyFirstNativeWriteRefusalForTesting = "none"
        var historyNativeWriteForTesting: String {
            "last={" + historyLastNativeWriteForTesting + "} first={"
                + historyFirstNativeWriteRefusalForTesting + "}"
        }
        fileprivate func recordNativeWriteForTesting(_ phase: String, view: NSTextView,
                                                     desiredCount: Int, publication: UInt64,
                                                     refusal: Bool = false) {
            let record = "phase=\(phase) desired=\(desiredCount) installed=\(historyMessageIDs.count)"
                + " ranges=\(ranges.count) utf16=\(view.textStorage?.length ?? -1) pub=\(publication)"
            historyLastNativeWriteForTesting = record
            if refusal && historyFirstNativeWriteRefusalForTesting == "none" {
                historyFirstNativeWriteRefusalForTesting = record
            }
        }
        // HISTORY_CALLER_CONTEXT_DEBUG_ONLY
        // VIEW at the last existing write site only, not a content/storage-validity proof.
        weak var lastHistoryWriteSiteTextForTesting: NSTextView?
        func historyWriteSiteViewForTesting(_ tv: NSTextView) -> ChatHistoryViewport.ChronologyWriteSiteView {
            guard let previous = lastHistoryWriteSiteTextForTesting else { return .none }
            return previous === tv ? .same : .differentLive
        }
        #endif

        fileprivate struct ReadingAllocation {
            let installation: SourceProjectionInstallation
            let reserve: ChatHistoryViewport.ReadingReserve?
            let width: CGFloat
            let bodyHeight: CGFloat
        }
        fileprivate var readingAllocation: ReadingAllocation?
        fileprivate var measuredBodyHeight: CGFloat?
        #if DEBUG
        /// Opt-in per owned test coordinator, never a process-wide observer.
        var historyMeasurementForTesting: (([String: Any]) -> Void)?
        var historyBodyHeightForTesting: Double? { measuredBodyHeight.map { Double($0) } }
        var historyAllocatedReserveHeightForTesting: Double { readingAllocation?.reserve?.height ?? 0 }
        #endif
        private(set) var nativeInstallation: ChatHistoryViewport.NativeInstallation?
        private(set) var sourceProjectionInstallation: SourceProjectionInstallation?
        fileprivate var historyLeadingInset: CGFloat = 0

        fileprivate func installSourceProjection(_ built: TranscriptDoc.BuiltDocument,
                                                 view: NSTextView, inputs: TranscriptDoc.HistoryRenderInputs?,
                                                 reserve: ChatHistoryViewport.ReadingReserve?, publication: UInt64) {
            readingAllocation = nil
            sourceProjectionInstallation = inputs.flatMap {
                SourceProjectionInstallation(owner: self, view: view, built: built, inputs: $0, key: key, reserve: reserve, publication: publication, leadingInset: historyLeadingInset)
            }
        }

        func markDismantled() {
            dismantled = true; nativeInstallation = nil; sourceProjectionInstallation = nil
            readingAllocation = nil; measuredBodyHeight = nil
        }

        func discardNativeInstallation() { nativeInstallation = nil; sourceProjectionInstallation = nil }

        func finishHistoryInstallation(_ mutation: ChatHistoryViewport.Mutation?,
                                       publication: UInt64, viewport: ChatHistoryViewport?,
                                       view: NSTextView, inputs: TranscriptDoc.HistoryRenderInputs?) {
            guard let viewport, let inputs else { nativeInstallation = nil; return }
            nativeInstallation = viewport.didReplaceNative(mutation, publication: publication,
                view: view, owner: self, inputs: inputs, key: key)
        }

        @discardableResult
        func readoptHistoryIfNeeded(_ view: NSTextView, inputs: TranscriptDoc.HistoryRenderInputs,
                                    key: Int) -> Bool {
            guard !dismantled, let historyViewport, historyViewport.needsNativeReadoption else { return false }
            return historyViewport.readoptNativeInstallation(nativeInstallation, view: view,
                owner: self, inputs: inputs, key: key)
        }

        // The production schedule and lifecycle control use this exact gate.
        // Live absent-seam nil/nil behavior and nonnil native leases are unchanged.
        func legacyDeliveryGate(tv: NSTextView, captured: ChatHistoryViewport?,
                                lease: ChatHistoryViewport.LegacyDeliveryLease?) -> () -> Bool {
            { [weak tv, weak self] in
                guard tv != nil, let self, !self.dismantled else { return false }
                return ChatHistoryViewport.legacyDeliveryAllowed(captured: captured,
                    current: self.historyViewport, lease: lease)
            }
        }

        func connectHistory(_ tv: NSTextView, to viewport: ChatHistoryViewport?) {
            if historyViewport !== viewport {
                nativeInstallation = nil
                #if DEBUG
                // HISTORY_CALLER_CONTEXT_DEBUG_ONLY
                historyViewport?.recordDisconnectCallsiteForTesting(.coordinatorReassignment, callerDismantled: dismantled)
                #endif
                historyViewport?.disconnect(tv)
            }
            historyViewport = viewport
            viewport?.connect(tv, rowsNow: { [weak tv, weak self] in
                guard let tv, let self, let scroll = tv.enclosingScrollView,
                      let document = scroll.documentView else { return [] }
                guard let installation = self.sourceProjectionInstallation,
                      installation.matches(view: tv, owner: self),
                      let canonical = installation.projection.canonicalRanges(matching: self.ranges) else { return [] }
                return ReadingAnchor.docRows(tv: tv, ranges: canonical, document: document)
            }, idsNow: { [weak self] in self?.historyMessageIDs ?? [] },
            selectionIDsNow: { [weak tv, weak self] in
                guard let tv, let self else { return [] }
                return Set(self.ranges.compactMap { id, range in
                    tv.selectedRanges.contains(where: {
                        $0.rangeValue.length > 0 && NSIntersectionRange($0.rangeValue, range).length > 0
                    }) ? id : nil
                })
            }, sourceProjectionNow: { [weak self] in self?.sourceProjectionInstallation })
        }

        var key: Int = 0
        struct HeightKey: Hashable { let width: CGFloat; let continuesInLiveTail: Bool }
        var heights: [HeightKey: CGFloat] = [:]
        // Rebuilds the document in place (set each updateNSView). Used to
        // repaint the per-block copy control's checkmark without waiting on a
        // docKey change.
        var rebuild: (() -> Void)?
        // The CURRENT message id -> character range mapping (Mission 658
        // task 2): captured after every rebuild so the NEXT updateNSView
        // call can read the PRE-rebuild geometry (via ReadingAnchor.docRows)
        // before overwriting the text storage.
        var ranges: [UUID: NSRange] = [:]
        /// The settled document Needs you message. Paint-only.
        var needsYouMessage: UUID?

        /// Paint or clear the pill. The range compare skips a redraw when the
        /// marker did not move. A cleared pill sits above the message rect, so
        /// a change repaints the visible text view (same as the AppKit path).
        func applyNeedsYouMarker(on tv: NSTextView) {
            guard let blm = tv.layoutManager as? BubbleLayoutManager else { return }
            let range = needsYouMessage.flatMap { ranges[$0] }
            if range == nil { blm.needsYouActionRect = nil }
            guard blm.needsYouRange != range else { return }
            blm.needsYouRange = range
            tv.setNeedsDisplay(tv.visibleRect)
        }

        // The style this document was last built with. Compared (not just
        // hashed into `key`) so a reading-anchor capture fires ONLY for a
        // genuine style rebuild -- never for an ordinary content append/
        // update, which the existing follow-mode machinery already owns and
        // which this must not fight (e.g. mode .always deliberately jumps to
        // the bottom on an append while reading).
        var lastStyle: TranscriptDoc.Style?

        // Intercept the document's own links. WITHOUT this, NSTextView's default
        // handler hands a `commandem-chat://` URL to the OS, which has no app for
        // that scheme ("There is no application set to open the URL
        // commandem-chat://copyblock/0") -- the reported copy failure. Real
        // http/https links (return false) still open normally.
        var onToggleFold: ((UUID) -> Void)?
        var onToggleRun: ((UUID) -> Void)?
        /// Resolves a message id to its filePath and opens it (set each
        /// updateNSView, where `messages` is in scope).
        var onOpenFile: ((UUID) -> Void)?
        /// Opens an absolute Markdown file link. Unlike a tool-row link, its
        /// path is already carried by the URL rather than a message id.
        var onOpenPath: ((String) -> Void)?
        var onProjectRoots: (() -> [String])?
        /// An option chip was tapped (single-select load, or multi-select
        /// send). See TranscriptDocView.onCopyToComposer for why this exists.
        var onCopyToComposer: ((String) -> Void)?
        /// See TranscriptDocView.onOptionsSelectionChanged.
        var onOptionsSelectionChanged: (([String]) -> Void)?
        /// A note card's button (action, message id). Set each updateNSView, where `messages` is in scope.
        var onNoteAction: ((String, UUID) -> Bool)?
        /// A file reference in a note ("AppUpdateWatch.swift:140").
        var onOpenFileRef: ((String) -> Void)?
        var onRunInTerminal: ((String) -> Void)?
        /// "Open full table" (message id, table ordinal within that message).
        var onOpenTable: ((UUID, Int) -> Void)?
        /// Says why a link was refused (the pane's flash). nil in fixtures.
        var onFlash: ((String) -> Void)?
        /// A roadmap reference in prose ("mission 4"): the pane shows the Roadmap tab. It used to reach the
        /// OS as an unopenable `commandem-roadmap://` URL from this renderer.
        var onOpenRoadmapRef: ((TranscriptDoc.RoadmapRef) -> Void)?
        var onOpenSquadron: ((String) -> Bool)?

        /// Link help names the modifier clicks and the Open With menu. Appended
        /// at display time so the document build carries no extra attributes.
        func textView(_ textView: NSTextView, willDisplayToolTip tooltip: String,
                      forCharacterAt characterIndex: Int) -> String? {
            if let info = (textView as? TranscriptTextView)?.messageInfoTooltip(at: characterIndex) { return info }
            guard let tv = textView as? TranscriptTextView,
                  let help = LinkOpen.tooltip(forLinkAt: characterIndex, in: tv, resolve: tv.linkTargetResolver)
            else { return tooltip }
            return tooltip.isEmpty ? help : tooltip + "\n" + help
        }

        /// The sinks this document offers the shared link dispatch (TranscriptLinkRouter.clicked).
        var linkSinks: TranscriptLinkRouter.Sinks {
            .init(dismantled: dismantled, toggleRun: onToggleRun, toggleFold: onToggleFold,
                  openRoadmapRef: onOpenRoadmapRef, openSquadron: onOpenSquadron, openFile: onOpenFile,
                  openPath: onOpenPath, noteAction: onNoteAction, openFileRef: onOpenFileRef, openTable: onOpenTable,
                  runInTerminal: onRunInTerminal,
                  copyToComposer: onCopyToComposer, optionsSelectionChanged: onOptionsSelectionChanged,
                  rebuild: { [weak self] in self?.rebuild?() }, flash: onFlash,
                  projectRoots: onProjectRoots)
        }

        /// Every link click goes through the ONE dispatch the live tail's fragment host uses too. Without a
        /// delegate answer NSTextView hands a URL to the OS; this never returns false for a URL.
        func textView(_ tv: NSTextView, clickedOnLink link: Any, at charIndex: Int) -> Bool {
            if (tv as? TranscriptTextView)?.openMessageInfoLink(link, at: charIndex) == true { return true }
            return TranscriptLinkRouter.clicked(link, sinks: linkSinks)
        }
    }
    // The first update may precede mount. Reconnect through the actual native
    // mount lifecycle, not polling or an unbounded asynchronous retry.
    @MainActor
    // HoverTextView so this document can show the attention action on hover.
    // latestMessageText stays nil, so an empty selection Cmd-C is a no-op
    // here instead of clearing the pasteboard.
    final class HistoryMountTextView: HoverTextView {
        var onHistoryMount: (() -> Void)?
        override func viewDidMoveToWindow() { super.viewDidMoveToWindow(); onHistoryMount?() }
        override func viewDidMoveToSuperview() { super.viewDidMoveToSuperview(); onHistoryMount?() }
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    #if DEBUG
    /// See the note in sizeThatFits: the in-content layout-pass counter the
    /// convergence probe reads. Never compiled into release.
    nonisolated(unsafe) static var proposalCountForTesting = 0
    #endif

    func makeNSView(context: Context) -> NSTextView {
        // Explicit TextKit-1 stack: deterministic measurement via
        // layoutManager.usedRect (accessing .layoutManager on a default
        // view would flip it out of TextKit 2 anyway; being explicit keeps
        // the intent readable).
        let storage = NSTextStorage()
        let layout = BubbleLayoutManager()
        layout.bubbleRadius = ChatAppearancePrefs.bubbleRadius
        let container = TranscriptBubbleTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        // SwiftUI proposes the document width before it applies the new view
        // frame. Tracking that old frame can reset a narrower proposal during
        // ensureLayout and cache a zero height for a nonempty document.
        container.widthTracksTextView = false
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let tv = HistoryMountTextView(frame: .zero, textContainer: container)
        tv.onOpenChatAppearanceSettings = openChatAppearanceSettings
        tv.chatHistoryContextMenuRoutes = chatHistoryContextMenuRoutes
        let mountedViewport = historyViewport, mountedPresentation = historyPresentation
        tv.onHistoryMount = { [weak tv, weak coordinator = context.coordinator, weak mountedViewport] in
            guard let tv, let coordinator, !coordinator.dismantled,
                  Self.renderDeliveryAllowed(viewport: mountedViewport, presentation: mountedPresentation),
                  coordinator.historyViewport === mountedViewport else { return }
            #if DEBUG
            // HISTORY_CALLER_CONTEXT_DEBUG_ONLY
            coordinator.historyViewport?.recordConnectCallsiteForTesting(.nativeMount,
                callerDismantled: coordinator.dismantled,
                writeSiteView: coordinator.historyWriteSiteViewForTesting(tv))
            #endif
            coordinator.connectHistory(tv, to: mountedViewport)
        }
        tv.isEditable = false
        tv.isSelectable = true
        tv.drawsBackground = false
        // Every link run styles ITSELF in storage (foreground/underline, and
        // the copy controls a background chip). Neutralize NSTextView's default
        // link override -- which repaints link foreground blue + underlines it
        // -- to just the pointer cursor, so the copy-control CHIPS (white text
        // on an accent fill) render as authored instead of being recolored blue.
        // The other link runs (inline links, roadmap refs, per-message actions)
        // now carry their own explicit blue + underline, so they look unchanged.
        tv.linkTextAttributes = [.cursor: NSCursor.pointingHand]
        tv.delegate = context.coordinator // intercept commandem-chat:// links
        tv.textContainerInset = NSSize(width: 0, height: 0)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.autoresizingMask = []
        return tv
    }

    func updateNSView(_ tv: NSTextView, context: Context) {
        let _ = RenderWatch.tick("TranscriptDoc", context: renderContext)
        #if DEBUG
        context.coordinator.recordNativeWriteForTesting("updateEntered", view: tv,
            desiredCount: messages.count, publication: historyPublication)
        #endif
        #if DEBUG
        // HISTORY_CALLER_CONTEXT_DEBUG_ONLY
        historyViewport?.recordConnectCallsiteForTesting(.representableUpdate,
            callerDismantled: context.coordinator.dismantled,
            writeSiteView: context.coordinator.historyWriteSiteViewForTesting(tv))
        #endif
        guard !context.coordinator.dismantled,
              Self.renderDeliveryAllowed(viewport: historyViewport, presentation: historyPresentation) else {
            #if DEBUG
            context.coordinator.recordNativeWriteForTesting("renderPresentationRefused", view: tv,
                desiredCount: messages.count, publication: historyPublication, refusal: true)
            #endif
            return // retired caller cannot connect, revoke, or refuse the current presentation
        }
        // Refresh navigation even when the native body takes its equal-key
        // return. History publication and render-delivery guards stay above.
        (tv as? TranscriptTextView)?.onOpenChatAppearanceSettings = openChatAppearanceSettings
        (tv as? TranscriptTextView)?.chatHistoryContextMenuRoutes = chatHistoryContextMenuRoutes
        context.coordinator.connectHistory(tv, to: historyViewport)
        context.coordinator.historyLeadingInset = historyLeadingInset
        // The fold policy: expansion state only (no action lines -- style's
        // inlineActions stays false here). Built once and shared with the
        // copy-control rebuild so a mid-expansion copy doesn't collapse it.
        let policy = TranscriptDoc.ActionPolicy(
            canRetry: false,
            expanded: expanded, expandedTools: [], expandedRuns: expandedRuns)
        // Refresh the in-place rebuild closure every pass so the copy-control
        // flip repaints against the CURRENT messages/style (set before the
        // docKey guard so it's always current even on an early return).
        let msgs = messages, st = style, nm = newMarker
        let viewport = historyViewport, historySerial = historyPublication
        let renderedPresentation = historyPresentation
        // Keep the admission publication byte/key/layout stable while the
        // actual source read is pending; the same claim applies to its later page.
        let reserve = historyReadingReserve.flatMap {
            $0.permitsAllocation(at: historyPublication) ? $0 : nil
        }
        let installedHistoryDocument = onInstalledHistoryDocument
        context.coordinator.rebuild = { [weak tv, weak coordinator = context.coordinator, weak viewport] in
            guard let tv, let coordinator else { return }
            #if DEBUG
            coordinator.recordNativeWriteForTesting("copyRebuildEntered", view: tv,
                desiredCount: msgs.count, publication: historySerial)
            #endif
            guard !coordinator.dismantled, coordinator.historyViewport === viewport,
                  Self.renderDeliveryAllowed(viewport: viewport, presentation: renderedPresentation) else {
                #if DEBUG
                coordinator.recordNativeWriteForTesting("copyRenderPresentationRefused", view: tv,
                    desiredCount: msgs.count, publication: historySerial, refusal: true)
                #endif
                return // no rejection callback may target the newer shared handle
            }
            let mutation: ChatHistoryViewport.Mutation?
            do { mutation = try viewport?.willReplace(nextIDs: msgs.map(\.id), nextPublication: historySerial,
                                                      expectedPresentation: renderedPresentation) }
            catch {
                #if DEBUG
                let phase = (error as? ChatHistoryViewport.Failure).map { String(describing: $0) } ?? "unexpectedError"
                coordinator.recordNativeWriteForTesting("copyWillReplaceRefused." + phase, view: tv,
                    desiredCount: msgs.count, publication: historySerial, refusal: true)
                #endif
                guard Self.renderDeliveryAllowed(viewport: viewport, presentation: renderedPresentation) else { return }
                viewport?.rejectPublication(error as? ChatHistoryViewport.Failure ?? .geometry, publication: historySerial)
                return
            }
            let inputs = viewport.map { _ in
                TranscriptDoc.HistoryRenderInputs(messages: msgs, style: st, marker: nm, policy: policy)
            }
            let built = TranscriptDoc.buildWithRanges(msgs, style: st, newMarker: nm, policy: policy)
            coordinator.discardNativeInstallation()
            tv.textStorage?.setAttributedString(built.text)
            (tv.layoutManager as? BubbleLayoutManager)?.transcriptPaintRole = "body"
            (tv.layoutManager as? BubbleLayoutManager)?.transcriptPaintSourceCount = built.text.length > 0 ? msgs.count : 0
            coordinator.ranges = built.ranges
            coordinator.historyMessageIDs = msgs.map(\.id)
            coordinator.applyNeedsYouMarker(on: tv)
            #if DEBUG
            coordinator.recordNativeWriteForTesting("copyBodyWritten", view: tv,
                desiredCount: msgs.count, publication: historySerial)
            #endif
            coordinator.installSourceProjection(built, view: tv, inputs: inputs,
                reserve: reserve, publication: historySerial)
            #if DEBUG
            // HISTORY_CALLER_CONTEXT_DEBUG_ONLY
            coordinator.lastHistoryWriteSiteTextForTesting = tv
            #endif
            AutoScrollLiveProbe.registerReaderDocument(tv, ranges: built.ranges)
            coordinator.finishHistoryInstallation(mutation, publication: historySerial,
                viewport: viewport, view: tv, inputs: inputs)
            installedHistoryDocument?(msgs, nm, st.foldSteps)
        }
        context.coordinator.onToggleFold = onToggleFold
        context.coordinator.onToggleRun = onToggleRun
        context.coordinator.onCopyToComposer = onCopyToComposer
        context.coordinator.onOptionsSelectionChanged = onOptionsSelectionChanged
        // Resolve id -> filePath HERE (msgs is in scope) so the call site keeps
        // the same (String) -> Void shape the hover bar's openFile already uses.
        let openCB = onOpenFile
        context.coordinator.onOpenPath = openCB
        let route = linkOpenRoute ?? rowActions?.linkRoute
        context.coordinator.onProjectRoots = route?.ownProjectRoots
        (tv as? TranscriptTextView)?.onOpenImage = onOpenImage
        (tv as? TranscriptTextView)?.linkOpenRoute = route
        (tv as? TranscriptTextView)?.linkTargetResolver = LinkOpen.toolRowResolver(messages: msgs, route: route)
        context.coordinator.onOpenFile = { id in
            guard let m = msgs.first(where: { $0.id == id }), !m.filePath.isEmpty else { return }
            openCB?(m.filePath)
        }
        let noteActions = rowActions
        (tv as? TranscriptTextView)?.infoMessages = { msgs }
        (tv as? TranscriptTextView)?.infoRecorded = noteActions?.recordedMessageInfo
        (tv as? TranscriptTextView)?.infoLiveTranscript = noteActions?.messageInfoTranscript
        context.coordinator.onFlash = noteActions?.flash
        context.coordinator.onOpenRoadmapRef = noteActions?.openRoadmapRef
        context.coordinator.onOpenSquadron = noteActions?.openSquadron
        context.coordinator.onNoteAction = { action, id in
            guard let noteActions, let m = msgs.first(where: { $0.id == id }) else { return false }
            return OperatorNoteCard.perform(action, message: m, actions: noteActions)
        }
        context.coordinator.onOpenFileRef = { ref in
            // ONE opener (NoteFileRefs.open, through the pane): it checks the project boundary. A host
            // without it opens nothing rather than a path it cannot check.
            noteActions?.openFileRef?(ref)
        }
        context.coordinator.onRunInTerminal = noteActions?.runInTerminal
        context.coordinator.onOpenTable = { id, ordinal in
            guard let m = msgs.first(where: { $0.id == id }),
                  let table = TranscriptDoc.tableAt(m.text, ordinal: ordinal) else { return }
            FullTableWindow.show(table: table)
        }
        context.coordinator.needsYouMessage = needsYouMessage
        if let hover = tv as? HoverTextView {
            let flagged = needsYouMessage
            let attention = noteActions?.attentionFeedback
            hover.barSpecProvider = { id in
                guard let attention,
                      let m = msgs.first(where: { $0.id == id }),
                      let item = ChatMessageMenu.attentionBarItem(role: m.role, flagged: flagged == id, wired: true)
                else { return nil }
                return HoverBarSpec(id: id, items: [item], stamp: nil)
            }
            hover.onBarAction = { action, id in
                guard let attention, let m = msgs.first(where: { $0.id == id }) else { return }
                switch action {
                case ChatMessageMenu.notForMeActionID: attention(.falseFlag, m)
                case ChatMessageMenu.missedAskActionID: attention(.missedAsk, m)
                default: break
                }
            }
            hover.onNeedsYouNotForMe = {
                guard let attention, let id = flagged, let m = msgs.first(where: { $0.id == id }) else { return }
                attention(.falseFlag, m)
            }
        }
        // Fold the expansion set into the key: an expand/collapse must rebuild
        // (and re-measure -- heights cleared) even though messages/style/marker
        // are unchanged.
        var key = TranscriptDoc.docKey(messages, style: style, newMarker: newMarker)
        if historyLeadingInset == Space.md { key ^= 0x612 }
        key = key &* 31 &+ expanded.hashValue
        key = key &* 31 &+ expandedRuns.hashValue
        if let historyViewport {
            key = key &* 31 &+ ObjectIdentifier(historyViewport).hashValue
            key = key &* 31 &+ Int(truncatingIfNeeded: historyPublication)
            key = key &* 31 &+ (historyPresentation?.hashValue ?? 0)
        }
        key = key &* 31 &+ (reserve.map { ObjectIdentifier($0).hashValue } ?? 0)
        guard context.coordinator.key != key else {
            #if DEBUG
            context.coordinator.recordNativeWriteForTesting("equalKeyReturn", view: tv,
                desiredCount: messages.count, publication: historyPublication)
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            historyViewport?.recordTranscriptEqualKeyReturnForTesting(
                callerDismantled: context.coordinator.dismantled,
                writeSiteView: context.coordinator.historyWriteSiteViewForTesting(tv))
            #endif
            if historyViewport?.needsNativeReadoption == true {
                let inputs = TranscriptDoc.HistoryRenderInputs(messages: messages, style: style,
                    marker: newMarker, policy: policy)
                context.coordinator.readoptHistoryIfNeeded(tv, inputs: inputs, key: key)
            }
            context.coordinator.applyNeedsYouMarker(on: tv)
            return
        }
        let historyMutation: ChatHistoryViewport.Mutation?
        do {
            historyMutation = try historyViewport?.willReplace(nextIDs: messages.map(\.id),
                nextPublication: historyPublication, expectedPresentation: renderedPresentation)
        } catch {
            #if DEBUG
            let phase = (error as? ChatHistoryViewport.Failure).map { String(describing: $0) } ?? "unexpectedError"
            context.coordinator.recordNativeWriteForTesting("willReplaceRefused." + phase, view: tv,
                desiredCount: messages.count, publication: historyPublication, refusal: true)
            #endif
            guard Self.renderDeliveryAllowed(viewport: historyViewport, presentation: renderedPresentation) else { return }
            historyViewport?.rejectPublication(error as? ChatHistoryViewport.Failure ?? .geometry, publication: historyPublication)
            return // OLD native storage/ranges/key stay installed on refusal.
        }
        let historyOwnsAnchor = historyViewport?.ownsHistoryAnchor == true
        // Mission 658 task 2: a genuine STYLE rebuild (not an ordinary
        // content append/update -- see Coordinator.lastStyle) is about to
        // replace every row's attributes, including every row ABOVE a
        // reader who is not pinned to the bottom. Capture which message sat
        // at the top of the viewport, and how far below the viewport's top
        // it sat, using the CURRENT (pre-rebuild) ranges/geometry -- the one
        // moment old and new content are both reachable without a race.
        //
        // Resolved via `tv.enclosingScrollView` (synchronous, walks the
        // CURRENT superview chain), not the `FallbackScrollHandle` task 1's
        // `reassertBottom` uses: that handle is populated by
        // `EnclosingScrollViewReader` through a `DispatchQueue.main.async`
        // hop off the "chatBottom" sentinel's OWN mount/update, so reading
        // it exactly at THIS call site can still see `nil` -- measured via
        // the acceptance script's own trace at the real style-change moment
        // ("appearance rebuild moved the reader", handle.scroll == nil at
        // capture time even though the real NSScrollView existed and
        // `tv.enclosingScrollView` resolves it immediately).
        //
        // Gated on the REAL scroll position (FallbackScrollConverge.
        // isAtBottom), not the SwiftUI `atBottom` @State: that state is
        // deliberately debounced against thrashing ("refusing reversals
        // that arrive too fast" -- ChatTranscriptView's own comment on
        // setAtBottom), so it can still read latched-true for up to ~100ms
        // after a real scroll-up.
        let coordinator = context.coordinator
        (tv.layoutManager as? BubbleLayoutManager)?.bubbleVerticalPad = 5 * style.densityScale
        (tv.textContainer as? TranscriptBubbleTextContainer)?.lane = style.rowLook.lane
        let styleChanged = coordinator.lastStyle != nil && coordinator.lastStyle != style
        let anchor: TranscriptReaderOracle.Anchor? = {
            guard !historyOwnsAnchor, styleChanged, !coordinator.ranges.isEmpty,
                  let scroll = tv.enclosingScrollView, let document = scroll.documentView,
                  !FallbackScrollConverge.isAtBottom(scroll)
            else { return nil }
            let rows = ReadingAnchor.docRows(tv: tv, ranges: coordinator.ranges, document: document)
            return ReadingAnchor.capture(rows: rows, scroll: scroll)
        }()
        coordinator.key = key
        coordinator.lastStyle = style
        coordinator.heights = [:]
        let inputs = historyViewport.map { _ in
            TranscriptDoc.HistoryRenderInputs(messages: messages, style: style, marker: newMarker, policy: policy)
        }
        let built = TranscriptDoc.buildWithRanges(messages, style: style, newMarker: newMarker, policy: policy)
        coordinator.discardNativeInstallation()
        // During reading, SwiftUI owns the height from sizeThatFits, including
        // the admitted scroll reserve. A TextKit edit can otherwise shrink the
        // view to its body height when the surrounding proposal stays equal.
        let resizable = reserve == nil || !historyPagesInPlace
        if tv.isVerticallyResizable != resizable { tv.isVerticallyResizable = resizable }
        tv.textStorage?.setAttributedString(built.text)
        (tv.layoutManager as? BubbleLayoutManager)?.transcriptPaintRole = "body"
        (tv.layoutManager as? BubbleLayoutManager)?.transcriptPaintSourceCount = built.text.length > 0 ? messages.count : 0
        coordinator.ranges = built.ranges
        coordinator.historyMessageIDs = messages.map(\.id)
        coordinator.applyNeedsYouMarker(on: tv)
        #if DEBUG
        coordinator.recordNativeWriteForTesting("bodyWritten", view: tv,
            desiredCount: messages.count, publication: historyPublication)
        #endif
        coordinator.installSourceProjection(built, view: tv, inputs: inputs,
            reserve: reserve, publication: historyPublication)
        #if DEBUG
        // HISTORY_CALLER_CONTEXT_DEBUG_ONLY
        coordinator.lastHistoryWriteSiteTextForTesting = tv
        #endif
        AutoScrollLiveProbe.registerReaderDocument(tv, ranges: built.ranges)
        coordinator.finishHistoryInstallation(historyMutation, publication: historyPublication,
            viewport: historyViewport, view: tv, inputs: inputs)
        onInstalledHistoryDocument?(messages, newMarker, style.foldSteps)
        if let anchor {
            let legacyViewport = historyViewport
            let legacyLease = legacyViewport?.legacyDeliveryLease()
            ReadingAnchor.schedule(anchor, resolveScroll: { [weak tv] in tv?.enclosingScrollView },
                isDeliverable: coordinator.legacyDeliveryGate(tv: tv, captured: legacyViewport, lease: legacyLease),
                rowsNow: { [weak tv, weak coordinator] in
                    guard let tv, let coordinator, let scroll = tv.enclosingScrollView,
                          let document = scroll.documentView else { return [] }
                    return ReadingAnchor.docRows(tv: tv, ranges: coordinator.ranges, document: document)
                })
        }
    }

    static func dismantleNSView(_ tv: NSTextView, coordinator: Coordinator) {
        coordinator.markDismantled() // FIRST: invalidate all queued legacy passes
        (tv as? TranscriptTextView)?.onOpenChatAppearanceSettings = nil
        (tv as? TranscriptTextView)?.chatHistoryContextMenuRoutes = nil
        (tv as? HistoryMountTextView)?.onHistoryMount = nil
        #if DEBUG
        // HISTORY_CALLER_CONTEXT_DEBUG_ONLY
        coordinator.historyViewport?.recordDisconnectCallsiteForTesting(.representableDismantle,
            callerDismantled: coordinator.dismantled)
        #endif
        coordinator.historyViewport?.disconnect(tv)
        coordinator.historyViewport = nil
        coordinator.rebuild = nil
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView tv: NSTextView,
                      context: Context) -> CGSize? {
        defer { (tv.layoutManager as? BubbleLayoutManager)?.transcriptPaintLayoutAt = ProcessInfo.processInfo.systemUptime }
        let layout = RenderWatch.beginLayout(renderContext)
        defer { RenderWatch.endLayout(layout) }
        RenderWatch.LayoutPassBeacon.tick()
        RenderWatch.SubBeacons.tick(.doc) // wedge-41 sub-region attribution
        defer { RenderWatch.SubBeacons.done(.doc) } // entries>exits = inside a pass
        #if DEBUG
        // Convergence instrument (ConvergenceProbeTests): the doc sits INSIDE
        // the transcript's scroll content, so it is proposed on every content
        // layout pass -- body-eval counters structurally cannot see
        // pure-layout iterations (the field wedges are views=none), and an
        // outer .background probe is never re-proposed because the scroll
        // container's OUTER frame is constant. This counter is the in-content
        // layout-pass signal.
        Self.proposalCountForTesting += 1
        #endif
        guard let w = proposal.width, w > 0, w.isFinite else { return nil }
        let coordinator = context.coordinator
        guard let container = tv.textContainer, let lm = tv.layoutManager else { return nil }
        #if DEBUG
        let trace = coordinator.historyMeasurementForTesting
        var cacheHit = false
        var measuredUsedRect: NSRect?
        var containerBefore: NSSize?
        if trace != nil { containerBefore = container.size }
        #endif
        // The cache key and TextKit layout must use the same width, including
        // a cached width reached after measuring a different proposal.
        let desiredContainer = NSSize(width: w, height: .greatestFiniteMagnitude)
        let containerChanged = container.size != desiredContainer
        if containerChanged { container.size = desiredContainer }
        let h: CGFloat
        let heightKey = Coordinator.HeightKey(width: w, continuesInLiveTail: continuesInLiveTail)
        if let cached = coordinator.heights[heightKey] {
            h = cached
            if containerChanged { lm.ensureLayout(for: container) }
            #if DEBUG
            cacheHit = true
            #endif
        } else {
            lm.ensureLayout(for: container)
            let used = lm.usedRect(for: container)
            if continuesInLiveTail {
                let nativeBottom = lm.numberOfGlyphs > 0 && lm.extraLineFragmentRect.height > 0
                    ? lm.lineFragmentRect(forGlyphAt: lm.numberOfGlyphs - 1, effectiveRange: nil).maxY : used.height
                // Preserve native paint room below the last bubble, while the caller takes that room
                // back out of the slot. Reuse the installed style; measurement adds no preference reads.
                let density = coordinator.lastStyle?.densityScale ?? 1
                h = ceil(nativeBottom) + ceil(TranscriptFragmentHost.bottomRoom(density: density))
            } else {
                h = ceil(used.height)
            }
            #if DEBUG
            if trace != nil { measuredUsedRect = used }
            #endif
            coordinator.heights[heightKey] = h // intrinsic body only; never accumulate reserve
        }
        coordinator.measuredBodyHeight = h
        var extra: CGFloat = 0
        if let installation = coordinator.sourceProjectionInstallation {
            let reserve = installation.readingReserve
            if let reserve, historyViewport?.authorizes(reserve, view: tv, owner: coordinator,
                publication: installation.publication) == true { extra = reserve.height }
            coordinator.readingAllocation = .init(installation: installation,
                reserve: extra > 0 ? reserve : nil, width: w, bodyHeight: h)
        }
        #if DEBUG
        if let trace {
            func finite(_ value: CGFloat) -> Any { value.isFinite ? Double(value) as Any : NSNull() }
            func rect(_ value: NSRect) -> [Any] {
                [finite(value.minX), finite(value.minY), finite(value.width), finite(value.height)]
            }
            func size(_ value: NSSize) -> [Any] { [finite(value.width), finite(value.height)] }
            var firstCharacter = 0, firstGlyph = 0
            tv.layoutManager?.getFirstUnlaidCharacterIndex(&firstCharacter, glyphIndex: &firstGlyph)
            var record: [String: Any] = ["cache_hit": cacheHit, "proposal_width": finite(w),
                "body_height": finite(h), "credited_reserve_height": finite(extra), "returned_height": finite(h + extra),
                "storage_length": tv.textStorage?.length ?? -1,
                "first_unlaid_character": firstCharacter, "first_unlaid_glyph": firstGlyph,
                "view_frame": rect(tv.frame), "view_bounds": rect(tv.bounds),
                "view_owned_coordinator": tv.delegate === coordinator,
                "representable_publication": historyPublication,
                "source_publication": coordinator.sourceProjectionInstallation.map { String($0.publication) } ?? "nil",
                "source_key_matches_owner": coordinator.sourceProjectionInstallation.map { $0.key == coordinator.key } ?? false,
                "source_install_phase": coordinator.sourceProjectionInstallationPhaseForTesting,
                "source_match_phase": coordinator.sourceProjectionMatchPhaseForTesting,
                "installed_source_count": coordinator.historyMessageIDs.count,
                "native_write": coordinator.historyNativeWriteForTesting]
            if let measuredUsedRect {
                record["fresh_used_rect"] = rect(measuredUsedRect)
                // Already generated by the original ensureLayout above. Cache
                // hits do not query numberOfGlyphs or trigger another layout.
                record["fresh_layout_glyph_count"] = tv.layoutManager?.numberOfGlyphs ?? -1
            }
            if let containerBefore { record["container_before"] = size(containerBefore) }
            if let container = tv.textContainer {
                record["container_after"] = size(container.size)
                record["container_width_tracks_view"] = container.widthTracksTextView
                record["container_height_tracks_view"] = container.heightTracksTextView
            }
            trace(record) // after the original cache/allocation calculation
        }
        #endif
        return CGSize(width: w, height: h + extra)
    }
}

/// Width is a TextKit layout concern, not a stored-history render input.
/// The same cached attributed document therefore reflows on pane resize without
/// rebuilding the source projection or introducing per-message views.
final class TranscriptBubbleTextContainer: NSTextContainer {
    /// The pane-relative width rule, shared with the live rows
    /// (TranscriptLane). The default look reproduces the original rule.
    static func maximumTextWidth(for pane: CGFloat) -> CGFloat {
        TranscriptLane.maximumTextWidth(pane: pane, measure: 0)
    }

    /// The look's lane settings: set by the owning view from its Style. The
    /// default (no measure, not centred) draws exactly as before.
    var lane = TranscriptLane.Look()

    /// The column this container's text is confined to.
    var column: TranscriptLane.Column { TranscriptLane.column(pane: size.width, look: lane) }

    override func lineFragmentRect(forProposedRect proposedRect: NSRect,
        at characterIndex: Int, writingDirection baseWritingDirection: NSWritingDirection,
        remaining remainingRect: UnsafeMutablePointer<NSRect>?) -> NSRect {
        guard size.width.isFinite, size.width > 24 else {
            return super.lineFragmentRect(forProposedRect: proposedRect, at: characterIndex,
                writingDirection: baseWritingDirection, remaining: remainingRect)
        }
        let bubble = layoutManager?.textStorage.flatMap { storage -> BubbleDecoration? in
            characterIndex < storage.length
                ? storage.attribute(TranscriptDoc.bubbleAttr, at: characterIndex, effectiveRange: nil) as? BubbleDecoration
                : nil
        }
        let laneRect: NSRect
        // A table reflows to the pane. The bubble lane hugs the message's text and is capped by the 78%
        // reading measure, which stopped a wrapped table at ~545pt of a 700pt pane. Table lines (and only
        // those) take the whole column; their own margins inset them from its edges.
        if let bubble, bubble.intrinsicTextWidth != nil, let storage = layoutManager?.textStorage,
           characterIndex < storage.length,
           let ps = storage.attribute(.paragraphStyle, at: characterIndex, effectiveRange: nil) as? NSParagraphStyle,
           !ps.textBlocks.isEmpty {
            let c = column
            laneRect = NSRect(x: c.x, y: proposedRect.minY, width: c.width, height: proposedRect.height)
        } else if let bubble, let intrinsic = bubble.intrinsicTextWidth {
            let l = TranscriptLane.bubbleLane(pane: size.width, look: lane, isUser: bubble.isUser, intrinsic: intrinsic)
            laneRect = NSRect(x: l.x, y: proposedRect.minY, width: l.width, height: proposedRect.height)
        } else if !lane.isDefault {
            // Text with no bubble (headers, tool lines, document-style turns)
            // sits in the column too, so a measure applies to the whole page.
            let c = column
            laneRect = NSRect(x: c.x, y: proposedRect.minY, width: c.width, height: proposedRect.height)
        } else {
            // Default look, nothing to confine: the original early exit.
            return super.lineFragmentRect(forProposedRect: proposedRect, at: characterIndex,
                writingDirection: baseWritingDirection, remaining: remainingRect)
        }
        let proposed = proposedRect.intersection(laneRect)
        return super.lineFragmentRect(forProposedRect: proposed.width > 0 ? proposed : proposedRect,
            at: characterIndex, writingDirection: baseWritingDirection, remaining: remainingRect)
    }
}
