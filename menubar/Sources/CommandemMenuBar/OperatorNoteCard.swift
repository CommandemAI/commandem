import AppKit
import Foundation
import SwiftUI

/// Presentation-only view of a delivered operator note (see
/// `AnnounceWatch.composed`). The agent's input is NEVER derived from this:
/// the model still receives the exact composed text, hint included. This type
/// only recognises the shape so the transcript can paint a readable card.
///
/// Conservative by construction: any shape that is not exactly one of the
/// delivered formats returns nil and the caller renders the text unchanged.
struct OperatorNoteCard: Equatable {
    /// "@name" when the sender had a permanent name, else the exact address.
    let senderLabel: String
    /// The sender's lane address when the note carried one (diagnostics).
    let laneAddress: String?
    /// The note body, exactly as written by the sender.
    let message: String
    let suggestedReplies: [String]
    /// The shell command the delivered hint offers for answering, if any.
    let replyCommand: String?
    /// The trailing "Lane instructions: <path>" line named-lane deliveries
    /// append (NamedAnnounceWatch.composed), kept for the disclosure only.
    var laneInstructions: String? = nil
    /// The sender tab's declared role id from the header's ` as <role>`
    /// suffix; nil when absent. Always one of `MascotPersona.roleIDs`.
    var roleID: String? = nil
    /// True for the exact `[operator from the owner]` header: the human owner
    /// sent it. Never combined with a role, reply hint or lane address.
    var fromOwner: Bool = false
    /// True for a bare `[operator]` header carried by automatic provenance: a system notice from
    /// Commandem itself (a rename notice, for one), not a lane's or the owner's note.
    var isSystem: Bool = false

    static let ownerLabel = "the owner"
    static let systemLabel = "Commandem"
    /// The fixed lane-rules path named-lane deliveries append (NamedAnnounceWatch.composed).
    static let laneRulesPath = "~/Library/Application Support/commandem/orchestration/lane-rules.md"
    private static let systemStem = "[note] "
    /// Notes delivered before 2026-11-30 used the operator label for every sender.
    private static let legacySystemStem = "[operator] "

    private static let headerStem = "[operator from "
    private static let peerStem = AnnounceWatch.peerStem
    private static let optionsStem = "\n\nSuggested replies: "
    private static let hintStem = "\n\n(To reply to "
    private static let laneStem = "\n\nLane instructions: "
    private static let boardStem = "\n\n(Sender label "

    /// `body` is the already marker-stripped text (see
    /// `ChatAutomaticReason.presentation`).
    static func parse(_ fullBody: String) -> OperatorNoteCard? {
        let isPeer = fullBody.hasPrefix(peerStem)
        guard isPeer || fullBody.hasPrefix(headerStem) else { return nil }
        let stemCount = isPeer ? peerStem.count : headerStem.count
        // Peel ONE trailing single-line lane-instructions paragraph (named
        // lanes append it after the reply hint); anything stranger fails the
        // strict parse below and renders as plain text.
        var body = fullBody
        var lane: String?
        if let r = body.range(of: laneStem, options: .backwards),
           !body[r.upperBound...].contains("\n") {
            lane = String(body[r.upperBound...])
            body = String(body[..<r.lowerBound])
        }
        let afterStem = body.dropFirst(stemCount)
        guard let close = afterStem.firstIndex(of: "]"),
              !afterStem[..<close].contains("\n") else { return nil }
        var label = String(afterStem[..<close])
        let isOwner = !isPeer && label == ownerLabel
        if isPeer && label == ownerLabel { return nil }
        var roleID: String?
        if !isOwner, let r = label.range(of: " as ", options: .backwards) {
            let id = String(label[r.upperBound...])
            guard MascotPersona.roleIDs.contains(id) else { return nil }
            roleID = id
            label = String(label[..<r.lowerBound])
        }
        guard isOwner || validLabel(label) else { return nil }
        var rest = String(afterStem[close...].dropFirst())
        guard rest.hasPrefix(" ") else { return nil }
        rest.removeFirst()
        if isPeer {
            // A peer note must carry its fixed notice; anything else renders as plain text.
            let notice = AnnounceWatch.peerNotice + "\n\n"
            guard rest.hasPrefix(notice) else { return nil }
            rest.removeFirst(notice.count)
        }

        var command: String?
        var address: String?
        if isOwner, rest.contains(hintStem) || rest.contains(boardStem) || lane != nil { return nil }
        if let r = rest.range(of: hintStem, options: .backwards) {
            guard let parsed = parseHint(String(rest[r.lowerBound...].dropFirst(2))) else { return nil }
            command = parsed.command
            address = parsed.address
            rest = String(rest[..<r.lowerBound])
        } else if let r = rest.range(of: boardStem, options: .backwards) {
            let tail = String(rest[r.lowerBound...].dropFirst(2))
            guard tail.hasSuffix(" is not a chat address; coordinate through the project board.)"),
                  !tail.dropFirst().contains("\n") else { return nil }
            rest = String(rest[..<r.lowerBound])
        }

        var options: [String] = []
        if let r = rest.range(of: optionsStem, options: .backwards) {
            let list = rest[r.upperBound...]
            if !list.contains("\n") {
                options = list.components(separatedBy: " | ").filter { !$0.isEmpty }
                if !options.isEmpty { rest = String(rest[..<r.lowerBound]) } else { options = [] }
            }
        }
        guard !rest.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        return OperatorNoteCard(senderLabel: label, laneAddress: address, message: rest,
                                suggestedReplies: options, replyCommand: command,
                                laneInstructions: lane, roleID: roleID, fromOwner: isOwner)
    }

    /// The card for a note whose PROVENANCE is already `.operatorNote` (the caller checked
    /// `ChatAutomaticReason`, never the text): a headed note parses strictly; a bare `[operator]`
    /// header is a system notice from Commandem. Never call this on text without that provenance:
    /// an owner who types "[operator] ..." must stay a plain message.
    static func parseMarked(_ fullBody: String) -> OperatorNoteCard? {
        parse(fullBody) ?? parseSystem(fullBody)
    }

    private static func parseSystem(_ fullBody: String) -> OperatorNoteCard? {
        guard let stem = [systemStem, legacySystemStem].first(where: { fullBody.hasPrefix($0) }) else { return nil }
        var rest = String(fullBody.dropFirst(stem.count))
        var lane: String?
        if let r = rest.range(of: laneStem, options: .backwards), !rest[r.upperBound...].contains("\n") {
            lane = String(rest[r.upperBound...])
            rest = String(rest[..<r.lowerBound])
        }
        guard !rest.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        return OperatorNoteCard(senderLabel: systemLabel, laneAddress: nil, message: rest,
                                suggestedReplies: [], replyCommand: nil,
                                laneInstructions: lane, isSystem: true)
    }

    /// The card for a stored message, or nil (display decision shared by the
    /// document renderer and the SwiftUI row so they cannot disagree).
    static func card(for m: CommandemChat.ChatMessage) -> OperatorNoteCard? {
        guard m.role == "user" else { return nil }
        let p = ChatAutomaticReason.presentation(role: m.role, known: m.automaticReason,
                                                 historical: m.historical, text: m.text)
        guard p.reason == .operatorNote else { return nil }
        return parseMarked(p.body)
    }

    private static func validLabel(_ s: String) -> Bool {
        if s.hasPrefix("@") {
            return s.dropFirst().range(of: "^[a-z][a-z0-9-]{0,47}$", options: .regularExpression) != nil
        }
        return s.range(of: "^[A-Za-z0-9._:+-]+(@[A-Za-z0-9._:-]+)?$", options: .regularExpression) != nil
    }

    private static func parseHint(_ hint: String) -> (command: String, address: String?)? {
        guard hint.hasPrefix("(To reply to "), hint.hasSuffix(")"), !hint.contains("\n") else { return nil }
        let inner = String(hint.dropFirst("(To reply to ".count).dropLast())
        guard let colon = inner.range(of: " only: commandem announce --to ") else { return nil }
        let who = String(inner[..<colon.lowerBound])
        guard validLabel(who.hasPrefix("@") ? who : who) else { return nil }
        var cmd = "commandem announce --to " + inner[colon.upperBound...]
        var address: String?
        let tail = "; its current lane address is "
        if let t = cmd.range(of: tail, options: .backwards) {
            let addr = String(cmd[t.upperBound...])
            guard validLabel(addr) else { return nil }
            address = addr
            cmd = String(cmd[..<t.lowerBound])
        }
        guard cmd.hasSuffix("\"<your reply>\""), cmd.contains(" --yes -- ") else { return nil }
        return (cmd, address)
    }

    // MARK: Display

    /// What the Reply action puts in the composer for the owner to edit.
    var replyDraft: String { "Reply to \(displayLabel) (use the announce command from their note): " }

    /// Relative stamp for the card header. Deterministic given `now`.
    static func relativeStamp(_ date: Date, now: Date) -> String {
        let s = now.timeIntervalSince(date)
        if s < 60 { return "just now" }
        if s < 3600 { return "\(Int(s / 60)) min ago" }
        if s < 86_400 { return "\(Int(s / 3600)) h ago" }
        return ChatMessageRow.chatTimestamp(date)
    }

    /// Short human label: "@name" unchanged; "codex@8a60477f-..." becomes
    /// "codex 8a60477f" so an address never paints a UUID wall.
    var displayLabel: String {
        if senderLabel.hasPrefix("@") { return senderLabel }
        let parts = senderLabel.components(separatedBy: "@")
        guard parts.count == 2 else { return senderLabel }
        return parts[0] + " " + String(parts[1].prefix(8))
    }
}

extension OperatorNoteCard {
    /// Copy uses the readable note body and suggestions; input wire bytes stay unchanged.
    static func readableCopy(_ m: CommandemChat.ChatMessage) -> String {
        guard let card = card(for: m) else { return m.text }
        return card.suggestedReplies.isEmpty ? card.message
            : card.message + "\n\nSuggested replies: " + card.suggestedReplies.joined(separator: " \u{00B7} ")
    }

    /// The link actions a note card's buttons carry.
    static let actionNames: Set<String> = ["notereply", "notecopy", "notetab"]

    /// Runs one note action. ONE implementation for every renderer that draws the card (the settled
    /// document, the live tail's fragment host, the AppKit transcript): before this only the opt-in AppKit
    /// transcript handled them, so in the default renderer a Reply click fell through to the OS as an
    /// unopenable `commandem-msg://` URL. False means the action did not apply (never "leak the link").
    @discardableResult
    static func perform(_ action: String, message m: CommandemChat.ChatMessage, actions: ChatRowActions) -> Bool {
        switch action {
        case "notereply":
            // Prefill the composer (never auto-send), in FRONT of anything already typed: a plain load
            // replaced a draft in progress (re-audit 2026-11-13). Fixtures without a prefix sink load it.
            guard let card = card(for: m), card.replyCommand != nil else { return false }
            if let prefix = actions.prefixComposer {
                prefix(card.replyDraft)
            } else {
                actions.copyToComposer(card.replyDraft)
            }
            return true
        case "notecopy":
            guard let card = card(for: m), let command = card.replyCommand else { return false }
            NSPasteboard.general.clearContents()
            return NSPasteboard.general.setString(command, forType: .string)
        case "notetab":
            // Resolved at click time: only a tab that is open right now.
            // Link clicks arrive on the main thread (the same assumption the AppKit transcript makes).
            guard let tab = MainActor.assumeIsolated({ OperatorNoteSender.resolve(for: m)?.tab }),
                  let open = actions.openSenderTab else { return false }
            open(tab)
            return true
        default:
            return false
        }
    }
}

extension TranscriptDoc {
    /// The card as ONE attributed run set inside the document (no composed
    /// rows). Header line, wrapped plain-text body (folded past the same
    /// content caps as any bubble), suggested replies, and a disclosure link
    /// for the reply command that reuses the existing "fold" action.
    static func operatorNoteFragment(_ card: OperatorNoteCard, m: CommandemChat.ChatMessage,
                                     style: Style, grouped: Bool, expanded: Bool,
                                     now: Date = Date(), automaticCaption: String? = nil) -> NSAttributedString {
        if style.noteLook != .today {
            return noteVariantFragment(card, m: m, style: style, grouped: grouped, expanded: expanded,
                                       now: now, automaticCaption: automaticCaption)
        }
        let out = NSMutableAttributedString()
        let headPara = para(before: grouped ? 8 : 16, spacing: 7)
        let small = NSFont.systemFont(ofSize: max(style.bodySize - 2, 10), weight: .semibold)
        // Avatar: a cached, appearance-following bitmap (one attachment; no
        // per-render drawing). Sender resolution is cached with the fragment.
        let side = OperatorNoteAvatar.cardSide
        let (sender, avatarImage) = OperatorNoteSender.forRender(card: card, px: side,
            level: style.colour, providerSeeds: style.providerSeeds)
        if let avatarImage {
            let avatar = NoteAvatarAttachment(image: avatarImage, side: side, baseline: -(side * 0.31))
            let avatarRun = NSMutableAttributedString(attachment: avatar)
            avatarRun.addAttribute(.paragraphStyle, value: headPara, range: NSRange(location: 0, length: avatarRun.length))
            out.append(avatarRun)
        }
        var titleAttrs: [NSAttributedString.Key: Any] = [
            .font: small, .foregroundColor: NSColor.labelColor, .paragraphStyle: headPara]
        if sender.isOwner { titleAttrs[.foregroundColor] = NSColor.controlAccentColor }
        if sender.isSystem { titleAttrs[.foregroundColor] = NSColor.secondaryLabelColor }
        if sender.tab != nil {
            titleAttrs[.link] = linkURL(action: "notetab", message: m.id)
            titleAttrs[.foregroundColor] = NSColor.linkColor
        }
        out.append(NSAttributedString(string: "  " + sender.title, attributes: titleAttrs))
        let stampAttributes: [NSAttributedString.Key: Any] = [
            .font: NSFont.systemFont(ofSize: max(style.bodySize - 3, 9)),
            .foregroundColor: NSColor.tertiaryLabelColor, .paragraphStyle: headPara,
        ]
        out.append(NSAttributedString(
            string: (sender.isOwner ? "  you \u{00B7} " : sender.isSystem ? "  system \u{00B7} " : "  note \u{00B7} ") + OperatorNoteCard.relativeStamp(m.timestamp, now: now),
            attributes: stampAttributes))
        if let automaticCaption {
            out.append(NSAttributedString(string: "  " + automaticCaption, attributes: stampAttributes))
        }
        if style.showInfoDot { out.append(infoDot(m.id, automatic: true, style: style, paragraph: headPara)) }
        out.append(NSAttributedString(string: "\n", attributes: stampAttributes))

        let folded = ChatMessageRow.shouldFold(card.message) && !expanded
        let shown = folded ? ChatMessageRow.foldedPreview(card.message) : card.message
        let body = NSMutableAttributedString()
        let bodyPara = NSMutableParagraphStyle()
        bodyPara.paragraphSpacing = 7
        bodyPara.tailIndent = -bubbleInset
        body.append(NSAttributedString(string: shown, attributes: [
            .font: style.body, .foregroundColor: NSColor.labelColor, .paragraphStyle: bodyPara]))
        // An incoming lane note links known Missions, commits, branches and lanes (the
        // owner's own note stays plain); a fenced block in the raw text is left alone.
        if !card.fromOwner {
            linkOutsideFences(body) { part in
                linkBareMissionIDs(part)
                linkChatRefs(part)
            }
        }
        if !card.suggestedReplies.isEmpty {
            body.append(NSAttributedString(
                string: "\nSuggested replies: " + card.suggestedReplies.joined(separator: "  \u{00B7}  "),
                attributes: [.font: italicizedBody(style), .foregroundColor: NSColor.secondaryLabelColor,
                             .paragraphStyle: bodyPara]))
        }
        body.addAttribute(bubbleAttr,
            value: BubbleDecoration(fill: .clear, isUser: false, messageID: m.id,
                                    foldable: ChatMessageRow.shouldFold(card.message)),
            range: NSRange(location: 0, length: body.length))
        out.append(body)
        out.append(NSAttributedString(string: "\n"))

        func link(_ title: String) -> NSAttributedString {
            NSAttributedString(string: title + "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 10), .link: linkURL(action: "fold", message: m.id),
                .foregroundColor: NSColor.linkColor, .underlineStyle: NSUnderlineStyle.single.rawValue,
                .paragraphStyle: para(before: 2)])
        }
        if folded {
            out.append(NSAttributedString(string: "\u{2026} folded (\(card.message.count) chars) \u{00B7} ",
                attributes: [.font: NSFont.systemFont(ofSize: 10), .foregroundColor: NSColor.tertiaryLabelColor]))
            out.append(link("Show full message"))
        } else if expanded, ChatMessageRow.shouldFold(card.message) {
            out.append(link("Fold"))
        }
        if card.isSystem, let path = card.laneInstructions {
            out.append(laneInstructionsLine(path, font: NSFont.systemFont(ofSize: 10), ink: .secondaryLabelColor,
                                            linkInk: .linkColor, para: para(before: 2)))
        }
        if let cmd = card.replyCommand {
            out.append(NSAttributedString(string: "Reply", attributes: [
                .font: NSFont.systemFont(ofSize: 10, weight: .semibold),
                .link: linkURL(action: "notereply", message: m.id),
                .foregroundColor: NSColor.linkColor, .underlineStyle: NSUnderlineStyle.single.rawValue,
                .paragraphStyle: para(before: 2)]))
            out.append(NSAttributedString(string: "  \u{00B7}  ", attributes: [
                .font: NSFont.systemFont(ofSize: 10), .foregroundColor: NSColor.tertiaryLabelColor]))
            out.append(link(expanded ? "Hide reply command" : "Show reply command"))
            if expanded {
                let mono = NSFont.monospacedSystemFont(ofSize: 10, weight: .regular)
                var detail = cmd
                if let a = card.laneAddress { detail += "\n(current lane address: \(a))" }
                if let l = card.laneInstructions { detail += "\nLane instructions: \(l)" }
                out.append(NSAttributedString(string: detail + "\n", attributes: [
                    .font: mono, .foregroundColor: NSColor.secondaryLabelColor,
                    .paragraphStyle: para(before: 2, spacing: 2)]))
            }
        }
        return out
    }

    private static func italicizedBody(_ style: Style) -> NSFont {
        NSFontManager.shared.convert(style.body, toHaveTrait: .italicFontMask)
    }
}

/// SwiftUI twin of `TranscriptDoc.operatorNoteFragment`, for the rows that
/// still render through `ChatMessageRow` (short chats, option-choice rows).
/// One value-driven view: no polled or token-rate reads. The relative stamp is
/// computed when the row body evaluates, like the row's own timestamp footer.
struct OperatorNoteCardView: View {
    @Environment(\.transcriptLook) private var look
    @Environment(\.transcriptPalette) private var palette
    let card: OperatorNoteCard
    let sender: OperatorNoteSender
    let automaticCaption: String?
    let timestamp: Date
    let expanded: Bool
    let bodySize: CGFloat
    let design: Font.Design
    let onToggle: () -> Void
    let onReply: () -> Void
    var onOpenTab: ((OperatorNoteSender.TabTarget) -> Void)? = nil
    /// Opens an absolute file path (the system notice's lane-rules link); the row passes its file opener.
    var onOpenPath: ((String) -> Void)? = nil

    var body: some View {
        let folded = ChatMessageRow.shouldFold(card.message) && !expanded
        let shown = folded ? ChatMessageRow.foldedPreview(card.message) : card.message
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 4) {
                Image(nsImage: OperatorNoteAvatar.dynamicImage(for: sender, px: OperatorNoteAvatar.cardSide,
                    level: look.colour, providerSeeds: palette?.providerSeeds ?? .production))
                    .resizable().frame(width: OperatorNoteAvatar.cardSide, height: OperatorNoteAvatar.cardSide)
                    .accessibilityHidden(true)
                if let tab = sender.tab, let onOpenTab {
                    Button(sender.title) { onOpenTab(tab) }
                        .buttonStyle(.link)
                        .font(.system(size: max(bodySize - 2, 10), weight: .semibold))
                } else {
                    Text(sender.title).font(.system(size: max(bodySize - 2, 10), weight: .semibold))
                }
                Text((sender.isOwner ? "you \u{00B7} " : sender.isSystem ? "system \u{00B7} " : "note \u{00B7} ") + OperatorNoteCard.relativeStamp(timestamp, now: Date()))
                    .font(.system(size: max(bodySize - 3, 9))).foregroundStyle(.tertiary)
            }
            if let automaticCaption {
                Text(automaticCaption)
                    .font(.system(size: max(bodySize - 3, 9))).foregroundStyle(.secondary)
            }
            Text(shown).font(.system(size: bodySize, design: design)).textSelection(.enabled)
            if !card.suggestedReplies.isEmpty {
                Text("Suggested replies: " + card.suggestedReplies.joined(separator: "  \u{00B7}  "))
                    .font(.system(size: bodySize, design: design).italic()).foregroundStyle(.secondary)
            }
            if card.isSystem, let path = card.laneInstructions {
                HStack(spacing: 0) {
                    Text("Lane instructions: ").foregroundStyle(.secondary)
                    if path == OperatorNoteCard.laneRulesPath {
                        Button(path) { onOpenPath?((path as NSString).expandingTildeInPath) }
                            .buttonStyle(.link)
                    } else {
                        Text(path).foregroundStyle(.secondary)
                    }
                }
                .font(.system(size: 10))
            }
            HStack(spacing: 6) {
                if ChatMessageRow.shouldFold(card.message) {
                    Button(expanded ? "Fold" : "Show full message", action: onToggle)
                }
                if card.replyCommand != nil {
                    Button("Reply", action: onReply)
                    Button(expanded ? "Hide reply command" : "Show reply command", action: onToggle)
                }
            }
            .font(.system(size: 10)).buttonStyle(.link)
            if expanded, let cmd = card.replyCommand {
                Text(cmd + (card.laneAddress.map { "\n(current lane address: \($0))" } ?? "")
                     + (card.laneInstructions.map { "\nLane instructions: \($0)" } ?? ""))
                    .font(.system(size: 10, design: .monospaced)).foregroundStyle(.secondary)
                    .textSelection(.enabled)
            }
        }
        .padding(EdgeInsets(top: Space.sm, leading: Space.md, bottom: Space.sm, trailing: Space.md))
        .background((sender.isOwner ? Color.accentColor : sender.isSystem ? Color.secondary : Color.orange).opacity(0.10), in: RoundedRectangle(cornerRadius: 10))
    }
}
