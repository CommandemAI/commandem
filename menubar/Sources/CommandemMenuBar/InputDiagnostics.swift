import AppKit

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
            ("hostconstraints", "swallowed:\(s.hostConstraintsSwallowed) passed:\(s.hostConstraintsPassed)"),
            ("capture", capture),
        ]
        return "\(f) \(reason == "suspect" ? "INPUT-DEAD-SUSPECT" : marker) "
            + fields.map { "\($0.0)=\($0.1)" }.joined(separator: " ")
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

@MainActor
final class InputDiagnostics {
    static let shared = InputDiagnostics()

    private var detector = InputDeadDetector()
    private var installed = false
    private var menuTracking = false
    private var menuTrackingSince = 0.0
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
            MainActor.assumeIsolated { self?.menuTracking = false }
        })
        for name in [NSWindow.didBecomeKeyNotification, NSWindow.didEndSheetNotification] {
            tokens.append(nc.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.detector.activity() }
            })
        }
        // Passive: observes and returns the event untouched.
        monitor = NSEvent.addLocalMonitorForEvents(
            matching: [.leftMouseDown, .leftMouseUp, .leftMouseDragged]) { [weak self] event in
            self?.observe(event)
            return event
        }
    }

    private func observe(_ event: NSEvent) {
        switch event.type {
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
            hostConstraintsSwallowed: Int(clamping: hc.swallowed), hostConstraintsPassed: Int(clamping: hc.passed))
    }

    /// Appends one record next to window-latest.png. File and capture work run
    /// off the render path; the snapshot itself is main-thread reads only.
    @discardableResult
    func record(reason: String, capture: Bool,
                supportDirectory: URL = ThemeStore.supportDir) -> URL {
        let dir = supportDirectory.appendingPathComponent("diagnostics", isDirectory: true)
        let log = dir.appendingPathComponent("input-state.log")
        var captureNote = "skipped"
        if capture {
            do {
                let r = try WindowSelfCapture.captureLatest(supportDirectory: supportDirectory)
                captureNote = r.url.lastPathComponent
            } catch { captureNote = "failed(\(error.localizedDescription))" }
        }
        let line = InputStateRecord.line(snapshot(), reason: reason, at: Date(), capture: captureNote)
        DispatchQueue.global(qos: .utility).async {
            try? FileManager.default.createDirectory(
                at: dir, withIntermediateDirectories: true,
                attributes: [.posixPermissions: 0o700])
            guard let data = (line + "\n").data(using: .utf8) else { return }
            if let h = try? FileHandle(forWritingTo: log) {
                defer { try? h.close() }
                _ = try? h.seekToEnd(); try? h.write(contentsOf: data)
            } else {
                try? data.write(to: log, options: .atomic)
            }
        }
        return log
    }
}
