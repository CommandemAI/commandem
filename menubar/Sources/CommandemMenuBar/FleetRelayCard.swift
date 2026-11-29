import AppKit
import Foundation

/// A relayed fleet item in the Admiral's chat: an owner step the app posted
/// for the owner to answer. It is posted as a user turn so the Admiral sees
/// it, but it is not something the owner typed, so the transcript draws it as
/// an inset card with the Admiral accent instead of an owner bubble.
///
/// Presentation only: the stored and sent text are untouched, and any shape
/// that is not exactly the owner-step post parses to nil and renders as before.
/// The post's format is Go's (`internal/admiral/steps.go` stepMessage): an
/// optional leading `@handle `, the `[commandem owner step <task>]` marker, a
/// title line, an instruction paragraph for the Admiral, then meta and prose.
struct FleetRelayCard: Equatable {
    /// (owner request), the card's kind label.
    let kindLabel: String
    let project: String
    let title: String
    /// Meta line and prose, without the instruction paragraph addressed to the Admiral.
    let body: String

    static let marker = "[commandem owner step "
    private static let instructionStem = "Show this step to the owner as written"

    static func parse(_ text: String) -> FleetRelayCard? {
        var rest = Substring(text.trimmingCharacters(in: .whitespacesAndNewlines))
        if rest.hasPrefix("@"), let space = rest.firstIndex(of: " ") { rest = rest[rest.index(after: space)...] }
        guard rest.hasPrefix(marker), let close = rest.firstIndex(of: "]") else { return nil }
        let after = rest[rest.index(after: close)...].drop(while: { $0 == " " })
        let stem = "Owner step from "
        guard after.hasPrefix(stem) else { return nil }
        let paragraphs = after.dropFirst(stem.count).components(separatedBy: "\n\n")
        guard let first = paragraphs.first, !first.contains("\n"),
              let colon = first.range(of: ": ") else { return nil }
        let project = String(first[..<colon.lowerBound])
        let title = String(first[colon.upperBound...])
        guard !project.isEmpty, !title.isEmpty else { return nil }
        let kept = paragraphs.dropFirst().filter { !$0.hasPrefix(instructionStem) }
        return FleetRelayCard(kindLabel: "Owner step", project: project, title: title,
                              body: kept.joined(separator: "\n\n"))
    }
}

extension TranscriptDoc {
    /// The card as one attributed run set in the document (no composed rows):
    /// an accent header, the title, then meta and prose, on a tinted inset card
    /// with a leading accent. Body length follows the same fold caps as a bubble.
    static func fleetRelayFragment(_ card: FleetRelayCard, m: CommandemChat.ChatMessage,
                                   style: Style, grouped: Bool, expanded: Bool) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let accent = NSColor.controlAccentColor
        let inset: CGFloat = bubbleInset
        let headPara = para(before: grouped ? 8 : 16, spacing: 4, indent: inset, tail: -12)
        out.append(NSAttributedString(
            string: card.kindLabel.uppercased() + "  \u{00B7}  " + card.project + "\n",
            attributes: [.font: NSFont.systemFont(ofSize: max(style.bodySize - 3, 9), weight: .semibold),
                         .foregroundColor: accent, .paragraphStyle: headPara]))
        let bodyPara = para(spacing: 7, indent: inset, tail: -12)
        let folded = ChatMessageRow.shouldFold(card.body) && !expanded
        let shown = folded ? ChatMessageRow.foldedPreview(card.body) : card.body
        let body = NSMutableAttributedString()
        body.append(NSAttributedString(
            string: card.title + (shown.isEmpty ? "" : "\n"),
            attributes: [.font: NSFont.systemFont(ofSize: style.bodySize, weight: .semibold),
                         .foregroundColor: NSColor.labelColor, .paragraphStyle: bodyPara]))
        if !shown.isEmpty {
            body.append(NSAttributedString(
                string: shown,
                attributes: [.font: style.body, .foregroundColor: NSColor.secondaryLabelColor,
                             .paragraphStyle: bodyPara]))
        }
        body.addAttribute(bubbleAttr,
            value: BubbleDecoration(fill: accent, isUser: false, messageID: m.id,
                                    foldable: ChatMessageRow.shouldFold(card.body),
                                    treatment: .accentCard, rail: accent),
            range: NSRange(location: 0, length: body.length))
        out.append(body)
        out.append(NSAttributedString(string: "\n"))
        if ChatMessageRow.shouldFold(card.body) {
            out.append(NSAttributedString(
                string: (folded ? "Show full step" : "Show less") + "\n",
                attributes: [.font: NSFont.systemFont(ofSize: 10), .link: linkURL(action: "fold", message: m.id),
                             .foregroundColor: NSColor.linkColor, .paragraphStyle: para(before: 2, indent: inset)]))
        }
        return out
    }
}
