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
    /// Opt-in "Open With" menu for links in this document: maps one of its link
    /// URLs to a target (web or file). nil = no link menu (the default).
    var linkMenuTarget: ((URL) -> LinkOpen.Target?)? = nil
    /// Opt-in immutable document target carrier. The caller prepares identity
    /// at render time; the provider only adapts already-rendered metadata.
    struct ContextMenuConfiguration {
        let identity: AnyHashable
        let attribute: NSAttributedString.Key
        let makeMenu: (Any) -> NSMenu?
    }
    var contextMenuConfiguration: ContextMenuConfiguration? = nil
    var onLink: (URL) -> Void = { _ in }
    /// Opt-in hover "+" gutter: a line whose run carries `commentAttribute`
    /// shows a "+" in the left inset while hovered; clicking it calls
    /// `onComment` with that attribute's value. nil = no gutter (default).
    var onComment: ((Any) -> Void)? = nil
    static let commentGutterWidth: CGFloat = 16
    final class DocumentTextView: NSTextView {
        var commentAttribute: NSAttributedString.Key?
        var onComment: ((Any) -> Void)?
        private var hoverRect: NSRect?
        private var hoverValue: Any?
        private var tracking: NSTrackingArea?
        override func updateTrackingAreas() {
            super.updateTrackingAreas()
            if let tracking { removeTrackingArea(tracking) }
            guard commentAttribute != nil else { tracking = nil; return }
            let area = NSTrackingArea(rect: bounds, options: [.mouseMoved, .mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect],
                                      owner: self, userInfo: nil)
            addTrackingArea(area); tracking = area
        }
        private func lineHit(at point: NSPoint) -> (NSRect, Any)? {
            guard let key = commentAttribute, let layout = layoutManager, let container = textContainer,
                  let storage = textStorage, storage.length > 0 else { return nil }
            let local = NSPoint(x: point.x - textContainerOrigin.x, y: point.y - textContainerOrigin.y)
            let glyph = layout.glyphIndex(for: local, in: container)
            let index = layout.characterIndexForGlyph(at: glyph)
            guard index < storage.length,
                  let value = storage.attribute(key, at: index, effectiveRange: nil) else { return nil }
            var range = NSRange(location: 0, length: 0)
            let rect = layout.lineFragmentRect(forGlyphAt: glyph, effectiveRange: &range)
            let shifted = rect.offsetBy(dx: textContainerOrigin.x, dy: textContainerOrigin.y)
            guard point.y >= shifted.minY, point.y <= shifted.maxY else { return nil }
            return (shifted, value)
        }
        private func plusRect(_ line: NSRect) -> NSRect {
            NSRect(x: 0, y: line.minY, width: PaneTextDocument.commentGutterWidth, height: line.height)
        }
        override func mouseMoved(with event: NSEvent) {
            super.mouseMoved(with: event)
            guard commentAttribute != nil else { return }
            let hit = lineHit(at: convert(event.locationInWindow, from: nil))
            let next = hit.map { plusRect($0.0) }
            if next != hoverRect { setNeedsDisplay(hoverRect ?? .zero); setNeedsDisplay(next ?? .zero) }
            hoverRect = next; hoverValue = hit?.1
        }
        override func mouseExited(with event: NSEvent) {
            super.mouseExited(with: event)
            if let r = hoverRect { setNeedsDisplay(r) }
            hoverRect = nil; hoverValue = nil
        }
        override func mouseDown(with event: NSEvent) {
            if let r = hoverRect, let value = hoverValue, let onComment,
               r.contains(convert(event.locationInWindow, from: nil)) {
                onComment(value); return
            }
            super.mouseDown(with: event)
        }
        override func draw(_ dirtyRect: NSRect) {
            super.draw(dirtyRect)
            guard let r = hoverRect, r.intersects(dirtyRect) else { return }
            let side = min(r.height - 2, PaneTextDocument.commentGutterWidth - 4)
            let box = NSRect(x: 2, y: r.midY - side / 2, width: side, height: side)
            NSColor.controlAccentColor.setFill()
            NSBezierPath(roundedRect: box, xRadius: 3, yRadius: 3).fill()
            let plus = NSAttributedString(string: "+", attributes: [
                .font: NSFont.systemFont(ofSize: 11, weight: .bold), .foregroundColor: NSColor.white])
            let size = plus.size()
            plus.draw(at: NSPoint(x: box.midX - size.width / 2, y: box.midY - size.height / 2))
        }
        var localFind: (() -> Void)?
        var linkMenuTarget: ((URL) -> LinkOpen.Target?)?
        override func menu(for event: NSEvent) -> NSMenu? {
            let menu = super.menu(for: event)
            guard let menu, let resolve = linkMenuTarget,
                  let hit = LinkOpen.linkURL(at: convert(event.locationInWindow, from: nil), in: self),
                  let items = LinkOpen.menuItems(for: hit.url, route: nil, resolve: resolve) else { return menu }
            for item in menu.items where LinkOpen.isNativeLinkItem(item) { menu.removeItem(item) }
            for (offset, item) in items.enumerated() { menu.insertItem(item, at: offset) }
            return menu
        }
        override func keyDown(with event: NSEvent) {
            if LinkOpen.isMenuKey(event), let resolve = linkMenuTarget, let link = LinkOpen.keyboardLink(in: self),
               let items = LinkOpen.menuItems(for: link.url, route: nil, resolve: resolve) {
                let menu = NSMenu()
                for item in items { menu.addItem(item) }
                if menu.items.last?.isSeparatorItem == true { menu.removeItem(at: menu.items.count - 1) }
                menu.popUp(positioning: nil, at: NSPoint(x: link.rect.minX, y: link.rect.maxY), in: self)
                return
            }
            super.keyDown(with: event)
        }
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
        private var contextMenuConfiguration: ContextMenuConfiguration?
        private var contextMenuEpoch: UInt64 = 0
        private var contextMenuRetired = false

        private final class OwnedMenuItem {
            let originalRepresentedObject: Any?
            let handler: NSObject?
            init(original: Any? = nil, handler: NSObject? = nil) {
                originalRepresentedObject = original
                self.handler = handler
            }
        }
        private final class MenuHandler: NSObject, NSMenuItemValidation {
            let admitted: () -> Bool
            let perform: (NSMenuItem) -> Void
            init(admitted: @escaping () -> Bool, perform: @escaping (NSMenuItem) -> Void) {
                self.admitted = admitted
                self.perform = perform
                super.init()
            }
            @objc func fire(_ sender: NSMenuItem) {
                guard admitted() else { return }
                perform(sender)
            }
            func validateMenuItem(_ menuItem: NSMenuItem) -> Bool { admitted() }
        }

        func refreshContextMenu(_ next: ContextMenuConfiguration?, textChanged: Bool) {
            guard !contextMenuRetired else { return }
            if textChanged || contextMenuConfiguration?.identity != next?.identity
                || contextMenuConfiguration?.attribute != next?.attribute {
                contextMenuEpoch &+= 1
            }
            contextMenuConfiguration = next
        }
        func retireContextMenu() {
            contextMenuRetired = true
            contextMenuEpoch &+= 1
            contextMenuConfiguration = nil
        }

        private func isGlyphHit(_ view: NSTextView, event: NSEvent, index: Int) -> Bool {
            guard let window = view.window, event.windowNumber == window.windowNumber,
                  let storage = view.textStorage, index >= 0, index < storage.length,
                  let layout = view.layoutManager, let container = view.textContainer else { return false }
            let local = view.convert(event.locationInWindow, from: nil)
            let point = NSPoint(x: local.x - view.textContainerOrigin.x,
                                y: local.y - view.textContainerOrigin.y)
            let glyphs = layout.glyphRange(forCharacterRange: NSRange(location: index, length: 1),
                                          actualCharacterRange: nil)
            guard glyphs.length > 0, NSMaxRange(glyphs) <= layout.numberOfGlyphs else { return false }
            let rect = layout.boundingRect(forGlyphRange: glyphs, in: container)
            return rect.width > 0 && rect.height > 0 && rect.contains(point)
        }

        func textView(_ view: NSTextView, menu: NSMenu, for event: NSEvent, at charIndex: Int) -> NSMenu? {
            // AppKit supplied this native menu. Retain its responder rows,
            // validation and Services; only remove our own reused additions.
            for item in menu.items where item.representedObject is OwnedMenuItem {
                menu.removeItem(item)
            }
            guard !contextMenuRetired, let configuration = contextMenuConfiguration,
                  isGlyphHit(view, event: event, index: charIndex),
                  let value = view.textStorage?.attribute(configuration.attribute, at: charIndex, effectiveRange: nil),
                  let additions = configuration.makeMenu(value), !additions.items.isEmpty,
                  // This opt-in carrier currently admits a flat bounded list;
                  // submenu targets must not escape its lifetime guard.
                  additions.items.allSatisfy({ item in
                      item.submenu == nil && (item.isSeparatorItem
                          || (!item.isEnabled && item.action == nil)
                          || (item.target is NSObject && item.action != nil))
                  }),
                  let window = view.window else { return menu }
            let epoch = contextMenuEpoch
            let current: () -> Bool = { [weak self, weak view, weak window] in
                guard let self, let view, let window else { return false }
                return !self.contextMenuRetired && self.contextMenuEpoch == epoch && view.window === window
            }
            if !menu.items.isEmpty, menu.items.last?.isSeparatorItem != true {
                let separator = NSMenuItem.separator()
                separator.representedObject = OwnedMenuItem()
                menu.addItem(separator)
            }
            for item in additions.items {
                additions.removeItem(item)
                let original = item.representedObject
                var handler: MenuHandler?
                if item.isEnabled, let target = item.target as? NSObject, let action = item.action {
                    handler = MenuHandler(admitted: current) { sender in
                        guard target.responds(to: action) else { return }
                        _ = target.perform(action, with: sender)
                    }
                    item.target = handler
                    item.action = #selector(MenuHandler.fire(_:))
                }
                item.representedObject = OwnedMenuItem(original: original, handler: handler)
                menu.addItem(item)
            }
            return menu
        }

        func textView(_ textView: NSTextView, clickedOnLink link: Any, at charIndex: Int) -> Bool {
            guard let url = LinkOpen.clickedURL(link) else { return true }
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
        if let doc = view as? DocumentTextView {
            let armed: NSAttributedString.Key? = onComment == nil ? nil : DiffDoc.commentAnchorAttribute
            if doc.commentAttribute != armed { doc.commentAttribute = armed; doc.updateTrackingAreas() }
            doc.onComment = onComment
        }
        view.setAccessibilityIdentifier(identifier)
        let changed = view.textStorage?.isEqual(to: text) != true
        context.coordinator.refreshContextMenu(contextMenuConfiguration, textChanged: changed)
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
            documentView.linkMenuTarget = linkMenuTarget
        }
        if onFind != nil {
            view.isAutomaticLinkDetectionEnabled = false
        }
    }
    static func dismantleNSView(_ scroll: NSScrollView, coordinator: Coordinator) {
        coordinator.retireContextMenu()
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
