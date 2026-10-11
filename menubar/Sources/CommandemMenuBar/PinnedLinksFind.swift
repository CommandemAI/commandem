import AppKit
import CryptoKit

/// Local projection only. Action tokens bind exact loaded values, never a
/// position in the filtered/page array, and are not retained outside the view.
enum PinnedLinksFind {
    static let pageSize = 32
    static let labelUTF16Cap = 256
    enum Action: Equatable { case open(String), remove(String) }
    enum Operation: String { case open, remove }
    struct Entry { let originalIndex: Int; let url: String }
    struct Page {
        let text: NSAttributedString
        let entries: [Entry]
        let number: Int
        let count: Int
        let matchingCount: Int
        let first: Int
    }

    final class Memo {
        private var source: [String] = []
        private var query: String? = nil
        private var result: [Entry] = []
        func matches(in links: [String], query next: String) -> [Entry] {
            let sameSource = source.count == links.count && zip(source, links).allSatisfy { $0.0.utf8.elementsEqual($0.1.utf8) }
            if let query, sameSource, query.utf8.elementsEqual(next.utf8) { return result }
            source = links; query = next; result = PinnedLinksFind.matches(in: links, query: next)
            return result
        }
    }

    static func matches(in links: [String], query: String) -> [Entry] {
        links.enumerated().compactMap { index, url in
            guard query.isEmpty || (url as NSString).range(of: query, options: .caseInsensitive).location != NSNotFound else { return nil }
            return Entry(originalIndex: index, url: url)
        }
    }

    static func token(for url: String) -> String {
        SHA256.hash(data: Data(url.utf8)).map { String(format: "%02x", $0) }.joined()
    }
    static func removing(_ original: String, from links: [String]) -> [String] {
        links.filter { !$0.utf8.elementsEqual(original.utf8) }
    }
    static func actionURL(_ operation: Operation, for url: String) -> URL {
        // Token is lowercase ASCII hex, with no URL text in the action itself.
        URL(string: "commandem://pinned-link/\(operation.rawValue)/\(token(for: url))")!
    }
    static func resolve(_ action: URL, in links: [String]) -> Action? {
        let parts = action.path.split(separator: "/")
        guard parts.count == 2, let operation = Operation(rawValue: String(parts[0])),
              parts[1].count == 64, parts[1].allSatisfy({ ("0"..."9").contains(String($0)) || ("a"..."f").contains(String($0)) }),
              action.absoluteString == "commandem://pinned-link/\(operation.rawValue)/\(parts[1])",
              let original = links.first(where: { token(for: $0) == parts[1] }) else { return nil }
        return operation == .open ? .open(original) : .remove(original)
    }

    /// UTF-16 count bounds UTF-8 to at most three times this cap, including
    /// adversarial combining sequences. A displayed label never cuts a scalar.
    static func label(_ url: String) -> String {
        let source = url as NSString
        guard source.length > labelUTF16Cap else { return url }
        var end = labelUTF16Cap
        if end > 0, (0xDC00...0xDFFF).contains(source.character(at: end)) { end -= 1 }
        return source.substring(to: end) + "…"
    }
    static func page(_ matches: [Entry], number requested: Int, busy: Bool) -> Page {
        let count = (matches.count + pageSize - 1) / pageSize
        let number = min(max(0, requested), max(0, count - 1)), first = number * pageSize
        let entries = Array(matches.dropFirst(first).prefix(pageSize))
        let text = NSMutableAttributedString(string: "")
        let font = NSFont.systemFont(ofSize: NSFont.systemFontSize)
        for (index, entry) in entries.enumerated() {
            if index > 0 { text.append(NSAttributedString(string: "\n\n", attributes: [.font: font])) }
            text.append(NSAttributedString(string: label(entry.url), attributes: [
                .font: font, .foregroundColor: NSColor.linkColor,
                .link: actionURL(.open, for: entry.url)
            ]))
            text.append(NSAttributedString(string: "  ", attributes: [.font: font]))
            var attributes: [NSAttributedString.Key: Any] = [
                .font: NSFont.systemFont(ofSize: NSFont.smallSystemFontSize),
                .foregroundColor: busy ? NSColor.secondaryLabelColor : NSColor.systemRed
            ]
            if !busy { attributes[.link] = actionURL(.remove, for: entry.url) }
            text.append(NSAttributedString(string: "Remove", attributes: attributes))
        }
        return Page(text: text, entries: entries, number: number, count: count,
                    matchingCount: matches.count, first: first)
    }
}
