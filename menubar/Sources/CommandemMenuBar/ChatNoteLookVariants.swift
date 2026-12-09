import AppKit
import Foundation

// Notes between agents, thinking runs and saved steps in the chat look
// (Mission "Agent notes and thinking runs fit the chat look", m-dadba5c0).
//
// TRIGGER: owner report 2026-11-13 with a capture: an agent-to-agent NOTE rendered as plain body text
// with a grey avatar and two small underlined links, and a run of eight "Thinking" blocks each with its
// own tiny header, none of it tied to the themed chat around it.
// EVIDENCE: OperatorNoteCard.operatorNoteFragment drew its header in labelColor / tertiaryLabelColor and
// its body with an empty-fill decoration; the "thinking" case printed a 10pt tertiary header per row and
// only LIVE adjacent rows folded (liveThinkingRunHeads), so restored rows stacked.
// DECISION (owner, 2026-11-13, after the contact sheet of three note and two thinking variants): notes are
// "Dispatch, with rounded corners and bubble width" (`NoteLookVariant.shipped`); live and restored thinking
// is the Timeline and saved steps are the Collapsed list expanding in place (`ThinkLookVariant.shipped`).
// Both are the DEFAULT in every build. `.today` is the previous look, kept for baselines, probes and the
// tests of the reader-window route; the other cases are the sheet's variants, reachable only in a debug
// build through COMMANDEM_NOTE_LOOK / COMMANDEM_THINK_LOOK or a test setting the static.
// RULES KEPT: everything is attributes and drawing inside the ONE document (no row views); every
// decoration and attachment type is one the history seal admits (ChatHistoryViewport.sealNativeBody:
// BubbleDecoration, BlockDecoration, BandDecoration, and the NoteAvatarAttachment a note header carries,
// admitted by exact type); every colour is a palette token solved with `legible` against the surface it sits on;
// nothing changes what is sent or stored; every arbitrary-length string has a render cap (NoteLookCaps).

enum NoteLookVariant: String, CaseIterable {
    /// Today's note card.
    case today
    /// N1: drawn like a message from that lane in the current look.
    case message
    /// N2: a distinct card with a tinted rule in the sender's hue.
    case card
    /// N3: status notes collapse to one banner line; note and handoff kinds get the card.
    case dispatch
    /// The owner's choice (2026-11-13): Dispatch, with the chat's bubble radius, width and leading inset,
    /// a rounded accent and one wrapping header in a hanging 30pt-avatar layout. The default.
    case shipped
}

enum ThinkLookVariant: String, CaseIterable {
    /// The pre-2026-11-13 look (one header per row; saved runs open the reader window). Kept for baselines and probes.
    case today
    /// The look the owner chose (2026-11-13): live and restored thinking as T2 Timeline; saved steps and
    /// saved reasoning as T1 Collapsed, expanding in place. The default.
    case shipped
    /// T1: a run of thinking blocks is ONE disclosure line; open it for one list.
    case collapsed
    /// T2: one block with a vertical hairline and step dots; the latest step is emphasised.
    case timeline
}

/// The only switch. Not a preference: nothing reads or writes UserDefaults.
enum HarnessLookSwitch {
    /// How the live tail draws an ordinary message body: through the document builder (the default), or
    /// with the row's own SwiftUI markdown (the pre-2026-11-13 look, kept for the probe's baseline arm and
    /// reachable only in a debug build through COMMANDEM_TAIL_BODIES=rows or a test setting the static).
    enum TailBodies: String { case document, rows }
    nonisolated(unsafe) static var tailBodies: TailBodies = {
        #if DEBUG
        return TailBodies(rawValue: ProcessInfo.processInfo.environment["COMMANDEM_TAIL_BODIES"] ?? "") ?? .document
        #else
        return .document
        #endif
    }()
    /// Harness only: draw every run as expanded (for the contact sheet's expanded states).
    nonisolated(unsafe) static var expandAllRuns = false
    /// Harness only: draw every note opened (the snapshot of an expanded note; the app's own expansion
    /// state lives in the transcript view, which a render cannot click).
    nonisolated(unsafe) static var expandAllNotes = false
    nonisolated(unsafe) static var note: NoteLookVariant = {
        #if DEBUG
        return NoteLookVariant(rawValue: ProcessInfo.processInfo.environment["COMMANDEM_NOTE_LOOK"] ?? "") ?? .shipped
        #else
        return .shipped
        #endif
    }()
    nonisolated(unsafe) static var think: ThinkLookVariant = {
        #if DEBUG
        return ThinkLookVariant(rawValue: ProcessInfo.processInfo.environment["COMMANDEM_THINK_LOOK"] ?? "") ?? .shipped
        #else
        return .shipped
        #endif
    }()
}

/// The kind of a note. The wire carries no kind today, so it is read from a LEADING label in the body
/// ("Handoff: ..." / "Status: ..."). The parse is deliberately tolerant of how agents actually write the
/// label (case, "Hand-off", "Status update", bold or heading markers around it) and deliberately strict
/// about position: only the first thing in the note, only when a colon follows, only when a body follows.
/// Anything else is an ordinary note with its text untouched. An additive wire field should replace this.
enum OperatorNoteKind: String, CaseIterable {
    case note, handoff, status

    private static let label: NSRegularExpression = {
        // markers, the label, markers, a colon, markers: "**Handoff:** x", "## Status update: x", "_hand-off_: x"
        try! NSRegularExpression(
            pattern: #"^\s*(?:[*_#>]+\s*)*(hand[ -]?off|status(?:\s+update)?)\s*[*_]*\s*:\s*[*_]*\s*"#,
            options: [.caseInsensitive])
    }()

    static func classify(_ message: String) -> (kind: OperatorNoteKind, body: String) {
        // The label is short: never scan a long note for it.
        let head = String(message.prefix(64))
        let ns = head as NSString
        guard let match = label.firstMatch(in: head, range: NSRange(location: 0, length: ns.length)),
              match.numberOfRanges > 1 else { return (.note, message) }
        let word = ns.substring(with: match.range(at: 1)).lowercased()
        let rest = message.dropFirst(ns.substring(with: match.range).count)
        guard rest.contains(where: { !$0.isWhitespace }) else { return (.note, message) }
        return (word.hasPrefix("hand") ? .handoff : .status, rest.prefix(1).uppercased() + rest.dropFirst())
    }
}

/// Content caps for the note variants. A read cap is not a render cap: these are render caps, much
/// tighter than the message fold (6000 chars) because a note is a short message between lanes.
enum NoteLookCaps {
    static let foldChars = 700
    /// A note folds after about eight lines (owner, 2026-11-13).
    static let foldLines = 8
    /// What "Show full note" draws at most; the rest is named and stays on the clipboard.
    static let expandedChars = 6000
    /// The banner shows at most this many characters of a status note's first sentence.
    static let bannerChars = 96
    /// Thinking steps drawn when a run is open, newest last; older steps are named by "N more".
    static let openSteps = 12
    /// Thinking steps drawn by the timeline before it is opened.
    static let timelineClosedSteps = 3
    /// One step's text, in characters.
    static let stepChars = 160
    /// Saved records drawn inline when a saved run is expanded; the rest go to the reader window.
    static let savedInlineRecords = 20
    /// The whole inline block of an expanded saved run, in UTF-16 units: header, list and reader link.
    /// It must fit what a folded run is charged in the reading budget (see `savedInlineFragment`).
    static let savedInlineChars = 960
    /// Room kept for the reader link under the list.
    static let savedInlineTailChars = 48
    /// Lines of one saved reasoning record drawn inline.
    static let savedReasoningLines = 2
    /// Lines of one timeline step: before the run is opened, and once it is.
    static let stepLines = 3
    static let openStepLines = 8
    /// The LATEST step of a closed run, and every step of an opened one, in characters. This is the
    /// document's existing thinking preview cap (TranscriptDoc.thinkingPreviewCap, 1,200): it was raised to
    /// that so a real Codex reasoning summary (measured median 440 to 550 characters, max about 1,670) shows
    /// whole instead of as a preview, and the Timeline must not bring that cut back. Earlier steps of a
    /// closed run are context and keep the short `stepChars` line. Explicit expansion shows the stored
    /// update within the `thinkScanChars` source budget, naming any text left outside it.
    static let readStepChars = 1200
    /// Steps drawn after "N earlier steps" is opened; older ones are named, not drawn.
    static let allSteps = 60
    /// Maximum UTF-8 bytes of one thinking record scanned for lines. A character-count prefix would
    /// not bound TextKit input for emoji or a single very long combining sequence.
    static let thinkScanChars = 16_000

    static func shouldFold(_ s: String) -> Bool {
        s.count > foldChars || s.reduce(0) { $1 == "\n" ? $0 + 1 : $0 } >= foldLines
    }

    /// The folded note: its first `foldLines` lines or `foldChars` characters, cut at a line or word
    /// boundary, and never in the middle of a code fence (an open fence would swallow the rest of the card).
    static func preview(_ s: String) -> String {
        guard shouldFold(s) else { return s }
        var out = String(s.prefix(foldChars))
        let lines = out.split(separator: "\n", maxSplits: foldLines, omittingEmptySubsequences: false)
        if lines.count > foldLines { out = lines.prefix(foldLines).joined(separator: "\n") }
        else if out.count == foldChars, let space = out.lastIndex(where: { $0 == " " || $0 == "\n" }) { out = String(out[..<space]) }
        if out.components(separatedBy: "```").count.isMultiple(of: 2) {
            // An odd number of fence markers: the cut fell inside a fence. Drop the open fence if text
            // precedes it, otherwise close it.
            if let open = out.range(of: "```", options: .backwards),
               out[..<open.lowerBound].contains(where: { !$0.isWhitespace }) {
                out = String(out[..<open.lowerBound])
            } else {
                out += "\n```"
            }
        }
        while let last = out.last, last.isWhitespace { out.removeLast() }
        return out
    }
}

// MARK: Palette uses (every new colour use is listed here so one test can check them all)

extension TranscriptPalette {
    /// The surface a note's text sits on.
    enum NoteContext: CaseIterable { case pane, soft, card }

    static let chipAlpha: CGFloat = 0.20
    static let buttonAlpha: CGFloat = 0.20

    #if DEBUG
    /// Test control: swap every note ink for a mid grey that fails on both appearances, so the contrast
    /// check can be seen red against the real code path.
    nonisolated(unsafe) static var sabotageNoteInkForTesting = false
    #endif

    func noteBase(_ hue: Token, _ context: NoteContext) -> NSColor {
        switch context {
        case .pane: return background
        case .soft: return TranscriptContrast.blend(color(hue), over: background, alpha: TranscriptRowLook.softAgentAlpha)
        case .card: return TranscriptContrast.blend(color(hue), over: background, alpha: TranscriptRowLook.stripeAlpha)
        }
    }

    /// `token` as text on `base`, forced to the legibility floor.
    func noteInk(_ token: Token, on base: NSColor) -> NSColor {
        #if DEBUG
        if Self.sabotageNoteInkForTesting { return NSColor(white: 0.5, alpha: 1) }
        #endif
        return legible(color(token), on: base)
    }

    /// A chip or button: a tinted pill of `tint` over `context`, and the ink that reads on it.
    func noteChip(tint: Token, hue: Token, context: NoteContext, alpha: CGFloat = TranscriptPalette.chipAlpha)
        -> (ink: NSColor, fill: NSColor) {
        let fill = TranscriptContrast.blend(color(tint), over: noteBase(hue, context), alpha: alpha)
        return (noteInk(tint, on: fill), fill)
    }

    func noteKindToken(_ kind: OperatorNoteKind, hue: Token) -> Token {
        switch kind {
        case .note: return hue
        case .handoff: return .warn
        case .status: return .meta
        }
    }

    struct NoteSwatch { let name: String; let ink: NSColor; let fill: NSColor }

    /// Every (text, surface) pair the note variants draw for one sender hue.
    func noteSwatches(hue: Token) -> [NoteSwatch] {
        var out: [NoteSwatch] = []
        for context in NoteContext.allCases {
            let base = noteBase(hue, context)
            out.append(.init(name: "\(hue)/\(context)/body", ink: noteInk(.ink, on: base), fill: base))
            out.append(.init(name: "\(hue)/\(context)/meta", ink: noteInk(.meta, on: base), fill: base))
            out.append(.init(name: "\(hue)/\(context)/name", ink: noteInk(hue, on: base), fill: base))
            for kind in OperatorNoteKind.allCases {
                let chip = noteChip(tint: noteKindToken(kind, hue: hue), hue: hue, context: context)
                out.append(.init(name: "\(hue)/\(context)/chip-\(kind.rawValue)", ink: chip.ink, fill: chip.fill))
            }
            for tint in [Token.link, .warn] {
                let button = noteChip(tint: tint, hue: hue, context: context, alpha: Self.buttonAlpha)
                out.append(.init(name: "\(hue)/\(context)/button-\(tint)", ink: button.ink, fill: button.fill))
            }
        }
        return out
    }

    static let codeChipAlpha: CGFloat = 0.10
    /// The pill behind a command in a step list (the inline-code chip: ink mixed into the pane).
    var codeChipFill: NSColor {
        let isDarkBg = TranscriptContrast.luminance(background) < 0.18
        return TranscriptContrast.blend(isDarkBg ? .white : .black, over: background, alpha: Self.codeChipAlpha)
    }

    /// Hue tokens a sender can take: the engine hues, the owner, and the neutral agent.
    static let noteHueTokens: [Token] = [.agentClaude, .agentCodex, .agentGemini, .agentAntigravity, .agentCopilot, .agentOther, .you]

    /// Thinking text on the pane: the latest step in ink, earlier steps in meta, labels in the agent hue.
    func thinkSwatches(hue: Token) -> [NoteSwatch] {
        [.init(name: "\(hue)/think/good", ink: noteInk(.good, on: background), fill: background),
         .init(name: "\(hue)/think/bad", ink: noteInk(.bad, on: background), fill: background),
         .init(name: "\(hue)/think/code", ink: noteInk(.codeInk, on: codeChipFill), fill: codeChipFill),
         .init(name: "\(hue)/think/code-ink", ink: noteInk(.ink, on: codeChipFill), fill: codeChipFill),
         .init(name: "\(hue)/think/latest", ink: noteInk(.ink, on: background), fill: background),
         .init(name: "\(hue)/think/earlier", ink: noteInk(.meta, on: background), fill: background),
         .init(name: "\(hue)/think/label", ink: noteInk(hue, on: background), fill: background)]
    }

    /// Pairs below the AA floor (4.5), by name. Empty means every note colour use is legible.
    static func noteContrastViolations(_ palette: TranscriptPalette, floor: CGFloat = 4.5) -> [String] {
        var bad: [String] = []
        for hue in noteHueTokens {
            for swatch in palette.noteSwatches(hue: hue) + palette.thinkSwatches(hue: hue) {
                let r = TranscriptContrast.ratio(swatch.ink, swatch.fill)
                if r < floor { bad.append("\(swatch.name) \(String(format: "%.2f", r))") }
            }
        }
        return bad
    }
}

// MARK: Note variants

extension TranscriptDoc {
    /// A tinted pill with its own text colour. `link` makes it a real button run.
    private static func pill(_ title: String, ink: NSColor, fill tint: NSColor, alpha: CGFloat, font: NSFont,
                             para: NSParagraphStyle, link: URL? = nil,
                             providerGradient: ProviderIdentityPalette.GradientPaint? = nil) -> NSAttributedString {
        var attrs: [NSAttributedString.Key: Any] = [
            .font: font, .foregroundColor: ink, .paragraphStyle: para,
            bandAttr: BandDecoration(kind: .pill, color: tint, alpha: alpha, providerGradient: providerGradient),
        ]
        if let link { attrs[.link] = link }
        return NSAttributedString(string: "\u{00A0}" + title + "\u{00A0}", attributes: attrs)
    }

    private static func plain(_ s: String, font: NSFont, color: NSColor, para: NSParagraphStyle) -> NSAttributedString {
        NSAttributedString(string: s, attributes: [.font: font, .foregroundColor: color, .paragraphStyle: para])
    }

    /// The first sentence of `s`, capped, for the dispatch banner.
    static func bannerText(_ s: String) -> String {
        // Plain words: the banner is one line, so markdown markers are stripped, not drawn.
        let firstLines = s.split(separator: "\n", maxSplits: 3, omittingEmptySubsequences: true).prefix(3).joined(separator: " ")
        let oneLine = String(MarkdownText.inlineMarkdown(firstLines).characters)
        var end = oneLine.endIndex
        for (i, ch) in zip(oneLine.indices, oneLine) where ch == "." || ch == "!" || ch == "?" {
            let next = oneLine.index(after: i)
            if next == oneLine.endIndex || oneLine[next] == " " { end = next; break }
        }
        var out = String(oneLine[..<end])
        if out.count > NoteLookCaps.bannerChars {
            out = String(out.prefix(NoteLookCaps.bannerChars))
            if let space = out.lastIndex(of: " ") { out = String(out[..<space]) }
            out += "\u{2026}"
        }
        return out
    }

    static func noteVariantFragment(_ card: OperatorNoteCard, m: CommandemChat.ChatMessage, style: Style,
                                    grouped: Bool, expanded: Bool, now: Date,
                                    automaticCaption: String?) -> NSAttributedString {
        let variant = style.noteLook
        let pal = style.palette
        let rowLook = style.rowLook
        let documentLook = style.documentLook
        let shippedNote = variant == .shipped
        let side = shippedNote ? OperatorNoteAvatar.cardSide : max(18, style.bodySize + 4)
        let (sender, avatarImage) = OperatorNoteSender.forRender(card: card, px: side,
            level: style.colour, providerSeeds: style.providerSeeds)
        let parsed = OperatorNoteKind.classify(card.message)
        let kind = parsed.kind
        let pending = m.queued
        // Off keeps provider notes on the same normal-ink/card route as an
        // untinted sender. Owner identity and semantic status chips stay separate.
        let hue: TranscriptPalette.Token = sender.isOwner ? .you
            : sender.isSystem ? .meta
            : (style.colour == .off ? .agentOther : pal.agent(named: sender.provider ?? ""))
        let agentLabel: String? = sender.provider.map { provider in
            let kind = AgentIconKind.resolve(provider)
            return kind == .copilot ? kind.displayName : ChatAgentPrefs.label(provider)
        }
        let timeText = OperatorNoteCard.relativeStamp(m.timestamp, now: now)

        // Dispatch: status notes are one banner line until opened.
        let isBanner = (variant == .dispatch || shippedNote) && kind == .status && !expanded && !pending && !sender.isSystem
        let asCard = variant == .card || variant == .dispatch || shippedNote
        let context: TranscriptPalette.NoteContext = asCard ? .card : (documentLook ? .pane : .soft)
        let providerGradient = sender.isOwner ? nil : ProviderIdentityPalette.decoration(sender.provider ?? "",
            level: style.colour, background: pal.background)
        func washOpacity(_ context: TranscriptPalette.NoteContext) -> CGFloat {
            switch context {
            case .pane: return 0
            case .soft: return TranscriptRowLook.softAgentAlpha
            case .card: return TranscriptRowLook.stripeAlpha
            }
        }
        func actualBase(_ context: TranscriptPalette.NoteContext) -> NSColor {
            guard providerGradient != nil else { return pal.noteBase(hue, context) }
            return ProviderIdentityPalette.contrastGround(on: pal.background, fillOpacity: washOpacity(context))
        }
        func actualSingleInk(_ seed: NSColor, over context: TranscriptPalette.NoteContext,
                             overlay: NSColor?) -> NSColor {
            guard providerGradient != nil else { return seed }
            return ProviderIdentityPalette.singleInk(seed, on: pal.background,
                fillOpacity: washOpacity(context), overlay: overlay)
        }
        let base = actualBase(context)
        let paneBase = actualBase(.pane)

        let small = NSFont.systemFont(ofSize: max(style.bodySize - 2, 10), weight: .semibold)
        let timeFont = NSFont.systemFont(ofSize: max(style.bodySize - 3, 9))
        let chipFont = NSFont.systemFont(ofSize: max(style.bodySize - 4, 9), weight: .semibold)
        let buttonFont = NSFont.systemFont(ofSize: max(style.bodySize - 3, 10), weight: .semibold)
        let inset: CGFloat = (asCard || !documentLook) ? bubbleInset : 0
        let headerContext: TranscriptPalette.NoteContext = asCard ? .card : .pane
        let headerBase = actualBase(headerContext)
        let textInset = shippedNote ? inset + side + 6 : inset
        let headPara = para(before: grouped ? 8 : rowLook.turnGap, spacing: asCard ? 4 : 6,
                            indent: asCard ? inset : 0, tail: asCard ? -12 : 0)
            .mutableCopy() as! NSMutableParagraphStyle
        if shippedNote {
            // The first line owns the avatar column. All continuation lines and the
            // body/footer own the text column; metadata wraps only when it must.
            headPara.firstLineHeadIndent = avatarImage == nil ? textInset : inset
            headPara.headIndent = textInset
            headPara.tabStops = [NSTextTab(textAlignment: .left, location: textInset, options: [:])]
        }
        let chipPara: NSParagraphStyle = headPara
        let nameInk = pal.noteInk(hue, on: headerBase)
        let metaInk = pal.noteInk(.meta, on: headerBase)

        let out = NSMutableAttributedString()

        func avatarRun() {
            guard let avatarImage else { return }
            let baseline = shippedNote ? (small.capHeight - side) / 2 : -(side * 0.24)
            let attachment = NoteAvatarAttachment(image: avatarImage, side: side, baseline: baseline)
            let run = NSMutableAttributedString(attachment: attachment)
            run.addAttribute(.paragraphStyle, value: headPara, range: NSRange(location: 0, length: run.length))
            out.append(run)
        }
        func nameRun() {
            var attrs: [NSAttributedString.Key: Any] = [.font: small, .foregroundColor: nameInk, .paragraphStyle: headPara]
            if sender.tab != nil { attrs[.link] = linkURL(action: "notetab", message: m.id) }
            let separator = shippedNote ? (avatarImage == nil ? "" : "\t") : "\u{2009}"
            out.append(NSAttributedString(string: separator + sender.title, attributes: attrs))
        }
        func chip(_ title: String, token: TranscriptPalette.Token, over: TranscriptPalette.NoteContext) {
            let c = pal.noteChip(tint: token, hue: hue, context: over)
            let providerPill = token == hue && providerGradient != nil
            let ink: NSColor
            if providerGradient != nil {
                let pillGround = providerPill
                    ? ProviderIdentityPalette.contrastGround(on: actualBase(over), fillOpacity: TranscriptPalette.chipAlpha)
                    : TranscriptContrast.blend(pal.color(token), over: actualBase(over), alpha: TranscriptPalette.chipAlpha)
                ink = pal.noteInk(token, on: pillGround)
            } else { ink = c.ink }
            out.append(plain(shippedNote && out.length > 0 && out.string.hasSuffix("\n") ? "" : "  ", font: timeFont, color: metaInk, para: chipPara))
            out.append(pill(title, ink: ink, fill: pal.color(token), alpha: TranscriptPalette.chipAlpha,
                            font: chipFont, para: chipPara,
                            providerGradient: providerPill ? ProviderIdentityPalette.gradientPaint(on: actualBase(over), minimum: 3) : nil))
        }

        // ---- the banner (N3, status, closed): one line, one decoration ----
        if isBanner {
            let bannerPara = para(before: grouped ? 6 : 10, spacing: 0, indent: inset, tail: -12)
                .mutableCopy() as! NSMutableParagraphStyle
            // A collapsed status stays one quiet line. Middle truncation retains the trailing
            // time and real Expand link; opening it still shows the complete stored note.
            bannerPara.lineBreakMode = .byTruncatingMiddle
            func b(_ s: String, font: NSFont, color: NSColor, link: URL? = nil) -> NSAttributedString {
                var a: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: color, .paragraphStyle: bannerPara]
                if let link { a[.link] = link }
                return NSAttributedString(string: s, attributes: a)
            }
            let toggle = linkURL(action: "fold", message: m.id)
            let line = NSMutableAttributedString()
            if let avatarImage {
                let s: CGFloat = shippedNote ? 20 : side - 4
                let attachment = NoteAvatarAttachment(image: avatarImage, side: s, baseline: -(s * 0.24))
                let run = NSMutableAttributedString(attachment: attachment)
                run.addAttribute(.paragraphStyle, value: bannerPara, range: NSRange(location: 0, length: run.length))
                line.append(run)
            }
            let bannerBase = paneBase
            line.append(b("\u{2009}" + sender.title, font: small, color: pal.noteInk(hue, on: bannerBase)))
            let statusChip = pal.noteChip(tint: .meta, hue: hue, context: .pane)
            line.append(b("  ", font: timeFont, color: pal.noteInk(.meta, on: bannerBase)))
            line.append(pill("status", ink: statusChip.ink, fill: pal.color(.meta), alpha: TranscriptPalette.chipAlpha,
                             font: chipFont, para: bannerPara))
            line.append(b("  " + bannerText(parsed.body), font: style.body.withSize(max(style.bodySize - 1, 11)),
                          color: pal.noteInk(.ink, on: bannerBase), link: toggle))
            line.append(b("  " + timeText, font: timeFont, color: pal.noteInk(.meta, on: bannerBase)))
            if style.showInfoDot {
                line.append(infoDot(m.id, automatic: true, style: style, paragraph: bannerPara,
                                    ink: pal.noteInk(.meta, on: bannerBase)))
            }
            line.append(b("  \u{25BE} Expand", font: buttonFont, color: pal.noteInk(.link, on: bannerBase), link: toggle))
            line.addAttribute(bubbleAttr,
                value: BubbleDecoration(fill: pal.color(hue), isUser: false, messageID: m.id, foldable: false,
                                        treatment: shippedNote ? .accentLine : .rule, providerGradient: providerGradient),
                range: NSRange(location: 0, length: line.length))
            out.append(line)
            out.append(NSAttributedString(string: "\n"))
            return out
        }

        // ---- header ----
        let cardStart = out.length
        avatarRun()
        nameRun()
        if let agentLabel, asCard {
            out.append(plain("  " + agentLabel, font: timeFont, color: metaInk, para: headPara))
        }
        if pending {
            // Held by the proxy until the agent's turn ends (the transcript's own word for it).
            chip("queued", token: .warn, over: headerContext)
        } else if asCard {
            chip(sender.isSystem ? "system" : kind.rawValue, token: pal.noteKindToken(kind, hue: hue), over: headerContext)
        } else {
            chip("via note", token: hue, over: headerContext)
            if kind != .note { chip(kind.rawValue, token: pal.noteKindToken(kind, hue: hue), over: headerContext) }
        }
        if let automaticCaption {
            out.append(plain("  " + automaticCaption, font: timeFont, color: metaInk, para: chipPara))
        }
        out.append(plain("  " + timeText, font: timeFont, color: metaInk, para: chipPara))
        if style.showInfoDot {
            out.append(infoDot(m.id, automatic: true, style: style, paragraph: chipPara, ink: metaInk))
        }
        out.append(plain("\n", font: timeFont, color: metaInk, para: chipPara))

        // ---- body ----
        let folded = NoteLookCaps.shouldFold(parsed.body) && !expanded
        var shown = folded ? NoteLookCaps.preview(parsed.body) + " \u{2026}" : parsed.body
        var cut = 0
        if !folded, shown.count > NoteLookCaps.expandedChars {
            let slice = DisplaySlice.head(shown, cap: NoteLookCaps.expandedChars)
            cut = slice.hidden
            shown = String(slice.shown)
        }
        let bodyPara = NSMutableParagraphStyle()
        bodyPara.paragraphSpacing = 6
        bodyPara.headIndent = textInset
        bodyPara.firstLineHeadIndent = textInset
        bodyPara.tailIndent = -12
        // The body goes through the SAME markdown builder as a message, so a structured note reads as
        // paragraphs, lists, code and file references instead of one block of plain text (owner, 2026-11-13).
        let body = noteBody(shown, style: style, message: m.id, inset: textInset, tail: 12,
                            linkInk: pal.noteInk(.link, on: base), refLinks: !card.fromOwner)
        if providerGradient != nil {
            // Fit only real Gemini file links, after the attributed builder has
            // supplied their actual inline .backgroundColor (if any).
            body.enumerateAttributes(in: NSRange(location: 0, length: body.length)) { attributes, range, _ in
                guard let url = attributes[.link] as? URL, url.host == "fileref",
                      let ink = attributes[.foregroundColor] as? NSColor else { return }
                let fitted = actualSingleInk(ink, over: context, overlay: attributes[.backgroundColor] as? NSColor)
                body.addAttribute(.foregroundColor, value: fitted, range: range)
            }
        }
        if cut > 0 {
            body.append(NSAttributedString(string: "\n\(cut) more characters not shown (copy the note for all)", attributes: [
                .font: timeFont, .foregroundColor: pal.noteInk(.meta, on: base), .paragraphStyle: bodyPara]))
        }
        if !card.suggestedReplies.isEmpty {
            let italic = NSFontManager.shared.convert(style.body, toHaveTrait: .italicFontMask)
            body.append(NSAttributedString(
                string: "\nSuggested replies: " + card.suggestedReplies.joined(separator: "  \u{00B7}  "),
                attributes: [.font: italic, .foregroundColor: pal.noteInk(.meta, on: base), .paragraphStyle: bodyPara]))
        }
        let intrinsic: CGFloat? = (!documentLook && !asCard) ? ceil(body.size().width) : nil
        let bodyDeco: BubbleDecoration
        if asCard {
            bodyDeco = BubbleDecoration(fill: pal.color(hue), isUser: false, messageID: m.id,
                                        foldable: NoteLookCaps.shouldFold(parsed.body), treatment: .stripe, providerGradient: providerGradient)
        } else {
            bodyDeco = BubbleDecoration(fill: pal.color(hue), isUser: false, messageID: m.id,
                                        foldable: NoteLookCaps.shouldFold(parsed.body),
                                        intrinsicTextWidth: intrinsic,
                                        treatment: documentLook ? .rule : .soft, providerGradient: providerGradient)
        }
        if !asCard { body.addAttribute(bubbleAttr, value: bodyDeco, range: NSRange(location: 0, length: body.length)) }
        out.append(body)
        out.append(NSAttributedString(string: "\n"))

        // ---- footer: fold link, then real buttons ----
        let footPara = para(before: 3, spacing: 2, indent: textInset, tail: -12)
        let footer = NSMutableAttributedString()
        func button(_ title: String, action: String, tint: TranscriptPalette.Token = .link) {
            let c = pal.noteChip(tint: tint, hue: hue, context: headerContext, alpha: TranscriptPalette.buttonAlpha)
            let ink = providerGradient == nil ? c.ink : actualSingleInk(c.ink, over: headerContext,
                overlay: pal.color(tint).withAlphaComponent(TranscriptPalette.buttonAlpha))
            if footer.length > 0 { footer.append(plain("  ", font: timeFont, color: metaInk, para: footPara)) }
            footer.append(pill(title, ink: ink, fill: pal.color(tint), alpha: TranscriptPalette.buttonAlpha,
                               font: buttonFont, para: footPara, link: linkURL(action: action, message: m.id)))
        }
        if NoteLookCaps.shouldFold(parsed.body) {
            button(expanded ? "Show less" : "Show full note", action: "fold")
        }
        // A queued note has no actions here: the transcript never had a send or discard for a queued
        // turn (the composer's pending-note card owns those), and a button that does nothing is worse
        // than none.
        if !pending, card.replyCommand != nil {
            button("Reply", action: "notereply")
            button("Copy reply command", action: "notecopy")
        }
        if footer.length > 0 {
            footer.append(plain("\n", font: timeFont, color: metaInk, para: footPara))
        }
        if asCard {
            // One decoration over header, body and footer so the card is ONE tinted block with its rule.
            out.append(footer)
            let end = max(cardStart, out.length - 1)
            out.addAttribute(bubbleAttr, value: bodyDeco_card(hue: pal.color(hue), id: m.id,
                                                              foldable: NoteLookCaps.shouldFold(parsed.body),
                                                              widthHint: documentLook ? nil : max(ceil(body.size().width), 300),
                                                              shipped: shippedNote, providerGradient: providerGradient),
                             range: NSRange(location: cardStart, length: end - cardStart))
        } else {
            out.append(footer)
        }
        if card.isSystem, let path = card.laneInstructions {
            out.append(laneInstructionsLine(path, font: timeFont, ink: pal.noteInk(.meta, on: paneBase),
                                            linkInk: pal.noteInk(.link, on: paneBase),
                                            para: para(before: 2, spacing: 2, indent: textInset)))
        }
        if expanded, let command = card.replyCommand, !pending {
            let mono = NSFont.monospacedSystemFont(ofSize: max(style.bodySize - 4, 10), weight: .regular)
            var detail = command
            if let a = card.laneAddress { detail += "\n(current lane address: \(a))" }
            // The named-lane trailer, as the legacy card printed it: the shipped card dropped the line.
            if let l = card.laneInstructions { detail += "\nLane instructions: \(l)" }
            out.append(NSAttributedString(string: detail + "\n", attributes: [
                .font: mono, .foregroundColor: pal.noteInk(.meta, on: paneBase),
                .paragraphStyle: para(before: 2, spacing: 2, indent: textInset)]))
        }
        return out
    }

    /// The "Lane instructions: <path>" line of a system notice, with the path as a file link. The
    /// link is made ONLY for the one fixed path Commandem itself writes (never for text a lane
    /// authored), and travels the ordinary file-open route (a file URL, then the pane's file policy).
    static func laneInstructionsLine(_ path: String, font: NSFont, ink: NSColor, linkInk: NSColor,
                                     para: NSParagraphStyle) -> NSAttributedString {
        let out = NSMutableAttributedString(string: "Lane instructions: ",
            attributes: [.font: font, .foregroundColor: ink, .paragraphStyle: para])
        var attrs: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: ink, .paragraphStyle: para]
        if path == OperatorNoteCard.laneRulesPath {
            attrs[.link] = URL(fileURLWithPath: (path as NSString).expandingTildeInPath)
            attrs[.foregroundColor] = linkInk
            attrs[.underlineStyle] = NSUnderlineStyle.single.rawValue
        }
        out.append(NSAttributedString(string: path + "\n", attributes: attrs))
        return out
    }

    private static func bodyDeco_card(hue: NSColor, id: UUID, foldable: Bool, widthHint: CGFloat?,
                                      shipped: Bool, providerGradient: ProviderIdentityPalette.DecorationPaint? = nil) -> BubbleDecoration {
        BubbleDecoration(fill: hue, isUser: false, messageID: id, foldable: foldable,
                         intrinsicTextWidth: shipped ? widthHint : nil, treatment: shipped ? .accentCard : .stripe,
                         providerGradient: providerGradient)
    }
}

// MARK: Note body (markdown, file references, fold)

extension TranscriptDoc {
    /// A file reference in prose: an optional path, a file name with a source-like extension, an optional
    /// line or line range ("AppUpdateWatch.swift:140", "docs/testing.md", "internal/rules/bucket.go:12-40").
    static let fileRefPattern: NSRegularExpression = {
        let ext = "swift|go|md|toml|json|py|sh|ts|tsx|js|jsx|yml|yaml|txt|plist|html|css|c|h|m|mm|rs|rb|java|kt|sql|mod|sum|lock"
        return try! NSRegularExpression(
            pattern: #"(?<![\w/.@-])((?:[\w.@~-]+/)*[\w.@-]+\.(?:"# + ext + #"))(?::(\d+)(?:-\d+)?)?(?![\w/-])"#)
    }()

    /// The path part of a file reference ("AppUpdateWatch.swift:140" gives "AppUpdateWatch.swift").
    static func fileRefPath(_ ref: String) -> String {
        guard let colon = ref.lastIndex(of: ":"), ref[ref.index(after: colon)...].allSatisfy({ $0.isNumber || $0 == "-" }),
              ref.index(after: colon) < ref.endIndex else { return ref }
        return String(ref[..<colon])
    }

    /// Authored note links have a narrower contract than ordinary messages:
    /// web URLs, or indexed files inside this note's project. File clicks still
    /// go through NoteFileRefs.open, which revalidates real paths at click time.
    static let noteMarkdownLinkAttr = NSAttributedString.Key("commandemTemporaryNoteMarkdownLink")

    static func admittedNoteMarkdownLink(_ url: URL, root: String?) -> URL? {
        let scheme = url.scheme?.lowercased()
        if scheme == "http" || scheme == "https" {
            return url.host?.isEmpty == false ? url : nil
        }
        guard url.query == nil, url.fragment == nil else { return nil }
        if let id = BridgeDoc.squadronToggle(from: url),
           id.range(of: #"^sq-[0-9a-f]{8}$"#, options: .regularExpression) != nil {
            return url
        }
        let reference: String
        if let path = FileLinkOpen.localPath(fromMarkdownURL: url) {
            reference = path
        } else if scheme == nil, url.host == nil {
            reference = url.path(percentEncoded: false)
        } else { return nil }
        guard NoteFileRefs.resolveForRender(reference, root: root) != nil else { return nil }
        return URL(string: "commandem-chat://fileref/\(registerCopyPayload(reference))")
    }

    /// Draws every file reference in `text` as code. One that resolves to a file INSIDE the chat's project
    /// (`root`, through NoteFileRefs' index: no file system access here) is also a link the transcript
    /// routes to the file opener (`commandem-chat://fileref/<payload>`). Anything else, including every
    /// reference when there is no project root, stays plain code text: a note is untrusted, and a link that
    /// cannot open is worse than none. A reference that is already a link is left alone. Runs inside code
    /// fences are skipped (they carry a block decoration): a path in a command is part of the command.
    static func linkFileRefs(_ text: NSMutableAttributedString, link ink: NSColor, base: NSFont, root: String? = nil) {
        let string = text.string as NSString
        let mono = NSFont.monospacedSystemFont(ofSize: max(base.pointSize - 1, 9), weight: .regular)
        for match in fileRefPattern.matches(in: text.string, range: NSRange(location: 0, length: string.length)) {
            let r = match.range
            guard r.length > 0, text.attribute(.link, at: r.location, effectiveRange: nil) == nil else { continue }
            var crossesAuthoredLink = false
            text.enumerateAttribute(noteMarkdownLinkAttr, in: r) { value, _, stop in
                if value != nil {
                    crossesAuthoredLink = true
                    stop.pointee = true
                }
            }
            guard !crossesAuthoredLink else { continue }
            if let block = text.attribute(blockAttr, at: r.location, effectiveRange: nil) as? BlockDecoration,
               block.kind == .code { continue }
            let ref = string.substring(with: r)
            var attrs: [NSAttributedString.Key: Any] = [
                .font: mono,
                .backgroundColor: NSColor.adaptive(.secondaryLabelColor, alpha: 0.12),
            ]
            if NoteFileRefs.resolveForRender(ref, root: root) != nil {
                attrs[.foregroundColor] = ink
                attrs[.link] = URL(string: "commandem-chat://fileref/\(registerCopyPayload(ref))")!
            }
            text.addAttributes(attrs, range: r)
        }
    }

    /// The note's body through the SAME markdown builder as a message (paragraphs, lists, bold, inline code,
    /// code fences, tables; single line breaks kept), set inside the card: every paragraph is inset, inner
    /// code cards are clipped to the card, tab stops move with the inset.
    static func noteBody(_ source: String, style: Style, message: UUID, inset: CGFloat, tail: CGFloat,
                         linkInk: NSColor, refLinks: Bool = false) -> NSMutableAttributedString {
        let body = NSMutableAttributedString()
        appendMarkdown(source, into: body, style: style, message: message, restrictNoteLinks: true,
                       allowsInferredCallouts: false, noteRefLinks: refLinks)
        while body.length > 0, body.string.hasSuffix("\n") {
            body.deleteCharacters(in: NSRange(location: body.length - 1, length: 1))
        }
        let full = NSRange(location: 0, length: body.length)
        linkFileRefs(body, link: linkInk, base: style.body, root: style.fileRoot)
        // The temporary marker never enters a cached or sealed document.
        body.removeAttribute(noteMarkdownLinkAttr, range: full)
        body.enumerateAttribute(.paragraphStyle, in: full) { value, range, _ in
            let ps = ((value as? NSParagraphStyle) ?? NSParagraphStyle.default).mutableCopy() as! NSMutableParagraphStyle
            ps.headIndent += inset
            ps.firstLineHeadIndent += inset
            ps.tailIndent = ps.tailIndent < 0 ? ps.tailIndent - tail : -tail
            if !ps.tabStops.isEmpty, ps.tabStops.count < 24 {
                ps.tabStops = ps.tabStops.map { NSTextTab(textAlignment: $0.alignment, location: $0.location + inset) }
            }
            body.addAttribute(.paragraphStyle, value: ps, range: range)
        }
        body.enumerateAttribute(blockAttr, in: full) { value, range, _ in
            guard let block = value as? BlockDecoration, block.bandLead == nil else { return }
            body.addAttribute(blockAttr, value: BlockDecoration(kind: block.kind, bandLead: inset, bandTrail: tail,
                                                                tint: block.tint, bar: block.bar, wash: block.wash, fill: block.fill), range: range)
        }
        return body
    }
}

// MARK: Thinking and saved-step blocks

extension TranscriptDoc {
    /// One entry of a step list.
    enum StepEntry {
        case thought(String)
        case call(name: String, command: String)
        /// `code` nil = no exit information; a failure then says "failed" in words.
        case result(code: Int?, failed: Bool, text: String)
    }

    /// The id the in-progress thought carries while it streams (StreamingTail appends it to the trailing
    /// run so the live timeline and the settled one are built by the same function).
    static let streamingStepID = UUID(uuidString: "5C0FFEE0-7A11-4E11-9E11-000000000001")!

    /// The fold-set key that means "every step of this run", derived from the run head so it can never
    /// collide with a message id (the head's own id means "this step in full").
    static func allStepsKey(_ head: UUID) -> UUID {
        var b = head.uuid
        b.0 ^= 0xA5; b.15 ^= 0x5A
        return UUID(uuid: b)
    }

    /// A row the thinking timeline draws: live thinking, and restored thinking under every look but the legacy one.
    static func isTimelineThinking(_ m: CommandemChat.ChatMessage) -> Bool {
        m.role == "thinking" && HarnessLookSwitch.think != .today
    }

    /// The lines of one thinking step: bullets and blanks stripped, each line capped, at most `maxLines`
    /// (the LAST ones when `fromEnd`, for a thought that is still streaming) and at most `totalChars` in all.
    /// `clipped` says something was left out.
    static func thinkLines(_ m: CommandemChat.ChatMessage, lineChars: Int, maxLines: Int, fromEnd: Bool = false,
                           totalChars: Int = Int.max, whole: Bool = false) -> (lines: [String], clipped: Bool) {
        // A settled step is scanned ONCE: the live timeline is rebuilt on every thinking flush, and only
        // the thought in progress has changed since the last one (re-audit 2026-11-13). The thought in
        // progress (fixed id, moving text) and "show the whole step" are never remembered.
        let memo: StepLinesKey? = (m.id == streamingStepID || whole || !stepLinesMemoEnabled) ? nil
            : StepLinesKey(id: m.id, bytes: m.text.utf8.count, source: thinkingScanSource(m, fromEnd: fromEnd).source,
                           lineChars: lineChars, maxLines: maxLines, fromEnd: fromEnd, totalChars: totalChars)
        if let memo {
            stepLinesLock.lock()
            let hit = stepLinesMemo[memo]
            stepLinesLock.unlock()
            if let hit { return hit }
        }
        let scanned = scanThinkLines(m, lineChars: lineChars, maxLines: maxLines, fromEnd: fromEnd,
                                     totalChars: totalChars, whole: whole)
        if let memo {
            stepLinesLock.lock()
            if stepLinesMemo.count >= stepLinesMemoLimit { stepLinesMemo.removeAll(keepingCapacity: true) }
            stepLinesMemo[memo] = scanned
            stepLinesLock.unlock()
        }
        return scanned
    }

    struct StepLinesKey: Hashable {
        let id: UUID; let bytes: Int; let source: String
        let lineChars: Int; let maxLines: Int; let fromEnd: Bool; let totalChars: Int
    }
    static let stepLinesMemoLimit = 512
    private static let stepLinesLock = NSLock()
    nonisolated(unsafe) private static var stepLinesMemo: [StepLinesKey: (lines: [String], clipped: Bool)] = [:]
    /// Probe control: scan every step on every build (the pre-fix behaviour).
    nonisolated(unsafe) static var stepLinesMemoEnabled = true
    #if DEBUG
    /// How many steps were actually scanned (a test reads it to see the memo work).
    nonisolated(unsafe) static var stepScansForTesting = 0
    #endif

    /// The decoration a run's list carries, ONE object per run and look: a rebuilt fragment then has
    /// attributes equal to the last one's wherever the text did not change, which is what lets the live
    /// tail replace only the step that moved (TranscriptFragmentHost.write) and keeps the hairline one run.
    static func runDecoration(head: UUID, fill: NSColor, treatment: BubbleDecoration.Treatment) -> BubbleDecoration {
        let key = "\(head.uuidString)|\(treatment)|\(fill.hashValue)"
        runDecorationLock.lock(); defer { runDecorationLock.unlock() }
        if let hit = runDecorations[key] { return hit }
        if runDecorations.count >= 128 { runDecorations.removeAll(keepingCapacity: true) }
        let made = BubbleDecoration(fill: fill, isUser: false, messageID: nil, treatment: treatment)
        runDecorations[key] = made
        return made
    }
    private static let runDecorationLock = NSLock()
    nonisolated(unsafe) private static var runDecorations: [String: BubbleDecoration] = [:]

    /// Shared bounded input for the key, settled-step memo and actual scanner. Equal-size edits
    /// inside a displayed source window must invalidate all three; trailing streaming content wins.
    static func thinkingScanSource(_ m: CommandemChat.ChatMessage, fromEnd: Bool) -> (source: String, clipped: Bool) {
        let bytes = m.text.utf8
        guard bytes.count > NoteLookCaps.thinkScanChars else { return (m.text, false) }
        if fromEnd {
            var start = bytes.index(bytes.endIndex, offsetBy: -NoteLookCaps.thinkScanChars)
            // Move past continuation bytes so the suffix starts at a complete Unicode scalar.
            while start != bytes.endIndex, (bytes[start] & 0xC0) == 0x80 { start = bytes.index(after: start) }
            return (String(decoding: bytes[start...], as: UTF8.self), true)
        }
        var end = bytes.index(bytes.startIndex, offsetBy: NoteLookCaps.thinkScanChars)
        // Move before continuation bytes so the prefix ends at a complete Unicode scalar.
        while (bytes[end] & 0xC0) == 0x80 { end = bytes.index(before: end) }
        return (String(decoding: bytes[..<end], as: UTF8.self), true)
    }

    private static func scanThinkLines(_ m: CommandemChat.ChatMessage, lineChars: Int, maxLines: Int, fromEnd: Bool,
                                       totalChars: Int, whole: Bool) -> (lines: [String], clipped: Bool) {
        #if DEBUG
        stepScansForTesting += 1
        #endif
        let input = whole ? (source: m.text, clipped: false) : thinkingScanSource(m, fromEnd: fromEnd)
        var clipped = input.clipped
        let source = input.source
        var all: [String] = []
        for raw in ThinkingPresentation.text(source).split(separator: "\n") {
            var line = raw.trimmingCharacters(in: .whitespaces)
            for bullet in ["\u{2022} ", "- ", "* "] where line.hasPrefix(bullet) { line = String(line.dropFirst(bullet.count)) }
            if !line.isEmpty { all.append(line) }
        }
        var kept = fromEnd ? Array(all.suffix(maxLines)) : Array(all.prefix(maxLines))
        if kept.count < all.count { clipped = true }
        var budget = totalChars
        var out: [String] = []
        // When reading the streaming tail, spend the budget from the newest end. Previously the
        // last N lines were selected but the first consumed the budget, concealing the newest tokens.
        for var line in (fromEnd ? Array(kept.reversed()) : kept) {
            guard budget > 0 else { clipped = true; break }
            let cap = min(lineChars, budget)
            if line.count > cap {
                line = fromEnd ? "\u{2026}" + String(line.suffix(cap)) : String(line.prefix(cap)) + "\u{2026}"
                clipped = true
            }
            budget -= line.count
            out.append(line)
        }
        if fromEnd { out.reverse() }
        kept = out
        return (kept, clipped)
    }

    /// The closed-timeline lines of one step (kept for the saved-reasoning list and the tests).
    static func thinkLines(_ m: CommandemChat.ChatMessage) -> [String] {
        thinkLines(m, lineChars: NoteLookCaps.stepChars, maxLines: NoteLookCaps.stepLines).lines
    }

    /// The look a block draws with: live and restored thinking is the Timeline, saved activity is the
    /// Collapsed list; an explicit harness override applies to both.
    private static func effectiveLook(_ style: Style, saved: Bool) -> ThinkLookVariant {
        switch style.thinkLook {
        case .shipped, .today: return saved ? .collapsed : .timeline
        case .collapsed: return .collapsed
        case .timeline: return .timeline
        }
    }

    /// A run of thinking rows as ONE block. `expanded` is the document's fold set: a step id in it shows
    /// that step in full, `allStepsKey(head)` shows the steps older than the open cap.
    static func thinkRunFragment(_ run: [CommandemChat.ChatMessage], head: UUID, open: Bool,
                                 expanded: Set<UUID> = [], style: Style) -> NSAttributedString {
        if effectiveLook(style, saved: false) == .timeline {
            return thinkTimeline(run, head: head, open: open, expanded: expanded, style: style)
        }
        let steps = run.map { thinkLines($0).map(StepEntry.thought) }.filter { !$0.isEmpty }
        return stepsBlock(steps: steps, count: steps.count, head: head, open: open, style: style,
                          title: "Thinking", icon: "\u{2733}", saved: false, records: nil)
    }

    /// The Timeline (owner decision 2026-11-13): a header, then the last few steps on a vertical hairline,
    /// the latest emphasised. Closed it shows `timelineClosedSteps` steps of `stepLines` lines (the latest up
    /// to `readStepChars`, earlier ones one short line each); "N more" and "Show all" open it to `openSteps`
    /// steps of `openStepLines` lines; a clipped step offers "Show full step" (within the scan budget), and
    /// steps older than the open cap offer "N earlier steps" (to `allSteps`).
    /// Every cap is a render cap: the stored text is untouched.
    private static func thinkTimeline(_ run: [CommandemChat.ChatMessage], head: UUID, open: Bool,
                                      expanded: Set<UUID>, style: Style) -> NSAttributedString {
        let pal = style.palette
        let hue = pal.agent(named: style.agentName)
        let sizeSmall = max(style.bodySize - 2, 10)
        let textFont = NSFont.systemFont(ofSize: max(style.bodySize - 1, 11))
        let strongFont = NSFont.systemFont(ofSize: textFont.pointSize, weight: .medium)
        let linkFont = NSFont.systemFont(ofSize: sizeSmall, weight: .semibold)
        let labelInk = pal.noteInk(hue, on: pal.background)
        let meta = pal.noteInk(.meta, on: pal.background)
        let ink = pal.noteInk(.ink, on: pal.background)
        let linkInk = pal.noteInk(.link, on: pal.background)
        let toggle = linkURL(action: "toolrun", message: head)
        let headPara = para(before: 10, spacing: 3, indent: 0)
        func piece(_ s: String, color: NSColor, weight: NSFont.Weight = .regular, link: URL? = nil) -> NSAttributedString {
            var a: [NSAttributedString.Key: Any] = [.font: NSFont.systemFont(ofSize: sizeSmall, weight: weight),
                                                    .foregroundColor: color, .paragraphStyle: headPara]
            if let link { a[.link] = link }
            return NSAttributedString(string: s, attributes: a)
        }
        let out = NSMutableAttributedString()
        // Inspect characters only inside the source budget. A clipped all-whitespace prefix still
        // represents an omitted update; its display explains the cap rather than scanning past it.
        let steps = run.filter {
            $0.text.utf8.count > NoteLookCaps.thinkScanChars || $0.text.contains(where: { !$0.isWhitespace })
        }
        guard !steps.isEmpty else {
            out.append(piece("\u{2733} Thinking\n", color: meta, weight: .semibold))
            return out
        }
        let showAll = open && expanded.contains(allStepsKey(head))
        let limit = !open ? NoteLookCaps.timelineClosedSteps : (showAll ? NoteLookCaps.allSteps : NoteLookCaps.openSteps)
        let shown = Array(steps.suffix(limit))
        let hidden = steps.count - shown.count
        struct Drawn { let id: UUID; let lines: [String]; let clipped: Bool; let full: Bool; let streaming: Bool }
        let read = NoteLookCaps.readStepChars
        let drawn: [Drawn] = shown.enumerated().map { i, m in
            let streaming = m.id == streamingStepID
            let full = open && !streaming && expanded.contains(m.id)
            let latest = i == shown.count - 1
            let r: (lines: [String], clipped: Bool)
            if full {
                // Expansion is a render budget, never permission for an unbounded layout. Keep the
                // scanner and settled-step memo on the same bounded source as the tail's change key.
                r = thinkLines(m, lineChars: NoteLookCaps.thinkScanChars, maxLines: Int.max,
                               totalChars: NoteLookCaps.thinkScanChars)
            } else if open {
                r = thinkLines(m, lineChars: read, maxLines: NoteLookCaps.openStepLines, fromEnd: streaming, totalChars: read)
            } else if latest {
                r = thinkLines(m, lineChars: read, maxLines: NoteLookCaps.stepLines, fromEnd: streaming, totalChars: read)
            } else {
                r = thinkLines(m, lineChars: NoteLookCaps.stepChars, maxLines: NoteLookCaps.stepLines)
            }
            return Drawn(id: m.id, lines: r.lines, clipped: r.clipped, full: full, streaming: streaming)
        }
        out.append(piece("\u{2733} Thinking", color: labelInk, weight: .semibold))
        out.append(piece(" \u{00B7} \(steps.count) step\(steps.count == 1 ? "" : "s")", color: meta))
        if open {
            out.append(piece("  Show fewer \u{25B4}\n", color: linkInk, link: toggle))
        } else if hidden > 0 || drawn.contains(where: { $0.clipped }) {
            out.append(piece("  Show all \u{25BE}\n", color: linkInk, link: toggle))
        } else {
            out.append(piece("\n", color: meta))
        }

        let list = NSMutableAttributedString()
        let stepPara = NSMutableParagraphStyle()
        stepPara.paragraphSpacing = 3
        stepPara.firstLineHeadIndent = 0
        stepPara.headIndent = 18
        stepPara.tailIndent = -12
        stepPara.tabStops = [NSTextTab(textAlignment: .left, location: 18, options: [:])]
        // The paragraph style the next piece carries: a step's own, with its dot centred on the shared line.
        var curPara: NSParagraphStyle = stepPara
        func add(_ s: String, font: NSFont, color: NSColor, link: URL? = nil) {
            var a: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: color, .paragraphStyle: curPara]
            if let link { a[.link] = link }
            list.append(NSAttributedString(string: s, attributes: a))
        }
        if hidden > 0 {
            curPara = timelineDotPara(stepPara, dot: "\u{00B7}", font: textFont)
            add("\u{00B7}\t", font: textFont, color: meta)
            if !open {
                add("\(hidden) more", font: linkFont, color: linkInk, link: toggle)
            } else if !showAll {
                add("\(hidden) earlier step\(hidden == 1 ? "" : "s") \u{203A}", font: linkFont, color: linkInk,
                    link: linkURL(action: "thinkall", message: head))
            } else {
                add("\(hidden) earlier step\(hidden == 1 ? "" : "s") not shown", font: textFont, color: meta)
            }
            add("\n", font: textFont, color: meta)
        }
        // Owner report 2026-12-09: a lone step behind a dot read as a stray list bullet. One step is plain
        // text under the header; dots (and so the hairline between them) start at two.
        let lone = steps.count == 1
        let plainPara = NSMutableParagraphStyle()
        plainPara.setParagraphStyle(stepPara)
        plainPara.headIndent = 0
        plainPara.tabStops = []
        for (i, step) in drawn.enumerated() {
            let isLast = i == drawn.count - 1
            if lone {
                curPara = plainPara
            } else {
                curPara = timelineDotPara(stepPara, dot: isLast ? "\u{25CF}" : "\u{2022}",
                                          font: NSFont.systemFont(ofSize: isLast ? 9 : 6))
                add(isLast ? "\u{25CF}" : "\u{2022}", font: NSFont.systemFont(ofSize: isLast ? 9 : 6), color: isLast ? labelInk : meta)
                add("\t", font: textFont, color: meta)
            }
            let font = isLast ? strongFont : textFont
            let color = isLast ? ink : meta
            if step.streaming, step.clipped { add("\u{2026} ", font: textFont, color: meta) }
            if open {
                // One line per thought line: a line separator keeps the hanging indent of the step.
                add(step.lines.joined(separator: "\u{2028}"), font: font, color: color)
            } else {
                for (j, line) in step.lines.enumerated() {
                    if j > 0 { add(" \u{00B7} ", font: textFont, color: meta) }
                    add(line, font: font, color: color)
                }
            }
            if step.full {
                if step.clipped { add(" \u{2026} more text not shown", font: textFont, color: meta) }
                add("  Show less \u{2039}", font: linkFont, color: linkInk, link: linkURL(action: "fold", message: step.id))
            } else if step.clipped, !step.streaming {
                if open {
                    add("  Show full step \u{203A}", font: linkFont, color: linkInk, link: linkURL(action: "fold", message: step.id))
                } else {
                    add(" \u{2026}", font: textFont, color: meta)
                }
            }
            add("\n", font: textFont, color: meta)
        }
        let range = NSRange(location: 0, length: max(0, list.length - 1))
        list.addAttribute(bubbleAttr, value: runDecoration(head: head, fill: pal.color(hue), treatment: .hairline),
                          range: range)
        out.append(list)
        return out
    }

    /// Parses "exit N" off a saved tool output summary.
    static func parseExit(_ summary: String) -> (code: Int?, rest: String) {
        guard summary.hasPrefix("exit ") else { return (nil, summary) }
        let digits = summary.dropFirst(5).prefix(while: { $0.isNumber })
        guard let code = Int(digits) else { return (nil, summary) }
        var rest = String(summary.dropFirst(5 + digits.count)).trimmingCharacters(in: .whitespaces)
        if rest.hasPrefix("\u{00B7}") { rest = String(rest.dropFirst()).trimmingCharacters(in: .whitespaces) }
        return (code, rest)
    }

    /// Saved steps or saved reasoning expanded IN PLACE: the first records, one capped line each, until the
    /// block reaches `savedInlineChars`, and a reader link for everything else (later records, and the text
    /// a capped line left out). The cap is the reading budget's: a folded run is charged 1,024 characters
    /// (SavedHistoryReadingUnits.foldedRunAllowance), and an expansion that outgrew it pushed a reading
    /// document past HistoryReadingWindow.maximumPaintedCost, where the history seal refuses it and older
    /// history stops paging.
    static func savedInlineFragment(_ run: [CommandemChat.ChatMessage], head: UUID, tools: Bool,
                                    style: Style) -> NSAttributedString {
        savedInline(run, head: head, tools: tools, style: style).text
    }

    /// What an expanded saved run counts, in ONE unit: the step. For saved steps a step is a tool call
    /// (its result line belongs to it); for saved reasoning it is one reasoning step, drawn as one line.
    /// `total` is the number the folded line and the header say, `shown` is how many are drawn, and the
    /// reader link says `more` and `total`. The three used to come from three places: the header counted
    /// calls, "N more" and "Show all N" counted records (a call and its output are two), and a reasoning
    /// record drew up to two lines per step (re-audit 2026-11-13: "12 saved steps", "4 more", "Show all
    /// 24"; "9 steps" over 11 lines).
    struct SavedRunCounts: Equatable {
        var total: Int
        var shown: Int
        var more: Int { max(0, total - shown) }
    }

    /// One unit of an expanded saved run: the lines of one or more steps that are drawn or left out together.
    struct SavedRunUnit {
        var steps: Int
        var entries: [StepEntry]
    }

    /// The units of a saved run, first `savedInlineRecords` records, and the run's total step count.
    static func savedRunUnits(_ run: [CommandemChat.ChatMessage], tools: Bool) -> (units: [SavedRunUnit], total: Int) {
        let recs = Array(run.prefix(NoteLookCaps.savedInlineRecords))
        guard tools else {
            let units = recs.map { rec -> SavedRunUnit in
                // One line per step: a record that holds one step draws one line however its text wraps.
                let cap = min(max(1, rec.stepCount), NoteLookCaps.savedReasoningLines)
                let lines = thinkLines(rec, lineChars: NoteLookCaps.stepChars, maxLines: cap).lines
                return SavedRunUnit(steps: lines.count, entries: lines.map(StepEntry.thought))
            }
            return (units, reasoningStepCount(run))
        }
        // Only metadata scans the full run (already needed for total). A capped call whose known
        // result lies beyond the raw-record limit must be omitted as a whole step, not called shown.
        var calls = 0, callIDs: [String: Int] = [:], resultsBeyondCap: Set<String> = []
        for (index, rec) in run.enumerated() {
            if rec.historyActivityKind == "tool_call" {
                calls += 1
                if !rec.toolID.isEmpty { callIDs[rec.toolID, default: 0] += 1 }
            } else if index >= recs.count, rec.historyActivityKind == "tool_output", !rec.toolID.isEmpty {
                resultsBeyondCap.insert(rec.toolID)
            }
        }
        struct Group {
            var source: Int
            var steps: Int
            var records: [Int]
        }
        var groups: [Group] = [], callGroups: [Int: Int] = [:], exactGroups: [String: Int] = [:]
        for (index, rec) in recs.enumerated() where rec.historyActivityKind == "tool_call" {
            callGroups[index] = groups.count
            if !rec.toolID.isEmpty, callIDs[rec.toolID] == 1 { exactGroups[rec.toolID] = groups.count }
            groups.append(Group(source: index, steps: 1, records: [index]))
        }
        var latestCall: Int?, orphan: Int?
        for (index, rec) in recs.enumerated() {
            if let group = callGroups[index] { latestCall = group; continue }
            let group: Int
            if !rec.toolID.isEmpty, let exact = exactGroups[rec.toolID] {
                group = exact
            } else if !rec.toolID.isEmpty, callIDs[rec.toolID] != nil {
                // Its call is outside the prefix or its ID is ambiguous; never attach it to another call.
                continue
            } else if rec.toolID.isEmpty, let latestCall {
                group = latestCall // Older stored records had no ID: preserve the adjacent-call heuristic.
            } else {
                if orphan == nil {
                    orphan = groups.count
                    groups.append(Group(source: index, steps: calls == 0 ? 1 : 0, records: []))
                }
                group = orphan!
            }
            groups[group].records.append(index)
        }
        let retained = groups.filter { group in
            let call = recs[group.source]
            return call.historyActivityKind != "tool_call" || call.toolID.isEmpty
                || !resultsBeyondCap.contains(call.toolID)
        }.sorted { $0.source < $1.source }
        // Entries are built only for retained prefix records, never for the full run. The existing
        // 960-character allowance still admits/drops each complete unit atomically in stepsBlock.
        let units: [SavedRunUnit] = retained.map { group in
            let entries: [StepEntry] = group.records.compactMap { index in
                let rec = recs[index]
                var line = ChatHistoryRows.activityText(rec).replacingOccurrences(of: "\n", with: " ")
                guard !line.isEmpty else { return nil }
                if line.count > NoteLookCaps.stepChars { line = String(line.prefix(NoteLookCaps.stepChars)) + "\u{2026}" }
                if rec.historyActivityKind == "tool_output" {
                    let parsed = parseExit(line)
                    let failed = rec.historyReportedError || (parsed.code.map { $0 != 0 } ?? false)
                    return .result(code: parsed.code, failed: failed, text: parsed.rest)
                }
                if line.hasPrefix("Ran: ") { line = String(line.dropFirst(5)) }
                return .call(name: rec.toolName, command: line)
            }
            return SavedRunUnit(steps: group.steps, entries: entries)
        }
        return (units, max(calls, 1))
    }

    static func savedInline(_ run: [CommandemChat.ChatMessage], head: UUID, tools: Bool,
                            style: Style) -> (text: NSAttributedString, counts: SavedRunCounts) {
        let built = savedRunUnits(run, tools: tools)
        var counts = SavedRunCounts(total: built.total, shown: 0)
        let text = stepsBlock(steps: built.units.map(\.entries), count: built.total, head: head, open: true, style: style,
                              title: tools ? "Saved steps" : "Saved reasoning", icon: tools ? "\u{2699}" : "\u{2733}",
                              saved: true, records: run.count, unitSteps: built.units.map(\.steps), shownSteps: &counts.shown)
        return (text, counts)
    }

    /// One block for a run of steps. T1 (`.collapsed`): a disclosure line, then one list behind a thin rule
    /// in the agent's hue. T2 (`.timeline`, harness override for saved runs only; live thinking draws through
    /// `thinkTimeline`): header, then dotted steps on a vertical hairline.
    /// Saved runs are always open here and fold back to their summary line. `records` is the saved run's
    /// record count; each element of `steps` is then exactly one record.
    private static func stepsBlock(steps: [[StepEntry]], count: Int, head: UUID, open: Bool, style: Style,
                                   title: String, icon: String, saved: Bool,
                                   records: Int?, unitSteps: [Int]? = nil) -> NSAttributedString {
        var ignored = 0
        return stepsBlock(steps: steps, count: count, head: head, open: open, style: style, title: title, icon: icon,
                          saved: saved, records: records, unitSteps: unitSteps, shownSteps: &ignored)
    }

    /// `unitSteps` is how many steps each element of `steps` stands for (a saved run); `shownSteps` receives
    /// how many steps were drawn. `count` is the run's total, and the reader link is written from those two.
    private static func stepsBlock(steps: [[StepEntry]], count: Int, head: UUID, open: Bool, style: Style,
                                   title: String, icon: String, saved: Bool,
                                   records: Int?, unitSteps: [Int]?, shownSteps: inout Int) -> NSAttributedString {
        let look = effectiveLook(style, saved: saved)
        let pal = style.palette
        let level = style.colour
        let hue = pal.agent(named: style.agentName)
        let sizeSmall = max(style.bodySize - 2, 10)
        let textFont = NSFont.systemFont(ofSize: max(style.bodySize - 1, 11))
        let codeFont = NSFont.monospacedSystemFont(ofSize: max(style.bodySize - 2, 10), weight: .regular)
        let codeBold = NSFont.monospacedSystemFont(ofSize: max(style.bodySize - 2, 10), weight: .semibold)
        let toggle = linkURL(action: "toolrun", message: head)
        let labelInk = pal.noteInk(hue, on: pal.background)
        let meta = pal.noteInk(.meta, on: pal.background)
        let ink = pal.noteInk(.ink, on: pal.background)
        let linkInk = pal.noteInk(.link, on: pal.background)
        let codeFill = pal.codeChipFill
        let vivid = level.atLeast(.vivid)
        let codeInk = pal.noteInk(vivid ? .codeInk : .ink, on: codeFill)
        let passInk = level.atLeast(.balanced) ? pal.noteInk(.good, on: pal.background) : meta
        let failInk = pal.noteInk(.bad, on: pal.background)
        let out = NSMutableAttributedString()
        // A saved run's header sits exactly where its folded summary line sat (that line is drawn with 8pt
        // above it), so collapsing or expanding never moves the line the reader just clicked
        // (LiveTailTimelineTests saw a 2pt jump when this was 10).
        let headPara = para(before: saved ? 8 : 10, spacing: 3, indent: 0)
        func piece(_ s: String, color: NSColor, weight: NSFont.Weight = .regular, link: URL? = nil,
                   italic: Bool = false) -> NSAttributedString {
            var font = NSFont.systemFont(ofSize: sizeSmall, weight: weight)
            if italic { font = NSFontManager.shared.convert(font, toHaveTrait: .italicFontMask) }
            var a: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: color, .paragraphStyle: headPara]
            if let link { a[.link] = link }
            return NSAttributedString(string: s, attributes: a)
        }
        let unit = title == "Saved steps" ? "saved step" : "step"
        let noun = "\(count) \(unit)\(count == 1 ? "" : "s")"
        func plainText(_ e: StepEntry) -> String {
            switch e {
            case .thought(let t): return t
            case .call(let name, let cmd): return name.isEmpty ? cmd : name + "  " + cmd
            case .result(let code, let failed, let t):
                let status = code.map { "exit \($0)" } ?? (failed ? "failed" : "")
                return status + (t.isEmpty ? "" : (status.isEmpty ? "" : " \u{00B7} ") + t)
            }
        }
        let latest = steps.last(where: { !$0.isEmpty })?.last.map(plainText) ?? ""

        /// One entry as attributed text. `emphasised` marks the latest entry.
        func entry(_ e: StepEntry, emphasised: Bool, para p: NSParagraphStyle) -> NSAttributedString {
            let o = NSMutableAttributedString()
            func add(_ s: String, font: NSFont, color: NSColor, chip: Bool = false) {
                var a: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: color, .paragraphStyle: p]
                if chip { a[bandAttr] = BandDecoration(kind: .pill, color: pal.codeChipFill.withAlphaComponent(1), alpha: 1) }
                o.append(NSAttributedString(string: s, attributes: a))
            }
            switch e {
            case .thought(let t):
                add(t, font: emphasised ? NSFont.systemFont(ofSize: textFont.pointSize, weight: .medium) : textFont,
                    color: emphasised ? ink : meta)
            case .call(let name, let cmd):
                if !name.isEmpty { add(name + "  ", font: textFont, color: meta) }
                add("\u{00A0}" + cmd + "\u{00A0}", font: emphasised ? codeBold : codeFont, color: codeInk, chip: true)
            case .result(let code, let failed, let text):
                add("\u{21B3} ", font: textFont, color: meta)
                let statusInk = failed ? failInk : passInk
                let strong = NSFont.systemFont(ofSize: textFont.pointSize, weight: .semibold)
                if let code {
                    add("exit \(code)", font: NSFont.systemFont(ofSize: textFont.pointSize, weight: failed ? .semibold : .medium),
                        color: statusInk)
                    if failed { add(" FAIL", font: strong, color: failInk) }
                    if !text.isEmpty { add(" \u{00B7} ", font: textFont, color: meta) }
                } else if failed {
                    // No exit code: the word carries the failure, never the colour alone.
                    add("\u{2715} failed", font: strong, color: failInk)
                    if !text.isEmpty { add(" \u{00B7} ", font: textFont, color: meta) }
                }
                // Vivid colours the whole result line by status; Calm and Balanced colour the status word only.
                let resultInk = failed ? failInk : (vivid ? passInk : (emphasised ? ink : meta))
                var rest = text
                if failed, code != nil, rest.hasPrefix("FAIL") { rest = String(rest.dropFirst(4)).trimmingCharacters(in: .whitespaces) }
                add(rest, font: emphasised ? NSFont.systemFont(ofSize: textFont.pointSize, weight: .medium) : textFont,
                    color: resultInk)
            }
            return o
        }
        /// The reader link under a saved run: later steps, and the text a capped line left out. Its numbers
        /// are the header's: steps, never records.
        func tail(shown: Int, para p: NSParagraphStyle) -> NSAttributedString? {
            guard records != nil else { return nil }
            let total = count
            let more = max(0, total - shown)
            let label = (more > 0 ? "\(more) more  \u{00B7}  " : "") + "Show all \(total) in a window \u{203A}"
            let o = NSMutableAttributedString(string: label, attributes: [
                .font: NSFont.systemFont(ofSize: sizeSmall, weight: .semibold), .foregroundColor: linkInk,
                .paragraphStyle: p, .link: linkURL(action: "toolrunwindow", message: head)])
            o.append(NSAttributedString(string: "\n", attributes: [.paragraphStyle: p]))
            return o
        }

        switch look {
        case .today, .shipped, .collapsed:
            out.append(piece(icon + " " + title, color: labelInk, weight: .semibold, link: toggle))
            out.append(piece(" \u{00B7} \(noun)", color: meta, link: toggle))
            if !open {
                let last = latest.count > 80 ? String(latest.prefix(80)) + "\u{2026}" : latest
                out.append(piece(" \u{00B7} last: ", color: meta, link: toggle))
                out.append(piece(last, color: ink, link: toggle, italic: true))
            }
            out.append(piece("  " + (saved ? "Collapse " : "") + (open ? "\u{25B4}" : "\u{25BE}") + "\n", color: linkInk, link: toggle))
            guard open else { return out }
            let list = NSMutableAttributedString()
            let listPara = para(before: 0, spacing: 2, indent: 16, tail: -12)
            var shownRecords = 0
            if saved {
                // Whole records, in order, until the block would outgrow its reading allowance.
                let reserve = out.length + NoteLookCaps.savedInlineTailChars
                for (index, step) in steps.enumerated() {
                    let chunk = NSMutableAttributedString()
                    for e in step {
                        chunk.append(entry(e, emphasised: false, para: listPara))
                        chunk.append(NSAttributedString(string: "\n", attributes: [.paragraphStyle: listPara]))
                    }
                    if reserve + list.length + chunk.length > NoteLookCaps.savedInlineChars { break }
                    list.append(chunk)
                    shownRecords += unitSteps.map { index < $0.count ? $0[index] : 1 } ?? 1
                }
                shownSteps = shownRecords
            } else {
                let all = steps.flatMap { $0 }
                let shown = Array(all.suffix(NoteLookCaps.openSteps))
                if all.count > shown.count {
                    list.append(NSAttributedString(string: "\(all.count - shown.count) more\n", attributes: [
                        .font: textFont, .foregroundColor: meta, .paragraphStyle: listPara]))
                }
                for (i, e) in shown.enumerated() {
                    list.append(entry(e, emphasised: i == shown.count - 1, para: listPara))
                    list.append(NSAttributedString(string: "\n", attributes: [.paragraphStyle: listPara]))
                }
            }
            if list.length > 0 {
                let range = NSRange(location: 0, length: max(0, list.length - 1))
                list.addAttribute(bubbleAttr, value: BubbleDecoration(fill: pal.color(hue), isUser: false, messageID: nil,
                                                                      treatment: .rule,
                                                                      providerGradient: ProviderIdentityPalette.decoration(style.agentName,
                                                                          level: style.colour, background: pal.background)), range: range)
                out.append(list)
            }
            if let t = tail(shown: shownRecords, para: listPara) { out.append(t) }
            return out
        case .timeline:
            out.append(piece(icon + " " + title, color: labelInk, weight: .semibold))
            out.append(piece(" \u{00B7} \(noun)", color: meta))
            if saved {
                out.append(piece("  Collapse \u{25B4}\n", color: linkInk, link: toggle))
            } else if steps.count > NoteLookCaps.timelineClosedSteps {
                out.append(piece("  " + (open ? "Show fewer \u{25B4}" : "Show all \u{25BE}") + "\n", color: linkInk, link: toggle))
            } else {
                out.append(piece("\n", color: meta))
            }
            let limit = open ? NoteLookCaps.openSteps : NoteLookCaps.timelineClosedSteps
            let shown = saved ? Array(steps.prefix(limit)) : Array(steps.suffix(limit))
            let list = NSMutableAttributedString()
            let stepPara = NSMutableParagraphStyle()
            stepPara.paragraphSpacing = 3
            stepPara.firstLineHeadIndent = 0
            stepPara.headIndent = 18
            stepPara.tailIndent = -12
            stepPara.tabStops = [NSTextTab(textAlignment: .left, location: 18, options: [:])]
            if !saved, steps.count > shown.count {
                list.append(NSAttributedString(string: "\u{00B7}\t\(steps.count - shown.count) more\n", attributes: [
                    .font: textFont, .foregroundColor: meta,
                    .paragraphStyle: timelineDotPara(stepPara, dot: "\u{00B7}", font: textFont)]))
            }
            // Owner decision 2026-12-09 (as for Thinking): a lone step is plain text, no dot and no hanging
            // indent; dots (and so the hairline between them) start at two.
            let lone = steps.count == 1 && count == 1
            let plainPara = NSMutableParagraphStyle()
            plainPara.setParagraphStyle(stepPara)
            plainPara.headIndent = 0
            plainPara.tabStops = []
            for (i, step) in shown.enumerated() {
                let isLast = i == shown.count - 1
                let rowPara: NSParagraphStyle
                if lone {
                    rowPara = plainPara
                } else {
                    rowPara = timelineDotPara(stepPara, dot: isLast ? "\u{25CF}" : "\u{2022}",
                                              font: NSFont.systemFont(ofSize: isLast ? 9 : 6))
                    list.append(NSAttributedString(string: isLast ? "\u{25CF}" : "\u{2022}", attributes: [
                        .font: NSFont.systemFont(ofSize: isLast ? 9 : 6), .foregroundColor: isLast ? labelInk : meta,
                        .paragraphStyle: rowPara]))
                    list.append(NSAttributedString(string: "\t", attributes: [.paragraphStyle: rowPara]))
                }
                for (j, e) in step.enumerated() {
                    if j > 0 { list.append(NSAttributedString(string: " \u{00B7} ", attributes: [
                        .font: textFont, .foregroundColor: meta, .paragraphStyle: rowPara])) }
                    list.append(entry(e, emphasised: isLast, para: rowPara))
                }
                list.append(NSAttributedString(string: "\n", attributes: [.paragraphStyle: rowPara]))
            }
            let range = NSRange(location: 0, length: max(0, list.length - 1))
            list.addAttribute(bubbleAttr, value: BubbleDecoration(fill: pal.color(hue), isUser: false, messageID: nil,
                                                                  treatment: .hairline), range: range)
            out.append(list)
            let drawn = unitSteps.map { $0.prefix(shown.count).reduce(0, +) } ?? shown.count
            shownSteps = drawn
            if let t = tail(shown: min(drawn, count), para: para(before: 0, spacing: 2, indent: 18)) { out.append(t) }
            return out
        }
    }
}

extension TranscriptDoc {
    /// The id a "Show all N in a window" click carries: the run's id under a fixed mask, so the reader
    /// request travels through the SAME run-click route as a toggle without a flag held across the call
    /// (it used to be a mutable global set around the callback). The mask is its own inverse and differs
    /// from `allStepsKey`'s, so a window key never equals a message id or a step key.
    static func windowKey(_ id: UUID) -> UUID {
        var b = id.uuid
        b.1 ^= 0x3C; b.14 ^= 0xC3
        return UUID(uuid: b)
    }

    /// The saved-activity reader rows a run click opens. Under the legacy look a plain "toolrun" click
    /// opens the reader. Under the shipped look a plain click expands in place (nil here) and only a
    /// window key, which names a saved run of this document, opens the reader.
    static func legacyWindowRows(_ id: UUID, messages: [CommandemChat.ChatMessage],
                                 newMarker: Date?) -> [CommandemChat.ChatMessage]? {
        if HarnessLookSwitch.think == .today {
            return savedRunDetailsMessages(id, messages: messages, newMarker: newMarker)
        }
        let run = windowKey(id)
        guard messages.contains(where: { $0.id == run }) else { return nil }
        return savedRunDetailsMessages(run, messages: messages, newMarker: newMarker)
    }

    /// The run a click names: the id itself when it is a row of `messages`, else the run behind a window key.
    static func runClickTarget(_ id: UUID, messages: [CommandemChat.ChatMessage]) -> UUID {
        if messages.contains(where: { $0.id == id }) { return id }
        let run = windowKey(id)
        return messages.contains(where: { $0.id == run }) ? run : id
    }
}

extension TranscriptDoc {
    /// Whether a user header carries the exchange hairline. Only in looks whose user turns are NOT bubbles
    /// (Page, Console), only at Balanced and above, and only when the previous CONTENT item is an assistant
    /// reply with visible prose: never between two user messages, never when only tool rows, thinking or
    /// chrome sit between, never above the first message, never on a steering message. In a bubble look
    /// (Conversation) the right-aligned bubble and header already mark the turn.
    #if DEBUG
    /// Test control: the pre-fix rule (a hairline above every ungrouped user header at Balanced+).
    nonisolated(unsafe) static var legacyExchangeRuleForTesting = false
    #endif

    static func exchangeRule(_ messages: [CommandemChat.ChatMessage], at i: Int, style: Style) -> Bool {
        #if DEBUG
        if legacyExchangeRuleForTesting { return style.colour.atLeast(.balanced) && messages[i].role == "user" && i > 0 }
        #endif
        guard style.colour.atLeast(.balanced), !style.rowLook.userBubbled, i > 0 else { return false }
        let m = messages[i]
        guard m.role == "user", !m.steering else { return false }
        var j = i - 1
        while j >= 0 {
            let role = messages[j].role
            if role == "user" || role == "assistant" { break }
            j -= 1
        }
        guard j >= 0, messages[j].role == "assistant" else { return false }
        return !messages[j].text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }
}
