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
//
// Look (owner-approved 2026-11-13): every thumbnail is framed with the active
// chat look's corner radius and a hairline border from the transcript palette
// (the system separator when colour is off), and carries a one-line caption
// (file name and size) in the meta colour. The frame is drawn INTO the
// attachment's image; the document gains one caption paragraph per picture and
// no new attribute kind.
//
// KNOWN, NOT CHANGED HERE: `thumbnail(_:)` decodes on the caller's thread, and
// `append` calls it from the document build, so the first build that shows a
// tool image decodes it (bounded to a 512px thumbnail, then cached) on the
// build path. Local Markdown media (TranscriptMedia) does not use that path:
// it reserves the box and decodes on a background task.
enum TranscriptImage {
    static let maxPixelSize = 512
    static let cacheLimit = 16 // 16 MiB for 512 x 512 RGBA8 thumbnails
    struct Key: Hashable {
        let path: String
        let size: Int
        /// Modification time, for project media that can be rewritten in
        /// place. 0 for tool images, whose transient files never are.
        var mtime: TimeInterval = 0
    }
    private static let lock = NSLock()
    private static var cache: [Key: NSImage] = [:]
    private static var order: [Key] = []

    /// One bounded thumbnail of the file at `url`. No cache and no lock, so it
    /// is safe on any thread.
    static func decode(_ url: URL) -> NSImage? {
        guard let source = CGImageSourceCreateWithURL(url as CFURL,
                [kCGImageSourceShouldCache: false] as CFDictionary),
              let cg = CGImageSourceCreateThumbnailAtIndex(source, 0, [
                kCGImageSourceCreateThumbnailFromImageAlways: true,
                kCGImageSourceCreateThumbnailWithTransform: true,
                kCGImageSourceThumbnailMaxPixelSize: maxPixelSize,
                kCGImageSourceShouldCacheImmediately: true,
              ] as CFDictionary) else { return nil }
        return NSImage(cgImage: cg, size: NSSize(width: cg.width, height: cg.height))
    }

    /// A cache read only: never decodes.
    static func cached(_ key: Key) -> NSImage? {
        lock.lock()
        defer { lock.unlock() }
        return cache[key]
    }

    /// Shares the one bounded cache (and its memory limit) with tool images.
    static func store(_ image: NSImage, for key: Key) {
        lock.lock()
        defer { lock.unlock() }
        if cache[key] == nil { order.append(key) }
        cache[key] = image
        if order.count > cacheLimit { cache.removeValue(forKey: order.removeFirst()) }
    }

    static func thumbnail(_ reference: ChatImageReference) -> NSImage? {
        // Serialize misses too: document and live-tail requests share one decode.
        lock.lock()
        defer { lock.unlock() }
        let key = Key(path: reference.path, size: reference.sizeBytes)
        if let hit = cache[key] { return hit }
        guard let image = decode(reference.localURL) else { return nil }
        cache[key] = image
        order.append(key)
        if order.count > cacheLimit { cache.removeValue(forKey: order.removeFirst()) }
        return image
    }

    // MARK: Look

    /// How a thumbnail is framed and captioned, resolved once per append from
    /// the document style (nil = a caller with no chat look).
    struct Frame {
        var radius: CGFloat
        var border: NSColor
        var captionColor: NSColor
        var captionFont: NSFont
        /// The reserved box before a picture arrives.
        var placeholder: NSColor

        static let borderAlpha: CGFloat = 0.35

        init(style: TranscriptDoc.Style?) {
            // The palette exists only when the colour layer is on.
            let palette: TranscriptPalette? = style.flatMap { $0.colour == .off ? nil : $0.palette }
            radius = max(0, style?.rowLook.radius ?? 8)
            if let palette {
                let meta = palette.color(.meta)
                border = meta.withAlphaComponent(Self.borderAlpha)
                captionColor = meta
                placeholder = meta.withAlphaComponent(0.12)
            } else {
                border = .separatorColor
                captionColor = .secondaryLabelColor
                placeholder = .quaternaryLabelColor
            }
            captionFont = NSFont.systemFont(ofSize: max((style?.bodySize ?? 13) - 3, 9))
        }
    }

    enum Overlay: Equatable {
        case none
        /// A play glyph, and the duration once it is known.
        case play(duration: String?)
        /// The file could not be decoded.
        case unavailable
    }

    /// `picture` inside `box`, clipped to the look's rounded rectangle with a
    /// hairline border. The picture keeps its aspect and sits top-leading; the
    /// frame hugs the picture, so a reserved box larger than the picture shows
    /// no bars. nil = the neutral placeholder filling the box. Drawn lazily,
    /// at display time, so dynamic colours follow the appearance.
    static func framed(_ picture: NSImage?, box: NSSize, frame: Frame, overlay: Overlay = .none) -> NSImage {
        NSImage(size: box, flipped: false) { rect in
            var target = rect
            if let picture, picture.size.width > 0, picture.size.height > 0 {
                let scale = min(rect.width / picture.size.width, rect.height / picture.size.height)
                let size = NSSize(width: picture.size.width * scale, height: picture.size.height * scale)
                target = NSRect(x: rect.minX, y: rect.maxY - size.height, width: size.width, height: size.height)
            }
            let edge = target.insetBy(dx: 0.5, dy: 0.5)
            let radius = min(frame.radius, min(edge.width, edge.height) / 2)
            let path = NSBezierPath(roundedRect: edge, xRadius: radius, yRadius: radius)
            NSGraphicsContext.saveGraphicsState()
            path.addClip()
            if let picture {
                picture.draw(in: target, from: .zero, operation: .sourceOver, fraction: 1)
            } else {
                frame.placeholder.setFill()
                target.fill()
            }
            switch overlay {
            case .none:
                break
            case .unavailable:
                let text = NSAttributedString(string: "No preview", attributes: [
                    .font: frame.captionFont, .foregroundColor: frame.captionColor,
                ])
                let size = text.size()
                text.draw(at: NSPoint(x: target.midX - size.width / 2, y: target.midY - size.height / 2))
            case .play(let duration):
                // A dark disc with a white triangle: legible on any frame.
                let side = min(44, min(target.width, target.height) * 0.6)
                let disc = NSRect(x: target.midX - side / 2, y: target.midY - side / 2, width: side, height: side)
                NSColor.black.withAlphaComponent(0.5).setFill()
                NSBezierPath(ovalIn: disc).fill()
                let glyph = NSBezierPath()
                glyph.move(to: NSPoint(x: disc.minX + side * 0.38, y: disc.minY + side * 0.28))
                glyph.line(to: NSPoint(x: disc.minX + side * 0.38, y: disc.minY + side * 0.72))
                glyph.line(to: NSPoint(x: disc.minX + side * 0.74, y: disc.midY))
                glyph.close()
                NSColor.white.setFill()
                glyph.fill()
                if let duration {
                    let text = NSAttributedString(string: duration, attributes: [
                        .font: NSFont.monospacedDigitSystemFont(ofSize: 10, weight: .medium),
                        .foregroundColor: NSColor.white,
                    ])
                    let size = text.size()
                    let badge = NSRect(x: target.maxX - size.width - 14, y: target.minY + 6,
                                       width: size.width + 8, height: size.height + 2)
                    NSColor.black.withAlphaComponent(0.55).setFill()
                    NSBezierPath(roundedRect: badge, xRadius: 4, yRadius: 4).fill()
                    text.draw(at: NSPoint(x: badge.minX + 4, y: badge.minY + 1))
                }
            }
            NSGraphicsContext.restoreGraphicsState()
            frame.border.setStroke()
            path.lineWidth = 1
            path.stroke()
            return true
        }
    }

    /// One picture paragraph and its caption paragraph. The gap that used to
    /// follow the picture now follows the caption, so the two read as a unit.
    static func block(_ attachment: NSTextAttachment, caption: NSAttributedString?, frame: Frame) -> NSAttributedString {
        let picture = NSMutableParagraphStyle()
        picture.paragraphSpacingBefore = paragraphGap
        picture.paragraphSpacing = caption == nil ? paragraphGap : captionGap
        // No `.link` on the attachment. A link on an attachment character
        // competes with the attachment's own click tracking, and when it did
        // fire it went through the Markdown file-link router, which sends a
        // path outside the project (tool images live in a transient dir) to
        // VS Code. Double-click is routed explicitly instead: see `mouseDown`.
        let run = NSMutableAttributedString(attachment: attachment)
        run.append(NSAttributedString(string: "\n"))
        run.addAttribute(.paragraphStyle, value: picture, range: NSRange(location: 0, length: run.length))
        guard let caption, caption.length > 0 else { return run }
        let below = NSMutableParagraphStyle()
        below.paragraphSpacing = paragraphGap
        below.lineBreakMode = .byTruncatingMiddle
        let line = NSMutableAttributedString(attributedString: caption)
        line.append(NSAttributedString(string: "\n", attributes: [.font: frame.captionFont]))
        line.addAttribute(.paragraphStyle, value: below, range: NSRange(location: 0, length: line.length))
        run.append(line)
        return run
    }

    static func caption(name: String, bytes: Int, frame: Frame) -> NSAttributedString {
        let size = ByteCountFormatter.string(fromByteCount: Int64(max(0, bytes)), countStyle: .file)
        return NSAttributedString(string: String(name.prefix(80)) + " · " + size, attributes: [
            .font: frame.captionFont, .foregroundColor: frame.captionColor,
        ])
    }

    /// Vertical gap above and below each image paragraph. Stacked images used
    /// to touch (owner report 2026-09-23: "no line spacing separation between
    /// multiple images"): each was an attachment plus a bare newline, with no
    /// paragraph spacing, so consecutive thumbnails sat edge to edge.
    static let paragraphGap: CGFloat = 6
    /// Between a picture and its own caption.
    static let captionGap: CGFloat = 2

    static func append(_ references: [ChatImageReference], to text: NSMutableAttributedString,
                       style: TranscriptDoc.Style? = nil) {
        let look = Frame(style: style)
        for reference in references.prefix(4) {
            guard let image = thumbnail(reference) else {
                text.append(NSAttributedString(string: "[image] Image unavailable\n"))
                continue
            }
            let attachment = Attachment(url: reference.localURL)
            let scale = min(1, min(320 / image.size.width, 200 / image.size.height))
            let size = NSSize(width: image.size.width * scale, height: image.size.height * scale)
            attachment.image = framed(image, box: size, frame: look)
            attachment.bounds = NSRect(origin: .zero, size: size)
            text.append(block(attachment,
                              caption: caption(name: reference.localURL.lastPathComponent,
                                               bytes: reference.sizeBytes, frame: look),
                              frame: look))
        }
    }

    /// An image attachment that remembers the original file, so a double-click
    /// can open the full-resolution image rather than the 512px thumbnail.
    /// Identity-compared and never copied: the native-body seal admits it as it
    /// does the decoration objects (ChatHistoryViewport.sealNativeBody).
    class Attachment: NSTextAttachment {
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
    private var mediaObserver: NSObjectProtocol?

    /// A picture that finished loading is drawn into the attachment that is
    /// already in the document. Its bounds were final from the start, so this
    /// only repaints that one character; no text and no height changes.
    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if window != nil, mediaObserver == nil {
            mediaObserver = NotificationCenter.default.addObserver(
                forName: TranscriptMedia.didInstall, object: nil, queue: .main) { [weak self] note in
                    self?.redrawAttachment(note.object as AnyObject?)
                }
        } else if window == nil, let observer = mediaObserver {
            NotificationCenter.default.removeObserver(observer)
            mediaObserver = nil
        }
    }

    deinit {
        if let mediaObserver { NotificationCenter.default.removeObserver(mediaObserver) }
    }

    func redrawAttachment(_ attachment: AnyObject?) {
        guard let attachment, let storage = textStorage, let layout = layoutManager else { return }
        storage.enumerateAttribute(.attachment, in: NSRange(location: 0, length: storage.length),
                                   options: [.longestEffectiveRangeNotRequired]) { value, range, stop in
            guard (value as AnyObject?) === attachment else { return }
            layout.invalidateDisplay(forCharacterRange: range)
            stop.pointee = true
        }
    }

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
        guard event.clickCount == 2, let ts = textStorage else { return }
        // A video poster opens through LinkOpen (Open With and the per-kind
        // default apply). It is never played in place and never sent to the
        // image pane.
        if let video = TranscriptMedia.video(selected: selectedRange(), in: ts) {
            TranscriptMedia.openVideo(video, route: linkOpenRoute)
            return
        }
        guard let url = TranscriptImage.url(selected: selectedRange(), in: ts) else { return }
        onOpenImage?(url)
    }
}
