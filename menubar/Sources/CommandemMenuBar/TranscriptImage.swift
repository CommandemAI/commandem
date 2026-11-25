import AppKit
import SwiftUI
import Quartz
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
// An image with no preview is one compact line naming the file the agent
// read. At most four images per result. A bounded thumbnail of each tool image
// is kept in the support directory when the result arrives
// (TranscriptPreviewStore), so the preview outlives the transient file.
//
// Look (owner-approved 2026-11-13): every thumbnail is framed with the active
// chat look's corner radius and a hairline border from the transcript palette
// (the system separator when colour is off), and carries a one-line caption
// (file name and size) in the meta colour. The frame is drawn INTO the
// attachment's image; the document gains one caption paragraph per picture and
// no new attribute kind.
//
// The document build decodes nothing. `append` reserves each picture's box
// from the file header (one bounded header read the first time a picture is
// seen, remembered afterwards) and the decode runs on TranscriptMedia's image
// lane, exactly as for local Markdown images. `thumbnail(_:)` still decodes on
// the caller's thread; its one caller is the live tail, on a background task.
// (Until 2026-11-13 the build decoded every tool image it had not cached.)
//
// Cache: least-recently-used within a byte budget, shared by tool images,
// Markdown images and video posters. A picture that an attachment or a row
// still shows is also found through a weak table, so rebuilding a transcript
// with more pictures than the budget holds neither re-decodes nor re-requests
// what is on screen. (It was 16 entries first-in-first-out: past 16 pictures
// every rebuild evicted, re-decoded and re-requested.)
enum TranscriptImage {
    static let maxPixelSize = 512
    /// Sixteen worst-case 512 x 512 RGBA8 thumbnails, counted in bytes so that
    /// ordinary, smaller thumbnails are kept in greater number.
    static let cacheByteBudget = 16 << 20
    struct Key: Hashable {
        let path: String
        let size: Int
        /// Modification time, for project media that can be rewritten in
        /// place. 0 for tool images, whose transient files never are.
        var mtime: TimeInterval = 0
    }
    private static let lock = NSLock()
    private static var cache: [Key: NSImage] = [:]
    /// Least recently used first.
    private static var order: [Key] = []
    private static var costs: [Key: Int] = [:]
    private static var total = 0
    private final class Shown {
        weak var image: NSImage?
        init(_ image: NSImage) { self.image = image }
    }
    /// Every picture handed out that something still retains (an attachment
    /// in a mounted document, a live row). Weak: it keeps nothing alive.
    private static var shown: [Key: Shown] = [:]
    /// Test instrument: thumbnails decoded so far.
    nonisolated(unsafe) private(set) static var decodes = 0
    private static let decodeLock = NSLock()

    /// One bounded thumbnail of the file at `url`. No cache and no lock held
    /// while decoding, so it is safe on any thread.
    static func decode(_ url: URL) -> NSImage? {
        lock.lock(); decodes += 1; lock.unlock()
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

    /// The picture's pixel size from the file's header (orientation applied).
    /// Reads the header only; nothing is decoded.
    static func pixelSize(of url: URL) -> NSSize? {
        guard let source = CGImageSourceCreateWithURL(url as CFURL, [kCGImageSourceShouldCache: false] as CFDictionary),
              let properties = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
              let width = (properties[kCGImagePropertyPixelWidth] as? NSNumber)?.doubleValue,
              let height = (properties[kCGImagePropertyPixelHeight] as? NSNumber)?.doubleValue,
              width > 0, height > 0 else { return nil }
        let orientation = (properties[kCGImagePropertyOrientation] as? NSNumber)?.intValue ?? 1
        return orientation >= 5 ? NSSize(width: height, height: width) : NSSize(width: width, height: height)
    }

    /// The size the FILE declares, before any decode. ImageIO first; when it
    /// reports nothing (a PNG that is only a signature and an IHDR chunk, or
    /// a truncated stream) the PNG header itself is read: 8 byte signature,
    /// then the IHDR chunk whose first two big-endian words are width and
    /// height. 33 bytes at most are read. nil means the file declares no
    /// size, and a caller treats that as "do not decode".
    static func declaredPixelSize(of url: URL) -> NSSize? {
        if let size = pixelSize(of: url) { return size }
        guard let handle = try? FileHandle(forReadingFrom: url) else { return nil }
        defer { try? handle.close() }
        guard let head = try? handle.read(upToCount: 24), head.count == 24 else { return nil }
        let signature: [UInt8] = [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]
        let bytes = [UInt8](head)
        guard Array(bytes[0..<8]) == signature, Array(bytes[12..<16]) == Array("IHDR".utf8) else { return nil }
        func word(_ at: Int) -> Double {
            Double(UInt32(bytes[at]) << 24 | UInt32(bytes[at + 1]) << 16 | UInt32(bytes[at + 2]) << 8 | UInt32(bytes[at + 3]))
        }
        let width = word(16), height = word(20)
        guard width > 0, height > 0 else { return nil }
        return NSSize(width: width, height: height)
    }

    /// RGBA8 bytes of a thumbnail (its size is its pixel size).
    static func cost(_ image: NSImage) -> Int {
        max(1, Int(image.size.width.rounded(.up)) * Int(image.size.height.rounded(.up)) * 4)
    }

    /// Caller holds `lock`. Most recently used last; evicts from the front
    /// until the budget holds (the newest entry always stays).
    private static func insert(_ image: NSImage, for key: Key) {
        if cache[key] != nil {
            total -= costs[key] ?? 0
            order.removeAll { $0 == key }
        }
        let cost = Self.cost(image)
        cache[key] = image
        costs[key] = cost
        total += cost
        order.append(key)
        shown[key] = Shown(image)
        while total > cacheByteBudget, order.count > 1 {
            let old = order.removeFirst()
            cache.removeValue(forKey: old)
            total -= costs.removeValue(forKey: old) ?? 0
        }
        if shown.count > 1024 { shown = shown.filter { $0.value.image != nil } }
    }

    /// A cache read only: never decodes. A hit becomes the most recently used.
    static func cached(_ key: Key) -> NSImage? {
        lock.lock()
        defer { lock.unlock() }
        if let hit = cache[key] {
            if order.last != key, let index = order.firstIndex(of: key) {
                order.remove(at: index)
                order.append(key)
            }
            return hit
        }
        // Evicted, but still on screen somewhere: no decode, no new request.
        if let alive = shown[key]?.image {
            insert(alive, for: key)
            return alive
        }
        return nil
    }

    /// Shares the one bounded cache (and its memory budget) with tool images.
    static func store(_ image: NSImage, for key: Key) {
        lock.lock()
        defer { lock.unlock() }
        insert(image, for: key)
    }

    /// Bytes the strong cache holds now (test instrument).
    static var cachedBytes: Int { lock.lock(); defer { lock.unlock() }; return total }

    static func resetCacheForTesting() {
        lock.lock()
        cache.removeAll(); order.removeAll(); costs.removeAll(); shown.removeAll(); total = 0
        lock.unlock()
    }

    /// Decodes on the CALLER's thread on a miss: for background callers only
    /// (the live tail). The document build uses `append`, which never decodes.
    static func thumbnail(_ reference: ChatImageReference) -> NSImage? {
        let key = Key(path: reference.path, size: reference.sizeBytes)
        if let hit = cached(key) { return hit }
        // Serialize misses: two rows asking for one file share one decode.
        decodeLock.lock()
        defer { decodeLock.unlock() }
        if let hit = cached(key) { return hit }
        guard let image = decode(reference.localURL) else { return nil }
        store(image, for: key)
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
        /// No picture: the one-line reason (undecodable, timed out, too large).
        case unavailable(String)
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
            case .unavailable(let reason):
                let text = NSAttributedString(string: reason, attributes: [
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

    /// Tool result images in the document: a reserved box per picture, the
    /// decode off the build (TranscriptMedia.toolPicture). `name` is the file
    /// the agent read; a picture with no preview is one line, not a box.
    static func append(_ references: [ChatImageReference], to text: NSMutableAttributedString,
                       style: TranscriptDoc.Style? = nil, name: String? = nil) {
        let look = Frame(style: style)
        for reference in references.prefix(4) {
            text.append(TranscriptMedia.toolPicture(reference, look: look, mediaRoot: style?.mediaRoot, name: name))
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

    // These closures expose the host's existing text rows and the live
    // metadata table only when someone opens Info.
    var infoMessages: (() -> [CommandemChat.ChatMessage])?
    var infoRecorded: ((UUID) -> ChatTurnMeta?)?
    var infoLiveTranscript: (() -> [CommandemChat.ChatMessage])?
    private var messageInfoPopover: NSPopover?

    func messageInfoTooltip(at index: Int) -> String? {
        guard let id = messageInfoLinkID(at: index) else { return nil }
        let rows = messageInfoRows(id)
        return rows.isEmpty ? MessageInfo.title : rows.map(\.line).joined(separator: "\n")
    }

    private func messageInfoLinkID(at index: Int) -> UUID? {
        guard let storage = textStorage, index >= 0, index < storage.length,
              let url = storage.attribute(.link, at: index, effectiveRange: nil) as? URL,
              let hit = TranscriptDoc.parseLink(url), hit.action == MessageInfo.action else { return nil }
        return hit.id
    }

    func messageInfoRows(_ id: UUID) -> [MessageInfo.Row] {
        if let live = infoLiveTranscript?() {
            let rows = MessageInfo.resolve(id, in: live, recorded: infoRecorded)
            if !rows.isEmpty { return rows }
        }
        return MessageInfo.resolve(id, in: infoMessages?() ?? [], recorded: infoRecorded)
    }

    @discardableResult
    func openMessageInfoLink(_ link: Any, at index: Int) -> Bool {
        guard let url = LinkOpen.clickedURL(link), let hit = TranscriptDoc.parseLink(url),
              hit.action == MessageInfo.action else { return false }
        showMessageInfo(hit.id, characterIndex: index)
        return true
    }

    @discardableResult
    func showMessageInfo(_ id: UUID, characterIndex: Int? = nil) -> Bool {
        guard window != nil else { return false }
        let rows = messageInfoRows(id)
        guard !rows.isEmpty else { return false }
        var position = visibleRect
        if let index = characterIndex, let length = textStorage?.length, index >= 0, index < length,
           let layout = layoutManager as? BubbleLayoutManager, let container = textContainer,
           let glyph = layout.rect(for: NSRange(location: index, length: 1), in: container,
                                  origin: textContainerOrigin, dx: 0, dy: 0) {
            position = glyph
        } else if let range = (layoutManager as? BubbleLayoutManager)?.hoveredRange,
                  let storage = textStorage, range.location < storage.length,
                  let decoration = storage.attribute(TranscriptDoc.bubbleAttr, at: range.location, effectiveRange: nil)
                    as? BubbleDecoration, decoration.messageID == id,
                  let layout = layoutManager as? BubbleLayoutManager, let container = textContainer,
                  let glyph = layout.rect(for: NSRange(location: range.location, length: 1), in: container,
                                         origin: textContainerOrigin, dx: 0, dy: 0) {
            position = glyph
        } else {
            position = NSRect(x: position.midX, y: position.maxY - 8, width: 1, height: 1)
        }
        messageInfoPopover?.close()
        let popover = NSPopover()
        popover.behavior = .transient
        popover.contentViewController = NSHostingController(rootView: MessageInfoPopover(rows: rows))
        messageInfoPopover = popover
        popover.show(relativeTo: position, of: self, preferredEdge: .maxY)
        return popover.isShown
    }

    private func messageInfoTarget(at point: NSPoint) -> UUID? {
        guard visibleRect.contains(point), let storage = textStorage else { return nil }
        let index = characterIndexForInsertion(at: point)
        guard index >= 0, index < storage.length else { return nil }
        if let id = messageInfoLinkID(at: index) { return id }
        return (storage.attribute(TranscriptDoc.bubbleAttr, at: index, effectiveRange: nil) as? BubbleDecoration)?.messageID
    }

    private var latestMessageInfoID: UUID? { infoMessages?().last(where: MessageInfo.supports)?.id }

    @objc private func showMessageInfoMenu(_ item: NSMenuItem) {
        let represented = (item.representedObject as? TranscriptMenuOwnership)?.retainedRepresentedObject
        if let id = (represented as? UUID) ?? latestMessageInfoID { showMessageInfo(id) }
    }

    @discardableResult
    static func showMessageInfoInKeyWindow(_ targetWindow: NSWindow? = nil) -> Bool {
        guard let window = targetWindow ?? NSApp.keyWindow, let content = window.contentView else { return false }
        let pointer = window.mouseLocationOutsideOfEventStream
        func candidates(_ view: NSView) -> [TranscriptTextView] {
            guard !view.isHidden, !view.visibleRect.isEmpty else { return [] }
            if let text = view as? TranscriptTextView, text.latestMessageInfoID != nil { return [text] }
            return view.subviews.flatMap(candidates)
        }
        let texts = candidates(content)
        for text in texts {
            if let id = text.messageInfoTarget(at: text.convert(pointer, from: nil)), text.showMessageInfo(id) {
                return true
            }
        }
        let focus = (window.firstResponder as? NSView).map { $0.convert($0.bounds, to: nil).midX }
        let target = texts.min {
            let lhs = $0.convert($0.visibleRect, to: nil)
            let rhs = $1.convert($1.visibleRect, to: nil)
            if let focus, abs(lhs.midX - focus) != abs(rhs.midX - focus) {
                return abs(lhs.midX - focus) < abs(rhs.midX - focus)
            }
            return lhs.height > rhs.height
        }
        guard let target, let id = target.latestMessageInfoID else { return false }
        return target.showMessageInfo(id)
    }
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
        // The chat or image this view showed is gone: do not leave the system
        // panel open on a file this view opened.
        if window == nil {
            TranscriptQuickLook.release(owner: self)
            messageInfoPopover?.close()
            messageInfoPopover = nil
        }
    }

    // Quick Look panel control: only the view that opened the panel takes it.
    override func acceptsPreviewPanelControl(_ panel: QLPreviewPanel!) -> Bool { TranscriptQuickLook.owns(self) }
    override func beginPreviewPanelControl(_ panel: QLPreviewPanel!) { TranscriptQuickLook.begin(panel) }
    override func endPreviewPanelControl(_ panel: QLPreviewPanel!) { TranscriptQuickLook.end(panel, owner: self) }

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
        // A picture or poster has no link of its own; its file gets the same
        // LinkOpen menu (Open, Open With, per-kind default, Reveal in Finder).
        let pictureURL = LinkOpen.linkURL(at: point, in: self) == nil ? TranscriptMedia.attachmentURL(at: point, in: self) : nil
        if let url = LinkOpen.linkURL(at: point, in: self)?.url ?? pictureURL,
           var linkItems = LinkOpen.menuItems(for: url, route: linkOpenRoute, resolve: linkTargetResolver) {
            // Quick Look, for a picture or poster inside the allowed roots only.
            // Text only here: the file checks run when the item is chosen, off the main thread.
            if let picture = pictureURL,
               TranscriptQuickLook.isLexicallyInside(picture, roots: linkOpenRoute?.projectRoots() ?? []) {
                let confined = picture
                let item = NSMenuItem(title: "Quick Look", action: #selector(quickLookPicture(_:)), keyEquivalent: "")
                item.target = self
                item.representedObject = confined
                linkItems.insert(item, at: 0)
            }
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
        if let id = messageInfoTarget(at: point) ?? latestMessageInfoID {
            let info = NSMenuItem(title: "Show Message Info", action: #selector(showMessageInfoMenu(_:)), keyEquivalent: "i")
            info.target = self
            info.representedObject = TranscriptMenuOwnership(retaining: id)
            menu.addItem(info)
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

    @objc func quickLookPicture(_ sender: NSMenuItem) {
        let url = (sender.representedObject as? TranscriptMenuOwnership)?.retainedRepresentedObject as? URL
            ?? sender.representedObject as? URL
        if let url { TranscriptQuickLook.showConfined(url, roots: linkOpenRoute?.projectRoots() ?? [], owner: self) }
    }

    /// Menu key / Shift-F10 on a link the selection sits in opens the same menu.
    override func keyDown(with event: NSEvent) {
        // Space on a selected picture or poster is Quick Look, as in Finder.
        if event.charactersIgnoringModifiers == " ", event.modifierFlags.intersection([.command, .option, .control]).isEmpty,
           let storage = textStorage,
           let file = TranscriptImage.url(selected: selectedRange(), in: storage),
           TranscriptQuickLook.isLexicallyInside(file, roots: linkOpenRoute?.projectRoots() ?? []) {
            TranscriptQuickLook.showConfined(file, roots: linkOpenRoute?.projectRoots() ?? [], owner: self)
            return
        }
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
        // A click, not a render: the transient file if it is still there,
        // else the kept copy of a small tool image.
        onOpenImage?(TranscriptPreviewStore.openableURL(for: url))
    }
}
