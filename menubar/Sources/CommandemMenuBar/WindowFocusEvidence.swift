import AppKit
import Carbon
import OSLog
import SwiftUI

/// The unified log supplies the timestamp and emitting PID. Only closed vocabulary,
/// static source locations and numeric IDs cross this boundary. A routed request
/// can explain a synchronous call; an AppKit notification only establishes an effect.
enum WindowFocusEvidence {
    private static let log = Logger(subsystem: "com.scarcrux.commandem.menubar", category: "window-focus")
    struct Route: Equatable, Sendable {
        fileprivate let label: String
        static func named(_ value: StaticString) -> Self { Self(label: value.description) }
        static func pane(_ pane: WorkPane) -> Self { Self(label: "pane." + pane.rawValue) }

        static func notification(_ route: NotificationDestination.Route) -> Self {
            switch route {
            case .approval: return .named("notification.approval")
            case .runReport: return .named("notification.run-report")
            case .debrief: return .named("notification.debrief")
            case .project: return .named("notification.project")
            case .projectTab: return .named("notification.project-tab")
            case .windowCommand: return .named("notification.window-command")
            case .none: return .named("notification.open")
            }
        }

        static func url(_ url: URL) -> Self {
            if InstallLinkRouter.isInstallURL(url) { return .named("url.install") }
            if url.scheme == "commandem-chat" {
                return url.host == "copyblock" ? .named("url.chat.copyblock") : .named("url.chat.other")
            }
            guard url.scheme == "commandem" else { return .named("url.other") }
            if WindowDiagnosticRoute.isCapture(url) { return .named("url.diagnostics.capture-window") }
            if WindowDiagnosticRoute.isInputState(url) { return .named("url.diagnostics.input-state") }
            switch url.host {
            case "roadmap": return .named("url.roadmap")
            case "relaunch": return .named("url.relaunch")
            case "staff": return .named("url.staff.launch")
            case "experiments": return .named("url.experiments")
            case "replay": return .named("url.replay")
            case "usage": return .named("url.usage")
            case "debrief": return .named("url.debrief")
            case "context": return .named("url.context")
            case "inbox": return .named("url.inbox")
            case "open": return .named("url.open")
            case "chat": return .named("url.chat.open")
            default: return .named("url.commandem.other")
            }
        }
    }

    struct Origin: Sendable {
        let route: Route
        let id: UUID
    }

    @TaskLocal private static var current: Origin?
    static var origin: Origin? { current }

    static func withOrigin(_ origin: Origin?, perform: () -> Void) {
        $current.withValue(origin, operation: perform)
    }

    static func isPaneCommand(_ command: String) -> Bool {
        switch command {
        case "home", "missionControl", "commandCenter", "broadcast", "announce", "overview": return true
        default: return WorkPane.forCommand(command) != nil
        }
    }

    struct Entry: Equatable {
        let phase: String
        let operation: String
        let reason: String
        let caller: String
        let route: String
        let routeID: String
        let parentRouteID: String
        let window: Int
        let targetPID: Int32
        let appleEventSenderPID: Int32
    }

    private static func write(_ entry: Entry) {
        log.notice("phase=\(entry.phase, privacy: .public) operation=\(entry.operation, privacy: .public) reason=\(entry.reason, privacy: .public) caller=\(entry.caller, privacy: .public) route=\(entry.route, privacy: .public) routeID=\(entry.routeID, privacy: .public) parentRouteID=\(entry.parentRouteID, privacy: .public) window=\(entry.window) targetPID=\(entry.targetPID) appleEventSenderPID=\(entry.appleEventSenderPID)")
    }

    // The sender may be Launch Services or another relay. A matching current
    // Apple event identifies only that immediate sender. Zero means unavailable.
    enum AppleEventRoute { case url, reopen, documents }
    @MainActor static func senderPID(for route: AppleEventRoute) -> Int32 {
        let eventClass: AEEventClass
        let eventID: AEEventID
        switch route {
        case .url:
            // Internet Config uses the four-character code GURL for both.
            eventClass = 0x4755524C
            eventID = 0x4755524C
        case .reopen:
            eventClass = AEEventClass(kCoreEventClass)
            eventID = AEEventID(kAEReopenApplication)
        case .documents:
            eventClass = AEEventClass(kCoreEventClass)
            eventID = AEEventID(kAEOpenDocuments)
        }
        guard let event = NSAppleEventManager.shared().currentAppleEvent,
              event.eventClass == eventClass, event.eventID == eventID else { return 0 }
        return event.attributeDescriptor(forKeyword: AEKeyword(keySenderPIDAttr))?.int32Value ?? 0
    }

    static func withRoute(_ route: Route, senderPID: Int32 = 0,
                          file: StaticString = #fileID, line: UInt = #line,
                          record: (Entry) -> Void = write, perform: () -> Void) {
        let origin = Origin(route: route, id: UUID())
        record(Entry(phase: "route", operation: "received", reason: route.label, caller: "\(file):\(line)",
                     route: route.label, routeID: origin.id.uuidString, parentRouteID: current?.id.uuidString ?? "-",
                     window: 0, targetPID: 0, appleEventSenderPID: senderPID))
        $current.withValue(origin, operation: perform)
    }

    static func request(_ operation: StaticString, because reason: StaticString, window: Int = 0,
                        targetPID: Int32 = 0, file: StaticString = #fileID, line: UInt = #line,
                        record: (Entry) -> Void = write) {
        record(Entry(phase: "request", operation: operation.description, reason: reason.description,
                     caller: "\(file):\(line)", route: current?.route.label ?? "-",
                     routeID: current?.id.uuidString ?? "-", parentRouteID: "-", window: window,
                     targetPID: targetPID, appleEventSenderPID: 0))
    }

    static func observed(_ operation: StaticString, window: Int = 0, record: (Entry) -> Void = write) {
        record(Entry(phase: "observed", operation: operation.description, reason: "system-notification",
                     caller: "AppKit", route: "-", routeID: "-", parentRouteID: "-", window: window,
                     targetPID: 0, appleEventSenderPID: 0))
    }

    /// The application installs one lifetime observer before building any scene.
    /// NSNotificationCenter retains its block registrations until removal.
    @MainActor static func observe() { _ = observers }
    @MainActor private static let observers = observe(center: .default, record: write)
    @MainActor static func observe(center: NotificationCenter, record: @escaping (Entry) -> Void) -> [NSObjectProtocol] {
        let events: [(Notification.Name, StaticString)] = [
            (NSApplication.didBecomeActiveNotification, "app-active"),
            (NSApplication.didResignActiveNotification, "app-inactive"),
            (NSWindow.didBecomeKeyNotification, "window-key"),
            (NSWindow.didResignKeyNotification, "window-resigned-key")
        ]
        return events.map { name, operation in
            center.addObserver(forName: name, object: nil, queue: .main) { note in
                MainActor.assumeIsolated {
                    observed(operation, window: (note.object as? NSWindow)?.windowNumber ?? 0, record: record)
                }
            }
        }
    }
}

enum FocusWindowOperation {
    case makeKeyAndOrderFront, orderFrontRegardless, orderFront, makeKey, deminiaturize
}

extension NSWindow {
    func requestFocus(_ operation: FocusWindowOperation, because reason: StaticString,
                      file: StaticString = #fileID, line: UInt = #line) {
        func record(_ name: StaticString) {
            WindowFocusEvidence.request(name, because: reason, window: windowNumber, file: file, line: line)
        }
        switch operation {
        case .makeKeyAndOrderFront: record("make-key-and-order-front"); makeKeyAndOrderFront(nil)
        case .orderFrontRegardless: record("order-front-regardless"); orderFrontRegardless()
        case .orderFront: record("order-front"); orderFront(nil)
        case .makeKey: record("make-key"); makeKey()
        case .deminiaturize: record("deminiaturize"); deminiaturize(nil)
        }
    }
}

extension NSApplication {
    func requestActivation(because reason: StaticString, file: StaticString = #fileID, line: UInt = #line) {
        WindowFocusEvidence.request("activate", because: reason, file: file, line: line)
        activate(ignoringOtherApps: true)
    }
}

extension NSRunningApplication {
    func requestActivation(because reason: StaticString, file: StaticString = #fileID, line: UInt = #line) {
        WindowFocusEvidence.request("activate-running-app", because: reason, targetPID: processIdentifier, file: file, line: line)
        activate(options: [.activateIgnoringOtherApps])
    }
}


extension OpenWindowAction {
    @MainActor func requestMainWindow(because reason: StaticString, file: StaticString = #fileID, line: UInt = #line) {
        WindowFocusEvidence.request("open-main-window", because: reason, file: file, line: line)
        self(id: CommandemApp.windowID)
    }
}
