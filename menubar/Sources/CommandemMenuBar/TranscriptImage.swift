import AppKit
import ImageIO

// Affordance ledger (audit F3; revised 2026-09-23): settled tool images stay
// in the TextKit document as thumbnails, separated by paragraph spacing.
// DOUBLE-CLICK opens the original in the image pane, which zooms
// (TranscriptTextView). The earlier file-link run on the attachment is gone:
// it routed through the Markdown file opener, which sends paths outside the
// project to VS Code. Lost with it: activating an image from the keyboard /
// VoiceOver as a link. The streaming tail keeps its button with the same
// thumbnail.
// No inline full-resolution decode or per-image SwiftUI history row remains.
// Missing images retain a textual fallback. At most four images per result.
enum TranscriptImage {
    static let maxPixelSize = 512
    static let cacheLimit = 16 // 16 MiB for 512 x 512 RGBA8 thumbnails
    private struct Key: Hashable {
        let path: String
        let size: Int
    }
    private static let lock = NSLock()
    private static var cache: [Key: NSImage] = [:]
    private static var order: [Key] = []

    static func thumbnail(_ reference: ChatImageReference) -> NSImage? {
        // Serialize misses too: document and live-tail requests share one decode.
        lock.lock()
        defer { lock.unlock() }
        let key = Key(path: reference.path, size: reference.sizeBytes)
        if let hit = cache[key] { return hit }
        guard let source = CGImageSourceCreateWithURL(reference.localURL as CFURL,
                [kCGImageSourceShouldCache: false] as CFDictionary),
              let cg = CGImageSourceCreateThumbnailAtIndex(source, 0, [
                kCGImageSourceCreateThumbnailFromImageAlways: true,
                kCGImageSourceCreateThumbnailWithTransform: true,
                kCGImageSourceThumbnailMaxPixelSize: maxPixelSize,
                kCGImageSourceShouldCacheImmediately: true,
              ] as CFDictionary) else { return nil }
        let image = NSImage(cgImage: cg, size: NSSize(width: cg.width, height: cg.height))
        cache[key] = image
        order.append(key)
        if order.count > cacheLimit { cache.removeValue(forKey: order.removeFirst()) }
        return image
    }

    /// Vertical gap above and below each image paragraph. Stacked images used
    /// to touch (owner report 2026-09-23: "no line spacing separation between
    /// multiple images"): each was an attachment plus a bare newline, with no
    /// paragraph spacing, so consecutive thumbnails sat edge to edge.
    static let paragraphGap: CGFloat = 6

    static func append(_ references: [ChatImageReference], to text: NSMutableAttributedString) {
        let para = NSMutableParagraphStyle()
        para.paragraphSpacingBefore = paragraphGap
        para.paragraphSpacing = paragraphGap
        for reference in references.prefix(4) {
            guard let image = thumbnail(reference) else {
                text.append(NSAttributedString(string: "[image] Image unavailable\n"))
                continue
            }
            let attachment = Attachment(url: reference.localURL)
            attachment.image = image
            let scale = min(1, min(320 / image.size.width, 200 / image.size.height))
            attachment.bounds = NSRect(origin: .zero, size: NSSize(
                width: image.size.width * scale, height: image.size.height * scale))
            // No `.link` on the attachment any more. A link on an attachment
            // character competes with the attachment cell's own click
            // tracking, and when it did fire it went through the Markdown
            // file-link router, which sends a path outside the project (tool
            // images live in a transient dir) to VS Code. Double-click is
            // routed explicitly instead: see `open(cell:)`.
            let run = NSMutableAttributedString(attachment: attachment)
            run.append(NSAttributedString(string: "\n"))
            run.addAttribute(.paragraphStyle, value: para,
                             range: NSRange(location: 0, length: run.length))
            text.append(run)
        }
    }

    /// An image attachment that remembers the original file, so a double-click
    /// can open the full-resolution image rather than the 512px thumbnail.
    final class Attachment: NSTextAttachment {
        let url: URL
        init(url: URL) {
            self.url = url
            super.init(data: nil, ofType: nil)
        }
        required init?(coder: NSCoder) { nil }
    }

    /// The original image when `range` is exactly one of our image
    /// attachments -- what a double-click on an image leaves selected.
    static func url(selected range: NSRange, in text: NSAttributedString) -> URL? {
        guard range.length == 1, range.location < text.length else { return nil }
        return (text.attribute(.attachment, at: range.location, effectiveRange: nil)
                as? Attachment)?.url
    }
}

/// The transcript text view both renderers use. It composes shared global
/// appearance and admitted history controls onto AppKit's edit menu and supports this image action:
/// DOUBLE-CLICK AN IMAGE TO OPEN THE ORIGINAL (in Commandem's image pane,
/// which zooms). Owner report 2026-09-23: images "can't be double clicked to
/// zoom".
///
/// WHY NOT THE DELEGATE: NSTextViewDelegate's
/// textView(_:doubleClickedOn:in:at:) is keyed to an attachment CELL, and an
/// image attachment has none under current TextKit (measured: attachmentCell
/// == nil), so that hook never fires. A real double-click through
/// NSTextView.mouseDown does select exactly the attachment character, so the
/// decision reads AppKit's own resolution instead of re-deriving a hit test
/// (TranscriptImageDoubleClickProbeTests drives a real event through this).
class TranscriptTextView: NSTextView {
    /// Brackets keyboard paging as USER input for the transcript's pinned-to-
    /// latest intent (set by AppKitTranscriptView; nil elsewhere).
    var userScrollScope: ((() -> Void) -> Void)?
    private func asUserScroll(_ body: () -> Void) {
        if let scope = userScrollScope { scope(body) } else { body() }
    }
    /// Sees every scroll-wheel/trackpad event (with its phases) before it is applied.
    var wheelEventObserver: ((NSEvent) -> Void)?
    override func scrollWheel(with event: NSEvent) {
        wheelEventObserver?(event)
        asUserScroll { super.scrollWheel(with: event) }
    }
    override func autoscroll(with event: NSEvent) -> Bool {
        var moved = false
        asUserScroll { moved = super.autoscroll(with: event) }
        return moved
    }
    override func scrollPageUp(_ sender: Any?) { asUserScroll { super.scrollPageUp(sender) } }
    override func scrollPageDown(_ sender: Any?) { asUserScroll { super.scrollPageDown(sender) } }
    override func scrollLineUp(_ sender: Any?) { asUserScroll { super.scrollLineUp(sender) } }
    override func scrollLineDown(_ sender: Any?) { asUserScroll { super.scrollLineDown(sender) } }
    override func pageUp(_ sender: Any?) { asUserScroll { super.pageUp(sender) } }
    override func pageDown(_ sender: Any?) { asUserScroll { super.pageDown(sender) } }
    override func scrollToBeginningOfDocument(_ sender: Any?) { asUserScroll { super.scrollToBeginningOfDocument(sender) } }
    override func scrollToEndOfDocument(_ sender: Any?) { asUserScroll { super.scrollToEndOfDocument(sender) } }
    override func moveToBeginningOfDocument(_ sender: Any?) { asUserScroll { super.moveToBeginningOfDocument(sender) } }
    override func moveToEndOfDocument(_ sender: Any?) { asUserScroll { super.moveToEndOfDocument(sender) } }
    override func moveUp(_ sender: Any?) { asUserScroll { super.moveUp(sender) } }
    override func moveDown(_ sender: Any?) { asUserScroll { super.moveDown(sender) } }
    var onOpenImage: ((URL) -> Void)?
    var onOpenChatAppearanceSettings: (() -> Void)?
    var chatHistoryContextMenuRoutes: ChatHistoryContextMenu.Routes? {
        didSet {
            if oldValue?.scope != chatHistoryContextMenuRoutes?.scope
                || oldValue?.callbackIdentity != chatHistoryContextMenuRoutes?.callbackIdentity {
                historyMenuEpoch &+= 1
            }
        }
    }
    private var historyMenuEpoch: UInt64 = 0

    /// Mark only our appended rows, including the separator. Keeping the
    /// previous represented object also retains the shared adapter's weak
    /// target; native edit/Services items are never identified by their title.
    private final class TranscriptMenuOwnership {
        let retainedRepresentedObject: Any?
        init(retaining representedObject: Any? = nil) {
            retainedRepresentedObject = representedObject
        }
    }

    /// "Open With" for links. The route reaches the pane that owns file opening
    /// (project, pane key, model); the resolver maps this document's own action
    /// links (a tool row's filename) to a file target. Both nil = web/other
    /// links only. Neither is consulted until a menu actually opens.
    var linkOpenRoute: LinkOpen.Route?
    var linkTargetResolver: ((URL) -> LinkOpen.Target?)?

    override func menu(for event: NSEvent) -> NSMenu? {
        // Start with AppKit's selected-text/link menu, including native Copy,
        // Services and validation. Compose without changing its policy.
        let menu = super.menu(for: event) ?? NSMenu()
        for item in menu.items where item.representedObject is TranscriptMenuOwnership {
            menu.removeItem(item)
        }
        // A right-click ON a link leads with the Open With menu; AppKit's own
        // Open Link / Copy Link rows are dropped because ours replace them.
        let point = convert(event.locationInWindow, from: nil)
        if let hit = LinkOpen.linkURL(at: point, in: self),
           let linkItems = LinkOpen.menuItems(for: hit.url, route: linkOpenRoute, resolve: linkTargetResolver) {
            for item in menu.items where LinkOpen.isNativeLinkItem(item) { menu.removeItem(item) }
            for (offset, item) in linkItems.enumerated() {
                item.representedObject = TranscriptMenuOwnership(retaining: item.representedObject)
                menu.insertItem(item, at: offset)
            }
        }
        if !menu.items.isEmpty, menu.items.last?.isSeparatorItem != true {
            let separator = NSMenuItem.separator()
            separator.representedObject = TranscriptMenuOwnership()
            menu.addItem(separator)
        }
        // Build history descriptors only at this actual native menu boundary.
        // Capture the OLD routes, and check both their semantic scope and this
        // native mount's epoch at selection. Never fetch a new chat callback.
        if let routes = chatHistoryContextMenuRoutes {
            let epoch = historyMenuEpoch
            let captured = routes.checking { [weak self] in
                guard let self else { return false }
                return self.historyMenuEpoch == epoch
                    && self.chatHistoryContextMenuRoutes?.scope == routes.scope
            }
            let history = ContextMenuPresentation.nativeMenu(ChatHistoryContextMenu.entries(routes: captured))
            for item in history.items {
                history.removeItem(item)
                item.representedObject = TranscriptMenuOwnership(retaining: item.representedObject)
                menu.addItem(item)
            }
            let separator = NSMenuItem.separator()
            separator.representedObject = TranscriptMenuOwnership()
            menu.addItem(separator)
        }
        // Global appearance keeps its existing open-time preference snapshot
        // and app-wide settings callback semantics.
        let entries = ChatAppearanceMenu.entries(snapshot: .read(),
            settingsDisabledReason: onOpenChatAppearanceSettings == nil
                ? "Appearance settings are unavailable in this view." : nil) { [weak self] action in
            guard let self else { return }
            ChatAppearanceMenu.perform(action, openSettings: self.onOpenChatAppearanceSettings)
        }
        let appearance = ContextMenuPresentation.nativeMenu(entries)
        for item in appearance.items {
            appearance.removeItem(item)
            item.representedObject = TranscriptMenuOwnership(retaining: item.representedObject)
            menu.addItem(item)
        }
        return menu
    }

    /// Menu key / Shift-F10 on a link the selection sits in opens the same menu.
    override func keyDown(with event: NSEvent) {
        if LinkOpen.isMenuKey(event), let link = LinkOpen.keyboardLink(in: self),
           let items = LinkOpen.menuItems(for: link.url, route: linkOpenRoute, resolve: linkTargetResolver) {
            let menu = NSMenu()
            for item in items { menu.addItem(item) }
            if menu.items.last?.isSeparatorItem == true { menu.removeItem(at: menu.items.count - 1) }
            menu.popUp(positioning: nil, at: NSPoint(x: link.rect.minX, y: link.rect.maxY), in: self)
            return
        }
        super.keyDown(with: event)
    }

    override func mouseDown(with event: NSEvent) {
        super.mouseDown(with: event)
        guard event.clickCount == 2, let ts = textStorage,
              let url = TranscriptImage.url(selected: selectedRange(), in: ts) else { return }
        onOpenImage?(url)
    }
}
