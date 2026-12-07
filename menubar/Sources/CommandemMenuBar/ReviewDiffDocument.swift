import AppKit

/// One line pair in the Review item list (spec section 2). ReviewDiffPane (lane C) maps a ReviewCard to it.
struct ReviewListItem: Equatable, Identifiable {
    let id: String
    let project: String
    let headline: String
    let age: String
    let stat: String
    /// Go's verdict.trust_state; nil reads as not checked.
    let trustState: String?
}

/// The three Review documents (spec section 3). Each scrolled region is ONE attributed string for ONE
/// NSTextView, never a stack of rows. Colors are NSColor, never a converted SwiftUI AttributedString (it
/// drops foregroundColor). Caps are enforced here, independent of the Go caps, and each truncation prints
/// its own banner line.
enum ReviewDiffDocument {
    static let maxLinesPerFile = 2000
    static let maxLineChars = 500
    static let maxItems = 200
    static let maxFiles = 300

    private static let body = NSFont.monospacedSystemFont(ofSize: 11, weight: .regular)
    private static let bold = NSFont.monospacedSystemFont(ofSize: 11, weight: .semibold)
    private static let list = NSFont.systemFont(ofSize: 12)
    private static let listBold = NSFont.systemFont(ofSize: 12, weight: .semibold)

    // MARK: diff (one file)

    /// The diff of ONE file: header line, then the patch with +/- coloring and hunk headers. `mode` is
    /// accepted for the frozen interface: the split view is built from the same patch by SplitDiffDocView
    /// (lane C), so this document is always the unified text.
    static func file(_ file: BranchDiffFile, mode: ReviewDiffMode, dark: Bool) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let alpha: CGFloat = dark ? 0.22 : 0.14
        func line(_ text: String, _ attrs: [NSAttributedString.Key: Any]) {
            var a = attrs; a[.font] = a[.font] ?? body
            out.append(NSAttributedString(string: text + "\n", attributes: a))
        }
        var header = file.path
        if let old = file.old_path, !old.isEmpty, old != file.path { header = old + " \u{2192} " + file.path }
        header += "   +\(file.additions) -\(file.deletions)"
        line(header, [.font: bold, .foregroundColor: NSColor.labelColor])
        if file.binary {
            line("Binary file, no text diff", [.foregroundColor: NSColor.secondaryLabelColor])
            return out
        }
        if file.patch.isEmpty {
            line("No text changes in this file.", [.foregroundColor: NSColor.secondaryLabelColor])
            return out
        }
        var lines = file.patch.components(separatedBy: "\n")
        if lines.last == "" { lines.removeLast() }
        let total = lines.count
        for raw in lines.prefix(maxLinesPerFile) {
            let text = clip(raw)
            if raw.hasPrefix("@@") {
                line(text, [.foregroundColor: NSColor.systemBlue])
            } else if raw.hasPrefix("+++") || raw.hasPrefix("---") || raw.hasPrefix("diff ") || raw.hasPrefix("index ") {
                line(text, [.foregroundColor: NSColor.secondaryLabelColor])
            } else if raw.hasPrefix("+") {
                line(text, [.foregroundColor: NSColor.systemGreen, .backgroundColor: NSColor.systemGreen.withAlphaComponent(alpha)])
            } else if raw.hasPrefix("-") {
                line(text, [.foregroundColor: NSColor.systemRed, .backgroundColor: NSColor.systemRed.withAlphaComponent(alpha)])
            } else {
                line(text, [.foregroundColor: NSColor.labelColor])
            }
        }
        if total > maxLinesPerFile {
            line("Showing \(maxLinesPerFile) of \(total) lines. Open in editor.", [.foregroundColor: NSColor.systemOrange])
        } else if file.truncated {
            line("This diff was cut short by the reader. Open in editor for the rest.", [.foregroundColor: NSColor.systemOrange])
        }
        return out
    }

    /// 500 characters, then an ellipsis: a clipped line is 501 characters.
    static func clip(_ text: String) -> String {
        text.count <= maxLineChars ? text : String(text.prefix(maxLineChars)) + "\u{2026}"
    }

    // MARK: items

    /// Two lines per item: glyph, project, age; then headline and stat. The selected item's lines carry a
    /// background attribute (no row views). At most 200 items, then a banner.
    static func items(_ items: [ReviewListItem], selected: String?) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let highlight = NSColor.selectedContentBackgroundColor.withAlphaComponent(0.35)
        for item in items.prefix(maxItems) {
            let start = out.length
            let (glyph, color) = glyphAndColor(item.trustState)
            out.append(NSAttributedString(string: glyph + " ", attributes: [.font: listBold, .foregroundColor: color]))
            out.append(NSAttributedString(string: clip(item.project), attributes: [.font: listBold, .foregroundColor: NSColor.labelColor]))
            out.append(NSAttributedString(string: "  " + item.age + "\n", attributes: [.font: list, .foregroundColor: NSColor.secondaryLabelColor]))
            out.append(NSAttributedString(string: "  " + clip(item.headline) + "\n", attributes: [.font: list, .foregroundColor: NSColor.labelColor]))
            out.append(NSAttributedString(string: "  " + clip(item.stat) + "\n", attributes: [.font: list, .foregroundColor: NSColor.secondaryLabelColor]))
            if item.id == selected {
                out.addAttribute(.backgroundColor, value: highlight, range: NSRange(location: start, length: out.length - start))
            }
        }
        if items.count > maxItems {
            out.append(NSAttributedString(string: "Showing \(maxItems) of \(items.count) items.\n",
                                          attributes: [.font: list, .foregroundColor: NSColor.systemOrange]))
        }
        return out
    }

    private static func glyphAndColor(_ trustState: String?) -> (String, NSColor) {
        switch trustState {
        case "verified": return ("\u{2713}", .systemGreen)
        case "failed", "tampered", "could_not_run": return ("\u{2715}", .systemRed)
        default: return ("?", .secondaryLabelColor)
        }
    }

    // MARK: files

    /// One line per file: path and +/- counts. At most 300 files, then a banner.
    static func files(_ files: [BranchDiffFile], selected: Int) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let highlight = NSColor.selectedContentBackgroundColor.withAlphaComponent(0.35)
        for (index, f) in files.prefix(maxFiles).enumerated() {
            let start = out.length
            out.append(NSAttributedString(string: clip(f.path), attributes: [.font: list, .foregroundColor: NSColor.labelColor]))
            let stat = f.binary ? "  binary" : "  +\(f.additions) -\(f.deletions)"
            out.append(NSAttributedString(string: stat + "\n", attributes: [.font: list, .foregroundColor: NSColor.secondaryLabelColor]))
            if index == selected {
                out.addAttribute(.backgroundColor, value: highlight, range: NSRange(location: start, length: out.length - start))
            }
        }
        if files.count > maxFiles {
            out.append(NSAttributedString(string: "Showing \(maxFiles) of \(files.count) files.\n",
                                          attributes: [.font: list, .foregroundColor: NSColor.systemOrange]))
        }
        return out
    }
}
