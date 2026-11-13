import AppKit
import SwiftUI

// Local media in the settled transcript (owner-approved 2026-11-13): a Markdown
// image whose target is a file INSIDE the chat's project.
//
// Affordance ledger. The document stays one text view: each picture is one
// attachment character plus a caption paragraph, no composed row.
// - A local in-project image: a thumbnail, alt text as caption, double-click
//   opens the original in the image pane (as a tool image does).
// - A remote http(s) image: a link labelled with the alt text. NEVER fetched.
// - A data: URL, a path outside the project, a symlink that leaves it, a
//   missing file: the textual `[image: alt]` the document always printed.
//
// Nothing here reads or decodes a file on the document build. The build does
// one bounded path resolution per media reference (memoized briefly) and
// reserves the picture's box; decoding runs on a background task and the
// picture is swapped into the SAME attachment, so the document's text and
// heights do not change when it arrives.
enum TranscriptMedia {
    static let imageExtensions: Set<String> = ["png", "jpg", "jpeg", "gif", "heic", "heif", "webp", "bmp", "tiff", "tif"]
    /// The per-message image cap the tool images use.
    static let imagesPerMessage = 4
    /// The largest box a picture is drawn in (the tool-image thumbnail box).
    static let maximumBox = NSSize(width: 320, height: 200)
    /// Reserved until a picture's own size is known: 16:9 at full width.
    static let reservedBox = NSSize(width: 320, height: 180)

    enum Kind: Equatable { case image }

    /// A regular file inside the project, with the facts one stat gives.
    struct LocalFile: Equatable {
        let url: URL
        let size: Int
        let mtime: TimeInterval
        let kind: Kind
        var key: TranscriptImage.Key { .init(path: url.path, size: size, mtime: mtime) }
    }

    enum Source: Equatable {
        case local(LocalFile)
        case remote(URL)
        case none
    }

    // MARK: Resolution and confinement

    private static let lock = NSLock()
    private static var resolved: [String: (source: Source, at: TimeInterval)] = [:]
    /// How long one resolution is reused. A streaming turn rebuilds the
    /// document per settled message; this keeps the stat calls flat.
    static let resolutionTTL: TimeInterval = 3

    private static func hasScheme(_ s: String) -> Bool {
        guard let colon = s.firstIndex(of: ":"), colon != s.startIndex,
              s[s.startIndex].isLetter else { return false }
        return s[..<colon].allSatisfy { $0.isLetter || $0.isNumber || $0 == "+" || $0 == "." || $0 == "-" }
    }

    /// What a Markdown `src` (or link target) refers to. `root` is the chat's
    /// project directory; nil (every non-chat surface) resolves nothing.
    static func resolve(_ src: String, root: String?) -> Source {
        guard let root, !root.isEmpty else { return .none }
        let memoKey = root + "\u{1}" + src
        let now = ProcessInfo.processInfo.systemUptime
        lock.lock()
        if let hit = resolved[memoKey], now - hit.at < resolutionTTL { lock.unlock(); return hit.source }
        lock.unlock()
        let source = resolveUncached(src, root: root)
        lock.lock()
        if resolved.count > 512 { resolved.removeAll() }
        resolved[memoKey] = (source, now)
        lock.unlock()
        return source
    }

    private static func resolveUncached(_ src: String, root: String) -> Source {
        let raw = src.trimmingCharacters(in: .whitespaces)
        let lower = raw.lowercased()
        if lower.hasPrefix("http://") || lower.hasPrefix("https://") {
            guard let url = URL(string: raw), url.host?.isEmpty == false else { return .none }
            return .remote(url)
        }
        var path: String
        if lower.hasPrefix("file:") {
            guard let url = URL(string: raw), let local = FileLinkOpen.localPath(fromMarkdownURL: url) else { return .none }
            path = local
        } else if hasScheme(raw) {
            // data:, javascript:, and every other scheme: never a local file.
            return .none
        } else {
            path = raw.removingPercentEncoding ?? raw
        }
        let base = (root as NSString).expandingTildeInPath
        if path.hasPrefix("~") { path = (path as NSString).expandingTildeInPath }
        if !path.hasPrefix("/") { path = (base as NSString).appendingPathComponent(path) }
        guard let file = confined(path, root: base) else { return .none }
        return .local(file)
    }

    /// `path` as a regular image file inside `root`, or nil.
    ///
    /// Confinement is the helper the file links use (`FileLinkOpen.relativePath`:
    /// both ends standardized, so `..` cannot climb out), applied twice: to
    /// the path as written, and again after resolving symlinks on both ends,
    /// because a symlink inside the project can point anywhere.
    static func confined(_ path: String, root: String) -> LocalFile? {
        let written = URL(fileURLWithPath: path).standardizedFileURL.path
        guard FileLinkOpen.relativePath(written, under: root) != nil else { return nil }
        let real = URL(fileURLWithPath: written).resolvingSymlinksInPath().path
        let realRoot = URL(fileURLWithPath: root).resolvingSymlinksInPath().path
        guard FileLinkOpen.relativePath(real, under: realRoot) != nil else { return nil }
        let ext = (real as NSString).pathExtension.lowercased()
        let kind: Kind
        if imageExtensions.contains(ext) { kind = .image }
        else { return nil }
        guard let attrs = try? FileManager.default.attributesOfItem(atPath: real),
              (attrs[.type] as? FileAttributeType) == .typeRegular else { return nil }
        return LocalFile(url: URL(fileURLWithPath: real),
                         size: (attrs[.size] as? NSNumber)?.intValue ?? 0,
                         mtime: (attrs[.modificationDate] as? Date)?.timeIntervalSince1970 ?? 0,
                         kind: kind)
    }

    // MARK: What is known about a file after one load

    struct Facts: Equatable {
        /// The decoded thumbnail's pixel size (aspect is what matters).
        var size: NSSize?
        var duration: Double?
        /// Decoding failed: the reference keeps its textual fallback.
        var failed = false
    }

    private static var facts: [TranscriptImage.Key: Facts] = [:]
    private static var factsOrder: [TranscriptImage.Key] = []
    private static let factsLimit = 512

    static func knownFacts(_ key: TranscriptImage.Key) -> Facts? {
        lock.lock(); defer { lock.unlock() }
        return facts[key]
    }

    private static func remember(_ value: Facts, for key: TranscriptImage.Key) {
        lock.lock(); defer { lock.unlock() }
        if facts[key] == nil { factsOrder.append(key) }
        facts[key] = value
        if factsOrder.count > factsLimit { facts.removeValue(forKey: factsOrder.removeFirst()) }
    }

    /// The box a picture of `size` is drawn in: aspect kept, never larger than
    /// `maximumBox`, never upscaled.
    static func box(for size: NSSize?) -> NSSize {
        guard let size, size.width > 0, size.height > 0 else { return reservedBox }
        let scale = min(1, min(maximumBox.width / size.width, maximumBox.height / size.height))
        return NSSize(width: max(1, (size.width * scale).rounded()), height: max(1, (size.height * scale).rounded()))
    }

    // MARK: The attachment

    /// One picture in the document. It is created with its final bounds; the
    /// picture arrives later and is drawn inside them, so installing it never
    /// changes a line height.
    final class Attachment: TranscriptImage.Attachment {
        let kind: Kind
        let key: TranscriptImage.Key
        let look: TranscriptImage.Frame
        let box: NSSize
        /// True once the real picture (or the failure tile) is installed.
        private(set) var settled = false

        init(file: LocalFile, look: TranscriptImage.Frame, box: NSSize) {
            kind = file.kind
            key = file.key
            self.look = look
            self.box = box
            super.init(url: file.url)
            bounds = NSRect(origin: .zero, size: box)
        }
        required init?(coder: NSCoder) { nil }

        func install(_ picture: NSImage?, facts: Facts?) {
            let overlay: TranscriptImage.Overlay
            if facts?.failed == true { overlay = .unavailable }
            else { overlay = .none }
            image = TranscriptImage.framed(picture, box: box, frame: look, overlay: overlay)
            settled = picture != nil || facts?.failed == true
        }
    }

    /// Posted on the main queue with the attachment as object, after its
    /// picture is installed. The transcript text view redraws that character.
    static let didInstall = Notification.Name("commandem.transcriptMedia.didInstall")
    /// Posted on the main queue after one file finished loading (object: its
    /// path as NSString), whether or not any attachment was still waiting.
    static let didFinishLoad = Notification.Name("commandem.transcriptMedia.didFinishLoad")

    // MARK: Loading (never on the build)

    private final class Waiter {
        weak var attachment: Attachment?
        init(_ attachment: Attachment) { self.attachment = attachment }
    }
    private static var waiting: [TranscriptImage.Key: [Waiter]] = [:]
    private static var chain: Task<Void, Never>?
    /// Test seam: loads requested while true are queued, not started.
    nonisolated(unsafe) static var holdsLoadsForTesting = false {
        didSet { if !holdsLoadsForTesting { releaseHeldLoads() } }
    }
    private static var held: [LocalFile] = []
    /// Test instrument: every load ever started (never reset by production code).
    nonisolated(unsafe) static var loadsStarted = 0

    private static func request(_ file: LocalFile, for attachment: Attachment) {
        lock.lock()
        if waiting[file.key] != nil {
            waiting[file.key]?.append(Waiter(attachment))
            lock.unlock()
            return
        }
        waiting[file.key] = [Waiter(attachment)]
        if holdsLoadsForTesting {
            held.append(file)
            lock.unlock()
            return
        }
        lock.unlock()
        start(file)
    }

    private static func releaseHeldLoads() {
        lock.lock()
        let files = held
        held = []
        lock.unlock()
        for file in files { start(file) }
    }

    /// One load at a time, off the main thread: a transcript full of pictures
    /// must not start a decoder per picture at once.
    private static func start(_ file: LocalFile) {
        lock.lock()
        loadsStarted += 1
        let previous = chain
        chain = Task.detached(priority: .utility) {
            await previous?.value
            let loaded = await load(file)
            var known = Facts()
            if let loaded {
                known.size = loaded.picture.size
                known.duration = loaded.duration
                TranscriptImage.store(loaded.picture, for: file.key)
            } else {
                known.failed = true
            }
            remember(known, for: file.key)
            let facts = known
            await MainActor.run {
                lock.lock()
                let waiters = waiting.removeValue(forKey: file.key) ?? []
                lock.unlock()
                for waiter in waiters {
                    guard let attachment = waiter.attachment else { continue }
                    attachment.install(loaded?.picture, facts: facts)
                    NotificationCenter.default.post(name: didInstall, object: attachment)
                }
                NotificationCenter.default.post(name: didFinishLoad, object: file.url.path as NSString)
            }
        }
        lock.unlock()
    }

    private static func load(_ file: LocalFile) async -> (picture: NSImage, duration: Double?)? {
        switch file.kind {
        case .image:
            return TranscriptImage.decode(file.url).map { ($0, nil) }
        }
    }

    /// Harness and test helper: load one file now and wait for it, so a
    /// snapshot shows the picture rather than its placeholder. Blocks; never
    /// called by the app.
    static func loadNowForHarness(_ path: String, root: String) {
        guard case .local(let file) = resolveUncached(path, root: root) else { return }
        let done = DispatchSemaphore(value: 0)
        Task.detached(priority: .userInitiated) {
            let loaded = await load(file)
            var known = Facts()
            if let loaded {
                known.size = loaded.picture.size
                known.duration = loaded.duration
                TranscriptImage.store(loaded.picture, for: file.key)
            } else {
                known.failed = true
            }
            remember(known, for: file.key)
            done.signal()
        }
        done.wait()
    }

    static func resetForTesting() {
        lock.lock()
        resolved.removeAll(); facts.removeAll(); factsOrder.removeAll()
        lock.unlock()
    }

    // MARK: Document building

    static func humanSize(_ bytes: Int) -> String {
        ByteCountFormatter.string(fromByteCount: Int64(max(0, bytes)), countStyle: .file)
    }

    private static func count(_ kind: Kind, in text: NSAttributedString) -> Int {
        var n = 0
        text.enumerateAttribute(.attachment, in: NSRange(location: 0, length: text.length)) { value, _, _ in
            if (value as? Attachment)?.kind == kind { n += 1 }
        }
        return n
    }

    /// A cheap test for "this message may hold media", used to keep such a
    /// message out of the text-fragment cache (which must not retain
    /// attachments, and whose key cannot see a file appear or change).
    static func mayHoldMedia(_ text: String, style: TranscriptDoc.Style) -> Bool {
        guard style.mediaRoot != nil else { return false }
        return text.contains("![")
    }

    private static func picture(_ file: LocalFile, caption: NSAttributedString,
                                look: TranscriptImage.Frame) -> NSAttributedString {
        let known = knownFacts(file.key)
        let cached = TranscriptImage.cached(file.key)
        let attachment = Attachment(file: file, look: look, box: box(for: known?.size ?? cached?.size))
        attachment.install(cached, facts: known)
        if cached == nil, known?.failed != true { request(file, for: attachment) }
        return TranscriptImage.block(attachment, caption: caption, frame: look)
    }

    /// `case .image(alt, src)`. False = keep the textual `[image: alt]`.
    static func appendMarkdownImage(alt: String, src: String, into out: NSMutableAttributedString,
                                    style: TranscriptDoc.Style) -> Bool {
        switch resolve(src, root: style.mediaRoot) {
        case .none:
            return false
        case .remote(let url):
            // A link the owner may click. Never fetched.
            let line = NSMutableAttributedString(string: alt.isEmpty ? (url.host ?? url.absoluteString) : alt, attributes: [
                .font: style.body, .foregroundColor: NSColor.linkColor, .link: url,
                .underlineStyle: NSUnderlineStyle.single.rawValue,
            ])
            line.append(NSAttributedString(string: "\n"))
            line.addAttribute(.paragraphStyle, value: TranscriptDoc.para(spacing: 7),
                              range: NSRange(location: 0, length: line.length))
            out.append(line)
            return true
        case .local(let file):
            switch file.kind {
            case .image:
                guard count(.image, in: out) < imagesPerMessage, knownFacts(file.key)?.failed != true else { return false }
                let look = TranscriptImage.Frame(style: style)
                let label = alt.isEmpty ? file.url.lastPathComponent : alt
                let caption = NSAttributedString(string: String(label.prefix(160)), attributes: [
                    .font: look.captionFont, .foregroundColor: look.captionColor,
                ])
                out.append(picture(file, caption: caption, look: look))
                return true
            }
        }
    }

    /// The chat pane's project directory, for the transcript environment.
    @MainActor
    static func root(model: CommandemModel, project: String) -> String? {
        guard let dir = model.projects.first(where: { $0.name == project })?.workingDir, !dir.isEmpty else { return nil }
        return (dir as NSString).expandingTildeInPath
    }
}

private struct TranscriptMediaRootKey: EnvironmentKey {
    static let defaultValue: String? = nil
}

extension EnvironmentValues {
    /// The chat's project directory. Local Markdown media is rendered only
    /// from inside it. nil (the default, and every non-chat surface) renders none.
    var transcriptMediaRoot: String? {
        get { self[TranscriptMediaRootKey.self] }
        set { self[TranscriptMediaRootKey.self] = newValue }
    }
}
