import AppKit
import Darwin

// Input-state instrument (Mission 1150). Trigger: 2026-11-19 build 147f724db,
// sidebar clicks, every menu and Cmd+Q went dead while the composer still
// typed; the freeze watchdog saw no hang and main sat idle in
// nextEventMatchingMask. Cause unknown, so this ships evidence capture only:
// an on-demand state record (commandem://diagnostics/input-state) and a
// passive INPUT-DEAD-SUSPECT line. Nothing here blocks, and nothing writes a
// preference.

/// Everything the record reports, as plain values so the builder is pure.
struct InputStateSnapshot: Equatable {
    var keyWindow: String
    var mainWindow: String
    var appActive: Bool
    var modalWindow: String
    var modalSessionRunning: Bool
    var currentEventType: String
    var currentEventTimestamp: Double
    var menuTracking: Bool
    var menuTrackingSince: Double
    var dragInferred: Bool
    var pressedMouseButtons: Int
    var windowUnderMouse: String
    var windowUnderMouseIgnoresMouse: Bool
    var firstResponder: String
    var hostConstraintsSwallowed: Int
    var hostConstraintsPassed: Int
    var attachedSheet: String = "none"
    var lastMenuBegin: Double = 0
    var lastMenuEnd: Double = 0
    var lastRightMouseDown: Double = 0
    /// The first responder's frame in window coordinates, and its view
    /// ancestry (nearest first), so a private proxy class still says where
    /// it sits and what owns it. Empty when it is not a view.
    var firstResponderFrame: String = ""
    var firstResponderAncestry: String = ""
    /// System keyboard navigation (Full Keyboard Access), which decides
    /// whether ordinary controls can take focus at all.
    var fullKeyboardAccess: Bool = false
    /// The first responder's accessibility role, label and identifier, which
    /// name the SwiftUI element behind a private proxy view.
    var firstResponderAX: String = ""
}

enum InputStateRecord {
    static let marker = "INPUT-STATE"

    /// One self-describing line: every field is `key=value`, so a reader
    /// needs no schema.
    static func line(_ s: InputStateSnapshot, reason: String, at date: Date,
                     capture: String) -> String {
        let f = ISO8601DateFormatter().string(from: date)
        let fields: [(String, String)] = [
            ("reason", reason),
            ("keyWindow", s.keyWindow),
            ("mainWindow", s.mainWindow),
            ("appActive", "\(s.appActive)"),
            ("modalWindow", s.modalWindow),
            ("attachedSheet", s.attachedSheet),
            ("modalSessionRunning", "\(s.modalSessionRunning)"),
            ("currentEventType", s.currentEventType),
            ("currentEventTimestamp", String(format: "%.3f", s.currentEventTimestamp)),
            ("menuTracking", "\(s.menuTracking)"),
            ("menuTrackingSince", String(format: "%.3f", s.menuTrackingSince)),
            ("dragInferred", "\(s.dragInferred)"),
            ("pressedMouseButtons", "\(s.pressedMouseButtons)"),
            ("windowUnderMouse", s.windowUnderMouse),
            ("windowUnderMouseIgnoresMouseEvents", "\(s.windowUnderMouseIgnoresMouse)"),
            ("firstResponder", s.firstResponder),
            ("firstResponderFrame", s.firstResponderFrame.isEmpty ? "none" : s.firstResponderFrame),
            ("firstResponderAncestry", s.firstResponderAncestry.isEmpty ? "none" : s.firstResponderAncestry),
            ("fullKeyboardAccess", "\(s.fullKeyboardAccess)"),
            ("firstResponderAX", s.firstResponderAX.isEmpty ? "none" : s.firstResponderAX),
            ("hostconstraints", "swallowed:\(s.hostConstraintsSwallowed) passed:\(s.hostConstraintsPassed)"),
            ("menuBegin", String(format: "%.3f", s.lastMenuBegin)),
            ("menuEnd", String(format: "%.3f", s.lastMenuEnd)),
            ("rightMouseDown", String(format: "%.3f", s.lastRightMouseDown)),
            ("capture", capture),
        ]
        return "\(f) \(reason == "suspect" ? "INPUT-DEAD-SUSPECT" : marker) "
            + fields.map { "\($0.0)=\($0.1.components(separatedBy: .newlines).joined(separator: " "))" }.joined(separator: " ")
    }
}

/// Pure trigger logic: `threshold` mouse-downs inside `window` seconds with no
/// activity (a menu opening, a responder change, a key-window change, a drag)
/// since the first of them. Rate-limited by `cooldown`.
struct InputDeadDetector {
    var threshold = 5
    var window: TimeInterval = 6
    var cooldown: TimeInterval = 120
    private(set) var pending: [TimeInterval] = []
    private(set) var lastFired: TimeInterval?

    /// Returns true when this mouse-down trips the detector and a log line
    /// should be written.
    mutating func mouseDown(at t: TimeInterval) -> Bool {
        pending.append(t)
        pending.removeAll { t - $0 > window }
        guard pending.count >= threshold else { return false }
        if let last = lastFired, t - last < cooldown { return false }
        
        lastFired = t
        pending.removeAll()
        return true
    }

    /// Anything that proves the UI reacted clears the evidence.
    mutating func activity() { pending.removeAll() }
}

/// Collect the probe deadlines on an owned thread. A backed-up global queue
/// cannot delay the timeout, the append, or the owner's failure receipt.
enum InputDiagnosticsIO {
    private final class Results: @unchecked Sendable {
        let lock = NSLock()
        var timings: [String: TimeInterval] = [:]
        var append: Result<URL, Error>?
    }

    private static let writerLock = NSLock()

    static func liveness(utility: DispatchQueue = .global(qos: .utility)) -> String {
        let group = DispatchGroup()
        let results = Results()
        let start = ProcessInfo.processInfo.systemUptime
        let limit: TimeInterval = 1
        let queues: [(String, DispatchQueue)] = [
            ("main", .main), ("userInitiated", .global(qos: .userInitiated)),
            ("utility", utility), ("background", .global(qos: .background)),
            ("execPerf", CommandemExec.perfWriter.queue),
        ]
        for (name, queue) in queues {
            group.enter()
            queue.async {
                let elapsed = ProcessInfo.processInfo.systemUptime - start
                results.lock.withLock { results.timings[name] = elapsed }
                group.leave()
            }
        }
        group.enter()
        Task.detached {
            let elapsed = ProcessInfo.processInfo.systemUptime - start
            results.lock.withLock { results.timings["task"] = elapsed }
            group.leave()
        }
        _ = group.wait(timeout: .now() + limit)
        let timings = results.lock.withLock {
            (queues.map { $0.0 } + ["task"]).map { name in
                guard let elapsed = results.timings[name], elapsed < limit else {
                    return "\(name):timed-out"
                }
                return "\(name):\(Int(elapsed * 1000))ms"
            }.joined(separator: ",")
        }
        return "queues=" + timings + " threads=" + threadCount() + " " + CommandemExec.captureActivity()
    }

    fileprivate static func record(_ line: String, in root: URL, utility: DispatchQueue) -> Result<URL, Error> {
        let line = line + " " + liveness(utility: utility) + "\n"
        let results = Results()
        let finished = DispatchSemaphore(value: 0)
        Thread.detachNewThread {
            let result = Result { try append(line, in: root) }
            results.lock.withLock { results.append = result }
            finished.signal()
        }
        guard finished.wait(timeout: .now() + 1) == .success,
              let result = results.lock.withLock({ results.append }) else {
            return .failure(CocoaError(.fileWriteUnknown, userInfo: [
                NSLocalizedDescriptionKey: "Timed out waiting for input-state.log after 1 second. The append may still finish.",
            ]))
        }
        return result
    }

    private static func threadCount() -> String {
        var threads: thread_act_array_t?
        var count: mach_msg_type_number_t = 0
        guard task_threads(mach_task_self_, &threads, &count) == KERN_SUCCESS,
              let threads else { return "unknown" }
        defer {
            for index in 0..<Int(count) { mach_port_deallocate(mach_task_self_, threads[index]) }
            vm_deallocate(mach_task_self_, vm_address_t(UInt(bitPattern: threads)),
                          vm_size_t(count) * vm_size_t(MemoryLayout<thread_t>.stride))
        }
        return String(count)
    }

    private static func append(_ line: String, in root: URL) throws -> URL {
        guard writerLock.try() else { throw POSIXError(.EBUSY) }
        defer { writerLock.unlock() }
        let dir = root.appendingPathComponent("diagnostics", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let log = dir.appendingPathComponent("input-state.log")
        let fd = open(log.path, O_WRONLY | O_CREAT | O_APPEND | O_CLOEXEC | O_NOFOLLOW | O_NONBLOCK, 0o600)
        guard fd >= 0 else { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        var info = stat()
        guard fstat(fd, &info) == 0 else { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
        guard info.st_mode & S_IFMT == S_IFREG else { throw POSIXError(.EINVAL) }
        try Data(line.utf8).withUnsafeBytes { bytes in
            while true {
                let written = write(fd, bytes.baseAddress, bytes.count)
                if written == bytes.count { return }
                if written < 0 && errno == EINTR { continue }
                throw POSIXError(written < 0 ? POSIXErrorCode(rawValue: errno) ?? .EIO : .EIO)
            }
        }
        try handle.close()
        return log
    }
}

@MainActor
final class InputDiagnostics {
    static let shared = InputDiagnostics()

    private var detector = InputDeadDetector()
    private var installed = false
    private var menuTracking = false
    private var menuTrackingSince = 0.0
    private var lastMenuEnd = 0.0
    private var lastRightMouseDown = 0.0
    private var downSince: TimeInterval?
    private var draggedSinceDown = false
    private var lastResponder: ObjectIdentifier?
    private var monitor: Any?
    private var tokens: [NSObjectProtocol] = []

    func install() {
        guard !installed else { return }
        installed = true
        let nc = NotificationCenter.default
        tokens.append(nc.addObserver(forName: NSMenu.didBeginTrackingNotification,
                                     object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.menuTracking = true
                self?.menuTrackingSince = ProcessInfo.processInfo.systemUptime
                self?.detector.activity()
            }
        })
        tokens.append(nc.addObserver(forName: NSMenu.didEndTrackingNotification,
                                     object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.menuTracking = false
                self?.lastMenuEnd = ProcessInfo.processInfo.systemUptime
            }
        })
        for name in [NSWindow.didBecomeKeyNotification, NSWindow.didEndSheetNotification] {
            tokens.append(nc.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.detector.activity() }
            })
        }
        // Passive: observes and returns the event untouched.
        monitor = NSEvent.addLocalMonitorForEvents(
            matching: [.leftMouseDown, .leftMouseUp, .leftMouseDragged, .rightMouseDown]) { [weak self] event in
            self?.observe(event)
            return event
        }
    }

    private func observe(_ event: NSEvent) {
        switch event.type {
        case .rightMouseDown:
            lastRightMouseDown = event.timestamp
        case .leftMouseDown:
            downSince = event.timestamp
            draggedSinceDown = false
            guard !menuTracking, event.window != nil else { return }
            let responder = event.window?.firstResponder.map(ObjectIdentifier.init)
            if let responder, let last = lastResponder, responder != last {
                detector.activity()
            }
            lastResponder = responder
            if detector.mouseDown(at: event.timestamp) {
                record(reason: "suspect", capture: true)
            }
        case .leftMouseDragged:
            if downSince != nil { draggedSinceDown = true; detector.activity() }
        case .leftMouseUp:
            downSince = nil
            draggedSinceDown = false
        default: break
        }
    }

    func snapshot() -> InputStateSnapshot {
        let app = NSApp
        let mouse = NSEvent.mouseLocation
        let under = NSApp?.windows.first { $0.isVisible && $0.frame.contains(mouse) }
        let current = app?.currentEvent
        func name(_ w: NSWindow?) -> String {
            guard let w else { return "none" }
            return "\(w.windowNumber):\(type(of: w))"
        }
        let hc = HostConstraintStats.snapshot()
        return InputStateSnapshot(
            keyWindow: name(app?.keyWindow), mainWindow: name(app?.mainWindow),
            appActive: app?.isActive ?? false,
            modalWindow: name(app?.modalWindow),
            modalSessionRunning: app?.modalWindow != nil,
            currentEventType: current.map { "\($0.type.rawValue)" } ?? "none",
            currentEventTimestamp: current?.timestamp ?? 0,
            menuTracking: menuTracking, menuTrackingSince: menuTrackingSince,
            dragInferred: downSince != nil && draggedSinceDown,
            pressedMouseButtons: Int(NSEvent.pressedMouseButtons),
            windowUnderMouse: name(under),
            windowUnderMouseIgnoresMouse: under?.ignoresMouseEvents ?? false,
            firstResponder: app?.keyWindow?.firstResponder.map { "\(type(of: $0))" } ?? "none",
            hostConstraintsSwallowed: Int(clamping: hc.swallowed), hostConstraintsPassed: Int(clamping: hc.passed),
            attachedSheet: name(app?.keyWindow?.attachedSheet ?? app?.mainWindow?.attachedSheet),
            lastMenuBegin: menuTrackingSince, lastMenuEnd: lastMenuEnd, lastRightMouseDown: lastRightMouseDown,
            firstResponderFrame: Self.responderFrame(app?.keyWindow?.firstResponder),
            firstResponderAncestry: Self.responderAncestry(app?.keyWindow?.firstResponder),
            fullKeyboardAccess: app?.isFullKeyboardAccessEnabled ?? false,
            firstResponderAX: Self.responderAX(app?.keyWindow?.firstResponder))
    }

    /// "x,y,w,h" of a responder view in its window (origin bottom-left).
    static func responderFrame(_ r: NSResponder?) -> String {
        guard let v = r as? NSView else { return "" }
        let f = v.convert(v.bounds, to: nil)
        return String(format: "%.0f,%.0f,%.0f,%.0f", f.minX, f.minY, f.width, f.height)
    }

    /// Accessibility role|label|identifier of the responder, then of the
    /// element its parent reports, joined by "|" (spaces become "_").
    static func responderAX(_ r: NSResponder?) -> String {
        guard let v = r as? NSView else { return "" }
        func clean(_ s: String?) -> String { (s ?? "").replacingOccurrences(of: " ", with: "_") }
        var parts = [clean(v.accessibilityRole()?.rawValue), clean(v.accessibilityLabel()),
                     clean(v.accessibilityIdentifier()), clean(v.accessibilityTitle())]
        if let parent = v.accessibilityParent() as? NSAccessibilityElementProtocol & NSObject {
            parts.append("parent=" + clean((parent as? NSView)?.accessibilityLabel() ?? String(describing: type(of: parent))))
        }
        if let next = v.nextValidKeyView {
            parts.append("next=" + String(describing: type(of: next)) + ":" + clean(next.accessibilityLabel()))
        }
        return parts.joined(separator: "|")
    }

    /// Up to eight superview classes, nearest first, joined by ">".
    static func responderAncestry(_ r: NSResponder?) -> String {
        var names: [String] = []
        var v = (r as? NSView)?.superview
        while let view = v, names.count < 8 {
            names.append(String(describing: type(of: view)))
            v = view.superview
        }
        return names.joined(separator: ">")
    }

    /// Append completion is the only success receipt for the manual route.
    func record(reason: String, capture: Bool,
                supportDirectory: URL = ThemeStore.supportDir,
                utility: DispatchQueue = .global(qos: .utility),
                completion: (@MainActor (Result<URL, Error>) -> Void)? = nil) {
        let state = snapshot()
        let date = Date()
        var captureNote = "skipped"
        if capture {
            do {
                let result = try WindowSelfCapture.captureLatest(supportDirectory: supportDirectory)
                captureNote = result.url.lastPathComponent
            } catch { captureNote = "failed(\(error.localizedDescription))" }
        }
        let line = InputStateRecord.line(state, reason: reason, at: date, capture: captureNote)
        Thread.detachNewThread {
            let result = InputDiagnosticsIO.record(line, in: supportDirectory, utility: utility)
            if let completion {
                DispatchQueue.main.async { completion(result) }
            } else if case .failure(let error) = result {
                NSLog("commandem: input-state.log: %@", error.localizedDescription)
            }
        }
    }
}
