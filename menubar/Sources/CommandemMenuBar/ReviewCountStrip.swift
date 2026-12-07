import AppKit

/// The one-line Review count strip (spec section 2): "3 to decide · 2 verified · 1 failed · Pull requests:
/// could not read (why)". A zero count is omitted. An unknown or failed source is never omitted. Counts that
/// filter the list are link runs (`commandem-review://filter/<name>`, the ReviewFilter raw value).
enum ReviewCountStrip {
    static let linkScheme = "commandem-review"

    static func line(_ counts: ReviewTileCounts) -> NSAttributedString {
        let font = NSFont.systemFont(ofSize: NSFont.systemFontSize)
        let out = NSMutableAttributedString()
        func sep() {
            if out.length > 0 {
                out.append(NSAttributedString(string: " \u{00B7} ", attributes: [.font: font, .foregroundColor: NSColor.tertiaryLabelColor]))
            }
        }
        func add(_ text: String, color: NSColor = .labelColor, filter: ReviewFilter? = nil) {
            sep()
            var attrs: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: color]
            if let filter, let url = URL(string: "\(linkScheme)://filter/\(filter.rawValue)") { attrs[.link] = url }
            out.append(NSAttributedString(string: text, attributes: attrs))
        }
        if counts.toDecide > 0 { add("\(counts.toDecide) to decide", filter: .toDecide) }
        if counts.verified > 0 { add("\(counts.verified) verified", color: .systemGreen) }
        if counts.passedUnproven > 0 { add("\(counts.passedUnproven) unproven", color: .secondaryLabelColor) }
        if counts.failed > 0 { add("\(counts.failed) failed", color: .systemRed, filter: .failed) }
        if counts.unreadable > 0 { add("\(counts.unreadable) unreadable", color: .systemOrange) }
        if let error = counts.pullRequestError {
            let first = error.components(separatedBy: "\n").first.map { $0.trimmingCharacters(in: .whitespaces) } ?? ""
            add(first.isEmpty ? "Pull requests: could not read" : "Pull requests: could not read (\(clip(first)))",
                color: .systemOrange, filter: .pullRequests)
        } else if let prs = counts.pullRequests {
            if prs > 0 { add("\(prs) pull request\(prs == 1 ? "" : "s")", filter: .pullRequests) }
        } else {
            add("Pull requests: not read", color: .secondaryLabelColor)
        }
        return out
    }

    private static func clip(_ text: String, _ limit: Int = 80) -> String {
        text.count <= limit ? text : String(text.prefix(limit)) + "\u{2026}"
    }
}
