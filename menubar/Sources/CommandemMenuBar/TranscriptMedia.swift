import AppKit
import AVFoundation
import SwiftUI

// Local media in the settled transcript (owner-approved 2026-11-13): a Markdown
// image, and a video poster, whose target is a file INSIDE the chat's project.
//
// Affordance ledger. The document stays one text view: each picture is one
// attachment character plus a caption paragraph, no composed row.
// - A local in-project image: a thumbnail, alt text as caption, double-click
//   opens the original in the image pane (as a tool image does).
// - A local in-project mp4/mov/m4v, as a Markdown image or a file link alone
//   on its line: one poster frame with a play glyph; the caption's file name
//   is a file link (click, Open With, per-kind default all apply), and a
//   double-click on the poster opens through the same route. No playback.
// - A remote http(s) image: a link labelled with the alt text. NEVER fetched,
//   in the document and in the SwiftUI live tail alike (MarkdownImageView).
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
    static let videoExtensions: Set<String> = ["mp4", "mov", "m4v"]
    /// The per-message image cap the tool images use.
    static let imagesPerMessage = 4
    static let postersPerMessage = 2
    /// The largest box a picture is drawn in (the tool-image thumbnail box).
    static let maximumBox = NSSize(width: 320, height: 200)
    /// Reserved until a picture's own size is known: 16:9 at full width.
    static let reservedBox = NSSize(width: 320, height: 180)

    enum Kind: Equatable { case image, video }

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

    /// `path` as a regular image or video file inside `root`, or nil.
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
        else if videoExtensions.contains(ext) { kind = .video }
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
        /// Decoding failed: an image keeps `[image: alt]`, a video its link.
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
            else if kind == .video { overlay = .play(duration: facts?.duration.map(TranscriptMedia.clock)) }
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
        /// A SwiftUI row waiting for the same picture (the live tail).
        let done: ((NSImage?) -> Void)?
        init(_ attachment: Attachment) { self.attachment = attachment; done = nil }
        init(done: @escaping (NSImage?) -> Void) { self.done = done }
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
        request(file, waiter: Waiter(attachment))
    }

    private static func request(_ file: LocalFile, waiter: Waiter) {
        lock.lock()
        if waiting[file.key] != nil {
            waiting[file.key]?.append(waiter)
            lock.unlock()
            return
        }
        waiting[file.key] = [waiter]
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

    /// One load at a time, off the main thread: a transcript full of videos
    /// must not start a decoder per poster at once.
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
                    if let done = waiter.done { done(loaded?.picture); continue }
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
        case .video:
            return await poster(for: file.url)
        }
    }

    /// One frame of a video, about a second in, or the first frame the decoder
    /// can give. AVFoundation only: no playback, no audio, no new dependency.
    static func poster(for url: URL) async -> (picture: NSImage, duration: Double?)? {
        let asset = AVURLAsset(url: url)
        var seconds: Double?
        if let duration = try? await asset.load(.duration) {
            let s = CMTimeGetSeconds(duration)
            if s.isFinite, s > 0 { seconds = s }
        }
        let generator = AVAssetImageGenerator(asset: asset)
        generator.appliesPreferredTrackTransform = true
        generator.maximumSize = CGSize(width: TranscriptImage.maxPixelSize, height: TranscriptImage.maxPixelSize)
        let first = CMTime(seconds: min(1, (seconds ?? 2) / 2), preferredTimescale: 600)
        for time in [first, .zero] {
            if let frame = try? await generator.image(at: time) {
                let cg = frame.image
                return (NSImage(cgImage: cg, size: NSSize(width: cg.width, height: cg.height)), seconds)
            }
        }
        return nil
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

    // MARK: A picture for a SwiftUI row (the live tail, a document preview)

    /// What a Markdown image reference shows in a SwiftUI row, decided from
    /// the text alone: no file is touched and nothing is fetched.
    enum RowPresentation: Equatable {
        /// A remote image: a link labelled with the alt text. NEVER fetched.
        case link(label: String, url: URL)
        /// A path that may be a file in the project; `rowPicture` decides.
        case local
        /// A data: URL, another scheme, or a surface with no media root.
        case text
    }

    static func rowPresentation(alt: String, src: String, root: String?) -> RowPresentation {
        let raw = src.trimmingCharacters(in: .whitespaces)
        let lower = raw.lowercased()
        if lower.hasPrefix("http://") || lower.hasPrefix("https://") {
            guard let url = URL(string: raw), let host = url.host, !host.isEmpty else { return .text }
            return .link(label: alt.isEmpty ? host : alt, url: url)
        }
        guard let root, !root.isEmpty, !raw.isEmpty else { return .text }
        if hasScheme(raw), !lower.hasPrefix("file:") { return .text }
        return .local
    }

    /// A relative reference in a document that has its own folder (the Files
    /// preview) is resolved against that folder; confinement to the root
    /// still applies afterwards.
    private static func rowPath(_ src: String, base: URL?) -> String {
        let raw = src.trimmingCharacters(in: .whitespaces)
        guard let base, !raw.hasPrefix("/"), !raw.hasPrefix("~"), !hasScheme(raw) else { return src }
        return base.path + "/" + raw
    }

    /// The thumbnail for a local in-project image named by a SwiftUI row, or
    /// nil (outside the project, not an image, undecodable). The path checks
    /// and the decode both run off the caller's actor, and the picture comes
    /// from, and lands in, the cache the settled document uses: a message
    /// that leaves the live tail finds its picture already there.
    static func rowPicture(src: String, base: URL?, root: String?) async -> NSImage? {
        guard rowPresentation(alt: "", src: src, root: root) == .local, let root else { return nil }
        let path = rowPath(src, base: base)
        let source = await Task.detached(priority: .utility) { resolve(path, root: root) }.value
        guard case .local(let file) = source, file.kind == .image else { return nil }
        if let hit = TranscriptImage.cached(file.key) { return hit }
        if knownFacts(file.key)?.failed == true { return nil }
        return await withCheckedContinuation { waiting in
            request(file, waiter: Waiter(done: { waiting.resume(returning: $0) }))
        }
    }

    static func resetForTesting() {
        lock.lock()
        resolved.removeAll(); facts.removeAll(); factsOrder.removeAll()
        lock.unlock()
    }

    // MARK: Document building

    static func clock(_ seconds: Double) -> String {
        let total = max(0, Int(seconds.rounded()))
        let h = total / 3600, m = (total % 3600) / 60, s = total % 60
        return h > 0 ? String(format: "%d:%02d:%02d", h, m, s) : String(format: "%d:%02d", m, s)
    }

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
        return text.contains("![") || mayHoldVideoLink(text)
    }

    private static func mayHoldVideoLink(_ text: String) -> Bool {
        guard text.contains("](") else { return false }
        return videoExtensions.contains { text.range(of: "." + $0, options: .caseInsensitive) != nil }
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

    /// A file link line: the name is the link, the size follows in meta.
    private static func fileLine(_ file: LocalFile, facts: Facts?, look: TranscriptImage.Frame,
                                 font: NSFont) -> NSMutableAttributedString {
        let line = NSMutableAttributedString(string: String(file.url.lastPathComponent.prefix(80)), attributes: [
            .font: font, .foregroundColor: NSColor.linkColor, .link: file.url,
            .underlineStyle: NSUnderlineStyle.single.rawValue,
        ])
        var tail = ""
        if let duration = facts?.duration { tail += " · " + clock(duration) }
        tail += " · " + humanSize(file.size)
        line.append(NSAttributedString(string: tail, attributes: [.font: font, .foregroundColor: look.captionColor]))
        return line
    }

    private static func appendVideo(_ file: LocalFile, into out: NSMutableAttributedString,
                                    style: TranscriptDoc.Style) {
        let look = TranscriptImage.Frame(style: style)
        let known = knownFacts(file.key)
        // Over the cap, or a file the decoder already refused: a labelled
        // file link, no poster.
        if count(.video, in: out) >= postersPerMessage || known?.failed == true {
            let line = fileLine(file, facts: known, look: look, font: style.body)
            line.append(NSAttributedString(string: "\n"))
            line.addAttribute(.paragraphStyle, value: TranscriptDoc.para(spacing: 7),
                              range: NSRange(location: 0, length: line.length))
            out.append(line)
            return
        }
        out.append(picture(file, caption: fileLine(file, facts: known, look: look, font: look.captionFont), look: look))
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
            case .video:
                appendVideo(file, into: out, style: style)
                return true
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

    /// `[label](target)` and nothing else on the line.
    static func soloLink(_ line: String) -> (label: String, target: String)? {
        let s = line.trimmingCharacters(in: .whitespaces)
        guard s.hasPrefix("["), s.hasSuffix(")"), let close = s.range(of: "](") else { return nil }
        let label = String(s[s.index(after: s.startIndex)..<close.lowerBound])
        var target = String(s[close.upperBound..<s.index(before: s.endIndex)])
        guard !label.contains("]"), !target.contains(")"), !target.contains("](") else { return nil }
        if let space = target.firstIndex(of: " ") { target = String(target[..<space]) }
        return target.isEmpty ? nil : (label, target)
    }

    /// A prose block in which a file link ALONE ON ITS LINE targets a local
    /// in-project video: that line becomes a poster, the rest stays prose.
    /// False (the usual case) = the caller renders the block as it always did.
    /// A remote video URL never matches, so it stays a plain link.
    static func appendProse(_ s: String, into out: NSMutableAttributedString,
                            style: TranscriptDoc.Style, message: UUID?) -> Bool {
        guard style.mediaRoot != nil, mayHoldVideoLink(s) else { return false }
        enum Part { case text(String), video(LocalFile) }
        var parts: [Part] = []
        var pending: [String] = []
        var found = false
        for line in s.components(separatedBy: "\n") {
            if let link = soloLink(line), case .local(let file) = resolve(link.target, root: style.mediaRoot),
               file.kind == .video {
                if !pending.isEmpty { parts.append(.text(pending.joined(separator: "\n"))); pending = [] }
                parts.append(.video(file))
                found = true
            } else {
                pending.append(line)
            }
        }
        guard found else { return false }
        if !pending.isEmpty { parts.append(.text(pending.joined(separator: "\n"))) }
        for part in parts {
            switch part {
            case .text(let text):
                if !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    TranscriptDoc.appendMarkdown(text, into: out, style: style, message: message)
                }
            case .video(let file):
                appendVideo(file, into: out, style: style)
            }
        }
        return true
    }

    // MARK: Opening a video

    /// The video when `range` is exactly one poster attachment (what a
    /// double-click on it leaves selected).
    static func video(selected range: NSRange, in text: NSAttributedString) -> URL? {
        guard range.length == 1, range.location < text.length,
              let attachment = text.attribute(.attachment, at: range.location, effectiveRange: nil) as? Attachment,
              attachment.kind == .video else { return nil }
        return attachment.url
    }

    /// Through LinkOpen, so Open With and the per-kind default apply. Never
    /// plays in place.
    @MainActor
    static func openVideo(_ url: URL, route: LinkOpen.Route?) {
        if let route { route.openFile(url.path, nil) } else { LinkOpen.open(url) }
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
