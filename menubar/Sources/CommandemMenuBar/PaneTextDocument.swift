import AppKit
import SwiftUI

/// Read-only TextKit document; Find is local and never uses the shared Find pasteboard.
struct PaneTextDocument: NSViewRepresentable {
    let text: NSAttributedString
    var selection: NSRange? = nil
    var identifier: String = "pane.document"
    // File tabs pass Cmd+F through the responder chain. Opted-in documents
    // handle that selector locally, without NSTextFinder's shared pasteboard.
    var onFind: (() -> Void)? = nil
    var onLink: (URL) -> Void = { _ in }
    final class DocumentTextView: NSTextView {
        var localFind: (() -> Void)?
        override func performKeyEquivalent(with event: NSEvent) -> Bool {
            guard let localFind, event.type == .keyDown,
                  FindShortcutController.isCommandF(event) else {
                return super.performKeyEquivalent(with: event)
            }
            guard let window, event.windowNumber == window.windowNumber,
                  window.firstResponder === self, window.attachedSheet == nil else { return false }
            localFind()
            return true
        }
        override func performFindPanelAction(_ sender: Any?) {
            if let localFind { localFind() } else { super.performFindPanelAction(sender) }
        }
    }
    final class Coordinator: NSObject, NSTextViewDelegate {
        var selection: NSRange?
        var onLink: (URL) -> Void = { _ in }
        func textView(_ textView: NSTextView, clickedOnLink link: Any, at charIndex: Int) -> Bool {
            guard let url = link as? URL else { return false }
            onLink(url); return true
        }
    }
    func makeCoordinator() -> Coordinator { Coordinator() }
    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.hasVerticalScroller = true; scroll.drawsBackground = false
        let view = DocumentTextView(frame: .zero)
        view.isEditable = false; view.isSelectable = true; view.drawsBackground = false
        view.isVerticallyResizable = true; view.isHorizontallyResizable = false
        view.minSize = .zero
        view.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        view.autoresizingMask = [.width]
        view.textContainer?.widthTracksTextView = true
        view.textContainer?.containerSize = NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude)
        view.textContainerInset = NSSize(width: 12, height: 12)
        view.usesFindBar = false; view.delegate = context.coordinator
        scroll.documentView = view
        return scroll
    }
    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let view = scroll.documentView as? NSTextView else { return }
        context.coordinator.onLink = onLink
        view.setAccessibilityIdentifier(identifier)
        let changed = view.textStorage?.isEqual(to: text) != true
        if changed { view.textStorage?.setAttributedString(text) }
        if let selection, changed || context.coordinator.selection != selection {
            let range = NSIntersectionRange(selection, NSRange(location: 0, length: view.string.utf16.count))
            view.setSelectedRange(range); view.scrollRangeToVisible(range)
        } else if selection == nil, context.coordinator.selection != nil {
            view.setSelectedRange(NSRange(location: 0, length: 0))
        }
        context.coordinator.selection = selection
        if let documentView = view as? DocumentTextView {
            documentView.localFind = onFind
        }
        if onFind != nil {
            view.isAutomaticLinkDetectionEnabled = false
        }
    }
}

enum PaneDocumentFind {
    final class Memo {
        private var source = ""
        private var query = "\u{0}"
        private var result: [NSRange] = []
        func matches(in text: String, query nextQuery: String) -> [NSRange] {
            guard !source.utf16.elementsEqual(text.utf16) || !query.utf16.elementsEqual(nextQuery.utf16) else { return result }
            source = text; query = nextQuery
            result = PaneDocumentFind.ranges(in: text, query: nextQuery)
            return result
        }
    }
    static func ranges(in text: String, query: String) -> [NSRange] {
        guard !query.isEmpty else { return [] }
        let source = text as NSString
        var result: [NSRange] = [], start = 0
        while start < source.length {
            let hit = source.range(of: query, options: .caseInsensitive,
                                   range: NSRange(location: start, length: source.length - start))
            guard hit.location != NSNotFound, hit.length > 0 else { break }
            result.append(hit); start = NSMaxRange(hit)
        }
        return result
    }
    static func step(_ current: Int, by delta: Int, count: Int) -> Int {
        guard count > 0 else { return 0 }
        return ((current + delta) % count + count) % count
    }
    /// UTF-16 bound also caps worst-case UTF-8 bytes to DisplaySlice.cap.
    /// A window around the selected match keeps every loaded match reachable.
    static func window(in text: String, around match: NSRange?, cap: Int = DisplaySlice.cap / 3) -> NSRange {
        let source = text as NSString, n = source.length, span = min(n, max(0, cap))
        guard span > 0 else { return NSRange(location: 0, length: 0) }
        let center = match.map { min(n, $0.location + min($0.length, span) / 2) } ?? n
        var start = max(0, min(n - span, center - span / 2)), end = start + span
        // Do not cut either half of a supplementary Unicode scalar.
        if start > 0, (0xDC00...0xDFFF).contains(source.character(at: start)) { start += 1 }
        if end < n, (0xDC00...0xDFFF).contains(source.character(at: end)) { end -= 1 }
        return NSRange(location: start, length: max(0, end - start))
    }
}
