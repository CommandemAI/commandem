import AppKit
import AVFoundation
import SwiftUI
import Combine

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
// Loading is bounded: one file at a time per kind (images and videos on
// separate lanes), a time limit per file with cancellation, and a byte and
// pixel cap checked before any decode. A limit that is hit is named in the
// picture's box and on its file link.
//
// Nothing here decodes a file on the document build. The build resolves a
// media reference's path once, the first time it is seen (later checks run in
// the background), and reserves the picture's box; decoding runs on a background task and the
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
        /// An image's pixel size from its header, read with the path checks
        /// (no decode), so its box has the right shape before it loads.
        var pixels: NSSize? = nil
        /// A tool result image: a transient file outside the project.
        var isToolImage = false
        /// The id a tool result image's kept preview is stored under
        /// (TranscriptPreviewStore). nil when there is none to look for.
        var previewID: String? = nil
        var key: TranscriptImage.Key { .init(path: url.path, size: size, mtime: mtime) }
    }

    enum Source: Equatable {
        case local(LocalFile)
        case remote(URL)
        case none
        /// A path that has not been checked yet. The build shows a reserved
        /// box; the check runs off the build and a rebuild swaps it.
        case pending
    }

    // MARK: Resolution and confinement

    private static let lock = NSLock()
    private static let resolved = BoundedLRU<String, (source: Source, at: TimeInterval)>(limit: 2048)
    private static var refreshing: Set<String> = []
    /// After this long a remembered resolution is checked again, in the
    /// background. Variable for tests.
    nonisolated(unsafe) static var resolutionTTL: TimeInterval = 3
    /// Test instruments: path checks run on the caller, and in the background.
    nonisolated(unsafe) private(set) static var resolutionsOnCaller = 0
    nonisolated(unsafe) private(set) static var resolutionsInBackground = 0
    /// Posted on the main queue when a background check changed an answer
    /// (a file appeared, was replaced, or went away).
    static let didChangeResolution = Notification.Name("commandem.transcriptMedia.didChangeResolution")

    private static func hasScheme(_ s: String) -> Bool {
        guard let colon = s.firstIndex(of: ":"), colon != s.startIndex,
              s[s.startIndex].isLetter else { return false }
        return s[..<colon].allSatisfy { $0.isLetter || $0.isNumber || $0 == "+" || $0 == "." || $0 == "-" }
    }

    /// Test instrument: called with the path whenever the file system is
    /// touched (confinement stat or header read), so a test can prove the
    /// document build touches none.
    nonisolated(unsafe) static var fileSystemProbe: (@Sendable (String) -> Void)?

    /// Changes when a background check answered a reference. The transcript
    /// views observe it and carry the value in their style, so one answer
    /// rebuilds the rows that were showing a reserved box.
    final class Epoch: ObservableObject {
        static let shared = Epoch()
        @Published fileprivate(set) var value = 0
        /// The media roots whose answers landed in the latest change.
        let changedRoots = PassthroughSubject<Set<String>, Never>()
    }

    /// One media root's own epoch. A style carries this, not the global one,
    /// so an answer for one project's pictures does not re-key another's chats.
    nonisolated(unsafe) private static var rootEpochs: [String: Int] = [:]
    static func epoch(forRoot root: String?) -> Int {
        guard let root else { return 0 }
        lock.lock(); defer { lock.unlock() }
        return rootEpochs[root] ?? 0
    }

    /// Held by a transcript view in place of observing the global epoch: it
    /// wakes its view only when an answer lands for the view's own root.
    /// `root` is set from the view's body; it is not published.
    final class EpochFollower: ObservableObject {
        var root: String?
        private var token: AnyCancellable?
        init() {
            token = Epoch.shared.changedRoots.sink { [weak self] roots in
                guard let self, let root = self.root, roots.contains(root) else { return }
                self.objectWillChange.send()
            }
        }
    }
    nonisolated(unsafe) private static var pendingRoots = Set<String>()
    nonisolated(unsafe) private static var epochValue = 0
    static var epoch: Int { lock.lock(); defer { lock.unlock() }; return epochValue }
    /// References whose first check is still running. Test instrument.
    static var pendingResolutionCount: Int { lock.lock(); defer { lock.unlock() }; return refreshing.count }

    nonisolated(unsafe) private static var epochScheduled = false
    /// How long answers are gathered into one epoch change.
    static let epochCoalesceWindow: TimeInterval = 0.05

    /// Answers that arrive within one window make ONE epoch change, so a chat
    /// with many pictures rebuilds once, not once per picture.
    nonisolated(unsafe) private static var lastBump: TimeInterval = 0
    nonisolated(unsafe) private static var firstBump: TimeInterval = 0
    /// A burst of answers that keeps arriving (the bounded queue spreads a
    /// long burst over several windows) still publishes once, but never later
    /// than this after the first answer.
    static let epochCoalesceCap: TimeInterval = 0.5

    private static func bumpEpoch(root: String) {
        let now = ProcessInfo.processInfo.systemUptime
        lock.lock()
        lastBump = now
        pendingRoots.insert(root)
        if epochScheduled { lock.unlock(); return }
        epochScheduled = true
        firstBump = now
        lock.unlock()
        fireEpochWhenQuiet()
    }

    private static func fireEpochWhenQuiet() {
        DispatchQueue.main.asyncAfter(deadline: .now() + epochCoalesceWindow) {
            let now = ProcessInfo.processInfo.systemUptime
            lock.lock()
            let quiet = now - lastBump >= epochCoalesceWindow
            let capped = now - firstBump >= epochCoalesceCap
            if !quiet && !capped { lock.unlock(); fireEpochWhenQuiet(); return }
            epochValue += 1; epochScheduled = false; let v = epochValue
            let roots = pendingRoots; pendingRoots = []
            for root in roots { rootEpochs[root, default: 0] += 1 }
            lock.unlock()
            Epoch.shared.value = v
            Epoch.shared.changedRoots.send(roots)
        }
    }

    /// A small least-recently-used map, used under TranscriptMedia's lock.
    /// Remembers what a file's size and box were, so a rebuild or a reopened
    /// chat reserves the true box at once. Over its limit it drops the
    /// least recently used tenth, never everything.
    final class BoundedLRU<Key: Hashable, Value>: @unchecked Sendable {
        private var items: [Key: (value: Value, tick: UInt64)] = [:]
        private var clock: UInt64 = 0
        let limit: Int
        init(limit: Int) { self.limit = limit }
        var count: Int { items.count }
        subscript(key: Key) -> Value? {
            get {
                guard var hit = items[key] else { return nil }
                clock += 1; hit.tick = clock; items[key] = hit
                return hit.value
            }
            set {
                guard let newValue else { items.removeValue(forKey: key); return }
                clock += 1
                items[key] = (newValue, clock)
                if items.count > limit {
                    let drop = items.sorted { $0.value.tick < $1.value.tick }.prefix(max(1, limit / 10)).map(\.key)
                    for k in drop { items.removeValue(forKey: k) }
                }
            }
        }
        func removeAll() { items.removeAll() }
    }

    /// The part of a reference decided from its text alone: no file system.
    private enum Decision { case decided(Source), path(String) }

    private static func decide(_ src: String, root: String) -> Decision {
        let raw = src.trimmingCharacters(in: .whitespaces)
        let lower = raw.lowercased()
        if lower.hasPrefix("http://") || lower.hasPrefix("https://") {
            guard let url = URL(string: raw), url.host?.isEmpty == false else { return .decided(.none) }
            return .decided(.remote(url))
        }
        var path: String
        if lower.hasPrefix("file:") {
            guard let url = URL(string: raw), let local = FileLinkOpen.localPath(fromMarkdownURL: url) else { return .decided(.none) }
            path = local
        } else if hasScheme(raw) {
            // data:, javascript:, and every other scheme: never a local file.
            return .decided(.none)
        } else {
            path = raw.removingPercentEncoding ?? raw
        }
        let base = (root as NSString).expandingTildeInPath
        if path.hasPrefix("~") { path = (path as NSString).expandingTildeInPath }
        if !path.hasPrefix("/") { path = (base as NSString).appendingPathComponent(path) }
        return .path(path)
    }

    /// What a Markdown `src` (or link target) refers to, for the DOCUMENT
    /// BUILD: it never touches the file system. A reference decided by its
    /// text (remote, data:, another scheme) answers at once; a path answers
    /// from memory, or `.pending` the first time it is seen while the
    /// confinement stat and header read run on a background queue. That
    /// answer is used by the next build, which the epoch triggers. An older
    /// answer is re-checked in the background after `resolutionTTL`.
    static func resolveForBuild(_ src: String, root: String?) -> Source {
        guard let root, !root.isEmpty else { return .none }
        if isSnapshotting { return resolve(src, root: root) }
        let memoKey = root + "\u{1}" + src
        let now = ProcessInfo.processInfo.systemUptime
        lock.lock()
        if let hit = resolved[memoKey] {
            let stale = now - hit.at >= resolutionTTL && !refreshing.contains(memoKey)
            if stale { refreshing.insert(memoKey) }
            lock.unlock()
            if stale { refresh(memoKey, src: src, root: root) }
            return hit.source
        }
        let starting = !refreshing.contains(memoKey)
        lock.unlock()
        switch decide(src, root: root) {
        case .decided(let source):
            return source
        case .path:
            if starting {
                lock.lock(); refreshing.insert(memoKey); lock.unlock()
                refresh(memoKey, src: src, root: root)
            }
            return .pending
        }
    }

    /// The same answer, checked right here (a background task, a test, the
    /// one-frame snapshot harness). Never call it from a document build.
    static func resolve(_ src: String, root: String?) -> Source {
        guard let root, !root.isEmpty else { return .none }
        let memoKey = root + "\u{1}" + src
        lock.lock()
        if let hit = resolved[memoKey]?.source { lock.unlock(); return hit }
        resolutionsOnCaller += 1
        lock.unlock()
        let source = resolveUncached(src, root: root)
        lock.lock()
        resolved[memoKey] = (source, ProcessInfo.processInfo.systemUptime)
        lock.unlock()
        return source
    }

    /// The background confinement checks and header reads share this queue, so
    /// a project with hundreds of references never starts hundreds of threads.
    private static let resolutionQueue: OperationQueue = {
        let queue = OperationQueue()
        queue.name = "commandem.transcript-media.resolution"
        queue.qualityOfService = .utility
        queue.maxConcurrentOperationCount = maximumConcurrentResolutions
        return queue
    }()

    private static func refresh(_ memoKey: String, src: String, root: String) {
        resolutionQueue.addOperation {
            let source = resolveUncached(src, root: root)
            lock.lock()
            let changed = resolved[memoKey]?.source != source
            resolved[memoKey] = (source, ProcessInfo.processInfo.systemUptime)
            refreshing.remove(memoKey)
            resolutionsInBackground += 1
            lock.unlock()
            if changed {
                bumpEpoch(root: root)
                DispatchQueue.main.async { NotificationCenter.default.post(name: didChangeResolution, object: nil) }
            }
        }
    }

    private static func resolveUncached(_ src: String, root: String) -> Source {
        switch decide(src, root: root) {
        case .decided(let source): return source
        case .path(let path):
            guard let file = confined(path, root: (root as NSString).expandingTildeInPath) else { return .none }
            return .local(file)
        }
    }

    /// The file's own stat, taken from an open descriptor that never follows a
    /// link and never blocks, and only for a regular file with one name. More
    /// than one name means a hard link, which can alias a file outside the
    /// project that the path checks cannot see.
    static func regularFileStat(_ path: String) -> stat? {
        let fd = open(path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC)
        guard fd >= 0 else { return nil }
        defer { close(fd) }
        var st = stat()
        guard fstat(fd, &st) == 0, (st.st_mode & S_IFMT) == S_IFREG, st.st_nlink == 1 else { return nil }
        return st
    }

    /// `path` as a regular image or video file inside `root`, or nil.
    ///
    /// Confinement is the helper the file links use (`FileLinkOpen.relativePath`:
    /// both ends standardized, so `..` cannot climb out), applied twice: to
    /// the path as written, and again after resolving symlinks on both ends,
    /// because a symlink inside the project can point anywhere.
    static func confined(_ path: String, root: String) -> LocalFile? {
        fileSystemProbe?(path)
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
        guard let st = regularFileStat(real) else { return nil }
        var file = LocalFile(url: URL(fileURLWithPath: real),
                             size: Int(st.st_size),
                             mtime: Double(st.st_mtimespec.tv_sec) + Double(st.st_mtimespec.tv_nsec) / 1e9,
                             kind: kind)
        // Header only, and only under the byte cap. A video's frame size is
        // not read here (AVFoundation is asynchronous): it reserves 16:9.
        if kind == .image, file.size <= maximumImageBytes { file.pixels = headerSize(file) }
        return file
    }

    // MARK: What is known about a file after one load

    /// Why a file has no picture.
    enum Failure: Error, Equatable {
        /// The decoder refused it: an image keeps `[image: alt]`, a video its link.
        case undecodable
        /// The file system confirmed the referenced file is gone.
        case missing
        /// It did not load within `loadTimeLimit`. Tried again later.
        case timedOut
        /// Over a byte or pixel limit; never decoded.
        case tooLarge

        /// One line, drawn in the picture's box and added to its file link.
        var label: String {
            switch self {
            case .undecodable: return "No preview"
            case .missing: return "Image no longer available (temporary file was removed)"
            case .timedOut: return "Preview timed out: the file did not answer"
            case .tooLarge: return "Too large to preview"
            }
        }
    }

    struct Facts: Equatable {
        /// The decoded thumbnail's pixel size (aspect is what matters).
        var size: NSSize?
        var duration: Double?
        var failure: Failure?
        var failed: Bool { failure != nil }
    }

    // MARK: Limits (audit 2026-11-13: loads were unbounded)

    /// How long one file may take. Past it the load is cancelled, its box
    /// says so, and the lane moves on to the next file. Variable for tests.
    nonisolated(unsafe) static var loadTimeLimit: TimeInterval = 4
    /// Waits between a load that timed out and its next try. A file that did
    /// not answer in time is tried again after each delay, while its box says
    /// Loading; only after the last try does it settle as timed out.
    static let loadingLabel = "Loading"
    static let defaultRetryBackoff: [TimeInterval] = [1.5, 4, 10]
    nonisolated(unsafe) static var retryBackoff: [TimeInterval] = defaultRetryBackoff
    /// A timed-out file is tried again after this long (a network volume
    /// that was asleep), not remembered as failed for the session.
    static let retryTimedOutAfter: TimeInterval = 30
    /// At most this many confinement checks and header reads run in the
    /// background at once (a project with hundreds of references must not start
    /// hundreds of threads on a slow volume).
    static let maximumConcurrentResolutions = 4
    /// A header read that has not answered by now reserves the default box.
    nonisolated(unsafe) static var headerReadTimeLimit: TimeInterval = 1.0
    /// An image file larger than this is not decoded.
    static let maximumImageBytes = 64 << 20
    /// Width x height. A thumbnail of a large PNG still decodes every pixel,
    /// so a 30000 x 30000 file written into the project would cost gigabytes.
    static let maximumPixels = 50_000_000
    /// A video file larger than this gets no poster (its link remains).
    static let maximumVideoBytes = 8 << 30
    /// Loads that timed out but whose decoder has not returned. At this many
    /// on one lane, new loads on it fail at once instead of piling up threads.
    static let maximumAbandonedLoads = 2

    private static var facts: [TranscriptImage.Key: Facts] = [:]
    private static var factsOrder: [TranscriptImage.Key] = []
    private static var timedOutAt: [TranscriptImage.Key: TimeInterval] = [:]
    private static let factsLimit = 512

    static func knownFacts(_ key: TranscriptImage.Key) -> Facts? {
        lock.lock(); defer { lock.unlock() }
        guard let known = facts[key] else { return nil }
        if known.failure == .timedOut,
           ProcessInfo.processInfo.systemUptime - (timedOutAt[key] ?? 0) > retryTimedOutAfter {
            facts.removeValue(forKey: key)
            timedOutAt.removeValue(forKey: key)
            factsOrder.removeAll { $0 == key }
            return nil
        }
        return known
    }

    private static func remember(_ value: Facts, for key: TranscriptImage.Key) {
        lock.lock(); defer { lock.unlock() }
        if facts[key] == nil { factsOrder.append(key) }
        facts[key] = value
        timedOutAt[key] = value.failure == .timedOut ? ProcessInfo.processInfo.systemUptime : nil
        if factsOrder.count > factsLimit {
            let old = factsOrder.removeFirst()
            facts.removeValue(forKey: old)
            timedOutAt.removeValue(forKey: old)
        }
    }

    private static let boxes = BoundedLRU<TranscriptImage.Key, NSSize>(limit: 4096)

    /// The box first reserved for a file is the box it keeps, so a later
    /// build never moves the text below it. An image's first box already has
    /// its shape (header pixel size); a video whose frame size was unknown
    /// keeps the 16:9 box and its poster is drawn inside it. (Before, the box
    /// changed from 16:9 to the picture's shape on the first rebuild after
    /// the load: one layout shift per picture.)
    private static func reservedBox(for key: TranscriptImage.Key, size: NSSize?) -> NSSize {
        lock.lock()
        defer { lock.unlock() }
        if let kept = boxes[key] { return kept }
        let made = box(for: size)
        boxes[key] = made
        return made
    }

    /// The box a SwiftUI row holds for a picture: its shape once loaded, the
    /// reserved box while it loads, nothing when it could not load.
    static func rowBox(loading: Bool, picture: NSImage?) -> NSSize? {
        if let picture { return box(for: picture.size) }
        return loading ? box(for: nil) : nil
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
        /// The one line the box shows: Loading while it waits, the reason when
        /// it failed.
        private(set) var statusText: String?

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
            if let failure = facts?.failure { overlay = .unavailable(failure.label); statusText = failure.label }
            else if kind == .video { overlay = .play(duration: facts?.duration.map(TranscriptMedia.clock)); statusText = nil }
            else if picture == nil { overlay = .unavailable(TranscriptMedia.loadingLabel); statusText = TranscriptMedia.loadingLabel }
            else { overlay = .none; statusText = nil }
            image = TranscriptImage.framed(picture, box: box, frame: look, overlay: overlay)
            settled = picture != nil || facts?.failed == true
        }
    }

    /// The reserved box for a reference whose file has not been checked yet
    /// (the document build touches no file). It carries no file, so nothing
    /// opens from it; the next build, triggered by the epoch, replaces it with
    /// the picture, or with the text form when the file is refused.
    final class PendingAttachment: NSTextAttachment {
        let kind: Kind
        init(kind: Kind, look: TranscriptImage.Frame) {
            self.kind = kind
            super.init(data: nil, ofType: nil)
            image = TranscriptImage.framed(nil, box: TranscriptMedia.reservedBox, frame: look,
                                           overlay: kind == .image ? .unavailable(TranscriptMedia.loadingLabel) : .none)
            bounds = NSRect(origin: .zero, size: TranscriptMedia.reservedBox)
        }
        required init?(coder: NSCoder) { nil }
    }

    private static func pendingBlock(_ kind: Kind, label: String, style: TranscriptDoc.Style) -> NSAttributedString {
        let look = TranscriptImage.Frame(style: style)
        let caption = NSAttributedString(string: String(label.prefix(160)), attributes: [
            .font: look.captionFont, .foregroundColor: look.captionColor,
        ])
        return TranscriptImage.block(PendingAttachment(kind: kind, look: look), caption: caption, frame: look)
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
        let mediaRoot: String?
        init(_ attachment: Attachment, mediaRoot: String?) {
            self.attachment = attachment
            self.mediaRoot = mediaRoot
            done = nil
        }
        init(done: @escaping (NSImage?) -> Void) { self.done = done; mediaRoot = nil }
    }
    private static var waiting: [TranscriptImage.Key: [Waiter]] = [:]
    /// One serial lane per kind: a hung video must not hold back the images,
    /// nor the reverse (they shared one chain until 2026-11-13).
    private static var lanes: [Kind: Task<Void, Never>] = [:]
    private static var abandoned: [Kind: Int] = [:]
    /// Test seam: loads requested while true are queued, not started.
    nonisolated(unsafe) static var holdsLoadsForTesting = false {
        didSet { if !holdsLoadsForTesting { releaseHeldLoads() } }
    }
    private static var held: [LocalFile] = []
    /// Test instrument: every load ever started (never reset by production code).
    nonisolated(unsafe) static var loadsStarted = 0

    private static func request(_ file: LocalFile, for attachment: Attachment, mediaRoot: String?) {
        request(file, waiter: Waiter(attachment, mediaRoot: mediaRoot))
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

    /// What a decoder produced. The image is not mutated after this.
    struct Loaded: @unchecked Sendable {
        let picture: NSImage
        var duration: Double? = nil
    }

    enum Outcome: @unchecked Sendable {
        case loaded(Loaded)
        case failed(Failure)
    }

    /// The decoders. Replaceable in tests (a loader that never finishes, a
    /// counting decoder); production code only ever uses `live`.
    struct Loader: @unchecked Sendable {
        var image: (URL) async -> Outcome
        var video: (URL) async -> Outcome
        /// Pixel size from the file's header. No decode.
        var imagePixels: (URL) -> NSSize?

        static let live = Loader(
            image: { url in
                await TranscriptMedia.offPool {
                    TranscriptImage.decode(url).map { Outcome.loaded(Loaded(picture: $0)) } ?? Outcome.failed(.undecodable)
                }
            },
            video: { await TranscriptMedia.poster(for: $0) },
            imagePixels: { TranscriptImage.declaredPixelSize(of: $0) })
    }
    nonisolated(unsafe) static var loader = Loader.live

    /// Synchronous work on a thread of its own: not the Swift concurrency
    /// pool (a read that hangs on a stalled volume must not take a pool
    /// thread) and not a global dispatch queue either.
    ///
    /// Why not `DispatchQueue.global`: measured 2026-11-24 on a 16-core Mac.
    /// With 16 Swift tasks parked in a blocking read(2) (the app holds one per
    /// live chat, CommandemChat.start's readTask), a block submitted to the
    /// global utility or default queue was not run in 12 s, while a private
    /// serial queue and a detached thread ran it in 5 to 10 ms. Every load
    /// then lost to its own time limit, and each picture said "Preview timed
    /// out" for a file that was present and decoded in 8 ms.
    static func offPool<T>(_ work: @escaping () -> T) async -> T {
        await withCheckedContinuation { done in
            let thread = Thread { done.resume(returning: work()) }
            thread.name = "commandem.transcript-media.load"
            thread.qualityOfService = .utility
            thread.start()
        }
    }

    /// The time limit fires here: a private serial queue, for the same reason.
    private static let timerQueue = DispatchQueue(label: "commandem.transcript-media.timer", qos: .utility)

    // Read-only nil-by-default instrumentation for timeout publication tests.
    // The callback is synchronous at the exact transition, never a sleep-based
    // estimate of whether another task probably updated the counter.
    enum BoundedLoadEventForTesting: Sendable { case willResume, workerAccounted, timeoutFinished }
    nonisolated(unsafe) static var boundedLoadEventForTesting: (@Sendable (URL, BoundedLoadEventForTesting) -> Void)?
    static func abandonedLoadCountForTesting(_ kind: Kind) -> Int {
        lock.lock(); defer { lock.unlock() }
        return abandoned[kind] ?? 0 // observation must not create a dictionary entry
    }

    /// First of two finishers wins; the other learns that it lost.
    private final class Race: @unchecked Sendable {
        private let lock = NSLock()
        private var done: CheckedContinuation<Outcome, Never>?
        private let willResume: () -> Void
        init(_ done: CheckedContinuation<Outcome, Never>, willResume: @escaping () -> Void) {
            self.done = done; self.willResume = willResume
        }
        func finish(_ outcome: Outcome, beforePublish: () -> Void = {}) -> Bool {
            lock.lock()
            guard let waiting = done else { lock.unlock(); return false }
            // Account a timeout while this race is still exclusively ours.
            // Neither a losing worker nor the resumed caller can observe a
            // timeout win until its abandoned reservation has been published.
            beforePublish()
            done = nil
            lock.unlock()
            willResume()
            waiting.resume(returning: outcome)
            return true
        }
    }

    /// One file within the limits. Always returns: over a byte or pixel cap
    /// nothing is decoded, and a load that outlives `loadTimeLimit` is
    /// cancelled and left behind.
    static func boundedLoad(_ file: LocalFile) async -> Outcome {
        let kind = file.kind, url = file.url
        guard file.size <= (kind == .image ? maximumImageBytes : maximumVideoBytes) else { return .failed(.tooLarge) }
        lock.lock()
        let stuck = abandoned[kind, default: 0]
        let loader = self.loader
        let limit = loadTimeLimit
        let observe = boundedLoadEventForTesting
        lock.unlock()
        if stuck >= maximumAbandonedLoads { return .failed(.timedOut) }
        let work = Task.detached(priority: .utility) { () -> Outcome in
            // A kept preview answers first: it does not need the transient file.
            if kind == .image, let id = file.previewID,
               let kept = await offPool({ TranscriptPreviewStore.thumbnail(id: id) }) {
                return .loaded(Loaded(picture: kept))
            }
            // Treat the reference's byte count as display/cache identity only.
            // Re-stat the real file inside the timed worker before header/decode:
            // tool references can have a stale or untrusted sizeBytes value.
            let stat = await offPool { () -> Result<Int, Failure> in
                fileSystemProbe?(url.path)
                do {
                    let values = try url.resourceValues(forKeys: [.fileSizeKey, .isRegularFileKey])
                    guard values.isRegularFile == true, let size = values.fileSize else {
                        return .failure(.undecodable)
                    }
                    return .success(size)
                } catch let error as NSError {
                    let missing = error.domain == NSCocoaErrorDomain
                        && [NSFileNoSuchFileError, NSFileReadNoSuchFileError].contains(error.code)
                    return .failure(missing && kind == .image ? .missing : .undecodable)
                }
            }
            let actualBytes: Int
            switch stat {
            case .success(let size): actualBytes = size
            case .failure(let failure): return .failed(failure)
            }
            guard actualBytes <= (kind == .image ? maximumImageBytes : maximumVideoBytes) else {
                return .failed(.tooLarge)
            }
            switch kind {
            case .image:
                // Fail closed: a file that declares no size (header only, or
                // truncated) is not decoded, and an oversized one is refused.
                guard let pixels = await offPool({ loader.imagePixels(url) }) else { return .failed(.undecodable) }
                if pixels.width * pixels.height > CGFloat(maximumPixels) { return .failed(.tooLarge) }
                if Task.isCancelled { return .failed(.timedOut) }
                let outcome = await loader.image(url)
                // Keep what was just decoded, so the next launch, or a later
                // build after the transient file is cleaned, has it.
                if case .loaded(let loaded) = outcome, let id = file.previewID {
                    TranscriptPreviewStore.queue.async {
                        TranscriptPreviewStore.keep(loaded.picture, source: url, id: id)
                    }
                }
                return outcome
            case .video:
                return await loader.video(url)
            }
        }
        return await withCheckedContinuation { (done: CheckedContinuation<Outcome, Never>) in
            let race = Race(done, willResume: { observe?(url, .willResume) })
            Task.detached(priority: .utility) {
                let outcome = await work.value
                if !race.finish(outcome) {
                    lock.lock(); abandoned[kind, default: 1] -= 1; lock.unlock()
                    observe?(url, .workerAccounted)
                }
            }
            timerQueue.asyncAfter(deadline: .now() + max(0.01, limit)) {
                if race.finish(.failed(.timedOut), beforePublish: {
                    lock.lock(); abandoned[kind, default: 0] += 1; lock.unlock()
                }) {
                    work.cancel()
                    observe?(url, .timeoutFinished)
                }
            }
        }
    }

    /// Record what one load produced. Returns the picture and the facts.
    private static func settle(_ file: LocalFile, _ outcome: Outcome) -> (picture: NSImage?, facts: Facts) {
        var known = Facts()
        var picture: NSImage?
        switch outcome {
        case .loaded(let loaded):
            picture = loaded.picture
            known.size = loaded.picture.size
            known.duration = loaded.duration
            TranscriptImage.store(loaded.picture, for: file.key)
        case .failed(let failure):
            known.failure = failure
        }
        remember(known, for: file.key)
        return (picture, known)
    }

    /// One load at a time per lane, off the main thread: a transcript full of
    /// videos must not start a decoder per poster at once.
    private static func start(_ file: LocalFile, attempt: Int = 0) {
        lock.lock()
        loadsStarted += 1
        let previous = lanes[file.kind]
        let backoff = retryBackoff
        lanes[file.kind] = Task.detached(priority: .utility) {
            await previous?.value
            let outcome = await boundedLoad(file)
            // A timeout is not final while tries remain: the waiters keep their
            // Loading box and the file is asked again after the delay, outside
            // the lane so nothing else waits for it. (A file the stall guard
            // refused was never tried at all.)
            if case .failed(.timedOut) = outcome, attempt < backoff.count {
                let delay = backoff[attempt]
                DispatchQueue.main.asyncAfter(deadline: .now() + delay) { start(file, attempt: attempt + 1) }
                return
            }
            let result = settle(file, outcome)
            await MainActor.run {
                lock.lock()
                let waiters = waiting.removeValue(forKey: file.key) ?? []
                lock.unlock()
                // A picture that will not come gives its box back: the rows
                // that reserved one are rebuilt, and a tool image then shows
                // its one-line row instead of an empty card.
                if result.facts.failure == .missing || (file.isToolImage && result.facts.failed) {
                    for root in Set(waiters.compactMap(\.mediaRoot)) { bumpEpoch(root: root) }
                }
                for waiter in waiters {
                    if let done = waiter.done { done(result.picture); continue }
                    guard let attachment = waiter.attachment else { continue }
                    attachment.install(result.picture, facts: result.facts)
                    NotificationCenter.default.post(name: didInstall, object: attachment)
                }
                NotificationCenter.default.post(name: didFinishLoad, object: file.url.path as NSString)
            }
        }
        lock.unlock()
    }

    /// One frame of a video, about a second in, or the first frame the decoder
    /// can give. AVFoundation only: no playback, no audio, no new dependency.
    /// Cancelling the task cancels the asset load and the frame generation.
    static func poster(for url: URL) async -> Outcome {
        let asset = AVURLAsset(url: url)
        let generator = AVAssetImageGenerator(asset: asset)
        generator.appliesPreferredTrackTransform = true
        generator.maximumSize = CGSize(width: TranscriptImage.maxPixelSize, height: TranscriptImage.maxPixelSize)
        return await withTaskCancellationHandler {
            var seconds: Double?
            if let duration = try? await asset.load(.duration) {
                let s = CMTimeGetSeconds(duration)
                if s.isFinite, s > 0 { seconds = s }
            }
            // The frame is decoded at its native size before it is scaled.
            if let track = try? await asset.loadTracks(withMediaType: .video).first,
               let natural = try? await track.load(.naturalSize),
               abs(natural.width * natural.height) > CGFloat(maximumPixels) { return .failed(.tooLarge) }
            let first = CMTime(seconds: min(1, (seconds ?? 2) / 2), preferredTimescale: 600)
            for time in [first, .zero] {
                if Task.isCancelled { return .failed(.timedOut) }
                if let frame = try? await generator.image(at: time) {
                    let cg = frame.image
                    return .loaded(Loaded(picture: NSImage(cgImage: cg, size: NSSize(width: cg.width, height: cg.height)),
                                          duration: seconds))
                }
            }
            return .failed(.undecodable)
        } onCancel: {
            generator.cancelAllCGImageGeneration()
            asset.cancelLoading()
        }
    }

    /// Harness and test helper: load one file now and wait for it, so a
    /// snapshot shows the picture rather than its placeholder. Blocks; never
    /// called by the app.
    static func loadNowForHarness(_ path: String, root: String) {
        guard case .local(let file) = resolveUncached(path, root: root) else { return }
        loadNowForHarness(file)
    }

    private static func loadNowForHarness(_ file: LocalFile) {
        let done = DispatchSemaphore(value: 0)
        Task.detached(priority: .userInitiated) {
            _ = settle(file, await boundedLoad(file))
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

    /// Explicit tool references may live outside the project. Preserve their
    /// legacy cache key, but share the bounded image lane with Markdown images.
    static func toolRowPicture(_ reference: ChatImageReference) async -> NSImage? {
        let file = toolFile(reference)
        if let hit = TranscriptImage.cached(file.key) { return hit }
        if knownFacts(file.key)?.failed == true { return nil }
        return await withCheckedContinuation { waiting in
            request(file, waiter: Waiter(done: { waiting.resume(returning: $0) }))
        }
    }

    /// A tool result image as a file to load. Its kept preview is looked up
    /// by the reference id, and only when that id is also the transient
    /// file's own name (as the Go proxy writes it: a content hash), so an id
    /// can never select another picture's preview.
    static func toolFile(_ reference: ChatImageReference) -> LocalFile {
        var file = LocalFile(url: reference.localURL, size: reference.sizeBytes, mtime: 0, kind: .image)
        file.isToolImage = true
        if TranscriptPreviewStore.validID(reference.id),
           reference.localURL.deletingPathExtension().lastPathComponent == reference.id {
            file.previewID = reference.id
        }
        return file
    }

    /// Called when a tool result arrives, never from a render: keep a bounded
    /// thumbnail of each image, and the image itself when it is small, while
    /// the transient file is certainly there. Returns at once; the work runs
    /// on the preview store's own queue. The decoded thumbnail also goes into
    /// the memory cache, so the first build that shows it needs no load.
    static func captureToolImages(_ references: [ChatImageReference]) {
        guard !references.isEmpty, TranscriptPreviewStore.directory != nil else { return }
        TranscriptPreviewStore.queue.async {
            for reference in references.prefix(imagesPerMessage) {
                let file = toolFile(reference)
                guard let id = file.previewID, !TranscriptPreviewStore.hasThumbnail(id: id) else { continue }
                fileSystemProbe?(file.url.path)
                guard let st = regularFileStat(file.url.path), Int(st.st_size) <= maximumImageBytes,
                      let pixels = TranscriptImage.declaredPixelSize(of: file.url),
                      pixels.width * pixels.height <= CGFloat(maximumPixels),
                      let picture = TranscriptImage.decode(file.url) else { continue }
                TranscriptPreviewStore.keep(picture, source: file.url, id: id)
                if TranscriptImage.cached(file.key) == nil { TranscriptImage.store(picture, for: file.key) }
            }
        }
    }

    static func resetForTesting() {
        lock.lock()
        resolved.removeAll(); refreshing.removeAll(); facts.removeAll(); factsOrder.removeAll(); timedOutAt.removeAll()
        abandoned.removeAll(); headerSizes.removeAll(); boxes.removeAll()
        retryBackoff = []
        holdMemo.removeAll(); holdMemoOrder.removeAll(); rootEpochs.removeAll()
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
            if (value as? Attachment)?.kind == kind || (value as? PendingAttachment)?.kind == kind { n += 1 }
        }
        return n
    }

    /// "This message holds a real media reference", used to keep such a
    /// message out of the text-fragment cache (which must not retain
    /// attachments, and whose key cannot see a file appear or change).
    ///
    /// Exact on purpose. The first version matched any `![` and any link plus
    /// the letters `.mov`, so a message with a link and `.move(` was never
    /// cached and was rebuilt on every document build. Now: a Markdown image
    /// block whose source can be a local file, or a link alone on its line
    /// whose target has a video extension.
    static func mayHoldMedia(_ text: String, style: TranscriptDoc.Style) -> Bool {
        mayHoldMedia(text, root: style.mediaRoot)
    }

    /// Does the epoch matter to this set of messages? Only a chat that holds a
    /// media reference depends on it; the epoch is global, so without this a
    /// picture answered in one chat would rebuild every other chat.
    static func epochMatters(_ messages: [CommandemChat.ChatMessage], root: String?) -> Bool {
        guard let root, !root.isEmpty else { return false }
        return messages.contains { !$0.toolImages.isEmpty || mayHoldMedia($0.text, root: root) }
    }

    /// Full (past the cheap screen) evaluations. Test instrument.
    nonisolated(unsafe) static var mayHoldEvaluations = 0

    /// Which segments of one SwiftUI Markdown document are pictures past the
    /// per-document cap. They keep their label and never decode, so one long
    /// message cannot hold an unbounded number of thumbnails.
    static func imageOverCap(in segments: [MarkdownText.Segment]) -> Set<Int> {
        var shown = 0
        var over = Set<Int>()
        for (index, segment) in segments.enumerated() {
            guard case .image = segment else { continue }
            if shown < imagesPerMessage { shown += 1 } else { over.insert(index) }
        }
        return over
    }

    /// The memo for `mayHoldMedia`: a message's answer for one root, computed
    /// once. Keys are text plus root; bounded, the oldest tenth dropped.
    nonisolated(unsafe) private static var holdMemo: [String: Bool] = [:]
    nonisolated(unsafe) private static var holdMemoOrder: [String] = []
    static let holdMemoLimit = 2048

    static func mayHoldMedia(_ text: String, root: String?) -> Bool {
        guard let root else { return false }
        // Cheap screen first: most messages have neither marker.
        guard text.contains("![") || mayHoldVideoLink(text) else { return false }
        let memoKey = root + "\u{1}" + text
        lock.lock()
        if let hit = holdMemo[memoKey] { lock.unlock(); return hit }
        mayHoldEvaluations += 1
        lock.unlock()
        let answer = scanForMedia(text, root: root)
        lock.lock()
        if holdMemo.count >= holdMemoLimit {
            let drop = holdMemoOrder.prefix(holdMemoLimit / 10)
            for key in drop { holdMemo.removeValue(forKey: key) }
            holdMemoOrder.removeFirst(drop.count)
        }
        if holdMemo.updateValue(answer, forKey: memoKey) == nil { holdMemoOrder.append(memoKey) }
        lock.unlock()
        return answer
    }

    private static func scanForMedia(_ text: String, root: String) -> Bool {
        for block in MarkdownText.cachedBlocks(text) {
            switch block {
            case .image(_, let src):
                if rowPresentation(alt: "", src: src, root: root) == .local { return true }
            case .prose(let prose):
                guard mayHoldVideoLink(prose) else { continue }
                for line in prose.components(separatedBy: "\n") {
                    if let link = soloLink(line), isVideoTarget(link.target) { return true }
                }
            default:
                continue
            }
        }
        return false
    }

    /// A substring screen only; `isVideoTarget` decides.
    private static func mayHoldVideoLink(_ text: String) -> Bool {
        guard text.contains("](") else { return false }
        return videoExtensions.contains { text.range(of: "." + $0, options: .caseInsensitive) != nil }
    }

    /// The link target's own extension is a video's (`a.mov`, `a.MP4?t=3`),
    /// not merely text that contains one (`notes.movie`, `x.move(to:)`).
    static func isVideoTarget(_ target: String) -> Bool {
        var path = target
        if let cut = path.firstIndex(where: { $0 == "?" || $0 == "#" }) { path = String(path[..<cut]) }
        return videoExtensions.contains((path as NSString).pathExtension.lowercased())
    }

    /// The snapshot harness renders one frame and exits, so there a missing
    /// picture is loaded inline (it blocks; the app and the tests never do
    /// this). A path listed here is left as its placeholder instead.
    nonisolated(unsafe) static var harnessLeavesPending: Set<String> = []

    private static func picture(_ file: LocalFile, caption: NSAttributedString,
                                look: TranscriptImage.Frame, size: NSSize? = nil, mediaRoot: String? = nil) -> NSAttributedString {
        var known = knownFacts(file.key)
        var cached = TranscriptImage.cached(file.key)
        if cached == nil, known?.failed != true, isSnapshotting, !harnessLeavesPending.contains(file.url.path) {
            loadNowForHarness(file)
            known = knownFacts(file.key)
            cached = TranscriptImage.cached(file.key)
        }
        let attachment = Attachment(file: file, look: look,
                                    box: reservedBox(for: file.key, size: size ?? file.pixels ?? known?.size ?? cached?.size))
        attachment.install(cached, facts: known)
        if cached == nil, known?.failed != true, !isSnapshotting { request(file, for: attachment, mediaRoot: mediaRoot) }
        return TranscriptImage.block(attachment, caption: caption, frame: look)
    }

    /// One tool result image for the document. The build does not decode
    /// it: the box comes from the header's pixel size, read once and then
    /// remembered, and the picture arrives on the image lane like any other.
    ///
    /// `name` is the file the agent read. A picture with no preview (gone,
    /// did not answer, refused) is one caption-sized line, never a box.
    static func toolPicture(_ reference: ChatImageReference, look: TranscriptImage.Frame,
                            mediaRoot: String? = nil, name: String? = nil) -> NSAttributedString {
        let file = toolFile(reference)
        var known = knownFacts(file.key)
        // The one-frame snapshot harness has no second build: decide now.
        if known == nil, isSnapshotting, TranscriptImage.cached(file.key) == nil,
           !harnessLeavesPending.contains(file.url.path) {
            loadNowForHarness(file)
            known = knownFacts(file.key)
        }
        if let failure = known?.failure {
            let gap = NSMutableParagraphStyle()
            gap.paragraphSpacingBefore = TranscriptImage.paragraphGap
            gap.paragraphSpacing = TranscriptImage.paragraphGap
            gap.lineBreakMode = .byTruncatingMiddle
            return NSAttributedString(string: toolImageUnavailableLine(reference, name: name, failure: failure) + "\n",
                                      attributes: [.font: look.captionFont, .foregroundColor: look.captionColor,
                                                   .paragraphStyle: gap])
        }
        // No header read here: an unknown size keeps the reserved box, and the
        // bounded background load decides.
        let size = known?.size ?? TranscriptImage.cached(file.key)?.size
        return picture(file, caption: TranscriptImage.caption(name: toolImageCaptionName(reference, name: name),
                                                              bytes: reference.sizeBytes, frame: look),
                       look: look, size: size, mediaRoot: mediaRoot)
    }

    /// The name shown for a tool result image: the file the agent read (the
    /// tool row's `filePath`) when that is a picture. Never the hashed name of
    /// the transient copy, which means nothing to the owner.
    static func toolImageName(readPath: String) -> String? {
        let name = (readPath as NSString).lastPathComponent
        guard !name.isEmpty, imageExtensions.contains((name as NSString).pathExtension.lowercased()) else { return nil }
        return String(name.components(separatedBy: .newlines).joined(separator: " ").prefix(80))
    }

    /// A picture no file was read for (a screenshot tool) is named by its kind.
    static func toolImageCaptionName(_ reference: ChatImageReference, name: String?) -> String {
        if let name { return name }
        let kind = reference.mediaType.replacingOccurrences(of: "image/", with: "").uppercased()
        return kind.isEmpty ? "Image" : kind + " image"
    }

    /// The one line shown in place of a picture that has no preview.
    static func toolImageUnavailableLine(_ reference: ChatImageReference, name: String?, failure: Failure?) -> String {
        let lead: String
        switch failure {
        case .missing: lead = "Image no longer available"
        case .tooLarge: lead = "Image too large to preview"
        default: lead = "Image preview unavailable"
        }
        let size = humanSize(reference.sizeBytes)
        return name.map { "\(lead): \($0) (\(size))" } ?? "\(lead) (\(size))"
    }

    /// That line for a picture a load already gave up on, else nil. Reads
    /// what is remembered; touches no file.
    static func unavailableToolImageLine(_ reference: ChatImageReference, name: String? = nil) -> String? {
        guard let failure = knownFacts(toolFile(reference).key)?.failure else { return nil }
        return toolImageUnavailableLine(reference, name: name, failure: failure)
    }

    private static let headerSizes = BoundedLRU<TranscriptImage.Key, NSSize>(limit: 2048)

    /// The picture's pixel size from its header, read at most once per file.
    private static func headerSize(_ file: LocalFile) -> NSSize? {
        fileSystemProbe?(file.url.path)
        lock.lock()
        if let hit = headerSizes[file.key] { lock.unlock(); return hit }
        let read = loader.imagePixels
        lock.unlock()
        guard let size = timeLimitedHeaderRead(read, file.url) else { return nil }
        lock.lock()
        headerSizes[file.key] = size
        lock.unlock()
        return size
    }

    /// The header read on its own thread, waited on for at most
    /// `headerReadTimeLimit`. A read that hangs (a stalled volume) is
    /// abandoned: the worker returns at once and the file keeps the reserved
    /// default box. Nothing is cached for it.
    private static func timeLimitedHeaderRead(_ read: @escaping (URL) -> NSSize?, _ url: URL) -> NSSize? {
        final class Box: @unchecked Sendable { var value: NSSize? }
        let box = Box()
        let done = DispatchSemaphore(value: 0)
        Thread.detachNewThread {
            box.value = read(url)
            done.signal()
        }
        guard done.wait(timeout: .now() + headerReadTimeLimit) == .success else { return nil }
        return box.value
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
        // A limit, not a broken file: say why there is no picture.
        if let failure = facts?.failure, failure != .undecodable { tail += " · " + failure.label }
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
        switch resolveForBuild(src, root: style.mediaRoot) {
        case .none:
            return false
        case .pending:
            let video = isVideoTarget(src)
            let kind: Kind = video ? .video : .image
            guard count(kind, in: out) < (video ? postersPerMessage : imagesPerMessage) else { return false }
            out.append(pendingBlock(kind, label: alt.isEmpty ? (src as NSString).lastPathComponent : alt, style: style))
            return true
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
                let known = knownFacts(file.key)
                let look = TranscriptImage.Frame(style: style)
                if let failure = known?.failure, failure != .undecodable {
                    // Over a limit: a labelled file link, not a silent `[image: alt]`.
                    let line = fileLine(file, facts: known, look: look, font: style.body)
                    line.append(NSAttributedString(string: "\n"))
                    line.addAttribute(.paragraphStyle, value: TranscriptDoc.para(spacing: 7),
                                      range: NSRange(location: 0, length: line.length))
                    out.append(line)
                    return true
                }
                guard count(.image, in: out) < imagesPerMessage, known?.failed != true else { return false }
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
        enum Part { case text(String), video(LocalFile), waiting(String) }
        var parts: [Part] = []
        var pending: [String] = []
        var found = false
        for line in s.components(separatedBy: "\n") {
            if let link = soloLink(line), isVideoTarget(link.target) {
                switch resolveForBuild(link.target, root: style.mediaRoot) {
                case .local(let file) where file.kind == .video:
                    if !pending.isEmpty { parts.append(.text(pending.joined(separator: "\n"))); pending = [] }
                    parts.append(.video(file))
                    found = true
                case .pending:
                    if !pending.isEmpty { parts.append(.text(pending.joined(separator: "\n"))); pending = [] }
                    parts.append(.waiting(link.label.isEmpty ? (link.target as NSString).lastPathComponent : link.label))
                    found = true
                default:
                    pending.append(line)
                }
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
            case .waiting(let label):
                if count(.video, in: out) < postersPerMessage {
                    out.append(pendingBlock(.video, label: label, style: style))
                }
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

    /// The file behind the inline picture or poster under `point` (view
    /// coordinates), for the context menu. The picture itself carries no
    /// `.link` (only its caption does), so a right-click on it would offer
    /// nothing; this finds the attachment with the same glyph geometry
    /// LinkOpen.linkURL uses. Reads layout only, never a file.
    @MainActor
    static func attachmentURL(at point: NSPoint, in tv: NSTextView) -> URL? {
        guard let lm = tv.layoutManager, let tc = tv.textContainer, let storage = tv.textStorage,
              storage.length > 0, lm.numberOfGlyphs > 0 else { return nil }
        let origin = tv.textContainerOrigin
        let p = NSPoint(x: point.x - origin.x, y: point.y - origin.y)
        var fraction: CGFloat = 0
        let glyph = lm.glyphIndex(for: p, in: tc, fractionOfDistanceThroughGlyph: &fraction)
        guard glyph < lm.numberOfGlyphs,
              lm.boundingRect(forGlyphRange: NSRange(location: glyph, length: 1), in: tc).contains(p) else { return nil }
        let index = lm.characterIndexForGlyph(at: glyph)
        guard index < storage.length else { return nil }
        return (storage.attribute(.attachment, at: index, effectiveRange: nil) as? TranscriptImage.Attachment)?.url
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
